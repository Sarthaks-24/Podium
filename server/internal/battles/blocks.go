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
// transaction when the ban covers battles or the whole site (V225-48, V226-11),
// and closes any waiting room they host so other players are not stranded.
// Rooms already running are left alone. The returned function pushes lobby
// updates once the ban transaction commits.
func (s *Service) OnBanned(ctx context.Context, tx *sql.Tx, userID int64, scope string) (func(), error) {
	if scope != auth.BanBattles && scope != auth.BanSite {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT r.id FROM battle_rooms r
		LEFT JOIN battle_players p ON p.room_id = r.id AND p.user_id = ?
		WHERE r.state = 'waiting' AND (p.user_id IS NOT NULL OR r.host_id = ?)`, userID, userID)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM battle_players WHERE user_id = ?
		AND room_id IN (SELECT id FROM battle_rooms WHERE state = 'waiting')`, userID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE battle_rooms SET state = 'closed', ended_at = ?, ended_by = 'admin'
		WHERE host_id = ? AND state = 'waiting'`, s.now().UnixMilli(), userID); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return func() {
		for _, id := range ids {
			s.Touch(id)
		}
	}, nil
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
