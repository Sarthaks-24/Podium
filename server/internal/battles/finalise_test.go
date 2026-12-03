package battles

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
)

// scoreRig has students 1 to 4, an owner (9), one problem and an empty
// rating table.
type scoreRig struct {
	*rig
	t0 int64
}

func newScoreRig(t *testing.T) *scoreRig {
	t.Helper()
	r := &scoreRig{rig: newRig(t)}
	for i, n := range []string{"Ben", "Cy", "Dee"} {
		r.user(t, int64(i+2), n+"@college.edu", n, "student")
	}
	r.user(t, 5, "Eli@college.edu", "Eli", "student")
	r.user(t, 9, "owner@college.edu", "Owen", "owner")
	r.problem(t, 1, "easy", true, `["arrays"]`, true, false, false)
	r.t0 = r.now.UnixMilli()
	return r
}

func (r *scoreRig) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := r.svc.DB.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// room makes an ended room that ended endMin minutes after the rig's start
// time, 30 minutes after it started, with the given players.
func (r *scoreRig) room(t *testing.T, id int64, endMin int64, by string, choice bool, players ...int64) {
	t.Helper()
	end := r.t0 + endMin*minute
	r.exec(t, `INSERT INTO battle_rooms (id, code, host_id, state, problem_count, minutes, rated_choice, created_at, started_at, ends_at, ended_at, ended_by)
		VALUES (?, ?, ?, 'ended', 1, 30, ?, 0, ?, ?, ?, ?)`, id, "R"+string(rune('A'+id)), players[0], b2i(choice), end-30*minute, end, end, by)
	for _, p := range players {
		r.exec(t, "INSERT INTO battle_players (room_id, user_id, joined_at) VALUES (?, ?, 0)", id, p)
	}
}

// submit adds a Submit made atMin minutes after the room started. An empty
// verdict leaves it unjudged.
func (r *scoreRig) submit(t *testing.T, room, user, atMin int64, verdict string, solved bool) {
	t.Helper()
	var started int64
	if err := r.svc.DB.QueryRow("SELECT started_at FROM battle_rooms WHERE id = ?", room).Scan(&started); err != nil {
		t.Fatal(err)
	}
	var v any
	if verdict != "" {
		v = verdict
	}
	r.exec(t, `INSERT INTO battle_submissions (room_id, user_id, position, problem_id, revision_id, kind, language, source, created_at, judged_at, verdict, solved)
		VALUES (?, ?, 1, 1, 1, 'submit', 'cpp17', '', ?, ?, ?, ?)`, room, user, started+atMin*minute, started+atMin*minute+1000, v, b2i(solved))
}

func (r *scoreRig) advanceTo(endMin int64, extra time.Duration) {
	r.now = time.UnixMilli(r.t0 + endMin*minute).Add(extra)
}

func (r *scoreRig) sweep(t *testing.T) {
	t.Helper()
	if err := r.svc.Sweep(context.Background()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
}

func (r *scoreRig) rating(t *testing.T, user int64) (rating, battles, streak, best int) {
	t.Helper()
	rating = StartRating
	_ = r.svc.DB.QueryRow("SELECT rating, battles, streak, best_streak FROM battle_ratings WHERE user_id = ?", user).
		Scan(&rating, &battles, &streak, &best)
	return
}

func (r *scoreRig) roomResult(t *testing.T, id int64) (finalised bool, rated bool, reason string) {
	t.Helper()
	var f *int64
	var rs *string
	if err := r.svc.DB.QueryRow("SELECT finalised_at, rated, unrated_reason FROM battle_rooms WHERE id = ?", id).Scan(&f, &rated, &rs); err != nil {
		t.Fatal(err)
	}
	if rs != nil {
		reason = *rs
	}
	return f != nil, rated, reason
}

func (r *scoreRig) changeRows(t *testing.T, room int64) int {
	t.Helper()
	var n int
	if err := r.svc.DB.QueryRow("SELECT count(*) FROM battle_rating_changes WHERE room_id = ?", room).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// simple makes a room where player 1 solves at 10 minutes, player 2 at 20
// and player 3 never.
func (r *scoreRig) simple(t *testing.T, id, endMin int64, by string, choice bool) {
	t.Helper()
	r.room(t, id, endMin, by, choice, 1, 2, 3)
	r.submit(t, id, 1, 10, "accepted", true)
	r.submit(t, id, 2, 20, "accepted", true)
	r.submit(t, id, 3, 5, "wrong_answer", false)
}

func TestFinaliseRatesATimerBattle(t *testing.T) {
	r := newScoreRig(t)
	r.simple(t, 1, 40, "timer", true)
	r.advanceTo(40, time.Minute)
	r.sweep(t)
	fin, rated, reason := r.roomResult(t, 1)
	if !fin || !rated || reason != "" {
		t.Fatalf("finalised %v rated %v reason %q", fin, rated, reason)
	}
	// 3 players, all 1200, places 1 2 3: +16, 0, -16.
	for id, want := range map[int64]int{1: 1216, 2: 1200, 3: 1184} {
		if got, b, _, _ := r.rating(t, id); got != want || b != 1 {
			t.Errorf("player %d rating %d battles %d, want %d and 1", id, got, b, want)
		}
	}
	if _, _, s, best := r.rating(t, 1); s != 1 || best != 1 {
		t.Errorf("winner streak %d best %d", s, best)
	}
	if _, _, s, _ := r.rating(t, 2); s != 0 {
		t.Errorf("second place streak %d", s)
	}
	if n := r.changeRows(t, 1); n != 3 {
		t.Errorf("%d change rows", n)
	}
}

func TestHostEndUnrated(t *testing.T) {
	r := newScoreRig(t)
	r.simple(t, 1, 40, "host", true)
	r.advanceTo(40, time.Minute)
	r.sweep(t)
	fin, rated, reason := r.roomResult(t, 1)
	if !fin || rated || reason != ReasonHostEnded {
		t.Fatalf("finalised %v rated %v reason %q", fin, rated, reason)
	}
	for id := int64(1); id <= 3; id++ {
		if got, b, s, _ := r.rating(t, id); got != StartRating || b != 0 || s != 0 {
			t.Errorf("player %d changed: %d %d %d", id, got, b, s)
		}
	}
	// Places are still kept for the results page.
	var place int
	if err := r.svc.DB.QueryRow("SELECT place FROM battle_rating_changes WHERE room_id = 1 AND user_id = 2").Scan(&place); err != nil || place != 2 {
		t.Errorf("place %d err %v", place, err)
	}
}

func TestUnratedReasonsAndOrder(t *testing.T) {
	cases := []struct {
		name   string
		by     string
		choice bool
		solve  bool
		reason string
	}{
		{"host chose unrated beats everything", "host", false, false, ReasonHostChose},
		{"host chose unrated and admin ended", "admin", false, true, ReasonHostChose},
		{"admin ended", "admin", true, true, ReasonAdminEnded},
		{"host ended", "host", true, true, ReasonHostEnded},
		{"too few solvers", "timer", true, false, ReasonTooFewSolvers},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newScoreRig(t)
			r.room(t, 1, 40, c.by, c.choice, 1, 2)
			r.submit(t, 1, 1, 10, "accepted", true)
			if c.solve {
				r.submit(t, 1, 2, 12, "accepted", true)
			}
			r.advanceTo(40, time.Minute)
			r.sweep(t)
			if _, rated, reason := r.roomResult(t, 1); rated || reason != c.reason {
				t.Errorf("rated %v reason %q, want %q", rated, reason, c.reason)
			}
		})
	}
}

func TestUnratedBattleLeavesRatingsStreaksAndCounts(t *testing.T) {
	r := newScoreRig(t)
	r.exec(t, "INSERT INTO battle_ratings (user_id, rating, battles, streak, best_streak, updated_at) VALUES (1, 1350, 5, 2, 4, 0), (2, 1100, 3, 0, 1, 0)")
	r.simple(t, 1, 40, "admin", true)
	r.advanceTo(40, time.Minute)
	r.sweep(t)
	for id, want := range map[int64][4]int{1: {1350, 5, 2, 4}, 2: {1100, 3, 0, 1}} {
		a, b, c, d := r.rating(t, id)
		if got := [4]int{a, b, c, d}; got != want {
			t.Errorf("player %d: %v, want %v", id, got, want)
		}
	}
	var n int
	r.svc.DB.QueryRow("SELECT count(*) FROM battle_ratings").Scan(&n)
	if n != 2 {
		t.Errorf("%d rating rows, want 2 (none made for player 3)", n)
	}
	var before, after int
	r.svc.DB.QueryRow(`SELECT "before", "after" FROM battle_rating_changes WHERE room_id = 1 AND user_id = 1`).Scan(&before, &after)
	if before != 1350 || after != 1350 {
		t.Errorf("change row %d to %d", before, after)
	}
}

func TestStreakCountsRatedFirstPlacesOnly(t *testing.T) {
	r := newScoreRig(t)
	r.room(t, 1, 40, "timer", true, 1, 2)
	r.submit(t, 1, 1, 10, "accepted", true)
	r.submit(t, 1, 2, 20, "accepted", true)
	r.room(t, 2, 100, "timer", true, 1, 2)
	r.submit(t, 2, 1, 10, "accepted", true)
	r.submit(t, 2, 2, 20, "accepted", true)
	r.room(t, 3, 160, "timer", true, 1, 2)
	r.submit(t, 3, 1, 20, "accepted", true)
	r.submit(t, 3, 2, 10, "accepted", true)
	r.advanceTo(160, time.Minute)
	r.sweep(t)
	if _, b, s, best := r.rating(t, 1); b != 3 || s != 0 || best != 2 {
		t.Errorf("player 1 battles %d streak %d best %d", b, s, best)
	}
	if _, _, s, best := r.rating(t, 2); s != 1 || best != 1 {
		t.Errorf("player 2 streak %d best %d", s, best)
	}
}

func TestRestartBetweenEndAndFinalise(t *testing.T) {
	r := newScoreRig(t)
	r.simple(t, 1, 40, "timer", true)
	r.advanceTo(40, time.Minute)
	// The server restarts: a new Service on the same database finalises.
	again := &Service{DB: r.svc.DB, Now: func() time.Time { return r.now }}
	if err := again.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.sweep(t)
	if err := again.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, b, _, _ := r.rating(t, 1); got != 1216 || b != 1 {
		t.Fatalf("rating %d battles %d: applied more than once", got, b)
	}
	if n := r.changeRows(t, 1); n != 3 {
		t.Fatalf("%d change rows", n)
	}
}

func TestDoubleFinaliseIsANoOp(t *testing.T) {
	r := newScoreRig(t)
	r.simple(t, 1, 40, "timer", true)
	r.advanceTo(40, time.Minute)
	for i := 0; i < 2; i++ {
		if err := r.svc.finaliseRoom(context.Background(), 1, r.now); err != nil {
			t.Fatal(err)
		}
	}
	if got, b, _, _ := r.rating(t, 1); got != 1216 || b != 1 {
		t.Fatalf("rating %d battles %d", got, b)
	}
}

func TestTwoRoomsSharingAPairFinaliseInOrder(t *testing.T) {
	r := newScoreRig(t)
	// Room 2 has the lower end time, so it goes first although its id is higher.
	r.room(t, 2, 40, "timer", true, 1, 2)
	r.submit(t, 2, 1, 10, "accepted", true)
	r.submit(t, 2, 2, 20, "accepted", true)
	r.room(t, 1, 100, "timer", true, 1, 2)
	r.submit(t, 1, 1, 10, "accepted", true)
	r.submit(t, 1, 2, 20, "accepted", true)
	r.advanceTo(100, time.Minute)
	r.sweep(t)
	// First: 1200 v 1200 gives +16 and -16. Second: weight 0.5, expected
	// 0.546 for 1216 v 1184, so 0.5 x 32 x 0.454 = 7.26, rounded +7 and -7.
	if a, _, _, _ := r.rating(t, 1); a != 1223 {
		t.Errorf("winner %d, want 1223", a)
	}
	if b, _, _, _ := r.rating(t, 2); b != 1177 {
		t.Errorf("loser %d, want 1177", b)
	}
	var note string
	r.svc.DB.QueryRow("SELECT weight_note FROM battle_rating_changes WHERE room_id = 1 AND user_id = 1").Scan(&note)
	if note == "" {
		t.Error("repeat pair left no weight note")
	}
}

func TestPairsOlderThanADayCountInFull(t *testing.T) {
	r := newScoreRig(t)
	r.room(t, 1, 40, "timer", true, 1, 2)
	r.submit(t, 1, 1, 10, "accepted", true)
	r.submit(t, 1, 2, 20, "accepted", true)
	r.room(t, 2, 40+25*60, "timer", true, 1, 2)
	r.submit(t, 2, 1, 10, "accepted", true)
	r.submit(t, 2, 2, 20, "accepted", true)
	r.advanceTo(40+25*60, time.Minute)
	r.sweep(t)
	// Full weight the second time: 32 x 0.454 = 14.5, rounded to 15.
	if a, _, _, _ := r.rating(t, 1); a != 1216+15 {
		t.Errorf("winner %d", a)
	}
}

func TestLaterRoomWaitsForAnEarlierPendingOne(t *testing.T) {
	r := newScoreRig(t)
	r.room(t, 1, 40, "timer", true, 1, 2)
	r.submit(t, 1, 1, 10, "accepted", true)
	r.submit(t, 1, 2, 29, "", false) // still being judged
	r.room(t, 2, 50, "timer", true, 3, 4)
	r.submit(t, 2, 3, 10, "accepted", true)
	r.submit(t, 2, 4, 20, "accepted", true)
	r.advanceTo(50, time.Minute)
	r.sweep(t)
	if f, _, _ := r.roomResult(t, 1); f {
		t.Fatal("room 1 finalised with a Submit still being judged")
	}
	if f, _, _ := r.roomResult(t, 2); f {
		t.Fatal("room 2 finalised before room 1, which ended earlier")
	}
	// 30 minutes after room 1 ended the pending Submit becomes a judge error.
	r.advanceTo(40, 31*time.Minute)
	r.sweep(t)
	if f, _, _ := r.roomResult(t, 1); !f {
		t.Fatal("room 1 not finalised after 30 minutes")
	}
	if f, _, _ := r.roomResult(t, 2); !f {
		t.Fatal("room 2 not finalised after room 1")
	}
	var verdict string
	r.svc.DB.QueryRow("SELECT verdict FROM battle_submissions WHERE room_id = 1 AND user_id = 2").Scan(&verdict)
	if verdict != VerdictJudgeError {
		t.Errorf("pending Submit verdict %q", verdict)
	}
}

func TestJudgeErrorPlayerGetsAPlaceAndNoChange(t *testing.T) {
	r := newScoreRig(t)
	r.room(t, 1, 40, "timer", true, 1, 2, 3)
	r.submit(t, 1, 1, 10, "accepted", true)
	r.submit(t, 1, 2, 20, "accepted", true)
	r.submit(t, 1, 3, 25, VerdictJudgeError, false)
	r.advanceTo(40, time.Minute)
	r.sweep(t)
	if a, _, _, _ := r.rating(t, 1); a != 1216 {
		t.Errorf("winner %d", a)
	}
	if c, b, _, _ := r.rating(t, 3); c != StartRating || b != 1 {
		t.Errorf("judge error player rating %d battles %d", c, b)
	}
	var place int
	var note string
	r.svc.DB.QueryRow("SELECT place, weight_note FROM battle_rating_changes WHERE room_id = 1 AND user_id = 3").Scan(&place, &note)
	if place != 3 || note != NoteJudgeError {
		t.Errorf("place %d note %q", place, note)
	}
}

func TestJudgeErrorPlayerIsNotCountedForLaterPairs(t *testing.T) {
	r := newScoreRig(t)
	r.room(t, 1, 40, "timer", true, 1, 2, 3)
	r.submit(t, 1, 1, 10, "accepted", true)
	r.submit(t, 1, 2, 20, "accepted", true)
	r.submit(t, 1, 3, 25, VerdictJudgeError, false)
	r.room(t, 2, 100, "timer", true, 1, 3)
	r.submit(t, 2, 1, 10, "accepted", true)
	r.submit(t, 2, 3, 20, "accepted", true)
	r.advanceTo(100, time.Minute)
	r.sweep(t)
	// Players 1 and 3 were never counted together, so room 2 is full
	// weight: 1216 v 1200 gives 32 x (1 - 0.523) = 15.3, so +15.
	if a, _, _, _ := r.rating(t, 1); a != 1231 {
		t.Errorf("winner %d, want 1231", a)
	}
}

func TestSetRatingWritesAdjustmentAndAudit(t *testing.T) {
	r := newScoreRig(t)
	ctx := auth.WithActor(context.Background(), auth.Actor{ID: 9, Email: "owner@college.edu", Role: auth.Owner})
	if err := r.svc.SetRating(ctx, 2, 1500, "  seeded from the old league  "); err != nil {
		t.Fatal(err)
	}
	if got, b, _, _ := r.rating(t, 2); got != 1500 || b != 0 {
		t.Errorf("rating %d battles %d", got, b)
	}
	var before, after int
	var reason string
	var by int64
	if err := r.svc.DB.QueryRow(`SELECT "before", "after", reason, by_user FROM battle_rating_adjustments WHERE user_id = 2`).Scan(&before, &after, &reason, &by); err != nil {
		t.Fatal(err)
	}
	if before != 1200 || after != 1500 || reason != "seeded from the old league" || by != 9 {
		t.Errorf("adjustment %d %d %q %d", before, after, reason, by)
	}
	var n int
	r.svc.DB.QueryRow("SELECT count(*) FROM site_audit WHERE action = ? AND subject_email = 'ben@college.edu'", AuditRatingEdited).Scan(&n)
	if n != 1 {
		t.Errorf("%d audit rows", n)
	}
	// The next battle uses the new rating: 1500 beats 1200, expected 0.849,
	// so the winner gains 32 x 0.151 = 4.8, rounded to 5.
	r.room(t, 1, 40, "timer", true, 1, 2)
	r.submit(t, 1, 2, 10, "accepted", true)
	r.submit(t, 1, 1, 20, "accepted", true)
	r.advanceTo(40, time.Minute)
	r.sweep(t)
	if got, _, _, _ := r.rating(t, 2); got != 1505 {
		t.Errorf("rating after the battle %d, want 1505", got)
	}
}

func TestSetRatingRules(t *testing.T) {
	r := newScoreRig(t)
	ctx := context.Background()
	if err := r.svc.SetRating(ctx, 2, 1500, "  "); err == nil {
		t.Error("blank reason accepted")
	}
	if err := r.svc.SetRating(ctx, 2, 99999, "x"); err == nil {
		t.Error("absurd rating accepted")
	}
	if err := r.svc.SetRating(ctx, 999, 1500, "x"); err == nil {
		t.Error("unknown account rating accepted")
	}
}

// A student sees a staff rating edit in their own history as "Adjusted by
// staff" with the amount, never the reason or who made it.
func TestMeShowsRatingAdjustment(t *testing.T) {
	r := newScoreRig(t)
	ctx := auth.WithActor(context.Background(), auth.Actor{ID: 9, Email: "owner@college.edu", Role: auth.Owner})
	if err := r.svc.SetRating(ctx, 2, 1225, "appeal upheld"); err != nil {
		t.Fatal(err)
	}
	me, err := r.svc.Me(context.Background(), 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(me.Adjustments) != 1 || me.Adjustments[0].Delta != 25 || me.Adjustments[0].Note != "Adjusted by staff" || me.Adjustments[0].At == 0 {
		t.Fatalf("adjustments %+v", me.Adjustments)
	}
	body, _ := json.Marshal(me)
	if strings.Contains(string(body), "appeal") {
		t.Errorf("the reason reached the student: %s", body)
	}
}
