package battles

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/db"
)

type rig struct {
	svc  *Service
	pins *fakePins
	now  time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if _, err := db.Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO users (id, email, name, role, created_at) VALUES (1, 'a@college.edu', 'Asha', 'student', 0)`); err != nil {
		t.Fatal(err)
	}
	r := &rig{pins: &fakePins{}, now: time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)}
	r.svc = &Service{DB: d, Pins: r.pins, Now: func() time.Time { return r.now }}
	return r
}

// problem inserts a bank problem; validated problems have validated_hash
// equal to content_hash.
func (r *rig) problem(t *testing.T, id int64, difficulty string, allowed bool, topics string, validated, archived, deleted bool) {
	t.Helper()
	vh := "NULL"
	if validated {
		vh = "'h'"
	}
	_, err := r.svc.DB.Exec(fmt.Sprintf(`INSERT INTO problems (id, slug, title, time_limit_ms, memory_limit_mb, checker, reference_language,
		created_at, updated_at, content_hash, validated_hash, difficulty, battle_allowed, battle_topics, archived, deleted)
		VALUES (%d, 'p%d', 'P%d', 1000, 256, 'tokens', 'cpp17', 0, 0, 'h', %s, '%s', %d, '%s', %d, %d)`,
		id, id, id, vh, difficulty, b2i(allowed), topics, b2i(archived), b2i(deleted)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.DB.Exec(`INSERT INTO problem_revisions (id, problem_id, rev, content_hash, title, created_at, subtasks)
		VALUES (?, ?, 1, 'h', 'P', 0, '[]')`, id, id); err != nil {
		t.Fatal(err)
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestOnDefaultsToOff(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if on, err := r.svc.On(ctx); err != nil || on {
		t.Fatalf("default: %v, %v, want off", on, err)
	}
	for v, want := range map[string]bool{"1": true, "0": false, "": false, "yes": false} {
		if _, err := r.svc.DB.Exec(`INSERT INTO settings (key, value, updated_at) VALUES ('battles_on', ?, 0)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, v); err != nil {
			t.Fatal(err)
		}
		if on, err := r.svc.On(ctx); err != nil || on != want {
			t.Errorf("value %q: %v, %v, want %v", v, on, err, want)
		}
	}
}

func TestPoolCountsEligibleProblemsByTopicAndDifficulty(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.problem(t, 1, "easy", true, `["arrays"]`, true, false, false)
	r.problem(t, 2, "medium", true, `["arrays","math"]`, true, false, false)
	r.problem(t, 3, "", true, `["math"]`, true, false, false)
	r.problem(t, 4, "hard", false, `["math"]`, true, false, false) // not allowed
	r.problem(t, 5, "hard", true, `[]`, true, false, false)        // no topic
	r.problem(t, 6, "hard", true, `["math"]`, false, false, false) // not validated
	r.problem(t, 7, "hard", true, `["math"]`, true, true, false)   // archived
	r.problem(t, 8, "hard", true, `["math"]`, true, false, true)   // deleted
	got, err := r.svc.Pool(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Eligible != 3 {
		t.Errorf("eligible = %d, want 3", got.Eligible)
	}
	if len(got.Topics) != len(Topics) {
		t.Fatalf("%d topics listed, want all %d, empty ones with zero counts", len(got.Topics), len(Topics))
	}
	want := map[string]TopicCount{
		"arrays": {ID: "arrays", Name: "Arrays", Easy: 1, Medium: 1, Total: 2},
		"math":   {ID: "math", Name: "Math", Medium: 1, Unset: 1, Total: 2},
		"graphs": {ID: "graphs", Name: "Graphs"},
	}
	for _, tc := range got.Topics {
		if w, ok := want[tc.ID]; ok && tc != w {
			t.Errorf("%s: got %+v, want %+v", tc.ID, tc, w)
		}
	}
}

func TestPoolCountsSkipUnaccepted(t *testing.T) {
	r := newRig(t)
	r.problem(t, 1, "easy", true, `["arrays"]`, true, false, false)
	r.problem(t, 2, "medium", true, `["arrays"]`, true, false, false)
	if _, err := r.svc.DB.Exec(`UPDATE problems SET tags = '["ai draft"]', origin = 'manual', solution_by_person = 1 WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	pool, err := r.svc.EligibleProblems(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(pool) != 1 || pool[0].ID != 1 {
		t.Fatalf("pool = %+v, want only problem 1", pool)
	}
}

func TestPoolDropsProblemsPinnedInAnOpenContest(t *testing.T) {
	r := newRig(t)
	r.problem(t, 1, "easy", true, `["arrays"]`, true, false, false)
	r.pins.pinned = true
	got, err := r.svc.Pool(context.Background())
	if err != nil || got.Eligible != 0 {
		t.Fatalf("pinned: %+v, %v, want none eligible", got, err)
	}
}

func TestBattleNote(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.problem(t, 1, "easy", true, `["arrays"]`, true, false, false)
	r.problem(t, 2, "easy", true, `["arrays"]`, true, false, false)
	r.problem(t, 3, "easy", true, `["arrays"]`, true, false, false)
	room := func(id int64, state string, startedAgo time.Duration, problem int64) {
		started := r.now.Add(-startedAgo).UnixMilli()
		if _, err := r.svc.DB.Exec(`INSERT INTO battle_rooms (id, code, host_id, state, problem_count, minutes, created_at, started_at)
			VALUES (?, ?, 1, ?, 1, 30, 0, ?)`, id, fmt.Sprintf("R%03d", id), state, started); err != nil {
			t.Fatal(err)
		}
		if _, err := r.svc.DB.Exec(`INSERT INTO battle_problems (room_id, position, problem_id, revision_id) VALUES (?, 1, ?, ?)`, id, problem, problem); err != nil {
			t.Fatal(err)
		}
	}
	day := 24 * time.Hour
	check := func(label string, want string, ids ...int64) {
		t.Helper()
		got, err := r.svc.BattleNote(ctx, ids)
		if err != nil || got != want {
			t.Errorf("%s: got %q, %v, want %q", label, got, err, want)
		}
	}
	check("never used", "", 1, 2, 3)
	room(1, "running", time.Hour, 1)
	room(2, "ended", 10*day, 2)
	room(3, "ended", 40*day, 3)
	check("running", "running", 1)
	check("recent", "recent", 2)
	check("older than 30 days", "", 3)
	check("running beats recent", "running", 2, 1)
	check("no ids", "")
}
