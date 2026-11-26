package points

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// SweepEvery is the wait between two sweep runs.
const SweepEvery = 5 * time.Minute

// gradedContest is one graded contest as the sweep first sees it, from a
// cheap query with no board.
type gradedContest struct {
	id         int64
	startsAt   time.Time
	finalAt    time.Time
	held       bool // results are held until an organiser reveals
	revealed   bool
	hasFinal   bool
	finalNow   bool
	inProgress bool
}

func (s *Service) budget() time.Duration {
	if s.Budget > 0 {
		return s.Budget
	}
	return DefaultBudget
}

// Run is one pass of the sweep for the scheduler: it logs what goes wrong
// and returns.
func (s *Service) Run(ctx context.Context) {
	if err := s.Sweep(ctx); err != nil && ctx.Err() == nil {
		s.logger().Warn("points sweep failed", "err", err)
	}
}

// Sweep is one run of the points sweep, which does nothing while points are
// switched off.
//
// First it checks every published graded contest for finality, cheaply and
// without a board: the first time one is over for everyone (and revealed,
// when results are held) it gets a row in contest_points_finals, and from
// then on it is final for good, even if an extension later moves its end.
//
// Then it computes awards for the contests that have a finals row and whose
// board version or finality differs from what this process last computed.
// The process remembers nothing across a restart, so every graded contest
// is visited once after a start. While a contest is in progress at most one
// contest is computed per run, so the sweep stays out of its way; otherwise
// it computes until the time budget is used and the next run resumes with the
// rest.
func (s *Service) Sweep(ctx context.Context) error {
	on, err := s.On(ctx)
	if err != nil || !on {
		return err
	}
	list, err := s.gradedContests(ctx)
	if err != nil {
		return err
	}
	inProgress := false
	for i := range list {
		inProgress = inProgress || list[i].inProgress
		if !list[i].hasFinal && list[i].finalNow {
			if _, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO contest_points_finals (contest_id, final_at) VALUES (?, ?)`,
				list[i].id, list[i].finalAt.UnixMilli()); err != nil {
				return fmt.Errorf("record that contest %d is final: %w", list[i].id, err)
			}
			list[i].hasFinal = true
		}
	}
	start := s.now()
	done := 0
	for _, c := range list {
		if !c.hasFinal || ctx.Err() != nil {
			continue
		}
		key := seenKey{version: s.Contests.Version(c.id), final: c.finalNow}
		s.mu.Lock()
		seen, known := s.seen[c.id]
		s.mu.Unlock()
		if known && seen == key {
			continue
		}
		if inProgress && done >= 1 {
			break
		}
		if !inProgress && done >= 1 && s.now().Sub(start) >= s.budget() {
			break
		}
		done++
		if err := s.compute(ctx, c.id); err != nil {
			if ctx.Err() == nil {
				s.logger().Warn("points: contest not computed", "contest_id", c.id, "err", err)
			}
			continue
		}
		s.mu.Lock()
		if s.seen == nil {
			s.seen = map[int64]seenKey{}
		}
		s.seen[c.id] = key
		s.mu.Unlock()
	}
	if done > 0 {
		// One line per run that did work: the server log then shows the one-per-run rule holding during an exam.
		s.logger().Info("points sweep", "computed", done, "contest_in_progress", inProgress, "took_ms", s.now().Sub(start).Milliseconds())
	}
	return nil
}

// gradedContests lists the published, unarchived graded contests, oldest id
// first, with what the finality check needs.
func (s *Service) gradedContests(ctx context.Context) ([]gradedContest, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT c.id, c.starts_at, f.final_at, c.hold_reveal, c.revealed_at IS NOT NULL,
		EXISTS (SELECT 1 FROM contest_points_finals p WHERE p.contest_id = c.id)
		FROM contests c JOIN contest_final f ON f.contest_id = c.id
		WHERE c.graded = 1 AND c.published = 1 AND c.archived = 0 ORDER BY c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := s.now()
	var out []gradedContest
	for rows.Next() {
		var c gradedContest
		var starts, final int64
		if err := rows.Scan(&c.id, &starts, &final, &c.held, &c.revealed, &c.hasFinal); err != nil {
			return nil, err
		}
		c.startsAt, c.finalAt = time.UnixMilli(starts), time.UnixMilli(final)
		c.finalNow = !now.Before(c.finalAt) && (!c.held || c.revealed)
		c.inProgress = !now.Before(c.startsAt) && now.Before(c.finalAt)
		out = append(out, c)
	}
	return out, rows.Err()
}

// compute reads one final contest and writes its awards in one transaction:
// exclusions mark awards removed, a reversal clears the mark, and each
// student's new award replaces the stored one as a whole only when its points
// are higher. Nothing else is ever removed or lowered, so an empty or
// smaller field, a rejudge or an extension changes nothing stored.
func (s *Service) compute(ctx context.Context, id int64) error {
	res, err := s.Contests.GradedResult(ctx, id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.computed++
	s.mu.Unlock()
	if !res.Graded {
		return nil
	}
	excluded, err := json.Marshal(append([]int64{}, res.Excluded...))
	if err != nil {
		return err
	}
	now := s.now().UnixMilli()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE contest_points_awards SET removed_at = ?, removed_reason = 'integrity'
		WHERE contest_id = ? AND removed_at IS NULL AND user_id IN (SELECT value FROM json_each(?))`, now, id, string(excluded)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE contest_points_awards SET removed_at = NULL, removed_reason = NULL
		WHERE contest_id = ? AND removed_at IS NOT NULL AND user_id NOT IN (SELECT value FROM json_each(?))`, id, string(excluded)); err != nil {
		return err
	}
	for _, a := range Award(res.Field) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO contest_points_awards (contest_id, user_id, place, field, points, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (contest_id, user_id) DO UPDATE SET place = excluded.place, field = excluded.field,
				points = excluded.points, updated_at = excluded.updated_at
			WHERE excluded.points > contest_points_awards.points`, id, a.UserID, a.Place, a.Field, a.Points, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}
