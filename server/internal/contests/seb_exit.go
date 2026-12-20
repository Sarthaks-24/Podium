// File seb_exit.go is how a student leaves Safe Exam Browser: a plain exit
// once the exam is over, or a mid-exam exit with a per-student PIN that staff
// read out (PLAN stage D, V300-57). The server never sees the quit itself, so
// a PIN exit only starts a 90 second pending window and rotates the PIN.

package contests

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/httpx"
	"github.com/Sarthaks-24/podium/internal/seb"
)

// AuditSEBExitPINReveal records staff reading a student's exit PIN (no PIN in the row).
const AuditSEBExitPINReveal = "seb_exit_pin_reveal"

// Exit states kept in seb_students.exit_state (V300-57).
const (
	SEBExitNone     = "none"
	SEBExitPending  = "pending"
	SEBExitConsumed = "consumed"
)

// ErrNoExitPIN means the student has no exit PIN: they never signed in to Safe
// Exam Browser, or the contest's secrets are cleared.
var ErrNoExitPIN = errors.New("This student has no exit PIN. Ask room staff.")

// ErrExitPINWrong answers a wrong exit PIN.
var ErrExitPINWrong = errors.New("That exit PIN is not right. Ask room staff for the current one.")

// ExitBlockedError answers an exit attempt made while the PIN guess delay runs.
type ExitBlockedError struct{ RetryAfter time.Duration }

func (e *ExitBlockedError) Error() string {
	return fmt.Sprintf("Too many wrong PINs. Wait %d seconds, or ask room staff.", int((e.RetryAfter+time.Second-1)/time.Second))
}

// SEBExitInfo is what the exit box needs to know before it asks for anything.
type SEBExitInfo struct {
	// Plain is true when no PIN is needed: the student submitted, their time is
	// up or the contest is over (step 10, V300-66).
	Plain bool `json:"plain"`
	// State is none, pending or consumed. A pending exit older than
	// seb.PendingExitTTL reads as none: the prompt was cancelled.
	State       string `json:"state"`
	BlockedForS int    `json:"blocked_for_s"`
	SecretsGone bool   `json:"secrets_gone"`
}

// SEBExitOut is the answer to a good exit request: the URL to send Safe Exam
// Browser to. It is secret and appears in no other student response.
type SEBExitOut struct {
	QuitURL string `json:"quit_url"`
	Plain   bool   `json:"plain"`
}

// sebStudentLoginTx makes the student's row on first sign-in (with their first
// PIN) and applies what a new sign-in means for the exit state: a sign-in while
// an exit is pending completes it and rotates the PIN (V300-57). Any other
// sign-in just clears an old consumed state. cost says the caller decided this
// relaunch uses one reconnect (V300-85).
func sebStudentLoginTx(ctx context.Context, tx *sql.Tx, c *Contest, userID int64, now time.Time, cost bool) error {
	pin, err := seb.GeneratePIN(c.SEBSettings.ExitPINFormat)
	if err != nil {
		return err
	}
	nowMS := now.UnixMilli()
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO seb_students (contest_id, user_id, exit_pin) VALUES (?, ?, ?)`, c.ID, userID, pin); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE seb_students SET exit_state = 'none' WHERE contest_id = ? AND user_id = ? AND exit_state = 'consumed'`, c.ID, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE seb_students SET exit_state = 'consumed', pending_at = NULL, exit_pin = ?
		WHERE contest_id = ? AND user_id = ? AND exit_state = 'pending' AND pending_at > ?`,
		pin, c.ID, userID, nowMS-seb.PendingExitTTL.Milliseconds()); err != nil {
		return err
	}
	// An older pending exit was a cancelled prompt and costs nothing.
	if _, err = tx.ExecContext(ctx, `UPDATE seb_students SET exit_state = 'none', pending_at = NULL WHERE contest_id = ? AND user_id = ? AND exit_state = 'pending'`, c.ID, userID); err != nil {
		return err
	}
	if !cost {
		return nil
	}
	_, err = tx.ExecContext(ctx, `UPDATE seb_students SET reconnects_used = reconnects_used + 1 WHERE contest_id = ? AND user_id = ?`, c.ID, userID)
	return err
}

func (s *Service) sebExitPlain(ctx context.Context, c *Contest, userID int64) (bool, error) {
	st, err := s.StateAt(ctx, c, userID, s.now())
	if err != nil {
		return false, err
	}
	return st.Over, nil
}

// SEBExitInfoFor reports the exit mode and state for the student's exit box.
func (s *Service) SEBExitInfoFor(ctx context.Context, c *Contest, userID int64) (SEBExitInfo, error) {
	plain, err := s.sebExitPlain(ctx, c, userID)
	if err != nil {
		return SEBExitInfo{}, err
	}
	out := SEBExitInfo{Plain: plain, State: SEBExitNone}
	nowMS := s.now().UnixMilli()
	var state string
	var pendingAt, blocked sql.NullInt64
	err = s.DB.QueryRowContext(ctx, `SELECT exit_state, pending_at, pin_blocked_until FROM seb_students WHERE contest_id = ? AND user_id = ?`, c.ID, userID).
		Scan(&state, &pendingAt, &blocked)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if err == nil {
		out.State = state
		if state == SEBExitPending && pendingAt.Int64 <= nowMS-seb.PendingExitTTL.Milliseconds() {
			out.State = SEBExitNone
		}
		if blocked.Valid && blocked.Int64 > nowMS {
			out.BlockedForS = int((blocked.Int64 - nowMS + 999) / 1000)
		}
	}
	return out, nil
}

// SEBExit checks a student's exit request. After the exam is over (plain) it
// needs no PIN and changes nothing. Mid-exam it checks pin with one
// conditional UPDATE that starts a pending exit and issues a new PIN; a wrong
// PIN counts toward seb.PINGuessLimit per seb.PINGuessWindow and then costs
// seb.PINGuessDelay, all kept in the row so a restart does not reset it.
func (s *Service) SEBExit(ctx context.Context, c *Contest, userID int64, pin, baseURL string) (SEBExitOut, error) {
	cfg, ok, err := s.SEBConfig(ctx, c, baseURL)
	if err != nil {
		return SEBExitOut{}, err
	}
	if !ok {
		return SEBExitOut{}, ErrSEBSecretCleared
	}
	quit, err := seb.QuitURL(baseURL, cfg.QuitPath)
	if err != nil {
		return SEBExitOut{}, err
	}
	plain, err := s.sebExitPlain(ctx, c, userID)
	if err != nil {
		return SEBExitOut{}, err
	}
	if plain {
		return SEBExitOut{QuitURL: quit, Plain: true}, nil
	}
	pin = strings.ToUpper(strings.TrimSpace(pin))
	newPIN, err := seb.GeneratePIN(c.SEBSettings.ExitPINFormat)
	if err != nil {
		return SEBExitOut{}, err
	}
	now := s.now()
	nowMS := now.UnixMilli()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return SEBExitOut{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE seb_students SET exit_pin = ?, exit_state = 'pending', pending_at = ?, pin_guesses = 0, pin_window_start = NULL, pin_blocked_until = NULL
		WHERE contest_id = ? AND user_id = ? AND exit_pin = ? AND (pin_blocked_until IS NULL OR pin_blocked_until <= ?)`,
		newPIN, nowMS, c.ID, userID, pin, nowMS)
	if err != nil {
		return SEBExitOut{}, err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		if err := tx.Commit(); err != nil {
			return SEBExitOut{}, err
		}
		return SEBExitOut{QuitURL: quit}, nil
	}
	var guesses int
	var windowStart, blocked sql.NullInt64
	var have sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT exit_pin, pin_guesses, pin_window_start, pin_blocked_until FROM seb_students WHERE contest_id = ? AND user_id = ?`, c.ID, userID).
		Scan(&have, &guesses, &windowStart, &blocked)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !have.Valid) {
		return SEBExitOut{}, ErrNoExitPIN
	}
	if err != nil {
		return SEBExitOut{}, err
	}
	if blocked.Valid && blocked.Int64 > nowMS {
		return SEBExitOut{}, &ExitBlockedError{RetryAfter: time.Duration(blocked.Int64-nowMS) * time.Millisecond}
	}
	if !windowStart.Valid || nowMS-windowStart.Int64 > seb.PINGuessWindow.Milliseconds() {
		windowStart, guesses = sql.NullInt64{Int64: nowMS, Valid: true}, 0
	}
	guesses++
	var blockedErr error
	if guesses >= seb.PINGuessLimit {
		until := nowMS + seb.PINGuessDelay.Milliseconds()
		blocked = sql.NullInt64{Int64: until, Valid: true}
		guesses, windowStart = 0, sql.NullInt64{}
		blockedErr = &ExitBlockedError{RetryAfter: seb.PINGuessDelay}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE seb_students SET pin_guesses = ?, pin_window_start = ?, pin_blocked_until = ? WHERE contest_id = ? AND user_id = ?`,
		guesses, windowStart, blocked, c.ID, userID); err != nil {
		return SEBExitOut{}, err
	}
	if err := tx.Commit(); err != nil {
		return SEBExitOut{}, err
	}
	if blockedErr != nil {
		return SEBExitOut{}, blockedErr
	}
	return SEBExitOut{}, ErrExitPINWrong
}

// RevealSEBExitPIN returns the student's current exit PIN to staff, clears any
// guess delay and writes an audit row without the PIN in it.
func (s *Service) RevealSEBExitPIN(ctx context.Context, c *Contest, userID int64, by Actor) (string, error) {
	var pin string
	err := s.audited(ctx, c.ID, by, AuditSEBExitPINReveal, func(tx *sql.Tx) (any, bool, error) {
		var p sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT exit_pin FROM seb_students WHERE contest_id = ? AND user_id = ?`, c.ID, userID).Scan(&p)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && !p.Valid) {
			return nil, false, ErrNoExitPIN
		}
		if err != nil {
			return nil, false, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE seb_students SET pin_guesses = 0, pin_window_start = NULL, pin_blocked_until = NULL WHERE contest_id = ? AND user_id = ?`, c.ID, userID); err != nil {
			return nil, false, err
		}
		pin = p.String
		return map[string]any{"user_id": userID}, true, nil
	})
	return pin, err
}

// GetSEBExit is GET /api/contests/{slug}/seb/exit.
func (d *Handlers) GetSEBExit(w http.ResponseWriter, r *http.Request) {
	c, u, ok := d.sebExitContest(w, r)
	if !ok {
		return
	}
	info, err := d.Contests.SEBExitInfoFor(r.Context(), c, u.ID)
	if err != nil {
		d.contestError(w, r, err)
		return
	}
	if _, found, err := d.Contests.SEBConfig(r.Context(), c, strings.TrimRight(d.BaseURL, "/")); err == nil {
		info.SecretsGone = !found
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, info)
}

// PostSEBExit is POST /api/contests/{slug}/seb/exit with {"pin": "..."}.
func (d *Handlers) PostSEBExit(w http.ResponseWriter, r *http.Request) {
	c, u, ok := d.sebExitContest(w, r)
	if !ok {
		return
	}
	var req struct {
		PIN string `json:"pin"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	out, err := d.Contests.SEBExit(r.Context(), c, u.ID, req.PIN, strings.TrimRight(d.BaseURL, "/"))
	var blocked *ExitBlockedError
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.As(err, &blocked):
		w.Header().Set("Retry-After", fmt.Sprint(int((blocked.RetryAfter+time.Second-1)/time.Second)))
		httpx.WriteError(w, http.StatusTooManyRequests, "exit_pin_blocked", err.Error())
	case errors.Is(err, ErrExitPINWrong):
		httpx.WriteError(w, http.StatusForbidden, "exit_pin_wrong", err.Error())
	case errors.Is(err, ErrNoExitPIN):
		httpx.WriteError(w, http.StatusConflict, "no_exit_pin", err.Error())
	case err != nil:
		d.contestError(w, r, err)
	default:
		httpx.WriteJSON(w, http.StatusOK, out)
	}
}

// sebExitContest loads the contest and signed-in student for the exit routes.
func (d *Handlers) sebExitContest(w http.ResponseWriter, r *http.Request) (*Contest, auth.User, bool) {
	c, err := d.Contests.GetBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || !c.SEBRequired {
		d.contestError(w, r, ErrNotFound)
		return nil, auth.User{}, false
	}
	return c, auth.UserFrom(r.Context()), true
}

// RevealSEBExitPIN is POST /api/admin/contests/{id}/seb/{user}/exit-pin/reveal.
func (d *Handlers) RevealSEBExitPIN(w http.ResponseWriter, r *http.Request) {
	c, userID, ok := d.examUser(w, r)
	if !ok {
		return
	}
	pin, err := d.Contests.RevealSEBExitPIN(r.Context(), c, userID, actor(r))
	switch {
	case errors.Is(err, ErrNoExitPIN):
		httpx.WriteError(w, http.StatusNotFound, "no_exit_pin", err.Error())
	case err != nil:
		d.contestError(w, r, err)
	default:
		w.Header().Set("Cache-Control", "no-store")
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"pin": pin, "visible_for_s": int(seb.RevealWindow / time.Second)})
	}
}
