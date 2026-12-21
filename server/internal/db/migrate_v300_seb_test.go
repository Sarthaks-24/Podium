package db

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

// TestV300SEBMigrationRehearsal rehearses upgrading a synthetic
// 0024_v227_flags database to 0025_v300_seb and checks defaults, constraints,
// partial unique indexes and referential integrity.
func TestV300SEBMigrationRehearsal(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "rehearse-0025.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	if _, err := MigrateTo(ctx, d, "0024_v227_flags"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, email, name, role, created_at) VALUES (1, 'stu@college.edu', 'Student', 'student', 100), (2, 'org@college.edu', 'Organiser', 'organiser', 100)`,
		`INSERT INTO contests (id, slug, title, starts_at, ends_at, exam_mode, created_at, updated_at) VALUES (10, 'exam-1', 'Exam 1', 1000, 5000, 1, 100, 100)`,
		`INSERT INTO contests (id, slug, title, starts_at, ends_at, exam_mode, created_at, updated_at) VALUES (11, 'week-1', 'Week 1', 1000, 5000, 0, 100, 100)`,
		`INSERT INTO sessions (id, user_id, created_at, expires_at) VALUES ('sess-1', 1, 100, 5000)`,
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatalf("seed %s: %v", q, err)
		}
	}

	applied, err := MigrateTo(ctx, d, "0025_v300_seb")
	if err != nil {
		t.Fatalf("MigrateTo 0025: %v", err)
	}
	if len(applied) != 1 || applied[0] != "0025_v300_seb" {
		t.Fatalf("applied = %v, want [0025_v300_seb]", applied)
	}

	// Existing contests read default SEB columns cleanly.
	for _, slug := range []string{"exam-1", "week-1"} {
		var req, ver int
		var settings string
		var master, quit sql.NullString
		var frozen sql.NullInt64
		if err := d.QueryRowContext(ctx, `SELECT seb_required, seb_settings, seb_settings_version, seb_master_code, seb_master_frozen_at, seb_quit_path FROM contests WHERE slug = ?`, slug).
			Scan(&req, &settings, &ver, &master, &frozen, &quit); err != nil {
			t.Fatal(err)
		}
		if req != 0 || settings != "{}" || ver != 1 || master.Valid || frozen.Valid || quit.Valid {
			t.Errorf("contest %s defaults: req=%d settings=%q ver=%d master=%v frozen=%v quit=%v", slug, req, settings, ver, master, frozen, quit)
		}
	}

	// Existing session gets NULL scope_contest_id.
	var scope sql.NullInt64
	if err := d.QueryRowContext(ctx, `SELECT scope_contest_id FROM sessions WHERE id = 'sess-1'`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	if scope.Valid {
		t.Errorf("existing session scope_contest_id = %d, want NULL", scope.Int64)
	}

	// Existing row counts are unchanged and new tables start empty.
	counts := map[string]int{
		"users": 2, "contests": 2, "sessions": 1,
		"seb_file_fetches": 0, "seb_runs": 0, "seb_students": 0, "seb_waivers": 0, "seb_flags": 0,
	}
	for tbl, want := range counts {
		var got int
		if err := d.QueryRowContext(ctx, "SELECT count(*) FROM "+tbl).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s count = %d, want %d", tbl, got, want)
		}
	}

	// Check constraints on contests SEB columns and unique quit path.
	if _, err := d.ExecContext(ctx, `UPDATE contests SET seb_required = 2 WHERE id = 10`); err == nil {
		t.Error("invalid seb_required accepted")
	}
	if _, err := d.ExecContext(ctx, `UPDATE contests SET seb_settings = 'not-json' WHERE id = 10`); err == nil {
		t.Error("invalid seb_settings JSON accepted")
	}
	if _, err := d.ExecContext(ctx, `UPDATE contests SET seb_settings_version = 0 WHERE id = 10`); err == nil {
		t.Error("seb_settings_version 0 accepted")
	}
	if _, err := d.ExecContext(ctx, `UPDATE contests SET seb_quit_path = 'same-path' WHERE id = 10`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `UPDATE contests SET seb_quit_path = 'same-path' WHERE id = 11`); err == nil {
		t.Error("duplicate seb_quit_path accepted")
	}

	// Partial unique index on seb_runs allows at most one active run per student.
	if _, err := d.ExecContext(ctx, `INSERT INTO seb_runs (contest_id, user_id, made_at, used_at) VALUES (10, 1, 1000, 1100)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO seb_runs (contest_id, user_id, made_at, used_at) VALUES (10, 1, 1200, 1300)`); err == nil {
		t.Error("second active seb_run for the same student accepted")
	}
	// Ending the first run allows a new active run.
	if _, err := d.ExecContext(ctx, `UPDATE seb_runs SET ended_at = 1250, end_reason = 'replaced' WHERE contest_id = 10 AND user_id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO seb_runs (contest_id, user_id, made_at, used_at) VALUES (10, 1, 1300, 1400)`); err != nil {
		t.Fatalf("new active seb_run after ending previous failed: %v", err)
	}

	// Partial unique index on seb_runs allows at most one unused run password per student.
	if _, err := d.ExecContext(ctx, `INSERT INTO seb_runs (contest_id, user_id, password, made_at) VALUES (10, 1, 'unused-pass-1', 1500)`); err != nil {
		t.Fatalf("first unused seb_run failed: %v", err)
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO seb_runs (contest_id, user_id, password, made_at) VALUES (10, 1, 'unused-pass-2', 1600)`); err == nil {
		t.Error("second unused seb_run for the same student accepted")
	}
	if _, err := d.ExecContext(ctx, `UPDATE seb_runs SET password = NULL, ended_at = 1600, end_reason = 'replaced' WHERE contest_id = 10 AND user_id = 1 AND used_at IS NULL AND ended_at IS NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO seb_runs (contest_id, user_id, password, made_at) VALUES (10, 1, 'unused-pass-2', 1650)`); err != nil {
		t.Fatalf("replacement unused seb_run failed: %v", err)
	}

	// seb_students CHECK constraints and no exit PIN columns.
	if _, err := d.ExecContext(ctx, `INSERT INTO seb_students (contest_id, user_id, reconnects_used) VALUES (10, 1, -1)`); err == nil {
		t.Error("negative seb_students.reconnects_used accepted")
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO seb_students (contest_id, user_id, exit_pin) VALUES (10, 1, '123456')`); err == nil {
		t.Error("exit_pin column still exists on seb_students")
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO seb_students (contest_id, user_id) VALUES (10, 1)`); err != nil {
		t.Fatalf("valid seb_students insert failed: %v", err)
	}

	// seb_waivers allows one open waiver per contest (user_id NULL) and one per student.
	if _, err := d.ExecContext(ctx, `INSERT INTO seb_waivers (contest_id, user_id, granted_by, granted_at, reason) VALUES (10, NULL, 2, 1000, 'SEB failed across the room')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO seb_waivers (contest_id, user_id, granted_by, granted_at, reason) VALUES (10, NULL, 2, 1100, 'Duplicate turn off waiver')`); err == nil {
		t.Error("duplicate open contest-wide waiver accepted")
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO seb_waivers (contest_id, user_id, granted_by, granted_at, reason) VALUES (10, 1, 2, 1000, 'SEB will not install on laptop')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO seb_waivers (contest_id, user_id, granted_by, granted_at, reason) VALUES (10, 1, 2, 1100, 'Duplicate student waiver')`); err == nil {
		t.Error("duplicate open student waiver accepted")
	}

	// seb_flags accepts nullable user_id and enforces review CHECK constraint.
	if _, err := d.ExecContext(ctx, `INSERT INTO seb_flags (contest_id, user_id, kind, detail, client_hash, created_at) VALUES (10, NULL, 'seb_not_in_seb', 'normal browser', 'h1', 1000)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO seb_flags (contest_id, user_id, kind, detail, client_hash, created_at, state) VALUES (10, 1, 'seb_environment', 'mismatch', 'h1', 1000, 'approved')`); err == nil {
		t.Error("approved seb_flag without reviewed_at accepted")
	}

	// PRAGMA integrity_check ok and PRAGMA foreign_key_check empty.
	var integrity string
	if err := d.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Errorf("integrity_check = %q (%v)", integrity, err)
	}
	fkRows, err := d.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer fkRows.Close()
	if fkRows.Next() {
		t.Error("PRAGMA foreign_key_check returned violations")
	}

	// Second MigrateTo applies nothing.
	again, err := MigrateTo(ctx, d, "0025_v300_seb")
	if err != nil || len(again) != 0 {
		t.Errorf("second MigrateTo applied %v (%v)", again, err)
	}
}
