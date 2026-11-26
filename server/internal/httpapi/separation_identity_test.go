package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/contests"
	"github.com/Sarthaks-24/podium/internal/retention"
)

// identityScenario builds a contest with two students and submissions, adds
// the rows of the named seed files from the separation package,
// and returns what the contest side shows: both boards, the CSV export,
// the integrity counts and latest check, and what the retention job does.
// The test never names a battle or points table: the SQL lives in .sql files.
func identityScenario(t *testing.T, seeds ...string) string {
	t.Helper()
	ctx := context.Background()
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	pa := s.importProblem(owner, "plus-a")
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	id := s.createContest(owner, "ident", start, map[string]int64{"A": pa}, map[string]any{"freeze_minutes": 30, "graded": true})
	asha := s.signedIn("asha@college.edu", "Asha")
	ben := s.signedIn("ben@college.edu", "Ben")
	s.at(start, 1)
	for _, b := range []*browser{asha, ben} {
		b.do("POST", "/api/contests/ident/start", map[string]any{"accept_honour": true}, s.srv.URL)
	}
	s.submit(asha, "ident", "A", "correct")
	s.at(start, 2)
	s.submit(ben, "ident", "A", "int32")
	// Inside the freeze window, so the two variants differ.
	s.at(start, 100)
	s.submit(ben, "ident", "A", "correct")
	for _, q := range []string{
		fmt.Sprintf(`INSERT INTO integrity_events (user_id, problem_id, contest_id, kind, size, created_at)
			SELECT id, %d, %d, 'paste', 40, 5 FROM users WHERE email = 'ben@college.edu'`, pa, id),
		`INSERT INTO jobs (kind, priority, state, payload, created_at) VALUES ('run', 10, 'done', '{"old":"run"}', 1)`,
		fmt.Sprintf(`INSERT INTO integrity_runs (contest_id, state, started_at, finished_at, stats) VALUES (%d, 'done', 7, 8, '{}')`, id),
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range seeds {
		sql, err := os.ReadFile(filepath.Join("..", "separation", "testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(string(sql)); err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
	}

	var out strings.Builder
	c, err := s.contests.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, variant := range []string{contests.VariantFull, contests.VariantFrozen} {
		st, err := s.contests.Board(ctx, c, variant)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(st)
		fmt.Fprintf(&out, "board %s: %s\n", variant, b)
	}
	req, _ := http.NewRequest("GET", fmt.Sprintf("%s/api/admin/contests/%d/export.csv?tz=UTC", s.srv.URL, id), nil)
	resp, err := owner.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	fmt.Fprintf(&out, "csv %d: %s\n", resp.StatusCode, body)
	counts, err := s.integrity.ContestCounts(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(counts)
	fmt.Fprintf(&out, "counts: %s\n", b)
	latest, err := s.integrity.Latest(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	b, _ = json.Marshal(latest)
	fmt.Fprintf(&out, "latest: %s\n", b)

	s.clock.set(start.Add(90 * 24 * time.Hour))
	res, err := (&retention.Job{DB: s.db, Now: s.clock.now}).Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(&out, "retention: %+v\n", res)
	// The admin queue view and job metrics: the contest kinds and the
	// judging latency. Jobs that carry a handler are counted under it, so
	// none of them shows here (the queue totals do include them, and are
	// left out).
	st, err := s.subs.Jobs.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"validate", "generate", "generate_inputs", "submit", "run"} {
		fmt.Fprintf(&out, "queue %s: %+v\n", k, st.Kinds[k])
	}
	fmt.Fprintf(&out, "latency: %d %d %d %d %d\n", st.SubmitsJudged, st.SubmitWaitP50MS, st.SubmitWaitP95MS, st.SubmitTotalP50MS, st.SubmitTotalP95MS)
	// What the job leaves of the contest side: every job without a handler,
	// their results, and the submissions.
	for _, q := range []string{
		`SELECT id, kind, state, payload, summary FROM jobs WHERE handler IS NULL ORDER BY id`,
		`SELECT job_id, output, stderr FROM job_results WHERE job_id IN (SELECT id FROM jobs WHERE handler IS NULL) ORDER BY job_id`,
		`SELECT id, job_id, contest_id, user_id, verdict, score FROM submissions ORDER BY id`,
	} {
		rows, err := s.db.Query(q)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&out, "row %v\n", vals)
		}
		rows.Close()
	}
	return out.String()
}

// Battle rows and battle jobs in the database change nothing a contest
// shows or does: boards, CSV export, integrity views and retention are
// byte-identical with and without them (separation gate, plan 3.2).
func TestBattleRowsDoNotChangeContestOutput(t *testing.T) {
	without := identityScenario(t)
	with := identityScenario(t, "battle_seed.sql")
	if !strings.Contains(without, "board frozen") || !strings.Contains(without, "asha@college.edu") {
		t.Fatalf("scenario produced nothing to compare:\n%s", without)
	}
	if without != with {
		t.Errorf("contest output changed when battle rows exist:\n--- without\n%s\n--- with\n%s", without, with)
	}
}

// Points rows (finals, awards, adjustments) change nothing a contest shows or
// does either, and neither do both kinds of rows together.
func TestPointsRowsDoNotChangeContestOutput(t *testing.T) {
	without := identityScenario(t)
	if !strings.Contains(without, "board frozen") {
		t.Fatalf("scenario produced nothing to compare:\n\n%s", without)
	}
	for _, seeds := range [][]string{{"points_seed.sql"}, {"battle_seed.sql", "points_seed.sql"}} {
		if with := identityScenario(t, seeds...); with != without {
			t.Errorf("contest output changed with %v:\n--- without\n%s\n--- with\n%s", seeds, without, with)
		}
	}
}

// Jobs that carry a handler are counted under it in the queue view and the
// metrics, never as submit or run work.
func TestHandlerJobsCountedUnderTheirHandler(t *testing.T) {
	s := newSite(t)
	for _, q := range []string{
		`INSERT INTO jobs (kind, handler, priority, state, payload, created_at) VALUES ('submit', 'battle_submit', 60, 'queued', '{}', 1)`,
		`INSERT INTO jobs (kind, handler, priority, state, payload, created_at, started_at) VALUES ('run', 'battle_run', 60, 'leased', '{}', 1, 2)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	st, err := s.subs.Jobs.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Kinds["battle_submit"].Queued != 1 || st.Kinds["battle_run"].Leased != 1 || st.Kinds["submit"].Queued != 0 || st.Kinds["run"].Leased != 0 {
		t.Fatalf("kinds: %+v", st.Kinds)
	}
	if len(st.LeasedJobs) != 1 || st.LeasedJobs[0].Kind != "battle_run" {
		t.Fatalf("leased: %+v", st.LeasedJobs)
	}
}
