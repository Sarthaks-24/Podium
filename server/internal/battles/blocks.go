package battles

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Sarthaks-24/podium/internal/auth"
)

// maxReason is the longest reason kept, in bytes.
const maxReason = 200

// OnBanned removes a person from every waiting battle room inside the ban
// transaction when the ban covers battles or the whole site (V225-48). Rooms
// already running are left alone.
func (s *Service) OnBanned(ctx context.Context, tx *sql.Tx, userID int64, scope string) error {
	if scope != auth.BanBattles && scope != auth.BanSite {
		return nil
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM battle_players WHERE user_id = ?
		AND room_id IN (SELECT id FROM battle_rooms WHERE state = 'waiting')`, userID)
	return err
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
