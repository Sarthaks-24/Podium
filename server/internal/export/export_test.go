package export

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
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

	// Prove the guard fails when a query returns a column not on its allow-list
	// (both extra columns and same-length column swaps).
	if err := checkColumns([]string{"id", "email", "google_sub"}, []string{"id", "email"}); err == nil {
		t.Fatal("checkColumns accepted an extra unlisted column google_sub")
	}
	if err := checkColumns([]string{"id", "google_sub"}, []string{"id", "email"}); err == nil {
		t.Fatal("checkColumns accepted a same-length unlisted column google_sub")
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

func seedRichFixture(t *testing.T, d *sql.DB) int64 {
	t.Helper()
	uid := seedSimpleFixture(t, d)
	ctx := context.Background()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := d.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	// Problem revision with 1 sample test (idx 1) and 1 hidden test (idx 2).
	must(`INSERT INTO problem_revisions (id, problem_id, rev, content_hash, title, created_at)
		VALUES (100, 10, 1, 'hash-sum', 'Sum', 1000)`)
	must(`INSERT INTO revision_tests (revision_id, idx, kind, input_sha, output_sha, input_size, output_size)
		VALUES (100, 1, 'sample', 'sample-in-sha', 'sample-out-sha', 10, 10),
		       (100, 2, 'hidden', 'hidden-secret-in-sha', 'hidden-secret-out-sha', 20, 20)`)

	// Job and results for submission 30 (contest submit by Alice).
	must(`INSERT INTO jobs (id, kind, priority, state, payload, created_at)
		VALUES (200, 'submit', 1, 'done', '{}', 2500)`)
	must(`UPDATE submissions SET job_id = 200, revision_id = 100,
		result = '{"subtasks":[{"idx":1,"tests":[{"idx":2,"verdict":"WA","hidden_marker":"HIDDEN_SUBTASK_MARKER"}]}]}'
		WHERE id = 30`)
	must(`INSERT INTO job_results (job_id, seq, kind, idx, role, verdict, time_ms, memory_kb, message, output, output_sha, stderr)
		VALUES (200, 1, 'test', 1, 'test', 'AC', 12, 1024, 'sample-msg', 'sample-out', 'sha1', 'sample-err'),
		       (200, 2, 'test', 2, 'test', 'WA', 33, 2048, 'HIDDEN_TEST_MESSAGE_SECRET', 'HIDDEN_TEST_OUTPUT_SECRET', 'sha2', 'HIDDEN_TEST_STDERR_SECRET')`)

	// Practice submission by Alice.
	must(`INSERT INTO submissions (id, problem_id, contest_id, user_id, kind, language, source, source_sha, state, verdict, score, max_score, practice, created_at, judged_at)
		VALUES (31, 10, NULL, 2, 'submit', 'python3', 'print(sum(map(int, input().split())))', 'sha31', 'done', 'AC', 100, 100, 1, 3000, 3100)`)

	// Two-player battle between Alice (2) and Bob (3).
	must(`INSERT INTO battle_names (user_id, name, name_key, updated_at)
		VALUES (2, 'AliceHandle', 'alicehandle', 4000),
		       (3, 'BobSecretHandle', 'bobsecrethandle', 4000)`)
	must(`INSERT INTO battle_rooms (id, code, host_id, state, topics, difficulty, problem_count, minutes, rated_choice, created_at, started_at, ends_at, ended_at, ended_by, finalised_at, rated)
		VALUES (300, 'ROOM99', 3, 'ended', '["graphs","dp"]', 'medium', 1, 30, 1, 4100, 4200, 6000, 5000, 'all_finished', 5100, 1)`)
	must(`INSERT INTO battle_players (room_id, user_id, joined_at, left_at)
		VALUES (300, 2, 4110, NULL),
		       (300, 3, 4105, 4999)`)
	must(`INSERT INTO battle_problems (room_id, position, problem_id, revision_id)
		VALUES (300, 1, 10, 100)`)
	must(`INSERT INTO battle_submissions (id, room_id, user_id, position, problem_id, revision_id, kind, language, source, created_at, judged_at, verdict, failing_test, solved)
		VALUES (310, 300, 2, 1, 10, 100, 'submit', 'cpp17', '// alice battle code', 4300, 4350, 'AC', NULL, 1),
		       (311, 300, 3, 1, 10, 100, 'submit', 'cpp17', '// BOB_SECRET_BATTLE_CODE', 4312, 4399, 'WA', 2, 0)`)
	must(`INSERT INTO battle_drafts (room_id, user_id, position, language, source, updated_at)
		VALUES (300, 2, 1, 'cpp17', '// alice battle draft', 4290),
		       (300, 3, 1, 'cpp17', '// BOB_SECRET_BATTLE_DRAFT', 4295)`)
	must(`INSERT INTO battle_ratings (user_id, rating, battles, streak, best_streak, updated_at)
		VALUES (2, 1240, 1, 1, 1, 5100),
		       (3, 1160, 1, 0, 0, 5100)`)
	must(`INSERT INTO battle_rating_changes (room_id, user_id, "before", "after", place, opponents, weight_note)
		VALUES (300, 2, 1200, 1240, 1, '[3]', 'rated'),
		       (300, 3, 1200, 1160, 2, '[2]', 'bob-weight-note')`)
	must(`INSERT INTO battle_rating_adjustments (id, user_id, "before", "after", reason, by_user, at)
		VALUES (320, 2, 1240, 1250, 'SECRET_BATTLE_RATING_REASON', 1, 5200)`)

	// Integrity events, case with staff reason, and a signal naming Bob.
	must(`INSERT INTO integrity_events (id, user_id, problem_id, contest_id, kind, size, created_at)
		VALUES (400, 2, 10, 20, 'paste', 120, 2550),
		       (401, 3, 10, 20, 'blur', 1, 2560)`)
	must(`INSERT INTO integrity_cases (id, contest_id, user_id, decision, reason, decided_by, decided_at)
		VALUES (410, 20, 2, 'warning', 'SECRET_INTEGRITY_STAFF_REASON', 1, 9700)`)
	must(`INSERT INTO integrity_runs (id, contest_id, state, started_by, started_at, finished_at)
		VALUES (420, 20, 'done', 1, 9600, 9650)`)
	must(`INSERT INTO integrity_signals (id, run_id, contest_id, problem_id, kind, strength, score, user_a, user_b, submission_a, submission_b, evidence)
		VALUES (430, 420, 20, 10, 'similar', 'strong', 0.95, 2, 3, 30, NULL, '{"matched_user":"Bob"}')`)

	return uid
}

func readZipText(t *testing.T, data []byte) (map[string]string, string) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	files := make(map[string]string, len(zr.File))
	var all strings.Builder
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %s: %v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read zip entry %s: %v", f.Name, err)
		}
		files[f.Name] = string(b)
		all.WriteString(f.Name)
		all.WriteByte('\n')
		all.Write(b)
		all.WriteByte('\n')
	}
	return files, all.String()
}

func TestExportExcludesOthersAndHidden(t *testing.T) {
	d := openTestDB(t)
	uid := seedRichFixture(t, d)

	fixed := time.Date(2026, 12, 3, 12, 30, 0, 0, time.UTC)
	svc := &Service{DB: d, Now: func() time.Time { return fixed }}

	forbidden := []string{
		"Bob",
		"bob@college.edu",
		"BobSecretHandle",
		"BOB_SECRET_BATTLE_CODE",
		"BOB_SECRET_BATTLE_DRAFT",
		"4105", // Bob joined_at
		"4999", // Bob left_at
		"4312", // Bob submission created_at
		"4399", // Bob submission judged_at
		"1160", // Bob rating
		"bob-weight-note",
		"HIDDEN_SUBTASK_MARKER",
		"HIDDEN_TEST_MESSAGE_SECRET",
		"HIDDEN_TEST_OUTPUT_SECRET",
		"HIDDEN_TEST_STDERR_SECRET",
		"hidden-secret-in-sha",
		"hidden-secret-out-sha",
		"Private medical accommodation note",
		"Internal staff grading adjustment note",
		"Confidential ban reason",
		"Confidential lift reason",
		"SECRET_BATTLE_RATING_REASON",
		"SECRET_INTEGRITY_STAFF_REASON",
		"matched_user",
	}

	var jsonData []byte
	for _, format := range []string{FormatJSON, FormatZip} {
		data, _, err := svc.Build(context.Background(), uid, AllSections, format)
		if err != nil {
			t.Fatalf("Build %s: %v", format, err)
		}
		var raw string
		if format == FormatJSON {
			jsonData = data
			raw = string(data)
		} else {
			_, raw = readZipText(t, data)
		}
		for _, s := range forbidden {
			if strings.Contains(raw, s) {
				t.Errorf("%s export leaked forbidden string %q", format, s)
			}
		}
	}

	data := jsonData

	var doc struct {
		Sections struct {
			Battles struct {
				Name              map[string]any   `json:"name"`
				Rating            map[string]any   `json:"rating"`
				RatingChanges     []map[string]any `json:"rating_changes"`
				RatingAdjustments []map[string]any `json:"rating_adjustments"`
				Rooms             []map[string]any `json:"rooms"`
				Submissions       []map[string]any `json:"submissions"`
				Drafts            []map[string]any `json:"drafts"`
			} `json:"battles"`
			Integrity struct {
				Events []map[string]any `json:"events"`
				Cases  []map[string]any `json:"cases"`
			} `json:"integrity"`
		} `json:"sections"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if doc.Sections.Battles.Name["name"] != "AliceHandle" {
		t.Errorf("battle name = %v", doc.Sections.Battles.Name)
	}
	if len(doc.Sections.Battles.Rooms) != 1 || doc.Sections.Battles.Rooms[0]["player_count"] != float64(2) {
		t.Errorf("battle rooms = %v", doc.Sections.Battles.Rooms)
	}
	if len(doc.Sections.Battles.RatingChanges) != 1 {
		t.Errorf("battle rating changes = %v", doc.Sections.Battles.RatingChanges)
	}
	if _, hasOpponents := doc.Sections.Battles.RatingChanges[0]["opponents"]; hasOpponents {
		t.Error("battle rating_changes must not include opponents")
	}
	if len(doc.Sections.Battles.Submissions) != 1 || doc.Sections.Battles.Submissions[0]["source"] != "// alice battle code" {
		t.Errorf("battle submissions = %v", doc.Sections.Battles.Submissions)
	}
	if len(doc.Sections.Battles.Drafts) != 1 || doc.Sections.Battles.Drafts[0]["source"] != "// alice battle draft" {
		t.Errorf("battle drafts = %v", doc.Sections.Battles.Drafts)
	}
	if len(doc.Sections.Integrity.Events) != 1 || doc.Sections.Integrity.Events[0]["kind"] != "paste" {
		t.Errorf("integrity events = %v", doc.Sections.Integrity.Events)
	}
	if len(doc.Sections.Integrity.Cases) != 1 || doc.Sections.Integrity.Cases[0]["decision"] != "warning" || doc.Sections.Integrity.Cases[0]["decided_at"] != float64(9700) {
		t.Errorf("integrity cases = %v", doc.Sections.Integrity.Cases)
	}
	if _, hasReason := doc.Sections.Integrity.Cases[0]["reason"]; hasReason {
		t.Error("integrity case must not include staff reason")
	}
}

func TestExportSubmissionsSampleOnly(t *testing.T) {
	d := openTestDB(t)
	uid := seedRichFixture(t, d)

	svc := &Service{DB: d}
	data, _, err := svc.Build(context.Background(), uid, []string{SectionSubmissions}, FormatJSON)
	if err != nil {
		t.Fatalf("Build submissions: %v", err)
	}
	var doc struct {
		Sections struct {
			Submissions []struct {
				ID          int64            `json:"id"`
				Language    string           `json:"language"`
				Source      string           `json:"source"`
				Verdict     string           `json:"verdict"`
				Score       int              `json:"score"`
				SampleTests []map[string]any `json:"sample_tests"`
			} `json:"submissions"`
		} `json:"sections"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(doc.Sections.Submissions) != 2 {
		t.Fatalf("got %d submissions, want 2", len(doc.Sections.Submissions))
	}
	sub := doc.Sections.Submissions[0]
	if sub.ID != 30 || sub.Source != "int main(){}" || sub.Verdict != "AC" || sub.Score != 100 {
		t.Errorf("submission 30 = %+v", sub)
	}
	if len(sub.SampleTests) != 1 {
		t.Fatalf("submission 30 sample_tests = %v, want exactly 1 sample test (not hidden test 2)", sub.SampleTests)
	}
	if sub.SampleTests[0]["idx"] != float64(1) || sub.SampleTests[0]["verdict"] != "AC" {
		t.Errorf("sample test 1 = %v", sub.SampleTests[0])
	}
}

func TestExportZipLayout(t *testing.T) {
	d := openTestDB(t)
	uid := seedRichFixture(t, d)
	fixed := time.Date(2026, 12, 3, 12, 30, 0, 0, time.UTC)
	svc := &Service{DB: d, Now: func() time.Time { return fixed }}

	data, name, err := svc.Build(context.Background(), uid, AllSections, FormatZip)
	if err != nil {
		t.Fatalf("Build zip: %v", err)
	}
	if name != "podium-data-2-2026-12-03.zip" {
		t.Errorf("filename = %q, want podium-data-2-2026-12-03.zip", name)
	}
	files, _ := readZipText(t, data)

	for _, sec := range AllSections {
		if _, ok := files[sec+".csv"]; !ok {
			t.Errorf("missing %s.csv in zip", sec)
		}
	}
	wantContest := "code/contest-midterm/A/30.cpp"
	if got, ok := files[wantContest]; !ok || got != "int main(){}" {
		t.Errorf("zip %s = %q (ok=%v), want %q", wantContest, got, ok, "int main(){}")
	}
	wantPractice := "code/practice/sum/31.py"
	if got, ok := files[wantPractice]; !ok || got != "print(sum(map(int, input().split())))" {
		t.Errorf("zip %s = %q (ok=%v)", wantPractice, got, ok)
	}
}

func TestExportTooLarge(t *testing.T) {
	d := openTestDB(t)
	uid := seedRichFixture(t, d)
	svc := &Service{DB: d, MaxBytes: 64}

	for _, format := range []string{FormatJSON, FormatZip} {
		_, _, err := svc.Build(context.Background(), uid, AllSections, format)
		if !errors.Is(err, ErrTooLarge) {
			t.Errorf("Build %s with MaxBytes=64: err = %v, want ErrTooLarge", format, err)
		}
	}
}

func TestExportTooLargeAbortsDuringRowLoad(t *testing.T) {
	d := openTestDB(t)
	uid := seedSimpleFixture(t, d)
	// Highly compressible source: ~16 KB raw compresses to ~200 bytes in zip,
	// so only the row-loading budget catches it before serialization.
	big := strings.Repeat("a", 16*1024)
	if _, err := d.Exec(`UPDATE drafts SET source = ? WHERE user_id = ?`, big, uid); err != nil {
		t.Fatal(err)
	}
	svc := &Service{DB: d, MaxBytes: 4096}
	if _, _, err := svc.Build(context.Background(), uid, []string{SectionDrafts}, FormatZip); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("Build zip with 16KB compressible draft and MaxBytes=4096: err = %v, want ErrTooLarge", err)
	}
}

func TestExportCSVNeutralizesFormulas(t *testing.T) {
	d := openTestDB(t)
	uid := seedRichFixture(t, d)
	ctx := context.Background()
	if _, err := d.ExecContext(ctx, `UPDATE users SET name = '=cmd|''/C calc''!A0' WHERE id = ?`, uid); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `UPDATE clarifications SET question = '+SUM(A1:A2)' WHERE id = 60`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `UPDATE contest_points_adjustments SET delta = -10 WHERE id = 40`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `UPDATE submissions SET source = '=1+1' WHERE id = 30`); err != nil {
		t.Fatal(err)
	}

	svc := &Service{DB: d}
	zipBytes, _, err := svc.Build(ctx, uid, AllSections, FormatZip)
	if err != nil {
		t.Fatalf("Build zip: %v", err)
	}
	files, _ := readZipText(t, zipBytes)
	if !strings.Contains(files["profile.csv"], "'=cmd|'/C calc'!A0") {
		t.Errorf("profile.csv did not neutralize formula name:\n%s", files["profile.csv"])
	}
	if !strings.Contains(files["questions.csv"], "'+SUM(A1:A2)") {
		t.Errorf("questions.csv did not neutralize formula question:\n%s", files["questions.csv"])
	}
	if !strings.Contains(files["contests.csv"], ",-10,") {
		t.Errorf("contests.csv should keep numeric delta -10 unprefixed:\n%s", files["contests.csv"])
	}
	if got := files["code/contest-midterm/A/30.cpp"]; got != "=1+1" {
		t.Errorf("code file should stay unmodified, got %q", got)
	}

	if got := safeSeg(".", "fallback"); got != "fallback" {
		t.Errorf("safeSeg('.') = %q, want fallback", got)
	}
	if got := safeSeg("../a\\b", "fallback"); strings.Contains(got, "/") || strings.Contains(got, "\\") || strings.Contains(got, "..") {
		t.Errorf("safeSeg traversal left unsafe chars: %q", got)
	}
	for _, raw := range []string{"\n=cmd", "  +SUM(A1)", "\t-1", " @A1"} {
		if got := csvNeutralize(raw); !strings.HasPrefix(got, "'") {
			t.Errorf("csvNeutralize(%q) = %q, want leading apostrophe", raw, got)
		}
	}
}

func TestExportIncludesOwnExamExitsAndSignalsOnly(t *testing.T) {
	d := openTestDB(t)
	uid := seedSimpleFixture(t, d)
	ctx := context.Background()
	if _, err := d.ExecContext(ctx, `INSERT INTO exam_exits (contest_id, user_id, client_id, window_id, at, client_at)
		VALUES (20, 2, 'alice-exit-uuid', 'alice-win-secret', 2700, 2699),
		       (20, 3, 'bob-exit-uuid', 'bob-win-secret', 2750, 2749)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO exam_signals (id, contest_id, user_id, kind, window_id, at)
		VALUES (70, 20, 2, 'devtools_key', 'alice-win-secret', 2800),
		       (71, 20, 3, 'window_take_over', 'bob-win-secret', 2850)`); err != nil {
		t.Fatal(err)
	}
	svc := &Service{DB: d}
	js, _, err := svc.Build(ctx, uid, []string{SectionIntegrity}, FormatJSON)
	if err != nil {
		t.Fatalf("Build json: %v", err)
	}
	s := string(js)
	if !strings.Contains(s, `"exam_exits"`) || !strings.Contains(s, `"at": 2700`) || !strings.Contains(s, `"devtools_key"`) {
		t.Errorf("json missing own exam exits or signals: %s", s)
	}
	for _, leak := range []string{"bob-exit-uuid", "bob-win-secret", "alice-win-secret", "alice-exit-uuid", "2750", "2850", "window_take_over"} {
		if strings.Contains(s, leak) {
			t.Errorf("json leaked %q: %s", leak, s)
		}
	}
	zp, _, err := svc.Build(ctx, uid, []string{SectionIntegrity}, FormatZip)
	if err != nil {
		t.Fatalf("Build zip: %v", err)
	}
	files, _ := readZipText(t, zp)
	ic := files["integrity.csv"]
	if !strings.Contains(ic, "exam_exit,,20,midterm,,,,exam_exit,,2700") || !strings.Contains(ic, "exam_signal,70,20,midterm,,,,devtools_key,,2800") {
		t.Errorf("integrity.csv missing own exam rows:\n%s", ic)
	}
	if strings.Contains(ic, "2750") || strings.Contains(ic, "2850") || strings.Contains(ic, "window_take_over") {
		t.Errorf("integrity.csv leaked Bob's exam rows:\n%s", ic)
	}
}

func TestExportIncludesOwnExamFlagsWithoutStaffReviewDetails(t *testing.T) {
	d := openTestDB(t)
	uid := seedSimpleFixture(t, d)
	ctx := context.Background()
	if _, err := d.ExecContext(ctx, `INSERT INTO exam_flags (contest_id, user_id, client_id, window_id, kind, page_w, page_h, screen_w, screen_h, at, state, auto, reviewed_by, reviewed_at, reason)
		VALUES (20, 2, 'alice-flag-id', 'alice-win', 'side_panel', 1520, 1080, 1920, 1080, 2900, 'approved', 0, 1, 2950, 'Confidential staff flag reason'),
		       (20, 3, 'bob-flag-id', 'bob-win', 'side_panel', 1400, 1080, 1920, 1080, 2910, 'declined', 1, NULL, 2960, '')`); err != nil {
		t.Fatal(err)
	}
	svc := &Service{DB: d}
	js, _, err := svc.Build(ctx, uid, []string{SectionIntegrity}, FormatJSON)
	if err != nil {
		t.Fatalf("Build json: %v", err)
	}
	s := string(js)
	for _, want := range []string{`"exam_flags"`, `"side_panel"`, `"page_w": 1520`, `"at": 2900`, `"state": "approved"`} {
		if !strings.Contains(s, want) {
			t.Errorf("json missing %s: %s", want, s)
		}
	}
	for _, leak := range []string{"Confidential staff flag reason", "reviewed_by", `"auto"`, "alice-flag-id", "bob-flag-id", "2910", "1400"} {
		if strings.Contains(s, leak) {
			t.Errorf("json leaked %q: %s", leak, s)
		}
	}
	zp, _, err := svc.Build(ctx, uid, []string{SectionIntegrity}, FormatZip)
	if err != nil {
		t.Fatalf("Build zip: %v", err)
	}
	files, _ := readZipText(t, zp)
	ic := files["integrity.csv"]
	if !strings.Contains(ic, "exam_flag,,20,midterm,,,,side_panel,,2900,,,1520,1080,1920,1080,approved") {
		t.Errorf("integrity.csv missing own exam_flag:\n%s", ic)
	}
	for _, leak := range []string{"Confidential staff flag reason", "2910"} {
		if strings.Contains(ic, leak) {
			t.Errorf("integrity.csv leaked %q:\n%s", leak, ic)
		}
	}
}
