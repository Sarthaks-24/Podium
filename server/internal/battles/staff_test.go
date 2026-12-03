package battles

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
)

// staffRig adds an organiser (20), an admin (21) and an owner (22) to the
// score rig's students 1 to 5.
func staffRig(t *testing.T) *scoreRig {
	t.Helper()
	r := newScoreRig(t)
	r.user(t, 20, "kim@college.edu", "Kim Lee", "organiser")
	r.user(t, 21, "ana@college.edu", "Ana Roy", "admin")
	r.user(t, 22, "ola@college.edu", "Ola Sen", "owner")
	return r
}

func TestStaffGetDefaultName(t *testing.T) {
	ctx := context.Background()
	r := staffRig(t)
	for id, want := range map[int64]string{20: "Kim", 21: "Ana", 22: "Ola"} {
		got, err := r.svc.Name(ctx, id)
		if err != nil || got != want {
			t.Errorf("Name(%d) = %q, %v; want %q", id, got, err, want)
		}
		if _, err := r.svc.SetName(ctx, id, "Fox "+want); err != nil {
			t.Errorf("SetName(%d): %v", id, err)
		}
	}
	if _, err := r.svc.Name(ctx, 99); !errors.Is(err, ErrNoStudent) || err.Error() != "There is no such account." {
		t.Errorf("unknown user: %v", err)
	}
}

func TestStaffJoinPlayRated(t *testing.T) {
	r := staffRig(t)
	r.room(t, 1, 40, "timer", true, 20, 21, 22, 1)
	r.submit(t, 1, 20, 10, "accepted", true)
	r.submit(t, 1, 21, 20, "accepted", true)
	r.submit(t, 1, 22, 5, "wrong_answer", false)
	r.advanceTo(40, time.Minute)
	r.sweep(t)
	if _, rated, reason := r.roomResult(t, 1); !rated || reason != "" {
		t.Fatalf("rated %v reason %q", rated, reason)
	}
	for _, id := range []int64{20, 21, 22} {
		if _, b, _, _ := r.rating(t, id); b != 1 {
			t.Errorf("player %d battles %d, want 1", id, b)
		}
	}
}

func TestStaffOnLeaderboard(t *testing.T) {
	ctx := context.Background()
	r := staffRig(t)
	r.exec(t, `INSERT INTO battle_ratings (user_id, rating, battles, streak, best_streak, updated_at)
		VALUES (1, 1300, 4, 0, 0, 0), (20, 1500, 2, 0, 0, 0), (21, 1400, 1, 0, 0, 0), (22, 1100, 1, 0, 0, 0)`)
	r.exec(t, "INSERT INTO battle_names (user_id, name, name_key, updated_at) VALUES (1, 'Asha', 'asha', 0), (20, 'Kim', 'kim', 0), (21, 'Ana', 'ana', 0), (22, 'Ola', 'ola', 0)")
	if err := r.svc.SetLeaderboardShown(ctx, true); err != nil {
		t.Fatal(err)
	}
	rows, err := r.svc.Leaderboard(ctx, 1)
	if err != nil || len(rows) != 4 || rows[0].Name != "Kim" || rows[3].Name != "Ola" {
		t.Fatalf("rows %+v, %v", rows, err)
	}
	r.exec(t, "UPDATE users SET leaderboards_hidden = 1 WHERE id = 21")
	if rows, _ = r.svc.Leaderboard(ctx, 1); len(rows) != 3 {
		t.Errorf("hidden staff still listed: %+v", rows)
	}
	ps, err := r.svc.Players(ctx)
	if err != nil || len(ps) != 9 {
		t.Errorf("players %d, %v; want 9", len(ps), err)
	}
}

func TestResetNameForStaff(t *testing.T) {
	ctx := context.Background()
	r := staffRig(t)
	if _, err := r.svc.SetName(ctx, 20, "Fast Fox"); err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.ResetName(ctx, 20)
	if err != nil || got != "Kim" {
		t.Errorf("reset = %q, %v", got, err)
	}
}

func TestForgetRemovesBattleName(t *testing.T) {
	ctx := auth.WithActor(context.Background(), auth.Actor{ID: 22, Email: "ola@college.edu", Role: auth.Owner})
	r := staffRig(t)
	if _, err := r.svc.SetName(ctx, 21, "Fast Fox"); err != nil {
		t.Fatal(err)
	}
	r.room(t, 1, 40, "timer", true, 21, 1)
	r.submit(t, 1, 21, 10, "accepted", true)
	r.advanceTo(40, time.Minute)
	r.sweep(t)
	a := &auth.Service{DB: r.svc.DB, OwnerEmail: "owner@college.edu", Now: r.svc.Now}
	a.OnForget = r.svc.Forget
	if _, err := a.Forget(ctx, "ana@college.edu", true, false); err != nil {
		t.Fatal(err)
	}
	var n int
	r.svc.DB.QueryRow("SELECT (SELECT count(*) FROM battle_names WHERE user_id = 21) + (SELECT count(*) FROM battle_drafts WHERE user_id = 21)").Scan(&n)
	if n != 0 {
		t.Errorf("%d battle name or draft rows left", n)
	}
	res, err := r.svc.Results(ctx, 1, Viewer{ID: 22, Role: auth.Owner})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(res)
	for _, leak := range []string{"Ana", "Roy", "ana@college.edu", "Fast Fox"} {
		if strings.Contains(string(b), leak) {
			t.Errorf("results still show %q: %s", leak, b)
		}
	}
}

func TestSetRatingForStaff(t *testing.T) {
	ctx := auth.WithActor(context.Background(), auth.Actor{ID: 22, Email: "ola@college.edu", Role: auth.Owner})
	r := staffRig(t)
	for _, id := range []int64{20, 21, 22} {
		if err := r.svc.SetRating(ctx, id, 1450, "seeded from old league"); err != nil {
			t.Fatalf("SetRating(%d): %v", id, err)
		}
		if got, _, _, _ := r.rating(t, id); got != 1450 {
			t.Errorf("player %d rating = %d, want 1450", id, got)
		}
	}
	if err := r.svc.SetRating(ctx, 999, 1450, "missing user"); !errors.Is(err, ErrNoStudent) {
		t.Errorf("unknown user SetRating err = %v, want ErrNoStudent", err)
	}
}
