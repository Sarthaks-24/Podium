package contests

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// AuditExamEnded is {"user_id", "exits", "allowed"}: an attempt ended
// because the student passed the exit limit.
const AuditExamEnded = "exam_ended"

// AuditExamFinished is {"user_id"}: the student voluntarily finished the exam.
const AuditExamFinished = "exam_finished"

// ExitState is a student's exit count against their allowance.
type ExitState struct {
	Exits   int  `json:"exits"`
	Allowed int  `json:"allowed"`
	Ended   bool `json:"ended"`
}

// StudentExam is the per-student exam status returned with GET /api/contests/{slug}
// so reloads preserve exits left, early end, voluntary finish, and full-screen exemption.
type StudentExam struct {
	Exits    int  `json:"exits"`
	Allowed  int  `json:"allowed"`
	Ended    bool `json:"ended"`
	Finished bool `json:"finished,omitempty"`
	Exempt   bool `json:"exempt"`
}

// StudentExamState returns the student's current exam status for an exam-mode
// contest, or nil if exam mode is off or the student has not started.
func (s *Service) StudentExamState(ctx context.Context, c *Contest, userID int64) (*StudentExam, error) {
	if !c.Exam.ExamMode {
		return nil, nil
	}
	var resetAt int64
	var allowance sql.NullInt64
	var exempt int
	var endedAt, finishedAt sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT exits_reset_at, exit_allowance, exempt, ended_early_at, finished_at
		FROM contest_starts WHERE contest_id = ? AND user_id = ?`, c.ID, userID).
		Scan(&resetAt, &allowance, &exempt, &endedAt, &finishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var exits int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM exam_exits WHERE contest_id = ? AND user_id = ? AND at > ?`,
		c.ID, userID, resetAt).Scan(&exits); err != nil {
		return nil, err
	}
	allowed := c.Exam.ExamExitLimit
	if allowance.Valid {
		allowed = int(allowance.Int64)
	}
	return &StudentExam{Exits: exits, Allowed: allowed, Ended: endedAt.Valid, Finished: finishedAt.Valid, Exempt: exempt != 0}, nil
}

// FinishExam permanently ends the student's own exam attempt so they can stop
// early and unlock plain Safe Exam Browser exit. Staff can still undo it via
// LetBack if the student clicked by mistake.
func (s *Service) FinishExam(ctx context.Context, c *Contest, userID int64) error {
	if !c.Exam.ExamMode {
		return ErrNotExam
	}
	now := s.now()
	st, err := s.StateAt(ctx, c, userID, now)
	if err != nil {
		return err
	}
	if st.Ban != nil {
		return ErrBanned
	}
	nowMS := now.UnixMilli()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var endedAt sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT ended_early_at FROM contest_starts WHERE contest_id = ? AND user_id = ?`, c.ID, userID).Scan(&endedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if endedAt.Valid || !now.Before(st.Window.Ends) {
		return nil
	}
	res, err := tx.ExecContext(ctx, `UPDATE contest_starts SET ended_early_at = ?, finished_at = ?
		WHERE contest_id = ? AND user_id = ? AND ended_early_at IS NULL`, nowMS, nowMS, c.ID, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	var email, role string
	if err := tx.QueryRowContext(ctx, `SELECT email, role FROM users WHERE id = ?`, userID).Scan(&email, &role); err != nil {
		return err
	}
	if err := recordAt(ctx, tx, c.ID, Actor{ID: userID, Email: email, Role: role}, AuditExamFinished,
		map[string]any{"user_id": userID}, nowMS); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish exam: %w", err)
	}
	s.changed(c.ID)
	return nil
}

// maxExitRows bounds the exits stored for one attempt. Exits are not rate
// limited, so without it a record-only attempt could grow without end.
const maxExitRows = 500

// RecordExit counts one full-screen exit for a student in an exam contest.
// The count is kept by client id, so a retry changes nothing; the time is
// the server's, never the client's. An exit is ignored when exam mode is
// off, the attempt is not open, or windowID is not the student's current
// window. Past the allowance the attempt ends in the same transaction,
// unless the contest only records or the student is exempt.
func (s *Service) RecordExit(ctx context.Context, c *Contest, userID int64, clientID, windowID string, clientAt int64) (ExitState, error) {
	var out ExitState
	if !c.Exam.ExamMode || clientID == "" {
		return out, nil
	}
	now := s.now()
	st, err := s.StateAt(ctx, c, userID, now)
	if err != nil {
		return out, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var examMode int
	var exitLimit int
	var onLimit string
	if err := tx.QueryRowContext(ctx, `SELECT exam_mode, exam_exit_limit, exam_on_limit FROM contests WHERE id = ?`, c.ID).
		Scan(&examMode, &exitLimit, &onLimit); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return out, nil
		}
		return out, err
	}
	if examMode == 0 {
		return out, nil
	}
	var resetAt int64
	var allowance sql.NullInt64
	var exempt int
	var curWindow string
	var endedAt sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT exits_reset_at, exit_allowance, exempt, window_id, ended_early_at
		FROM contest_starts WHERE contest_id = ? AND user_id = ?`, c.ID, userID).
		Scan(&resetAt, &allowance, &exempt, &curWindow, &endedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Allowed = exitLimit
	if allowance.Valid {
		out.Allowed = int(allowance.Int64)
	}
	out.Ended = endedAt.Valid
	open := st.Open && !out.Ended
	var stored int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM exam_exits WHERE contest_id = ? AND user_id = ? AND at > ?`,
		c.ID, userID, resetAt).Scan(&stored); err != nil {
		return ExitState{}, err
	}
	if open && windowID != "" && windowID == curWindow && stored < maxExitRows {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO exam_exits (contest_id, user_id, client_id, window_id, at, client_at)
			VALUES (?, ?, ?, ?, ?, ?)`, c.ID, userID, clientID, windowID, now.UnixMilli(), clientAt); err != nil {
			return ExitState{}, err
		}
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM exam_exits WHERE contest_id = ? AND user_id = ? AND at > ?`,
		c.ID, userID, resetAt).Scan(&out.Exits); err != nil {
		return ExitState{}, err
	}
	justEnded := false
	if open && windowID != "" && windowID == curWindow && out.Exits > out.Allowed && onLimit == OnLimitEnd && exempt == 0 && !out.Ended {
		if _, err := tx.ExecContext(ctx, `UPDATE contest_starts SET ended_early_at = ? WHERE contest_id = ? AND user_id = ? AND ended_early_at IS NULL`,
			now.UnixMilli(), c.ID, userID); err != nil {
			return ExitState{}, err
		}
		var email, role string
		if err := tx.QueryRowContext(ctx, `SELECT email, role FROM users WHERE id = ?`, userID).Scan(&email, &role); err != nil {
			return ExitState{}, err
		}
		if err := recordAt(ctx, tx, c.ID, Actor{ID: userID, Email: email, Role: role}, AuditExamEnded,
			map[string]any{"user_id": userID, "exits": out.Exits, "allowed": out.Allowed}, now.UnixMilli()); err != nil {
			return ExitState{}, err
		}
		out.Ended = true
		justEnded = true
	}
	if err := tx.Commit(); err != nil {
		return ExitState{}, fmt.Errorf("record exit: %w", err)
	}
	if justEnded {
		s.changed(c.ID)
	}
	return out, nil
}

// RecordSign stores one sign (a blocked dev tools key, a window take over)
// for a student in an exam contest. A student's signs are kept at most one a
// second, counted in memory, and never end an attempt. A sign from another
// window than the current one, or outside an open attempt, is dropped.
func (s *Service) RecordSign(ctx context.Context, c *Contest, userID int64, kind, windowID string) error {
	// window_take_over is written only by ClaimWindow.
	if !c.Exam.ExamMode || kind != "devtools_key" {
		return nil
	}
	now := s.now()
	st, err := s.StateAt(ctx, c, userID, now)
	if err != nil || !st.Open {
		return err
	}
	// Check the window before taking the one-a-second slot, so signs from a
	// stale or made-up window cannot hide real ones.
	var cur string
	if err := s.DB.QueryRowContext(ctx, `SELECT window_id FROM contest_starts WHERE contest_id = ? AND user_id = ?`, c.ID, userID).Scan(&cur); err != nil {
		return err
	}
	if cur == "" || cur != windowID {
		return nil
	}
	key := [2]int64{c.ID, userID}
	s.signMu.Lock()
	if last, ok := s.lastSign[key]; ok && now.Sub(last) < time.Second {
		s.signMu.Unlock()
		return nil
	}
	if s.lastSign == nil {
		s.lastSign = map[[2]int64]time.Time{}
	} else if len(s.lastSign) > 1024 {
		for k, t := range s.lastSign {
			if now.Sub(t) >= time.Minute {
				delete(s.lastSign, k)
			}
		}
	}
	s.lastSign[key] = now
	s.signMu.Unlock()
	_, err = s.DB.ExecContext(ctx, `INSERT INTO exam_signals (contest_id, user_id, kind, window_id, at)
		SELECT ?, ?, ?, ?, ? FROM contest_starts WHERE contest_id = ? AND user_id = ? AND window_id = ?`,
		c.ID, userID, kind, windowID, now.UnixMilli(), c.ID, userID, windowID)
	return err
}

// AuditExamWindowTaken is {"user_id"}: a student moved the exam to a new
// window.
const AuditExamWindowTaken = "exam_window_taken"

// maxTakeOverLogs bounds how many window_take_over signals and audit rows one
// attempt can record so alternating takeovers cannot flood append-only tables.
const maxTakeOverLogs = 50

// ClaimWindow makes windowID the student's current exam window and reports
// whether it is. The first claim, or a claim by the current window, succeeds
// and changes nothing. Another window succeeds only with takeOver, which
// stores a window_take_over sign and an audit row in the same transaction.
// Only the attempt's own student has a row to change, and a database error
// fails closed.
func (s *Service) ClaimWindow(ctx context.Context, c *Contest, userID int64, windowID string, takeOver bool) (bool, error) {
	if !c.Exam.ExamMode || windowID == "" {
		return false, nil
	}
	now := s.now()
	st, err := s.StateAt(ctx, c, userID, now)
	if err != nil {
		return false, err
	}
	if !st.Open {
		if st.Ban != nil {
			return false, ErrBanned
		}
		if st.Over {
			return false, ErrContestOver
		}
		return false, nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var cur string
	err = tx.QueryRowContext(ctx, `SELECT window_id FROM contest_starts WHERE contest_id = ? AND user_id = ?`, c.ID, userID).Scan(&cur)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if cur == windowID {
		return true, nil
	}
	if cur != "" && !takeOver {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE contest_starts SET window_id = ? WHERE contest_id = ? AND user_id = ?`, windowID, c.ID, userID); err != nil {
		return false, err
	}
	if cur != "" {
		var taken int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM exam_signals WHERE contest_id = ? AND user_id = ? AND kind = 'window_take_over'`,
			c.ID, userID).Scan(&taken); err != nil {
			return false, err
		}
		if taken < maxTakeOverLogs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO exam_signals (contest_id, user_id, kind, window_id, at) VALUES (?, ?, 'window_take_over', ?, ?)`,
				c.ID, userID, windowID, now.UnixMilli()); err != nil {
				return false, err
			}
			var email, role string
			if err := tx.QueryRowContext(ctx, `SELECT email, role FROM users WHERE id = ?`, userID).Scan(&email, &role); err != nil {
				return false, err
			}
			if err := recordAt(ctx, tx, c.ID, Actor{ID: userID, Email: email, Role: role}, AuditExamWindowTaken,
				map[string]any{"user_id": userID}, now.UnixMilli()); err != nil {
				return false, err
			}
		}
	}
	return true, tx.Commit()
}

// flagKinds is the allow-list of suspicious flag kinds validated in Go so new
// kinds never need a table-rebuilding SQLite migration (V227-70).
var flagKinds = map[string]bool{
	"side_panel": true,
}

// MaxFlagRows bounds the suspicious flags stored per (contest, user) (V227-79).
const MaxFlagRows = 5

const (
	flagRateLimitMS = 10_000
	flagDimMax      = 100_000
)

// FlagInput is one suspicious event posted by a student's exam page.
type FlagInput struct {
	Kind     string
	ClientID string
	WindowID string
	PageW    int
	PageH    int
	ScreenW  int
	ScreenH  int
	ClientAt *int64
}

// ValidFlagInput reports whether f carries a known kind, bounded ids, and
// non-negative dimensions up to 100,000 px (V227-83).
func ValidFlagInput(f FlagInput) bool {
	if !flagKinds[f.Kind] {
		return false
	}
	if len(f.ClientID) == 0 || len(f.ClientID) > 64 || len(f.WindowID) == 0 || len(f.WindowID) > 64 {
		return false
	}
	return f.PageW >= 0 && f.PageW <= flagDimMax &&
		f.PageH >= 0 && f.PageH <= flagDimMax &&
		f.ScreenW >= 0 && f.ScreenW <= flagDimMax &&
		f.ScreenH >= 0 && f.ScreenH <= flagDimMax
}

// RecordFlag stores one suspicious flag inside one immediate transaction.
// Not exam mode, panel_mode off, exempt (Q24 default), closed or ended
// attempt, stale window_id, duplicate client_id, per-(contest, user) cap of
// MaxFlagRows, and the 10 s rate limit all return nil without inserting (204).
func (s *Service) RecordFlag(ctx context.Context, c *Contest, userID int64, f FlagInput) error {
	if !c.Exam.ExamMode || !ValidFlagInput(f) {
		return nil
	}
	now := s.now()
	nowMS := now.UnixMilli()
	st, err := s.StateAt(ctx, c, userID, now)
	if err != nil {
		return err
	}
	if !st.Open {
		return nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var examMode int
	var policy, panelMode string
	if err := tx.QueryRowContext(ctx, `SELECT exam_mode, flag_policy, panel_mode FROM contests WHERE id = ?`, c.ID).
		Scan(&examMode, &policy, &panelMode); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if examMode == 0 || panelMode == PanelModeOff {
		return nil
	}

	var exempt int
	var endedAt sql.NullInt64
	var curWindow string
	err = tx.QueryRowContext(ctx, `SELECT exempt, ended_early_at, window_id FROM contest_starts WHERE contest_id = ? AND user_id = ?`,
		c.ID, userID).Scan(&exempt, &endedAt, &curWindow)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if exempt != 0 || endedAt.Valid || curWindow == "" || curWindow != f.WindowID {
		return nil
	}

	// Idempotent retry: an existing client_id succeeds without clobbering or
	// being blocked by the cap or 10 s rate limit (V227-83).
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM exam_flags WHERE contest_id = ? AND user_id = ? AND client_id = ?)`,
		c.ID, userID, f.ClientID).Scan(&exists); err != nil {
		return err
	}
	if exists != 0 {
		return nil
	}

	var count int
	var lastAt int64
	if err := tx.QueryRowContext(ctx, `SELECT count(*), coalesce(max(at), 0) FROM exam_flags WHERE contest_id = ? AND user_id = ?`,
		c.ID, userID).Scan(&count, &lastAt); err != nil {
		return err
	}
	if count >= MaxFlagRows {
		return nil
	}
	if count > 0 && nowMS-lastAt < flagRateLimitMS {
		return nil
	}

	state := "pending"
	auto := 0
	var reviewedAt any
	switch policy {
	case FlagPolicyApprove:
		state, auto, reviewedAt = "approved", 1, nowMS
	case FlagPolicyDecline:
		state, auto, reviewedAt = "declined", 1, nowMS
	}

	var clientAt any
	if f.ClientAt != nil {
		clientAt = *f.ClientAt
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO exam_flags
		(contest_id, user_id, client_id, window_id, kind, page_w, page_h, screen_w, screen_h, at, client_at, state, auto, reviewed_at, reason)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '')`,
		c.ID, userID, f.ClientID, f.WindowID, f.Kind, f.PageW, f.PageH, f.ScreenW, f.ScreenH, nowMS, clientAt, state, auto, reviewedAt); err != nil {
		return fmt.Errorf("record flag: %w", err)
	}
	return tx.Commit()
}
