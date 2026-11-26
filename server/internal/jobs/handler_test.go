package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/judgeapi"
)

const (
	hSubmit = "alt_submit"
	hRun    = "alt_run"
)

// newHandlers is a queue with the wire kinds submit and run plus two
// handlers that share them. Each has its own echoKind so a test can tell
// which one finished a job.
func newHandlers(t *testing.T) (s *Service, c *clock, wire, alt *echoKind) {
	t.Helper()
	s, c, wire = newService(t)
	alt = &echoKind{}
	s.Kinds = map[string]Kind{
		judgeapi.KindValidate: wire, judgeapi.KindSubmit: wire, judgeapi.KindRun: wire,
		hSubmit: alt, hRun: alt,
	}
	return s, c, wire, alt
}

func addAs(t *testing.T, s *Service, kind, handler string, priority int) int64 {
	t.Helper()
	ctx := context.Background()
	tx, _ := s.DB.BeginTx(ctx, nil)
	id, err := s.EnqueueAs(ctx, tx, kind, handler, priority, map[string]int{"p": priority}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestEnqueueAsRefusesUnknownHandler(t *testing.T) {
	s, _, _, _ := newHandlers(t)
	tx, _ := s.DB.BeginTx(context.Background(), nil)
	defer tx.Rollback()
	if _, err := s.EnqueueAs(context.Background(), tx, judgeapi.KindSubmit, "nope", PracticePriority, 1, 0); err == nil {
		t.Fatal("unregistered handler was accepted")
	}
	if _, err := s.EnqueueAs(context.Background(), tx, "nope", hSubmit, PracticePriority, 1, 0); err == nil {
		t.Fatal("unregistered wire kind was accepted")
	}
}

func TestHandlerJobClaimedAsWireKindAndFinishedByHandler(t *testing.T) {
	s, _, wire, alt := newHandlers(t)
	ctx := context.Background()
	var seen []string
	s.OnChange = func(_ int64, kind string, _ int64, _ bool) { seen = append(seen, kind) }
	id := addAs(t, s, judgeapi.KindSubmit, hSubmit, PracticePriority)
	c := claimKinds(t, s, judgeapi.KindSubmit)
	if c == nil || c.JobID != id || c.Kind != judgeapi.KindSubmit {
		t.Fatalf("claim = %+v, want job %d with wire kind submit", c, id)
	}
	if err := s.Report(ctx, judgeapi.Report{JobID: id, Lease: c.Lease, Final: true}); err != nil {
		t.Fatal(err)
	}
	if alt.finished != 1 || wire.finished != 0 {
		t.Fatalf("finished alt %d wire %d, want 1 and 0", alt.finished, wire.finished)
	}
	for _, k := range seen {
		if k != hSubmit {
			t.Fatalf("hook saw kind %q, want %q (all: %v)", k, hSubmit, seen)
		}
	}
	if len(seen) != 2 {
		t.Fatalf("hook calls = %v, want claim and close", seen)
	}
}

func TestStatsAndFinishedSeeHandler(t *testing.T) {
	s, _, _, _ := newHandlers(t)
	ctx := context.Background()
	addAs(t, s, judgeapi.KindSubmit, hSubmit, PracticePriority)
	addAs(t, s, judgeapi.KindRun, hRun, PracticePriority)
	st, err := s.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Kinds[hSubmit].Queued != 1 || st.Kinds[hRun].Queued != 1 || st.Kinds[judgeapi.KindSubmit].Queued != 0 {
		t.Fatalf("queued by kind = %+v", st.Kinds)
	}
	c := claimKinds(t, s, judgeapi.KindSubmit)
	st, _ = s.Stats(ctx)
	if len(st.LeasedJobs) != 1 || st.LeasedJobs[0].Kind != hSubmit || st.Kinds[hSubmit].Leased != 1 {
		t.Fatalf("leased = %+v %+v", st.LeasedJobs, st.Kinds[hSubmit])
	}
	if err := s.Report(ctx, judgeapi.Report{JobID: c.JobID, Lease: c.Lease, Final: true}); err != nil {
		t.Fatal(err)
	}
	st, _ = s.Stats(ctx)
	if st.Kinds[hSubmit].FinishedLastMinute != 1 || st.Kinds[judgeapi.KindSubmit].FinishedLastMinute != 0 {
		t.Fatalf("finished = %+v", st.Kinds)
	}
	if st.SubmitsJudged != 0 {
		t.Fatalf("handler job counted in submit latency: %d", st.SubmitsJudged)
	}
}

func TestSweepFailsHandlerJobThroughHandler(t *testing.T) {
	for _, kind := range []string{judgeapi.KindSubmit, judgeapi.KindRun} {
		for _, reason := range []string{"deadline", "attempts"} {
			t.Run(kind+"_"+reason, func(t *testing.T) {
				s, c, wire, alt := newHandlers(t)
				ctx := context.Background()
				h := hSubmit
				if kind == judgeapi.KindRun {
					h = hRun
				}
				var seen []string
				s.OnChange = func(_ int64, k string, _ int64, _ bool) { seen = append(seen, k) }
				id := addAs(t, s, kind, h, PracticePriority)
				for i := 0; i < MaxAttempts; i++ {
					if cl := claimKinds(t, s, kind); cl == nil {
						t.Fatal("no claim")
					}
					if reason == "deadline" {
						break
					}
					c.t = c.t.Add(LeaseTTL + time.Second)
					if i < MaxAttempts-1 {
						if _, _, err := s.Sweep(ctx); err != nil {
							t.Fatal(err)
						}
					}
				}
				if reason == "deadline" {
					c.t = c.t.Add(11 * time.Minute)
				}
				seen = nil
				_, failed, err := s.Sweep(ctx)
				if err != nil || failed != 1 {
					t.Fatalf("sweep failed %d err %v", failed, err)
				}
				j, _ := s.Get(ctx, id)
				if j.State != Failed {
					t.Fatalf("state %s", j.State)
				}
				_ = wire
				_ = alt
				for _, k := range seen {
					if k != h {
						t.Fatalf("sweep hook kind %q, want %q", k, h)
					}
				}
				if len(seen) == 0 {
					t.Fatal("sweep did not call the hook")
				}
			})
		}
	}
}

func TestContestClaimsFirst(t *testing.T) {
	s, _, _, _ := newHandlers(t)
	addAs(t, s, judgeapi.KindSubmit, hSubmit, PracticePriority)
	contestJob := add(t, s, judgeapi.KindSubmit, 20, 0)
	if c := claimKinds(t, s, judgeapi.KindSubmit, judgeapi.KindRun); c.JobID != contestJob {
		t.Fatalf("claimed %d, want the priority 20 job %d", c.JobID, contestJob)
	}
}

func TestRejudgeNotStarved(t *testing.T) {
	s, _, _, _ := newHandlers(t)
	for i := 0; i < 5; i++ {
		addAs(t, s, judgeapi.KindSubmit, hSubmit, PracticePriority)
	}
	rejudge := add(t, s, judgeapi.KindSubmit, 50, 0)
	if c := claimKinds(t, s, judgeapi.KindSubmit); c.JobID != rejudge {
		t.Fatalf("claimed %d, want the rejudge %d", c.JobID, rejudge)
	}
}

func TestHandlerRunDoesNotSetLastRun(t *testing.T) {
	s, _, _, _ := newHandlers(t)
	kinds := []string{judgeapi.KindSubmit, judgeapi.KindRun}
	addAs(t, s, judgeapi.KindRun, hRun, 10)
	other := add(t, s, judgeapi.KindRun, 11, 0)
	sub := add(t, s, judgeapi.KindSubmit, 40, 0)
	if c := claimKinds(t, s, kinds...); c == nil {
		t.Fatal("no claim")
	}
	// A plain Run claimed right after must still beat the submit: the
	// handler Run left lastRun unset.
	if c := claimKinds(t, s, kinds...); c.JobID != other {
		t.Fatalf("second claim %d, want run %d (not submit %d)", c.JobID, other, sub)
	}
	// Now a plain Run was claimed, so the next claim prefers the submit.
	addAs(t, s, judgeapi.KindRun, hRun, 10)
	if c := claimKinds(t, s, kinds...); c.JobID != sub {
		t.Fatalf("third claim %d, want submit %d", c.JobID, sub)
	}
}

func TestClearPayloads(t *testing.T) {
	s, c, _, _ := newHandlers(t)
	ctx := context.Background()
	old := addAs(t, s, judgeapi.KindSubmit, hSubmit, PracticePriority)
	plain := add(t, s, judgeapi.KindSubmit, 20, 0)
	open := addAs(t, s, judgeapi.KindSubmit, hSubmit, PracticePriority)
	if _, err := s.DB.Exec("UPDATE jobs SET state = 'done', finished_at = ?, summary = 'x' WHERE id IN (?, ?)",
		c.t.Add(-48*time.Hour).UnixMilli(), old, plain); err != nil {
		t.Fatal(err)
	}
	n, err := s.ClearPayloads(ctx, hSubmit, c.t.Add(-24*time.Hour), 10)
	if err != nil || n != 1 {
		t.Fatalf("cleared %d err %v, want 1", n, err)
	}
	var p string
	for id, want := range map[int64]bool{old: true, plain: false, open: false} {
		s.DB.QueryRow("SELECT payload FROM jobs WHERE id = ?", id).Scan(&p)
		if (p == "{}") != want {
			t.Fatalf("job %d payload %q cleared=%v, want %v", id, p, p == "{}", want)
		}
	}
}
