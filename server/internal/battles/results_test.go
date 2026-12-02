package battles

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
)

func TestLeaderboardHiddenOptOutAndMe(t *testing.T) {
	ctx := context.Background()
	r := newScoreRig(t)
	r.exec(t, `INSERT INTO battle_ratings (user_id, rating, battles, streak, best_streak, updated_at)
		VALUES (1, 1300, 4, 0, 0, 0), (2, 1300, 2, 0, 0, 0), (3, 1100, 1, 0, 0, 0), (4, 1500, 0, 0, 0, 0), (9, 1900, 3, 0, 0, 0)`)
	r.exec(t, "INSERT INTO battle_names (user_id, name, name_key, updated_at) VALUES (1, 'Asha', 'asha', 0), (2, 'Ben', 'ben', 0), (3, 'Cy', 'cy', 0), (9, 'Owen', 'owen', 0)")
	if _, err := r.svc.Leaderboard(ctx, 1); !errors.Is(err, ErrLeaderboardHidden) {
		t.Fatalf("hidden: %v", err)
	}
	if err := r.svc.SetLeaderboardShown(ctx, true); err != nil {
		t.Fatal(err)
	}
	rows, err := r.svc.Leaderboard(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	// Staff (9) play like anyone; players with no battles (4) are left out; equal ratings share a place.
	if len(rows) != 4 || rows[0].Name != "Owen" || rows[1].Name != "Asha" || rows[1].Place != 2 || rows[2].Place != 2 || rows[3].Place != 4 {
		t.Fatalf("rows %+v", rows)
	}
	if rows[1].Me || !rows[2].Me {
		t.Errorf("me flags %+v", rows)
	}
	r.exec(t, "UPDATE users SET leaderboards_hidden = 1 WHERE id = 1")
	rows, _ = r.svc.Leaderboard(ctx, 2)
	if len(rows) != 3 || rows[1].Name != "Ben" {
		t.Errorf("after the opt-out: %+v", rows)
	}
}

func TestMeHistoryAndLastChange(t *testing.T) {
	ctx := context.Background()
	r := newScoreRig(t)
	r.simple(t, 1, 40, "timer", true)
	r.simple(t, 2, 100, "host", true)
	r.advanceTo(100, time.Minute)
	r.sweep(t)
	me, err := r.svc.Me(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if me.Rating != 1216 || me.Battles != 1 || me.Streak != 1 || me.LastChange == nil || *me.LastChange != 16 {
		t.Fatalf("me %+v", me)
	}
	if len(me.History) != 2 || me.History[0].BattleID != 2 || me.History[0].Rated || !me.History[1].Rated || me.History[1].After != 1216 {
		t.Errorf("history %+v", me.History)
	}
	fresh, _ := r.svc.Me(ctx, 5)
	if fresh.Rating != StartRating || fresh.LastChange != nil || len(fresh.History) != 0 {
		t.Errorf("new student %+v", fresh)
	}
}

func TestResultsAccessAndNames(t *testing.T) {
	ctx := context.Background()
	r := newScoreRig(t)
	r.simple(t, 1, 40, "timer", true)
	r.exec(t, "INSERT INTO battle_names (user_id, name, name_key, updated_at) VALUES (1, 'Zed', 'zed', 0)")
	if _, err := r.svc.Results(ctx, 1, Viewer{ID: 1, Role: auth.Student}); err != nil {
		t.Fatal(err)
	}
	// Before finalising, standings are live and carry no rating change.
	res, _ := r.svc.Results(ctx, 1, Viewer{ID: 1, Role: auth.Student})
	if res.Finalised || res.Players[0].Change != nil || res.Players[0].Name != "Zed" || res.Players[0].BattleName != "" {
		t.Fatalf("before finalising: %+v", res.Players[0])
	}
	r.advanceTo(40, time.Minute)
	r.sweep(t)
	res, _ = r.svc.Results(ctx, 1, Viewer{ID: 1, Role: auth.Student})
	p := res.Players[0]
	if !res.Finalised || !res.Rated || p.Place != 1 || p.Change == nil || *p.Change != 16 || p.Seconds != 600 || !p.Me {
		t.Errorf("finalised: %+v", p)
	}
	if _, err := r.svc.Results(ctx, 1, Viewer{ID: 5, Role: auth.Student}); !errors.Is(err, ErrNoRoom) {
		t.Errorf("stranger: %v", err)
	}
	staff, err := r.svc.Results(ctx, 1, Viewer{ID: 9, Role: auth.Owner})
	if err != nil || staff.Players[0].Name != "Asha" || staff.Players[0].BattleName != "Zed" || staff.Players[0].UserID != 1 {
		t.Errorf("staff view %+v %v", staff, err)
	}
	// A waiting or running room has no results.
	if _, err := r.svc.Results(ctx, 99, Viewer{ID: 9, Role: auth.Owner}); !errors.Is(err, ErrNoRoom) {
		t.Errorf("missing: %v", err)
	}
}

func TestPenaltyShownInResults(t *testing.T) {
	ctx := context.Background()
	r := newScoreRig(t)
	r.room(t, 1, 40, "timer", true, 1, 2)
	r.submit(t, 1, 1, 4, "wrong_answer", false)
	r.submit(t, 1, 1, 10, "accepted", true)
	r.submit(t, 1, 2, 12, "accepted", true)
	r.advanceTo(40, time.Minute)
	r.sweep(t)
	res, _ := r.svc.Results(ctx, 1, Viewer{ID: 1, Role: auth.Student})
	// Player 1: 10 minutes + one wrong (5) = 15; player 2: 12. Player 2 wins.
	var one, two ResultPlayer
	for _, p := range res.Players {
		if p.Me {
			one = p
		} else {
			two = p
		}
	}
	if one.Wrong != 1 || one.Penalty != 300 || one.Seconds != 900 || one.Place != 2 || two.Place != 1 {
		t.Errorf("one %+v two %+v", one, two)
	}
}

func TestBattlesListAndPlayers(t *testing.T) {
	ctx := context.Background()
	r := newScoreRig(t)
	r.simple(t, 1, 40, "timer", true)
	r.simple(t, 2, 100, "admin", true)
	r.exec(t, "INSERT INTO battle_blocks (user_id, reason, at) VALUES (3, '', 0)")
	r.advanceTo(100, time.Minute)
	r.sweep(t)
	page, err := r.svc.Battles(ctx, 1)
	if err != nil || page.Total != 2 || page.Rows[0].ID != 2 || page.Rows[0].UnratedReason != ReasonAdminEnded || !page.Rows[1].Rated || page.Rows[1].Players != 3 {
		t.Fatalf("page %+v %v", page, err)
	}
	if page, _ := r.svc.Battles(ctx, 2); len(page.Rows) != 0 {
		t.Errorf("page 2 %+v", page.Rows)
	}
	ps, err := r.svc.Players(ctx)
	if err != nil || len(ps) != 6 {
		t.Fatalf("players %d %v", len(ps), err)
	}
	for _, p := range ps {
		switch p.UserID {
		case 1:
			if p.Rating != 1216 || p.Battles != 1 || p.LastBattle == nil {
				t.Errorf("player 1 %+v", p)
			}
		case 3:
			if !p.Blocked || p.Rating != 1184 {
				t.Errorf("player 3 %+v", p)
			}
		case 5:
			if p.Rating != StartRating || p.LastBattle != nil {
				t.Errorf("player 5 %+v", p)
			}
		}
	}
}
