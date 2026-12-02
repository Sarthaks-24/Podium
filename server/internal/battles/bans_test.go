package battles

import (
	"context"
	"errors"
	"testing"
	"time"
)

// banUser inserts a live ban of scope on the user, as the bans service would.
func (r *rig) banUser(t *testing.T, userID int64, scope string, until *int64) {
	t.Helper()
	if _, err := r.svc.DB.Exec(`INSERT INTO bans (user_id, scope, reason, at, until) VALUES (?, ?, 'test ban reason', 0, ?)`,
		userID, scope, until); err != nil {
		t.Fatal(err)
	}
}

func TestBattlesBanRefusesJoinAndSubmit(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room := r.create(t, 1)
	r.banUser(t, 2, "battles", nil)
	_, err := r.svc.Join(ctx, room.Code, 2)
	wantErr(t, err, ErrBlocked)
	_, err = r.svc.Create(ctx, 2, arrays)
	wantErr(t, err, ErrBlocked)
	if ErrBlocked.Message != "You can't play battles right now. Ask an admin." {
		t.Errorf("ErrBlocked message changed: %q", ErrBlocked.Message)
	}

	// A ban that has ended, and one on another scope, refuse nothing.
	past := r.now.Add(-time.Hour).UnixMilli()
	r.banUser(t, 3, "battles", &past)
	r.banUser(t, 3, "contests", nil)
	if _, err := r.svc.Join(ctx, room.Code, 3); err != nil {
		t.Errorf("join with an ended ban: %v", err)
	}

	// A ban made mid-battle stops the next Run and Submit.
	j := newJudgeRig(t)
	j.banUser(t, 2, "battles", nil)
	for name, f := range map[string]func() error{
		"submit": func() error { _, err := j.svc.Submit(ctx, j.code, 1, 2, cpp); return err },
		"run":    func() error { _, err := j.svc.Run(ctx, j.code, 1, 2, cpp); return err },
	} {
		if err := f(); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s while banned: %v", name, err)
		}
	}
}

func TestSiteBanRefusesBattles(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room := r.create(t, 1)
	r.banUser(t, 2, "site", nil)
	_, err := r.svc.Join(ctx, room.Code, 2)
	wantErr(t, err, ErrBlocked)
	_, err = r.svc.Create(ctx, 2, arrays)
	wantErr(t, err, ErrBlocked)
}
