package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/contests"
	"github.com/Sarthaks-24/podium/internal/httpx"
)

// bansRoutes mounts the ban routes. Staff reach them; what a person may do
// depends on the role: an organiser only bans, lifts and lists in contests
// they organise, an admin or owner at every scope (auth enforces who may
// ban staff). Every id comes from the path or body and is checked here
// against the caller, never taken as given.
func (d Deps) bansRoutes(mux *http.ServeMux, organiser func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/admin/bans", organiser(d.limitReads(d.listBans)))
	mux.HandleFunc("POST /api/admin/bans", organiser(d.makeBan))
	mux.HandleFunc("POST /api/admin/bans/{id}/lift", organiser(d.liftBan))
}

func banActor(u auth.User) auth.Actor { return auth.Actor{ID: u.ID, Email: u.Email, Role: u.Role} }

// managesContest reports whether the caller may manage the contest: admins
// and owners always, an organiser when they organise it.
func (d Deps) managesContest(ctx context.Context, u auth.User, contestID int64) (bool, error) {
	if u.Role == auth.Admin || u.Role == auth.Owner {
		return true, nil
	}
	if d.Contests == nil {
		return false, nil
	}
	c, err := d.Contests.Get(ctx, contestID)
	if errors.Is(err, contests.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	a, err := d.Contests.AccessFor(ctx, c, contests.Viewer{UserID: u.ID, Email: u.Email, Role: u.Role})
	if errors.Is(err, contests.ErrNotFound) {
		return false, nil
	}
	return a == contests.AccessManage, err
}

func (d Deps) scopeNotAllowed(w http.ResponseWriter, u auth.User) {
	msg := "You cannot ban or lift a ban at this scope."
	if u.Role == auth.Organiser {
		msg = "An organiser can only ban someone from a contest they organise."
	}
	httpx.WriteError(w, http.StatusForbidden, "scope_not_allowed", msg)
}

// banError writes an auth ban error with the codes of docs/API.md.
func (d Deps) banError(w http.ResponseWriter, r *http.Request, err error) {
	var ce *auth.ChangeError
	if errors.As(err, &ce) {
		switch ce.Kind {
		case "no_account":
			httpx.WriteError(w, http.StatusNotFound, "no_account", ce.Message)
			return
		case "already_banned":
			httpx.WriteError(w, http.StatusConflict, "already_banned", ce.Message)
			return
		}
	}
	auth.WriteChangeError(d.Log, w, r, err)
}

// listBans is GET /api/admin/bans. An organiser sees contest bans of the
// contests they organise.
func (d Deps) listBans(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFrom(r.Context())
	f := auth.BanFilter{Scope: r.URL.Query().Get("scope"), ActiveOnly: r.URL.Query().Get("active") == "1"}
	if v := r.URL.Query().Get("contest_id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			httpx.WriteError(w, http.StatusBadRequest, "bad_request", "The contest id must be a number.")
			return
		}
		f.ContestID = id
	}
	bans, err := d.Auth.ListBans(r.Context(), f, banActor(u))
	if err != nil {
		d.banError(w, r, err)
		return
	}
	if u.Role == auth.Organiser {
		mine := map[int64]bool{}
		kept := bans[:0]
		for _, b := range bans {
			if b.ContestID == nil {
				continue
			}
			ok, seen := mine[*b.ContestID]
			if !seen {
				if ok, err = d.managesContest(r.Context(), u, *b.ContestID); err != nil {
					httpx.InternalError(d.Log, w, r, err)
					return
				}
				mine[*b.ContestID] = ok
			}
			if ok {
				kept = append(kept, b)
			}
		}
		bans = kept
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"bans": bans})
}

// makeBan is POST /api/admin/bans.
func (d Deps) makeBan(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFrom(r.Context())
	var req struct {
		Email     string `json:"email"`
		Scope     string `json:"scope"`
		ContestID int64  `json:"contest_id"`
		Until     *int64 `json:"until"`
		Reason    string `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if u.Role == auth.Organiser && req.Scope != auth.BanContest {
		d.scopeNotAllowed(w, u)
		return
	}
	if req.Scope == auth.BanContest {
		if req.ContestID <= 0 {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "contest_required", "Choose the contest for a contest ban.")
			return
		}
		ok, err := d.managesContest(r.Context(), u, req.ContestID)
		if err != nil {
			httpx.InternalError(d.Log, w, r, err)
			return
		}
		if !ok {
			d.scopeNotAllowed(w, u)
			return
		}
	}
	b, err := d.Auth.Ban(r.Context(), auth.BanInput{Email: req.Email, Scope: req.Scope, ContestID: req.ContestID, Until: req.Until, Reason: req.Reason}, banActor(u))
	if err != nil {
		d.banError(w, r, err)
		return
	}
	d.recordContestBan(r.Context(), u, b, contests.AuditBan, b.Reason)
	d.nudgeBanned(b)
	httpx.WriteJSON(w, http.StatusCreated, b)
}

// recordContestBan writes the contest audit row of a contest-scope ban.
// The site audit row is already committed with the ban itself; this row
// follows it in a second write (the contests package owns its audit table),
// and a failure is logged, not shown, because the ban stands.
func (d Deps) recordContestBan(ctx context.Context, u auth.User, b *auth.Ban, action, reason string) {
	if b.ContestID == nil || d.Contests == nil {
		return
	}
	err := d.Contests.RecordBan(ctx, *b.ContestID, contests.Actor{ID: u.ID, Email: u.Email, Role: string(u.Role)}, action,
		map[string]any{"ban_id": b.ID, "user_id": b.UserID, "reason": reason})
	if err != nil && d.Log != nil {
		d.Log.Error("record contest ban audit", "error", err, "ban_id", b.ID)
	}
}

// liftBan is POST /api/admin/bans/{id}/lift.
func (d Deps) liftBan(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFrom(r.Context())
	id, ok := httpx.ParseID(r.PathValue("id"))
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such ban.")
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	b, err := d.Auth.GetBan(r.Context(), id)
	if err != nil {
		d.banError(w, r, err)
		return
	}
	if u.Role == auth.Organiser {
		if b.ContestID == nil {
			d.scopeNotAllowed(w, u)
			return
		}
		ok, err := d.managesContest(r.Context(), u, *b.ContestID)
		if err != nil {
			httpx.InternalError(d.Log, w, r, err)
			return
		}
		if !ok {
			d.scopeNotAllowed(w, u)
			return
		}
	}
	if !b.Live(d.now()) {
		httpx.WriteError(w, http.StatusConflict, "not_active", "This ban is already lifted or has ended.")
		return
	}
	if err := d.Auth.Lift(r.Context(), id, req.Reason, banActor(u)); err != nil {
		d.banError(w, r, err)
		return
	}
	d.recordContestBan(r.Context(), u, b, contests.AuditBanLifted, strings.TrimSpace(req.Reason))
	d.nudgeBanned(b)
	w.WriteHeader(http.StatusNoContent)
}

// nudgeBanned tells the student's open contest pages to reload, so a ban or a
// lift shows at once. A contest ban names its contest; a contests ban names
// none, which every contest page of that student takes as its own.
func (d Deps) nudgeBanned(b *auth.Ban) {
	if d.Hub == nil || (b.Scope != auth.BanContest && b.Scope != auth.BanContests) {
		return
	}
	v := map[string]any{}
	if b.ContestID != nil {
		v["contest"] = *b.ContestID
	}
	d.Hub.Publish(b.UserID, contests.EventContest, v)
}
