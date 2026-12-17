package judge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Compile limits apply to every compiler regardless of the problem.
const (
	compileCPU        = 10 * time.Second
	compileWall       = 20 * time.Second
	compileFileSizeKB = 64 * 1024
	// CompileOutputLimit truncates compiler messages stored with a submission.
	CompileOutputLimit = 16 * 1024
	stderrTailLimit    = 4096
	// maxArtifactBytes bounds what a compile may hand to later runs (16 MB:
	// an honest static C++ binary is about 2 MB; keeps two lanes plus 16 MB
	// inputs well inside the judge unit's 256 MB memory cap, audit JG-4).
	maxArtifactBytes = 16 << 20
	// DefaultMemoryBudgetMB is the total --cg-mem the runner lets boxes hold
	// at once when the worker does not set one (tests, calibrate): the budget
	// of the 2 GB machine, just under its 1100 MB cap on isolate.slice. The
	// worker sets the budget from package sizing, which keeps it 76 MB under
	// the cap so one box's usage can never get a different box OOM-killed.
	DefaultMemoryBudgetMB = 1024
)

var (
	errNotRegular       = errors.New("not a regular file")
	errArtifactTooLarge = errors.New("compiled program too large")
)

// Runner compiles and executes programs. Every compile and every test gets
// a fresh box: files written by one test cannot reach the next, and the
// control group memory peak belongs to that test alone.
type Runner struct {
	Iso Isolate
	// MemoryBudgetKB caps the sum of memory limits of boxes running at the
	// same time; zero means DefaultMemoryBudgetMB.
	MemoryBudgetKB int

	// exclusive serialises g++ and every JVM invocation across all lanes so
	// that two lanes plus one JVM stay inside the 2 GB budget.
	exclusive sync.Mutex

	// pch is the directory of the precompiled header, or empty (SetPCH).
	pch atomic.Pointer[string]
	// javaCDS is the directory of the javac class archive, or empty (SetJavaCDS).
	javaCDS atomic.Pointer[string]
	// OnPCHFault, set before the lanes start, is called (once) when a
	// compile fails because GCC could not read the header, which is then
	// compiled again without it. The first such confirmed fault also turns
	// the header off for this runner.
	OnPCHFault func(output string)
	pchFault   sync.Once
	// pchGood is when the header last passed the judge's own probe, in
	// Unix nanoseconds (pchBroken).
	pchGood atomic.Int64

	memOnce sync.Once
	memMu   sync.Mutex
	memCond *sync.Cond
	memUsed int

	brokenMu sync.Mutex
	broken   map[int]bool
}

// cleanup ends a box after its job. A failure that is not a cancelled
// context means the next init of the box fails too (audit A16: isolate's
// walker dies on a deep tree), so the box is marked broken and its lane
// stops before it claims another student's job.
func (r *Runner) cleanup(ctx context.Context, box int) {
	if err := r.Iso.Cleanup(ctx, box); err != nil && ctx.Err() == nil {
		r.brokenMu.Lock()
		if r.broken == nil {
			r.broken = map[int]bool{}
		}
		r.broken[box] = true
		r.brokenMu.Unlock()
	}
}

// BoxBroken reports whether cleaning box failed after an earlier job, so
// a job claimed for it would only fail to initialise. Only a restart,
// whose pre-start reset clears the box, makes it usable again.
func (r *Runner) BoxBroken(box int) bool {
	r.brokenMu.Lock()
	defer r.brokenMu.Unlock()
	return r.broken[box]
}

func boxInitFailure(ctx context.Context, err error) error {
	if err == nil || ctx.Err() != nil || errors.Is(err, ErrBoxBusy) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrBoxInit, err)
}

// reserve blocks until kb of the memory budget is free and returns the
// function that gives it back. A request larger than the whole budget
// waits for the budget to be empty and then takes all of it.
func (r *Runner) reserve(ctx context.Context, kb int) (func(), error) {
	r.memOnce.Do(func() { r.memCond = sync.NewCond(&r.memMu) })
	budget := r.MemoryBudgetKB
	if budget <= 0 {
		budget = DefaultMemoryBudgetMB * 1024
	}
	kb = min(kb, budget)
	stop := context.AfterFunc(ctx, func() {
		r.memMu.Lock()
		r.memCond.Broadcast()
		r.memMu.Unlock()
	})
	defer stop()
	r.memMu.Lock()
	defer r.memMu.Unlock()
	for r.memUsed+kb > budget {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		r.memCond.Wait()
	}
	r.memUsed += kb
	return func() {
		r.memMu.Lock()
		r.memUsed -= kb
		r.memCond.Broadcast()
		r.memMu.Unlock()
	}, nil
}

// NewRunner is the runner podium-judge builds at start: budgetMB comes from
// package sizing. It is the only thing about the machine the runner holds;
// the limits below never read it.
func NewRunner(iso Isolate, budgetMB int) *Runner {
	return &Runner{Iso: iso, MemoryBudgetKB: budgetMB * 1024}
}

// compileLimits are the limits of one compile step, the same on every
// machine.
func (r *Runner) compileLimits(lang Language) Limits {
	lim := Limits{CPU: compileCPU, Wall: compileWall, MemoryKB: lang.CompileMemoryMB * 1024,
		Processes: lang.CompileProcesses, FileSizeKB: compileFileSizeKB}
	if lang.CompileCPU > 0 {
		lim.CPU, lim.Wall = lang.CompileCPU, 2*lang.CompileCPU
	}
	return lim
}

// runLimits are the limits of one test run, the same on every machine.
func (r *Runner) runLimits(lang Language, timeLimit time.Duration, memoryMB int) Limits {
	return lang.LimitsFor(timeLimit, memoryMB)
}

// Program is a compiled (or, for interpreted languages, stored) submission
// ready to run: the files in Dir are copied into each test's box.
type Program struct {
	Lang Language
	Dir  string
}

// StepTiming is where the time of one compile or run went besides the
// program itself: waiting for the exclusive lock, setting the box up and
// cleaning it afterwards. It feeds the worker's per-job timing log line.
type StepTiming struct {
	LockWait time.Duration
	Setup    time.Duration
	Cleanup  time.Duration
}

// CompileResult reports a compile step.
type CompileResult struct {
	// Verdict is OK or CompileError.
	Verdict Verdict
	// Output is the compiler's combined output, truncated.
	Output string
	Time   time.Duration
	Wall   time.Duration
	// CgMemKB is the compile box's peak cgroup memory in KiB.
	CgMemKB int
	Timing  StepTiming
	// Cached is set by the worker's compile cache when the program was not
	// built for this job.
	Cached bool
	// Transient marks a compile error caused by load (the compiler ran out
	// of time or memory) rather than by the code, so it is not cached.
	Transient bool
}

// Compile writes source into a fresh box, compiles it, and copies the
// resulting regular files into outDir, which must exist and be empty.
func (r *Runner) Compile(ctx context.Context, box int, lang Language, source []byte, outDir string) (Program, CompileResult, error) {
	args, dirs := r.compileCommand(lang)
	prog, res, err := r.compile(ctx, box, lang, args, dirs, source, outDir)
	// A header GCC cannot read stops the compile with an error that is not
	// the student's: compile again without it, as if it were missing.
	if err == nil && lang.PCH && res.Verdict == CompileError && !slices.Equal(args, lang.Compile) && strings.Contains(res.Output, pchFaultMarker) {
		// The student can print the marker text too (#error), so the header
		// is reported only when the compile without it does not fail.
		faultOutput := res.Output
		prog, res, err = r.compile(ctx, box, lang, lang.Compile, lang.Dirs, source, outDir)
		if err == nil && res.Verdict != CompileError && r.pchBroken(ctx, box) {
			// Confirmed: a header broken mid-contest must not cost every
			// later compile a second run.
			r.SetPCH("")
			if r.OnPCHFault != nil {
				r.pchFault.Do(func() { r.OnPCHFault(faultOutput) })
			}
		}
		return prog, res, err
	}
	return prog, res, err
}

// pchProbeEvery is how long a passed probe of the header is trusted.
const pchProbeEvery = time.Minute

// pchBroken compiles the judge's own probe program with the header and
// reports whether that failed. The student's source decides nothing: a
// program can see whether the header directory is in its box, fail with
// the fault text when it is and compile cleanly in the retry. A pass is
// remembered for pchProbeEvery, so repeating that costs no further probes.
// Only a probe that fails with the header fault text turns the header off; a
// probe that fails for another reason (a time-out under load) leaves it on
// and is not remembered as a pass (S4).
func (r *Runner) pchBroken(ctx context.Context, box int) bool {
	if time.Since(time.Unix(0, r.pchGood.Load())) < pchProbeEvery {
		return false
	}
	if _, _, err := r.ProbePCH(ctx, box); err != nil {
		return isPCHFault(err)
	}
	r.pchGood.Store(time.Now().UnixNano())
	return false
}

func (r *Runner) compile(ctx context.Context, box int, lang Language, args, dirs []string, source []byte, outDir string) (prog Program, res CompileResult, err error) {
	prog = Program{Lang: lang, Dir: outDir}
	if lang.Compile == nil {
		err := os.WriteFile(filepath.Join(outDir, lang.Source), source, 0o644)
		return prog, CompileResult{Verdict: OK}, err
	}
	var timing StepTiming
	if lang.CompileExclusive {
		start := time.Now()
		r.exclusive.Lock()
		timing.LockWait = time.Since(start)
		defer r.exclusive.Unlock()
	}
	lim := r.compileLimits(lang)
	release, err := r.reserve(ctx, lim.MemoryKB)
	if err != nil {
		return prog, CompileResult{}, err
	}
	defer release()
	start := time.Now()
	dir, err := r.Iso.Init(ctx, box)
	timing.Setup = time.Since(start)
	if err != nil {
		return prog, CompileResult{}, boxInitFailure(ctx, err)
	}
	defer func() {
		start := time.Now()
		r.cleanup(ctx, box)
		res.Timing = timing
		res.Timing.Cleanup = time.Since(start)
	}()

	if err := os.WriteFile(filepath.Join(dir, lang.Source), source, 0o644); err != nil {
		return prog, CompileResult{}, err
	}
	meta, err := r.Iso.Run(ctx, RunRequest{
		Box: box, Limits: lim, Args: args,
		Stdout: "compile.txt", StderrToStdout: true,
		Env: sandboxEnv, Dirs: dirs,
	})
	if err != nil {
		return prog, CompileResult{}, err
	}
	out, _ := readBoxHead(filepath.Join(dir, "compile.txt"), CompileOutputLimit)
	res = CompileResult{Verdict: OK, Output: string(out), Time: meta.Time, Wall: meta.WallTime, CgMemKB: meta.CgMemKB}
	switch {
	case meta.Status == "XX":
		return prog, res, fmt.Errorf("compile box %d: isolate internal error: %s", box, meta.Message)
	case meta.OOMKilled:
		res.Verdict, res.Output, res.Transient = CompileError, appendNote(res.Output, "The compiler ran out of memory."), true
	case meta.Status == "TO":
		res.Verdict, res.Output, res.Transient = CompileError, appendNote(res.Output, fmt.Sprintf("Compilation took longer than %d seconds.", int(lim.CPU.Seconds()))), true
	case meta.Status != "" || meta.ExitCode != 0:
		res.Verdict = CompileError
	}
	if res.Verdict != OK {
		return prog, res, nil
	}
	if err := copyRegularFiles(dir, outDir, map[string]bool{"compile.txt": true}); err != nil {
		if errors.Is(err, errArtifactTooLarge) {
			res.Verdict = CompileError
			res.Output = appendNote(res.Output, fmt.Sprintf("The compiled program is larger than %d MB.", maxArtifactBytes>>20))
			return prog, res, nil
		}
		return prog, res, fmt.Errorf("collect compile artifacts: %w", err)
	}
	return prog, res, nil
}

// ExecResult reports one run of a program on one input.
type ExecResult struct {
	Verdict Verdict
	Meta    Meta
	Timing  StepTiming
	// Stderr is the tail of the program's stderr.
	Stderr []byte
}

// LimitsFor converts problem limits into sandbox limits for lang.
func (l Language) LimitsFor(timeLimit time.Duration, memoryMB int) Limits {
	cpu := time.Duration(math.Round(float64(timeLimit) * l.TimeFactor))
	return Limits{CPU: cpu, MemoryKB: (memoryMB + l.MemoryOverheadMB) * 1024, Processes: l.Processes,
		FileSizeKB: DefaultFileSizeKB}
}

// Execute runs prog in a fresh box with inputPath as stdin and copies its
// stdout to outputPath. timeLimit and memoryMB are the problem's limits
// before language adjustment. A missing or non-regular output file (the
// program replaced it with a symlink, FIFO or directory) counts as empty
// output.
func (r *Runner) Execute(ctx context.Context, box int, prog Program, timeLimit time.Duration, memoryMB int, inputPath, outputPath string) (res ExecResult, err error) {
	lang := prog.Lang
	lim := r.runLimits(lang, timeLimit, memoryMB)
	var timing StepTiming
	if lang.RunExclusive {
		start := time.Now()
		r.exclusive.Lock()
		timing.LockWait = time.Since(start)
		defer r.exclusive.Unlock()
	}
	release, err := r.reserve(ctx, lim.MemoryKB)
	if err != nil {
		return ExecResult{}, err
	}
	defer release()
	start := time.Now()
	dir, err := r.Iso.Init(ctx, box)
	timing.Setup = time.Since(start)
	if err != nil {
		return ExecResult{}, boxInitFailure(ctx, err)
	}
	defer func() {
		start := time.Now()
		r.cleanup(ctx, box)
		res.Timing = timing
		res.Timing.Cleanup = time.Since(start)
	}()

	if err := copyRegularFiles(prog.Dir, dir, nil); err != nil {
		return ExecResult{}, err
	}
	if err := copyFile(inputPath, filepath.Join(dir, "input.txt"), 0o644, -1); err != nil {
		return ExecResult{}, err
	}
	meta, err := r.Iso.Run(ctx, RunRequest{
		Box: box, Limits: lim, Args: lang.RunCommand(memoryMB),
		Stdin: "input.txt", Stdout: "output.txt", Stderr: "stderr.txt",
		Env: sandboxEnv, Dirs: lang.Dirs,
	})
	if err != nil {
		return ExecResult{}, err
	}
	tail, _ := readBoxTail(filepath.Join(dir, "stderr.txt"), stderrTailLimit)
	res = ExecResult{Verdict: Classify(meta, lim, lang, tail), Meta: meta, Stderr: tail}

	capBytes := int64(lim.FileSizeKB) * 1024
	n, err := copyBoxOutput(filepath.Join(dir, "output.txt"), outputPath, capBytes)
	if err != nil {
		return res, err
	}
	// Java and Python ignore SIGXFSZ and keep running with truncated
	// output (Java's PrintStream swallows the write error and loops until
	// the time limit), so an output at the cap is the reliable signal.
	if n >= capBytes && (res.Verdict == OK || res.Verdict == RuntimeError || res.Verdict == TimeLimit) {
		res.Verdict = OutputLimit
	}
	return res, nil
}

// copyBoxOutput copies at most capBytes of a box file to dst and returns the
// number of bytes copied. The box file belongs to the sandboxed program, so
// anything wrong with it is the program's output, never a judge failure: a
// missing, non-regular or unreadable source (the program may chmod its own
// stdout to 000) yields an empty dst, and a read that fails part way keeps
// what was read. Otherwise a program could turn a chosen test into a fatal
// job error, a one-bit oracle on hidden data. Only failures writing dst,
// on the judge's side, are errors.
func copyBoxOutput(src, dst string, capBytes int64) (int64, error) {
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, err
	}
	in, err := openBoxFile(src)
	if err != nil {
		return 0, out.Close()
	}
	defer in.Close()
	n, err := io.Copy(out, &boxReader{r: io.LimitReader(in, capBytes)})
	if err != nil {
		out.Close()
		return n, err
	}
	return n, out.Close()
}

// boxReader turns a read error on a box file into the end of the file, so
// io.Copy reports only errors writing the destination.
type boxReader struct{ r io.Reader }

func (b *boxReader) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if err != nil && err != io.EOF {
		return n, io.EOF
	}
	return n, err
}

// copyRegularFiles copies the regular files directly inside src into dst.
// Symlinks, devices and subdirectories are ignored: a sandboxed process
// must never be able to make the judge read or write outside the box.
func copyRegularFiles(src, dst string, skip map[string]bool) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	var total int64
	type regular struct {
		name string
		perm os.FileMode
	}
	var files []regular
	for _, e := range entries {
		if skip[e.Name()] || !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		if total > maxArtifactBytes {
			return fmt.Errorf("%w: exceeds %d MB", errArtifactTooLarge, maxArtifactBytes>>20)
		}
		files = append(files, regular{name: e.Name(), perm: info.Mode().Perm() & 0o755})
	}
	for _, f := range files {
		err = copyFile(filepath.Join(src, f.name), filepath.Join(dst, f.name), f.perm, maxArtifactBytes)
		if errors.Is(err, errNotRegular) {
			continue // replaced between ReadDir and open
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// copyFile copies src to dst through openBoxFile; limit < 0 means no limit.
//
// The fork lock is held while dst is open for writing. A child forked in
// that time (another lane starting isolate) would hold the descriptor until
// it execs, and a sandbox that starts dst meanwhile fails with "text file
// busy": a correct program or checker would get a wrong verdict.
func copyFile(src, dst string, perm os.FileMode, limit int64) error {
	in, err := openBoxFile(src)
	if err != nil {
		return err
	}
	defer in.Close()
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	var r io.Reader = in
	if limit >= 0 {
		r = io.LimitReader(in, limit)
	}
	if _, err := io.Copy(out, r); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func readBoxHead(path string, n int64) ([]byte, error) {
	f, err := openBoxFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, n))
}

func readBoxTail(path string, n int64) ([]byte, error) {
	f, err := openBoxFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > n {
		if _, err := f.Seek(-n, io.SeekEnd); err != nil {
			return nil, err
		}
	}
	return io.ReadAll(io.LimitReader(f, n))
}

func appendNote(output, note string) string {
	if output == "" {
		return note
	}
	return strings.TrimRight(output, "\n") + "\n" + note
}
