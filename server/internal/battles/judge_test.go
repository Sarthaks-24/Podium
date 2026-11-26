package battles

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/jobs"
	"github.com/Sarthaks-24/podium/internal/judgeapi"
	"github.com/Sarthaks-24/podium/internal/problems"
)

// spyBase stands in for the submissions Kind: battles never imports
// submissions, wire.go passes the real one. It records that the battle Kinds
// delegate to it and accepts any report.
type spyBase struct{ checked, blobs, duration int }

func (b *spyBase) CheckReport(json.RawMessage, judgeapi.Report) error { b.checked++; return nil }
func (b *spyBase) Blobs(json.RawMessage) ([]string, error)            { b.blobs++; return nil, nil }
func (b *spyBase) MaxDuration(json.RawMessage) time.Duration          { b.duration++; return 10 * time.Minute }
func (b *spyBase) Finish(context.Context, *sql.Tx, *jobs.Job) error {
	panic("base Finish must not run")
}

// plainKind is the kind of ordinary contest jobs in these tests: finishing
// one is a failure, because a battle job must never reach it.
type plainKind struct{ spyBase }

func (*plainKind) Finish(context.Context, *sql.Tx, *jobs.Job) error {
	panic("wire kind Finish ran for a battle job")
}

type judgeRig struct {
	*roomRig
	base *spyBase
	jobs *jobs.Service
	bank *problems.Service
	code string
	pid  int64
}

func zipDir(t *testing.T, dir string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		w, _ := zw.Create(filepath.ToSlash(rel))
		b, _ := os.ReadFile(p)
		w.Write(b)
		return nil
	})
	zw.Close()
	return buf.Bytes()
}

// newJudgeRig is a running room of players 1 and 2 on the a-plus-b problem.
func newJudgeRig(t *testing.T) *judgeRig {
	t.Helper()
	ctx := context.Background()
	r := &judgeRig{roomRig: newRoomRig(t), base: &spyBase{}}
	d := r.svc.DB
	tick := func() time.Time { return r.now }
	r.jobs = &jobs.Service{DB: d, Now: tick, Kinds: map[string]jobs.Kind{
		judgeapi.KindSubmit: &plainKind{}, judgeapi.KindRun: &plainKind{},
		HandlerSubmit: SubmitKind{Base: r.base, Now: tick}, HandlerRun: RunKind{Base: r.base, Now: tick},
	}}
	blobs := problems.Blobs{Dir: filepath.Join(t.TempDir(), "tests")}
	r.bank = &problems.Service{DB: d, Blobs: blobs, Jobs: r.jobs, Now: tick}
	r.svc.Jobs, r.svc.Problems = r.jobs, r.bank
	// The room rig's fake problems are not wanted: only the real one is eligible.
	if _, err := d.Exec("UPDATE problems SET battle_allowed = 0"); err != nil {
		t.Fatal(err)
	}
	pk, err := problems.ReadPack(zipDir(t, "../../../problems/a-plus-b"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := r.bank.Import(ctx, pk, 1)
	if err != nil {
		t.Fatal(err)
	}
	r.pid = p.ID
	if _, err := d.Exec(`UPDATE problems SET battle_allowed = 1, battle_topics = '["arrays"]', difficulty = 'easy', validated_hash = content_hash WHERE id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}
	room, err := r.svc.Create(ctx, 1, RoomInput{Topics: []string{"arrays"}, Difficulty: "easy", Problems: 1, Minutes: 30})
	if err != nil {
		t.Fatal(err)
	}
	r.joinAll(t, room.Code, 2)
	if _, err := r.svc.Start(ctx, room.Code, 1); err != nil {
		t.Fatal(err)
	}
	r.code = room.Code
	return r
}

var cpp = CodeInput{Language: "cpp17", Source: "int main(){}"}

func (r *judgeRig) claim(t *testing.T) *judgeapi.Claim {
	t.Helper()
	// Exactly the kind list a v2.1.1 worker sends.
	c, err := r.jobs.Claim(context.Background(), judgeapi.ClaimRequest{
		Kinds: []string{judgeapi.KindValidate, judgeapi.KindGenerate, judgeapi.KindGenerateInputs, judgeapi.KindSubmit, judgeapi.KindRun}, Worker: "w"})
	if err != nil || c == nil {
		t.Fatalf("claim: %v %v", c, err)
	}
	return c
}

// finishSubmit reports a verdict per test index (default AC) and closes.
func (r *judgeRig) finishSubmit(t *testing.T, c *judgeapi.Claim, verdicts map[int]string) {
	t.Helper()
	var pl judgeapi.SubmitPayload
	if err := json.Unmarshal(c.Payload, &pl); err != nil {
		t.Fatal(err)
	}
	rep := judgeapi.Report{JobID: c.JobID, Lease: c.Lease, Final: true,
		Compile: []judgeapi.CompileResult{{Role: judgeapi.RoleProgram, Verdict: "OK"}}}
	for _, tt := range pl.Tests {
		v := "AC"
		if o, ok := verdicts[tt.Idx]; ok {
			v = o
		}
		if v == "skip" {
			continue
		}
		rep.Results = append(rep.Results, judgeapi.TestResult{Idx: tt.Idx, Role: judgeapi.RoleProgram, Verdict: v, TimeMS: 5})
	}
	if err := r.jobs.Report(context.Background(), rep); err != nil {
		t.Fatal(err)
	}
}

func (r *judgeRig) row(t *testing.T, id int64) (verdict string, failing int, solved bool) {
	t.Helper()
	var v sql.NullString
	var f sql.NullInt64
	var s int
	if err := r.svc.DB.QueryRow("SELECT verdict, failing_test, solved FROM battle_submissions WHERE id = ?", id).Scan(&v, &f, &s); err != nil {
		t.Fatal(err)
	}
	return v.String, int(f.Int64), s == 1
}

func TestSubmitQueuesBattleJobWithNoReveal(t *testing.T) {
	ctx := context.Background()
	r := newJudgeRig(t)
	v, err := r.svc.Submit(ctx, r.code, 1, 1, cpp)
	if err != nil {
		t.Fatal(err)
	}
	var kind, handler string
	var prio int
	var contest sql.NullInt64
	var payload string
	if err := r.svc.DB.QueryRow(`SELECT j.kind, j.handler, j.priority, j.contest_id, j.payload FROM battle_submissions s JOIN jobs j ON j.id = s.job_id WHERE s.id = ?`, v.ID).
		Scan(&kind, &handler, &prio, &contest, &payload); err != nil {
		t.Fatal(err)
	}
	if kind != "submit" || handler != HandlerSubmit || prio != jobs.PracticePriority || contest.Valid {
		t.Fatalf("job = %s %s %d %v", kind, handler, prio, contest)
	}
	var pl judgeapi.SubmitPayload
	json.Unmarshal([]byte(payload), &pl)
	if pl.SubmissionID != 0 || pl.Reveal || len(pl.Tests) == 0 {
		t.Fatalf("payload id %d reveal %v tests %d", pl.SubmissionID, pl.Reveal, len(pl.Tests))
	}
	if v.State != "queued" || v.Verdict != "" {
		t.Fatalf("view %+v", v)
	}
}

func TestBattleClaimFinishesThroughHandler(t *testing.T) {
	ctx := context.Background()
	r := newJudgeRig(t)
	v, _ := r.svc.Submit(ctx, r.code, 1, 1, cpp)
	c := r.claim(t)
	if c.Kind != judgeapi.KindSubmit {
		t.Fatalf("wire kind %q, want submit", c.Kind)
	}
	r.finishSubmit(t, c, nil)
	verdict, _, solved := r.row(t, v.ID)
	if verdict != "AC" || !solved {
		t.Fatalf("verdict %q solved %v", verdict, solved)
	}
	if r.base.checked == 0 {
		t.Fatal("CheckReport did not delegate to the base kind")
	}
	if got, _ := r.svc.Submission(ctx, v.ID, 1); got.State != "done" || !got.Solved {
		t.Fatalf("view after judging: %+v", got)
	}
}

func TestWrongSubmissionNamesFailingTestOnly(t *testing.T) {
	ctx := context.Background()
	r := newJudgeRig(t)
	v, _ := r.svc.Submit(ctx, r.code, 1, 1, cpp)
	c := r.claim(t)
	var pl judgeapi.SubmitPayload
	json.Unmarshal(c.Payload, &pl)
	hidden := 0
	for _, tt := range pl.Tests {
		if !tt.Sample {
			hidden = tt.Idx
			break
		}
	}
	r.finishSubmit(t, c, map[int]string{hidden: "WA"})
	verdict, failing, solved := r.row(t, v.ID)
	if verdict != "WA" || failing != hidden || solved {
		t.Fatalf("verdict %q failing %d solved %v", verdict, failing, solved)
	}
	got, _ := r.svc.Submission(ctx, v.ID, 1)
	b, _ := json.Marshal(got)
	for _, banned := range []string{"expected", "input_sha", "output_sha"} {
		if bytes.Contains(b, []byte(banned)) {
			t.Errorf("submit view carries %q: %s", banned, b)
		}
	}
	if got.Results != nil {
		t.Error("a Submit view carries per-test results")
	}
}

func TestSecondPendingSubmitRefused(t *testing.T) {
	ctx := context.Background()
	r := newJudgeRig(t)
	if _, err := r.svc.Submit(ctx, r.code, 1, 1, cpp); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Submit(ctx, r.code, 1, 1, cpp); !errors.Is(err, ErrSubmitPending) {
		t.Fatalf("second submit: %v", err)
	}
	// Another player is not held up.
	if _, err := r.svc.Submit(ctx, r.code, 1, 2, cpp); err != nil {
		t.Fatalf("other player: %v", err)
	}
}

func TestSubmitAfterEndsAtRefusedInTransaction(t *testing.T) {
	ctx := context.Background()
	r := newJudgeRig(t)
	r.advance(31 * time.Minute) // the sweep has not run: the room still says running
	if state, _ := r.state(t, 1); state != "running" {
		t.Fatalf("room state %s", state)
	}
	if _, err := r.svc.Submit(ctx, r.code, 1, 1, cpp); !errors.Is(err, ErrTimeUp) {
		t.Fatalf("submit after the end: %v", err)
	}
	var n int
	r.svc.DB.QueryRow("SELECT count(*) FROM battle_submissions").Scan(&n)
	var j int
	r.svc.DB.QueryRow("SELECT count(*) FROM jobs WHERE handler IS NOT NULL").Scan(&j)
	if n != 0 || j != 0 {
		t.Fatalf("rows written after the end: %d submissions, %d jobs", n, j)
	}
}

func TestPinnedRevisionUsedAfterEdit(t *testing.T) {
	ctx := context.Background()
	r := newJudgeRig(t)
	// The organiser edits the problem mid-battle: new limits, new content.
	if _, err := r.svc.DB.Exec(`UPDATE problems SET time_limit_ms = 7777, title = 'Changed', content_hash = 'edited' WHERE id = ?`, r.pid); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Submit(ctx, r.code, 1, 1, cpp); err != nil {
		t.Fatal(err)
	}
	var payload string
	r.svc.DB.QueryRow("SELECT payload FROM jobs WHERE handler = ?", HandlerSubmit).Scan(&payload)
	var pl judgeapi.SubmitPayload
	json.Unmarshal([]byte(payload), &pl)
	if pl.TimeLimitMS != 1000 {
		t.Fatalf("time limit %d, want the pinned revision's 1000", pl.TimeLimitMS)
	}
}

func TestRunUsesSamplesOnly(t *testing.T) {
	ctx := context.Background()
	r := newJudgeRig(t)
	v, err := r.svc.Run(ctx, r.code, 1, 1, cpp)
	if err != nil {
		t.Fatal(err)
	}
	var payload, handler string
	r.svc.DB.QueryRow("SELECT payload, handler FROM jobs WHERE handler = ?", HandlerRun).Scan(&payload, &handler)
	var pl judgeapi.RunPayload
	json.Unmarshal([]byte(payload), &pl)
	if pl.SubmissionID != 0 || len(pl.Inputs) != 2 {
		t.Fatalf("run payload id %d inputs %d, want 0 and the 2 samples", pl.SubmissionID, len(pl.Inputs))
	}
	if _, err := r.svc.Run(ctx, r.code, 1, 1, cpp); !errors.Is(err, ErrRunPending) {
		t.Fatalf("second run: %v", err)
	}
	c := r.claim(t)
	rep := judgeapi.Report{JobID: c.JobID, Lease: c.Lease, Final: true,
		Compile: []judgeapi.CompileResult{{Role: judgeapi.RoleProgram, Verdict: "OK"}}}
	for _, in := range pl.Inputs {
		rep.Results = append(rep.Results, judgeapi.TestResult{Idx: in.Idx, Role: judgeapi.RoleProgram, Verdict: "AC", Output: "3\n"})
	}
	if err := r.jobs.Report(ctx, rep); err != nil {
		t.Fatal(err)
	}
	got, _ := r.svc.Submission(ctx, v.ID, 1)
	if got.State != "done" || len(got.Results) != 2 || got.Results[0].Label != "Example 1" || got.Results[0].Expected == nil {
		t.Fatalf("run view: %+v", got)
	}
	// A run never solves anything.
	if got.Solved {
		t.Error("a Run solved a problem")
	}
	// After the 2 second gap a new run is accepted.
	r.advance(3 * time.Second)
	if _, err := r.svc.Run(ctx, r.code, 1, 1, cpp); err != nil {
		t.Fatalf("run after the first finished: %v", err)
	}
}

func TestFailedJobBecomesJudgeError(t *testing.T) {
	ctx := context.Background()
	r := newJudgeRig(t)
	v, _ := r.svc.Submit(ctx, r.code, 1, 1, cpp)
	c := r.claim(t)
	if err := r.jobs.Report(ctx, judgeapi.Report{JobID: c.JobID, Lease: c.Lease, Fatal: "sandbox broke"}); err != nil {
		t.Fatal(err)
	}
	verdict, _, solved := r.row(t, v.ID)
	if verdict != VerdictJudgeError || solved {
		t.Fatalf("verdict %q solved %v", verdict, solved)
	}
	// The player may submit again.
	if _, err := r.svc.Submit(ctx, r.code, 1, 1, cpp); err != nil {
		t.Fatalf("submit after a judge error: %v", err)
	}
}

func TestJobFinishingAfterJudgeErrorChangesNothing(t *testing.T) {
	ctx := context.Background()
	r := newJudgeRig(t)
	v, _ := r.svc.Submit(ctx, r.code, 1, 1, cpp)
	c := r.claim(t)
	// The battle ends; 31 minutes later the sweep gives up on the Submit.
	r.advance(31 * time.Minute)
	if err := r.svc.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	r.advance(31 * time.Minute)
	if err := r.svc.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	verdict, _, _ := r.row(t, v.ID)
	if verdict != VerdictJudgeError {
		t.Fatalf("after the sweep: %q", verdict)
	}
	r.finishSubmit(t, c, nil)
	verdict, _, solved := r.row(t, v.ID)
	if verdict != VerdictJudgeError || solved {
		t.Fatalf("late job changed the row: %q solved %v", verdict, solved)
	}
}

func TestSweepKeepsRecentUnjudgedSubmit(t *testing.T) {
	ctx := context.Background()
	r := newJudgeRig(t)
	v, _ := r.svc.Submit(ctx, r.code, 1, 1, cpp)
	r.advance(31 * time.Minute) // the room ends by the timer
	if err := r.svc.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if verdict, _, _ := r.row(t, v.ID); verdict != "" {
		t.Fatalf("judge error after 1 minute: %q", verdict)
	}
}

func TestOnlyPlayersWhoMayPlay(t *testing.T) {
	ctx := context.Background()
	r := newJudgeRig(t)
	if _, err := r.svc.Submit(ctx, r.code, 1, 3, cpp); !errors.Is(err, ErrNotPlayer) {
		t.Fatalf("outsider: %v", err)
	}
	if _, err := r.svc.Submit(ctx, r.code, 9, 1, cpp); !errors.Is(err, ErrNoProblem) {
		t.Fatalf("bad position: %v", err)
	}
	if _, err := r.svc.GiveUp(ctx, r.code, 2); err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]func() error{
		"submit": func() error { _, err := r.svc.Submit(ctx, r.code, 1, 2, cpp); return err },
		"run":    func() error { _, err := r.svc.Run(ctx, r.code, 1, 2, cpp); return err },
		"draft":  func() error { return r.svc.SaveDraft(ctx, r.code, 1, 2, "cpp17", "x") },
	} {
		if err := f(); !errors.Is(err, ErrGaveUp) {
			t.Errorf("%s after giving up: %v", name, err)
		}
	}
	if err := r.svc.SaveDraft(ctx, r.code, 1, 1, "cpp17", "int x;"); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.SaveDraft(ctx, r.code, 1, 1, "cpp17", "int y;"); err != nil {
		t.Fatal(err)
	}
	var n int
	var src string
	r.svc.DB.QueryRow("SELECT count(*), max(source) FROM battle_drafts").Scan(&n, &src)
	if n != 1 || src != "int y;" {
		t.Fatalf("drafts: %d %q", n, src)
	}
}

func TestSubmissionVisibleToAuthorOnly(t *testing.T) {
	ctx := context.Background()
	r := newJudgeRig(t)
	v, _ := r.svc.Submit(ctx, r.code, 1, 1, cpp)
	if _, err := r.svc.Submission(ctx, v.ID, 2); !errors.Is(err, ErrNoSubmission) {
		t.Fatalf("other player: %v", err)
	}
}

func TestPurgeAfterThirtyDays(t *testing.T) {
	ctx := context.Background()
	r := newJudgeRig(t)
	v, _ := r.svc.Submit(ctx, r.code, 1, 1, cpp)
	c := r.claim(t)
	r.finishSubmit(t, c, nil)
	if err := r.svc.SaveDraft(ctx, r.code, 1, 1, "cpp17", "draft"); err != nil {
		t.Fatal(err)
	}
	r.advance(31 * time.Minute)
	if err := r.svc.Sweep(ctx); err != nil { // the room ends
		t.Fatal(err)
	}
	r.advance(29 * 24 * time.Hour)
	r.svc.purged = time.Time{}
	if err := r.svc.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	var src string
	var drafts int
	var payload string
	r.svc.DB.QueryRow("SELECT source FROM battle_submissions WHERE id = ?", v.ID).Scan(&src)
	r.svc.DB.QueryRow("SELECT count(*) FROM battle_drafts").Scan(&drafts)
	r.svc.DB.QueryRow("SELECT payload FROM jobs WHERE handler = ?", HandlerSubmit).Scan(&payload)
	if src == "" || drafts != 1 || payload == "{}" {
		t.Fatalf("purged early: source %q drafts %d payload %q", src, drafts, payload)
	}
	r.advance(2 * 24 * time.Hour)
	r.svc.purged = time.Time{}
	if err := r.svc.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	r.svc.DB.QueryRow("SELECT source FROM battle_submissions WHERE id = ?", v.ID).Scan(&src)
	r.svc.DB.QueryRow("SELECT count(*) FROM battle_drafts").Scan(&drafts)
	r.svc.DB.QueryRow("SELECT payload FROM jobs WHERE handler = ?", HandlerSubmit).Scan(&payload)
	if src != "" || drafts != 0 || payload != "{}" {
		t.Fatalf("not purged after 30 days: source %q drafts %d payload %q", src, drafts, payload)
	}
	var verdict string
	r.svc.DB.QueryRow("SELECT verdict FROM battle_submissions WHERE id = ?", v.ID).Scan(&verdict)
	if verdict != "AC" {
		t.Errorf("purge changed the verdict to %q", verdict)
	}
}
