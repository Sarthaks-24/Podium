package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/httpx"
	"github.com/Sarthaks-24/podium/internal/points"
)

// This file is the only place in the package that names the points package
// (the separation test enforces it). It builds the points service from the
// services the server already has and mounts the points routes.

// pointsService builds a points service for reading and for owner edits. The
// sweep that writes awards is started by the server's start-up code with its
// own value, because it keeps state between runs.
func (d Deps) pointsService() *points.Service {
	s := &points.Service{DB: d.DB, Log: d.Log, Now: d.now}
	if d.Contests != nil {
		s.Contests = d.Contests
	}
	return s
}

// pointsRoutes mounts the contest points routes. While points are switched
// off every one of them answers 404 as if the feature did not exist, the
// student's own page included, with one exception: the owner's switch itself
// (GET and PUT /api/admin/points/settings), which must stay reachable so
// points can be switched on again.
func (d Deps) pointsRoutes(mux *http.ServeMux, admin, owner func(http.HandlerFunc) http.HandlerFunc) {
	svc := d.pointsService()
	// gated runs h only while points are on.
	gated := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			on, err := svc.On(r.Context())
			if err != nil {
				d.internalError(w, r, err)
				return
			}
			if !on {
				httpx.WriteError(w, http.StatusNotFound, "not_found", "This API route does not exist.")
				return
			}
			h(w, r)
		}
	}
	student := func(h http.HandlerFunc) http.HandlerFunc { return d.requireRole(auth.Student, gated(h)) }
	mux.HandleFunc("GET /api/points/me", student(d.pointsMe(svc)))
	mux.HandleFunc("GET /api/points/leaderboard", student(d.limitReads(d.pointsLeaderboard(svc))))
	mux.HandleFunc("PUT /api/admin/points/leaderboard", admin(gated(d.setPointsLeaderboard(svc))))
	mux.HandleFunc("GET /api/admin/points/players", admin(gated(d.limitReads(d.pointsPlayers(svc)))))
	mux.HandleFunc("PUT /api/admin/points/{user}", owner(gated(d.setPointsTotal(svc))))
	mux.HandleFunc("GET /api/admin/points/settings", admin(d.pointsSettings(svc)))
	mux.HandleFunc("PUT /api/admin/points/settings", owner(d.setPointsSettings(svc)))
}

// pointsMe is the signed-in student's total, awards and adjustments.
func (d Deps) pointsMe(svc *points.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me, err := svc.Me(r.Context(), auth.UserFrom(r.Context()).ID)
		if err != nil {
			d.internalError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, me)
	}
}

// pointsLeaderboard is the public list. Students get 404 while the owner
// keeps it hidden; admins and the owner always see it, to check it first.
func (d Deps) pointsLeaderboard(svc *points.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFrom(r.Context())
		shown, err := svc.LeaderboardShown(r.Context())
		if err != nil {
			d.internalError(w, r, err)
			return
		}
		if !shown && !u.Role.AtLeast(auth.Admin) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "This API route does not exist.")
			return
		}
		b, err := svc.Leaderboard(r.Context(), u.ID)
		if err != nil {
			d.internalError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"shown": shown, "rows": b.Rows, "me": b.Me})
	}
}

// setPointsLeaderboard shows or hides the leaderboard from students.
func (d Deps) setPointsLeaderboard(svc *points.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Shown *bool `json:"shown"`
		}
		if !httpx.DecodeJSON(w, r, &req) {
			return
		}
		if req.Shown == nil {
			httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Send shown as true or false.")
			return
		}
		if err := svc.SetLeaderboardShown(r.Context(), *req.Shown); err != nil {
			d.internalError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"shown": *req.Shown})
	}
}

// pointsPlayers lists every student with their points.
func (d Deps) pointsPlayers(svc *points.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := svc.Players(r.Context())
		if err != nil {
			d.internalError(w, r, err)
			return
		}
		if list == nil {
			list = []points.Player{}
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"players": list})
	}
}

// setPointsTotal sets one student's total, with a reason, as the owner.
func (d Deps) setPointsTotal(svc *points.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("user"), 10, 64)
		if err != nil || id <= 0 {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such student.")
			return
		}
		var req struct {
			Total  *int   `json:"total"`
			Reason string `json:"reason"`
		}
		if !httpx.DecodeJSON(w, r, &req) {
			return
		}
		if req.Total == nil {
			httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Send the new total as a whole number of 0 or more, and a reason.")
			return
		}
		ch, err := svc.SetTotal(r.Context(), id, *req.Total, req.Reason)
		switch {
		case errors.Is(err, points.ErrNotStudent):
			httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such student.")
		case errors.Is(err, points.ErrNegativeTotal), errors.Is(err, points.ErrReasonNeeded), errors.Is(err, points.ErrReasonTooLong):
			httpx.WriteError(w, http.StatusBadRequest, "bad_request", err.Error())
		case err != nil:
			d.internalError(w, r, err)
		default:
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"user_id": id, "before": ch.Before, "total": ch.After})
		}
	}
}

// pointsSettings reads the two switches. It answers while points are off.
func (d Deps) pointsSettings(svc *points.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		on, err := svc.On(r.Context())
		if err != nil {
			d.internalError(w, r, err)
			return
		}
		shown, err := svc.LeaderboardShown(r.Context())
		if err != nil {
			d.internalError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"points_on": on, "leaderboard_shown": shown})
	}
}

// setPointsSettings switches contest points on or off. It answers while
// points are off, or they could never be switched on again.
func (d Deps) setPointsSettings(svc *points.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			PointsOn *bool `json:"points_on"`
		}
		if !httpx.DecodeJSON(w, r, &req) {
			return
		}
		if req.PointsOn == nil {
			httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Send points_on as true or false.")
			return
		}
		if err := svc.SetOn(r.Context(), *req.PointsOn); err != nil {
			d.internalError(w, r, err)
			return
		}
		d.pointsSettings(svc)(w, r)
	}
}
