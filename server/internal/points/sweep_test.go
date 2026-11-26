package points

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/contests"
)

func wantAward(t *testing.T, r *rig, contest, user int64, place, field, points int) {
	t.Helper()
	a, ok := r.award(contest, user)
	if !ok {
		t.Fatalf("user %d has no award in contest %d", user, contest)
	}
	if a.Place != place || a.Field != field || a.Points != points {
		t.Errorf("user %d: place %d of %d, %d points; want place %d of %d, %d points", user, a.Place, a.Field, a.Points, place, field, points)
	}
}

// Three students: 2 first (100), 3 second (55), 4 third (10).
func threeStudents(r *rig, c int64) {
	r.submit(c, 2, 100, 10, false)
	r.submit(c, 3, 60, 20, false)
	r.submit(c, 4, 30, 30, false)
}

// While a held board has not been revealed to students, nobody gets points,
// however long after the end the sweep runs.
func TestNoAwardBeforeReveal(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, true)
	threeStudents(r, c)
	for _, min := range []int{60, 100, 125, 200, 1000} {
		r.sweepAt(min)
		if n := r.awards(c); n != 0 || r.hasFinal(c) {
			t.Fatalf("minute %d: %d awards, finals row %v before the reveal", min, n, r.hasFinal(c))
		}
	}
	*r.now = at(1000)
	r.reveal(c)
	r.sweepAt(1001)
	wantAward(t, r, c, 2, 1, 3, 100)
	wantAward(t, r, c, 3, 2, 3, 55)
	wantAward(t, r, c, 4, 3, 3, 10)
	if !r.hasFinal(c) {
		t.Error("no finals row after the reveal")
	}
}

// Not held: points arrive when the contest is over for everyone, not
// before, and a personal extension keeps it open.
func TestNoAwardWhileAnyoneStillHasTime(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	threeStudents(r, c)
	r.extend(c, 4, 30)
	r.sweepAt(60)
	r.sweepAt(125)
	if r.awards(c) != 0 {
		t.Fatal("awards while a student has an extension running")
	}
	r.sweepAt(151)
	if r.awards(c) != 3 {
		t.Fatalf("%d awards once everyone is done, want 3", r.awards(c))
	}
}

// A rejudge that lowers the board changes nothing stored for the students it
// lowers: points, place and field come from the one calculation that earned
// them.
func TestAwardNeverDrops(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	threeStudents(r, c)
	r.sweepAt(125)
	wantAward(t, r, c, 2, 1, 3, 100)
	wantAward(t, r, c, 3, 2, 3, 55)

	// The rejudge puts student 2 near the bottom and student 3 at nothing.
	r.rejudge(c, 2, 5)
	r.rejudge(c, 3, 0)
	r.sweepAt(130)
	wantAward(t, r, c, 2, 1, 3, 100)
	wantAward(t, r, c, 3, 2, 3, 55)
	// Student 4 now leads and earns the higher award.
	wantAward(t, r, c, 4, 1, 3, 100)
	for u := int64(2); u <= 4; u++ {
		if a, _ := r.award(c, u); a.Removed {
			t.Errorf("user %d lost an award to a rejudge", u)
		}
	}
}

// A late extension after the contest was final moves nothing: the finals
// row keeps it final, and nothing is removed.
func TestExtensionAfterFinalRemovesNothing(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	threeStudents(r, c)
	r.sweepAt(125)
	r.extend(c, 3, 60)
	r.sweepAt(130)
	if n := r.awards(c); n != 3 {
		t.Fatalf("%d awards after the extension, want 3", n)
	}
	for u := int64(2); u <= 4; u++ {
		if a, _ := r.award(c, u); a.Removed {
			t.Errorf("user %d lost an award to an extension", u)
		}
	}
	// The extended student improves: a higher result counts, a lower never.
	r.submit(c, 3, 100, 150, false)
	r.sweepAt(200)
	if a, _ := r.award(c, 3); a.Points < 55 {
		t.Errorf("award fell to %d", a.Points)
	}
}

// A better result later replaces the stored award as a whole: points, place
// and field.
func TestHigherAwardReplacesWholeRow(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	threeStudents(r, c)
	r.sweepAt(125)
	r.rejudge(c, 4, 90) // 4 now beats 3: place 2 of 3, 55 points
	r.sweepAt(130)
	wantAward(t, r, c, 4, 2, 3, 55)
	wantAward(t, r, c, 3, 2, 3, 55) // 3 is third now, and keeps its place 2 of 3 and 55
}

// A smaller or empty field never removes anyone.
func TestShrunkenFieldNeverRemoves(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	threeStudents(r, c)
	r.sweepAt(125)
	r.exec(`DELETE FROM submissions WHERE contest_id = ?`, c)
	r.cs.Invalidate(c)
	r.sweepAt(130)
	if n := r.awards(c); n != 3 {
		t.Fatalf("%d awards after the field emptied, want 3", n)
	}
	for u := int64(2); u <= 4; u++ {
		if a, _ := r.award(c, u); a.Removed {
			t.Errorf("user %d lost the award when the field emptied", u)
		}
	}
}

// An integrity exclusion marks the award removed with its reason, and the
// reversal restores it.
func TestExclusionAndReversal(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	threeStudents(r, c)
	r.sweepAt(125)
	r.exclude(c, 2)
	r.sweepAt(130)
	if a, _ := r.award(c, 2); !a.Removed || a.Reason != "integrity" || a.Points != 100 {
		t.Errorf("excluded student's award %+v", a)
	}
	// The others move up now that 2 is out of the field; 4 keeps 10.
	wantAward(t, r, c, 3, 1, 2, 100)
	wantAward(t, r, c, 4, 3, 3, 10)
	r.reverse(c, 2)
	r.sweepAt(135)
	if a, _ := r.award(c, 2); a.Removed || a.Reason != "" || a.Points != 100 || a.Place != 1 || a.Field != 3 {
		t.Errorf("reversed student's award %+v", a)
	}
}

// An exclusion of a student who has no award yet leaves no row behind.
func TestExclusionWithoutAwardMakesNoRow(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	threeStudents(r, c)
	r.exclude(c, 4)
	r.sweepAt(125)
	if _, ok := r.award(c, 4); ok {
		t.Error("an excluded student got a row")
	}
	wantAward(t, r, c, 3, 2, 2, 10)
}

// Opening the contest, or only practising, is not taking part.
func TestOpenedWithoutSubmitGetsNothing(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	r.submit(c, 2, 100, 10, false)
	r.opened(c, 3)
	r.submit(c, 4, 80, 200, true)
	r.sweepAt(125)
	if r.awards(c) != 1 {
		t.Fatalf("%d awards, want 1", r.awards(c))
	}
	wantAward(t, r, c, 2, 1, 1, 100)
	if _, ok := r.award(c, 3); ok {
		t.Error("a student who only opened the contest got an award")
	}
	if _, ok := r.award(c, 4); ok {
		t.Error("a student who only practised got an award")
	}
}

func TestUngradedContestGetsNothing(t *testing.T) {
	r := newRig(t)
	c := r.contest(false, false)
	threeStudents(r, c)
	r.sweepAt(125)
	if r.awards(c) != 0 || r.hasFinal(c) {
		t.Error("an ungraded contest earned points")
	}
}

// Finality is written while another contest is still running.
func TestFinalityWhileAContestIsInProgress(t *testing.T) {
	r := newRig(t)
	old := r.contest(true, false)
	threeStudents(r, old)
	r.live()
	r.sweepAt(200)
	if !r.hasFinal(old) {
		t.Fatal("finality was not recorded while another contest was running")
	}
	if r.awards(old) != 3 {
		t.Fatalf("%d awards, want 3", r.awards(old))
	}
}

func TestAtMostOneContestPerRunWhileAContestRuns(t *testing.T) {
	r := newRig(t)
	var finals []int64
	for i := 0; i < 3; i++ {
		c := r.contest(true, false)
		threeStudents(r, c)
		finals = append(finals, c)
	}
	r.live()
	r.sweepAt(200)
	if n := r.pts.Computed(); n != 1 {
		t.Fatalf("%d contests computed in one run while a contest was running, want 1", n)
	}
	for i := 2; i <= 3; i++ {
		r.sweepAt(200 + i)
	}
	for _, c := range finals {
		if r.awards(c) != 3 {
			t.Errorf("contest %d has %d awards after three runs, want 3", c, r.awards(c))
		}
		if !r.hasFinal(c) {
			t.Errorf("contest %d has no finals row", c)
		}
	}
	if n := r.pts.Computed(); n != 3 {
		t.Errorf("%d computes in total, want 3", n)
	}
}

// slowSource advances the shared clock for every contest read, standing in
// for a slow board.
type slowSource struct {
	Source
	now *time.Time
	by  time.Duration
}

func (s slowSource) GradedResult(ctx context.Context, id int64) (*contests.GradedResult, error) {
	*s.now = s.now.Add(s.by)
	return s.Source.GradedResult(ctx, id)
}

// With no contest running, a run stops at its time budget and the next run
// picks up the rest without repeating any.
func TestCappedRunResumes(t *testing.T) {
	r := newRig(t)
	var cs []int64
	for i := 0; i < 4; i++ {
		c := r.contest(true, false)
		threeStudents(r, c)
		cs = append(cs, c)
	}
	// Each contest read costs 8 seconds of the clock; the budget is 20.
	r.pts.Contests = slowSource{r.cs, r.now, 8 * time.Second}
	r.sweepAt(200)
	if first := r.pts.Computed(); first != 3 {
		t.Fatalf("first run computed %d contests, want 3 (budget 20 s at 8 s each)", first)
	}
	r.sweepAt(210)
	for _, c := range cs {
		if r.awards(c) != 3 {
			t.Errorf("contest %d has %d awards after the second run, want 3", c, r.awards(c))
		}
	}
	if n := r.pts.Computed(); n != 4 {
		t.Errorf("%d computes after the resume, want 4 (none repeated)", n)
	}
}

// After a start, every graded contest is visited once; a run with nothing
// changed visits none.
func TestBootVisitsEveryGradedContestOnce(t *testing.T) {
	r := newRig(t)
	for i := 0; i < 3; i++ {
		threeStudents(r, r.contest(true, false))
	}
	r.sweepAt(200)
	if r.pts.Computed() != 3 {
		t.Fatalf("first run computed %d, want 3", r.pts.Computed())
	}
	r.sweepAt(205)
	if r.pts.Computed() != 3 {
		t.Fatalf("a quiet run computed again: %d", r.pts.Computed())
	}
	fresh := &Service{DB: r.db, Contests: r.cs, Now: r.pts.Now, Budget: 20 * time.Second}
	*r.now = at(210)
	if err := fresh.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fresh.Computed() != 3 {
		t.Fatalf("after boot computed %d, want 3", fresh.Computed())
	}
	if err := fresh.Sweep(context.Background()); err != nil || fresh.Computed() != 3 {
		t.Fatalf("second run after boot computed %d (%v)", fresh.Computed(), err)
	}
}

// A boot between the end and the reveal gives no points before the reveal
// and the right ones after.
func TestBootInTheMiddle(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, true)
	threeStudents(r, c)
	r.sweepAt(125)
	fresh := &Service{DB: r.db, Contests: r.cs, Now: r.pts.Now, Budget: 20 * time.Second}
	*r.now = at(300)
	if err := fresh.Sweep(context.Background()); err != nil || r.awards(c) != 0 {
		t.Fatalf("before the reveal: %d awards (%v)", r.awards(c), err)
	}
	r.reveal(c)
	*r.now = at(301)
	if err := fresh.Sweep(context.Background()); err != nil || r.awards(c) != 3 {
		t.Fatalf("after the reveal: %d awards (%v)", r.awards(c), err)
	}
}

// With points switched off the sweep does nothing and keeps every award.
func TestSweepStopsWhileOff(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	threeStudents(r, c)
	r.sweepAt(125)
	ctx := context.Background()
	if err := r.pts.SetOn(ctx, false); err != nil {
		t.Fatal(err)
	}
	r.rejudge(c, 4, 200)
	before := r.pts.Computed()
	r.sweepAt(200)
	if r.pts.Computed() != before {
		t.Error("the sweep computed while points were off")
	}
	wantAward(t, r, c, 4, 3, 3, 10)
	if err := r.pts.SetOn(ctx, true); err != nil {
		t.Fatal(err)
	}
	r.sweepAt(205)
	// Student 4 ties student 2 on total but got there later: place 2 of 3.
	wantAward(t, r, c, 4, 2, 3, 55)
}

// A run that computes logs one line saying how many contests and whether a
// contest was in progress, so an operator can check the one-per-run rule
// during an exam from the server log. A run that computes nothing is quiet.
func TestSweepLogsWhatItComputed(t *testing.T) {
	r := newRig(t)
	var buf bytes.Buffer
	r.pts.Log = slog.New(slog.NewTextHandler(&buf, nil))
	for i := 0; i < 2; i++ {
		c := r.contest(true, false)
		threeStudents(r, c)
	}
	r.live()
	r.sweepAt(200)
	out := buf.String()
	if !strings.Contains(out, `msg="points sweep"`) || !strings.Contains(out, "computed=1") || !strings.Contains(out, "contest_in_progress=true") {
		t.Fatalf("log %q", out)
	}
	r.sweepAt(201)
	buf.Reset()
	r.sweepAt(202)
	if strings.Contains(buf.String(), "points sweep") {
		t.Errorf("a run that computed nothing logged %q", buf.String())
	}
}
