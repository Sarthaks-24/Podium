package battles

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
)

type fakeContests struct{ running bool }

func (f *fakeContests) ContestInProgress(context.Context) (bool, error) { return f.running, nil }

// roomRig is a rig with four students (1 to 4), three eligible arrays
// problems and a contest gate.
type roomRig struct {
	*rig
	contests *fakeContests
}

func newRoomRig(t *testing.T) *roomRig {
	t.Helper()
	r := &roomRig{rig: newRig(t), contests: &fakeContests{}}
	r.svc.Contests = r.contests
	for i, n := range []string{"Ben", "Cy", "Dee"} {
		r.user(t, int64(i+2), fmt.Sprintf("u%d@college.edu", i+2), n, "student")
	}
	r.problem(t, 1, "easy", true, `["arrays"]`, true, false, false)
	r.problem(t, 2, "easy", true, `["arrays"]`, true, false, false)
	r.problem(t, 3, "medium", true, `["arrays","math"]`, true, false, false)
	return r
}

func (r *roomRig) set(t *testing.T, key, value string) {
	t.Helper()
	if _, err := r.svc.DB.Exec(`INSERT INTO settings (key, value, updated_at) VALUES (?, ?, 0)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
		t.Fatal(err)
	}
}

func (r *roomRig) advance(d time.Duration) { r.now = r.now.Add(d) }

var arrays = RoomInput{Topics: []string{"arrays"}, Difficulty: "mixed", Problems: 2, Minutes: 30}

func (r *roomRig) create(t *testing.T, host int64) *Room {
	t.Helper()
	room, err := r.svc.Create(context.Background(), host, arrays)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	return room
}

func (r *roomRig) joinAll(t *testing.T, code string, ids ...int64) {
	t.Helper()
	for _, id := range ids {
		if _, err := r.svc.Join(context.Background(), code, id); err != nil {
			t.Fatalf("join %d: %v", id, err)
		}
	}
}

func (r *roomRig) state(t *testing.T, id int64) (state, by string) {
	t.Helper()
	var b *string
	if err := r.svc.DB.QueryRow("SELECT state, ended_by FROM battle_rooms WHERE id = ?", id).Scan(&state, &b); err != nil {
		t.Fatal(err)
	}
	if b != nil {
		by = *b
	}
	return
}

func wantErr(t *testing.T, err error, want *RoomError) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %q", err, want.Message)
	}
}

func TestRoomLifecycle(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room := r.create(t, 1)
	if room.State != "waiting" || len(room.Code) != 4 || !room.Rated || len(room.Players) != 1 || !room.You.Host {
		t.Fatalf("created room: %+v", room)
	}
	if len(room.Problems) != 0 {
		t.Error("problems shown before the start")
	}
	r.joinAll(t, room.Code, 2)
	started, err := r.svc.Start(ctx, room.Code, 1)
	if err != nil {
		t.Fatal(err)
	}
	if started.State != "running" || len(started.Problems) != 2 || started.Note != "" {
		t.Fatalf("started: %+v", started)
	}
	if got := *started.EndsAt - *started.StartedAt; got != 30*60*1000 {
		t.Errorf("battle length %d ms, want 30 minutes", got)
	}
	var pinned int
	r.svc.DB.QueryRow("SELECT count(*) FROM battle_problems WHERE room_id = ? AND revision_id IS NOT NULL", room.ID).Scan(&pinned)
	if pinned != 2 {
		t.Errorf("pinned revisions = %d, want 2", pinned)
	}
	// A student sees battle names only.
	for _, p := range started.Players {
		if p.BattleName != "" {
			t.Errorf("student view carries a battle_name field: %+v", p)
		}
	}
	// Ending by the host writes ended at once.
	ended, err := r.svc.HostEnd(ctx, room.Code, 1)
	if err != nil {
		t.Fatal(err)
	}
	if ended.State != "ended" || ended.EndedBy != "host" || ended.EndedAt == nil {
		t.Fatalf("host end: %+v", ended)
	}
}

func TestStartNeverPicksUnaccepted(t *testing.T) {
	r := newRoomRig(t)
	room, err := r.svc.Create(context.Background(), 1, RoomInput{Topics: []string{"arrays"}, Problems: 1, Minutes: 30})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.DB.Exec(`UPDATE problems SET tags = '["ai draft"]', origin = 'manual', solution_by_person = 1 WHERE id IN (1, 2)`); err != nil {
		t.Fatal(err)
	}
	started, err := r.svc.Start(context.Background(), room.Code, 1)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := r.svc.DB.QueryRow("SELECT problem_id FROM battle_problems WHERE room_id = ?", room.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if len(started.Problems) != 1 || id != 3 {
		t.Fatalf("started problems = %+v with problem id %d, want reviewed problem 3", started.Problems, id)
	}
}

func TestCreateRules(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	bad := []RoomInput{
		{Topics: nil, Problems: 1, Minutes: 30},
		{Topics: []string{"nope"}, Problems: 1, Minutes: 30},
		{Topics: []string{"graphs"}, Problems: 1, Minutes: 30}, // no eligible problem
		{Topics: []string{"arrays"}, Problems: 0, Minutes: 30},
		{Topics: []string{"arrays"}, Problems: 6, Minutes: 30},
		{Topics: []string{"arrays"}, Problems: 1, Minutes: 9},
		{Topics: []string{"arrays"}, Problems: 1, Minutes: 91},
		{Topics: []string{"arrays"}, Difficulty: "hard", Problems: 1, Minutes: 30}, // nothing hard
		{Topics: []string{"arrays"}, Difficulty: "wild", Problems: 1, Minutes: 30},
	}
	for i, in := range bad {
		if _, err := r.svc.Create(ctx, 1, in); err == nil || errors.Is(err, ErrHasOpenRoom) {
			t.Errorf("case %d: err = %v, want a refusal", i, err)
		}
	}
	// Count is capped by the matching pool: mixed arrays has 3, easy has 2.
	room, err := r.svc.Create(ctx, 1, RoomInput{Topics: []string{"arrays"}, Difficulty: "easy", Problems: 5, Minutes: 30})
	if err != nil {
		t.Fatal(err)
	}
	if room.ProblemCount != 2 || room.Note == "" {
		t.Errorf("count = %d note %q, want 2 with a note", room.ProblemCount, room.Note)
	}
	// One open room as host.
	_, err = r.svc.Create(ctx, 1, arrays)
	wantErr(t, err, ErrHasOpenRoom)
	// Unrated choice is kept.
	no := false
	other, err := r.svc.Create(ctx, 2, RoomInput{Topics: []string{"arrays"}, Problems: 1, Minutes: 10, Rated: &no})
	if err != nil || other.Rated {
		t.Fatalf("unrated: %+v, %v", other, err)
	}
}

func TestUpdateWhileWaitingOnly(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room := r.create(t, 1)
	no := false
	in := RoomInput{Topics: []string{"arrays", "math"}, Difficulty: "medium", Problems: 1, Minutes: 45, Rated: &no}
	upd, err := r.svc.Update(ctx, room.Code, 1, in)
	if err != nil {
		t.Fatal(err)
	}
	if upd.Minutes != 45 || upd.Rated || upd.Difficulty != "medium" || len(upd.Topics) != 2 {
		t.Errorf("updated: %+v", upd)
	}
	_, err = r.svc.Update(ctx, room.Code, 2, in)
	wantErr(t, err, ErrNotHost)
	if _, err := r.svc.Start(ctx, room.Code, 1); err != nil {
		t.Fatal(err)
	}
	_, err = r.svc.Update(ctx, room.Code, 1, in)
	wantErr(t, err, ErrNotWaiting)
}

func TestPlayersCapFromSettings(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	r.set(t, "battles_players_max", "3")
	room := r.create(t, 1)
	r.joinAll(t, room.Code, 2, 3)
	_, err := r.svc.Join(ctx, room.Code, 4)
	wantErr(t, err, ErrRoomFull)
	// A player who left frees a seat.
	if _, err := r.svc.Leave(ctx, room.Code, 3); err != nil {
		t.Fatal(err)
	}
	r.joinAll(t, room.Code, 4)
}

func TestLeaveAndRejoin(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room := r.create(t, 1)
	r.joinAll(t, room.Code, 2)
	left, err := r.svc.Leave(ctx, room.Code, 2)
	if err != nil || !left.You.Left {
		t.Fatalf("leave: %+v, %v", left, err)
	}
	back, err := r.svc.Join(ctx, room.Code, 2)
	if err != nil || back.You.Left || !back.You.Player {
		t.Fatalf("rejoin waiting: %+v, %v", back, err)
	}
	// The host leaves and stays the host; the room starts without them
	// counting as a player.
	if _, err := r.svc.Leave(ctx, room.Code, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Create(ctx, 1, arrays); !errors.Is(err, ErrHasOpenRoom) {
		t.Errorf("host who left may make another room: %v", err)
	}
	if _, err := r.svc.Start(ctx, room.Code, 1); err != nil {
		t.Fatalf("host who left starts: %v", err)
	}
	// Player 2 leaves the running battle and comes back.
	if _, err := r.svc.Leave(ctx, room.Code, 2); err != nil {
		t.Fatal(err)
	}
	back, err = r.svc.Join(ctx, room.Code, 2)
	if err != nil || back.You.Left {
		t.Fatalf("rejoin running: %+v, %v", back, err)
	}
	// A stranger cannot join a running room.
	_, err = r.svc.Join(ctx, room.Code, 3)
	wantErr(t, err, ErrNotWaiting)
	_, err = r.svc.Leave(ctx, room.Code, 3)
	wantErr(t, err, ErrNotPlayer)
}

func TestLeftWaitingPlayersAreDroppedAtStart(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room := r.create(t, 1)
	r.joinAll(t, room.Code, 2)
	r.svc.Leave(ctx, room.Code, 2)
	started, err := r.svc.Start(ctx, room.Code, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(started.Players) != 1 {
		t.Errorf("players = %d, want 1", len(started.Players))
	}
	_, err = r.svc.Join(ctx, room.Code, 2)
	wantErr(t, err, ErrNotWaiting)
}

func TestGiveUp(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room := r.create(t, 1)
	r.joinAll(t, room.Code, 2)
	_, err := r.svc.GiveUp(ctx, room.Code, 2)
	wantErr(t, err, ErrNotRunning)
	if _, err := r.svc.Start(ctx, room.Code, 1); err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.GiveUp(ctx, room.Code, 2)
	if err != nil {
		t.Fatal(err)
	}
	var me PlayerView
	for _, p := range got.Players {
		if p.Me {
			me = p
		}
	}
	if !me.GaveUp || !me.Finished || !got.You.GaveUp {
		t.Errorf("after give up: %+v", me)
	}
	_, err = r.svc.GiveUp(ctx, room.Code, 2)
	wantErr(t, err, ErrGaveUp)
	_, err = r.svc.GiveUp(ctx, room.Code, 3)
	wantErr(t, err, ErrNotPlayer)
}

func TestAllFinishedWithLeavers(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name         string
		leaverGaveUp bool
		wantEnded    bool
	}{{"leaver gave up", true, true}, {"leaver did not", false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRoomRig(t)
			room := r.create(t, 1)
			r.joinAll(t, room.Code, 2)
			if _, err := r.svc.Start(ctx, room.Code, 1); err != nil {
				t.Fatal(err)
			}
			if tc.leaverGaveUp {
				if _, err := r.svc.GiveUp(ctx, room.Code, 2); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := r.svc.Leave(ctx, room.Code, 2); err != nil {
				t.Fatal(err)
			}
			if _, err := r.svc.GiveUp(ctx, room.Code, 1); err != nil {
				t.Fatal(err)
			}
			if err := r.svc.Sweep(ctx); err != nil {
				t.Fatal(err)
			}
			state, by := r.state(t, room.ID)
			if tc.wantEnded && (state != "ended" || by != "all_finished") {
				t.Errorf("state %s by %q, want ended by all_finished", state, by)
			}
			if !tc.wantEnded && state != "running" {
				t.Errorf("state %s, want running: a leaver who did not give up is not finished", state)
			}
		})
	}
}

func TestAllFinishedCountsSolvers(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room := r.create(t, 1)
	if _, err := r.svc.Start(ctx, room.Code, 1); err != nil {
		t.Fatal(err)
	}
	// Stage F writes these rows; only the solved count matters here.
	for pos := 1; pos <= 2; pos++ {
		if _, err := r.svc.DB.Exec(`INSERT INTO battle_submissions (room_id, user_id, position, problem_id, revision_id, kind, language, source, created_at, verdict, solved)
			SELECT room_id, 1, position, problem_id, revision_id, 'submit', 'cpp17', 'x', 0, 'accepted', 1 FROM battle_problems WHERE room_id = ? AND position = ?`, room.ID, pos); err != nil {
			t.Fatal(err)
		}
		if err := r.svc.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		state, by := r.state(t, room.ID)
		if pos == 1 && state != "running" {
			t.Fatalf("ended after one of two problems")
		}
		if pos == 2 && (state != "ended" || by != "all_finished") {
			t.Fatalf("state %s by %q after solving both", state, by)
		}
	}
}

func TestTimerEndAndRestartKeepsEndsAt(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room := r.create(t, 1)
	started, err := r.svc.Start(ctx, room.Code, 1)
	if err != nil {
		t.Fatal(err)
	}
	// A new Service on the same database, as after a restart.
	again := &Service{DB: r.svc.DB, Pins: r.pins, Now: r.svc.Now}
	r.advance(29 * time.Minute)
	if err := again.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if state, _ := r.state(t, room.ID); state != "running" {
		t.Fatalf("ended early: %s", state)
	}
	got, err := again.Get(ctx, room.Code, Viewer{ID: 1, Role: auth.Student})
	if err != nil || *got.EndsAt != *started.EndsAt {
		t.Fatalf("ends_at changed across restart: %v vs %v (%v)", got, started.EndsAt, err)
	}
	r.advance(2 * time.Minute)
	if err := again.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	state, by := r.state(t, room.ID)
	if state != "ended" || by != "timer" {
		t.Errorf("state %s by %q, want ended by timer", state, by)
	}
	var endedAt int64
	r.svc.DB.QueryRow("SELECT ended_at FROM battle_rooms WHERE id = ?", room.ID).Scan(&endedAt)
	if endedAt != *started.EndsAt {
		t.Errorf("timer end stamped %d, want ends_at %d", endedAt, *started.EndsAt)
	}
}

func TestAdminEndAndHostEndAtOnce(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room := r.create(t, 1)
	if _, err := r.svc.Start(ctx, room.Code, 1); err != nil {
		t.Fatal(err)
	}
	_, err := r.svc.HostEnd(ctx, room.Code, 2)
	wantErr(t, err, ErrNotHost)
	ended, err := r.svc.AdminEnd(ctx, room.ID, Viewer{ID: 9, Role: auth.Admin})
	if err != nil || ended.State != "ended" || ended.EndedBy != "admin" {
		t.Fatalf("admin end: %+v, %v", ended, err)
	}
	_, err = r.svc.AdminEnd(ctx, room.ID, Viewer{ID: 9, Role: auth.Admin})
	wantErr(t, err, ErrNotOpen)
	_, err = r.svc.AdminEnd(ctx, 999, Viewer{ID: 9, Role: auth.Admin})
	wantErr(t, err, ErrNoRoom)
	// A waiting room that is ended is closed.
	w := r.create(t, 1)
	closed, err := r.svc.HostEnd(ctx, w.Code, 1)
	if err != nil || closed.State != "closed" {
		t.Fatalf("host end of a waiting room: %+v, %v", closed, err)
	}
}

func TestAdminViewShowsRealAndBattleName(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room := r.create(t, 1)
	got, err := r.svc.AdminEnd(ctx, room.ID, Viewer{ID: 9, Role: auth.Admin})
	if err != nil {
		t.Fatal(err)
	}
	if p := got.Players[0]; p.Name != "Asha" || p.BattleName == "" {
		t.Errorf("admin sees %+v, want real name with battle name beside it", p)
	}
}

func TestBlockedStudentRefusedAndRemoved(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room := r.create(t, 1)
	r.joinAll(t, room.Code, 2)
	if err := r.svc.Block(ctx, 2, "spam"); err != nil {
		t.Fatal(err)
	}
	got, _ := r.svc.Get(ctx, room.Code, Viewer{ID: 1, Role: auth.Student})
	if len(got.Players) != 1 {
		t.Errorf("blocked player still in the waiting room: %d players", len(got.Players))
	}
	_, err := r.svc.Join(ctx, room.Code, 2)
	wantErr(t, err, ErrBlocked)
	_, err = r.svc.Create(ctx, 2, arrays)
	wantErr(t, err, ErrBlocked)
}

func TestCreateDuringContest(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	r.contests.running = true
	// Allowed while the setting is on (the default).
	room := r.create(t, 1)
	r.svc.HostEnd(ctx, room.Code, 1)
	r.set(t, "battles_during_contest", "0")
	_, err := r.svc.Create(ctx, 1, arrays)
	wantErr(t, err, ErrContestRunning)
	if ErrContestRunning.Message != "Battles can't start while a contest is running. Try again after it ends." {
		t.Errorf("message: %q", ErrContestRunning.Message)
	}
	r.contests.running = false
	r.create(t, 1)
}

func TestParallelJoinsStopAtTheCap(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	r.set(t, "battles_players_max", "3")
	for i := int64(5); i <= 12; i++ {
		r.user(t, i, fmt.Sprintf("u%d@college.edu", i), fmt.Sprintf("Kid%d", i), "student")
	}
	room := r.create(t, 1)
	var wg sync.WaitGroup
	var mu sync.Mutex
	joined := 0
	for id := int64(2); id <= 12; id++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.svc.Join(ctx, room.Code, id)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				joined++
			} else if !errors.Is(err, ErrRoomFull) {
				t.Errorf("join %d: %v", id, err)
			}
		}()
	}
	wg.Wait()
	var n int
	r.svc.DB.QueryRow("SELECT count(*) FROM battle_players WHERE room_id = ? AND left_at IS NULL", room.ID).Scan(&n)
	if n != 3 || joined != 2 {
		t.Errorf("players = %d, joins accepted = %d, want 3 and 2", n, joined)
	}
}

func TestDoubleStart(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room := r.create(t, 1)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.svc.Start(ctx, room.Code, 1)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				ok++
			} else if !errors.Is(err, ErrNotWaiting) {
				t.Errorf("start: %v", err)
			}
		}()
	}
	wg.Wait()
	var n int
	r.svc.DB.QueryRow("SELECT count(*) FROM battle_problems WHERE room_id = ?", room.ID).Scan(&n)
	if ok != 1 || n != 2 {
		t.Errorf("starts accepted = %d, problems = %d, want 1 and 2", ok, n)
	}
}

func TestStartPicksWhatThereIsAndRefusesNone(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room, err := r.svc.Create(ctx, 1, RoomInput{Topics: []string{"arrays"}, Problems: 3, Minutes: 20})
	if err != nil {
		t.Fatal(err)
	}
	// One of the three is archived between Create and Start.
	r.svc.DB.Exec("UPDATE problems SET archived = 1 WHERE id = 3")
	got, err := r.svc.Start(ctx, room.Code, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Problems) != 2 || got.Note == "" {
		t.Errorf("problems %d note %q, want 2 with a note", len(got.Problems), got.Note)
	}
	r.svc.HostEnd(ctx, room.Code, 1)
	room2 := r.create(t, 1)
	r.svc.DB.Exec("UPDATE problems SET archived = 1")
	_, err = r.svc.Start(ctx, room2.Code, 1)
	wantErr(t, err, ErrNoProblems)
	if state, _ := r.state(t, room2.ID); state != "waiting" {
		t.Errorf("refused start left the room %s", state)
	}
}

func TestStartPicksUnsolvedProblemsFirst(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	// Asha solved problems 1 and 2 in an earlier battle.
	r.svc.DB.Exec(`INSERT INTO battle_rooms (id, code, host_id, state, topics, difficulty, problem_count, minutes, rated_choice, created_at)
		VALUES (50, 'OLDR', 1, 'ended', '[]', 'mixed', 2, 20, 1, 0)`)
	for _, p := range []int{1, 2} {
		if _, err := r.svc.DB.Exec(`INSERT INTO battle_submissions (room_id, user_id, position, problem_id, revision_id, kind, language, source, created_at, verdict, solved)
			VALUES (50, 1, ?, ?, ?, 'submit', 'cpp17', 'x', 0, 'accepted', 1)`, p, p, p); err != nil {
			t.Fatal(err)
		}
	}
	room, err := r.svc.Create(ctx, 1, RoomInput{Topics: []string{"arrays"}, Problems: 1, Minutes: 20})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Start(ctx, room.Code, 1); err != nil {
		t.Fatal(err)
	}
	var pid int
	r.svc.DB.QueryRow("SELECT problem_id FROM battle_problems WHERE room_id = ?", room.ID).Scan(&pid)
	if pid != 3 {
		t.Errorf("picked problem %d, want 3 (the one nobody solved)", pid)
	}
}

func TestCodeReuseAfterEndAndAddressById(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	r.svc.Codes = func() string { return "ABCD" }
	room := r.create(t, 1)
	if _, err := r.svc.Create(ctx, 2, arrays); !errors.Is(err, ErrCodeBusy) {
		t.Fatalf("second room with a taken code: %v, want 503 try again", err)
	}
	if ErrCodeBusy.Status != 503 || ErrCodeBusy.Message != "Try again." {
		t.Errorf("code busy refusal: %+v", ErrCodeBusy)
	}
	if _, err := r.svc.HostEnd(ctx, room.Code, 1); err != nil {
		t.Fatal(err)
	}
	// An ended room is not found by its code, and the code is free again.
	_, err := r.svc.Get(ctx, "ABCD", Viewer{ID: 1, Role: auth.Student})
	wantErr(t, err, ErrNoRoom)
	second, err := r.svc.Create(ctx, 2, arrays)
	if err != nil || second.Code != "ABCD" || second.ID == room.ID {
		t.Fatalf("reuse: %+v, %v", second, err)
	}
	// The ended room is still addressable by id.
	got, err := r.svc.AdminEnd(ctx, room.ID, Viewer{Role: auth.Admin})
	wantErr(t, err, ErrNotOpen)
	_ = got
	// Lower case and spaces in a code are forgiven.
	if _, err := r.svc.Get(ctx, " abcd ", Viewer{ID: 2, Role: auth.Student}); err != nil {
		t.Errorf("lower case code: %v", err)
	}
}

func TestWaitingRoomClosesAfterThirtyMinutes(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room := r.create(t, 1)
	r.advance(29 * time.Minute)
	r.svc.Sweep(ctx)
	if state, _ := r.state(t, room.ID); state != "waiting" {
		t.Fatalf("closed after 29 minutes: %s", state)
	}
	r.advance(time.Minute)
	if err := r.svc.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if state, _ := r.state(t, room.ID); state != "closed" {
		t.Fatalf("state %s after 30 minutes, want closed", state)
	}
	// The host may make a new room, with the same code.
	r.create(t, 1)
}

func TestRunningRoomIsHiddenFromStrangers(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	room := r.create(t, 1)
	if _, err := r.svc.Get(ctx, room.Code, Viewer{ID: 3, Role: auth.Student}); err != nil {
		t.Errorf("a waiting room is visible to any student: %v", err)
	}
	if _, err := r.svc.Start(ctx, room.Code, 1); err != nil {
		t.Fatal(err)
	}
	_, err := r.svc.Get(ctx, room.Code, Viewer{ID: 3, Role: auth.Student})
	wantErr(t, err, ErrNoRoom)
	if _, err := r.svc.Get(ctx, room.Code, Viewer{ID: 1, Role: auth.Student}); err != nil {
		t.Errorf("player: %v", err)
	}
}

func TestRateLimits(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	for i := 0; i < createPerHour; i++ {
		room := r.create(t, 1)
		r.svc.HostEnd(ctx, room.Code, 1)
	}
	_, err := r.svc.Create(ctx, 1, arrays)
	wantErr(t, err, ErrRateLimited)
	r.advance(time.Hour + time.Second)
	r.create(t, 1)

	// 30 joins an hour, counted in memory; each join of an ended room
	// still costs one.
	r.svc.HostEnd(ctx, mustOpenCode(t, r, 1), 1)
	host := r.create(t, 2)
	for i := 0; i < joinPerHour; i++ {
		if _, err := r.svc.Join(ctx, host.Code, 3); err != nil {
			t.Fatalf("join %d: %v", i, err)
		}
	}
	_, err = r.svc.Join(ctx, host.Code, 3)
	wantErr(t, err, ErrRateLimited)
	r.advance(time.Hour + time.Second)
	if _, err := r.svc.Join(ctx, host.Code, 3); err != nil {
		t.Errorf("after the hour: %v", err)
	}
}

func mustOpenCode(t *testing.T, r *roomRig, host int64) string {
	t.Helper()
	var code string
	if err := r.svc.DB.QueryRow("SELECT code FROM battle_rooms WHERE host_id = ? AND state IN ('waiting', 'running')", host).Scan(&code); err != nil {
		t.Fatal(err)
	}
	return code
}

func TestOneRoomAtATime(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	a := r.create(t, 1)
	b := r.create(t, 2)
	_, err := r.svc.Join(ctx, a.Code, 2)
	wantErr(t, err, ErrInOtherRoom)
	r.joinAll(t, a.Code, 3)
	_, err = r.svc.Join(ctx, b.Code, 3)
	wantErr(t, err, ErrInOtherRoom)
	if _, err := r.svc.Leave(ctx, a.Code, 3); err != nil {
		t.Fatal(err)
	}
	r.joinAll(t, b.Code, 3)
}
