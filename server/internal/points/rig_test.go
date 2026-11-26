package points

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/contests"
	"github.com/Sarthaks-24/podium/internal/db"
)

var t0 = time.Date(2026, 10, 24, 18, 0, 0, 0, time.UTC)

func at(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }

var owner = contests.Actor{ID: 1, Email: "owner@college.edu", Role: "owner"}

// rig is a database, a contests service and a points service sharing one
// clock. Students are users 2 to 9; user 1 is the owner.
type rig struct {
	t    testing.TB
	db   *sql.DB
	now  *time.Time
	cs   *contests.Service
	pts  *Service
	next int
}

func newRig(t testing.TB) *rig {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if _, err := db.Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO users (id, email, name, role, created_at) VALUES (1, 'owner@college.edu', 'Owner', 'owner', 0)`); err != nil {
		t.Fatal(err)
	}
	for i := 2; i <= 9; i++ {
		if _, err := d.Exec(`INSERT INTO users (id, email, name, role, created_at) VALUES (?, ?, ?, 'student', 0)`,
			i, fmt.Sprintf("s%d@college.edu", i), fmt.Sprintf("Student %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Exec(`INSERT INTO problems (id, slug, title, time_limit_ms, memory_limit_mb, checker, reference_language, created_at, updated_at, content_hash, validated_hash)
		VALUES (1, 'p1', 'Problem 1', 1000, 256, 'tokens', 'cpp17', 0, 0, 'h1', 'h1')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO problem_revisions (id, problem_id, rev, content_hash, title, created_at, subtasks) VALUES (1, 1, 1, 'h1', 'Problem 1', 0, '[{"idx":1,"points":100}]')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO subtasks (problem_id, idx, points) VALUES (1, 1, 100)`); err != nil {
		t.Fatal(err)
	}
	now := at(-60)
	r := &rig{t: t, db: d, now: &now}
	clock := func() time.Time { return *r.now }
	r.cs = &contests.Service{DB: d, Now: clock, BoardEvery: time.Nanosecond}
	r.pts = &Service{DB: d, Contests: r.cs, Now: clock, Budget: 20 * time.Second}
	return r
}

// contest makes a published contest that starts at t0 and ends two hours
// later, with a 30 minute freeze.
func (r *rig) contest(graded, hold bool) int64 {
	r.t.Helper()
	ctx := context.Background()
	r.next++
	c, err := r.cs.Create(ctx, contests.Edit{Title: fmt.Sprintf("Week %d", r.next), StartsAt: t0, EndsAt: at(120), PracticeAfterEnd: true,
		MinGapS: 30, MaxPerProblem: 15, Languages: []string{"cpp17"}, FreezeMinutes: 30, HoldReveal: hold, Graded: graded}, 1, "")
	if err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.cs.SetProblems(ctx, c.ID, []contests.ProblemChoice{{ProblemID: 1, Label: "A"}}, owner, nil); err != nil {
		r.t.Fatal(err)
	}
	r.exec(`UPDATE contests SET published = 1 WHERE id = ?`, c.ID)
	return c.ID
}

// live adds a graded contest that is running at minute 200.
func (r *rig) live() {
	r.t.Helper()
	r.exec(`INSERT INTO contests (id, slug, title, starts_at, ends_at, created_at, updated_at, graded, published, languages, honour_text)
		VALUES (50, 'live', 'Live', ?, ?, 0, 0, 1, 1, '["cpp17"]', '')`, at(180).UnixMilli(), at(400).UnixMilli())
}

func (r *rig) exec(q string, args ...any) {
	r.t.Helper()
	if _, err := r.db.Exec(q, args...); err != nil {
		r.t.Fatalf("%v: %s", err, q)
	}
}

// submit writes one judged Submit that earned n, then invalidates the board
// as judging does.
func (r *rig) submit(contest, user int64, n, minute int, practice bool) {
	r.t.Helper()
	p := 0
	if practice {
		p = 1
	}
	r.exec(`INSERT INTO submissions (problem_id, contest_id, user_id, kind, language, source, source_sha, state, verdict, score, result, earned, created_at, practice)
		VALUES (1, ?, ?, 'submit', 'cpp17', 'x', 'x', 'done', 'WA', ?, '', ?, ?, ?)`, contest, user, n, fmt.Sprintf("[%d]", n), at(minute).UnixMilli(), p)
	r.cs.Invalidate(contest)
}

// rejudge rewrites a user's earned points on every submission of the
// contest, as a rejudge with a corrected problem would.
func (r *rig) rejudge(contest, user int64, n int) {
	r.t.Helper()
	r.exec(`UPDATE submissions SET earned = ?, score = ? WHERE contest_id = ? AND user_id = ?`, fmt.Sprintf("[%d]", n), n, contest, user)
	r.cs.Invalidate(contest)
}

func (r *rig) opened(contest, user int64) {
	r.t.Helper()
	r.exec(`INSERT INTO contest_starts (contest_id, user_id, started_at, honour_accepted_at) VALUES (?, ?, ?, ?)`, contest, user, t0.UnixMilli(), t0.UnixMilli())
	r.cs.Invalidate(contest)
}

func (r *rig) exclude(contest, user int64) {
	r.t.Helper()
	r.exec(`INSERT INTO integrity_cases (contest_id, user_id, decision, reason, decided_by, decided_at) VALUES (?, ?, 'excluded', 'copied', 1, 1)
		ON CONFLICT (contest_id, user_id) DO UPDATE SET decision = 'excluded'`, contest, user)
	r.cs.Invalidate(contest)
}

func (r *rig) reverse(contest, user int64) {
	r.t.Helper()
	r.exec(`UPDATE integrity_cases SET decision = 'warning' WHERE contest_id = ? AND user_id = ?`, contest, user)
	r.cs.Invalidate(contest)
}

func (r *rig) extend(contest, user int64, minutes int) {
	r.t.Helper()
	r.exec(`INSERT INTO contest_extensions (contest_id, user_id, minutes) VALUES (?, ?, ?)`, contest, user, minutes)
	r.cs.Invalidate(contest)
}

func (r *rig) reveal(contest int64) {
	r.t.Helper()
	c, err := r.cs.Get(context.Background(), contest)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := r.cs.Reveal(context.Background(), c, owner); err != nil {
		r.t.Fatal(err)
	}
}

// sweepAt moves the clock to ten seconds past the minute and runs one sweep,
// so a board never counts as served inside its refresh window.
func (r *rig) sweepAt(min int) {
	r.t.Helper()
	*r.now = at(min).Add(10 * time.Second)
	if err := r.pts.Sweep(context.Background()); err != nil {
		r.t.Fatal(err)
	}
}

// award is one stored award; ok is false when there is no row.
type award struct {
	Place, Field, Points int
	Removed              bool
	Reason               string
}

func (r *rig) award(contest, user int64) (a award, ok bool) {
	r.t.Helper()
	var removed sql.NullInt64
	var reason sql.NullString
	err := r.db.QueryRow(`SELECT place, field, points, removed_at, removed_reason FROM contest_points_awards WHERE contest_id = ? AND user_id = ?`,
		contest, user).Scan(&a.Place, &a.Field, &a.Points, &removed, &reason)
	if err == sql.ErrNoRows {
		return a, false
	}
	if err != nil {
		r.t.Fatal(err)
	}
	a.Removed, a.Reason = removed.Valid, reason.String
	return a, true
}

func (r *rig) awards(contest int64) int {
	r.t.Helper()
	var n int
	if err := r.db.QueryRow(`SELECT count(*) FROM contest_points_awards WHERE contest_id = ?`, contest).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

func (r *rig) hasFinal(contest int64) bool {
	r.t.Helper()
	var n int
	if err := r.db.QueryRow(`SELECT count(*) FROM contest_points_finals WHERE contest_id = ?`, contest).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n == 1
}
