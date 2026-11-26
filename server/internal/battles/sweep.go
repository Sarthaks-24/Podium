package battles

import (
	"context"
	"time"
)

// Sweep is the battle sweep, run every 10 seconds by wire.go. Each step is
// a conditional write on state, so a room the host or an admin ended a
// moment ago is left alone. In order: rooms past ends_at end by the timer;
// rooms where every player is finished end as all_finished; waiting rooms
// older than 30 minutes close, which frees their code; then finalise.
func (s *Service) Sweep(ctx context.Context) error {
	now := s.now()
	ms := now.UnixMilli()
	// A timer end is stamped with ends_at, the moment the battle was due.
	if _, err := s.DB.ExecContext(ctx, `UPDATE battle_rooms SET state = 'ended', ended_by = 'timer', ended_at = ends_at
		WHERE state = 'running' AND ends_at <= ?`, ms); err != nil {
		return err
	}
	// Finished: gave up, or (not left and) solved every problem. A player
	// who left without giving up is not finished. A room with no players
	// never ends this way.
	if _, err := s.DB.ExecContext(ctx, `UPDATE battle_rooms SET state = 'ended', ended_by = 'all_finished', ended_at = ?
		WHERE state = 'running'
		AND EXISTS (SELECT 1 FROM battle_players p WHERE p.room_id = battle_rooms.id)
		AND NOT EXISTS (SELECT 1 FROM battle_players p WHERE p.room_id = battle_rooms.id AND p.gave_up_at IS NULL AND (
			p.left_at IS NOT NULL OR
			(SELECT count(DISTINCT s.position) FROM battle_submissions s
			  WHERE s.room_id = p.room_id AND s.user_id = p.user_id AND s.kind = 'submit' AND s.solved = 1)
			< (SELECT count(*) FROM battle_problems bp WHERE bp.room_id = p.room_id)))`, ms); err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE battle_rooms SET state = 'closed', ended_at = ?
		WHERE state = 'waiting' AND created_at <= ?`, ms, now.Add(-waitingTTL).UnixMilli()); err != nil {
		return err
	}
	return s.finalise(ctx, now)
}

// finalise is where stage G scores ended rooms and rates them. Nothing
// happens here yet: an ended room stays unfinalised.
func (s *Service) finalise(context.Context, time.Time) error { return nil }
