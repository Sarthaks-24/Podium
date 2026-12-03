package contests

import (
	"context"
	"errors"
	"testing"
	"time"
)

func (r *svcRig) ban(t *testing.T, userID int64, scope string, contestID int64) int64 {
	t.Helper()
	var cid any
	if contestID != 0 {
		cid = contestID
	}
	res, err := r.svc.DB.Exec(`INSERT INTO bans (user_id, scope, contest_id, reason, at) VALUES (?, ?, ?, 'test', 0)`, userID, scope, cid)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func (r *svcRig) lift(t *testing.T, id int64) {
	t.Helper()
	if _, err := r.svc.DB.Exec(`UPDATE bans SET lifted_at = 1 WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
}

// A ban closes the student's window at once and lifting it reopens the
// window, which is the same one as before: the personal end never moves.
func TestBanEndsAttemptNow(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	c := r.contest(t, nil)
	*r.now = at(10)
	if err := r.svc.Start(ctx, c, 2, true); err != nil {
		t.Fatal(err)
	}
	before, _ := r.svc.State(ctx, c, 2)
	if !before.Open || before.Ban != nil {
		t.Fatalf("before the ban: %+v", before)
	}
	r.ban(t, 2, "contest", c.ID)
	st, err := r.svc.State(ctx, c, 2)
	if err != nil {
		t.Fatal(err)
	}
	if st.Open || !st.Over || st.Ban == nil {
		t.Errorf("under a ban: open %v over %v ban %v", st.Open, st.Over, st.Ban)
	}
	if other, _ := r.svc.State(ctx, c, 3); other.Ban != nil {
		t.Error("a ban reached another student")
	}
}

func TestLiftReopensAttemptBeforeEnd(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	c := r.contest(t, nil)
	*r.now = at(10)
	r.svc.Start(ctx, c, 2, true)
	before, _ := r.svc.State(ctx, c, 2)
	id := r.ban(t, 2, "contests", 0)
	*r.now = at(20)
	r.lift(t, id)
	st, _ := r.svc.State(ctx, c, 2)
	if !st.Open || st.Over || st.Ban != nil {
		t.Errorf("after the lift: %+v", st)
	}
	if !st.Window.Ends.Equal(before.Window.Ends) {
		t.Errorf("personal end moved: %v to %v", before.Window.Ends, st.Window.Ends)
	}
}

func TestContestBanRefusesStart(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	c := r.contest(t, nil)
	other := r.contest(t, nil)
	*r.now = at(10)
	r.ban(t, 2, "contest", c.ID)
	if err := r.svc.Start(ctx, c, 2, true); !errors.Is(err, ErrBanned) {
		t.Errorf("start under a contest ban: %v", err)
	}
	var n int
	r.svc.DB.QueryRow("SELECT count(*) FROM contest_starts WHERE user_id = 2").Scan(&n)
	if n != 0 {
		t.Errorf("%d start rows written", n)
	}
	if err := r.svc.Start(ctx, other, 2, true); err != nil {
		t.Errorf("start in another contest: %v", err)
	}
}

func TestContestsBanCoversPracticeAfterEnd(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	c := r.contest(t, nil)
	*r.now = at(500)
	open := func() bool {
		st, err := r.svc.State(ctx, c, 2)
		if err != nil {
			t.Fatal(err)
		}
		return c.PracticeOpen(st, *r.now)
	}
	if !open() {
		t.Fatal("practice should be open after every window closed")
	}
	id := r.ban(t, 2, "contests", 0)
	if open() {
		t.Error("practice open under a contests ban")
	}
	r.lift(t, id)
	if !open() {
		t.Error("practice closed after the lift")
	}
	// An expired ban allows.
	r.svc.DB.Exec(`INSERT INTO bans (user_id, scope, reason, at, until) VALUES (2, 'site', 'x', 0, ?)`, at(100).UnixMilli())
	if !open() {
		t.Error("practice closed by an expired ban")
	}
}

// TestBanHidesProblemsAndEditorial: a ban closes the window, and a closed
// window normally shows the problems; a banned student must not see them
// (the student state "Banned" is refused), nor the editorial.
func TestBanHidesProblemsAndEditorial(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	c := r.contest(t, nil)
	c.EditorialPublished, c.Editorial = true, "How to solve it."
	*r.now = at(10)
	r.ban(t, 2, "contest", c.ID)
	st, err := r.svc.State(ctx, c, 2)
	if err != nil {
		t.Fatal(err)
	}
	if c.ProblemsVisible(st, *r.now) {
		t.Error("a banned student who never started can see the problems during the contest")
	}
	if err := r.svc.Start(ctx, c, 3, true); err != nil {
		t.Fatal(err)
	}
	r.ban(t, 3, "contest", c.ID)
	mid, err := r.svc.State(ctx, c, 3)
	if err != nil {
		t.Fatal(err)
	}
	if mid.Ban == nil || c.ProblemsVisible(mid, *r.now) {
		t.Errorf("a student banned mid-contest can see the problems (ban %v)", mid.Ban)
	}
	*r.now = c.Final().Add(time.Hour)
	if st, err = r.svc.State(ctx, c, 2); err != nil {
		t.Fatal(err)
	}
	if c.ProblemsVisible(st, *r.now) || c.EditorialVisible(st, *r.now) {
		t.Error("a banned student can see the problems or the editorial after the contest")
	}
}
