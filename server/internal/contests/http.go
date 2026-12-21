package contests

// Student-facing contest routes: the list,
// one contest, the honour code and start, the contest workspace, the
// standings and clarifications. Every contest-scoped id is resolved through
// the contest named in the URL, so an id from another contest is a 404.
// Times come from the server only, and every answer carries server_now.

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/httpx"
	"github.com/Sarthaks-24/podium/internal/problems"
	"github.com/Sarthaks-24/podium/internal/submissions"
)

type windowJSON struct {
	StartedAt int64 `json:"started_at"`
	EndsAt    int64 `json:"ends_at"`
}

// contestSummaryJSON is ContestSummary in docs/API.md.
type contestSummaryJSON struct {
	Slug         string      `json:"slug"`
	Title        string      `json:"title"`
	StartsAt     int64       `json:"starts_at"`
	EndsAt       int64       `json:"ends_at"`
	ProblemCount int         `json:"problem_count"`
	State        string      `json:"state"`
	MyScore      *int        `json:"my_score"`
	MyWindow     *windowJSON `json:"my_window"`
	// Ban is the live ban that stops this student, without its reason.
	Ban *auth.BanNote `json:"ban,omitempty"`
}

type rulesJSON struct {
	MinGapS              int      `json:"min_gap_s"`
	MaxPerProblem        int      `json:"max_per_problem"`
	UnlimitedSubmissions bool     `json:"unlimited_submissions"`
	Languages            []string `json:"languages"`
	FreezeMinutes        int      `json:"freeze_minutes"`
	Practice             bool     `json:"practice_after_end"`
	// The exam options, so the workspace knows which measures are on and
	// says so at the start.
	ExamOptions
}

type contestProblemJSON struct {
	Label    string `json:"label"`
	Title    string `json:"title"`
	MyScore  *int   `json:"my_score"`
	MaxScore int    `json:"max_score"`
	// MySubmissionCount counts the viewer's submissions (practice and judge
	// failures excluded), by creation only: in exam mode it is the one
	// per-problem figure shown, and it says nothing about judging.
	MySubmissionCount int `json:"my_submission_count"`
	// RevisionID is the pinned revision.
	RevisionID  int64  `json:"revision_id"`
	StatementMD string `json:"statement_md,omitempty"`
	// Deleted: the problem was deleted. The statement and the viewer's
	// submissions stay; the workspace is closed.
	Deleted bool `json:"deleted,omitempty"`
}

// contestJSON is Contest in docs/API.md.
type contestJSON struct {
	contestSummaryJSON
	DescriptionMD string    `json:"description_md"`
	Rules         rulesJSON `json:"rules"`
	HonourText    string    `json:"honour_text"`
	Accepted      bool      `json:"accepted"`
	Organiser     bool      `json:"organiser"`
	// OrganisedBy names the contest's listed organisers for everyone who can
	// open the page, in the order they were added (the creator first).
	OrganisedBy []string `json:"organised_by"`
	// ContactEmail is the contest's own contact address; "" when none is set.
	ContactEmail string `json:"contact_email"`
	// Graded says whether the results earn contest points; students see it
	// before they start.
	Graded bool `json:"graded"`
	// ID lets Student view link back to the live view, and keys the browser's
	// draft mirror by contest so a reused slug never shows old code (v2.2.0).
	ID                   int64                `json:"id"`
	Problems             []contestProblemJSON `json:"problems"`
	Announcements        []Announcement       `json:"announcements"`
	MyClarifications     []Clarification      `json:"my_clarifications"`
	PublicClarifications []Clarification      `json:"public_clarifications"`
	EditorialMD          *string              `json:"editorial_md"`
	MyExam               *StudentExam         `json:"my_exam,omitempty"`
	// PanelMode is populated whenever exam_mode is true (independent of
	// accepted, so the pre-start rules screen knows the live side panel mode).
	PanelMode string `json:"panel_mode,omitempty"`
	// SEBRequired and SEBWaived tell a student whether Safe Exam Browser is
	// required and whether a staff waiver lets them use a normal browser.
	SEBRequired bool  `json:"seb_required,omitempty"`
	SEBWaived   bool  `json:"seb_waived,omitempty"`
	ServerNow   int64 `json:"server_now"`
}

// Handlers serve the contest routes, the students' and the organisers'.
type Handlers struct {
	Contests    *Service
	Auth        *auth.Service
	Submissions *submissions.Service
	Problems    *problems.Service
	Log         *slog.Logger
	// BaseURL is the public server origin, used to build contest .seb files.
	BaseURL string
	// SEBLive, when set, adds live stream and sign-in wait state to the staff
	// SEB page. The HTTP layer owns that memory and passes it in.
	SEBLive SEBLiveState
	// Battles, when set, tells the add-problem route whether a problem is
	// in a battle. It is optional: without it the note is empty.
	Battles BattleNoter
}

// BattleNoter answers "is any of these problems in a running battle, or
// was one used in a battle that started in the last 30 days?" with
// "running", "recent" or "". The battles package implements it; wire.go
// passes it in, so contests never imports battles.
type BattleNoter interface {
	BattleNote(ctx context.Context, problemIDs []int64) (string, error)
}

// battleNote is the note of an add-problem response. A failing call is
// logged and answers "": the problems are already added.
func (d *Handlers) battleNote(ctx context.Context, added []AddedProblem) string {
	if d.Battles == nil || len(added) == 0 {
		return ""
	}
	ids := make([]int64, len(added))
	for i, a := range added {
		ids[i] = a.ProblemID
	}
	note, err := d.Battles.BattleNote(ctx, ids)
	if err != nil {
		d.Log.Error("battle note for added problems failed", "err", err)
		return ""
	}
	return note
}

func (d *Handlers) internalError(w http.ResponseWriter, r *http.Request, err error) {
	httpx.InternalError(d.Log, w, r, err)
}

// contestError maps the contests package's errors to responses.
func (d *Handlers) contestError(w http.ResponseWriter, r *http.Request, err error) {
	var fields FieldErrors
	var aiErr *AIProblemError
	var checking *CheckingError
	var taken *SlugTakenError
	switch {
	case errors.As(err, &aiErr):
		httpx.WriteJSON(w, http.StatusConflict, map[string]httpx.APIError{"error": {Code: "ai_unconfirmed", Message: aiErr.Error(), Problems: aiErr.Labels}})
	case errors.As(err, &checking):
		httpx.WriteError(w, http.StatusConflict, "checking", checking.Error())
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such contest, or it is not open to you.")
	case errors.As(err, &taken):
		httpx.WriteJSON(w, http.StatusConflict, map[string]httpx.APIError{"error": {Code: "conflict", Message: taken.Error(),
			Fields: FieldErrors{"slug": taken.Error()}, SuggestedSlug: taken.Suggested}})
	case errors.As(err, &fields):
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]httpx.APIError{"error": {Code: "bad_request", Message: fields.Error(), Fields: fields}})
	case errors.Is(err, ErrNotStarted), errors.Is(err, ErrBeforeStart):
		httpx.WriteError(w, http.StatusForbidden, "not_started", err.Error())
	case errors.Is(err, ErrBanned):
		httpx.WriteError(w, http.StatusForbidden, "banned", err.Error())
	case errors.Is(err, ErrContestOver), errors.Is(err, ErrPracticeWait):
		httpx.WriteError(w, http.StatusForbidden, "contest_over", err.Error())
	case errors.Is(err, ErrNotReady):
		httpx.WriteError(w, http.StatusConflict, "not_ready", err.Error())
	case errors.Is(err, ErrProblemsChanged):
		httpx.WriteError(w, http.StatusConflict, "problems_changed", err.Error())
	case errors.Is(err, ErrPracticeChanged):
		httpx.WriteError(w, http.StatusConflict, "practice_changed", err.Error())
	case errors.Is(err, submissions.ErrProblemDeleted), errors.Is(err, problems.ErrDeleted):
		httpx.WriteError(w, http.StatusConflict, "deleted", err.Error())
	case errors.Is(err, ErrRevealEarly):
		httpx.WriteError(w, http.StatusConflict, "too_early", err.Error())
	case errors.Is(err, ErrExtendEnded):
		httpx.WriteError(w, http.StatusConflict, "contest_ended", err.Error())
	case errors.Is(err, ErrInvitesLocked):
		httpx.WriteError(w, http.StatusConflict, "invites_locked", err.Error())
	case errors.Is(err, ErrNotSEB):
		httpx.WriteError(w, http.StatusConflict, "not_seb", err.Error())
	case errors.Is(err, ErrSEBSettingsLocked):
		httpx.WriteError(w, http.StatusConflict, "seb_settings_locked", err.Error())
	case errors.Is(err, ErrSEBFileExpired):
		httpx.WriteError(w, http.StatusConflict, "seb_file_expired", err.Error())
	case errors.Is(err, ErrSEBSecretCleared):
		httpx.WriteError(w, http.StatusConflict, "seb_secret_cleared", err.Error())
	case errors.Is(err, ErrSEBMasterFrozen):
		httpx.WriteError(w, http.StatusConflict, "seb_master_frozen", err.Error())
	default:
		d.internalError(w, r, err)
	}
}

func viewerOf(u auth.User) Viewer {
	return Viewer{UserID: u.ID, Email: u.Email, Role: u.Role}
}

// studentContest loads the contest named by {slug} and resolves its access.
func (d *Handlers) studentContest(w http.ResponseWriter, r *http.Request) (*Contest, Access, bool) {
	c, err := d.Contests.GetBySlug(r.Context(), r.PathValue("slug"))
	if err != nil {
		d.contestError(w, r, err)
		return nil, AccessNone, false
	}
	access, err := d.Contests.contestAccess(r.Context(), c, viewerOf(auth.UserFrom(r.Context())))
	if err != nil {
		d.contestError(w, r, err)
		return nil, AccessNone, false
	}
	return c, access, true
}

// summary builds ContestSummary for the viewer, and returns their state.
func (d *Handlers) summary(ctx context.Context, c *Contest, userID int64, organiser bool) (contestSummaryJSON, StudentState, error) {
	now := d.Contests.Clock()
	out := contestSummaryJSON{Slug: c.Slug, Title: c.Title, StartsAt: c.Schedule.StartsAt.UnixMilli(),
		EndsAt: c.Schedule.Close().UnixMilli(), ProblemCount: len(c.Problems)}
	st, err := d.Contests.State(ctx, c, userID)
	if err != nil {
		return out, st, err
	}
	if organiser {
		out.State = c.Schedule.State(now, c.PracticeAfterEnd)
		return out, st, nil
	}
	out.State = c.StateFor(st, now)
	if st.Ban != nil {
		out.Ban = st.Ban.Note()
	}
	if st.HasClock {
		out.MyWindow = &windowJSON{StartedAt: st.Window.Opens.UnixMilli(), EndsAt: st.Window.Ends.UnixMilli()}
	}
	if st.Ban == nil && st.Accepted && !c.ViewOptions(st).Hide {
		total, _, err := d.Contests.MyScore(ctx, c, st, userID)
		if err != nil {
			return out, st, err
		}
		out.MyScore = &total
	}
	return out, st, nil
}

func (d *Handlers) ListContests(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFrom(r.Context())
	all, err := d.Contests.List(r.Context(), false)
	if err != nil {
		d.internalError(w, r, err)
		return
	}
	out := map[string][]contestSummaryJSON{"live": {}, "upcoming": {}, "past": {}}
	for _, c := range all {
		if !c.Published {
			continue
		}
		access, err := d.Contests.contestAccess(r.Context(), c, viewerOf(u))
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			d.internalError(w, r, err)
			return
		}
		s, _, err := d.summary(r.Context(), c, u.ID, access == AccessManage)
		if err != nil {
			d.internalError(w, r, err)
			return
		}
		switch s.State {
		case StateLive, StateFrozen:
			out["live"] = append(out["live"], s)
		case StateUpcoming:
			out["upcoming"] = append(out["upcoming"], s)
		default:
			out["past"] = append(out["past"], s)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"live": out["live"], "upcoming": out["upcoming"], "past": out["past"],
		"server_now": d.Contests.Clock().UnixMilli()})
}

// contestDetail builds Contest for the viewer.
// access is passed explicitly so viewers get statements without any personal workspace data.
func (d *Handlers) contestDetail(ctx context.Context, c *Contest, u auth.User, access Access) (*contestJSON, error) {
	organiser := access == AccessManage
	s, st, err := d.summary(ctx, c, u.ID, organiser)
	if err != nil {
		return nil, err
	}
	now := d.Contests.Clock()
	out := &contestJSON{contestSummaryJSON: s, DescriptionMD: c.Description, HonourText: c.Honour(), Accepted: st.Accepted,
		Organiser: organiser, Problems: []contestProblemJSON{},
		Rules: rulesJSON{MinGapS: int(c.MinGap / time.Second),
			MaxPerProblem: c.MaxPerProblem, UnlimitedSubmissions: c.UnlimitedSubmissions, Languages: c.Languages, FreezeMinutes: int(c.Schedule.Freeze / time.Minute),
			Practice: c.PracticeAfterEnd, ExamOptions: c.Exam},
		ServerNow: now.UnixMilli(), ID: c.ID}
	if organiser || access == AccessView || c.ProblemsVisible(st, now) {
		var cells map[string]Cell
		hide := organiser || access == AccessView || c.ViewOptions(st).Hide
		if !hide {
			if _, cells, err = d.Contests.MyScore(ctx, c, st, u.ID); err != nil {
				return nil, err
			}
		}
		counts := map[int64]int{}
		if access != AccessView {
			counts, err = d.Contests.SubmissionCounts(ctx, c, u.ID)
			if err != nil {
				return nil, err
			}
		}
		for _, p := range c.Problems {
			pj := contestProblemJSON{Label: p.Label, Title: p.Title, MaxScore: p.MaxScore(), MySubmissionCount: counts[p.ProblemID],
				RevisionID: p.RevisionID, Deleted: p.Deleted}
			if access == AccessView || access == AccessManage {
				revision, err := d.Problems.RevisionByID(ctx, p.RevisionID)
				if err != nil {
					return nil, err
				}
				pj.StatementMD = revision.Statement
			}
			if cell, ok := cells[p.Label]; ok {
				pj.MyScore = httpx.Ptr(cell.Score)
			}
			out.Problems = append(out.Problems, pj)
		}
	}
	out.ContactEmail = c.ContactEmail
	out.Graded = c.Graded
	if out.OrganisedBy, err = d.Contests.OrganiserNames(ctx, c.ID, organiser); err != nil {
		return nil, err
	}
	if organiser || st.Ban == nil {
		if out.Announcements, err = d.Contests.Announcements(ctx, c.ID); err != nil {
			return nil, err
		}
		if out.MyClarifications, out.PublicClarifications, err = d.Contests.StudentClarifications(ctx, c.ID, u.ID); err != nil {
			return nil, err
		}
	} else {
		out.Announcements = []Announcement{}
		out.MyClarifications = []Clarification{}
		out.PublicClarifications = []Clarification{}
	}
	if organiser || (access != AccessView && c.EditorialVisible(st, now)) {
		if c.Editorial != "" && (c.EditorialPublished || organiser) {
			out.EditorialMD = httpx.Ptr(c.Editorial)
		}
	}
	if c.Exam.ExamMode {
		out.PanelMode = c.PanelMode
	}
	if c.SEBRequired {
		out.SEBRequired = true
		if !organiser && access == AccessParticipate {
			if out.SEBWaived, err = d.Contests.SEBWaived(ctx, c.ID, u.ID); err != nil {
				return nil, err
			}
		}
	}
	if !organiser && access == AccessParticipate && c.Exam.ExamMode && st.Accepted {
		if out.MyExam, err = d.Contests.StudentExamState(ctx, c, u.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (d *Handlers) GetContest(w http.ResponseWriter, r *http.Request) {
	c, access, ok := d.studentContest(w, r)
	if !ok {
		return
	}
	out, err := d.contestDetail(r.Context(), c, auth.UserFrom(r.Context()), access)
	if err != nil {
		d.internalError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (d *Handlers) StartContest(w http.ResponseWriter, r *http.Request) {
	c, access, ok := d.studentContest(w, r)
	if !ok {
		return
	}
	if access != AccessParticipate {
		d.contestError(w, r, ErrNotFound)
		return
	}
	var req struct {
		AcceptHonour bool `json:"accept_honour"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	u := auth.UserFrom(r.Context())
	if err := d.Contests.Start(r.Context(), c, u.ID, req.AcceptHonour); err != nil {
		d.contestError(w, r, err)
		return
	}
	out, err := d.contestDetail(r.Context(), c, u, access)
	if err != nil {
		d.internalError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// RecordExamExit is POST exam/exit: one full-screen exit, counted once per
// client id. It answers the student's count and whether the attempt ended.
func (d *Handlers) RecordExamExit(w http.ResponseWriter, r *http.Request) {
	c, access, ok := d.studentContest(w, r)
	if !ok {
		return
	}
	if access != AccessParticipate {
		d.contestError(w, r, ErrNotFound)
		return
	}
	var req struct {
		ClientID string `json:"client_id"`
		WindowID string `json:"window_id"`
		ClientAt int64  `json:"client_at"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if l := len(req.ClientID); l == 0 || l > 64 || len(req.WindowID) == 0 || len(req.WindowID) > 64 {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "bad_exit", "Send a client id and a window id.")
		return
	}
	out, err := d.Contests.RecordExit(r.Context(), c, auth.UserFrom(r.Context()).ID, req.ClientID, req.WindowID, req.ClientAt)
	if err != nil {
		d.internalError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// FinishExam is POST /api/contests/{slug}/exam/finish: voluntarily ends the
// student's own exam attempt and opens plain Safe Exam Browser exit.
func (d *Handlers) FinishExam(w http.ResponseWriter, r *http.Request) {
	c, access, ok := d.studentContest(w, r)
	if !ok {
		return
	}
	if access != AccessParticipate {
		d.contestError(w, r, ErrNotFound)
		return
	}
	if err := d.Contests.FinishExam(r.Context(), c, auth.UserFrom(r.Context()).ID); err != nil {
		d.contestError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"ended": true, "finished": true})
}

// RecordExamSign is POST exam/sign: one sign from the page. It answers 204
// whether or not the sign was stored; signs never end an attempt.
func (d *Handlers) RecordExamSign(w http.ResponseWriter, r *http.Request) {
	c, access, ok := d.studentContest(w, r)
	if !ok {
		return
	}
	if access != AccessParticipate {
		d.contestError(w, r, ErrNotFound)
		return
	}
	var req struct {
		Kind     string `json:"kind"`
		WindowID string `json:"window_id"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if req.Kind != "devtools_key" || len(req.WindowID) == 0 || len(req.WindowID) > 64 {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "bad_sign", "Send a sign kind and a window id.")
		return
	}
	if err := d.Contests.RecordSign(r.Context(), c, auth.UserFrom(r.Context()).ID, req.Kind, req.WindowID); err != nil {
		d.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RecordExamFlag is POST /api/contests/{slug}/exam/flag: one suspicious event
// with viewport dimensions (v2.2.7, stage I). Answers 204 when stored or
// silently ignored, 422 bad_flag for invalid kind/ids/dimensions, 404 when not
// a participant.
func (d *Handlers) RecordExamFlag(w http.ResponseWriter, r *http.Request) {
	c, access, ok := d.studentContest(w, r)
	if !ok {
		return
	}
	if access != AccessParticipate {
		d.contestError(w, r, ErrNotFound)
		return
	}
	var req struct {
		Kind     string `json:"kind"`
		ClientID string `json:"client_id"`
		WindowID string `json:"window_id"`
		PageW    int    `json:"page_w"`
		PageH    int    `json:"page_h"`
		ScreenW  int    `json:"screen_w"`
		ScreenH  int    `json:"screen_h"`
		ClientAt *int64 `json:"client_at"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	in := FlagInput{
		Kind:     req.Kind,
		ClientID: req.ClientID,
		WindowID: req.WindowID,
		PageW:    req.PageW,
		PageH:    req.PageH,
		ScreenW:  req.ScreenW,
		ScreenH:  req.ScreenH,
		ClientAt: req.ClientAt,
	}
	if !ValidFlagInput(in) {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "bad_flag", "Send a valid flag kind, ids and dimensions.")
		return
	}
	if err := d.Contests.RecordFlag(r.Context(), c, auth.UserFrom(r.Context()).ID, in); err != nil {
		d.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ClaimExamWindow is POST exam/window: the page says which window it is, and
// with take_over asks to become the current one. 409 other_window when another
// window is current. The server decides; the id only has to match.
func (d *Handlers) ClaimExamWindow(w http.ResponseWriter, r *http.Request) {
	c, access, ok := d.studentContest(w, r)
	if !ok {
		return
	}
	if access != AccessParticipate {
		d.contestError(w, r, ErrNotFound)
		return
	}
	var req struct {
		WindowID string `json:"window_id"`
		TakeOver bool   `json:"take_over"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if len(req.WindowID) == 0 || len(req.WindowID) > 64 {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "bad_window", "Send a window id.")
		return
	}
	current, err := d.Contests.ClaimWindow(r.Context(), c, auth.UserFrom(r.Context()).ID, req.WindowID, req.TakeOver)
	if err != nil {
		d.contestError(w, r, err)
		return
	}
	if !current {
		httpx.WriteError(w, http.StatusConflict, "other_window", submissions.ErrOtherWindow.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"current": true})
}

// contestTarget is the contest problem a workspace request is about and
// the rules that apply to the viewer.
type contestTarget struct {
	c         *Contest
	problem   ContestProblem
	scope     submissions.Scope
	st        StudentState
	organiser bool
	// open is true when the viewer may run and submit now (for the score,
	// or as practice when scope.Practice is set); refusal says why not.
	open    bool
	refusal error
	at      time.Time
}

// contestProblem resolves {slug} and {label} and applies the time and
// access rules. Students see a problem only once their window started (or
// is over); organisers always.
func (d *Handlers) contestProblem(w http.ResponseWriter, r *http.Request) (*contestTarget, bool) {
	c, access, ok := d.studentContest(w, r)
	if !ok {
		return nil, false
	}
	if access != AccessManage && access != AccessParticipate {
		d.contestError(w, r, ErrNotFound)
		return nil, false
	}
	now := d.Contests.Clock()
	organiser := access == AccessManage
	t := &contestTarget{c: c, organiser: organiser, at: now}
	found := false
	for _, p := range c.Problems {
		if p.Label == r.PathValue("label") {
			t.problem, found = p, true
		}
	}
	if !found {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such problem in this contest.")
		return nil, false
	}
	u := auth.UserFrom(r.Context())
	st, err := d.Contests.StateAt(r.Context(), c, u.ID, now)
	if err != nil {
		d.internalError(w, r, err)
		return nil, false
	}
	t.st = st
	t.scope = submissions.Scope{ContestID: c.ID, Languages: c.Languages, RevisionID: t.problem.RevisionID}
	if organiser {
		t.open = true
		t.scope.MinGap = submissions.OrganiserGap
		if t.problem.Deleted {
			t.open, t.refusal = false, submissions.ErrProblemDeleted
		} else if !t.problem.Ready {
			t.open, t.refusal = false, ErrNotReady
		}
		return t, true
	}
	t.scope.Exam, t.scope.WindowID = c.Exam.ExamMode, r.Header.Get("X-Exam-Window")
	if st.Ban != nil {
		d.contestError(w, r, ErrBanned)
		return nil, false
	}
	if !c.ProblemsVisible(st, now) {
		if now.Before(c.Schedule.StartsAt) {
			d.contestError(w, r, ErrBeforeStart)
		} else {
			d.contestError(w, r, ErrNotStarted)
		}
		return nil, false
	}
	t.scope.MinGap, t.scope.MaxPerProblem, t.scope.View = c.MinGap, c.MaxPerProblem, c.ViewOptions(st)
	if c.UnlimitedSubmissions {
		t.scope.MaxPerProblem = 0
		t.scope.GapAcrossProblems = true
	}
	t.scope.LockedCode = c.LockedCode
	switch {
	case t.problem.Deleted:
		t.refusal = submissions.ErrProblemDeleted
	case !t.problem.Ready:
		t.refusal = ErrNotReady
		if st.Over && c.PracticeOpen(st, now) {
			t.refusal = ErrPracticeChanged
		}
	case st.Open:
		t.open = true
	case st.Over && c.PracticeOpen(st, now):
		// Practice shows the first failing hidden test, except while
		// another contest that pins the problem has not closed.
		pending, err := d.Contests.PinnedInOpenContest(r.Context(), t.problem.ProblemID, c.ID)
		if err != nil {
			d.contestError(w, r, err)
			return nil, false
		}
		t.open, t.scope.Practice, t.scope.MaxPerProblem, t.scope.Reveal = true, true, 0, !pending
	case st.Over && c.PracticeAfterEnd:
		t.refusal = ErrPracticeWait
	case st.Over:
		t.refusal = ErrContestOver
	default:
		t.refusal = ErrNotStarted
	}
	return t, true
}

// contestWorkspaceJSON is the organisers' workspace plus the contest's
// context.
type contestWorkspaceJSON struct {
	*submissions.Workspace
	Label     string      `json:"label"`
	Contest   string      `json:"contest"`
	Window    *windowJSON `json:"window"`
	CanSubmit bool        `json:"can_submit"`
	Practice  bool        `json:"practice"`
	// Refusal says why Run and Submit are off, when they are.
	Refusal *string `json:"refusal"`
	// RevisionID is the pinned revision served here.
	RevisionID int64 `json:"revision_id"`
}

func (d *Handlers) GetContestWorkspace(w http.ResponseWriter, r *http.Request) {
	t, ok := d.contestProblem(w, r)
	if !ok {
		return
	}
	ws, err := d.Submissions.Workspace(r.Context(), t.problem.ProblemID, auth.UserFrom(r.Context()).ID, t.scope)
	if err != nil {
		submissions.WriteError(d.Log, w, r, err)
		return
	}
	out := contestWorkspaceJSON{Workspace: ws, Label: t.problem.Label, Contest: t.c.Slug,
		CanSubmit: t.open, Practice: t.scope.Practice, RevisionID: t.problem.RevisionID}
	if t.st.HasClock && !t.organiser {
		out.Window = &windowJSON{StartedAt: t.st.Window.Opens.UnixMilli(), EndsAt: t.st.Window.Ends.UnixMilli()}
	}
	if t.refusal != nil {
		out.Refusal = httpx.Ptr(t.refusal.Error())
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (d *Handlers) SaveContestDraft(w http.ResponseWriter, r *http.Request) {
	t, ok := d.contestProblem(w, r)
	if !ok {
		return
	}
	var req struct {
		Language string `json:"language"`
		Source   string `json:"source"`
	}
	if !httpx.DecodeJSONLimit(w, r, &req, submissions.MaxRunBody) {
		return
	}
	if err := d.Submissions.SaveDraft(r.Context(), t.problem.ProblemID, auth.UserFrom(r.Context()).ID, t.scope, req.Language, req.Source); err != nil {
		submissions.WriteError(d.Log, w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (d *Handlers) RunContestCode(w http.ResponseWriter, r *http.Request) {
	t, ok := d.contestProblem(w, r)
	if !ok {
		return
	}
	if !t.open {
		d.contestError(w, r, t.refusal)
		return
	}
	var req struct {
		Language string  `json:"language"`
		Source   string  `json:"source"`
		Input    *string `json:"input"`
	}
	if !httpx.DecodeJSONLimit(w, r, &req, submissions.MaxRunBody) {
		return
	}
	v, err := d.Submissions.Run(r.Context(), submissions.RunRequest{ProblemID: t.problem.ProblemID, UserID: auth.UserFrom(r.Context()).ID,
		Scope: t.scope, Language: req.Language, Source: req.Source, Input: req.Input})
	if err != nil {
		submissions.WriteError(d.Log, w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, v)
}

func (d *Handlers) SubmitContestCode(w http.ResponseWriter, r *http.Request) {
	t, ok := d.contestProblem(w, r)
	if !ok {
		return
	}
	if !t.open {
		d.contestError(w, r, t.refusal)
		return
	}
	var req struct {
		Language    string `json:"language"`
		Source      string `json:"source"`
		ClientKey   string `json:"client_key"`
		TypedChars  int    `json:"typed_chars"`
		PastedChars int    `json:"pasted_chars"`
		FocusLosses int    `json:"focus_losses"`
		Exits       int    `json:"fullscreen_exits"`
	}
	if !httpx.DecodeJSONLimit(w, r, &req, submissions.MaxRunBody) {
		return
	}
	u := auth.UserFrom(r.Context())
	v, dup, err := d.Submissions.Submit(r.Context(), submissions.SubmitRequest{ProblemID: t.problem.ProblemID, UserID: u.ID,
		Scope: t.scope, Language: req.Language, Source: req.Source, ClientKey: req.ClientKey,
		Typed: req.TypedChars, Pasted: req.PastedChars, Blur: req.FocusLosses, Exits: req.Exits,
		ClientHash: d.Submissions.ClientHash(httpx.ClientIP(r), r.UserAgent()), At: t.at})
	if err != nil {
		submissions.WriteError(d.Log, w, r, err)
		return
	}
	// A new submission does not touch the board: it changes nothing until
	// its verdict arrives (the "+1" pending cells follow with the next
	// refresh). Invalidating here let one student force a recompute per
	// submit.
	status := http.StatusAccepted
	if dup {
		status = http.StatusOK
	}
	httpx.WriteJSON(w, status, v)
}

func (d *Handlers) RecordContestEvents(w http.ResponseWriter, r *http.Request) {
	t, ok := d.contestProblem(w, r)
	if !ok {
		return
	}
	var req struct {
		Events []submissions.Event `json:"events"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if !t.open {
		w.WriteHeader(http.StatusNoContent) // nothing to record outside the window
		return
	}
	if err := d.Submissions.RecordEvents(r.Context(), t.problem.ProblemID, auth.UserFrom(r.Context()).ID, t.scope, req.Events); err != nil {
		submissions.WriteError(d.Log, w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// standingsJSON is Standings in docs/API.md.
type standingsJSON struct {
	Variant          string   `json:"variant"`
	Version          int64    `json:"version"`
	FrozenAt         *int64   `json:"frozen_at"`
	Final            bool     `json:"final"`
	JudgingRemaining int      `json:"judging_remaining"`
	Labels           []string `json:"labels"`
	Rows             []Row    `json:"rows"`
	Me               int64    `json:"me"`
	ServerNow        int64    `json:"server_now"`
	// board is the cached board Rows and Labels came from, for splice.
	board *Standings
}

func (d *Handlers) standingsOut(ctx context.Context, c *Contest, variant string, me int64, studentView bool) (*standingsJSON, error) {
	b, err := d.Contests.Board(ctx, c, variant)
	if err != nil {
		return nil, err
	}
	final, err := d.Contests.FinalAt(ctx, c)
	if err != nil {
		return nil, err
	}
	now := d.Contests.Clock()
	judgingRemaining := b.JudgingRemaining
	if studentView && variant == VariantFrozen {
		judgingRemaining = 0
	}
	out := &standingsJSON{Variant: variant, Version: b.Version, JudgingRemaining: judgingRemaining, Labels: b.Labels,
		Rows: b.Rows, Me: me, ServerNow: now.UnixMilli(), board: b,
		Final: variant == VariantFull && !now.Before(final) && judgingRemaining == 0}
	if out.Rows == nil {
		out.Rows = []Row{}
	}
	if variant == VariantFrozen {
		out.FrozenAt = httpx.Millis(c.FrozenAt())
	}
	return out, nil
}

func (d *Handlers) GetStandings(w http.ResponseWriter, r *http.Request) {
	c, access, ok := d.studentContest(w, r)
	if !ok {
		return
	}
	u := auth.UserFrom(r.Context())
	organiser := access == AccessManage
	variant := VariantFull
	switch {
	// An organiser gets the full board, or with ?as=student the board
	// students get now ("Student view", pilot P10).
	case access != AccessManage || r.URL.Query().Get("as") == "student":
		st, err := d.Contests.State(r.Context(), c, u.ID)
		if err != nil {
			d.internalError(w, r, err)
			return
		}
		if !organiser && st.Ban != nil {
			d.contestError(w, r, ErrBanned)
			return
		}
		if variant, err = d.Contests.StudentVariant(r.Context(), c, st); err != nil {
			d.contestError(w, r, err)
			return
		}
	}
	studentView := !organiser || r.URL.Query().Get("as") == "student"
	out, err := d.standingsOut(r.Context(), c, variant, u.ID, studentView)
	if err != nil {
		d.internalError(w, r, err)
		return
	}
	d.writeStandings(w, out)
}

// writeStandings sends a standings response: spliced from the board's
// encoded rows when PODIUM_STANDINGS_ENCODE_ONCE is on, encoded whole
// otherwise. Only the board as cached may be sent this way, so the routes
// that change the rows (AdminStandings adds emails) do not use it.
func (d *Handlers) writeStandings(w http.ResponseWriter, out *standingsJSON) {
	if d.Contests.StandingsEncodeOnce {
		if body, ok := out.splice(); ok {
			httpx.WriteJSONBytes(w, http.StatusOK, body)
			return
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (d *Handlers) AskClarification(w http.ResponseWriter, r *http.Request) {
	c, access, ok := d.studentContest(w, r)
	if !ok {
		return
	}
	if access == AccessView {
		d.contestError(w, r, ErrNotFound)
		return
	}
	organiser := access == AccessManage
	var req struct {
		ProblemLabel *string `json:"problem_label"`
		Question     string  `json:"question"`
		ClientKey    string  `json:"client_key"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	u := auth.UserFrom(r.Context())
	if !organiser {
		st, err := d.Contests.State(r.Context(), c, u.ID)
		if err != nil {
			d.internalError(w, r, err)
			return
		}
		if st.Ban != nil {
			d.contestError(w, r, ErrBanned)
			return
		}
		// Practice after the end keeps Messages open (walk bug B4); otherwise the end closes questions.
		if st.Over && !c.PracticeOpen(st, d.Contests.Clock()) {
			httpx.WriteError(w, http.StatusForbidden, "contest_over", "The contest has ended, so questions are closed.")
			return
		}
	}
	cl, err := d.Contests.Ask(r.Context(), c, u.ID, req.ProblemLabel, req.Question, req.ClientKey)
	if err != nil {
		d.contestError(w, r, err)
		return
	}
	cl.AskedBy = nil
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"clarification": cl, "server_now": d.Contests.Clock().UnixMilli()})
}
