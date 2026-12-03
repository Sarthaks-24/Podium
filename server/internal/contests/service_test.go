package contests

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/db"
)

func TestUnlimitedNeedsWait(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	e := Edit{Title: "Unlimited", StartsAt: t0, EndsAt: at(120), MinGapS: 5,
		MaxPerProblem: 15, UnlimitedSubmissions: true, Languages: []string{"cpp17"}}
	if _, err := r.svc.Create(ctx, e, 1, ""); err == nil {
		t.Fatal("unlimited submissions with a 5 second wait were accepted")
	} else {
		var fields FieldErrors
		if !errors.As(err, &fields) || fields["min_gap_s"] != "With unlimited submissions, set a wait of at least 10 seconds." {
			t.Fatalf("5 second wait error = %v, want min_gap_s validation", err)
		}
	}
	e.MinGapS = 10
	c, err := r.svc.Create(ctx, e, 1, "")
	if err != nil || !c.UnlimitedSubmissions {
		t.Fatalf("create with a 10 second wait: contest %+v, error %v", c, err)
	}
	e.UnlimitedSubmissions = false
	updated, err := r.svc.Update(ctx, c.ID, e, owner)
	if err != nil || updated.UnlimitedSubmissions {
		t.Fatalf("update unlimited off: contest %+v, error %v", updated, err)
	}
	e.UnlimitedSubmissions = true
	updated, err = r.svc.Update(ctx, c.ID, e, owner)
	if err != nil || !updated.UnlimitedSubmissions {
		t.Fatalf("update unlimited on: contest %+v, error %v", updated, err)
	}
}

type svcRig struct {
	svc *Service
	now *time.Time
}

func newSvc(t testing.TB) *svcRig {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if _, err := db.Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO users (id, email, name, role, created_at) VALUES
		(1, 'owner@college.edu', 'Owner', 'owner', 0), (2, 'asha@college.edu', 'Asha', 'student', 0), (3, 'bilal@college.edu', '', 'student', 0)`); err != nil {
		t.Fatal(err)
	}
	now := t0.Add(-time.Hour)
	r := &svcRig{now: &now}
	r.svc = &Service{DB: d, Now: func() time.Time { return *r.now }}
	return r
}

func (r *svcRig) contest(t testing.TB, mutate func(*Edit)) *Contest {
	t.Helper()
	e := Edit{Title: "Week 1", StartsAt: t0, EndsAt: at(120), PracticeAfterEnd: true, MinGapS: 30,
		MaxPerProblem: 15, Languages: []string{"cpp17"}, FreezeMinutes: 30}
	if mutate != nil {
		mutate(&e)
	}
	c, err := r.svc.Create(context.Background(), e, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStudentBoardVariants(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	c := r.contest(t, func(e *Edit) { e.HoldReveal = true })
	variant := func(when time.Time) string {
		*r.now = when
		c, _ = r.svc.Get(ctx, c.ID)
		st, _ := r.svc.State(ctx, c, 2)
		v, err := r.svc.StudentVariant(ctx, c, st)
		if err != nil {
			return err.Error()
		}
		return v
	}
	if v := variant(at(60)); v != VariantFull {
		t.Errorf("before the freeze: %s", v)
	}
	if v := variant(at(95)); v != VariantFrozen {
		t.Errorf("during the freeze: %s", v)
	}
	if v := variant(at(130)); v != VariantFrozen {
		t.Errorf("held after the end: %s", v)
	}
	if err := r.svc.Reveal(ctx, c, owner); err != nil {
		t.Fatal(err)
	}
	if v := variant(at(131)); v != VariantFull {
		t.Errorf("after the reveal: %s", v)
	}
}

// End now 30 s into the freeze, with the freeze the console sends (the
// remaining freeze rounded up to 1 minute, V3-18): the held board stays
// frozen for students until the reveal. Rounding down sent 0, which
// released it at once (walk bug B1).
func TestEndNowKeepsTheHeldBoard(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	var e Edit
	c := r.contest(t, func(x *Edit) { x.HoldReveal = true; e = *x })
	variant := func() string {
		c, _ = r.svc.Get(ctx, c.ID)
		st, _ := r.svc.State(ctx, c, 2)
		v, err := r.svc.StudentVariant(ctx, c, st)
		if err != nil {
			return err.Error()
		}
		return v
	}
	ended := at(90).Add(30 * time.Second) // the freeze began at 90
	*r.now = ended
	for _, tc := range []struct {
		freeze int
		want   string
	}{{0, VariantFull}, {1, VariantFrozen}} {
		e.EndsAt, e.FreezeMinutes = ended, tc.freeze
		if _, err := r.svc.Update(ctx, c.ID, e, owner); err != nil {
			t.Fatal(err)
		}
		*r.now = ended.Add(5 * time.Minute)
		if v := variant(); v != tc.want {
			t.Errorf("ended with freeze %d: student board %s, want %s", tc.freeze, v, tc.want)
		}
		*r.now = ended
	}
}

func TestRevealWaitsForEveryWindow(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	c := r.contest(t, nil)
	r.svc.SetExtension(ctx, c.ID, 2, 10, "", owner)
	*r.now = at(125)
	if err := r.svc.Reveal(ctx, c, owner); err != ErrRevealEarly {
		t.Errorf("reveal while a student still has time: %v", err)
	}
	*r.now = at(131)
	if err := r.svc.Reveal(ctx, c, owner); err != nil {
		t.Errorf("reveal after every window: %v", err)
	}
}

func TestRetentionClearsOldIntegrityData(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	old := r.contest(t, nil)
	recent := r.contest(t, func(e *Edit) { e.Slug = "week-2" })
	for id, days := range map[int64]int{old.ID: 200, recent.ID: 10} {
		end := t0.Add(-time.Duration(days) * 24 * time.Hour)
		if _, err := r.svc.DB.Exec("UPDATE contests SET starts_at = ?, ends_at = ? WHERE id = ?", end.Add(-time.Hour).UnixMilli(), end.UnixMilli(), id); err != nil {
			t.Fatal(err)
		}
	}
	for _, cid := range []int64{old.ID, recent.ID} {
		r.svc.DB.Exec(`INSERT INTO integrity_events (user_id, problem_id, contest_id, kind, size, created_at) VALUES (2, 1, ?, 'paste', 50, 0)`, cid)
	}
	if _, err := r.svc.DB.Exec(`INSERT INTO problems (id, slug, title, time_limit_ms, memory_limit_mb, checker, reference_language,
		created_at, updated_at, content_hash) VALUES (1, 'p', 'P', 1000, 256, 'tokens', 'cpp17', 0, 0, 'h')`); err != nil {
		t.Fatal(err)
	}
	for _, cid := range []int64{old.ID, recent.ID} {
		if _, err := r.svc.DB.Exec(`INSERT INTO submissions (problem_id, contest_id, user_id, kind, language, source, source_sha, typed_chars,
			pasted_chars, focus_losses, client_hash, created_at) VALUES (1, ?, 2, 'submit', 'cpp17', '', 's', 10, 20, 3, 'abc', 0)`, cid); err != nil {
			t.Fatal(err)
		}
	}
	*r.now = t0
	events, subs, err := r.svc.Retain(ctx)
	if err != nil || events != 1 || subs != 1 {
		t.Fatalf("retain: %d events, %d submissions, %v", events, subs, err)
	}
	var left int
	r.svc.DB.QueryRow(`SELECT count(*) FROM submissions WHERE client_hash = '' AND typed_chars = 0 AND contest_id = ?`, old.ID).Scan(&left)
	if left != 1 {
		t.Error("old submission still holds integrity counts")
	}
	if events, subs, _ := r.svc.Retain(ctx); events != 0 || subs != 0 {
		t.Errorf("second run changed %d and %d", events, subs)
	}
}

// Retention counts from the moment the contest ended for everyone (the
// contest_final view, S1-08): a contest past the cutoff by its end but not
// by a student's extra time keeps its integrity records.
func TestRetentionWaitsForExtraTime(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	c := r.contest(t, nil)
	end := t0.Add(-RetentionPeriod - time.Hour)
	if _, err := r.svc.DB.Exec("UPDATE contests SET starts_at = ?, ends_at = ? WHERE id = ?", end.Add(-time.Hour).UnixMilli(), end.UnixMilli(), c.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.SetExtension(ctx, c.ID, 2, 120, "", owner); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.DB.Exec(`INSERT INTO integrity_events (user_id, problem_id, contest_id, kind, size, created_at) VALUES (2, 1, ?, 'paste', 50, 0)`, c.ID); err != nil {
		t.Fatal(err)
	}
	*r.now = t0
	if events, _, err := r.svc.Retain(ctx); err != nil || events != 0 {
		t.Fatalf("retain inside a student's extra time: %d events, %v", events, err)
	}
	*r.now = t0.Add(61 * time.Minute)
	if events, _, err := r.svc.Retain(ctx); err != nil || events != 1 {
		t.Fatalf("retain after the extra time: %d events, %v", events, err)
	}
}

func TestRetentionDeletesExamExitsAndSignals(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	c := r.contest(t, nil)
	end := t0.Add(-RetentionPeriod - time.Hour)
	if _, err := r.svc.DB.Exec("UPDATE contests SET starts_at = ?, ends_at = ? WHERE id = ?", end.Add(-time.Hour).UnixMilli(), end.UnixMilli(), c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.DB.Exec(`INSERT INTO exam_exits (contest_id, user_id, client_id, window_id, at, client_at) VALUES (?, 2, 'c1', 'w1', 100, 100)`, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.DB.Exec(`INSERT INTO exam_signals (contest_id, user_id, kind, window_id, at) VALUES (?, 2, 'devtools_key', 'w1', 100)`, c.ID); err != nil {
		t.Fatal(err)
	}
	*r.now = t0
	events, _, err := r.svc.Retain(ctx)
	if err != nil || events != 2 {
		t.Fatalf("retain exam rows: events=%d err=%v, want 2", events, err)
	}
	var exitsLeft, sigsLeft int
	r.svc.DB.QueryRow(`SELECT count(*) FROM exam_exits WHERE contest_id = ?`, c.ID).Scan(&exitsLeft)
	r.svc.DB.QueryRow(`SELECT count(*) FROM exam_signals WHERE contest_id = ?`, c.ID).Scan(&sigsLeft)
	if exitsLeft != 0 || sigsLeft != 0 {
		t.Fatalf("leftover exam rows: exits=%d signals=%d", exitsLeft, sigsLeft)
	}
}

func TestSecondSessionRecordedOncePerQuietPeriod(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	c := r.contest(t, nil)
	*r.now = at(10)
	r.svc.Start(ctx, c, 2, true)
	for i := 0; i < 3; i++ {
		if err := r.svc.RecordSecondSession(ctx, 2); err != nil {
			t.Fatal(err)
		}
	}
	*r.now = at(25)
	r.svc.RecordSecondSession(ctx, 2)
	var n int
	r.svc.DB.QueryRow("SELECT count(*) FROM integrity_events WHERE kind = 'second_session'").Scan(&n)
	if n != 2 {
		t.Errorf("recorded %d, want 2", n)
	}
}

func TestCSVInjectionIsNeutralised(t *testing.T) {
	for in, want := range map[string]string{
		"=SUM(A1)": "'=SUM(A1)", "+91": "'+91", "-1": "'-1", "@cmd": "'@cmd", "\tx": "'\tx", "\rx": "'\rx",
		"Asha": "Asha", "": "",
	} {
		if got := CSVCell(in); got != want {
			t.Errorf("CSVCell(%q) = %q, want %q", in, got, want)
		}
	}
	c := &Contest{Problems: []ContestProblem{{Label: "A"}}}
	var buf bytes.Buffer
	WriteCSV(&buf, c, []ExportRow{{Row: Row{Rank: 1, Name: "=1+1", Total: 40, Cells: []Cell{{Label: "A", Score: 40, Tried: true}}}, Email: "a@b.c"}}, time.UTC)
	if lines := strings.Split(strings.TrimSpace(buf.String()), "\n"); lines[1] != "1,'=1+1,a@b.c,,40,40" {
		t.Errorf("csv %q", buf.String())
	}
}

// The CSV reads like the screens (pilot P3): the start time in the
// organiser's zone, named in the header, and a dash for a problem the
// student did not try, while a tried zero stays 0.
func TestCSVWritesLocalTimeAndADashForNotTried(t *testing.T) {
	ist := time.FixedZone("IST", 5*3600+1800)
	started := time.Date(2026, 10, 28, 14, 42, 5, 0, time.UTC).UnixMilli()
	c := &Contest{Problems: []ContestProblem{{Label: "A"}, {Label: "B"}, {Label: "C"}}}
	rows := []ExportRow{{
		Row:       Row{Rank: 1, Name: "Asha", Total: 40, Cells: []Cell{{Label: "A", Score: 40, Tried: true}, {Label: "B", Score: 0, Tried: true}, {Label: "C"}}},
		Email:     "asha@college.edu",
		StartedAt: &started,
	}}
	var buf bytes.Buffer
	if err := WriteCSV(&buf, c, rows, ist); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if want := "rank,name,email,started (IST),total,A,B,C"; lines[0] != want {
		t.Errorf("header %q, want %q", lines[0], want)
	}
	if want := "1,Asha,asha@college.edu,2026-10-28 20:12:05,40,40,0,-"; lines[1] != want {
		t.Errorf("row %q, want %q", lines[1], want)
	}
	if loc := ExportLocation("Not/AZone"); loc != time.Local {
		t.Errorf("an unknown zone gave %v, want the server's own", loc)
	}
	if loc := ExportLocation("UTC"); loc.String() != "UTC" {
		t.Errorf("UTC gave %v", loc)
	}
}

// The console's "Waiting or judging" and "Judge error" filters match on
// state, because neither kind of submission has a verdict.
func TestFeedFiltersPendingAndError(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	c := r.contest(t, nil)
	if _, err := r.svc.DB.Exec(`INSERT INTO problems (id, slug, title, time_limit_ms, memory_limit_mb, checker, reference_language,
		created_at, updated_at, content_hash) VALUES (1, 'p', 'P', 1000, 256, 'tokens', 'cpp17', 0, 0, 'h')`); err != nil {
		t.Fatal(err)
	}
	for _, s := range [][2]string{{"queued", ""}, {"running", ""}, {"done", "WA"}, {"error", ""}} {
		if _, err := r.svc.DB.Exec(`INSERT INTO submissions (problem_id, contest_id, user_id, kind, language, source, source_sha, state, verdict, created_at)
			VALUES (1, ?, 2, 'submit', 'cpp17', '', 's', ?, ?, 0)`, c.ID, s[0], s[1]); err != nil {
			t.Fatal(err)
		}
	}
	for filter, want := range map[string]string{"pending": "running queued", "error": "error", "wa": "done", "": "error done running queued"} {
		items, _, err := r.svc.Feed(ctx, c, FeedFilter{Verdict: filter})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, it := range items {
			got = append(got, it.State)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("filter %q: got %v, want %s", filter, got, want)
		}
	}
}

// execNoFK runs statements with foreign keys off, for fixtures that name
// rows the test does not need.
func execNoFK(t testing.TB, r *svcRig, qs ...string) {
	t.Helper()
	ctx := context.Background()
	conn, err := r.svc.DB.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF")
	defer conn.ExecContext(ctx, "PRAGMA foreign_keys = ON")
	for _, q := range qs {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func count(t testing.TB, r *svcRig, q string, args ...any) int {
	t.Helper()
	var n int
	if err := r.svc.DB.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// owner is user 1 of newSvc, as the audit log names an organiser.
var owner = Actor{ID: 1, Email: "owner@college.edu", Role: "owner"}

// An audit row that cannot be written rolls its change back (S1-08): an
// actor who is not a user fails the audit insert on its foreign key.
func TestFailedAuditRollsTheChangeBack(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	c := r.contest(t, nil)
	ghost := Actor{ID: 999, Email: "ghost@college.edu", Role: "organiser"}
	if err := r.svc.SetPaused(ctx, c.ID, true, ghost); err == nil {
		t.Error("pause with a failing audit row succeeded")
	}
	if err := r.svc.Extend(ctx, c.ID, 10, ghost); err == nil {
		t.Error("extend with a failing audit row succeeded")
	}
	if err := r.svc.SetExtension(ctx, c.ID, 2, 15, "", ghost); err == nil {
		t.Error("extension with a failing audit row succeeded")
	}
	if err := r.svc.Archive(ctx, c.ID, ghost); err == nil {
		t.Error("archive with a failing audit row succeeded")
	}
	got, err := r.svc.Get(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Paused || got.Schedule.Extended != 0 || got.MaxExtension != 0 || got.Archived {
		t.Errorf("changes kept without their audit rows: paused %v, extended %v, personal %v, archived %v",
			got.Paused, got.Schedule.Extended, got.MaxExtension, got.Archived)
	}
	// The same changes by a real organiser go through, each with its row.
	if err := r.svc.SetPaused(ctx, c.ID, true, owner); err != nil {
		t.Fatal(err)
	}
	var n int
	r.svc.DB.QueryRow("SELECT count(*) FROM contest_audit WHERE contest_id = ? AND action = ?", c.ID, AuditPause).Scan(&n)
	if n != 1 {
		t.Errorf("%d pause rows, want 1", n)
	}
}

func TestContestOrganiserMembership(t *testing.T) {
	r := newSvc(t)
	c := r.contest(t, nil)
	ctx := context.Background()
	if _, err := r.svc.DB.Exec(`INSERT INTO users(id,email,name,role,created_at) VALUES(4,'co@college.edu','Co','organiser',0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.DB.Exec(`INSERT INTO contest_organisers(contest_id,user_id,added_by,added_at) VALUES(?,?,?,?)`, c.ID, 4, 1, 123); err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.Organisers(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Email != "co@college.edu" {
		t.Fatalf("organisers = %#v", got)
	}
	if _, err := r.svc.DB.Exec(`DELETE FROM contest_organisers WHERE contest_id=? AND user_id=?`, c.ID, 4); err != nil {
		t.Fatal(err)
	}
	got, err = r.svc.Organisers(ctx, c.ID)
	if err != nil || len(got) != 1 {
		t.Fatalf("after removal = %#v, %v", got, err)
	}
}

func TestCodeViewAuditDeduplicatesWithinTenMinutes(t *testing.T) {
	r := newSvc(t)
	c := r.contest(t, nil)
	ctx := context.Background()
	by := Actor{ID: 1, Email: "owner@college.edu", Role: "owner"}
	for range 2 {
		if err := r.svc.RecordCodeView(ctx, c.ID, 2, by); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := r.svc.DB.QueryRow(`SELECT count(*) FROM contest_audit WHERE contest_id=? AND action=?`, c.ID, AuditCodeViewed).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows %d, %v", n, err)
	}
	*r.now = r.now.Add(11 * time.Minute)
	if err := r.svc.RecordCodeView(ctx, c.ID, 2, by); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.DB.QueryRow(`SELECT count(*) FROM contest_audit WHERE contest_id=? AND action=?`, c.ID, AuditCodeViewed).Scan(&n); err != nil || n != 2 {
		t.Fatalf("rows after window %d, %v", n, err)
	}
}
