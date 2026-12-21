// File seb_exit.go is how a student leaves Safe Exam Browser once their exam
// is over (V300-90, V300-91). Mid-exam, a student leaves Safe Exam Browser
// only through SEB's own quit icon with the master code typed by staff; the
// quit URL is unreachable from the server until submit, time up or contest end.

package contests

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/httpx"
	"github.com/Sarthaks-24/podium/internal/seb"
)

// ErrSEBExitNotOver refuses a plain exit request while the student's exam is still running.
var ErrSEBExitNotOver = errors.New("You cannot leave Safe Exam Browser while the exam is running. Ask room staff if you must leave early.")

// SEBExitInfo reports whether the student can use the plain exit now.
type SEBExitInfo struct {
	// Plain is true after submit, time up or contest over (V300-66, V300-91).
	Plain       bool `json:"plain"`
	SecretsGone bool `json:"secrets_gone"`
}

// SEBExitOut is the answer to a plain exit request: the URL to send Safe Exam
// Browser to. It is secret and appears in no other student response.
type SEBExitOut struct {
	QuitURL string `json:"quit_url"`
	Plain   bool   `json:"plain"`
}

// sebStudentLoginTx makes the student's row on first sign-in and adds one to
// reconnects_used when cost says this relaunch uses a reconnect (V300-85).
func sebStudentLoginTx(ctx context.Context, tx *sql.Tx, c *Contest, userID int64, cost bool) error {
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO seb_students (contest_id, user_id) VALUES (?, ?)`, c.ID, userID); err != nil {
		return err
	}
	if !cost {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE seb_students SET reconnects_used = reconnects_used + 1 WHERE contest_id = ? AND user_id = ?`, c.ID, userID)
	return err
}

func (s *Service) sebExitPlain(ctx context.Context, c *Contest, userID int64) (bool, error) {
	now := s.now()
	st, err := s.StateAt(ctx, c, userID, now)
	if err != nil {
		return false, err
	}
	if st.Ban != nil {
		return false, nil
	}
	return !now.Before(st.Window.Ends) || st.EndedEarly, nil
}

// SEBExitInfoFor reports whether the plain exit is open for this student.
func (s *Service) SEBExitInfoFor(ctx context.Context, c *Contest, userID int64) (SEBExitInfo, error) {
	plain, err := s.sebExitPlain(ctx, c, userID)
	if err != nil {
		return SEBExitInfo{}, err
	}
	return SEBExitInfo{Plain: plain}, nil
}

// SEBExit returns the contest's quit URL only after the student's exam is over
// (submit, time up or contest end). Mid-exam it refuses with ErrSEBExitNotOver.
func (s *Service) SEBExit(ctx context.Context, c *Contest, userID int64, baseURL string) (SEBExitOut, error) {
	plain, err := s.sebExitPlain(ctx, c, userID)
	if err != nil {
		return SEBExitOut{}, err
	}
	if !plain {
		return SEBExitOut{}, ErrSEBExitNotOver
	}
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
	return SEBExitOut{QuitURL: quit, Plain: true}, nil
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

// PostSEBExit is POST /api/contests/{slug}/seb/exit.
func (d *Handlers) PostSEBExit(w http.ResponseWriter, r *http.Request) {
	c, u, ok := d.sebExitContest(w, r)
	if !ok {
		return
	}
	out, err := d.Contests.SEBExit(r.Context(), c, u.ID, strings.TrimRight(d.BaseURL, "/"))
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, ErrSEBExitNotOver):
		httpx.WriteError(w, http.StatusForbidden, "exam_not_over", err.Error())
	case err != nil:
		d.contestError(w, r, err)
	default:
		httpx.WriteJSON(w, http.StatusOK, out)
	}
}

// sebExitContest loads the contest and signed-in student for the exit routes,
// requiring participant access and a contest-scoped SEB exam session (never a
// normal browser, even with a browser-mode waiver or after the contest ends).
func (d *Handlers) sebExitContest(w http.ResponseWriter, r *http.Request) (*Contest, auth.User, bool) {
	c, access, ok := d.studentContest(w, r)
	if !ok {
		return nil, auth.User{}, false
	}
	if !c.SEBRequired || access != AccessParticipate {
		d.contestError(w, r, ErrNotFound)
		return nil, auth.User{}, false
	}
	u := auth.UserFrom(r.Context())
	if u.ScopeContestID == 0 || u.ScopeContestID != c.ID {
		httpx.WriteError(w, http.StatusForbidden, "seb_required", "This contest runs in Safe Exam Browser.")
		return nil, auth.User{}, false
	}
	return c, u, true
}
