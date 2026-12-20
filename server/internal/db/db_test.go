package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestOpenExclusiveRefusesWhenHeld(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "podium.db")
	held, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if _, err := held.ExecContext(ctx, "CREATE TABLE lock_test (value INTEGER)"); err != nil {
		t.Fatal(err)
	}

	readTx, err := held.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = readTx.Rollback() }()
	var rows int
	if err := readTx.QueryRowContext(ctx, "SELECT count(*) FROM lock_test").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	assertInUse := func() {
		t.Helper()
		exclusive, err := OpenExclusive(ctx, dbPath)
		if exclusive != nil {
			exclusive.Close()
		}
		if !errors.Is(err, ErrInUse) {
			t.Fatalf("OpenExclusive error = %v, want ErrInUse", err)
		}
	}
	assertInUse()
	if err := readTx.Rollback(); err != nil {
		t.Fatal(err)
	}
	assertInUse()
}

func TestOpenExclusiveRecoversStaleWal(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	sourcePath := filepath.Join(dir, "source.db")
	targetPath := filepath.Join(dir, "copy.db")
	source, err := Open(ctx, sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.ExecContext(ctx, "CREATE TABLE wal_test (value TEXT)"); err != nil {
		source.Close()
		t.Fatal(err)
	}
	if _, err := source.ExecContext(ctx, "INSERT INTO wal_test VALUES ('committed in wal')"); err != nil {
		source.Close()
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "-wal"} {
		b, err := os.ReadFile(sourcePath + suffix)
		if err != nil {
			source.Close()
			t.Fatalf("read source%s: %v", suffix, err)
		}
		if err := os.WriteFile(targetPath+suffix, b, 0o600); err != nil {
			source.Close()
			t.Fatalf("copy source%s: %v", suffix, err)
		}
	}
	if err := source.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(targetPath + "-wal"); err != nil {
		t.Fatalf("copied -wal file: %v", err)
	}

	recovered, err := OpenExclusive(ctx, targetPath)
	if err != nil {
		t.Fatal(err)
	}
	var got string
	if err := recovered.QueryRowContext(ctx, "SELECT value FROM wal_test").Scan(&got); err != nil {
		recovered.Close()
		t.Fatal(err)
	}
	if got != "committed in wal" {
		recovered.Close()
		t.Fatalf("recovered value = %q", got)
	}
	if err := recovered.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(targetPath + "-wal"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale -wal after close: stat error = %v, want not-exist", err)
	}
}

func TestMigrationNames(t *testing.T) {
	names, err := migrationNames()
	if err != nil || len(names) == 0 {
		t.Fatalf("names %v, err %v", names, err)
	}
	pattern := regexp.MustCompile(`^\d{4}_[a-z0-9_]+\.sql$`)
	for i, n := range names {
		base := path.Base(n)
		if !pattern.MatchString(base) {
			t.Errorf("%s: migration files are named NNNN_snake_case.sql", base)
		}
		if want := fmt.Sprintf("%04d", i+1); !strings.HasPrefix(base, want+"_") {
			t.Errorf("%s: migrations must be numbered 0001, 0002, ... without gaps (want %s)", base, want)
		}
	}
}

func TestRefusesUnknownMigration(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, "INSERT INTO schema_migrations (version, applied_at) VALUES ('9999_future', 0)"); err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(ctx, d); err == nil || !strings.Contains(err.Error(), "9999_future") {
		t.Fatalf("want a refusal naming 9999_future, got %v", err)
	}
}

// A database from v2 meets the v3 binary: the refusal says what is true
// (walk bug B7), not "written by a newer podium-server", and changes nothing.
func TestOldDatabaseIsNamed(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "v2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.ExecContext(ctx, `CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at INTEGER NOT NULL) STRICT;
		INSERT INTO schema_migrations VALUES ('0001_identity', 0), ('0002_problems', 0), ('0015_rating', 0)`); err != nil {
		t.Fatal(err)
	}
	_, err = Migrate(ctx, d)
	if err == nil || !strings.Contains(err.Error(), "predates v3 (it has migration 0001_identity)") ||
		!strings.Contains(err.Error(), "restore a v3 backup") || strings.Contains(err.Error(), "newer") {
		t.Fatalf("refusal for a v2 database: %v", err)
	}
	var n int
	if err := d.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations WHERE version = '0001_v3'").Scan(&n); err != nil || n != 0 {
		t.Errorf("the v3 schema ran on a v2 database: %d %v", n, err)
	}
}

func TestOpenAndMigrate(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nested", "podium.db")
	d, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	applied, err := Migrate(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) == 0 || applied[0] != "0001_v3" {
		t.Fatalf("applied = %v", applied)
	}
	again, err := Migrate(ctx, d)
	if err != nil || len(again) != 0 {
		t.Fatalf("second migrate applied %v, err %v; want nothing", again, err)
	}

	var fk int
	if err := d.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Errorf("foreign_keys = %d (%v), want 1", fk, err)
	}
	if _, err := d.ExecContext(ctx, "INSERT INTO users (email, role, created_at) VALUES ('a@x.edu', 'root', 0)"); err == nil {
		t.Error("role CHECK constraint not enforced")
	}
	if _, err := d.ExecContext(ctx, "INSERT INTO sessions (id, user_id, created_at, expires_at) VALUES ('s', 999, 0, 0)"); err == nil {
		t.Error("foreign key not enforced")
	}
	if _, err := d.ExecContext(ctx, "INSERT INTO users (email, created_at) VALUES ('Me@X.edu', 0), ('me@x.edu', 0)"); err == nil {
		t.Error("email uniqueness should ignore case")
	}
}

// The schema holds exactly these tables (S1-07; v4 0003 swapped
// allowed_domains for refused_signins). A new table is a new
// numbered migration and a new row here.
func TestSchemaTables(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "podium.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	rows, err := d.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		got = append(got, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{"ai_prompt_versions", "announcements", "bans", "battle_blocks", "battle_drafts", "battle_names", "battle_players", "battle_problems", "battle_rating_adjustments", "battle_rating_changes", "battle_ratings", "battle_rooms", "battle_submissions", "blobs", "clarifications", "contest_audit", "contest_extensions", "contest_invites", "contest_organisers", "contest_points_adjustments", "contest_points_awards", "contest_points_finals",
		"contest_problems", "contest_starts", "contests", "drafts", "exam_exits", "exam_flags", "exam_signals", "generations", "input_generations",
		"integrity_cases", "integrity_events", "integrity_runs", "integrity_signals", "job_results", "jobs",
		"problem_acceptances", "problem_revisions", "problems", "refused_signins", "revision_tests", "schema_migrations", "seb_file_fetches", "seb_flags", "seb_runs", "seb_students", "seb_waivers", "sessions", "settings", "site_audit",
		"submissions", "subtasks", "testcases", "users", "validations"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("tables:\n got %v\nwant %v", got, want)
	}
}

// contest_final is the end, plus the contest-wide extension, plus the
// longest personal extension (S1-08): the one SQL copy of Contest.Final.
func TestContestFinalView(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "podium.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"INSERT INTO users (id, email, created_at) VALUES (1, 'a@x.edu', 0), (2, 'b@x.edu', 0)",
		"INSERT INTO contests (id, slug, title, starts_at, ends_at, extended_minutes, created_at, updated_at) VALUES (1, 'c', 'C', 0, 600000, 5, 0, 0)",
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	final := func() int64 {
		t.Helper()
		var at int64
		if err := d.QueryRowContext(ctx, "SELECT final_at FROM contest_final WHERE contest_id = 1").Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	if got := final(); got != 600000+5*60000 {
		t.Errorf("without personal extensions: %d", got)
	}
	if _, err := d.ExecContext(ctx, "INSERT INTO contest_extensions (contest_id, user_id, minutes) VALUES (1, 1, 10), (1, 2, 25)"); err != nil {
		t.Fatal(err)
	}
	if got := final(); got != 600000+(5+25)*60000 {
		t.Errorf("with the longest personal extension of 25 min: %d", got)
	}
}

func TestExamFlagsConstraints(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "flags.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"INSERT INTO users (id, email, created_at) VALUES (1, 'stu@x.edu', 0), (2, 'org@x.edu', 0)",
		"INSERT INTO contests (id, slug, title, starts_at, ends_at, created_at, updated_at) VALUES (10, 'c', 'C', 0, 600000, 0, 0)",
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	// Valid pending row.
	if _, err := d.ExecContext(ctx, `INSERT INTO exam_flags (contest_id, user_id, client_id, window_id, kind, page_w, page_h, screen_w, screen_h, at)
		VALUES (10, 1, 'c1', 'w1', 'side_panel', 1600, 1080, 1920, 1080, 1000)`); err != nil {
		t.Fatalf("valid pending flag refused: %v", err)
	}
	// Duplicate (contest_id, user_id, client_id) fails UNIQUE.
	if _, err := d.ExecContext(ctx, `INSERT INTO exam_flags (contest_id, user_id, client_id, window_id, kind, page_w, page_h, screen_w, screen_h, at)
		VALUES (10, 1, 'c1', 'w1', 'side_panel', 1600, 1080, 1920, 1080, 1001)`); err == nil {
		t.Error("duplicate (contest_id, user_id, client_id) accepted")
	}
	// Bad dimension, empty client_id, invalid state/auto combinations fail CHECK.
	badInserts := []struct {
		name string
		sql  string
	}{
		{"negative page_w", `INSERT INTO exam_flags (contest_id, user_id, client_id, window_id, kind, page_w, page_h, screen_w, screen_h, at) VALUES (10, 1, 'b1', 'w1', 'side_panel', -1, 1080, 1920, 1080, 1000)`},
		{"huge screen_w", `INSERT INTO exam_flags (contest_id, user_id, client_id, window_id, kind, page_w, page_h, screen_w, screen_h, at) VALUES (10, 1, 'b2', 'w1', 'side_panel', 1600, 1080, 100001, 1080, 1000)`},
		{"empty client_id", `INSERT INTO exam_flags (contest_id, user_id, client_id, window_id, kind, page_w, page_h, screen_w, screen_h, at) VALUES (10, 1, '', 'w1', 'side_panel', 1600, 1080, 1920, 1080, 1000)`},
		{"pending with auto=1", `INSERT INTO exam_flags (contest_id, user_id, client_id, window_id, kind, page_w, page_h, screen_w, screen_h, at, state, auto) VALUES (10, 1, 'b3', 'w1', 'side_panel', 1600, 1080, 1920, 1080, 1000, 'pending', 1)`},
		{"approved without reviewed_at", `INSERT INTO exam_flags (contest_id, user_id, client_id, window_id, kind, page_w, page_h, screen_w, screen_h, at, state, auto) VALUES (10, 1, 'b4', 'w1', 'side_panel', 1600, 1080, 1920, 1080, 1000, 'approved', 0)`},
		{"auto=1 with reviewed_by", `INSERT INTO exam_flags (contest_id, user_id, client_id, window_id, kind, page_w, page_h, screen_w, screen_h, at, state, auto, reviewed_by, reviewed_at) VALUES (10, 1, 'b5', 'w1', 'side_panel', 1600, 1080, 1920, 1080, 1000, 'approved', 1, 2, 1000)`},
	}
	for _, tc := range badInserts {
		if _, err := d.ExecContext(ctx, tc.sql); err == nil {
			t.Errorf("%s was accepted", tc.name)
		}
	}

	// Valid human-reviewed row, then DELETE reviewer -> ON DELETE SET NULL.
	if _, err := d.ExecContext(ctx, `INSERT INTO exam_flags (contest_id, user_id, client_id, window_id, kind, page_w, page_h, screen_w, screen_h, at, state, auto, reviewed_by, reviewed_at, reason)
		VALUES (10, 1, 'c2', 'w1', 'side_panel', 1600, 1080, 1920, 1080, 1002, 'approved', 0, 2, 1005, 'Confirmed side panel open')`); err != nil {
		t.Fatalf("valid reviewed flag refused: %v", err)
	}
	if _, err := d.ExecContext(ctx, `DELETE FROM users WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	var revBy sql.NullInt64
	if err := d.QueryRowContext(ctx, `SELECT reviewed_by FROM exam_flags WHERE client_id = 'c2'`).Scan(&revBy); err != nil {
		t.Fatal(err)
	}
	if revBy.Valid {
		t.Errorf("reviewed_by = %d after deleting reviewer, want NULL", revBy.Int64)
	}

	// DELETE contest -> ON DELETE CASCADE.
	if _, err := d.ExecContext(ctx, `DELETE FROM contests WHERE id = 10`); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := d.QueryRowContext(ctx, `SELECT count(*) FROM exam_flags`).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Errorf("remaining exam_flags = %d after deleting contest, want 0", remaining)
	}
}
