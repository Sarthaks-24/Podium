package battles

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/events"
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

func TestBanRemovesFromWaitingRoom(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	asvc := &auth.Service{DB: r.svc.DB, Now: r.svc.Now, OnBanned: r.svc.OnBanned}
	if _, err := r.svc.DB.Exec(`INSERT INTO users (id, email, name, role, created_at) VALUES (99, 'owner@college.edu', 'Owner', 'owner', 0)`); err != nil {
		t.Fatal(err)
	}
	owner := auth.Actor{ID: 99, Email: "owner@college.edu", Role: auth.Owner}

	// Waiting room with players 1 (host), 2, 3 and 4.
	waiting := r.create(t, 1)
	r.joinAll(t, waiting.Code, 2, 3, 4)

	// A contests ban leaves the player in the waiting room.
	if _, err := asvc.Ban(ctx, auth.BanInput{Email: "u4@college.edu", Scope: auth.BanContests, Reason: "Copied in a contest"}, owner); err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.Get(ctx, waiting.Code, Viewer{ID: 1, Role: auth.Student})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Players) != 4 {
		t.Fatalf("contests ban changed waiting room: got %d players, want 4", len(got.Players))
	}

	// A battles ban removes the player from the waiting room.
	if _, err := asvc.Ban(ctx, auth.BanInput{Email: "u2@college.edu", Scope: auth.BanBattles, Reason: "Spamming waiting rooms"}, owner); err != nil {
		t.Fatal(err)
	}
	got, err = r.svc.Get(ctx, waiting.Code, Viewer{ID: 1, Role: auth.Student})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Players) != 3 {
		t.Errorf("battles-banned player still in waiting room: got %d players, want 3", len(got.Players))
	}

	// A site ban removes the player from the waiting room.
	if _, err := asvc.Ban(ctx, auth.BanInput{Email: "u3@college.edu", Scope: auth.BanSite, Reason: "Abuse across the site"}, owner); err != nil {
		t.Fatal(err)
	}
	got, err = r.svc.Get(ctx, waiting.Code, Viewer{ID: 1, Role: auth.Student})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Players) != 2 {
		t.Errorf("site-banned player still in waiting room: got %d players, want 2", len(got.Players))
	}

	// A running battle keeps its players untouched.
	running := newJudgeRig(t)
	runAuth := &auth.Service{DB: running.svc.DB, Now: running.svc.Now, OnBanned: running.svc.OnBanned}
	if _, err := running.svc.DB.Exec(`INSERT INTO users (id, email, name, role, created_at) VALUES (99, 'owner@college.edu', 'Owner', 'owner', 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := runAuth.Ban(ctx, auth.BanInput{Email: "u2@college.edu", Scope: auth.BanBattles, Reason: "Spamming waiting rooms"}, owner); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := running.svc.DB.QueryRow(`SELECT count(*) FROM battle_players bp JOIN battle_rooms br ON br.id = bp.room_id WHERE br.code = ? AND bp.user_id = 2`, running.code).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("running room player count = %d, want 1", count)
	}
}

func TestBattlesBannedHostCannotManageRoom(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room := r.create(t, 1)
	r.joinAll(t, room.Code, 2)
	r.banUser(t, 1, "battles", nil)

	if _, err := r.svc.Update(ctx, room.Code, 1, arrays); !errors.Is(err, ErrBlocked) {
		t.Errorf("banned host Update: %v, want ErrBlocked", err)
	}
	if _, err := r.svc.Start(ctx, room.Code, 1); !errors.Is(err, ErrBlocked) {
		t.Errorf("banned host Start: %v, want ErrBlocked", err)
	}
	if _, err := r.svc.HostEnd(ctx, room.Code, 1); !errors.Is(err, ErrBlocked) {
		t.Errorf("banned host HostEnd: %v, want ErrBlocked", err)
	}
}

func TestBanClosesHostedWaitingRoom(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	asvc := &auth.Service{DB: r.svc.DB, Now: r.svc.Now, OnBanned: r.svc.OnBanned}
	if _, err := r.svc.DB.Exec(`INSERT INTO users (id, email, name, role, created_at) VALUES (99, 'owner@college.edu', 'Owner', 'owner', 0)`); err != nil {
		t.Fatal(err)
	}
	owner := auth.Actor{ID: 99, Email: "owner@college.edu", Role: auth.Owner}
	room := r.create(t, 1)
	r.joinAll(t, room.Code, 2)

	if _, err := asvc.Ban(ctx, auth.BanInput{Email: "a@college.edu", Scope: auth.BanBattles, Reason: "Abusing battle rooms"}, owner); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := r.svc.DB.QueryRow(`SELECT state FROM battle_rooms WHERE id = ?`, room.ID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "closed" {
		t.Errorf("hosted waiting room state after banning host = %q, want closed", state)
	}
}

func TestBanPushesLobbyAfterCommit(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	h := &events.Hub{}
	r.svc.Hub = h
	asvc := &auth.Service{DB: r.svc.DB, Now: r.svc.Now, OnBanned: r.svc.OnBanned}
	if _, err := r.svc.DB.Exec(`INSERT INTO users (id, email, name, role, created_at) VALUES (99, 'owner@college.edu', 'Owner', 'owner', 0)`); err != nil {
		t.Fatal(err)
	}
	owner := auth.Actor{ID: 99, Email: "owner@college.edu", Role: auth.Owner}

	room := r.create(t, 1)
	p := listen(t, h, 1, false)
	r.joinAll(t, room.Code, 2)
	waitFor(t, "join snapshot", func() bool { return p.n() > 0 && len(p.last().Room.Players) == 2 })
	before := p.n()

	if _, err := asvc.Ban(ctx, auth.BanInput{Email: "u2@college.edu", Scope: auth.BanBattles, Reason: "Spamming waiting rooms"}, owner); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "ban snapshot", func() bool { return p.n() > before })
	got := p.last()
	if len(got.Room.Players) != 1 || !got.Room.Players[0].Me {
		t.Fatalf("lobby snapshot still has banned player: %+v", got.Room.Players)
	}
}

func TestPlayersMarksBlockedInBulk(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	r.banUser(t, 1, "site", nil)
	r.banUser(t, 2, "battles", nil)
	past := r.now.Add(-time.Hour).UnixMilli()
	r.banUser(t, 3, "battles", &past)
	r.banUser(t, 4, "contests", nil)

	rows, err := r.svc.Players(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]bool{}
	for _, p := range rows {
		got[p.UserID] = p.Blocked
	}
	want := map[int64]bool{1: true, 2: true, 3: false, 4: false}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("Players user %d blocked=%v, want %v", id, got[id], w)
		}
	}
}
