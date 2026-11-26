package battles

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/Sarthaks-24/podium/internal/auth"
)

// maxReason is the longest block reason kept, in bytes.
const maxReason = 200

// Blocked reports whether an admin has blocked the student from battles.
// Room create and join check it; a running battle is never stopped by it.
func (s *Service) Blocked(ctx context.Context, userID int64) (bool, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, "SELECT count(*) FROM battle_blocks WHERE user_id = ?", userID).Scan(&n)
	return n > 0, err
}

// studentEmail returns the email of the student, or ErrNoStudent.
func studentEmail(ctx context.Context, tx *sql.Tx, userID int64) (string, error) {
	var email string
	err := tx.QueryRowContext(ctx, "SELECT email FROM users WHERE id = ? AND role = 'student'", userID).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoStudent
	}
	return email, err
}

// Block stops a student from creating or joining battles and takes them out
// of every waiting room. Rooms already running are left alone. Only
// students can be blocked. The reason is kept in the block row, not in the
// site audit.
func (s *Service) Block(ctx context.Context, userID int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if len(reason) > maxReason {
		reason = strings.ToValidUTF8(reason[:maxReason], "")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	email, err := studentEmail(ctx, tx, userID)
	if err != nil {
		return err
	}
	var by any
	if a, ok := auth.ActorFrom(ctx); ok {
		by = a.ID
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO battle_blocks (user_id, reason, by_user, at) VALUES (?, ?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET reason = excluded.reason, by_user = excluded.by_user, at = excluded.at`,
		userID, reason, by, s.now().UnixMilli()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM battle_players WHERE user_id = ?
		AND room_id IN (SELECT id FROM battle_rooms WHERE state = 'waiting')`, userID); err != nil {
		return err
	}
	if err := auth.RecordSite(ctx, tx, s.now(), AuditBlocked, email, map[string]any{"user_id": userID}); err != nil {
		return err
	}
	return tx.Commit()
}

// Unblock lets a blocked student play again. Unblocking someone who is not
// blocked does nothing and writes no audit row.
func (s *Service) Unblock(ctx context.Context, userID int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	email, err := studentEmail(ctx, tx, userID)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM battle_blocks WHERE user_id = ?", userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	if err := auth.RecordSite(ctx, tx, s.now(), AuditUnblocked, email, map[string]any{"user_id": userID}); err != nil {
		return err
	}
	return tx.Commit()
}
