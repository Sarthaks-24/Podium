package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/battles"
	"github.com/Sarthaks-24/podium/internal/contests"
	"github.com/Sarthaks-24/podium/internal/events"
	"github.com/Sarthaks-24/podium/internal/httpx"
	"github.com/Sarthaks-24/podium/internal/jobs"
	"github.com/Sarthaks-24/podium/internal/problems"
	"github.com/Sarthaks-24/podium/internal/submissions"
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

// contestGate adapts the contests clock and tables to battles.ContestGate.
// A contest is in progress when it is published, not archived, started, and
// its contest_final.final_at is still ahead: the test the judge claim code
// uses.
type contestGate struct {
	db  *sql.DB
	now func() time.Time
}

func (g contestGate) ContestInProgress(ctx context.Context) (bool, error) {
	ms := g.now().UnixMilli()
	var live bool
	err := g.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM contests c JOIN contest_final f ON f.contest_id = c.id
		WHERE c.published = 1 AND c.archived = 0 AND c.starts_at <= ? AND f.final_at > ?)`, ms, ms).Scan(&live)
	return live, err
}

// BattleService is the battles service. The alias lets Deps hold one without
// httpapi.go importing the battles package (internal/separation).
type BattleService = *battles.Service

// NewBattleService builds the battles service from the database and the
// contests service. wire.go uses it for the battle sweep, so the sweep and
// the routes see the same seams.
func NewBattleService(db *sql.DB, c *contests.Service, j *jobs.Service, p *problems.Service, hub *events.Hub) *battles.Service {
	now := time.Now
	if c != nil {
		now = c.Clock
	}
	svc := &battles.Service{DB: db, Pins: contestPins{c}, Contests: contestGate{db, now}, Now: now, Jobs: j, Problems: p}
	if hub != nil {
		svc.Hub = hub
	}
	return svc
}

// BattleKinds are the job Kinds of battle Submits and Runs, to register in
// the queue under their handler names. Their report checks are the ones
// ordinary submissions use. wire.go and the test site build the queue with
// them.
func BattleKinds(now func() time.Time) map[string]jobs.Kind {
	return map[string]jobs.Kind{
		battles.HandlerSubmit: battles.SubmitKind{Base: submissions.SubmitKind{Now: now}, Now: now},
		battles.HandlerRun:    battles.RunKind{Base: submissions.RunKind{Now: now}, Now: now},
	}
}

// battleService is the battles service the server built, or a new one when
// Deps has none. The sweep and the routes must share one, because the
// per-room limit on live snapshots lives in it.
func (d Deps) battleService() *battles.Service {
	if d.Battles != nil {
		return d.Battles
	}
	return NewBattleService(d.DB, d.Contests, d.queue(), d.Problems, d.Hub)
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
	d.roomRoutes(mux, svc, student)
	// The admin routes work whatever the switch says, so an owner can turn
	// battles on and staff can manage people while they are off.
	admin := func(h http.HandlerFunc) http.HandlerFunc { return d.requireRole(auth.Admin, h) }
	owner := func(h http.HandlerFunc) http.HandlerFunc { return d.requireRole(auth.Owner, h) }
	mux.HandleFunc("GET /api/admin/battles/settings", admin(d.battleSettings(svc)))
	mux.HandleFunc("PUT /api/admin/battles/settings", owner(d.setBattleSettings(svc)))
	mux.HandleFunc("PUT /api/admin/battles/blocks/{user}", admin(d.blockStudent(svc)))
	mux.HandleFunc("DELETE /api/admin/battles/blocks/{user}", admin(d.unblockStudent(svc)))
	mux.HandleFunc("POST /api/admin/battles/names/{user}/reset", admin(d.resetBattleName(svc)))
	mux.HandleFunc("POST /api/admin/battles/{id}/end", admin(d.adminEndBattle(svc)))
	d.ratingRoutes(mux, svc, student, admin, owner)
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
		if errors.Is(err, problems.ErrAIDraftNotAccepted) {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "ai_draft", "This problem is an AI draft that nobody has reviewed or accepted. Review it, or accept it without review, before allowing it in battles.")
			return
		}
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
	var refusal *battles.RoomError
	switch {
	case errors.As(err, &refusal):
		httpx.WriteError(w, refusal.Status, refusal.Code, refusal.Message)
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

// roomRoutes mounts the room routes (stage E). Every one is a student
// route, so each answers 404 while battles are off.
func (d Deps) roomRoutes(mux *http.ServeMux, svc *battles.Service, student func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST /api/battles/rooms", student(d.createRoom(svc)))
	mux.HandleFunc("GET /api/battles/rooms/{code}", student(d.limitReads(d.roomAction(svc.Get))))
	mux.HandleFunc("PUT /api/battles/rooms/{code}", student(d.updateRoom(svc)))
	mux.HandleFunc("POST /api/battles/rooms/{code}/join", student(d.roomAction(svc.Join)))
	mux.HandleFunc("POST /api/battles/rooms/{code}/leave", student(d.roomAction(svc.Leave)))
	mux.HandleFunc("POST /api/battles/rooms/{code}/start", student(d.roomAction(svc.Start)))
	mux.HandleFunc("POST /api/battles/rooms/{code}/end", student(d.roomAction(svc.HostEnd)))
	mux.HandleFunc("POST /api/battles/rooms/{code}/give-up", student(d.roomAction(svc.GiveUp)))
	// Stage F: judging.
	mux.HandleFunc("GET /api/battles/rooms/{code}/problems/{position}", student(d.limitReads(d.battleWorkspace(svc))))
	mux.HandleFunc("POST /api/battles/rooms/{code}/problems/{position}/submit", student(d.playCode(svc, "submit")))
	mux.HandleFunc("POST /api/battles/rooms/{code}/problems/{position}/run", student(d.playCode(svc, "run")))
	mux.HandleFunc("PUT /api/battles/rooms/{code}/problems/{position}/draft", student(d.playCode(svc, "draft")))
	mux.HandleFunc("GET /api/battles/submissions/{id}", student(d.limitReads(d.battleSubmission(svc))))
}

// playCode is Submit, Run and the draft save of one battle problem. The
// body is the code: language and source, and for a Run an optional input.
func (d Deps) playCode(svc *battles.Service, what string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		position, err := strconv.Atoi(r.PathValue("position"))
		if err != nil || position < 1 {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such problem in this battle.")
			return
		}
		var req struct {
			Language string  `json:"language"`
			Source   string  `json:"source"`
			Input    *string `json:"input"`
		}
		if !httpx.DecodeJSON(w, r, &req) {
			return
		}
		u := auth.UserFrom(r.Context())
		code := r.PathValue("code")
		in := battles.CodeInput{Language: req.Language, Source: req.Source, Input: req.Input}
		var view *battles.SubmissionView
		switch what {
		case "submit":
			view, err = svc.Submit(r.Context(), code, position, u.ID, in)
		case "run":
			view, err = svc.Run(r.Context(), code, position, u.ID, in)
		default:
			if err = svc.SaveDraft(r.Context(), code, position, u.ID, req.Language, req.Source); err == nil {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		if err != nil {
			d.battleError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusCreated, view)
	}
}

// battleWorkspace is GET .../problems/{position}: the problem the editor
// loads, for a player of the running room.
func (d Deps) battleWorkspace(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		position, err := strconv.Atoi(r.PathValue("position"))
		if err != nil || position < 1 {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such problem in this battle.")
			return
		}
		view, err := svc.Workspace(r.Context(), r.PathValue("code"), position, auth.UserFrom(r.Context()).ID)
		if err != nil {
			d.battleError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, view)
	}
}

// battleSubmission is GET /api/battles/submissions/{id}: the author's own
// submission or run, with no hidden test input or output in it.
func (d Deps) battleSubmission(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		view, err := svc.Submission(r.Context(), id, auth.UserFrom(r.Context()).ID)
		if err != nil {
			d.battleError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, view)
	}
}

// roomAction runs one room call on the code in the path for the signed-in
// student. GET shares it: Get takes a viewer where the others take an id.
func (d Deps) roomAction(call any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFrom(r.Context())
		code := r.PathValue("code")
		var room *battles.Room
		var err error
		switch f := call.(type) {
		case func(context.Context, string, battles.Viewer) (*battles.Room, error):
			room, err = f(r.Context(), code, battles.Viewer{ID: u.ID, Role: u.Role})
		case func(context.Context, string, int64) (*battles.Room, error):
			room, err = f(r.Context(), code, u.ID)
		}
		if err != nil {
			d.battleError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, room)
	}
}

// createRoom is POST /api/battles/rooms.
func (d Deps) createRoom(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in battles.RoomInput
		if !httpx.DecodeJSON(w, r, &in) {
			return
		}
		u := auth.UserFrom(r.Context())
		room, err := svc.Create(r.Context(), u.ID, in)
		if err != nil {
			d.battleError(w, r, err)
			return
		}
		d.Log.Info("battle room created", "user_id", u.ID, "room_id", room.ID)
		httpx.WriteJSON(w, http.StatusCreated, room)
	}
}

// updateRoom is PUT /api/battles/rooms/{code}.
func (d Deps) updateRoom(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in battles.RoomInput
		if !httpx.DecodeJSON(w, r, &in) {
			return
		}
		room, err := svc.Update(r.Context(), r.PathValue("code"), auth.UserFrom(r.Context()).ID, in)
		if err != nil {
			d.battleError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, room)
	}
}

// adminEndBattle is POST /api/admin/battles/{id}/end. It works whatever the
// battles switch says, so staff can stop a room after it is turned off.
func (d Deps) adminEndBattle(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			httpx.WriteError(w, http.StatusNotFound, "not_found", battles.ErrNoRoom.Message)
			return
		}
		u := auth.UserFrom(r.Context())
		room, err := svc.AdminEnd(r.Context(), id, battles.Viewer{ID: u.ID, Role: u.Role})
		if err != nil {
			d.battleError(w, r, err)
			return
		}
		d.Log.Info("battle ended by staff", "by", u.ID, "room_id", id)
		httpx.WriteJSON(w, http.StatusOK, room)
	}
}

// ratingRoutes mounts the scoring and rating routes of stage G. The student
// routes answer 404 while battles are off; the admin and owner routes work
// whatever the switch says.
func (d Deps) ratingRoutes(mux *http.ServeMux, svc *battles.Service, student, admin, owner func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/battles/me", student(d.limitReads(d.battleMe(svc))))
	mux.HandleFunc("GET /api/battles/leaderboard", student(d.limitReads(d.battleLeaderboard(svc))))
	mux.HandleFunc("GET /api/battles/battles/{id}", student(d.limitReads(d.battleResults(svc))))
	mux.HandleFunc("PUT /api/admin/battles/leaderboard", admin(d.setBattleLeaderboard(svc)))
	mux.HandleFunc("GET /api/admin/battles", admin(d.battleList(svc)))
	mux.HandleFunc("GET /api/admin/battles/players", admin(d.battlePlayers(svc)))
	mux.HandleFunc("GET /api/admin/battles/{id}", admin(d.battleResults(svc)))
	mux.HandleFunc("PUT /api/admin/battles/ratings/{user}", owner(d.setBattleRating(svc)))
}

// battleMe is GET /api/battles/me: the student's rating, streak and history.
func (d Deps) battleMe(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me, err := svc.Me(r.Context(), auth.UserFrom(r.Context()).ID)
		if err != nil {
			d.battleError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, me)
	}
}

// battleLeaderboard is GET /api/battles/leaderboard.
func (d Deps) battleLeaderboard(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := svc.Leaderboard(r.Context(), auth.UserFrom(r.Context()).ID)
		if err != nil {
			d.battleError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"rows": rows})
	}
}

// battleResults is GET /api/battles/battles/{id} and GET
// /api/admin/battles/{id}: the results of an ended room. The viewer's role
// decides which names appear.
func (d Deps) battleResults(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			httpx.WriteError(w, http.StatusNotFound, "not_found", battles.ErrNoRoom.Message)
			return
		}
		u := auth.UserFrom(r.Context())
		res, err := svc.Results(r.Context(), id, battles.Viewer{ID: u.ID, Role: u.Role})
		if err != nil {
			d.battleError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, res)
	}
}

// setBattleLeaderboard is PUT /api/admin/battles/leaderboard.
func (d Deps) setBattleLeaderboard(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Shown *bool `json:"shown"`
		}
		if !httpx.DecodeJSON(w, r, &req) {
			return
		}
		if req.Shown == nil {
			httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Say whether the leaderboard is shown.")
			return
		}
		if err := svc.SetLeaderboardShown(r.Context(), *req.Shown); err != nil {
			d.battleError(w, r, err)
			return
		}
		d.Log.Info("battle leaderboard switched", "by", auth.UserFrom(r.Context()).ID, "shown", *req.Shown)
		httpx.WriteJSON(w, http.StatusOK, map[string]bool{"shown": *req.Shown})
	}
}

// battleList is GET /api/admin/battles?page=N, newest first.
func (d Deps) battleList(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		out, err := svc.Battles(r.Context(), page)
		if err != nil {
			d.battleError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, out)
	}
}

// battlePlayers is GET /api/admin/battles/players.
func (d Deps) battlePlayers(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := svc.Players(r.Context())
		if err != nil {
			d.battleError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"players": rows})
	}
}

// setBattleRating is PUT /api/admin/battles/ratings/{user}: the owner's
// edit of one student's rating.
func (d Deps) setBattleRating(svc *battles.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := userPathID(w, r)
		if !ok {
			return
		}
		var req struct {
			Rating *int   `json:"rating"`
			Reason string `json:"reason"`
		}
		if !httpx.DecodeJSON(w, r, &req) {
			return
		}
		if req.Rating == nil {
			httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Enter a rating.")
			return
		}
		if err := svc.SetRating(r.Context(), id, *req.Rating, req.Reason); err != nil {
			d.battleError(w, r, err)
			return
		}
		d.Log.Info("battle rating edited", "by", auth.UserFrom(r.Context()).ID, "user_id", id)
		httpx.WriteJSON(w, http.StatusOK, map[string]int{"rating": *req.Rating})
	}
}
