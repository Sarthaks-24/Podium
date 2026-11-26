package points

import (
	"context"
	"errors"
	"testing"

	"github.com/Sarthaks-24/podium/internal/auth"
)

func ownerCtx() context.Context {
	return auth.WithActor(context.Background(), auth.Actor{ID: 1, Email: "owner@college.edu", Role: auth.Owner})
}

func total(t *testing.T, r *rig, user int64) int {
	t.Helper()
	n, err := r.pts.Total(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTotalIsAwardsNotRemovedPlusAdjustments(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	threeStudents(r, c)
	r.sweepAt(125)
	if got := total(t, r, 3); got != 55 {
		t.Fatalf("total %d, want 55", got)
	}
	r.exclude(c, 3)
	r.sweepAt(130)
	if got := total(t, r, 3); got != 0 {
		t.Errorf("total of an excluded student %d, want 0", got)
	}
}

// An owner edit sets the total, is stored as the delta, and survives sweeps.
func TestAdjustmentSurvivesSweeps(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	threeStudents(r, c)
	r.sweepAt(125)
	ch, err := r.pts.SetTotal(ownerCtx(), 3, 80, "Late appeal upheld")
	if err != nil || ch.Before != 55 || ch.After != 80 {
		t.Fatalf("set total: %+v (%v)", ch, err)
	}
	var delta int
	if err := r.db.QueryRow(`SELECT delta FROM contest_points_adjustments WHERE user_id = 3`).Scan(&delta); err != nil || delta != 25 {
		t.Errorf("stored delta %d (%v), want 25", delta, err)
	}
	r.rejudge(c, 3, 0)
	r.sweepAt(130)
	r.sweepAt(140)
	if got := total(t, r, 3); got != 80 {
		t.Errorf("total after sweeps %d, want 80", got)
	}
	var n int
	if err := r.db.QueryRow(`SELECT count(*) FROM site_audit WHERE action = 'points_adjusted'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("site audit rows %d (%v), want 1", n, err)
	}
}

func TestOwnerCannotSetBelowZero(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	threeStudents(r, c)
	r.sweepAt(125)
	if _, err := r.pts.SetTotal(ownerCtx(), 3, -1, "no"); !errors.Is(err, ErrNegativeTotal) {
		t.Fatalf("below zero: %v", err)
	}
	if _, err := r.pts.SetTotal(ownerCtx(), 3, 10, "   "); !errors.Is(err, ErrReasonNeeded) {
		t.Fatalf("no reason: %v", err)
	}
	if _, err := r.pts.SetTotal(ownerCtx(), 1, 10, "the owner is not a student"); !errors.Is(err, ErrNotStudent) {
		t.Fatalf("not a student: %v", err)
	}
	if got := total(t, r, 3); got != 55 {
		t.Errorf("total changed to %d by refused edits", got)
	}
	if _, err := r.pts.SetTotal(ownerCtx(), 3, 0, "reset"); err != nil || total(t, r, 3) != 0 {
		t.Errorf("setting 0: %v total %d", err, total(t, r, 3))
	}
}

// A total that adjustments push below the awards reads as 0, never negative,
// and a later edit measures from the real sum.
func TestShownTotalNeverNegative(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	threeStudents(r, c)
	r.sweepAt(125)
	if _, err := r.pts.SetTotal(ownerCtx(), 4, 0, "reset"); err != nil {
		t.Fatal(err)
	}
	r.exclude(c, 4)
	r.sweepAt(130) // the 10 point award is removed; the -10 adjustment stays
	if got := total(t, r, 4); got != 0 {
		t.Errorf("total %d, want 0", got)
	}
	if _, err := r.pts.SetTotal(ownerCtx(), 4, 20, "restore"); err != nil || total(t, r, 4) != 20 {
		t.Errorf("after restore: %v total %d, want 20", err, total(t, r, 4))
	}
}

func TestMeShowsAwardsAndAdjustments(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	threeStudents(r, c)
	r.sweepAt(125)
	r.exclude(c, 4)
	r.sweepAt(130)
	if _, err := r.pts.SetTotal(ownerCtx(), 3, 70, "bonus round"); err != nil {
		t.Fatal(err)
	}
	me, err := r.pts.Me(context.Background(), 3)
	if err != nil || me.Total != 70 || len(me.Awards) != 1 || me.Awards[0].Place != 2 || me.Awards[0].Field != 3 || me.Awards[0].Title != "Week 1" {
		t.Fatalf("me %+v (%v)", me, err)
	}
	if len(me.Adjustments) != 1 || me.Adjustments[0].Note != "Adjusted by staff" {
		t.Errorf("adjustments %+v", me.Adjustments)
	}
	gone, err := r.pts.Me(context.Background(), 4)
	if err != nil || gone.Total != 0 || len(gone.Awards) != 1 || !gone.Awards[0].Removed || gone.Awards[0].Note != "Removed after integrity review" {
		t.Fatalf("removed award %+v (%v)", gone, err)
	}
}

func TestLeaderboardLeavesHiddenStudentsOff(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	threeStudents(r, c)
	r.sweepAt(125)
	r.exec(`UPDATE users SET leaderboards_hidden = 1 WHERE id = 2`)
	b, err := r.pts.Leaderboard(context.Background(), 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Rows) != 2 || b.Rows[0].Name != "Student 3" || b.Rows[0].Place != 1 || b.Rows[0].Points != 55 || b.Rows[1].Name != "Student 4" || b.Rows[1].Place != 2 {
		t.Errorf("rows %+v", b.Rows)
	}
	if b.Rows[0].Contests != 1 {
		t.Errorf("contests %d", b.Rows[0].Contests)
	}
	if b.Me == nil || b.Me.Place != 1 {
		t.Errorf("me %+v", b.Me)
	}
	hidden, err := r.pts.Leaderboard(context.Background(), 2)
	if err != nil || hidden.Me == nil || hidden.Me.Place != 0 || hidden.Me.Points != 100 {
		t.Errorf("hidden viewer %+v (%v)", hidden.Me, err)
	}
}

func TestLeaderboardTies(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	r.submit(c, 2, 50, 10, false)
	r.submit(c, 3, 50, 10, false)
	r.submit(c, 4, 10, 10, false)
	r.sweepAt(125)
	b, err := r.pts.Leaderboard(context.Background(), 2)
	if err != nil || len(b.Rows) != 3 || b.Rows[0].Place != 1 || b.Rows[1].Place != 1 || b.Rows[2].Place != 3 {
		t.Fatalf("rows %+v (%v)", b.Rows, err)
	}
}

func TestPlayers(t *testing.T) {
	r := newRig(t)
	c := r.contest(true, false)
	threeStudents(r, c)
	r.sweepAt(125)
	ps, err := r.pts.Players(context.Background())
	if err != nil || len(ps) != 8 {
		t.Fatalf("%d players (%v), want the 8 students", len(ps), err)
	}
	if ps[0].UserID != 2 || ps[0].Total != 100 || ps[0].Contests != 1 || ps[0].LastActivity == 0 {
		t.Errorf("first player %+v", ps[0])
	}
}

func TestSwitches(t *testing.T) {
	r := newRig(t)
	ctx := ownerCtx()
	if on, err := r.pts.On(ctx); err != nil || !on {
		t.Fatalf("points default on=%v (%v)", on, err)
	}
	if shown, err := r.pts.LeaderboardShown(ctx); err != nil || shown {
		t.Fatalf("leaderboard default shown=%v (%v)", shown, err)
	}
	if err := r.pts.SetOn(ctx, false); err != nil {
		t.Fatal(err)
	}
	if err := r.pts.SetOn(ctx, false); err != nil {
		t.Fatal(err)
	}
	if on, _ := r.pts.On(ctx); on {
		t.Error("still on")
	}
	var n int
	if err := r.db.QueryRow(`SELECT count(*) FROM site_audit WHERE action = 'points_switched'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("audit rows %d (%v), want 1 (the repeat writes none)", n, err)
	}
	if err := r.pts.SetLeaderboardShown(ctx, true); err != nil {
		t.Fatal(err)
	}
	if shown, _ := r.pts.LeaderboardShown(ctx); !shown {
		t.Error("leaderboard not shown")
	}
}
