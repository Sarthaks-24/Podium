package db

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// claimPlanSQL is the text of jobs.claimSQL for three kinds in the on-time
// mode, copied here because the jobs package imports db. If the claim query
// changes, update this copy: the point is that 0018 leaves its plan alone.
const claimPlanSQL = `SELECT id, kind, payload, deadline_at, contest_id, handler FROM jobs WHERE state = 'queued' AND kind IN (?, ?, ?)
		AND (contest_id IS NULL OR NOT EXISTS (SELECT 1 FROM contests c WHERE c.id = jobs.contest_id AND c.paused = 1))
		AND NOT (kind = 'run' AND contest_id IS NOT NULL AND coalesce(? >= (SELECT c.ends_at + 60000 * (c.extended_minutes +
	coalesce((SELECT e.minutes FROM contest_extensions e WHERE e.contest_id = c.id AND e.user_id = jobs.created_by), 0))
	FROM contests c WHERE c.id = jobs.contest_id), 0)) ORDER BY priority, id LIMIT 1`

func claimPlan(ctx context.Context, t *testing.T, d *sql.DB) string {
	t.Helper()
	q := claimPlanSQL
	var has int
	if err := d.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('jobs') WHERE name = 'handler'`).Scan(&has); err != nil {
		t.Fatal(err)
	}
	if has == 0 {
		// Before 0018 the column does not exist; the select list does not
		// change the plan.
		q = strings.Replace(q, ", handler FROM", " FROM", 1)
	}
	rows, err := d.QueryContext(ctx, "EXPLAIN QUERY PLAN "+q, "submit", "run", "validate", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%d/%d %s", id, parent, detail))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, "\n")
}

// 0018 adds the battle schema. On a database shaped like v2.1.1 with a job
// of every kind and rows pointing at them, no row changes, every old job
// has a null handler, the claim query keeps its plan, the foreign key check
// is clean, and a battle_topics value that is not JSON is refused.
func TestBattlesMigrationKeepsEveryRow(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := MigrateTo(ctx, d, "0017_v211_locked_code"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, email, role, created_at) VALUES (1, 'owner@x.edu', 'owner', 1), (2, 'asha@x.edu', 'student', 2)`,
		`INSERT INTO problems (id, slug, title, time_limit_ms, memory_limit_mb, checker, reference_language, created_at, updated_at, content_hash)
			VALUES (1, 'two-sum', 'Two sum', 1000, 256, 'tokens', 'cpp17', 0, 0, 'h1')`,
		`INSERT INTO problem_revisions (id, problem_id, rev, content_hash, title, created_at) VALUES (1, 1, 1, 'h1', 'Two sum', 0)`,
		`INSERT INTO contests (id, slug, title, starts_at, ends_at, created_at, updated_at) VALUES (1, 'week-1', 'Week 1', 0, 1000, 0, 0)`,
		`INSERT INTO jobs (id, kind, priority, state, payload, summary, created_by, created_at, contest_id) VALUES
			(1, 'validate', 88, 'done', '{"a":1}', '{"ok":true}', 1, 10, NULL),
			(2, 'submit', 20, 'done', '{"b":2}', '{"v":"AC"}', 2, 11, 1),
			(3, 'run', 10, 'queued', '{"c":3}', '', 2, 12, 1),
			(4, 'generate', 70, 'failed', '{"d":4}', '', 1, 13, NULL),
			(5, 'generate_inputs', 70, 'leased', '{"e":5}', '', 1, 14, NULL)`,
		`INSERT INTO submissions (id, job_id, problem_id, contest_id, user_id, kind, language, source, source_sha, created_at)
			VALUES (1, 2, 1, 1, 2, 'submit', 'cpp17', 'int main(){}', 'sha', 11)`,
		`INSERT INTO validations (id, problem_id, job_id, content_hash, created_at) VALUES (1, 1, 1, 'h1', 10)`,
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatalf("%v: %s", err, q)
		}
	}
	dump := func() string {
		t.Helper()
		var parts []string
		for _, q := range []string{
			`SELECT group_concat(id || '|' || kind || '|' || priority || '|' || state || '|' || payload || '|' || summary || '|' || coalesce(created_by, 'n') || '|' || created_at || '|' || coalesce(contest_id, 'n'), ';') FROM (SELECT * FROM jobs ORDER BY id)`,
			`SELECT group_concat(id || '|' || job_id || '|' || problem_id || '|' || source || '|' || created_at, ';') FROM submissions`,
			`SELECT group_concat(id || '|' || job_id || '|' || content_hash, ';') FROM validations`,
			`SELECT group_concat(id || '|' || slug || '|' || title || '|' || content_hash, ';') FROM problems`,
			`SELECT group_concat(id || '|' || email || '|' || role || '|' || created_at, ';') FROM users`,
		} {
			var s string
			if err := d.QueryRowContext(ctx, q).Scan(&s); err != nil {
				t.Fatal(err)
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, "\n")
	}
	before, planBefore := dump(), claimPlan(ctx, t, d)

	applied, err := MigrateTo(ctx, d, "0018_v220_battles")
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 1 || applied[0] != "0018_v220_battles" {
		t.Fatalf("applied %v, want only 0018_v220_battles", applied)
	}
	if after := dump(); after != before {
		t.Errorf("rows changed:\nbefore %s\n after %s", before, after)
	}
	var jobs, nulls int
	if err := d.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE handler IS NULL) FROM jobs`).Scan(&jobs, &nulls); err != nil || jobs != 5 || nulls != 5 {
		t.Errorf("jobs %d, null handlers %d (%v): want 5 and 5", jobs, nulls, err)
	}
	var allowed, hidden int
	var topics string
	if err := d.QueryRowContext(ctx, `SELECT battle_allowed, battle_topics, (SELECT max(leaderboards_hidden) FROM users) FROM problems WHERE id = 1`).Scan(&allowed, &topics, &hidden); err != nil || allowed != 0 || topics != "[]" || hidden != 0 {
		t.Errorf("defaults: %d %q %d (%v)", allowed, topics, hidden, err)
	}
	if got := claimPlan(ctx, t, d); got != planBefore {
		t.Errorf("claim query plan changed:\nbefore %s\n after %s", planBefore, got)
	}
	var n int
	if err := d.QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check").Scan(&n); err != nil || n != 0 {
		t.Errorf("foreign_key_check: %d rows (%v)", n, err)
	}
	if _, err := d.ExecContext(ctx, `UPDATE problems SET battle_topics = 'not json' WHERE id = 1`); err == nil {
		t.Error("battle_topics = 'not json' was accepted")
	}
	if _, err := d.ExecContext(ctx, `UPDATE problems SET battle_topics = '["arrays"]', battle_allowed = 1 WHERE id = 1`); err != nil {
		t.Errorf("valid topics refused: %v", err)
	}
	again, err := MigrateTo(ctx, d, "0018_v220_battles")
	if err != nil || len(again) != 0 {
		t.Errorf("second Migrate applied %v (%v)", again, err)
	}
	var ok string
	if err := d.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&ok); err != nil || ok != "ok" {
		t.Errorf("integrity_check: %q (%v)", ok, err)
	}
}
