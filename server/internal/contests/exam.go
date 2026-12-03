package contests

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// AuditExamEnded is {"user_id", "exits", "allowed"}: an attempt ended
// because the student passed the exit limit.
const AuditExamEnded = "exam_ended"

// ExitState is a student's exit count against their allowance.
type ExitState struct {
	Exits   int  `json:"exits"`
	Allowed int  `json:"allowed"`
	Ended   bool `json:"ended"`
}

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
	out.Allowed = c.Exam.ExamExitLimit
	if allowance.Valid {
		out.Allowed = int(allowance.Int64)
	}
	out.Ended = endedAt.Valid
	if st.Open && windowID != "" && windowID == curWindow {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO exam_exits (contest_id, user_id, client_id, window_id, at, client_at)
			VALUES (?, ?, ?, ?, ?, ?)`, c.ID, userID, clientID, windowID, now.UnixMilli(), clientAt); err != nil {
			return ExitState{}, err
		}
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM exam_exits WHERE contest_id = ? AND user_id = ? AND at > ?`,
		c.ID, userID, resetAt).Scan(&out.Exits); err != nil {
		return ExitState{}, err
	}
	if st.Open && out.Exits > out.Allowed && c.Exam.ExamOnLimit == OnLimitEnd && exempt == 0 && !out.Ended {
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
	}
	if err := tx.Commit(); err != nil {
		return ExitState{}, fmt.Errorf("record exit: %w", err)
	}
	if out.Ended {
		s.changed(c.ID)
	}
	return out, nil
}
