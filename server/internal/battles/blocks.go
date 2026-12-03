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
// transaction when the ban covers battles or the whole site (V225-48), and
// closes any waiting room they host so other players are not stranded. Rooms
// already running are left alone.
func (s *Service) OnBanned(ctx context.Context, tx *sql.Tx, userID int64, scope string) error {
	if scope != auth.BanBattles && scope != auth.BanSite {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM battle_players WHERE user_id = ?
		AND room_id IN (SELECT id FROM battle_rooms WHERE state = 'waiting')`, userID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE battle_rooms SET state = 'closed', ended_at = ?, ended_by = 'admin'
		WHERE host_id = ? AND state = 'waiting'`, s.now().UnixMilli(), userID)
	return err
}

// accountEmail returns the email of the account, or ErrNoStudent when no row
// exists. Every role may play battles and hold a rating (V225-9).
func accountEmail(ctx context.Context, tx *sql.Tx, userID int64) (string, error) {
	var email string
	err := tx.QueryRowContext(ctx, "SELECT email FROM users WHERE id = ?", userID).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoStudent
	}
	return email, err
}
