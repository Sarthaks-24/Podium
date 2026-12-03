package battles

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Sarthaks-24/podium/internal/jobs"
	"github.com/Sarthaks-24/podium/internal/judge"
	"github.com/Sarthaks-24/podium/internal/judgeapi"
	"github.com/Sarthaks-24/podium/internal/problems"
)

// Handler names of battle jobs. A battle job is claimed under the wire kind
// submit or run, like any other, and the jobs package hands its report and
// its Finish to the Kind registered under one of these names.
const (
	HandlerSubmit = "battle_submit"
	HandlerRun    = "battle_run"
)

// VerdictJudgeError marks a job that failed, or a Submit still unjudged 30
// minutes after its battle ended. verdictRunDone is a finished Run's.
const (
	VerdictJudgeError = "judge_error"
	verdictRunDone    = "done"
)

// Code limits, the same as the practice workspace.
const (
	maxSource = 64 << 10
	maxInput  = 64 << 10
	// runGap is the shortest time between two Runs by one player.
	runGap = 2 * time.Second
	// judgeErrorAfter is how long after a battle's end a Submit may stay
	// unjudged before it becomes a judge error.
	judgeErrorAfter = 30 * time.Minute
	// maxShown bounds the text of one result shown to a player.
	maxShown = 4 << 10
)

// SubmitKind is the jobs.Kind of battle Submits. Base is the Kind that
// checks ordinary submissions: CheckReport, Blobs and MaxDuration are the
// same code, so a battle report is held to the same rules. Only Finish
// differs: it writes the battle submission, never a contest one.
type SubmitKind struct {
	Base jobs.Kind
	// Now is the clock; tests replace it.
	Now func() time.Time
}

// RunKind is the jobs.Kind of battle Runs; see SubmitKind.
type RunKind struct {
	Base jobs.Kind
	// Now is the clock; tests replace it.
	Now func() time.Time
}

func nowOr(f func() time.Time) time.Time {
	if f != nil {
		return f()
	}
	return time.Now()
}

// CheckReport delegates to the base Kind.
func (k SubmitKind) CheckReport(p json.RawMessage, r judgeapi.Report) error {
	return k.Base.CheckReport(p, r)
}

// Blobs delegates to the base Kind.
func (k SubmitKind) Blobs(p json.RawMessage) ([]string, error) { return k.Base.Blobs(p) }

// MaxDuration delegates to the base Kind.
func (k SubmitKind) MaxDuration(p json.RawMessage) time.Duration { return k.Base.MaxDuration(p) }

// CheckReport delegates to the base Kind.
func (k RunKind) CheckReport(p json.RawMessage, r judgeapi.Report) error {
	return k.Base.CheckReport(p, r)
}

// Blobs delegates to the base Kind.
func (k RunKind) Blobs(p json.RawMessage) ([]string, error) { return k.Base.Blobs(p) }

// MaxDuration delegates to the base Kind.
func (k RunKind) MaxDuration(p json.RawMessage) time.Duration { return k.Base.MaxDuration(p) }

// Finish writes the verdict of the one battle submission this job judges,
// found by job id and only while its verdict is still null, so a job that
// finishes after the sweep gave up on it changes nothing. A failed job, or a
// checker that does not compile, is a judge error. It never ends a battle
// and never rates anyone.
func (k SubmitKind) Finish(ctx context.Context, tx *sql.Tx, job *jobs.Job) error {
	var pl judgeapi.SubmitPayload
	if err := json.Unmarshal(job.Payload, &pl); err != nil {
		return fmt.Errorf("battle submit payload: %w", err)
	}
	verdict, failing, solved := VerdictJudgeError, 0, false
	if job.State != jobs.Failed && !checkerBroken(job.Result.Compile) {
		verdict, failing, solved = scoreSubmit(pl, job.Result)
	}
	var failed any
	if failing > 0 {
		failed = failing
	}
	summary, _ := json.Marshal(map[string]any{"verdict": verdict})
	job.Result.Summary = summary
	_, err := tx.ExecContext(ctx, `UPDATE battle_submissions SET verdict = ?, failing_test = ?, solved = ?, judged_at = ?
		WHERE job_id = ? AND verdict IS NULL`, verdict, failed, bit(solved), nowOr(k.Now).UnixMilli(), job.ID)
	return err
}

// Finish marks the battle Run done, or a judge error for a failed job; its
// results are read from the job. Like a Submit, it writes only while the
// verdict is null.
func (k RunKind) Finish(ctx context.Context, tx *sql.Tx, job *jobs.Job) error {
	verdict := verdictRunDone
	if job.State == jobs.Failed || checkerBroken(job.Result.Compile) {
		verdict = VerdictJudgeError
	}
	_, err := tx.ExecContext(ctx, `UPDATE battle_submissions SET verdict = ?, judged_at = ? WHERE job_id = ? AND verdict IS NULL`,
		verdict, nowOr(k.Now).UnixMilli(), job.ID)
	return err
}

func checkerBroken(cs []judgeapi.CompileResult) bool {
	for _, c := range cs {
		if c.Role == judgeapi.RoleChecker && c.Verdict == string(judge.CompileError) {
			return true
		}
	}
	return false
}

// scoreSubmit turns a judged Submit into its verdict, the first failing test
// and whether it is solved. Solved means every subtask earned full points:
// each has at least one test and every one of its tests passed, and so did
// the samples. A test the judge never reported counts as an internal error,
// so a silent judge can never solve a problem.
func scoreSubmit(pl judgeapi.SubmitPayload, res jobs.Result) (verdict string, failing int, solved bool) {
	for _, c := range res.Compile {
		if c.Role == judgeapi.RoleProgram && c.Verdict == string(judge.CompileError) {
			return "CE", 0, false
		}
	}
	got := map[int]string{}
	for _, t := range res.Tests {
		if t.Role == judgeapi.RoleProgram {
			got[t.Idx] = t.Verdict
		}
	}
	passed := map[int]bool{}
	for _, t := range pl.Tests {
		v, ok := got[t.Idx]
		if !ok {
			v = "IE"
		}
		passed[t.Idx] = v == "AC"
		if v != "AC" && v != "SK" && verdict == "" {
			verdict, failing = v, t.Idx
		}
	}
	solved = len(pl.Subtasks) > 0
	for _, t := range pl.Tests {
		if t.Sample && !passed[t.Idx] {
			solved = false
		}
	}
	for _, st := range pl.Subtasks {
		n := 0
		for _, t := range pl.Tests {
			if !t.Sample && t.Subtask == st.Idx {
				n++
				if !passed[t.Idx] {
					solved = false
				}
			}
		}
		if n == 0 {
			solved = false
		}
	}
	switch {
	case verdict != "":
	case solved:
		verdict = "AC"
	default:
		verdict = "SK"
	}
	return verdict, failing, solved
}

// CodeInput is the code a player sends.
type CodeInput struct {
	Language string
	Source   string
	// Input is the custom input of a Run; nil runs the samples.
	Input *string
}

func checkCode(language, source string) error {
	if _, ok := judge.Languages[language]; !ok {
		return invalid("Choose C++17, Java 21, Python 3 or JavaScript.")
	}
	if len(source) > maxSource {
		return invalid("The code is longer than 64 KB.")
	}
	if !utf8.ValidString(source) {
		return invalid("The code is not valid UTF-8 text.")
	}
	return nil
}

// pinned is the problem a battle position holds, as the room pinned it.
type pinned struct {
	roomID, problemID, revisionID int64
}

func pin(ctx context.Context, q querier, code string, position int) (pinned, error) {
	r, err := openRoom(ctx, q, code)
	if err != nil {
		return pinned{}, err
	}
	p := pinned{roomID: r.id}
	err = q.QueryRowContext(ctx, "SELECT problem_id, revision_id FROM battle_problems WHERE room_id = ? AND position = ?", r.id, position).
		Scan(&p.problemID, &p.revisionID)
	if errors.Is(err, sql.ErrNoRows) {
		return pinned{}, ErrNoProblem
	}
	return p, err
}

// mayPlay checks, inside tx, that the room is running and its time is not up
// (against the server clock, in the same transaction that writes), and that
// the user is a player who is in, not given up and not blocked.
func (s *Service) mayPlay(ctx context.Context, tx *sql.Tx, want pinned, code string, userID int64) error {
	r, err := openRoom(ctx, tx, code)
	if err != nil {
		return err
	}
	if r.id != want.roomID || r.state != "running" {
		return ErrNotRunning
	}
	if r.endsAt.Valid && s.now().UnixMilli() >= r.endsAt.Int64 {
		return ErrTimeUp
	}
	var left, gave sql.NullInt64
	err = tx.QueryRowContext(ctx, "SELECT left_at, gave_up_at FROM battle_players WHERE room_id = ? AND user_id = ?", r.id, userID).Scan(&left, &gave)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && left.Valid) {
		return ErrNotPlayer
	}
	if err != nil {
		return err
	}
	if gave.Valid {
		return ErrGaveUp
	}
	if blocked, err := s.blockedTx(ctx, tx, userID); err != nil {
		return err
	} else if blocked != nil {
		return blockedErr(blocked)
	}
	return nil
}

// prepare loads the pinned revision of the problem and checks the code
// against it. It runs before the write transaction, which re-checks
// everything that can change.
func (s *Service) prepare(ctx context.Context, code string, position int, in CodeInput) (pinned, *problems.Problem, error) {
	if err := checkCode(in.Language, in.Source); err != nil {
		return pinned{}, nil, err
	}
	pn, err := pin(ctx, s.DB, code, position)
	if err != nil {
		return pinned{}, nil, err
	}
	p, err := s.Problems.AtRevision(ctx, pn.problemID, pn.revisionID)
	if err != nil {
		return pinned{}, nil, fmt.Errorf("battle problem %d revision %d: %w", pn.problemID, pn.revisionID, err)
	}
	if len(p.Problems()) > 0 {
		return pinned{}, nil, ErrNotReady
	}
	if !p.Offers(in.Language) {
		return pinned{}, nil, invalid("This problem does not take that language.")
	}
	return pn, p, nil
}

// program stores the code and returns what the payload needs: the file the
// judge compiles (composed with the locked code for a function problem) and
// the checker's source hash for a custom checker.
func (s *Service) program(ctx context.Context, tx *sql.Tx, p *problems.Problem, in CodeInput) (prog judgeapi.Program, checker string, err error) {
	srcSHA, err := s.Problems.Blobs.Put(ctx, tx, []byte(in.Source))
	if err != nil {
		return prog, "", err
	}
	progSHA := srcSHA
	if p.IsFunction() {
		if progSHA, err = s.Problems.Blobs.Put(ctx, tx, []byte(p.ComposeFor(in.Language, in.Source).Source)); err != nil {
			return prog, "", err
		}
	}
	if p.Checker == problems.CheckerCustom {
		if checker, err = s.Problems.Blobs.Put(ctx, tx, []byte(p.CheckerSource)); err != nil {
			return prog, "", err
		}
	}
	return judgeapi.Program{Language: in.Language, SourceSHA: progSHA}, checker, nil
}

// Submit queues a battle Submit of the code on a problem. The payload
// carries submission id 0 (the judge only logs it), judges the revision the
// room pinned, and never reveals a failing hidden test. At most one Submit
// per player waits for its verdict.
func (s *Service) Submit(ctx context.Context, code string, position int, userID int64, in CodeInput) (*SubmissionView, error) {
	pn, p, err := s.prepare(ctx, code, position, in)
	if err != nil {
		return nil, err
	}
	in.Source = p.StripLocked(in.Language, in.Source)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := s.mayPlay(ctx, tx, pn, code, userID); err != nil {
		return nil, err
	}
	var pending int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM battle_submissions WHERE room_id = ? AND user_id = ? AND kind = 'submit' AND verdict IS NULL`,
		pn.roomID, userID).Scan(&pending); err != nil {
		return nil, err
	}
	if pending > 0 {
		return nil, ErrSubmitPending
	}
	prog, checker, err := s.program(ctx, tx, p, in)
	if err != nil {
		return nil, err
	}
	pl := p.SubmitPayload(0, prog, false)
	pl.Checker.SourceSHA = checker
	jobID, err := s.Jobs.EnqueueAs(ctx, tx, judgeapi.KindSubmit, HandlerSubmit, jobs.PracticePriority, pl, userID)
	if err != nil {
		return nil, err
	}
	id, err := s.insertSubmission(ctx, tx, pn, position, userID, "submit", in, jobID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.Jobs.Wake()
	s.Touch(pn.roomID)
	return s.Submission(ctx, id, userID)
}

// Run queues a battle Run on the samples (the open tests), or on the
// player's own input. One Run per player is pending at a time, and at least
// two seconds apart.
func (s *Service) Run(ctx context.Context, code string, position int, userID int64, in CodeInput) (*SubmissionView, error) {
	if in.Input != nil && len(*in.Input) > maxInput {
		return nil, invalid("The input is longer than 64 KB.")
	}
	pn, p, err := s.prepare(ctx, code, position, in)
	if err != nil {
		return nil, err
	}
	in.Source = p.StripLocked(in.Language, in.Source)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := s.mayPlay(ctx, tx, pn, code, userID); err != nil {
		return nil, err
	}
	var pending int
	var last sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(sum(verdict IS NULL), 0), max(created_at) FROM battle_submissions
		WHERE room_id = ? AND user_id = ? AND kind = 'run'`, pn.roomID, userID).Scan(&pending, &last); err != nil {
		return nil, err
	}
	if pending > 0 {
		return nil, ErrRunPending
	}
	if last.Valid && time.UnixMilli(last.Int64).Add(runGap).After(s.now()) {
		return nil, ErrRunGap
	}
	prog, checker, err := s.program(ctx, tx, p, in)
	if err != nil {
		return nil, err
	}
	pl := p.RunPayload(prog)
	if in.Input != nil {
		sha, err := s.Problems.Blobs.Put(ctx, tx, []byte(*in.Input))
		if err != nil {
			return nil, err
		}
		pl.Inputs = []judgeapi.RunInput{{Idx: 0, InputSHA: sha}}
	} else {
		if pl.Inputs = p.SampleInputs(); len(pl.Inputs) == 0 {
			return nil, invalid("This problem has no samples. Run it on your own input instead.")
		}
		pl.Checker.SourceSHA = checker
	}
	jobID, err := s.Jobs.EnqueueAs(ctx, tx, judgeapi.KindRun, HandlerRun, jobs.PracticePriority, pl, userID)
	if err != nil {
		return nil, err
	}
	id, err := s.insertSubmission(ctx, tx, pn, position, userID, "run", in, jobID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.Jobs.Wake()
	return s.Submission(ctx, id, userID)
}

func (s *Service) insertSubmission(ctx context.Context, tx *sql.Tx, pn pinned, position int, userID int64, kind string, in CodeInput, jobID int64) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `INSERT INTO battle_submissions (room_id, user_id, position, problem_id, revision_id, kind, language, source, created_at, job_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		pn.roomID, userID, position, pn.problemID, pn.revisionID, kind, in.Language, in.Source, s.now().UnixMilli(), jobID).Scan(&id)
	return id, err
}

// SaveDraft keeps the editor's code for one problem of a running battle. It
// is refused for anyone who may not play: not a player, given up, blocked,
// or time up.
func (s *Service) SaveDraft(ctx context.Context, code string, position int, userID int64, language, source string) error {
	if err := checkCode(language, source); err != nil {
		return err
	}
	pn, err := pin(ctx, s.DB, code, position)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.mayPlay(ctx, tx, pn, code, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO battle_drafts (room_id, user_id, position, language, source, updated_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (room_id, user_id, position) DO UPDATE SET language = excluded.language, source = excluded.source, updated_at = excluded.updated_at`,
		pn.roomID, userID, position, language, source, s.now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

// RunResult is one input of a battle Run: a sample with its expected output,
// or the player's own input.
type RunResult struct {
	Label    string  `json:"label"`
	Verdict  string  `json:"verdict"`
	TimeMS   int     `json:"time_ms"`
	Output   string  `json:"output"`
	Expected *string `json:"expected"`
	Message  string  `json:"message"`
}

// SubmissionView is a battle submission as its author sees it. A Submit
// shows its verdict and the number of the first failing test, never a hidden
// test's input, expected output or the program's output. A Run shows the
// samples, which are public, and the player's own input.
type SubmissionView struct {
	ID       int64  `json:"id"`
	Position int    `json:"position"`
	Kind     string `json:"kind"`
	Language string `json:"language"`
	Source   string `json:"source"`
	// State is queued, running, done or error.
	State       string      `json:"state"`
	Verdict     string      `json:"verdict"`
	Solved      bool        `json:"solved"`
	FailingTest *int        `json:"failing_test"`
	CreatedAt   int64       `json:"created_at"`
	JudgedAt    *int64      `json:"judged_at"`
	Compile     string      `json:"compile_output,omitempty"`
	Results     []RunResult `json:"results,omitempty"`
	Error       string      `json:"error,omitempty"`
	ServerNow   int64       `json:"server_now"`
}

// Submission reads one submission for its author only. Anyone else gets the
// same 404 as for a number that does not exist.
func (s *Service) Submission(ctx context.Context, id, userID int64) (*SubmissionView, error) {
	v := &SubmissionView{ID: id, ServerNow: s.now().UnixMilli()}
	var verdict sql.NullString
	var failing, judged, jobID sql.NullInt64
	var solved int
	var problemID int64
	err := s.DB.QueryRowContext(ctx, `SELECT position, problem_id, kind, language, source, created_at, judged_at, verdict, failing_test, solved, job_id
		FROM battle_submissions WHERE id = ? AND user_id = ?`, id, userID).
		Scan(&v.Position, &problemID, &v.Kind, &v.Language, &v.Source, &v.CreatedAt, &judged, &verdict, &failing, &solved, &jobID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoSubmission
	}
	if err != nil {
		return nil, err
	}
	v.Verdict, v.Solved = verdict.String, solved == 1
	if failing.Valid {
		n := int(failing.Int64)
		v.FailingTest = &n
	}
	if judged.Valid {
		v.JudgedAt = &judged.Int64
	}
	switch {
	case verdict.String == VerdictJudgeError:
		v.State, v.Error = "error", "The judge could not finish this. It is not counted; try again."
	case verdict.Valid:
		v.State = "done"
	default:
		v.State = "queued"
	}
	if !jobID.Valid || s.Jobs == nil {
		return v, nil
	}
	job, err := s.Jobs.Get(ctx, jobID.Int64)
	if errors.Is(err, jobs.ErrNotFound) {
		return v, nil
	}
	if err != nil {
		return nil, err
	}
	if !verdict.Valid && job.State == jobs.Leased {
		v.State = "running"
	}
	// Compiler output of a function problem quotes the locked file around
	// the player's code, so only a whole-program problem shows it.
	var mode string
	if err := s.DB.QueryRowContext(ctx, "SELECT mode FROM problems WHERE id = ?", problemID).Scan(&mode); err != nil {
		return nil, err
	}
	if mode == problems.ModeWhole {
		v.Compile = compileText(job.Result.Compile)
	}
	if v.Kind == "run" && verdict.String == verdictRunDone && job.State == jobs.Done {
		if v.Results, err = s.runResults(job); err != nil {
			return nil, err
		}
	}
	return v, nil
}

func compileText(cs []judgeapi.CompileResult) string {
	for _, c := range cs {
		if c.Role == judgeapi.RoleProgram && c.Verdict == string(judge.CompileError) {
			return clip(c.Output)
		}
	}
	return ""
}

func clip(s string) string {
	if len(s) <= maxShown {
		return s
	}
	return strings.ToValidUTF8(s[:maxShown], "")
}

// runResults lists a finished Run's inputs. Stderr is never shown: a
// program can print a hidden input there, and a function problem's quotes
// the locked file.
func (s *Service) runResults(job jobs.Job) ([]RunResult, error) {
	var pl judgeapi.RunPayload
	if err := json.Unmarshal(job.Payload, &pl); err != nil {
		return nil, err
	}
	got := map[int]judgeapi.TestResult{}
	for _, t := range job.Result.Tests {
		got[t.Idx] = t
	}
	out := []RunResult{}
	samples := 0
	for _, in := range pl.Inputs {
		r := RunResult{Label: "Your input"}
		if in.Idx > 0 {
			samples++
			r.Label = fmt.Sprintf("Example %d", samples)
		}
		if in.ExpectedSHA != "" {
			exp, _ := s.Problems.Blobs.Read(in.ExpectedSHA, maxShown+1)
			e := clip(string(exp))
			r.Expected = &e
		}
		if t, ok := got[in.Idx]; ok {
			r.Verdict, r.TimeMS, r.Output, r.Message = t.Verdict, t.TimeMS, clip(t.Output), t.Message
		}
		out = append(out, r)
	}
	return out, nil
}
