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

// ErrAlreadyReviewed refuses a first review on a flag that is no longer pending.
var ErrAlreadyReviewed = errors.New("This flag was already reviewed. Reload the page to see the current state.")

// ErrNotReviewed refuses editing a flag that is still pending.
var ErrNotReviewed = errors.New("This flag has not been reviewed yet. Review it instead of editing.")

// ErrNotExam refuses changing exam-only settings on a non-exam contest.
var ErrNotExam = errors.New("Exam mode is off for this contest.")

// ExamFlag is one suspicious flag row returned on the staff Exam page.
type ExamFlag struct {
	ID            int64  `json:"id"`
	UserID        int64  `json:"user_id"`
	Name          string `json:"name"`
	Email         string `json:"email"`
	Kind          string `json:"kind"`
	PageW         int    `json:"page_w"`
	PageH         int    `json:"page_h"`
	ScreenW       int    `json:"screen_w"`
	ScreenH       int    `json:"screen_h"`
	At            int64  `json:"at"`
	ClientAt      *int64 `json:"client_at"`
	State         string `json:"state"`
	Auto          bool   `json:"auto"`
	ReviewedBy    *int64 `json:"reviewed_by"`
	ReviewerName  string `json:"reviewer_name"`
	ReviewerEmail string `json:"reviewer_email"`
	ReviewedAt    *int64 `json:"reviewed_at"`
	Reason        string `json:"reason"`
}

// ExamRow is one student's line on the Exam page.
type ExamRow struct {
	UserID         int64  `json:"user_id"`
	Name           string `json:"name"`
	Email          string `json:"email"`
	State          string `json:"state"`
	Exits          int    `json:"exits"`
	Allowed        int    `json:"allowed"`
	LastExitAt     int64  `json:"last_exit_at"`
	Signs          int    `json:"signs"`
	Ended          bool   `json:"ended"`
	EndedAt        int64  `json:"ended_at"`
	Exempt         bool   `json:"exempt"`
	SEBBrowserMode bool   `json:"seb_browser_mode"`
}

// ExamRows lists every student who started the contest (plus invited students
// who have not started yet on an invited-only contest, plus students with an
// open SEB browser-mode waiver), with exits counted since the last reset and
// state matching PLAN precedence.
func (s *Service) ExamRows(ctx context.Context, c *Contest) ([]ExamRow, error) {
	now := s.now()
	nowMS := now.UnixMilli()
	contestEndMS := c.Schedule.Close().UnixMilli()
	rows, err := s.DB.QueryContext(ctx, `SELECT u.id, u.name, u.email, 1 AS started, cs.exempt, coalesce(cs.ended_early_at, 0), coalesce(cs.finished_at, 0),
			coalesce(cs.exit_allowance, ?),
			(SELECT count(*) FROM exam_exits x WHERE x.contest_id = cs.contest_id AND x.user_id = cs.user_id AND x.at > cs.exits_reset_at),
			coalesce((SELECT max(x.at) FROM exam_exits x WHERE x.contest_id = cs.contest_id AND x.user_id = cs.user_id), 0),
			(SELECT count(*) FROM exam_signals g WHERE g.contest_id = cs.contest_id AND g.user_id = cs.user_id),
			coalesce((SELECT ce.minutes FROM contest_extensions ce WHERE ce.contest_id = cs.contest_id AND ce.user_id = cs.user_id), 0),
			EXISTS(SELECT 1 FROM bans b WHERE b.user_id = u.id AND b.lifted_at IS NULL AND (b.until IS NULL OR b.until > ?)
				AND (b.scope IN ('site', 'contests') OR (b.scope = 'contest' AND b.contest_id = cs.contest_id))),
			EXISTS(SELECT 1 FROM seb_waivers w WHERE w.contest_id = cs.contest_id AND w.user_id = u.id AND w.ended_at IS NULL)
		FROM contest_starts cs JOIN users u ON u.id = cs.user_id
		WHERE cs.contest_id = ?
		UNION ALL
		SELECT u.id, u.name, u.email, 0 AS started, 0 AS exempt, 0 AS ended_early_at, 0 AS finished_at,
			?, 0, 0, 0, 0,
			EXISTS(SELECT 1 FROM bans b WHERE b.user_id = u.id AND b.lifted_at IS NULL AND (b.until IS NULL OR b.until > ?)
				AND (b.scope IN ('site', 'contests') OR (b.scope = 'contest' AND b.contest_id = ci.contest_id))),
			EXISTS(SELECT 1 FROM seb_waivers w WHERE w.contest_id = ci.contest_id AND w.user_id = u.id AND w.ended_at IS NULL)
		FROM contest_invites ci JOIN users u ON u.id = ci.user_id
		WHERE ci.contest_id = ? AND ? = 1
			AND NOT EXISTS (SELECT 1 FROM contest_starts cs WHERE cs.contest_id = ci.contest_id AND cs.user_id = ci.user_id)
		UNION ALL
		SELECT u.id, u.name, u.email, 0 AS started, 0 AS exempt, 0 AS ended_early_at, 0 AS finished_at,
			?, 0, 0, 0, 0,
			EXISTS(SELECT 1 FROM bans b WHERE b.user_id = u.id AND b.lifted_at IS NULL AND (b.until IS NULL OR b.until > ?)
				AND (b.scope IN ('site', 'contests') OR (b.scope = 'contest' AND b.contest_id = sw.contest_id))),
			1
		FROM seb_waivers sw JOIN users u ON u.id = sw.user_id
		WHERE sw.contest_id = ? AND sw.user_id IS NOT NULL AND sw.ended_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM contest_starts cs WHERE cs.contest_id = sw.contest_id AND cs.user_id = sw.user_id)
			AND NOT (? = 1 AND EXISTS (SELECT 1 FROM contest_invites ci WHERE ci.contest_id = sw.contest_id AND ci.user_id = sw.user_id))
		ORDER BY 2, 3`,
		c.Exam.ExamExitLimit, nowMS, c.ID,
		c.Exam.ExamExitLimit, nowMS, c.ID, c.Audience == AudienceInvited,
		c.Exam.ExamExitLimit, nowMS, c.ID, c.Audience == AudienceInvited)
	if err != nil {
		return nil, fmt.Errorf("exam rows: %w", err)
	}
	defer rows.Close()
	out := []ExamRow{}
	for rows.Next() {
		var r ExamRow
		var started, exempt, extMins, banned, browserMode int
		var finishedAt int64
		if err := rows.Scan(&r.UserID, &r.Name, &r.Email, &started, &exempt, &r.EndedAt, &finishedAt, &r.Allowed, &r.Exits, &r.LastExitAt, &r.Signs, &extMins, &banned, &browserMode); err != nil {
			return nil, fmt.Errorf("exam rows: %w", err)
		}
		r.Exempt, r.Ended, r.SEBBrowserMode = exempt != 0, r.EndedAt != 0, browserMode != 0
		personalEndMS := contestEndMS + int64(extMins)*60_000
		switch {
		case banned != 0:
			r.State = "banned"
		case started == 0:
			r.State = "not_started"
		case nowMS >= personalEndMS || finishedAt != 0:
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

// examAction runs one audited exam or SEB action. When userID > 0 and
// requireAttempt is true, it checks that the student has a contest_starts row
// and passes the attempt's ended flag to change. When userID > 0 and
// requireAttempt is false (for example SEB browser mode before a student
// starts), it checks only that the user exists. When userID == 0, the action
// is contest-wide (for example Turn off SEB for everyone).
func (s *Service) examAction(ctx context.Context, c *Contest, userID int64, requireAttempt bool, reason, action string, by Actor,
	change func(tx *sql.Tx, ended bool) (map[string]any, error)) error {
	reason, err := examReason(reason)
	if err != nil {
		return err
	}
	err = s.audited(ctx, c.ID, by, action, func(tx *sql.Tx) (any, bool, error) {
		var ended bool
		if userID > 0 {
			if requireAttempt {
				var err error
				ended, err = examAttempt(ctx, tx, c, userID)
				if err != nil {
					return nil, false, err
				}
			} else {
				var exists bool
				if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = ?)`, userID).Scan(&exists); err != nil {
					return nil, false, err
				}
				if !exists {
					return nil, false, ErrNotFound
				}
			}
		}
		d, err := change(tx, ended)
		if err != nil {
			return nil, false, err
		}
		if d == nil {
			d = map[string]any{}
		}
		if userID > 0 {
			d["user_id"] = userID
		}
		d["reason"] = reason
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
	return s.examAction(ctx, c, userID, true, reason, AuditExamLetBack, by, func(tx *sql.Tx, ended bool) (map[string]any, error) {
		if !ended {
			return nil, ErrNotEnded
		}
		if _, err := tx.ExecContext(ctx, `UPDATE contest_starts SET ended_early_at = NULL, finished_at = NULL, exits_reset_at = ?, exit_allowance = ?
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
	return s.examAction(ctx, c, userID, true, reason, AuditExamAllowance, by, func(tx *sql.Tx, ended bool) (map[string]any, error) {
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
	return s.examAction(ctx, c, userID, true, reason, AuditExamExitsReset, by, func(tx *sql.Tx, _ bool) (map[string]any, error) {
		_, err := tx.ExecContext(ctx, `UPDATE contest_starts SET exits_reset_at = ?, exit_allowance = NULL WHERE contest_id = ? AND user_id = ?`,
			s.now().UnixMilli(), c.ID, userID)
		return map[string]any{}, err
	})
}

// SetExempt turns the full screen exemption on or off for one student.
func (s *Service) SetExempt(ctx context.Context, c *Contest, userID int64, exempt bool, reason string, by Actor) error {
	return s.examAction(ctx, c, userID, true, reason, AuditExamExempt, by, func(tx *sql.Tx, _ bool) (map[string]any, error) {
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
	case errors.Is(err, ErrNotSEB):
		httpx.WriteError(w, http.StatusConflict, "not_seb", err.Error())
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
	sebState, err := d.Contests.SEBState(r.Context(), c)
	if err != nil {
		d.contestError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"exam_mode":             c.Exam.ExamMode,
		"limit":                 c.Exam.ExamExitLimit,
		"on_limit":              c.Exam.ExamOnLimit,
		"panel_mode":            c.PanelMode,
		"flag_policy":           c.FlagPolicy,
		"max_flags":             MaxFlagRows,
		"seb_required":          sebState.SEBRequired,
		"seb_turned_off":        sebState.TurnedOff,
		"seb_turned_off_reason": sebState.TurnedOffReason,
		"seb_turned_off_at":     sebState.TurnedOffAt,
		"seb_settings_version":  sebState.SettingsVersion,
		"students":              rows,
	})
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

const examFlagSelect = `SELECT f.id, f.user_id, u.name, u.email, f.kind, f.page_w, f.page_h, f.screen_w, f.screen_h,
	f.at, f.client_at, f.state, f.auto, f.reviewed_by, coalesce(r.name, ''), coalesce(r.email, ''), f.reviewed_at, f.reason
	FROM exam_flags f
	JOIN users u ON u.id = f.user_id
	LEFT JOIN users r ON r.id = f.reviewed_by`

func scanExamFlag(sc interface{ Scan(...any) error }) (ExamFlag, error) {
	var f ExamFlag
	var clientAt, revBy, revAt sql.NullInt64
	var auto int
	if err := sc.Scan(&f.ID, &f.UserID, &f.Name, &f.Email, &f.Kind, &f.PageW, &f.PageH, &f.ScreenW, &f.ScreenH,
		&f.At, &clientAt, &f.State, &auto, &revBy, &f.ReviewerName, &f.ReviewerEmail, &revAt, &f.Reason); err != nil {
		return ExamFlag{}, err
	}
	f.Auto = auto != 0
	if clientAt.Valid {
		v := clientAt.Int64
		f.ClientAt = &v
	}
	if revBy.Valid {
		v := revBy.Int64
		f.ReviewedBy = &v
	}
	if revAt.Valid {
		v := revAt.Int64
		f.ReviewedAt = &v
	}
	return f, nil
}

// ExamFlags returns every pending flag and the newest 200 reviewed flags for c,
// pending first then newest first, plus the total stored flag count.
func (s *Service) ExamFlags(ctx context.Context, contestID int64) ([]ExamFlag, int, error) {
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM exam_flags WHERE contest_id = ?`, contestID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("exam flags total: %w", err)
	}
	out := []ExamFlag{}
	appendQuery := func(q string, args ...any) error {
		rows, err := s.DB.QueryContext(ctx, q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			f, err := scanExamFlag(rows)
			if err != nil {
				return err
			}
			out = append(out, f)
		}
		return rows.Err()
	}
	if err := appendQuery(examFlagSelect+` WHERE f.contest_id = ? AND f.state = 'pending' ORDER BY f.at DESC, f.id DESC`, contestID); err != nil {
		return nil, 0, fmt.Errorf("exam flags pending: %w", err)
	}
	if err := appendQuery(examFlagSelect+` WHERE f.contest_id = ? AND f.state <> 'pending' ORDER BY f.at DESC, f.id DESC LIMIT 200`, contestID); err != nil {
		return nil, 0, fmt.Errorf("exam flags reviewed: %w", err)
	}
	return out, total, nil
}

func (s *Service) getExamFlag(ctx context.Context, contestID, flagID int64) (ExamFlag, error) {
	f, err := scanExamFlag(s.DB.QueryRowContext(ctx, examFlagSelect+` WHERE f.contest_id = ? AND f.id = ?`, contestID, flagID))
	if errors.Is(err, sql.ErrNoRows) {
		return ExamFlag{}, ErrNotFound
	}
	return f, err
}

// ReviewFlag records the first human review of a pending flag (V227-62, Q23
// default: organisers review state = 'pending' only; admins/owners edit
// reviewed or auto-triaged rows through EditFlagReview).
func (s *Service) ReviewFlag(ctx context.Context, c *Contest, flagID int64, state, reason string, by Actor) (ExamFlag, error) {
	reason, err := examReason(reason)
	if err != nil {
		return ExamFlag{}, err
	}
	nowMS := s.now().UnixMilli()
	err = s.audited(ctx, c.ID, by, AuditExamFlagReviewed, func(tx *sql.Tx) (any, bool, error) {
		var userID int64
		var kind, curState string
		if err := tx.QueryRowContext(ctx, `SELECT user_id, kind, state FROM exam_flags WHERE id = ? AND contest_id = ?`,
			flagID, c.ID).Scan(&userID, &kind, &curState); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, false, ErrNotFound
			}
			return nil, false, err
		}
		res, err := tx.ExecContext(ctx, `UPDATE exam_flags SET state = ?, auto = 0, reviewed_by = ?, reviewed_at = ?, reason = ?
			WHERE id = ? AND contest_id = ? AND state = 'pending'`,
			state, by.ID, nowMS, reason, flagID, c.ID)
		if err != nil {
			return nil, false, err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return nil, false, ErrAlreadyReviewed
		}
		return map[string]any{"flag_id": flagID, "user_id": userID, "kind": kind, "state": state, "reason": reason}, true, nil
	})
	if err != nil {
		return ExamFlag{}, err
	}
	return s.getExamFlag(ctx, c.ID, flagID)
}

// EditFlagReview lets an admin or the owner change a reviewed flag (human
// auto = 0 or automatic auto = 1, V227-100). Pending flags return ErrNotReviewed.
func (s *Service) EditFlagReview(ctx context.Context, c *Contest, flagID int64, state, reason string, by Actor) (ExamFlag, error) {
	reason, err := examReason(reason)
	if err != nil {
		return ExamFlag{}, err
	}
	nowMS := s.now().UnixMilli()
	err = s.audited(ctx, c.ID, by, AuditExamFlagEdited, func(tx *sql.Tx) (any, bool, error) {
		var userID int64
		var kind, fromState string
		var auto int
		if err := tx.QueryRowContext(ctx, `SELECT user_id, kind, state, auto FROM exam_flags WHERE id = ? AND contest_id = ?`,
			flagID, c.ID).Scan(&userID, &kind, &fromState, &auto); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, false, ErrNotFound
			}
			return nil, false, err
		}
		if fromState == "pending" {
			return nil, false, ErrNotReviewed
		}
		if _, err := tx.ExecContext(ctx, `UPDATE exam_flags SET state = ?, auto = 0, reviewed_by = ?, reviewed_at = ?, reason = ?
			WHERE id = ? AND contest_id = ?`,
			state, by.ID, nowMS, reason, flagID, c.ID); err != nil {
			return nil, false, err
		}
		return map[string]any{
			"flag_id":  flagID,
			"user_id":  userID,
			"kind":     kind,
			"from":     fromState,
			"to":       state,
			"was_auto": auto != 0,
			"reason":   reason,
		}, true, nil
	})
	if err != nil {
		return ExamFlag{}, err
	}
	return s.getExamFlag(ctx, c.ID, flagID)
}

// SetPanelMode switches a contest's live side-panel mode (off, flag or cover)
// and writes an AuditExamPanelMode row. Refuses non-exam contests with ErrNotExam.
func (s *Service) SetPanelMode(ctx context.Context, c *Contest, mode, reason string, by Actor) error {
	if !ValidPanelMode(mode) {
		return FieldErrors{"panel_mode": "Choose off, flag or cover."}
	}
	reason, err := examReason(reason)
	if err != nil {
		return err
	}
	err = s.audited(ctx, c.ID, by, AuditExamPanelMode, func(tx *sql.Tx) (any, bool, error) {
		var examMode int
		var from string
		if err := tx.QueryRowContext(ctx, `SELECT exam_mode, panel_mode FROM contests WHERE id = ?`, c.ID).Scan(&examMode, &from); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, false, ErrNotFound
			}
			return nil, false, err
		}
		if examMode == 0 {
			return nil, false, ErrNotExam
		}
		if _, err := tx.ExecContext(ctx, `UPDATE contests SET panel_mode = ?, updated_at = ? WHERE id = ?`, mode, s.now().UnixMilli(), c.ID); err != nil {
			return nil, false, err
		}
		return map[string]any{"from": from, "to": mode, "reason": reason}, true, nil
	})
	if err == nil {
		s.changed(c.ID)
	}
	return err
}

// ListExamFlags is GET /api/admin/contests/{id}/exam/flags.
func (d *Handlers) ListExamFlags(w http.ResponseWriter, r *http.Request) {
	c, ok := d.OrganisedContest(w, r)
	if !ok {
		return
	}
	flags, total, err := d.Contests.ExamFlags(r.Context(), c.ID)
	if err != nil {
		d.contestError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"flags": flags, "total": total})
}

// ReviewExamFlag is POST /api/admin/contests/{id}/exam/flags/{flag}/review.
func (d *Handlers) ReviewExamFlag(w http.ResponseWriter, r *http.Request) {
	c, ok := d.OrganisedContest(w, r)
	if !ok {
		return
	}
	flagID, ok := httpx.ParseID(r.PathValue("flag"))
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such suspicious flag in this contest.")
		return
	}
	var req struct {
		State  string `json:"state"`
		Reason string `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if req.State != "approved" && req.State != "declined" {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "bad_flag", "Choose approved or declined.")
		return
	}
	out, err := d.Contests.ReviewFlag(r.Context(), c, flagID, req.State, req.Reason, actor(r))
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such suspicious flag in this contest.")
	case errors.Is(err, ErrAlreadyReviewed):
		httpx.WriteError(w, http.StatusConflict, "already_reviewed", err.Error())
	case err != nil:
		d.contestError(w, r, err)
	default:
		d.Log.Info("exam flag reviewed", "by", auth.UserFrom(r.Context()).ID, "contest_id", c.ID, "flag_id", flagID, "state", req.State)
		httpx.WriteJSON(w, http.StatusOK, out)
	}
}

// EditExamFlagReview is PUT /api/admin/contests/{id}/exam/flags/{flag}/edit.
func (d *Handlers) EditExamFlagReview(w http.ResponseWriter, r *http.Request) {
	c, ok := d.OrganisedContest(w, r)
	if !ok {
		return
	}
	flagID, ok := httpx.ParseID(r.PathValue("flag"))
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such suspicious flag in this contest.")
		return
	}
	var req struct {
		State  string `json:"state"`
		Reason string `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if req.State != "approved" && req.State != "declined" {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "bad_flag", "Choose approved or declined.")
		return
	}
	out, err := d.Contests.EditFlagReview(r.Context(), c, flagID, req.State, req.Reason, actor(r))
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such suspicious flag in this contest.")
	case errors.Is(err, ErrNotReviewed):
		httpx.WriteError(w, http.StatusConflict, "not_reviewed", err.Error())
	case err != nil:
		d.contestError(w, r, err)
	default:
		d.Log.Info("exam flag edited", "by", auth.UserFrom(r.Context()).ID, "contest_id", c.ID, "flag_id", flagID, "state", req.State)
		httpx.WriteJSON(w, http.StatusOK, out)
	}
}

// SetExamPanelMode is PUT /api/admin/contests/{id}/exam/panel-mode.
func (d *Handlers) SetExamPanelMode(w http.ResponseWriter, r *http.Request) {
	c, ok := d.OrganisedContest(w, r)
	if !ok {
		return
	}
	var req struct {
		PanelMode string `json:"panel_mode"`
		Reason    string `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	err := d.Contests.SetPanelMode(r.Context(), c, req.PanelMode, req.Reason, actor(r))
	if errors.Is(err, ErrNotExam) {
		httpx.WriteError(w, http.StatusConflict, "not_exam", err.Error())
		return
	}
	if err == nil {
		d.Contests.publish(r.Context(), c, false, EventContest, map[string]any{"contest": c.Slug, "contest_id": c.ID})
	}
	d.examDone(w, r, c, 0, AuditExamPanelMode, err)
}
