// Command podium-judge is the judge worker. It runs as the unprivileged
// judge user, never opens the database, and executes every compile and run
// inside isolate. Subcommands:
//
//	podium-judge work                  claim and run jobs from the server
//	podium-judge selftest              run the hostile suite here; PASS or FAIL per program
//	podium-judge calibrate [-reps N]   measure this host and print Markdown
//	podium-judge size                  print this machine's lanes and caps (the pre-start step reads them)
//	podium-judge pch build             (root) precompile <bits/stdc++.h> into /usr/local/lib/podium-pch
//	podium-judge cds build             (root) build the javac class archive in /usr/local/lib/podium-java-cds
//	podium-judge -version              print what this build is
//
// Stop the podium-judge service before calibrating: calibrate is a separate
// process with its own memory budget and would overlap the worker's boxes.
// selftest uses box 80, clear of the lanes; on a busy judge it is still
// better run with the service stopped, for the same memory reason.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/Sarthaks-24/podium/internal/buildinfo"
	"github.com/Sarthaks-24/podium/internal/config"
	"github.com/Sarthaks-24/podium/internal/judge"
	"github.com/Sarthaks-24/podium/internal/judge/calib"
	"github.com/Sarthaks-24/podium/internal/sizing"
	"github.com/Sarthaks-24/podium/internal/worker"
)

// version is the release, set at build time in package buildinfo.
var version = buildinfo.Version

// exitProtocol is the exit status when the server speaks another judge
// protocol. podium-judge.service does not restart on it
// (RestartPreventExitStatus), so the judge stops with the message instead
// of looping until both sides run the same release.
const exitProtocol = 3

// exitAuth is the exit status when the server keeps refusing the judge
// token (401): fixing judge.env or server.env, not a restart, helps.
// The unit does not restart on it, so OnFailure alerts.
const exitAuth = 4

func main() {
	envFile := flag.String("env-file", "", "load variables from this file before reading the environment (local development)")
	showVersion := flag.Bool("version", false, "print the version, commit, build date, schema and judge protocol, then exit")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: podium-judge [-env-file FILE] work | selftest | calibrate [-reps N] | size | pch build | cds build")
		fmt.Fprintln(os.Stderr, "       podium-judge -version")
	}
	flag.Parse()
	if *showVersion {
		buildinfo.Write(os.Stdout)
		return
	}
	if *envFile != "" {
		if err := config.LoadEnvFile(*envFile); err != nil {
			fail(err)
		}
	}
	switch flag.Arg(0) {
	case "work":
		fail(work())
	case "selftest":
		fail(selftest(flag.Args()[1:]))
	case "calibrate":
		fail(calibrate(flag.Args()[1:]))
	case "size":
		fail(size(os.Stdout, os.Stderr))
	case "pch":
		fail(pch(flag.Args()[1:]))
	case "cds":
		fail(cds(flag.Args()[1:]))
	default:
		flag.Usage()
		os.Exit(2)
	}
}

func calibrate(args []string) error {
	fs := flag.NewFlagSet("calibrate", flag.ExitOnError)
	reps := fs.Int("reps", 5, "repetitions per timing measurement")
	box := fs.Int("box", config.SelfTestBox, "isolate box id to use (keep clear of lane ids)")
	fs.Parse(args)

	cfg, err := config.LoadJudge(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	work, err := os.MkdirTemp("", "podium-calibrate-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	defer calib.RaiseNoFile(65536)()
	r := &judge.Runner{Iso: judge.Isolate{Path: cfg.IsolatePath}}
	// A box left behind by a killed run would make --init fail.
	if err := r.Iso.Cleanup(ctx, *box); err != nil {
		return err
	}
	calLog := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if cfg.JavaCDS {
		useJavaCDS(ctx, r, judge.JavaCDSDir, 0, *box, r.ProbeJavaCDS, calLog)
	} else {
		calLog.Info("Java CDS off")
	}
	var hostile []calib.Outcome
	for _, c := range calib.Hostile {
		fmt.Fprintf(os.Stderr, "hostile: %s\n", c.Name)
		o, err := calib.RunCase(ctx, r, *box, work, c)
		if err != nil {
			return fmt.Errorf("%s: %w", c.Name, err)
		}
		hostile = append(hostile, o)
	}
	fmt.Fprintln(os.Stderr, "timing: 4 languages")
	timing, err := calib.RunTiming(ctx, r, *box, work, *reps)
	if err != nil {
		return err
	}
	calib.WriteMarkdown(os.Stdout, hostDescription(), hostile, timing, *reps)
	for _, o := range hostile {
		if !o.Contained() {
			return fmt.Errorf("sandbox did not contain %q", o.Case.Name)
		}
	}
	return nil
}

// selftest runs the hostile suite and a hello world per language in one
// box and prints PASS or FAIL for each. It exits 1 when any
// program was not contained.
func selftest(args []string) error {
	fs := flag.NewFlagSet("selftest", flag.ExitOnError)
	box := fs.Int("box", config.SelfTestBox, "isolate box id to use (keep clear of lane ids)")
	fs.Parse(args)
	cfg, err := config.LoadJudge(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer calib.RaiseNoFile(65536)()
	r := &judge.Runner{Iso: judge.Isolate{Path: cfg.IsolatePath}}
	fmt.Printf("podium-judge %s selftest: %s, %s, box %d\n", version, hostDescription(), isolateVersion(ctx, cfg.IsolatePath), *box)
	failed, err := calib.SelfTest(ctx, r, *box, os.Stdout)
	if err != nil {
		return err
	}
	total := len(calib.Hostile) + 4
	if cfg.PCH {
		total++
		failed += calib.PCHSelfTest(ctx, r, judge.PCHDir, 0, *box, os.Stdout)
	}
	if cfg.JavaCDS {
		total++
		failed += calib.JavaCDSSelfTest(ctx, r, judge.JavaCDSDir, 0, *box, os.Stdout)
	}
	if failed > 0 {
		return fmt.Errorf("FAIL: %d of %d programs were not contained or did not run; do not judge on this host until fixed", failed, total)
	}
	fmt.Printf("PASS: all %d programs\n", total)
	return nil
}

// work runs the worker loop. The first SIGINT or SIGTERM stops claiming:
// every lane finishes and reports the job it holds, then the process exits
// 0 (systemd's TimeoutStopSec on podium-judge.service bounds the wait). A
// second signal abandons the running jobs at once; the server requeues
// them when their leases run out.
func work() error {
	cfg, err := config.LoadWorker(os.Getenv)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	plan, foundCap, err := sizeJudge(cfg, sizing.LinuxHost{}, sizing.SliceCapPath)
	if err != nil {
		return err
	}
	start := append([]any{"version", version, "first_box", cfg.BoxBase}, sizeAttrs(plan, foundCap)...)
	log.Info("starting podium-judge", append(start, config.Summary(os.Getenv, config.JudgeVars)...)...)
	stopCtx, stopClaims := context.WithCancel(context.Background())
	defer stopClaims()
	ctx, abandon := context.WithCancel(context.Background())
	defer abandon()
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigs)
	go stopOnSignals(sigs, ctx.Done(), stopClaims, abandon, log)

	blobs := filepath.Join(cfg.CacheDir, "blobs")
	jobs := filepath.Join(cfg.CacheDir, "jobs")
	compiled := filepath.Join(cfg.CacheDir, "compiled")
	for _, dir := range []string{blobs, jobs, compiled} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("judge cache: %w", err)
		}
	}
	host, _ := os.Hostname()
	client := &worker.Client{BaseURL: cfg.ServerURL, Token: cfg.Token, HTTP: &http.Client{Timeout: 5 * time.Minute}}
	toolchain, err := reportToolchain(stopCtx, client, cfg.IsolatePath, log)
	if err != nil {
		return err
	}
	runner := judge.NewRunner(judge.Isolate{Path: cfg.IsolatePath}, plan.BudgetMB)
	if cfg.PCH || cfg.JavaCDS {
		// Before the lanes start: the probes use the first lane's box.
		if err := runner.Iso.Cleanup(ctx, cfg.BoxBase); err != nil {
			return fmt.Errorf("clean box %d: %w", cfg.BoxBase, err)
		}
	}
	if cfg.PCH {
		usePCH(ctx, runner, judge.PCHDir, 0, cfg.BoxBase, runner.ProbePCH, log)
	}
	if cfg.JavaCDS {
		useJavaCDS(ctx, runner, judge.JavaCDSDir, 0, cfg.BoxBase, runner.ProbeJavaCDS, log)
	} else {
		log.Info("Java CDS off")
	}
	w := &worker.Worker{
		Runner:    runner,
		Client:    client,
		Cache:     &worker.Cache{Dir: blobs, Client: client, MaxBytes: int64(cfg.BlobCacheMB) << 20},
		Compiled:  &worker.CompileCache{Dir: compiled, MaxBytes: worker.DefaultCompileCacheBytes},
		Log:       log,
		Lanes:     plan.Lanes,
		BoxBase:   cfg.BoxBase,
		WorkDir:   jobs,
		Name:      host,
		Version:   version,
		Isolate:   isolateVersion(ctx, cfg.IsolatePath),
		Toolchain: toolchain,

		AsyncReports: cfg.AsyncReports,
	}
	if cfg.AsyncReports {
		log.Warn("PODIUM_JUDGE_ASYNC_REPORTS is on: test results are batched while the next test runs")
	}
	if err := w.Drain(stopCtx, ctx); err != nil {
		return err
	}
	log.Info("stopped")
	return nil
}

// stopOnSignals is work's signal policy: the first signal stops claiming
// (drain), a second abandons the running jobs. It returns when done
// closes or after the second signal.
func stopOnSignals(sigs <-chan os.Signal, done <-chan struct{}, stopClaims, abandon func(), log *slog.Logger) {
	select {
	case <-sigs:
	case <-done:
		return
	}
	log.Info("stopping: no new jobs; finishing the running ones (a second signal abandons them)")
	stopClaims()
	select {
	case <-sigs:
		log.Warn("second signal: abandoning running jobs; the server requeues them after their leases")
		abandon()
	case <-done:
	}
}

// reportToolchain sends this host's toolchain to the server,
// retrying while the server is away, and returns the hash claims carry.
// A stop before the server answers returns "" and no error.
func reportToolchain(ctx context.Context, client *worker.Client, isolatePath string, log *slog.Logger) (string, error) {
	t := worker.DetectToolchain(ctx, isolatePath)
	log.Info("toolchain", "gcc", t.GCC, "java", t.Java, "python", t.Python, "node", t.Node, "isolate", t.Isolate, "kernel", t.Kernel)
	backoff := 2 * time.Second
	refused := 0
	for ctx.Err() == nil {
		hash, err := client.ReportToolchain(ctx, t)
		var protocol *worker.ProtocolError
		var auth *worker.AuthError
		switch {
		case err == nil:
			return hash, nil
		case errors.As(err, &protocol):
			return "", protocol
		case errors.As(err, &auth):
			if refused++; refused >= worker.DefaultAuthRetries {
				return "", auth
			}
			log.Warn("toolchain report refused: the judge token does not match", "retry_in", backoff)
		case ctx.Err() == nil:
			log.Warn("toolchain report failed", "err", err, "retry_in", backoff)
		}
		select {
		case <-ctx.Done():
		case <-time.After(backoff):
		}
		backoff = min(2*backoff, 30*time.Second)
	}
	return "", nil
}

// isolateVersion is the first line of "isolate --version", for the log.
func isolateVersion(ctx context.Context, path string) string {
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return "unknown"
	}
	line, _, _ := strings.Cut(string(out), "\n")
	return strings.TrimSpace(line)
}

func hostDescription() string {
	kernel, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	return fmt.Sprintf("%d CPUs, kernel %s, measured %s", runtime.NumCPU(),
		strings.TrimSpace(string(kernel)), time.Now().UTC().Format("2006-01-02 15:04 UTC"))
}

func fail(err error) {
	if err == nil {
		os.Exit(0)
	}
	fmt.Fprintln(os.Stderr, err)
	var protocol *worker.ProtocolError
	if errors.As(err, &protocol) {
		os.Exit(exitProtocol)
	}
	var auth *worker.AuthError
	if errors.As(err, &auth) {
		os.Exit(exitAuth)
	}
	if config.IsProblems(err) {
		os.Exit(2)
	}
	os.Exit(1)
}
