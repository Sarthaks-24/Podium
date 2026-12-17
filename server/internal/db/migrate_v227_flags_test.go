package db

import (
	"context"
	"path/filepath"
	"testing"
)

// TestV227FlagsMigrationRehearsal (I1b, V227-71 amended) rehearses upgrading a
// synthetic 0023_v225_exam database to 0024_v227_flags with no production data.
func TestV227FlagsMigrationRehearsal(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "rehearse-0024.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	if _, err := MigrateTo(ctx, d, "0023_v225_exam"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, email, name, role, created_at) VALUES (1, 'stu@college.edu', 'Student', 'student', 100), (2, 'org@college.edu', 'Organiser', 'organiser', 100)`,
		`INSERT INTO contests (id, slug, title, starts_at, ends_at, exam_mode, created_at, updated_at) VALUES (10, 'exam-1', 'Exam 1', 1000, 5000, 1, 100, 100)`,
		`INSERT INTO contests (id, slug, title, starts_at, ends_at, exam_mode, created_at, updated_at) VALUES (11, 'week-1', 'Week 1', 1000, 5000, 0, 100, 100)`,
		`INSERT INTO contest_starts (contest_id, user_id, started_at, honour_accepted_at, window_id) VALUES (10, 1, 1100, 1100, 'win-1')`,
		`INSERT INTO exam_exits (contest_id, user_id, client_id, window_id, at, client_at) VALUES (10, 1, 'exit-1', 'win-1', 1200, 1199)`,
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatalf("seed %s: %v", q, err)
		}
	}

	applied, err := MigrateTo(ctx, d, "0024_v227_flags")
	if err != nil {
		t.Fatalf("MigrateTo 0024: %v", err)
	}
	if len(applied) != 1 || applied[0] != "0024_v227_flags" {
		t.Fatalf("applied = %v, want [0024_v227_flags]", applied)
	}

	// Both contests read default flag_policy='review' and panel_mode='flag'.
	for _, slug := range []string{"exam-1", "week-1"} {
		var policy, mode string
		if err := d.QueryRowContext(ctx, `SELECT flag_policy, panel_mode FROM contests WHERE slug = ?`, slug).Scan(&policy, &mode); err != nil {
			t.Fatal(err)
		}
		if policy != "review" || mode != "flag" {
			t.Errorf("contest %s: flag_policy=%q panel_mode=%q, want review/flag", slug, policy, mode)
		}
	}

	// Existing row counts are unchanged.
	counts := map[string]int{"users": 2, "contests": 2, "contest_starts": 1, "exam_exits": 1, "exam_flags": 0}
	for tbl, want := range counts {
		var got int
		if err := d.QueryRowContext(ctx, "SELECT count(*) FROM "+tbl).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s count = %d, want %d", tbl, got, want)
		}
	}

	// Check CHECK constraints on contests.flag_policy and contests.panel_mode.
	if _, err := d.ExecContext(ctx, `UPDATE contests SET flag_policy = 'bogus' WHERE id = 10`); err == nil {
		t.Error("invalid flag_policy accepted")
	}
	if _, err := d.ExecContext(ctx, `UPDATE contests SET panel_mode = 'bogus' WHERE id = 10`); err == nil {
		t.Error("invalid panel_mode accepted")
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
	again, err := MigrateTo(ctx, d, "0024_v227_flags")
	if err != nil || len(again) != 0 {
		t.Errorf("second MigrateTo applied %v (%v)", again, err)
	}
}
