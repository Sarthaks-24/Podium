package contests

import (
	"context"
	"time"

	"github.com/Sarthaks-24/podium/internal/retention"
	"github.com/Sarthaks-24/podium/internal/seb"
)

// RetentionPeriod is how long integrity evidence is kept after a contest
// has ended for everyone: 180 days, long enough for a review and any
// complaint after it.
const RetentionPeriod = retention.IntegrityEvents

// secondSessionQuiet stops one pair of machines from recording a second
// session on every reconnect: at most one record per contest per student
// in this time.
const secondSessionQuiet = 10 * time.Minute

// RecordSecondSession notes, for every contest whose window is open for the
// student now, that they opened a second session from another machine or
// browser while one was already open: evidence for a reviewer, never
// shown to the student as an accusation and never acted on automatically.
func (s *Service) RecordSecondSession(ctx context.Context, userID int64) error {
	rows, err := s.DB.QueryContext(ctx, "SELECT contest_id FROM contest_starts WHERE user_id = ?", userID)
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
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	now := s.now()
	for _, id := range ids {
		c, err := s.Get(ctx, id)
		if err != nil {
			continue
		}
		st, err := s.State(ctx, c, userID)
		if err != nil || !st.Open {
			continue
		}
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO integrity_events (user_id, problem_id, contest_id, kind, size, created_at)
			SELECT ?, 0, ?, 'second_session', 0, ? WHERE NOT EXISTS (SELECT 1 FROM integrity_events
				WHERE user_id = ? AND contest_id = ? AND kind = 'second_session' AND created_at > ?)`,
			userID, id, now.UnixMilli(), userID, id, now.Add(-secondSessionQuiet).UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

// Retain deletes integrity and Safe Exam Browser records and clears the
// per-submission integrity counts (client hash, typed and pasted characters,
// focus losses, full-screen exits) of every contest that ended for everyone
// more than RetentionPeriod ago. It also clears SEB secrets (master codes,
// quit paths, unused run passwords, file tokens and exit PINs) once a contest
// is archived or has been over for everyone for seb.SecretClearGrace, plus any
// expired file tokens (V300-2, V300-65, V300-66). It is idempotent and returns
// how many records and submissions it changed.
func (s *Service) Retain(ctx context.Context) (events, subs int64, err error) {
	now := s.now()
	nowMS := now.UnixMilli()
	cutoff := now.Add(-RetentionPeriod).UnixMilli()
	secretCutoff := now.Add(-seb.SecretClearGrace).UnixMilli()
	const old = `SELECT contest_id FROM contest_final WHERE final_at < ?`
	const secretsDone = `SELECT id FROM contests WHERE archived = 1 OR id IN (SELECT contest_id FROM contest_final WHERE final_at < ?)`
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	for _, q := range []string{
		"DELETE FROM integrity_events WHERE contest_id IN (" + old + ")",
		"DELETE FROM exam_exits WHERE contest_id IN (" + old + ")",
		"DELETE FROM exam_signals WHERE contest_id IN (" + old + ")",
		"DELETE FROM exam_flags WHERE contest_id IN (" + old + ")",
		"DELETE FROM seb_flags WHERE contest_id IN (" + old + ")",
		"DELETE FROM seb_file_fetches WHERE contest_id IN (" + old + ")",
		"DELETE FROM seb_runs WHERE contest_id IN (" + old + ")",
		"DELETE FROM seb_students WHERE contest_id IN (" + old + ")",
		"DELETE FROM seb_waivers WHERE contest_id IN (" + old + ")",
	} {
		res, err := tx.ExecContext(ctx, q, cutoff)
		if err != nil {
			return 0, 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			events += n
		}
	}
	res, err := tx.ExecContext(ctx, `UPDATE submissions SET client_hash = '', typed_chars = 0, pasted_chars = 0, focus_losses = 0, fullscreen_exits = 0
		WHERE contest_id IN (`+old+`) AND (client_hash <> '' OR typed_chars <> 0 OR pasted_chars <> 0 OR focus_losses <> 0 OR fullscreen_exits <> 0)`, cutoff)
	if err != nil {
		return 0, 0, err
	}
	subs, _ = res.RowsAffected()
	// Secrets clear after contest end plus SecretClearGrace, or once archived (V300-2, V300-65, V300-66).
	for _, q := range []string{
		"UPDATE contests SET seb_master_code = NULL, seb_quit_path = NULL WHERE id IN (" + secretsDone + ") AND (seb_master_code IS NOT NULL OR seb_quit_path IS NOT NULL)",
		"UPDATE seb_runs SET password = NULL, file_token = NULL WHERE contest_id IN (" + secretsDone + ") AND (password IS NOT NULL OR file_token IS NOT NULL)",
		"UPDATE seb_students SET exit_pin = NULL WHERE contest_id IN (" + secretsDone + ") AND exit_pin IS NOT NULL",
	} {
		res, err := tx.ExecContext(ctx, q, secretCutoff)
		if err != nil {
			return 0, 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			events += n
		}
	}
	res, err = tx.ExecContext(ctx, `UPDATE seb_runs SET file_token = NULL
		WHERE file_token IS NOT NULL AND file_token_expires_at IS NOT NULL AND file_token_expires_at < ?`, nowMS)
	if err != nil {
		return 0, 0, err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		events += n
	}
	return events, subs, tx.Commit()
}
