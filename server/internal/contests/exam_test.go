package contests

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// examRig starts student 2 in an exam contest whose current window is "w1".
func examRig(t *testing.T, limit int, mutate func(*Edit)) (*svcRig, *Contest) {
	t.Helper()
	r := newSvc(t)
	c := r.contest(t, func(e *Edit) {
		e.Exam = ExamOptions{ExamMode: true, ExamExitLimit: limit}
		if mutate != nil {
			mutate(e)
		}
	})
	*r.now = at(10)
	if err := r.svc.Start(context.Background(), c, 2, true); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.DB.Exec(`UPDATE contest_starts SET window_id = 'w1' WHERE contest_id = ? AND user_id = 2`, c.ID); err != nil {
		t.Fatal(err)
	}
	return r, c
}

func (r *svcRig) exit(t *testing.T, c *Contest, clientID, windowID string, clientAt int64) ExitState {
	t.Helper()
	s, err := r.svc.RecordExit(context.Background(), c, 2, clientID, windowID, clientAt)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestExitsEndAttemptAfterLimit(t *testing.T) {
	r, c := examRig(t, 3, nil)
	for i, id := range []string{"a", "b", "c"} {
		if got, want := r.exit(t, c, id, "w1", 0), (ExitState{i + 1, 3, false}); got != want {
			t.Fatalf("exit %d: %+v want %+v", i+1, got, want)
		}
	}
	if got, want := r.exit(t, c, "d", "w1", 0), (ExitState{4, 3, true}); got != want {
		t.Fatalf("fourth exit: %+v want %+v", got, want)
	}
	st, _ := r.svc.State(context.Background(), c, 2)
	if st.Open || !st.Over {
		t.Errorf("window still open after the early end: %+v", st)
	}
	var n int
	r.svc.DB.QueryRow(`SELECT count(*) FROM contest_audit WHERE contest_id = ? AND action = 'exam_ended'`, c.ID).Scan(&n)
	if n != 1 {
		t.Errorf("%d exam_ended audit rows", n)
	}
	if got := r.exit(t, c, "e", "w1", 0); !got.Ended || got.Exits != 4 {
		t.Errorf("exit after the end changed state: %+v", got)
	}
}

func TestLimitZeroFirstExitEnds(t *testing.T) {
	r, c := examRig(t, 0, nil)
	if got, want := r.exit(t, c, "a", "w1", 0), (ExitState{1, 0, true}); got != want {
		t.Fatalf("%+v want %+v", got, want)
	}
}

func TestExitsCountedOnceAcrossRetries(t *testing.T) {
	r, c := examRig(t, 3, nil)
	for i := 0; i < 5; i++ {
		if got := r.exit(t, c, "same", "w1", 0); got.Exits != 1 {
			t.Fatalf("retry %d: %+v", i, got)
		}
	}
}

func TestExitsNotRateLimited(t *testing.T) {
	r, c := examRig(t, 20, nil)
	var got ExitState
	for i := 0; i < 10; i++ {
		got = r.exit(t, c, string(rune('a'+i)), "w1", 0)
	}
	if got.Exits != 10 {
		t.Fatalf("%+v", got)
	}
}

func TestExitsAcrossProblemsCountTogether(t *testing.T) {
	// An exit belongs to the contest and the student, not to a problem.
	r, c := examRig(t, 3, nil)
	r.exit(t, c, "p1", "w1", 0)
	if got := r.exit(t, c, "p2", "w1", 0); got.Exits != 2 {
		t.Fatalf("%+v", got)
	}
}

func TestExitTimeIsServerTime(t *testing.T) {
	r, c := examRig(t, 3, nil)
	if _, err := r.svc.DB.Exec(`UPDATE contest_starts SET exits_reset_at = ? WHERE contest_id = ? AND user_id = 2`, at(5).UnixMilli(), c.ID); err != nil {
		t.Fatal(err)
	}
	if got := r.exit(t, c, "a", "w1", at(1).UnixMilli()); got.Exits != 1 {
		t.Fatalf("a back-dated client_at was not counted: %+v", got)
	}
}

func TestRecordOnlyNeverEnds(t *testing.T) {
	r, c := examRig(t, 1, func(e *Edit) { e.Exam.ExamOnLimit = OnLimitRecord })
	var got ExitState
	for _, id := range []string{"a", "b", "c"} {
		got = r.exit(t, c, id, "w1", 0)
	}
	if got.Exits != 3 || got.Ended {
		t.Fatalf("%+v", got)
	}
	if st, _ := r.svc.State(context.Background(), c, 2); !st.Open {
		t.Error("record only closed the window")
	}
}

func TestExemptNeverEnds(t *testing.T) {
	r, c := examRig(t, 1, nil)
	if _, err := r.svc.DB.Exec(`UPDATE contest_starts SET exempt = 1 WHERE contest_id = ? AND user_id = 2`, c.ID); err != nil {
		t.Fatal(err)
	}
	var got ExitState
	for _, id := range []string{"a", "b", "c"} {
		got = r.exit(t, c, id, "w1", 0)
	}
	if got.Exits != 3 || got.Ended {
		t.Fatalf("%+v", got)
	}
}

func TestOldWindowExitIgnored(t *testing.T) {
	r, c := examRig(t, 0, nil)
	if got := r.exit(t, c, "a", "old", 0); got.Exits != 0 || got.Ended {
		t.Fatalf("an old window's exit counted: %+v", got)
	}
	if got := r.exit(t, c, "b", "", 0); got.Exits != 0 || got.Ended {
		t.Fatalf("an empty window id counted: %+v", got)
	}
}

func TestExitIgnoredWhenNotExamOrNotOpen(t *testing.T) {
	r, c := examRig(t, 0, func(e *Edit) { e.Exam = ExamOptions{} })
	if got := r.exit(t, c, "a", "w1", 0); got.Exits != 0 || got.Ended {
		t.Fatalf("exam mode off: %+v", got)
	}
	r2, c2 := examRig(t, 3, nil)
	*r2.now = at(200) // past the end
	if got := r2.exit(t, c2, "a", "w1", 0); got.Exits != 0 {
		t.Fatalf("closed window: %+v", got)
	}
	if _, err := r2.svc.RecordExit(context.Background(), c2, 3, "a", "w1", 0); err != nil {
		t.Fatal(err)
	}
	var n int
	r2.svc.DB.QueryRow(`SELECT count(*) FROM exam_exits WHERE user_id = 3`).Scan(&n)
	if n != 0 {
		t.Errorf("a student who never started got %d rows", n)
	}
}

func (r *svcRig) sign(t *testing.T, c *Contest, kind, windowID string) {
	t.Helper()
	if err := r.svc.RecordSign(context.Background(), c, 2, kind, windowID); err != nil {
		t.Fatal(err)
	}
}

func (r *svcRig) signCount(c *Contest) (n int) {
	r.svc.DB.QueryRow(`SELECT count(*) FROM exam_signals WHERE contest_id = ? AND user_id = 2`, c.ID).Scan(&n)
	return n
}

func TestSignsNeverEnd(t *testing.T) {
	r, c := examRig(t, 0, nil)
	r.sign(t, c, "devtools_key", "w1")
	if r.signCount(c) != 1 {
		t.Fatalf("%d signs stored, want 1", r.signCount(c))
	}
	st, _ := r.svc.State(context.Background(), c, 2)
	if !st.Open {
		t.Errorf("a sign closed the window: %+v", st)
	}
	var ended *int64
	r.svc.DB.QueryRow(`SELECT ended_early_at FROM contest_starts WHERE contest_id = ? AND user_id = 2`, c.ID).Scan(&ended)
	if ended != nil {
		t.Errorf("a sign ended the attempt")
	}
}

func TestSignsLimited(t *testing.T) {
	r, c := examRig(t, 3, nil)
	for i := 0; i < 5; i++ {
		r.sign(t, c, "devtools_key", "w1")
	}
	if n := r.signCount(c); n != 1 {
		t.Fatalf("%d signs stored in one second, want 1", n)
	}
	*r.now = r.now.Add(1100 * time.Millisecond)
	r.sign(t, c, "devtools_key", "w1")
	if n := r.signCount(c); n != 2 {
		t.Fatalf("%d signs after a second, want 2", n)
	}
}

func (r *svcRig) claim(t *testing.T, c *Contest, userID int64, windowID string, takeOver bool) bool {
	t.Helper()
	ok, err := r.svc.ClaimWindow(context.Background(), c, userID, windowID, takeOver)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func (r *svcRig) currentWindow(c *Contest) (w string) {
	r.svc.DB.QueryRow(`SELECT window_id FROM contest_starts WHERE contest_id = ? AND user_id = 2`, c.ID).Scan(&w)
	return w
}

func TestFirstWindowBecomesCurrent(t *testing.T) {
	r, c := examRig(t, 3, nil)
	r.svc.DB.Exec(`UPDATE contest_starts SET window_id = '' WHERE contest_id = ? AND user_id = 2`, c.ID)
	if !r.claim(t, c, 2, "first", false) || r.currentWindow(c) != "first" {
		t.Fatalf("first window not current: %q", r.currentWindow(c))
	}
	if n := r.signCount(c); n != 0 {
		t.Errorf("%d signs for a first claim", n)
	}
}

func TestSecondWindowNeedsTakeOver(t *testing.T) {
	r, c := examRig(t, 3, nil)
	if r.claim(t, c, 2, "w2", false) || r.currentWindow(c) != "w1" {
		t.Fatalf("second window took over without asking: %q", r.currentWindow(c))
	}
	if !r.claim(t, c, 2, "w2", true) || r.currentWindow(c) != "w2" {
		t.Fatalf("take over failed: %q", r.currentWindow(c))
	}
	var kind string
	r.svc.DB.QueryRow(`SELECT kind FROM exam_signals WHERE contest_id = ? AND user_id = 2`, c.ID).Scan(&kind)
	if kind != "window_take_over" {
		t.Errorf("sign kind %q", kind)
	}
	var n int
	r.svc.DB.QueryRow(`SELECT count(*) FROM contest_audit WHERE contest_id = ? AND action = 'exam_window_taken'`, c.ID).Scan(&n)
	if n != 1 {
		t.Errorf("%d audit rows", n)
	}
}

func TestTakeOverRefusesOldWindow(t *testing.T) {
	r, c := examRig(t, 3, nil)
	r.claim(t, c, 2, "w2", true)
	if r.claim(t, c, 2, "w1", false) {
		t.Error("the old window is still current")
	}
	if got := r.exit(t, c, "x", "w1", 0); got.Exits != 0 {
		t.Errorf("an exit from the old window counted: %+v", got)
	}
	if got := r.exit(t, c, "y", "w2", 0); got.Exits != 1 {
		t.Errorf("an exit from the new window: %+v", got)
	}
}

func TestReloadKeepsWindow(t *testing.T) {
	r, c := examRig(t, 3, nil)
	for i := 0; i < 3; i++ {
		if !r.claim(t, c, 2, "w1", false) {
			t.Fatalf("claim %d: the same id lost its window", i)
		}
	}
	if r.currentWindow(c) != "w1" || r.signCount(c) != 0 {
		t.Errorf("window %q, %d signs", r.currentWindow(c), r.signCount(c))
	}
	if !r.claim(t, c, 2, "w1", true) || r.signCount(c) != 0 {
		t.Errorf("a take over by the current window wrote a sign")
	}
}

func TestClaimOnlyByOwnAttempt(t *testing.T) {
	r, c := examRig(t, 3, nil)
	if r.claim(t, c, 3, "w9", true) {
		t.Error("a student with no attempt took a window")
	}
	if r.currentWindow(c) != "w1" {
		t.Errorf("window changed to %q", r.currentWindow(c))
	}
}

// TestStaleWindowSignKeepsTheSlot: a sign from a window that is not current
// stores nothing and must not use up the student's one-a-second slot, or a
// script posting from a made-up window could hide real signs.
func TestStaleWindowSignKeepsTheSlot(t *testing.T) {
	r, c := examRig(t, 3, nil)
	r.sign(t, c, "devtools_key", "made-up")
	r.sign(t, c, "devtools_key", "w1")
	if n := r.signCount(c); n != 1 {
		t.Fatalf("%d signs stored, want the real one", n)
	}
}

// TestTakeOverSignOnlyFromTheServer: window_take_over is written by
// ClaimWindow; the page may only report devtools_key.
func TestTakeOverSignOnlyFromTheServer(t *testing.T) {
	r, c := examRig(t, 3, nil)
	r.sign(t, c, "window_take_over", "w1")
	if n := r.signCount(c); n != 0 {
		t.Fatalf("a page-sent window_take_over sign was stored (%d)", n)
	}
}

// TestExitRowsCapped: exits are not rate limited, but one attempt stores at
// most maxExitRows of them, so record-only mode cannot grow without bound.
func TestExitRowsCapped(t *testing.T) {
	r, c := examRig(t, 1, func(e *Edit) { e.Exam.ExamOnLimit = OnLimitRecord })
	var got ExitState
	for i := 0; i < maxExitRows+5; i++ {
		got = r.exit(t, c, fmt.Sprintf("c%d", i), "w1", 0)
	}
	var n int
	r.svc.DB.QueryRow(`SELECT count(*) FROM exam_exits WHERE contest_id = ? AND user_id = 2`, c.ID).Scan(&n)
	if n != maxExitRows || got.Exits != maxExitRows || got.Ended {
		t.Fatalf("rows %d, answer %+v, want %d rows", n, got, maxExitRows)
	}
}

// TestStaleWindowExitDoesNotEndAfterOnLimitSwitch: after exceeding the limit
// in record-only mode and switching to end mode, a stale exit from an old
// window must not end the attempt.
func TestStaleWindowExitDoesNotEndAfterOnLimitSwitch(t *testing.T) {
	r, c := examRig(t, 1, func(e *Edit) { e.Exam.ExamOnLimit = OnLimitRecord })
	r.exit(t, c, "c1", "w1", 0)
	r.exit(t, c, "c2", "w1", 0)
	if err := r.svc.SetOnLimit(context.Background(), c, OnLimitEnd, "Switching to end mode", owner); err != nil {
		t.Fatal(err)
	}
	c, err := r.svc.Get(context.Background(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := r.exit(t, c, "c3", "stale-window", 0)
	if got.Ended {
		t.Fatalf("stale window exit ended attempt after on_limit switch: %+v", got)
	}
}

// TestClaimWindowCapsTakeOverLogs: alternating takeovers cap stored
// window_take_over signals and audit rows at maxTakeOverLogs.
func TestClaimWindowCapsTakeOverLogs(t *testing.T) {
	r, c := examRig(t, 3, nil)
	ctx := context.Background()
	for i := 0; i < maxTakeOverLogs+10; i++ {
		win := "wA"
		if i%2 == 1 {
			win = "wB"
		}
		ok, err := r.svc.ClaimWindow(ctx, c, 2, win, true)
		if err != nil || !ok {
			t.Fatalf("takeover %d: ok=%v err=%v", i, ok, err)
		}
	}
	var sigs, audits int
	r.svc.DB.QueryRow(`SELECT count(*) FROM exam_signals WHERE contest_id = ? AND user_id = 2 AND kind = 'window_take_over'`, c.ID).Scan(&sigs)
	r.svc.DB.QueryRow(`SELECT count(*) FROM contest_audit WHERE contest_id = ? AND action = ?`, c.ID, AuditExamWindowTaken).Scan(&audits)
	if sigs != maxTakeOverLogs || audits != maxTakeOverLogs {
		t.Fatalf("sigs=%d audits=%d, want %d", sigs, audits, maxTakeOverLogs)
	}
}

func TestClaimWindowBannedAndOver(t *testing.T) {
	r, c := examRig(t, 1, nil)
	ctx := context.Background()

	// Real second window still returns (false, nil).
	if ok, err := r.svc.ClaimWindow(ctx, c, 2, "w2", false); ok || err != nil {
		t.Fatalf("second window = (%v, %v), want (false, nil)", ok, err)
	}

	// Ended attempt returns ErrContestOver.
	r.exit(t, c, "e1", "w1", 0)
	r.exit(t, c, "e2", "w1", 0)
	if ok, err := r.svc.ClaimWindow(ctx, c, 2, "w1", false); ok || !errors.Is(err, ErrContestOver) {
		t.Fatalf("ended attempt = (%v, %v), want (false, ErrContestOver)", ok, err)
	}

	// Banned student returns ErrBanned.
	if _, err := r.svc.DB.Exec(`INSERT INTO bans (user_id, scope, contest_id, reason, at) VALUES (2, 'contest', ?, 'cheating during exam', 0)`, c.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.svc.ClaimWindow(ctx, c, 2, "w1", false); ok || !errors.Is(err, ErrBanned) {
		t.Fatalf("banned student = (%v, %v), want (false, ErrBanned)", ok, err)
	}
}

func (r *svcRig) flag(t *testing.T, c *Contest, userID int64, in FlagInput) {
	t.Helper()
	if err := r.svc.RecordFlag(context.Background(), c, userID, in); err != nil {
		t.Fatal(err)
	}
}

func (r *svcRig) flagCount(c *Contest, userID int64) (n int) {
	r.svc.DB.QueryRow(`SELECT count(*) FROM exam_flags WHERE contest_id = ? AND user_id = ?`, c.ID, userID).Scan(&n)
	return n
}

func TestRecordFlagPolicies(t *testing.T) {
	cases := []struct {
		policy    string
		wantState string
		wantAuto  bool
	}{
		{FlagPolicyReview, "pending", false},
		{FlagPolicyApprove, "approved", true},
		{FlagPolicyDecline, "declined", true},
	}
	for _, tc := range cases {
		t.Run(tc.policy, func(t *testing.T) {
			r, c := examRig(t, 3, func(e *Edit) { e.FlagPolicy = tc.policy })
			r.flag(t, c, 2, FlagInput{
				Kind: "side_panel", ClientID: "f1", WindowID: "w1",
				PageW: 1600, PageH: 1080, ScreenW: 1920, ScreenH: 1080,
			})
			flags, total, err := r.svc.ExamFlags(context.Background(), c.ID)
			if err != nil || total != 1 || len(flags) != 1 {
				t.Fatalf("ExamFlags: err=%v total=%d len=%d", err, total, len(flags))
			}
			got := flags[0]
			if got.State != tc.wantState || got.Auto != tc.wantAuto || got.Reason != "" {
				t.Errorf("got state=%q auto=%v reason=%q, want state=%q auto=%v reason=''", got.State, got.Auto, got.Reason, tc.wantState, tc.wantAuto)
			}
			if tc.wantAuto && got.ReviewedAt == nil {
				t.Error("auto-triaged flag missing reviewed_at")
			}
			if !tc.wantAuto && got.ReviewedAt != nil {
				t.Error("pending flag has reviewed_at")
			}
			if got.ReviewedBy != nil {
				t.Errorf("newly inserted flag has reviewed_by=%v", *got.ReviewedBy)
			}
		})
	}
}

func TestRecordFlagIdempotentAndDoesNotClobberReview(t *testing.T) {
	r, c := examRig(t, 3, nil)
	in := FlagInput{
		Kind: "side_panel", ClientID: "same-id", WindowID: "w1",
		PageW: 1500, PageH: 1080, ScreenW: 1920, ScreenH: 1080,
	}
	r.flag(t, c, 2, in)
	flags, _, err := r.svc.ExamFlags(context.Background(), c.ID)
	if err != nil || len(flags) != 1 {
		t.Fatalf("initial flag: %v %+v", err, flags)
	}
	reviewed, err := r.svc.ReviewFlag(context.Background(), c, flags[0].ID, "approved", "Confirmed side panel visible on screen", staff)
	if err != nil || reviewed.State != "approved" {
		t.Fatalf("review: %v %+v", err, reviewed)
	}
	// Retry the exact same client_id inside 10 s: ignored, never clobbers review.
	r.flag(t, c, 2, in)
	flags, total, err := r.svc.ExamFlags(context.Background(), c.ID)
	if err != nil || total != 1 || len(flags) != 1 {
		t.Fatalf("after retry: err=%v total=%d len=%d", err, total, len(flags))
	}
	if flags[0].State != "approved" || flags[0].Reason != "Confirmed side panel visible on screen" {
		t.Errorf("retry clobbered review: %+v", flags[0])
	}
}

func TestRecordFlagWindowCapRateLimitAndValidation(t *testing.T) {
	r, c := examRig(t, 3, nil)
	ctx := context.Background()

	// Validation checks.
	if ValidFlagInput(FlagInput{Kind: "unknown", ClientID: "a", WindowID: "w1", PageW: 100, PageH: 100, ScreenW: 100, ScreenH: 100}) {
		t.Error("unknown kind passed validation")
	}
	if ValidFlagInput(FlagInput{Kind: "side_panel", ClientID: "", WindowID: "w1", PageW: 100, PageH: 100, ScreenW: 100, ScreenH: 100}) {
		t.Error("empty client_id passed validation")
	}
	if ValidFlagInput(FlagInput{Kind: "side_panel", ClientID: "a", WindowID: "w1", PageW: -1, PageH: 100, ScreenW: 100, ScreenH: 100}) {
		t.Error("negative width passed validation")
	}

	// Stale window_id stores nothing and does not burn the rate limit.
	r.flag(t, c, 2, FlagInput{Kind: "side_panel", ClientID: "stale", WindowID: "old", PageW: 1500, PageH: 1080, ScreenW: 1920, ScreenH: 1080})
	if r.flagCount(c, 2) != 0 {
		t.Fatalf("stale window stored a flag")
	}
	r.flag(t, c, 2, FlagInput{Kind: "side_panel", ClientID: "c1", WindowID: "w1", PageW: 1500, PageH: 1080, ScreenW: 1920, ScreenH: 1080})
	if r.flagCount(c, 2) != 1 {
		t.Fatalf("first valid flag not stored")
	}

	// Rate limit within 10 s skips a new client_id; retry of existing client_id is fine.
	*r.now = r.now.Add(5 * time.Second)
	r.flag(t, c, 2, FlagInput{Kind: "side_panel", ClientID: "c1", WindowID: "w1", PageW: 1500, PageH: 1080, ScreenW: 1920, ScreenH: 1080})
	r.flag(t, c, 2, FlagInput{Kind: "side_panel", ClientID: "c2-early", WindowID: "w1", PageW: 1500, PageH: 1080, ScreenW: 1920, ScreenH: 1080})
	if r.flagCount(c, 2) != 1 {
		t.Fatalf("rate limit failed: count=%d, want 1", r.flagCount(c, 2))
	}

	// Reconnect with a new window_id follows curWindow.
	if ok, err := r.svc.ClaimWindow(ctx, c, 2, "w2", true); err != nil || !ok {
		t.Fatalf("claim w2: %v %v", ok, err)
	}
	*r.now = r.now.Add(11 * time.Second)
	r.flag(t, c, 2, FlagInput{Kind: "side_panel", ClientID: "c-oldwin", WindowID: "w1", PageW: 1500, PageH: 1080, ScreenW: 1920, ScreenH: 1080})
	if r.flagCount(c, 2) != 1 {
		t.Fatalf("old window after takeover stored a flag")
	}

	// Fill up to MaxFlagRows (5), then verify 6th is capped.
	for i := 2; i <= MaxFlagRows+2; i++ {
		*r.now = r.now.Add(11 * time.Second)
		r.flag(t, c, 2, FlagInput{
			Kind: "side_panel", ClientID: fmt.Sprintf("c%d", i), WindowID: "w2",
			PageW: 1500, PageH: 1080, ScreenW: 1920, ScreenH: 1080,
		})
	}
	if n := r.flagCount(c, 2); n != MaxFlagRows {
		t.Fatalf("cap failed: got %d flags, want %d", n, MaxFlagRows)
	}
}

func TestRecordFlagIgnoredWhenExemptOffNonExamOrEnded(t *testing.T) {
	in := FlagInput{Kind: "side_panel", ClientID: "f1", WindowID: "w1", PageW: 1500, PageH: 1080, ScreenW: 1920, ScreenH: 1080}

	// Exempt student.
	r1, c1 := examRig(t, 3, nil)
	if _, err := r1.svc.DB.Exec(`UPDATE contest_starts SET exempt = 1 WHERE contest_id = ? AND user_id = 2`, c1.ID); err != nil {
		t.Fatal(err)
	}
	r1.flag(t, c1, 2, in)
	if r1.flagCount(c1, 2) != 0 {
		t.Error("exempt student stored a flag")
	}

	// panel_mode == off.
	r2, c2 := examRig(t, 3, func(e *Edit) { e.PanelMode = PanelModeOff })
	r2.flag(t, c2, 2, in)
	if r2.flagCount(c2, 2) != 0 {
		t.Error("panel_mode=off stored a flag")
	}

	// Non-exam contest.
	r3, c3 := examRig(t, 0, func(e *Edit) { e.Exam = ExamOptions{} })
	r3.flag(t, c3, 2, in)
	if r3.flagCount(c3, 2) != 0 {
		t.Error("non-exam contest stored a flag")
	}

	// Ended attempt (and unstarted student 3).
	r4, c4 := examRig(t, 0, nil)
	r4.exit(t, c4, "e1", "w1", 0)
	r4.flag(t, c4, 2, in)
	r4.flag(t, c4, 3, in)
	if r4.flagCount(c4, 2) != 0 || r4.flagCount(c4, 3) != 0 {
		t.Error("ended or unstarted student stored a flag")
	}
}

func TestFinishExamAndLetBack(t *testing.T) {
	r, c := examRig(t, 2, nil)
	ctx := context.Background()

	// Unstarted student cannot finish.
	if err := r.svc.FinishExam(ctx, c, 3); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unstarted FinishExam = %v, want ErrNotFound", err)
	}

	// Non-exam contest refuses FinishExam.
	rNoExam, cNoExam := examRig(t, 0, func(e *Edit) { e.Exam = ExamOptions{} })
	if err := rNoExam.svc.FinishExam(ctx, cNoExam, 2); !errors.Is(err, ErrNotExam) {
		t.Fatalf("non-exam FinishExam = %v, want ErrNotExam", err)
	}

	// Student 2 finishes their own exam.
	if err := r.svc.FinishExam(ctx, c, 2); err != nil {
		t.Fatalf("FinishExam: %v", err)
	}
	// Repeating FinishExam is idempotent and does not write a second audit row.
	if err := r.svc.FinishExam(ctx, c, 2); err != nil {
		t.Fatalf("repeat FinishExam: %v", err)
	}
	var audits int
	if err := r.svc.DB.QueryRow(`SELECT count(*) FROM contest_audit WHERE contest_id = ? AND action = ?`, c.ID, AuditExamFinished).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("exam_finished audit rows = %d, want 1", audits)
	}

	se, err := r.svc.StudentExamState(ctx, c, 2)
	if err != nil || se == nil || !se.Ended || !se.Finished {
		t.Fatalf("StudentExamState after finish = %+v, err=%v", se, err)
	}
	st, err := r.svc.StateAt(ctx, c, 2, *r.now)
	if err != nil || st.Open || !st.EndedEarly {
		t.Fatalf("StateAt after finish: open=%v endedEarly=%v err=%v", st.Open, st.EndedEarly, err)
	}
	exitInfo, err := r.svc.SEBExitInfoFor(ctx, c, 2)
	if err != nil || !exitInfo.Plain {
		t.Fatalf("SEBExitInfoFor after finish = %+v, err=%v", exitInfo, err)
	}

	// Staff ExamRows shows state "finished" (not "ended_early") while keeping Ended true for LetBack.
	rows, err := r.svc.ExamRows(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	var found *ExamRow
	for i := range rows {
		if rows[i].UserID == 2 {
			found = &rows[i]
		}
	}
	if found == nil || found.State != "finished" || !found.Ended {
		t.Fatalf("ExamRow after finish = %+v, want state=finished ended=true", found)
	}

	// Organiser lets the student back in: clears both ended_early_at and finished_at.
	owner := Actor{ID: 1, Email: "owner@college.edu", Role: "owner"}
	if err := r.svc.LetBack(ctx, c, 2, "Clicked finish by mistake", 0, 2, owner); err != nil {
		t.Fatalf("LetBack after finish: %v", err)
	}
	se, err = r.svc.StudentExamState(ctx, c, 2)
	if err != nil || se == nil || se.Ended || se.Finished {
		t.Fatalf("StudentExamState after LetBack = %+v, err=%v", se, err)
	}

	// Banned student cannot finish.
	if _, err := r.svc.DB.Exec(`INSERT INTO bans (user_id, scope, contest_id, reason, at) VALUES (2, 'contest', ?, 'rule breach', 0)`, c.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.FinishExam(ctx, c, 2); !errors.Is(err, ErrBanned) {
		t.Fatalf("banned FinishExam = %v, want ErrBanned", err)
	}
}
