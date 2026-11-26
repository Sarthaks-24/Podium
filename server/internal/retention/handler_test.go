package retention_test

import "testing"

// A run job that carries a handler belongs to whoever registered the
// handler, which purges its payloads itself: the retention job leaves it
// alone however old it is.
func TestRunPayloadsLeaveHandlerJobsAlone(t *testing.T) {
	f := newFixture(t)
	f.exec(`INSERT INTO jobs (id, kind, handler, priority, state, payload, created_at) VALUES (1, 'run', 'battle_run', 60, 'done', '{"inputs":[1]}', ?)`, f.ago(90*day))
	f.exec(`INSERT INTO job_results (job_id, seq, kind, idx, role, verdict, output) VALUES (1, 1, 'test', 0, 'program', 'AC', 'output text')`)
	f.exec(`INSERT INTO jobs (id, kind, priority, state, payload, created_at) VALUES (2, 'run', 10, 'done', '{"inputs":[1]}', ?)`, f.ago(90*day))
	res, err := f.job().Run(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.RunsEmptied != 1 {
		t.Errorf("emptied %d, want only the job without a handler", res.RunsEmptied)
	}
	if f.count("SELECT payload = '{\"inputs\":[1]}' FROM jobs WHERE id = 1") != 1 || f.count("SELECT output = 'output text' FROM job_results WHERE job_id = 1") != 1 {
		t.Error("the retention job emptied a handler job")
	}
	if f.count("SELECT payload = '{}' FROM jobs WHERE id = 2") != 1 {
		t.Error("the job without a handler was not emptied")
	}
}
