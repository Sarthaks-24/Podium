package battles

import (
	"context"
	"errors"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestSettingsDefaultsAndPatch(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	got, err := r.svc.Settings(ctx)
	want := Settings{On: false, PlayersMax: 15, DuringContest: true, LeaderboardShown: false}
	if err != nil || got != want {
		t.Fatalf("defaults = %+v, %v", got, err)
	}
	got, err = r.svc.SetSettings(ctx, SettingsPatch{On: ptr(true), PlayersMax: ptr(8)})
	if err != nil || !got.On || got.PlayersMax != 8 || !got.DuringContest {
		t.Fatalf("patch = %+v, %v", got, err)
	}
	if on, _ := r.svc.On(ctx); !on {
		t.Error("On must read the new value")
	}
	got, _ = r.svc.SetSettings(ctx, SettingsPatch{DuringContest: ptr(false)})
	if got.PlayersMax != 8 || got.DuringContest {
		t.Errorf("a partial update kept the other keys: %+v", got)
	}
	if n := r.auditCount(t, "battles_settings_changed"); n != 2 {
		t.Errorf("audit rows = %d, want 2", n)
	}
	if _, err := r.svc.SetSettings(ctx, SettingsPatch{DuringContest: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if n := r.auditCount(t, "battles_settings_changed"); n != 2 {
		t.Errorf("a no-op change wrote an audit row: %d", n)
	}
}

func TestPlayersMaxRange(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	for _, n := range []int{-1, 0, 1, 16, 100} {
		if _, err := r.svc.SetSettings(ctx, SettingsPatch{PlayersMax: ptr(n)}); !errors.Is(err, ErrPlayersMax) {
			t.Errorf("players_max %d: %v", n, err)
		}
	}
	for _, n := range []int{2, 15} {
		if _, err := r.svc.SetSettings(ctx, SettingsPatch{PlayersMax: ptr(n)}); err != nil {
			t.Errorf("players_max %d: %v", n, err)
		}
	}
	r.svc.DB.Exec(`UPDATE settings SET value = '99' WHERE key = 'battles_players_max'`)
	if s, _ := r.svc.Settings(ctx); s.PlayersMax != 15 {
		t.Errorf("stored 99 read as %d", s.PlayersMax)
	}
}

func TestLeaderboardShownReader(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	r.svc.DB.Exec(`INSERT INTO settings (key, value, updated_at) VALUES ('battles_leaderboard_shown', '1', 0)`)
	if s, _ := r.svc.Settings(ctx); !s.LeaderboardShown {
		t.Error("battles_leaderboard_shown = 1 must read as shown")
	}
}

func (r *rig) auditCount(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := r.svc.DB.QueryRow(`SELECT count(*) FROM site_audit WHERE action = ?`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
