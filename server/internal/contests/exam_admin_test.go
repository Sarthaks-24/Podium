package contests

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const goodReason = "Wifi dropped during the exam"

var staff = Actor{ID: 1, Email: "owner@college.edu", Role: "owner"}

func (r *svcRig) extraMinutes(t *testing.T, c *Contest) int {
	t.Helper()
	var m int
	if err := r.svc.DB.QueryRow(`SELECT coalesce((SELECT minutes FROM contest_extensions WHERE contest_id = ? AND user_id = 2), 0)`, c.ID).Scan(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (r *svcRig) auditN(t *testing.T, c *Contest, action string) int {
	t.Helper()
	var n int
	r.svc.DB.QueryRow(`SELECT count(*) FROM contest_audit WHERE contest_id = ? AND action = ?`, c.ID, action).Scan(&n)
	return n
}

func (r *svcRig) endedAt(t *testing.T, c *Contest) (ended bool) {
	t.Helper()
	var v *int64
	if err := r.svc.DB.QueryRow(`SELECT ended_early_at FROM contest_starts WHERE contest_id = ? AND user_id = 2`, c.ID).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v != nil
}

func TestLetBackAllowsOneMoreExit(t *testing.T) {
	r, c := examRig(t, 1, nil)
	r.exit(t, c, "a", "w1", 0)
	if s := r.exit(t, c, "b", "w1", 0); !s.Ended {
		t.Fatalf("second exit did not end: %+v", s)
	}
	*r.now = at(12)
	if err := r.svc.LetBack(context.Background(), c, 2, goodReason, 0, 1, staff); err != nil {
		t.Fatal(err)
	}
	if r.endedAt(t, c) {
		t.Fatal("still ended after let back")
	}
	*r.now = at(13)
	if s := r.exit(t, c, "c", "w1", 0); s.Ended || s.Exits != 1 || s.Allowed != 1 {
		t.Fatalf("one more exit: %+v", s)
	}
	*r.now = at(14)
	if s := r.exit(t, c, "d", "w1", 0); !s.Ended {
		t.Fatalf("the next exit did not end: %+v", s)
	}
	if n := r.auditN(t, c, "exam_let_back"); n != 1 {
		t.Errorf("let back audit rows: %d", n)
	}
}

func TestLetBackWithCountFarOver(t *testing.T) {
	r, c := examRig(t, 3, func(e *Edit) { e.Exam.ExamOnLimit = OnLimitRecord })
	for i := 0; i < 6; i++ {
		*r.now = at(10 + i)
		r.exit(t, c, string(rune('a'+i)), "w1", 0)
	}
	if _, err := r.svc.DB.Exec(`UPDATE contest_starts SET ended_early_at = ? WHERE contest_id = ? AND user_id = 2`, at(16).UnixMilli(), c.ID); err != nil {
		t.Fatal(err)
	}
	*r.now = at(17)
	if err := r.svc.LetBack(context.Background(), c, 2, goodReason, 0, 1, staff); err != nil {
		t.Fatal(err)
	}
	c.Exam.ExamOnLimit = OnLimitEnd
	*r.now = at(18)
	if s := r.exit(t, c, "z", "w1", 0); s.Ended || s.Exits != 1 {
		t.Fatalf("exit after let back with count 6: %+v", s)
	}
}

func TestLetBackAddsMinutes(t *testing.T) {
	r, c := examRig(t, 1, nil)
	r.exit(t, c, "a", "w1", 0)
	r.exit(t, c, "b", "w1", 0)
	if _, err := r.svc.DB.Exec(`INSERT INTO contest_extensions (contest_id, user_id, minutes, reason) VALUES (?, 2, 5, 'x')`, c.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.LetBack(context.Background(), c, 2, goodReason, 10, 1, staff); err != nil {
		t.Fatal(err)
	}
	if m := r.extraMinutes(t, c); m != 15 {
		t.Errorf("extension %d, want 15", m)
	}
	if r.auditN(t, c, "exam_let_back") != 1 || r.auditN(t, c, AuditExtension) != 1 {
		t.Error("let back and extension each need an audit row")
	}
}

func TestLetBackRefusals(t *testing.T) {
	r, c := examRig(t, 3, nil)
	ctx := context.Background()
	if err := r.svc.LetBack(ctx, c, 2, goodReason, 0, 1, staff); !errors.Is(err, ErrNotEnded) {
		t.Errorf("not ended: %v", err)
	}
	if err := r.svc.LetBack(ctx, c, 3, goodReason, 0, 1, staff); !errors.Is(err, ErrNotFound) {
		t.Errorf("no attempt: %v", err)
	}
	if err := r.svc.LetBack(ctx, c, 2, "short", 0, 1, staff); err == nil {
		t.Error("short reason accepted")
	}
	if err := r.svc.LetBack(ctx, c, 2, goodReason, 241, 1, staff); err == nil {
		t.Error("241 extra minutes accepted")
	}
	if r.auditN(t, c, "exam_let_back") != 0 {
		t.Error("a refused action wrote an audit row")
	}
}

func TestResetExitsRestoresLimit(t *testing.T) {
	r, c := examRig(t, 3, nil)
	r.exit(t, c, "a", "w1", 0)
	r.exit(t, c, "b", "w1", 0)
	if _, err := r.svc.DB.Exec(`UPDATE contest_starts SET exit_allowance = 1 WHERE contest_id = ? AND user_id = 2`, c.ID); err != nil {
		t.Fatal(err)
	}
	*r.now = at(12)
	if err := r.svc.ResetExits(context.Background(), c, 2, goodReason, staff); err != nil {
		t.Fatal(err)
	}
	*r.now = at(13)
	if s := r.exit(t, c, "c", "w1", 0); s.Exits != 1 || s.Allowed != 3 || s.Ended {
		t.Fatalf("after reset: %+v", s)
	}
	if r.auditN(t, c, "exam_exits_reset") != 1 {
		t.Error("no audit row")
	}
}

func TestExemptSkipsEnd(t *testing.T) {
	r, c := examRig(t, 0, nil)
	ctx := context.Background()
	if err := r.svc.SetExempt(ctx, c, 2, true, goodReason, staff); err != nil {
		t.Fatal(err)
	}
	if s := r.exit(t, c, "a", "w1", 0); s.Ended {
		t.Fatalf("exempt student ended: %+v", s)
	}
	if err := r.svc.SetExempt(ctx, c, 2, false, goodReason, staff); err != nil {
		t.Fatal(err)
	}
	if s := r.exit(t, c, "b", "w1", 0); !s.Ended {
		t.Fatalf("exemption removed but not ended: %+v", s)
	}
	if r.auditN(t, c, "exam_exempt") != 2 {
		t.Error("each change needs an audit row")
	}
}

func TestSetOnLimit(t *testing.T) {
	r, c := examRig(t, 0, nil)
	ctx := context.Background()
	if err := r.svc.SetOnLimit(ctx, c, "nope", goodReason, staff); err == nil {
		t.Error("bad value accepted")
	}
	if err := r.svc.SetOnLimit(ctx, c, OnLimitRecord, goodReason, staff); err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.Get(ctx, c.ID)
	if err != nil || got.Exam.ExamOnLimit != OnLimitRecord {
		t.Fatalf("on limit: %v %+v", err, got)
	}
	if r.auditN(t, c, "exam_on_limit") != 1 {
		t.Error("no audit row")
	}
}

func TestExamRowsStates(t *testing.T) {
	r, c := examRig(t, 1, func(e *Edit) { e.Audience = AudienceInvited })
	ctx := context.Background()
	// Add an invited student (user 9) who has not started yet.
	if _, err := r.svc.DB.ExecContext(ctx, `INSERT INTO users (id, email, name, role, created_at) VALUES (9, 'dev@college.edu', 'Dev', 'student', 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.DB.ExecContext(ctx, `INSERT INTO contest_invites (contest_id, user_id, invited_by, invited_at) VALUES (?, 2, 1, 0), (?, 9, 1, 0)`, c.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	rows, err := r.svc.ExamRows(ctx, c)
	if err != nil || len(rows) != 2 {
		t.Fatalf("fresh: %v %+v", err, rows)
	}
	byID := map[int64]ExamRow{}
	for _, row := range rows {
		byID[row.UserID] = row
	}
	if byID[2].State != "in" || byID[2].Ended || byID[2].Exits != 0 || byID[2].Allowed != 1 {
		t.Fatalf("started student: %+v", byID[2])
	}
	if byID[9].State != "not_started" {
		t.Fatalf("invited unstarted student state = %q, want not_started", byID[9].State)
	}
	*r.now = at(11)
	if err := r.svc.RecordSign(ctx, c, 2, "devtools_key", "w1"); err != nil {
		t.Fatal(err)
	}
	r.exit(t, c, "a", "w1", 0)
	*r.now = at(12)
	r.exit(t, c, "b", "w1", 0)
	rows, _ = r.svc.ExamRows(ctx, c)
	var got ExamRow
	for _, row := range rows {
		if row.UserID == 2 {
			got = row
		}
	}
	if !got.Ended || got.State != "ended_early" || got.Exits != 2 || got.Signs != 1 || got.LastExitAt != at(12).UnixMilli() || got.EndedAt != at(12).UnixMilli() {
		t.Errorf("after two exits: %+v", got)
	}
	*r.now = at(13)
	if err := r.svc.SetExempt(ctx, c, 2, true, goodReason, staff); err != nil {
		t.Fatal(err)
	}
	rows, _ = r.svc.ExamRows(ctx, c)
	for _, row := range rows {
		if row.UserID == 2 {
			got = row
		}
	}
	if !got.Exempt || got.State != "ended_early" {
		t.Errorf("exempt/state not shown: %+v", got)
	}
	// Moving past contest close transitions state to "finished".
	*r.now = c.Schedule.Close().Add(time.Minute)
	rows, _ = r.svc.ExamRows(ctx, c)
	for _, row := range rows {
		if row.UserID == 2 {
			got = row
		}
	}
	if got.State != "finished" {
		t.Errorf("finished student state = %q, want finished", got.State)
	}
	// Banning the student transitions state to "banned" (highest precedence).
	if _, err := r.svc.DB.ExecContext(ctx, `INSERT INTO bans (user_id, scope, contest_id, reason, at) VALUES (2, 'contest', ?, 'cheating reason text', ?)`, c.ID, at(13).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	rows, _ = r.svc.ExamRows(ctx, c)
	for _, row := range rows {
		if row.UserID == 2 {
			got = row
		}
	}
	if got.State != "banned" {
		t.Errorf("banned student state = %q, want banned", got.State)
	}
}

func TestCloneKeepsExamMode(t *testing.T) {
	r, c := examRig(t, 4, func(e *Edit) { e.Exam.ExamOnLimit = OnLimitRecord })
	ctx := context.Background()
	cloned, err := r.svc.Clone(ctx, c.ID, "", "Cloned Exam", at(100), at(200), staff)
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	if !cloned.Exam.ExamMode || cloned.Exam.ExamExitLimit != 4 || cloned.Exam.ExamOnLimit != OnLimitRecord {
		t.Errorf("cloned exam = %+v, want exam_mode=true limit=4 on_limit=record", cloned.Exam)
	}
}

func TestRecordExitReadsOnLimitInTransaction(t *testing.T) {
	r, c := examRig(t, 0, nil)
	ctx := context.Background()
	// Switch to record-only in DB while passing stale Contest struct with OnLimitEnd.
	if err := r.svc.SetOnLimit(ctx, c, OnLimitRecord, goodReason, staff); err != nil {
		t.Fatal(err)
	}
	if s := r.exit(t, c, "a", "w1", 0); s.Ended {
		t.Errorf("RecordExit ended attempt despite DB exam_on_limit=record: %+v", s)
	}
}

func TestLetBackKeepsExistingExtensionReason(t *testing.T) {
	r, c := examRig(t, 0, nil)
	ctx := context.Background()
	if err := r.svc.SetExtension(ctx, c.ID, 2, 15, "Approved accommodation", staff); err != nil {
		t.Fatal(err)
	}
	r.exit(t, c, "a", "w1", 0)
	*r.now = at(11)
	if err := r.svc.LetBack(ctx, c, 2, goodReason, 10, 1, staff); err != nil {
		t.Fatal(err)
	}
	var mins int
	var reason string
	if err := r.svc.DB.QueryRowContext(ctx, `SELECT minutes, reason FROM contest_extensions WHERE contest_id = ? AND user_id = 2`, c.ID).Scan(&mins, &reason); err != nil {
		t.Fatal(err)
	}
	if mins != 25 || reason != "Approved accommodation" {
		t.Errorf("extension = (%d, %q), want (25, 'Approved accommodation')", mins, reason)
	}
}

func TestLetBackExits(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name    string
		exits   int
		wantErr bool
	}{
		{"zero", 0, false},
		{"five", 5, false},
		{"negative", -1, true},
		{"over_twenty", 21, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, c := examRig(t, 0, nil)
			r.exit(t, c, "e1", "w1", 0)
			*r.now = at(12)
			err := r.svc.LetBack(ctx, c, 2, goodReason, 0, tc.exits, staff)
			if tc.wantErr {
				var fe FieldErrors
				if !errors.As(err, &fe) || fe["exits"] == "" {
					t.Fatalf("got err=%v, want FieldErrors on exits", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("LetBack(%d): %v", tc.exits, err)
			}
			rows, err := r.svc.ExamRows(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || rows[0].Allowed != tc.exits || rows[0].Exits != 0 {
				t.Errorf("row = %+v, want allowed=%d exits=0", rows, tc.exits)
			}
		})
	}
}

func TestSetAllowance(t *testing.T) {
	ctx := context.Background()
	t.Run("keeps_used_and_audits_previous", func(t *testing.T) {
		r, c := examRig(t, 2, nil)
		r.exit(t, c, "e1", "w1", 0)
		if err := r.svc.SetAllowance(ctx, c, 2, 3, goodReason, staff); err != nil {
			t.Fatal(err)
		}
		rows, err := r.svc.ExamRows(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].Allowed != 3 || rows[0].Exits != 1 {
			t.Errorf("row = %+v, want allowed=3 exits=1", rows)
		}
		var details string
		if err := r.svc.DB.QueryRow(`SELECT details FROM contest_audit WHERE contest_id = ? AND action = ?`, c.ID, AuditExamAllowance).Scan(&details); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(details, `"previous":2`) || !strings.Contains(details, `"exits":3`) {
			t.Errorf("audit details = %s", details)
		}
	})
	t.Run("below_used_refused", func(t *testing.T) {
		r, c := examRig(t, 3, nil)
		r.exit(t, c, "e1", "w1", 0)
		r.exit(t, c, "e2", "w1", 0)
		err := r.svc.SetAllowance(ctx, c, 2, 1, goodReason, staff)
		var fe FieldErrors
		if !errors.As(err, &fe) || fe["exits"] == "" {
			t.Fatalf("below used: got %v, want FieldErrors on exits", err)
		}
	})
	t.Run("above_20_refused", func(t *testing.T) {
		r, c := examRig(t, 3, nil)
		err := r.svc.SetAllowance(ctx, c, 2, 21, goodReason, staff)
		var fe FieldErrors
		if !errors.As(err, &fe) || fe["exits"] == "" {
			t.Fatalf("above 20: got %v, want FieldErrors on exits", err)
		}
	})
	t.Run("ended_refused", func(t *testing.T) {
		r, c := examRig(t, 0, nil)
		r.exit(t, c, "e1", "w1", 0)
		if err := r.svc.SetAllowance(ctx, c, 2, 3, goodReason, staff); !errors.Is(err, ErrAttemptEnded) {
			t.Fatalf("ended: got %v, want ErrAttemptEnded", err)
		}
	})
	t.Run("exempt_refused", func(t *testing.T) {
		r, c := examRig(t, 3, nil)
		if err := r.svc.SetExempt(ctx, c, 2, true, goodReason, staff); err != nil {
			t.Fatal(err)
		}
		if err := r.svc.SetAllowance(ctx, c, 2, 5, goodReason, staff); !errors.Is(err, ErrExempt) {
			t.Fatalf("exempt: got %v, want ErrExempt", err)
		}
	})
	t.Run("no_attempt_not_found", func(t *testing.T) {
		r, c := examRig(t, 3, nil)
		if err := r.svc.SetAllowance(ctx, c, 999, 5, goodReason, staff); !errors.Is(err, ErrNotFound) {
			t.Fatalf("no attempt: got %v, want ErrNotFound", err)
		}
	})
}
