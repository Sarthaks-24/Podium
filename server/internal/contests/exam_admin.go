package contests

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/httpx"
)

// Contest audit actions for the Exam page. Each has {"user_id", "reason"};
// exam_let_back adds "extra_minutes", exam_exempt adds "exempt" and
// exam_on_limit has {"from", "to", "reason"} with no user.
const (
	AuditExamLetBack     = "exam_let_back"
	AuditExamExitsReset  = "exam_exits_reset"
	AuditExamExempt      = "exam_exempt"
	AuditExamOnLimit     = "exam_on_limit"
	examReasonMin        = 10
	examReasonMax        = 500
	examLetBackMaxExtra  = 240
	examExtensionMaxMins = 1440
)

// ErrNotEnded refuses a let back for an attempt that has not ended early.
var ErrNotEnded = errors.New("That attempt has not ended, so there is nothing to undo.")

// ErrAttemptEnded refuses changing exits allowed on an attempt that has already ended.
var ErrAttemptEnded = errors.New("This attempt has ended. Use Let back in to open it again.")

// ErrExempt refuses changing exits allowed on a student exempt from full screen.
var ErrExempt = errors.New("This student is exempt from full screen, so exits are not counted.")

// ExamRow is one student's line on the Exam page.
type ExamRow struct {
	UserID     int64  `json:"user_id"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	State      string `json:"state"`
	Exits      int    `json:"exits"`
	Allowed    int    `json:"allowed"`
	LastExitAt int64  `json:"last_exit_at"`
	Signs      int    `json:"signs"`
	Ended      bool   `json:"ended"`
	EndedAt    int64  `json:"ended_at"`
	Exempt     bool   `json:"exempt"`
}

// ExamRows lists every student who started the contest (plus invited students
// who have not started yet on an invited-only contest), with exits counted
// since the last reset and state matching PLAN precedence.
func (s *Service) ExamRows(ctx context.Context, c *Contest) ([]ExamRow, error) {
	now := s.now()
	nowMS := now.UnixMilli()
	contestEndMS := c.Schedule.Close().UnixMilli()
	rows, err := s.DB.QueryContext(ctx, `SELECT u.id, u.name, u.email, 1 AS started, cs.exempt, coalesce(cs.ended_early_at, 0),
			coalesce(cs.exit_allowance, ?),
			(SELECT count(*) FROM exam_exits x WHERE x.contest_id = cs.contest_id AND x.user_id = cs.user_id AND x.at > cs.exits_reset_at),
			coalesce((SELECT max(x.at) FROM exam_exits x WHERE x.contest_id = cs.contest_id AND x.user_id = cs.user_id), 0),
			(SELECT count(*) FROM exam_signals g WHERE g.contest_id = cs.contest_id AND g.user_id = cs.user_id),
			coalesce((SELECT ce.minutes FROM contest_extensions ce WHERE ce.contest_id = cs.contest_id AND ce.user_id = cs.user_id), 0),
			EXISTS(SELECT 1 FROM bans b WHERE b.user_id = u.id AND b.lifted_at IS NULL AND (b.until IS NULL OR b.until > ?)
				AND (b.scope IN ('site', 'contests') OR (b.scope = 'contest' AND b.contest_id = cs.contest_id)))
		FROM contest_starts cs JOIN users u ON u.id = cs.user_id
		WHERE cs.contest_id = ?
		UNION ALL
		SELECT u.id, u.name, u.email, 0 AS started, 0 AS exempt, 0 AS ended_early_at,
			?, 0, 0, 0, 0,
			EXISTS(SELECT 1 FROM bans b WHERE b.user_id = u.id AND b.lifted_at IS NULL AND (b.until IS NULL OR b.until > ?)
				AND (b.scope IN ('site', 'contests') OR (b.scope = 'contest' AND b.contest_id = ci.contest_id)))
		FROM contest_invites ci JOIN users u ON u.id = ci.user_id
		WHERE ci.contest_id = ? AND ? = 1
			AND NOT EXISTS (SELECT 1 FROM contest_starts cs WHERE cs.contest_id = ci.contest_id AND cs.user_id = ci.user_id)
		ORDER BY 2, 3`,
		c.Exam.ExamExitLimit, nowMS, c.ID,
		c.Exam.ExamExitLimit, nowMS, c.ID, c.Audience == AudienceInvited)
	if err != nil {
		return nil, fmt.Errorf("exam rows: %w", err)
	}
	defer rows.Close()
	out := []ExamRow{}
	for rows.Next() {
		var r ExamRow
		var started, exempt, extMins, banned int
		if err := rows.Scan(&r.UserID, &r.Name, &r.Email, &started, &exempt, &r.EndedAt, &r.Allowed, &r.Exits, &r.LastExitAt, &r.Signs, &extMins, &banned); err != nil {
			return nil, fmt.Errorf("exam rows: %w", err)
		}
		r.Exempt, r.Ended = exempt != 0, r.EndedAt != 0
		personalEndMS := contestEndMS + int64(extMins)*60_000
		switch {
		case banned != 0:
			r.State = "banned"
		case started == 0:
			r.State = "not_started"
		case nowMS >= personalEndMS:
			r.State = "finished"
		case r.Ended:
			r.State = "ended_early"
		default:
			r.State = "in"
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// examReason trims a reason and checks its length like a ban reason.
func examReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < examReasonMin || n > examReasonMax {
		return "", FieldErrors{"reason": "The reason must be between 10 and 500 characters."}
	}
	return reason, nil
}

// examAttempt reads whether the student's attempt has ended early. It is
// ErrNotFound when the student never started this contest.
func examAttempt(ctx context.Context, tx *sql.Tx, c *Contest, userID int64) (ended bool, err error) {
	var at sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT ended_early_at FROM contest_starts WHERE contest_id = ? AND user_id = ?`, c.ID, userID).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	return at.Valid, err
}

// examAction runs one audited change to a student's attempt. change gets
// the attempt's ended flag and returns the extra audit details.
func (s *Service) examAction(ctx context.Context, c *Contest, userID int64, reason, action string, by Actor,
	change func(tx *sql.Tx, ended bool) (map[string]any, error)) error {
	reason, err := examReason(reason)
	if err != nil {
		return err
	}
	err = s.audited(ctx, c.ID, by, action, func(tx *sql.Tx) (any, bool, error) {
		ended, err := examAttempt(ctx, tx, c, userID)
		if err != nil {
			return nil, false, err
		}
		d, err := change(tx, ended)
		if err != nil {
			return nil, false, err
		}
		d["user_id"], d["reason"] = userID, reason
		return d, true, nil
	})
	if err == nil {
		s.changed(c.ID)
	}
	return err
}

// LetBack reopens an attempt that ended early. The exit count restarts and
// the student gets exits (0 to 20) exits allowed; extraMinutes (0 to 240) are
// added to any personal extension in the same transaction.
func (s *Service) LetBack(ctx context.Context, c *Contest, userID int64, reason string, extraMinutes, exits int, by Actor) error {
	if extraMinutes < 0 || extraMinutes > examLetBackMaxExtra {
		return FieldErrors{"extra_minutes": "Give from 0 to 240 extra minutes."}
	}
	if exits < 0 || exits > 20 {
		return FieldErrors{"exits": "Exits allowed must be a whole number from 0 to 20."}
	}
	return s.examAction(ctx, c, userID, reason, AuditExamLetBack, by, func(tx *sql.Tx, ended bool) (map[string]any, error) {
		if !ended {
			return nil, ErrNotEnded
		}
		if _, err := tx.ExecContext(ctx, `UPDATE contest_starts SET ended_early_at = NULL, exits_reset_at = ?, exit_allowance = ?
			WHERE contest_id = ? AND user_id = ?`, s.now().UnixMilli(), exits, c.ID, userID); err != nil {
			return nil, err
		}
		if extraMinutes > 0 {
			var have int
			var extReason string
			err := tx.QueryRowContext(ctx, `SELECT minutes, reason FROM contest_extensions WHERE contest_id = ? AND user_id = ?`,
				c.ID, userID).Scan(&have, &extReason)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
			if strings.TrimSpace(extReason) == "" {
				extReason = "Exam let back"
			}
			d, err := setExtensionTx(ctx, tx, c.ID, userID, min(have+extraMinutes, examExtensionMaxMins), extReason)
			if err != nil {
				return nil, err
			}
			if err := s.recordTx(ctx, tx, c.ID, by, AuditExtension, d); err != nil {
				return nil, err
			}
		}
		return map[string]any{"extra_minutes": extraMinutes, "exits": exits}, nil
	})
}

// SetAllowance sets a student's exit allowance on an open, non-exempt attempt
// without clearing exits already used (V226-5, V226-9).
func (s *Service) SetAllowance(ctx context.Context, c *Contest, userID int64, exits int, reason string, by Actor) error {
	return s.examAction(ctx, c, userID, reason, AuditExamAllowance, by, func(tx *sql.Tx, ended bool) (map[string]any, error) {
		if ended {
			return nil, ErrAttemptEnded
		}
		var exempt, prev int
		var resetAt int64
		if err := tx.QueryRowContext(ctx, `SELECT exempt, coalesce(exit_allowance, ?), exits_reset_at
			FROM contest_starts WHERE contest_id = ? AND user_id = ?`,
			c.Exam.ExamExitLimit, c.ID, userID).Scan(&exempt, &prev, &resetAt); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, err
		}
		if exempt != 0 {
			return nil, ErrExempt
		}
		var used int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM exam_exits WHERE contest_id = ? AND user_id = ? AND at > ?`,
			c.ID, userID, resetAt).Scan(&used); err != nil {
			return nil, err
		}
		if exits < used || exits > 20 {
			return nil, FieldErrors{"exits": fmt.Sprintf("Exits allowed must be a whole number from %d to 20.", used)}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE contest_starts SET exit_allowance = ? WHERE contest_id = ? AND user_id = ?`,
			exits, c.ID, userID); err != nil {
			return nil, err
		}
		return map[string]any{"exits": exits, "previous": prev}, nil
	})
}

// ResetExits restarts a student's exit count and restores the contest limit.
func (s *Service) ResetExits(ctx context.Context, c *Contest, userID int64, reason string, by Actor) error {
	return s.examAction(ctx, c, userID, reason, AuditExamExitsReset, by, func(tx *sql.Tx, _ bool) (map[string]any, error) {
		_, err := tx.ExecContext(ctx, `UPDATE contest_starts SET exits_reset_at = ?, exit_allowance = NULL WHERE contest_id = ? AND user_id = ?`,
			s.now().UnixMilli(), c.ID, userID)
		return map[string]any{}, err
	})
}

// SetExempt turns the full screen exemption on or off for one student.
func (s *Service) SetExempt(ctx context.Context, c *Contest, userID int64, exempt bool, reason string, by Actor) error {
	return s.examAction(ctx, c, userID, reason, AuditExamExempt, by, func(tx *sql.Tx, _ bool) (map[string]any, error) {
		_, err := tx.ExecContext(ctx, `UPDATE contest_starts SET exempt = ? WHERE contest_id = ? AND user_id = ?`, exempt, c.ID, userID)
		return map[string]any{"exempt": exempt}, err
	})
}

// SetOnLimit switches the whole contest between ending the attempt and only
// recording exits. It may change at any time.
func (s *Service) SetOnLimit(ctx context.Context, c *Contest, onLimit, reason string, by Actor) error {
	if onLimit != OnLimitEnd && onLimit != OnLimitRecord {
		return FieldErrors{"on_limit": "Choose end or record."}
	}
	reason, err := examReason(reason)
	if err != nil {
		return err
	}
	err = s.audited(ctx, c.ID, by, AuditExamOnLimit, func(tx *sql.Tx) (any, bool, error) {
		var from string
		if err := tx.QueryRowContext(ctx, `SELECT exam_on_limit FROM contests WHERE id = ?`, c.ID).Scan(&from); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, false, ErrNotFound
			}
			return nil, false, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE contests SET exam_on_limit = ?, updated_at = ? WHERE id = ?`, onLimit, s.now().UnixMilli(), c.ID); err != nil {
			return nil, false, err
		}
		return map[string]any{"from": from, "to": onLimit, "reason": reason}, true, nil
	})
	if err == nil {
		s.changed(c.ID)
	}
	return err
}

// examUser reads the contest and the student from the path of an Exam page
// action. Only a manager of the contest passes; the action then confirms
// the student has an attempt.
func (d *Handlers) examUser(w http.ResponseWriter, r *http.Request) (*Contest, int64, bool) {
	c, ok := d.OrganisedContest(w, r)
	if !ok {
		return nil, 0, false
	}
	userID, ok := httpx.ParseID(r.PathValue("user"))
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such person.")
		return nil, 0, false
	}
	return c, userID, true
}

// examDone answers an Exam page action: 204, or the error in the contest's
// usual shape.
func (d *Handlers) examDone(w http.ResponseWriter, r *http.Request, c *Contest, userID int64, action string, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such person in this exam.")
	case errors.Is(err, ErrNotEnded):
		httpx.WriteError(w, http.StatusConflict, "not_ended", err.Error())
	case errors.Is(err, ErrAttemptEnded):
		httpx.WriteError(w, http.StatusConflict, "exam_ended", err.Error())
	case errors.Is(err, ErrExempt):
		httpx.WriteError(w, http.StatusConflict, "exam_exempt", err.Error())
	case err != nil:
		d.contestError(w, r, err)
	default:
		d.Log.Info("exam action", "action", action, "by", auth.UserFrom(r.Context()).ID, "contest_id", c.ID, "user_id", userID)
		w.WriteHeader(http.StatusNoContent)
	}
}

// ExamPage is GET admin/contests/{id}/exam: the settings and one row per student.
func (d *Handlers) ExamPage(w http.ResponseWriter, r *http.Request) {
	c, ok := d.OrganisedContest(w, r)
	if !ok {
		return
	}
	rows, err := d.Contests.ExamRows(r.Context(), c)
	if err != nil {
		d.contestError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"exam_mode": c.Exam.ExamMode, "limit": c.Exam.ExamExitLimit,
		"on_limit": c.Exam.ExamOnLimit, "students": rows})
}

// LetBackExam is POST admin/contests/{id}/exam/{user}/let-back.
func (d *Handlers) LetBackExam(w http.ResponseWriter, r *http.Request) {
	c, userID, ok := d.examUser(w, r)
	if !ok {
		return
	}
	var req struct {
		Reason       string `json:"reason"`
		ExtraMinutes int    `json:"extra_minutes"`
		Exits        *int   `json:"exits"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	exits := 1
	if req.Exits != nil {
		exits = *req.Exits
	}
	err := d.Contests.LetBack(r.Context(), c, userID, req.Reason, req.ExtraMinutes, exits, actor(r))
	if err == nil {
		// The student's ended screen refetches and shows the contest again.
		d.Contests.publishTo(EventContest, map[string]any{"contest": c.Slug, "contest_id": c.ID, "exam_let_back": true}, userID)
	}
	d.examDone(w, r, c, userID, AuditExamLetBack, err)
}

// SetExamAllowance is PUT admin/contests/{id}/exam/{user}/allowance.
func (d *Handlers) SetExamAllowance(w http.ResponseWriter, r *http.Request) {
	c, userID, ok := d.examUser(w, r)
	if !ok {
		return
	}
	var req struct {
		Exits  *int   `json:"exits"`
		Reason string `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	exits := -1
	if req.Exits != nil {
		exits = *req.Exits
	}
	err := d.Contests.SetAllowance(r.Context(), c, userID, exits, req.Reason, actor(r))
	if err == nil {
		d.Contests.publishTo(EventContest, map[string]any{"contest": c.Slug, "contest_id": c.ID}, userID)
	}
	d.examDone(w, r, c, userID, AuditExamAllowance, err)
}

// ResetExamExits is POST admin/contests/{id}/exam/{user}/reset-exits.
func (d *Handlers) ResetExamExits(w http.ResponseWriter, r *http.Request) {
	c, userID, ok := d.examUser(w, r)
	if !ok {
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	err := d.Contests.ResetExits(r.Context(), c, userID, req.Reason, actor(r))
	if err == nil {
		d.Contests.publishTo(EventContest, map[string]any{"contest": c.Slug, "contest_id": c.ID}, userID)
	}
	d.examDone(w, r, c, userID, AuditExamExitsReset, err)
}

// SetExamExempt is PUT admin/contests/{id}/exam/{user}/exempt.
func (d *Handlers) SetExamExempt(w http.ResponseWriter, r *http.Request) {
	c, userID, ok := d.examUser(w, r)
	if !ok {
		return
	}
	var req struct {
		Exempt bool   `json:"exempt"`
		Reason string `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	err := d.Contests.SetExempt(r.Context(), c, userID, req.Exempt, req.Reason, actor(r))
	if err == nil {
		d.Contests.publishTo(EventContest, map[string]any{"contest": c.Slug, "contest_id": c.ID}, userID)
	}
	d.examDone(w, r, c, userID, AuditExamExempt, err)
}

// SetExamOnLimit is PUT admin/contests/{id}/exam/on-limit.
func (d *Handlers) SetExamOnLimit(w http.ResponseWriter, r *http.Request) {
	c, ok := d.OrganisedContest(w, r)
	if !ok {
		return
	}
	var req struct {
		OnLimit string `json:"on_limit"`
		Reason  string `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	err := d.Contests.SetOnLimit(r.Context(), c, req.OnLimit, req.Reason, actor(r))
	if err == nil {
		d.Contests.publish(r.Context(), c, false, EventContest, map[string]any{"contest": c.Slug, "contest_id": c.ID})
	}
	d.examDone(w, r, c, 0, AuditExamOnLimit, err)
}
