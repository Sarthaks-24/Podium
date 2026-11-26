package battles

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
)

// Site audit actions of stage G.
const (
	AuditRatingEdited = "battle_rating_edited"
	AuditLeaderboard  = "battle_leaderboard"
)

// pairWindow is how far back finalised rated battles lower a pair's weight.
const pairWindow = 24 * time.Hour

// finalise scores and rates every ended room that is ready, one at a time,
// ordered by end time then id. A room waits until every room that ended
// before it is finalised, so pair weights and ratings always build on
// earlier results. A room is ready when none of its Submits is still being
// judged; the sweep turns a Submit older than 30 minutes after the end into
// a judge error before this runs, so the wait is bounded. Nothing is kept
// in memory: a restart picks up where the table says.
func (s *Service) finalise(ctx context.Context, now time.Time) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM battle_rooms WHERE state = 'ended' AND finalised_at IS NULL
		ORDER BY ended_at, id`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		var pending bool
		if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM battle_submissions
			WHERE room_id = ? AND kind = 'submit' AND verdict IS NULL)`, id).Scan(&pending); err != nil {
			return err
		}
		if pending {
			return nil
		}
		if err := s.finaliseRoom(ctx, id, now); err != nil {
			return err
		}
	}
	return nil
}

type ratingRow struct {
	rating, battles, streak, best int
}

// finaliseRoom scores and rates one ended room in one transaction. The
// first statement claims the room (finalised_at is still null), so a second
// call, or a second server, finds nothing to do.
func (s *Service) finaliseRoom(ctx context.Context, id int64, now time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE battle_rooms SET finalised_at = ? WHERE id = ? AND state = 'ended' AND finalised_at IS NULL`,
		now.UnixMilli(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	var started, ended int64
	var endedBy string
	var choice bool
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(started_at, 0), coalesce(ended_at, 0), coalesce(ended_by, ''), rated_choice
		FROM battle_rooms WHERE id = ?`, id).Scan(&started, &ended, &endedBy, &choice); err != nil {
		return err
	}
	standings, err := roomStandings(ctx, tx, id, started)
	if err != nil {
		return err
	}
	solvers := 0
	for _, st := range standings {
		if st.Solved > 0 {
			solvers++
		}
	}
	rated, reason := RatedRule(choice, endedBy, solvers)
	current, err := currentRatings(ctx, tx, standings)
	if err != nil {
		return err
	}
	players := make([]RatePlayer, len(standings))
	for i, st := range standings {
		cur, ok := current[st.UserID]
		if !ok {
			cur = ratingRow{rating: StartRating}
		}
		players[i] = RatePlayer{UserID: st.UserID, Rating: cur.rating, Place: st.Place, JudgeError: st.JudgeError}
	}
	var results []RateResult
	if rated {
		prior, err := priorCounted(ctx, tx, id, ended)
		if err != nil {
			return err
		}
		results = Rate(players, prior)
	} else {
		for _, p := range players {
			results = append(results, RateResult{UserID: p.UserID, Before: p.Rating, After: p.Rating, Opponents: []int64{}})
		}
	}
	for i, st := range standings {
		r := results[i]
		opp, _ := json.Marshal(r.Opponents)
		if _, err := tx.ExecContext(ctx, `INSERT INTO battle_rating_changes (room_id, user_id, "before", "after", place, opponents, weight_note)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, id, st.UserID, r.Before, r.After, st.Place, string(opp), r.Note); err != nil {
			return err
		}
		if !rated {
			continue
		}
		cur := current[st.UserID]
		cur.rating = r.After
		cur.battles++
		if st.Place == 1 {
			cur.streak++
			cur.best = max(cur.best, cur.streak)
		} else {
			cur.streak = 0
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO battle_ratings (user_id, rating, battles, streak, best_streak, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (user_id) DO UPDATE SET rating = excluded.rating, battles = excluded.battles, streak = excluded.streak,
			best_streak = excluded.best_streak, updated_at = excluded.updated_at`,
			st.UserID, cur.rating, cur.battles, cur.streak, cur.best, now.UnixMilli()); err != nil {
			return err
		}
	}
	var why any
	if !rated {
		why = reason
	}
	if _, err := tx.ExecContext(ctx, "UPDATE battle_rooms SET rated = ?, unrated_reason = ? WHERE id = ?", bit(rated), why, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.Touch(id)
	return nil
}

// roomStandings scores every player of a room from their Submits and
// assigns places. Players come back in id order.
func roomStandings(ctx context.Context, q querier, roomID, started int64) ([]Standing, error) {
	rows, err := q.QueryContext(ctx, `SELECT user_id FROM battle_players WHERE room_id = ? ORDER BY user_id`, roomID)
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
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	subs := map[int64][]SubmitRow{}
	srows, err := q.QueryContext(ctx, `SELECT user_id, position, created_at, coalesce(verdict, ''), solved
		FROM battle_submissions WHERE room_id = ? AND kind = 'submit' ORDER BY created_at, id`, roomID)
	if err != nil {
		return nil, err
	}
	for srows.Next() {
		var uid int64
		var r SubmitRow
		if err := srows.Scan(&uid, &r.Position, &r.At, &r.Verdict, &r.Solved); err != nil {
			srows.Close()
			return nil, err
		}
		subs[uid] = append(subs[uid], r)
	}
	srows.Close()
	if err := srows.Err(); err != nil {
		return nil, err
	}
	out := make([]Standing, len(ids))
	for i, id := range ids {
		out[i] = Score(started, id, subs[id])
	}
	AssignPlaces(out)
	return out, nil
}

func currentRatings(ctx context.Context, q querier, st []Standing) (map[int64]ratingRow, error) {
	out := map[int64]ratingRow{}
	for _, s := range st {
		var r ratingRow
		err := q.QueryRowContext(ctx, "SELECT rating, battles, streak, best_streak FROM battle_ratings WHERE user_id = ?", s.UserID).
			Scan(&r.rating, &r.battles, &r.streak, &r.best)
		if err == nil {
			out[s.UserID] = r
		} else if err != sql.ErrNoRows {
			return nil, err
		}
	}
	return out, nil
}

// priorCounted lists, for each finalised rated battle that ended in the 24
// hours before this one ended, the players who were counted in it (those a
// judge error did not leave out).
func priorCounted(ctx context.Context, q querier, roomID, ended int64) ([][]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT c.room_id, c.user_id FROM battle_rating_changes c
		JOIN battle_rooms r ON r.id = c.room_id
		WHERE r.rated = 1 AND r.finalised_at IS NOT NULL AND r.id <> ? AND r.ended_at >= ? AND r.ended_at <= ?
		AND c.weight_note <> ? ORDER BY c.room_id, c.user_id`, roomID, ended-pairWindow.Milliseconds(), ended, NoteJudgeError)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][]int64
	last := int64(-1)
	for rows.Next() {
		var room, uid int64
		if err := rows.Scan(&room, &uid); err != nil {
			return nil, err
		}
		if room != last {
			out = append(out, nil)
			last = room
		}
		out[len(out)-1] = append(out[len(out)-1], uid)
	}
	return out, rows.Err()
}

// Rating edit limits.
const (
	ratingLow  = -5000
	ratingHigh = 5000
)

// SetRating is the owner's edit of one student's rating. It writes the new
// rating (making the row when the student has none, with no battles) and an
// adjustment row naming the old and new values, the reason and who did it,
// in one transaction with a site audit row. The reason stays in the
// adjustment, not in the audit. The next battle starts from the new rating.
func (s *Service) SetRating(ctx context.Context, userID int64, rating int, reason string) error {
	reason = strings.TrimSpace(reason)
	switch {
	case reason == "":
		return invalid("Give a reason for the change.")
	case len(reason) > maxReason:
		return invalid("Keep the reason under 200 characters.")
	case rating < ratingLow || rating > ratingHigh:
		return invalid("Enter a rating from -5000 to 5000.")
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
	before := StartRating
	if err := tx.QueryRowContext(ctx, "SELECT rating FROM battle_ratings WHERE user_id = ?", userID).Scan(&before); err != nil && err != sql.ErrNoRows {
		return err
	}
	var by any
	if a, ok := auth.ActorFrom(ctx); ok {
		by = a.ID
	}
	at := s.now().UnixMilli()
	if _, err := tx.ExecContext(ctx, `INSERT INTO battle_ratings (user_id, rating, battles, streak, best_streak, updated_at) VALUES (?, ?, 0, 0, 0, ?)
		ON CONFLICT (user_id) DO UPDATE SET rating = excluded.rating, updated_at = excluded.updated_at`, userID, rating, at); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO battle_rating_adjustments (user_id, "before", "after", reason, by_user, at) VALUES (?, ?, ?, ?, ?, ?)`,
		userID, before, rating, reason, by, at); err != nil {
		return err
	}
	if err := auth.RecordSite(ctx, tx, s.now(), AuditRatingEdited, email, map[string]any{"user_id": userID, "before": before, "after": rating}); err != nil {
		return err
	}
	return tx.Commit()
}

// SetLeaderboardShown shows or hides the public battle leaderboard and
// writes a site audit row when the value changes.
func (s *Service) SetLeaderboardShown(ctx context.Context, shown bool) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cur, err := readSettings(ctx, tx)
	if err != nil {
		return err
	}
	if cur.LeaderboardShown == shown {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		keyLeaderboardShown, flag(shown), s.now().UnixMilli()); err != nil {
		return err
	}
	if err := auth.RecordSite(ctx, tx, s.now(), AuditLeaderboard, "", map[string]any{"shown": shown}); err != nil {
		return err
	}
	return tx.Commit()
}
