package contests

import (
	"context"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
)

func examEdit(c *Contest, mutate func(*Edit)) Edit {
	e := Edit{Title: c.Title, StartsAt: c.Schedule.StartsAt, EndsAt: c.Schedule.EndsAt, PracticeAfterEnd: true, MinGapS: 30,
		MaxPerProblem: 15, Languages: c.Languages, FreezeMinutes: 30, Exam: c.Exam, SEBRequired: c.SEBRequired}
	mutate(&e)
	return e
}

func TestExamModeForcesOptions(t *testing.T) {
	r := newSvc(t)
	c := r.contest(t, func(e *Edit) { e.Exam = ExamOptions{ExamMode: true, ExamExitLimit: 2} })
	x := c.Exam
	if !x.ExamMode || !x.FullScreen || !x.CountFocus || !x.BlockPaste || !x.BlockCopy || x.ExamExitLimit != 2 || x.ExamOnLimit != OnLimitEnd {
		t.Fatalf("created exam options %+v", x)
	}
	u, err := r.svc.Update(context.Background(), c.ID, examEdit(c, func(e *Edit) { e.Exam = ExamOptions{ExamMode: true, ExamExitLimit: 2, ExamOnLimit: OnLimitRecord} }), owner)
	if err != nil || !u.Exam.FullScreen || !u.Exam.BlockCopy || u.Exam.ExamOnLimit != OnLimitRecord {
		t.Fatalf("update: %v %+v", err, u)
	}
	if _, err := r.svc.Update(context.Background(), c.ID, examEdit(c, func(e *Edit) { e.Exam = ExamOptions{ExamMode: true, ExamExitLimit: 21} }), owner); err == nil {
		t.Error("limit 21 accepted")
	}
}

func TestExamModeLockedAfterStart(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	c := r.contest(t, func(e *Edit) { e.Exam = ExamOptions{ExamMode: true, ExamExitLimit: 3} })
	*r.now = at(1)
	_, err := r.svc.Update(ctx, c.ID, examEdit(c, func(e *Edit) { e.Exam.ExamMode = false }), owner)
	if fe, ok := err.(FieldErrors); !ok || fe["exam_mode"] == "" {
		t.Fatalf("turning exam mode off after the start: %v", err)
	}
	_, err = r.svc.Update(ctx, c.ID, examEdit(c, func(e *Edit) { e.Exam.ExamExitLimit = 5 }), owner)
	if fe, ok := err.(FieldErrors); !ok || fe["exam_exit_limit"] == "" {
		t.Fatalf("changing the limit after the start: %v", err)
	}
}

func TestOnLimitChangeableAfterStart(t *testing.T) {
	r := newSvc(t)
	c := r.contest(t, func(e *Edit) { e.Exam = ExamOptions{ExamMode: true, ExamExitLimit: 3} })
	*r.now = at(1)
	u, err := r.svc.Update(context.Background(), c.ID, examEdit(c, func(e *Edit) { e.Exam.ExamOnLimit = OnLimitRecord }), owner)
	if err != nil || u.Exam.ExamOnLimit != OnLimitRecord {
		t.Fatalf("on limit after the start: %v", err)
	}
}

func TestForgetRemovesExamRows(t *testing.T) {
	r := newSvc(t)
	c := r.contest(t, nil)
	execNoFK(t, r, `INSERT INTO users (id, email, name, role, created_at) VALUES (9, 'ana@college.edu', 'Ana', 'student', 0)`)
	execNoFK(t, r, `INSERT INTO exam_exits (contest_id, user_id, client_id, window_id, at) VALUES (1, 9, 'c1', 'w', 5), (1, 2, 'c2', 'w', 5)`)
	execNoFK(t, r, `INSERT INTO exam_signals (contest_id, user_id, kind, window_id, at) VALUES (1, 9, 'devtools_key', 'w', 5), (1, 2, 'devtools_key', 'w', 5)`)
	execNoFK(t, r, `INSERT INTO exam_flags (contest_id, user_id, client_id, window_id, kind, page_w, page_h, screen_w, screen_h, at) VALUES (1, 9, 'f1', 'w', 'side_panel', 1500, 1080, 1920, 1080, 5), (1, 2, 'f2', 'w', 'side_panel', 1500, 1080, 1920, 1080, 5)`)
	_ = c
	ctx := auth.WithActor(context.Background(), auth.Actor{ID: 1, Email: "owner@college.edu", Role: auth.Owner})
	a := &auth.Service{DB: r.svc.DB, OwnerEmail: "owner@college.edu", Now: func() time.Time { return *r.now }}
	if _, err := a.Forget(ctx, "ana@college.edu", true, false); err != nil {
		t.Fatal(err)
	}
	if n := count(t, r, `SELECT count(*) FROM exam_exits WHERE user_id = 9`); n != 0 {
		t.Errorf("%d exit rows left", n)
	}
	if n := count(t, r, `SELECT count(*) FROM exam_signals WHERE user_id = 9`); n != 0 {
		t.Errorf("%d sign rows left", n)
	}
	if n := count(t, r, `SELECT count(*) FROM exam_flags WHERE user_id = 9`); n != 0 {
		t.Errorf("%d flag rows left", n)
	}
	if n := count(t, r, `SELECT count(*) FROM exam_exits`) + count(t, r, `SELECT count(*) FROM exam_signals`) + count(t, r, `SELECT count(*) FROM exam_flags`); n != 3 {
		t.Errorf("%d other rows left, want 3", n)
	}
}

func TestForgetRemovesSEBRows(t *testing.T) {
	r, c := sebRig(t, nil)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := r.svc.DB.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (id, email, name, role, created_at) VALUES (9, 'ana@college.edu', 'Ana', 'student', 0)`)
	exec(`INSERT INTO seb_runs (contest_id, user_id, password, file_token, file_token_expires_at, made_at, client_hash, user_agent) VALUES
		(?, 9, 'ana-secret-pw', 'ana-file-tok', 999999, 5, 'h-ana', 'SEB/3.10'),
		(?, 2, 'asha-secret-pw', 'asha-file-tok', 999999, 5, 'h-asha', 'SEB/3.10')`, c.ID, c.ID)
	exec(`INSERT INTO seb_students (contest_id, user_id, last_seen_at, reconnects_used) VALUES (?, 9, 5, 1), (?, 2, 5, 0)`, c.ID, c.ID)
	exec(`INSERT INTO seb_waivers (contest_id, user_id, granted_by, granted_at, reason) VALUES
		(?, 9, 1, 5, 'Ana laptop issue'),
		(?, 2, 1, 5, 'Asha laptop issue'),
		(?, NULL, 1, 5, 'Contest-wide turn off')`, c.ID, c.ID, c.ID)
	exec(`INSERT INTO seb_flags (contest_id, user_id, kind, detail, client_hash, created_at) VALUES
		(?, 9, 'seb_environment', 'missing key', 'h-ana', 5),
		(?, 2, 'seb_environment', 'missing key', 'h-asha', 5),
		(?, NULL, 'seb_not_in_seb', 'plain browser', 'h-anon', 5)`, c.ID, c.ID, c.ID)
	exec(`INSERT INTO seb_file_fetches (contest_id, user_id, method, outcome, user_agent, at) VALUES
		(?, 9, 'GET', 'served', 'SEB/3.10', 5),
		(?, 2, 'GET', 'served', 'SEB/3.10', 5)`, c.ID, c.ID)

	ctx := auth.WithActor(context.Background(), auth.Actor{ID: 1, Email: "owner@college.edu", Role: auth.Owner})
	a := &auth.Service{DB: r.svc.DB, OwnerEmail: "owner@college.edu", Now: func() time.Time { return *r.now }}
	if _, err := a.Forget(ctx, "ana@college.edu", true, false); err != nil {
		t.Fatal(err)
	}
	for _, tbl := range []string{"seb_runs", "seb_students", "seb_waivers", "seb_flags", "seb_file_fetches"} {
		if n := count(t, r, `SELECT count(*) FROM `+tbl+` WHERE user_id = 9`); n != 0 {
			t.Errorf("%s has %d rows left for forgotten user, want 0", tbl, n)
		}
	}
	if n := count(t, r, `SELECT count(*) FROM seb_runs WHERE password = 'ana-secret-pw' OR file_token = 'ana-file-tok'`); n != 0 {
		t.Errorf("forgotten user's SEB secrets remain in seb_runs: %d", n)
	}
	// Other students and contest-level rows remain untouched.
	if n := count(t, r, `SELECT count(*) FROM seb_runs WHERE user_id = 2 AND password = 'asha-secret-pw'`); n != 1 {
		t.Errorf("other student's seb_runs changed: %d", n)
	}
	if n := count(t, r, `SELECT count(*) FROM seb_students WHERE user_id = 2`); n != 1 {
		t.Errorf("other student's seb_students changed: %d", n)
	}
	if n := count(t, r, `SELECT count(*) FROM seb_waivers`); n != 2 {
		t.Errorf("remaining seb_waivers = %d, want 2", n)
	}
	if n := count(t, r, `SELECT count(*) FROM seb_flags`); n != 2 {
		t.Errorf("remaining seb_flags = %d, want 2", n)
	}
	if n := count(t, r, `SELECT count(*) FROM seb_file_fetches WHERE user_id = 2`); n != 1 {
		t.Errorf("other student's seb_file_fetches changed: %d", n)
	}
}

func TestExamModeCannotTurnOnAfterStart(t *testing.T) {
	r := newSvc(t)
	c := r.contest(t, nil)
	*r.now = at(1)
	_, err := r.svc.Update(context.Background(), c.ID, examEdit(c, func(e *Edit) { e.Exam.ExamMode = true }), owner)
	if fe, ok := err.(FieldErrors); !ok || fe["exam_mode"] == "" {
		t.Fatalf("turning exam mode on after the start: %v", err)
	}
}
