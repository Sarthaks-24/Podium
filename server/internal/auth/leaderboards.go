package auth

import "context"

// SetLeaderboardsHidden saves whether the user stays off public
// leaderboards. Battles and contest points read the column; this is the
// only writer.
func (s *Service) SetLeaderboardsHidden(ctx context.Context, userID int64, hidden bool) error {
	v := 0
	if hidden {
		v = 1
	}
	res, err := s.DB.ExecContext(ctx, "UPDATE users SET leaderboards_hidden = ? WHERE id = ?", v, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("That account no longer exists.")
	}
	return nil
}
