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
	open := s.openRooms(ctx)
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
	s.touchClosed(ctx, open)
	if err := s.failStale(ctx, now); err != nil {
		return err
	}
	if err := s.purgeDaily(ctx, now); err != nil {
		return err
	}
	return s.finalise(ctx, now)
}

// failStale turns a Submit (or Run) still unjudged 30 minutes after its
// battle ended into a judge error, so scoring never waits on a lost job.
// The job may still finish later: its Finish writes only while the verdict
// is null, so it then changes nothing.
func (s *Service) failStale(ctx context.Context, now time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE battle_submissions SET verdict = ?, judged_at = ?
		WHERE verdict IS NULL AND room_id IN (SELECT id FROM battle_rooms WHERE state = 'ended' AND ended_at <= ?)`,
		VerdictJudgeError, now.UnixMilli(), now.Add(-judgeErrorAfter).UnixMilli())
	return err
}

// Retention of player code: submitted source, drafts and the payloads of
// battle jobs are emptied this long after a room ended.
const (
	codeKept   = 30 * 24 * time.Hour
	purgeEvery = 24 * time.Hour
	purgeBatch = 500
)

// purgeDaily empties the source of battle submissions and the drafts of
// rooms that ended more than 30 days ago, and the payloads and outputs of
// their battle jobs, in batches of 500. Verdicts and rows stay.
func (s *Service) purgeDaily(ctx context.Context, now time.Time) error {
	if !s.purged.IsZero() && now.Sub(s.purged) < purgeEvery {
		return nil
	}
	cut := now.Add(-codeKept)
	ended := `room_id IN (SELECT id FROM battle_rooms WHERE ended_at IS NOT NULL AND ended_at <= ?)`
	for _, q := range []string{
		`UPDATE battle_submissions SET source = '' WHERE id IN (SELECT id FROM battle_submissions WHERE source <> '' AND ` + ended + ` LIMIT ?)`,
		`DELETE FROM battle_drafts WHERE rowid IN (SELECT rowid FROM battle_drafts WHERE ` + ended + ` LIMIT ?)`,
	} {
		for {
			res, err := s.DB.ExecContext(ctx, q, cut.UnixMilli(), purgeBatch)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n < purgeBatch {
				break
			}
		}
	}
	if s.Jobs != nil {
		for _, h := range []string{HandlerSubmit, HandlerRun} {
			for {
				n, err := s.Jobs.ClearPayloads(ctx, h, cut, purgeBatch)
				if err != nil {
					return err
				}
				if n < purgeBatch {
					break
				}
			}
		}
	}
	s.purged = now
	return nil
}

// openRooms lists the open rooms, so the sweep can tell which ones it
// closed. Without a hub there is nothing to tell.
func (s *Service) openRooms(ctx context.Context) []int64 {
	if s.Hub == nil {
		return nil
	}
	var ids []int64
	rows, err := s.DB.QueryContext(ctx, "SELECT id FROM battle_rooms WHERE state IN ('waiting', 'running')")
	if err != nil {
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	if rows.Err() != nil {
		return nil
	}
	return ids
}

// touchClosed sends the final snapshot of every room in open that is no
// longer open.
func (s *Service) touchClosed(ctx context.Context, open []int64) {
	for _, id := range open {
		var state string
		if err := s.DB.QueryRowContext(ctx, "SELECT state FROM battle_rooms WHERE id = ?", id).Scan(&state); err == nil && state != "waiting" && state != "running" {
			s.Touch(id)
		}
	}
}
