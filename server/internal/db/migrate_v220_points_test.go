package db

import (
	"context"
	"path/filepath"
	"testing"
)

// 0019 adds contests.graded and the contest_points_* tables. Every contest
// that exists before it reads graded 0, no row changes, the foreign key
// check is clean, and a graded value other than 0 or 1 is refused.
func TestPointsMigrationLeavesEveryContestUngraded(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := MigrateTo(ctx, d, "0018_v220_battles"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, email, role, created_at) VALUES (1, 'owner@x.edu', 'owner', 1), (2, 'asha@x.edu', 'student', 2)`,
		`INSERT INTO contests (id, slug, title, starts_at, ends_at, created_at, updated_at) VALUES (1, 'week-1', 'Week 1', 0, 1000, 0, 0), (2, 'week-2', 'Week 2', 5000, 9000, 0, 0)`,
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatalf("%v: %s", err, q)
		}
	}
	applied, err := MigrateTo(ctx, d, "0019_v220_points")
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 1 || applied[0] != "0019_v220_points" {
		t.Fatalf("applied %v, want only 0019_v220_points", applied)
	}
	var n, graded int
	if err := d.QueryRowContext(ctx, `SELECT count(*), coalesce(max(graded), 0) FROM contests`).Scan(&n, &graded); err != nil || n != 2 || graded != 0 {
		t.Errorf("contests %d, max graded %d (%v): want 2 and 0", n, graded, err)
	}
	if _, err := d.ExecContext(ctx, `UPDATE contests SET graded = 2 WHERE id = 1`); err == nil {
		t.Error("graded = 2 was accepted")
	}
	if _, err := d.ExecContext(ctx, `UPDATE contests SET graded = 1 WHERE id = 1`); err != nil {
		t.Errorf("graded = 1 refused: %v", err)
	}
	for _, q := range []string{
		`INSERT INTO contest_points_finals (contest_id, final_at) VALUES (1, 1000)`,
		`INSERT INTO contest_points_awards (contest_id, user_id, place, field, points, updated_at) VALUES (1, 2, 1, 1, 100, 5)`,
		`INSERT INTO contest_points_adjustments (user_id, delta, reason, by_user, at) VALUES (2, -5, 'typo', 1, 6)`,
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Errorf("%v: %s", err, q)
		}
	}
	if err := d.QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check").Scan(&n); err != nil || n != 0 {
		t.Errorf("foreign_key_check: %d rows (%v)", n, err)
	}
	again, err := MigrateTo(ctx, d, "0019_v220_points")
	if err != nil || len(again) != 0 {
		t.Errorf("second Migrate applied %v (%v)", again, err)
	}
}
