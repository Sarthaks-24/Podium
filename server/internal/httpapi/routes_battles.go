package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/battles"
	"github.com/Sarthaks-24/podium/internal/contests"
	"github.com/Sarthaks-24/podium/internal/httpx"
	"github.com/Sarthaks-24/podium/internal/problems"
)

// This file is the only place in the package that names the battles
// package (the separation test enforces it). It mounts the battle routes,
// builds the battles service from the services the server already has, and
// hands contests the one-method note interface.

// contestPins adapts the contests service to battles.PinChecker: a problem
// is pinned when a contest that is not over for everyone holds it.
type contestPins struct{ c *contests.Service }

func (p contestPins) PinnedInOpenContest(ctx context.Context, problemID int64) (bool, error) {
	if p.c == nil {
		return false, nil
	}
	return p.c.PinnedInOpenContest(ctx, problemID, 0)
}

// battleService builds the battles service.
func (d Deps) battleService() *battles.Service {
	return &battles.Service{DB: d.DB, Pins: contestPins{d.Contests}, Now: d.now}
}

// battleRoutes mounts the battle routes of stage C. The student routes
// answer 404 while the battles switch is off, so a switched-off server looks
// as if the feature does not exist. The organiser routes tag problems and
// read the pool whatever the switch says, so a bank can be prepared first.
func (d Deps) battleRoutes(mux *http.ServeMux, svc *battles.Service, organiser func(http.HandlerFunc) http.HandlerFunc) {
	student := func(h http.HandlerFunc) http.HandlerFunc {
		return d.requireRole(auth.Student, func(w http.ResponseWriter, r *http.Request) {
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
		})
	}
	mux.HandleFunc("GET /api/battles/topics", student(d.battleTopics))
	mux.HandleFunc("GET /api/battles/pool", student(d.limitReads(d.battlePool(svc))))
	mux.HandleFunc("GET /api/admin/problems/battle-pool", organiser(d.limitReads(d.battlePool(svc))))
	mux.HandleFunc("PUT /api/admin/problems/{id}/battle", organiser(d.setProblemBattle))
	mux.HandleFunc("GET /api/battles/me/name", student(d.battleName(svc)))
	mux.HandleFunc("PUT /api/battles/me/name", student(d.setBattleName(svc)))
	// The admin routes work whatever the switch says, so an owner can turn
	// battles on and staff can manage people while they are off.
	admin := func(h http.HandlerFunc) http.HandlerFunc { return d.requireRole(auth.Admin, h) }
	owner := func(h http.HandlerFunc) http.HandlerFunc { return d.requireRole(auth.Owner, h) }
	mux.HandleFunc("GET /api/admin/battles/settings", admin(d.battleSettings(svc)))
	mux.HandleFunc("PUT /api/admin/battles/settings", owner(d.setBattleSettings(svc)))
	mux.HandleFunc("PUT /api/admin/battles/blocks/{user}", admin(d.blockStudent(svc)))
	mux.HandleFunc("DELETE /api/admin/battles/blocks/{user}", admin(d.unblockStudent(svc)))
	mux.HandleFunc("POST /api/admin/battles/names/{user}/reset", admin(d.resetBattleName(svc)))
}

// battleTopics lists the fixed topic list.
func (d Deps) battleTopics(w http.ResponseWriter, r *http.Request) {
	type topic struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	out := make([]topic, len(battles.Topics))
	for i, t := range battles.Topics {
		out[i] = topic{t.ID, t.Name}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"topics": out})
}

// battlePool answers with the counts of eligible problems by topic and
// difficulty. It names no problem, so students learn nothing about the bank.
func (d Deps) battlePool(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pool, err := svc.Pool(r.Context())
		if err != nil {
			d.internalError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, pool)
	}
}

// setProblemBattle sets a problem's "Allowed in battles" flag and topics. It
// lives here, not in the problems package, because the topic list belongs
// to battles and problems must not import it. It calls the problems store
// for the write, which touches only those two columns.
func (d Deps) setProblemBattle(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req struct {
		Allowed bool     `json:"allowed"`
		Topics  []string `json:"topics"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	fields := problems.FieldErrors{}
	seen := map[string]bool{}
	topics := []string{}
	for _, t := range req.Topics {
		if !battles.ValidTopic(t) {
			fields["topics"] = "Choose topics from the list."
			break
		}
		if !seen[t] {
			seen[t] = true
			topics = append(topics, t)
		}
	}
	if req.Allowed && len(topics) == 0 && fields["topics"] == "" {
		fields["topics"] = "Choose at least one topic before allowing the problem in battles."
	}
	if len(fields) > 0 {
		problems.WriteError(d.Log, w, r, fields)
		return
	}
	if err := d.Problems.SetBattle(r.Context(), id, req.Allowed, topics); err != nil {
		problems.WriteError(d.Log, w, r, err)
		return
	}
	d.Log.Info("problem battle flag set", "by", auth.UserFrom(r.Context()).ID, "problem_id", id, "allowed", req.Allowed, "topics", len(topics))
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"id": id, "battle_allowed": req.Allowed, "battle_topics": topics})
}

// pathID reads the problem id of the route, answering 404 for one that
// names nothing.
func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such problem.")
		return 0, false
	}
	return id, true
}

// battleError writes a name rule error as its status and message.
func (d Deps) battleError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, battles.ErrNameTaken):
		httpx.WriteError(w, http.StatusConflict, "name_taken", err.Error())
	case errors.Is(err, battles.ErrNameInvalid), errors.Is(err, battles.ErrNameNotAllowed), errors.Is(err, battles.ErrPlayersMax):
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", err.Error())
	case errors.Is(err, battles.ErrNoStudent):
		httpx.WriteError(w, http.StatusNotFound, "not_found", err.Error())
	default:
		d.internalError(w, r, err)
	}
}

// battleName is GET /api/battles/me/name: the student's battle name, made
// on first use. Staff have none, so they get 404.
func (d Deps) battleName(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name, err := svc.Name(r.Context(), auth.UserFrom(r.Context()).ID)
		if err != nil {
			d.battleError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"name": name})
	}
}

// setBattleName is PUT /api/battles/me/name.
func (d Deps) setBattleName(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name string `json:"name"`
		}
		if !httpx.DecodeJSON(w, r, &req) {
			return
		}
		name, err := svc.SetName(r.Context(), auth.UserFrom(r.Context()).ID, req.Name)
		if err != nil {
			d.battleError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"name": name})
	}
}

// battleSettings is GET /api/admin/battles/settings.
func (d Deps) battleSettings(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, err := svc.Settings(r.Context())
		if err != nil {
			d.internalError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, s)
	}
}

// setBattleSettings is PUT /api/admin/battles/settings: a partial update of
// on, players_max and during_contest. The leaderboard switch has its own
// route (stage G), so it is refused here.
func (d Deps) setBattleSettings(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p battles.SettingsPatch
		if !httpx.DecodeJSON(w, r, &p) {
			return
		}
		s, err := svc.SetSettings(r.Context(), p)
		if err != nil {
			d.battleError(w, r, err)
			return
		}
		d.Log.Info("battle settings changed", "by", auth.UserFrom(r.Context()).ID)
		httpx.WriteJSON(w, http.StatusOK, s)
	}
}

// userPathID reads the {user} id of a route, answering 404 for one that
// names no student.
func userPathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("user"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", battles.ErrNoStudent.Error())
		return 0, false
	}
	return id, true
}

// blockStudent is PUT /api/admin/battles/blocks/{user}.
func (d Deps) blockStudent(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := userPathID(w, r)
		if !ok {
			return
		}
		var req struct {
			Reason string `json:"reason"`
		}
		if !httpx.DecodeJSON(w, r, &req) {
			return
		}
		if err := svc.Block(r.Context(), id, req.Reason); err != nil {
			d.battleError(w, r, err)
			return
		}
		d.Log.Info("battle block set", "by", auth.UserFrom(r.Context()).ID, "user_id", id)
		httpx.WriteJSON(w, http.StatusOK, map[string]bool{"blocked": true})
	}
}

// unblockStudent is DELETE /api/admin/battles/blocks/{user}.
func (d Deps) unblockStudent(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := userPathID(w, r)
		if !ok {
			return
		}
		if err := svc.Unblock(r.Context(), id); err != nil {
			d.battleError(w, r, err)
			return
		}
		d.Log.Info("battle block removed", "by", auth.UserFrom(r.Context()).ID, "user_id", id)
		httpx.WriteJSON(w, http.StatusOK, map[string]bool{"blocked": false})
	}
}

// resetBattleName is POST /api/admin/battles/names/{user}/reset.
func (d Deps) resetBattleName(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := userPathID(w, r)
		if !ok {
			return
		}
		name, err := svc.ResetName(r.Context(), id)
		if err != nil {
			d.battleError(w, r, err)
			return
		}
		d.Log.Info("battle name reset", "by", auth.UserFrom(r.Context()).ID, "user_id", id)
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"name": name})
	}
}
