package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/contests"
	"github.com/Sarthaks-24/podium/internal/httpx"
)

// hasSEBExamSession reports whether the caller's session is the contest-scoped
// SEB exam session for contestID that a run password login mints (V300-62,
// V300-63).
func hasSEBExamSession(u auth.User, contestID int64) bool {
	return u.ScopeContestID != 0 && u.ScopeContestID == contestID
}

// requireSEB gates student exam routes on contests that require Safe Exam
// Browser (V300-62). Non-SEB contests, contest managers, contests whose window
// has ended for the student (or where they are banned), open Turn off SEB or
// browser mode waivers, and a matching exam session pass; everyone else gets
// 403 seb_required.
func (d Deps) requireSEB(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if d.Contests == nil {
			next(w, r)
			return
		}
		c, err := d.Contests.GetBySlug(r.Context(), r.PathValue("slug"))
		if errors.Is(err, contests.ErrNotFound) {
			next(w, r)
			return
		}
		if err != nil {
			d.internalError(w, r, err)
			return
		}
		u := auth.UserFrom(r.Context())
		access, err := d.Contests.AccessFor(r.Context(), c, contests.Viewer{UserID: u.ID, Email: u.Email, Role: u.Role})
		if errors.Is(err, contests.ErrNotFound) {
			next(w, r)
			return
		}
		if err != nil {
			d.internalError(w, r, err)
			return
		}
		if access != contests.AccessParticipate || !c.SEBRequired {
			next(w, r)
			return
		}
		now := time.Now()
		if d.Contests.Now != nil {
			now = d.Contests.Now()
		}
		st, err := d.Contests.StateAt(r.Context(), c, u.ID, now)
		if err != nil {
			d.internalError(w, r, err)
			return
		}
		// Let the downstream handler answer banned or real time-up/practice cases.
		// An early end while the student's window is still open stays behind the
		// SEB gate so a normal browser tab cannot read statements or save drafts.
		if st.Ban != nil || !now.Before(st.Window.Ends) {
			next(w, r)
			return
		}
		waived, err := d.Contests.SEBWaived(r.Context(), c.ID, u.ID)
		if err != nil {
			d.internalError(w, r, err)
			return
		}
		if waived || hasSEBExamSession(u, c.ID) {
			next(w, r)
			return
		}
		httpx.WriteError(w, http.StatusForbidden, "seb_required", "This contest runs in Safe Exam Browser.")
	}
}
