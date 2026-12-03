package export

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/db"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "podium.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if _, err := db.Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	return d
}

func seedSimpleFixture(t *testing.T, d *sql.DB) int64 {
	t.Helper()
	ctx := context.Background()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := d.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	must(`INSERT INTO users (id, email, name, role, google_sub, created_at, last_login_at, theme, verdicts)
		VALUES (1, 'owner@college.edu', 'Owner', 'owner', 'sub-owner-secret', 1000, 2000, '', 'standard')`)
	must(`INSERT INTO users (id, email, name, role, google_sub, created_at, last_login_at, theme, verdicts, leaderboards_hidden)
		VALUES (2, 'alice@college.edu', 'Alice', 'student', 'sub-alice-secret', 1500, 3500, 'dark', 'signal', 1)`)
	must(`INSERT INTO users (id, email, name, role, google_sub, created_at)
		VALUES (3, 'bob@college.edu', 'Bob', 'student', 'sub-bob-secret', 1600)`)
	must(`INSERT INTO sessions (id, user_id, created_at, expires_at, ip, user_agent, remember, last_seen_at)
		VALUES ('sess-secret-token-hash', 2, 3500, 9500, '10.9.8.7', 'SecretBrowser/9', 1, 4500)`)

	must(`INSERT INTO problems (id, slug, title, time_limit_ms, memory_limit_mb, checker, reference_language, created_at, updated_at, content_hash)
		VALUES (10, 'sum', 'Sum', 1000, 256, 'tokens', 'cpp17', 1000, 1000, 'hash-sum')`)
	must(`INSERT INTO contests (id, slug, title, starts_at, ends_at, graded, created_at, updated_at)
		VALUES (20, 'midterm', 'Midterm', 1000, 9000, 1, 1000, 1000)`)
	must(`INSERT INTO contest_problems (contest_id, problem_id, label, ord) VALUES (20, 10, 'A', 1)`)

	must(`INSERT INTO contest_starts (contest_id, user_id, started_at, honour_accepted_at) VALUES (20, 2, 2000, 2001)`)
	must(`INSERT INTO contest_extensions (contest_id, user_id, minutes, reason) VALUES (20, 2, 15, 'Private medical accommodation note')`)
	must(`INSERT INTO submissions (id, problem_id, contest_id, user_id, kind, language, source, source_sha, state, verdict, score, max_score, created_at, judged_at)
		VALUES (30, 10, 20, 2, 'submit', 'cpp17', 'int main(){}', 'sha30', 'done', 'AC', 100, 100, 2500, 2600)`)
	must(`INSERT INTO contest_points_awards (contest_id, user_id, place, field, points, updated_at)
		VALUES (20, 2, 1, 12, 85, 9500)`)
	must(`INSERT INTO contest_points_adjustments (id, user_id, delta, reason, by_user, at)
		VALUES (40, 2, 10, 'Internal staff grading adjustment note', 1, 9600)`)

	must(`INSERT INTO bans (id, user_id, scope, contest_id, reason, by_user, at, until, lifted_at, lifted_by, lift_reason)
		VALUES (50, 2, 'contest', 20, 'Confidential ban reason', 1, 5000, 8000, 6000, 1, 'Confidential lift reason')`)

	must(`INSERT INTO drafts (user_id, problem_id, contest_id, language, source, updated_at)
		VALUES (2, 10, 20, 'python3', 'print(42)', 2400)`)
	must(`INSERT INTO drafts (user_id, problem_id, contest_id, language, source, updated_at)
		VALUES (3, 10, 20, 'python3', 'bob secret draft', 2400)`)

	must(`INSERT INTO clarifications (id, contest_id, problem_label, asked_by, question, answer, answered_by, public, created_at, answered_at)
		VALUES (60, 20, 'A', 2, 'Are negative numbers allowed?', 'Yes, integers up to 1e9.', 1, 1, 2100, 2200)`)
	must(`INSERT INTO clarifications (id, contest_id, problem_label, asked_by, question, answer, answered_by, public, created_at, answered_at)
		VALUES (61, 20, 'A', 3, 'Bob private question', 'Answer for Bob', 1, 0, 2150, 2250)`)
	return 2
}

func TestExportColumnAllowList(t *testing.T) {
	d := openTestDB(t)
	uid := seedSimpleFixture(t, d)
	ctx := context.Background()

	if len(sectionQueries) == 0 {
		t.Fatal("sectionQueries is empty; expected registered export queries")
	}

	forbidden := map[string]bool{
		"google_sub":  true,
		"ip":          true,
		"user_agent":  true,
		"reason":      true,
		"lift_reason": true,
		"by_user":     true,
		"lifted_by":   true,
		"decided_by":  true,
		"answered_by": true,
		"client_hash": true,
		"opponents":   true,
		"output":      true,
		"stderr":      true,
	}

	tx, err := d.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	for _, spec := range sectionQueries {
		for _, col := range spec.columns {
			if forbidden[col] {
				t.Errorf("query %s allow-list contains forbidden column %q", spec.name, col)
			}
		}
		rows, err := tx.QueryContext(ctx, spec.sql, uid)
		if err != nil {
			t.Fatalf("query %s failed: %v", spec.name, err)
		}
		cols, err := rows.Columns()
		rows.Close()
		if err != nil {
			t.Fatalf("query %s columns: %v", spec.name, err)
		}
		if err := checkColumns(cols, spec.columns); err != nil {
			t.Errorf("query %s allow-list mismatch: %v", spec.name, err)
		}
	}

	// Prove the guard fails when a query returns a column not on its allow-list.
	if err := checkColumns([]string{"id", "email", "google_sub"}, []string{"id", "email"}); err == nil {
		t.Fatal("checkColumns accepted an unlisted column google_sub")
	}
}

func TestExportSimpleSections(t *testing.T) {
	d := openTestDB(t)
	uid := seedSimpleFixture(t, d)

	fixed := time.Date(2026, 12, 3, 12, 30, 0, 0, time.UTC)
	svc := &Service{DB: d, Now: func() time.Time { return fixed }}

	sections := []string{SectionProfile, SectionContests, SectionBans, SectionDrafts, SectionQuestions}
	data, name, err := svc.Build(context.Background(), uid, sections, FormatJSON)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if name != "podium-data-2-2026-12-03.json" {
		t.Errorf("filename = %q, want podium-data-2-2026-12-03.json", name)
	}

	raw := string(data)
	for _, secret := range []string{
		"sub-alice-secret",
		"sess-secret-token-hash",
		"10.9.8.7",
		"SecretBrowser/9",
		"Private medical accommodation note",
		"Internal staff grading adjustment note",
		"Confidential ban reason",
		"Confidential lift reason",
		"bob@college.edu",
		"bob secret draft",
		"Bob private question",
		"Answer for Bob",
	} {
		if strings.Contains(raw, secret) {
			t.Errorf("export leaked forbidden string %q", secret)
		}
	}

	var doc struct {
		ExportedAt int64 `json:"exported_at"`
		UserID     int64 `json:"user_id"`
		Sections   struct {
			Profile struct {
				Account  map[string]any   `json:"account"`
				Sessions []map[string]any `json:"sessions"`
			} `json:"profile"`
			Contests struct {
				Starts            []map[string]any `json:"starts"`
				Extensions        []map[string]any `json:"extensions"`
				Results           []map[string]any `json:"results"`
				PointsAwards      []map[string]any `json:"points_awards"`
				PointsAdjustments []map[string]any `json:"points_adjustments"`
			} `json:"contests"`
			Bans      []map[string]any `json:"bans"`
			Drafts    []map[string]any `json:"drafts"`
			Questions []map[string]any `json:"questions"`
		} `json:"sections"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("unmarshal export: %v", err)
	}
	if doc.UserID != uid || doc.ExportedAt != fixed.UnixMilli() {
		t.Errorf("header user_id=%d exported_at=%d", doc.UserID, doc.ExportedAt)
	}
	if doc.Sections.Profile.Account["email"] != "alice@college.edu" || doc.Sections.Profile.Account["role"] != "student" {
		t.Errorf("profile account = %v", doc.Sections.Profile.Account)
	}
	if len(doc.Sections.Profile.Sessions) != 1 || doc.Sections.Profile.Sessions[0]["created_at"] != float64(3500) {
		t.Errorf("profile sessions = %v", doc.Sections.Profile.Sessions)
	}
	if len(doc.Sections.Contests.Starts) != 1 || len(doc.Sections.Contests.Extensions) != 1 {
		t.Errorf("contests starts=%d extensions=%d", len(doc.Sections.Contests.Starts), len(doc.Sections.Contests.Extensions))
	}
	if len(doc.Sections.Contests.Results) != 1 || doc.Sections.Contests.Results[0]["best_score"] != float64(100) {
		t.Errorf("contests results = %v", doc.Sections.Contests.Results)
	}
	if len(doc.Sections.Contests.PointsAwards) != 1 || len(doc.Sections.Contests.PointsAdjustments) != 1 {
		t.Errorf("contests points awards=%d adjustments=%d", len(doc.Sections.Contests.PointsAwards), len(doc.Sections.Contests.PointsAdjustments))
	}
	if len(doc.Sections.Bans) != 1 || doc.Sections.Bans[0]["scope"] != "contest" {
		t.Errorf("bans = %v", doc.Sections.Bans)
	}
	if len(doc.Sections.Drafts) != 1 || doc.Sections.Drafts[0]["source"] != "print(42)" {
		t.Errorf("drafts = %v", doc.Sections.Drafts)
	}
	if len(doc.Sections.Questions) != 1 || doc.Sections.Questions[0]["question"] != "Are negative numbers allowed?" {
		t.Errorf("questions = %v", doc.Sections.Questions)
	}
}

func TestExportBusy(t *testing.T) {
	d := openTestDB(t)
	uid := seedSimpleFixture(t, d)

	entered := make(chan struct{})
	release := make(chan struct{})
	svc1 := &Service{
		DB: d,
		beforeBuild: func() {
			close(entered)
			<-release
		},
	}
	svc2 := &Service{DB: d}

	done := make(chan error, 1)
	go func() {
		_, _, err := svc1.Build(context.Background(), uid, []string{SectionProfile}, FormatJSON)
		done <- err
	}()

	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("first Build exited before entering build hook: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for first Build to enter")
	}
	_, _, err := svc2.Build(context.Background(), uid, []string{SectionProfile}, FormatJSON)
	if !errors.Is(err, ErrBusy) {
		t.Errorf("concurrent Build err = %v, want ErrBusy", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Errorf("first Build err = %v", err)
	}
}
