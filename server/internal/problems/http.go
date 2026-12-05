package problems

// The problem bank's HTTP handlers: list, create, import and export packs,
// edit, replace and download tests, archive, and validation. Organisers
// only; httpapi mounts them behind the admin role. Shapes are Problem and
// friends in docs/API.md.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/httpx"
	"github.com/Sarthaks-24/podium/internal/judgeapi"
)

// Handlers serve the problem bank routes.
type Handlers struct {
	Problems *Service
	Log      *slog.Logger
	// Prompts gives the outside-AI prompt its edited rules and the
	// preferences; nil means the built-in text.
	Prompts PromptSource
	// CanManageContest applies the contest package's access rule to each live contest.
	CanManageContest func(context.Context, int64, auth.User) (bool, error)
}

func (d *Handlers) internalError(w http.ResponseWriter, r *http.Request, err error) {
	httpx.InternalError(d.Log, w, r, err)
}

// maxEditBody bounds a problem save: a 64 KB statement and four 64 KB
// sources, as JSON.
const maxEditBody = 512 << 10

// previewBytes is how much of each test file the editor shows inline.
const previewBytes = 200

// packOps lets one pack import, test replacement or export run at a time:
// each can hold over 100 MB, and the VM has 2 GB.
var packOps = make(chan struct{}, 1)

// withPackSlot waits for the pack slot; it writes 429 busy and returns
// false when the request ends first.
func withPackSlot(w http.ResponseWriter, r *http.Request) (func(), bool) {
	select {
	case packOps <- struct{}{}:
		return func() { <-packOps }, true
	case <-r.Context().Done():
		httpx.WriteBusy(w, 5, "Another pack is being processed. Try again in a moment.")
		return nil, false
	}
}

type problemSummaryJSON struct {
	ID         int64    `json:"id"`
	Slug       string   `json:"slug"`
	Title      string   `json:"title"`
	Difficulty string   `json:"difficulty"`
	Tags       []string `json:"tags"`
	Origin     string   `json:"origin"`
	Archived   bool     `json:"archived"`
	// BattleAllowed and BattleTopics are the "Allowed in battles" flag and
	// the topic ids; the topics are [] when none are set.
	BattleAllowed bool     `json:"battle_allowed"`
	BattleTopics  []string `json:"battle_topics"`
	// ArchivedSlug is the original slug of an archived problem; "" otherwise.
	ArchivedSlug string `json:"archived_slug"`
	TestCount    int    `json:"test_count"`
	Points       int    `json:"points"`
	Validated    bool   `json:"validated"`
	ValidatedAt  *int64 `json:"validated_at"`
	UpdatedAt    int64  `json:"updated_at"`
	Accepted     bool   `json:"accepted"`
	// ShownInPractice: practice after a contest has
	// shown students its hidden tests.
	ShownInPractice bool `json:"shown_in_practice"`
}

type sourceJSON struct {
	Language string `json:"language"`
	Source   string `json:"source"`
}

type subtaskJSON struct {
	Idx    int    `json:"idx,omitempty"`
	Points int    `json:"points"`
	Title  string `json:"title"`
	Tests  string `json:"tests"`
	// GeneratorArgs are the arguments the generator gets for this
	// subtask's planned tests. Left out of a save, they are kept.
	GeneratorArgs []string `json:"generator_args"`
}

// planJSON is one test the generator makes.
type planJSON struct {
	Idx     int      `json:"idx"`
	Subtask int      `json:"subtask"`
	Seed    int64    `json:"seed"`
	Args    []string `json:"args"`
}

type testJSON struct {
	Idx           int    `json:"idx"`
	Sample        bool   `json:"sample"`
	SubtaskIdx    *int   `json:"subtask_idx"`
	InputSize     int64  `json:"input_size"`
	OutputSize    int64  `json:"output_size"`
	InputPreview  string `json:"input_preview"`
	OutputPreview string `json:"output_preview"`
	// OutputMissing marks a test whose expected output is still to be
	// generated from the reference solution.
	OutputMissing bool `json:"output_missing"`
}

type problemJSON struct {
	problemSummaryJSON
	Acceptance    *problemAcceptanceJSON `json:"acceptance,omitempty"`
	StatementMD   string                 `json:"statement_md"`
	TimeLimitMS   int                    `json:"time_limit_ms"`
	MemoryLimitMB int                    `json:"memory_limit_mb"`
	Checker       string                 `json:"checker"`
	Epsilon       float64                `json:"epsilon"`
	CheckerSource string                 `json:"checker_source"`
	Reference     sourceJSON             `json:"reference"`
	Brute         *sourceJSON            `json:"brute"`
	Validator     *sourceJSON            `json:"validator"`
	Generator     *sourceJSON            `json:"generator"`
	Plan          []planJSON             `json:"plan"`
	Samples       []int                  `json:"samples"`
	Subtasks      []subtaskJSON          `json:"subtasks"`
	Tests         []testJSON             `json:"tests"`
	// Starters is the starter code by language; {} when the problem has none.
	Starters map[string]string `json:"starters"`
	// Mode is "whole" or "function"; LockedTop and LockedBottom are a
	// function problem's locked code by language, {} for a whole problem.
	Mode          string            `json:"mode"`
	LockedTop     map[string]string `json:"locked_top"`
	LockedBottom  map[string]string `json:"locked_bottom"`
	ContentHash   string            `json:"content_hash"`
	ValidatedHash *string           `json:"validated_hash"`
	Problems      []string          `json:"problems"`
	Warnings      []string          `json:"warnings"`
	// Revision is the revision the working copy is. LiveContests are the
	// running contests that pin the problem: while there are any, a save
	// needs a reason.
	Revision     *revisionRefJSON `json:"revision"`
	LiveContests []LiveContest    `json:"live_contests"`
	// OpenContests are the published contests that pin the problem and have
	// not ended, started or not, that the viewer manages. HiddenOpenContests
	// counts the ones they do not. An archived problem cannot be updated in
	// these until it is restored.
	OpenContests       []LiveContest `json:"open_contests"`
	HiddenOpenContests int           `json:"hidden_open_contests"`
}

type problemAcceptanceJSON struct {
	ByEmail string `json:"by_email"`
	At      int64  `json:"at"`
	Reason  string `json:"reason"`
	Live    bool   `json:"live"`
}

type problemEditJSON struct {
	Title         string        `json:"title"`
	Slug          string        `json:"slug"`
	StatementMD   string        `json:"statement_md"`
	TimeLimitMS   int           `json:"time_limit_ms"`
	MemoryLimitMB int           `json:"memory_limit_mb"`
	Checker       string        `json:"checker"`
	Epsilon       float64       `json:"epsilon"`
	CheckerSource string        `json:"checker_source"`
	Reference     sourceJSON    `json:"reference"`
	Brute         *sourceJSON   `json:"brute"`
	Validator     *sourceJSON   `json:"validator"`
	Tags          []string      `json:"tags"`
	Difficulty    string        `json:"difficulty"`
	Samples       []int         `json:"samples"`
	Subtasks      []subtaskJSON `json:"subtasks"`
	// Starters, when present, replaces the starter code; left out, it is kept.
	Starters *map[string]string `json:"starters"`
	// Mode, LockedTop and LockedBottom, when present, replace the
	// problem's; left out, they are kept.
	Mode         *string            `json:"mode"`
	LockedTop    *map[string]string `json:"locked_top"`
	LockedBottom *map[string]string `json:"locked_bottom"`
	// Reason says why the problem changed; required while a live contest
	// pins it.
	Reason string `json:"reason"`
	// Generator and Plan are raw so a save can tell "left out" (keep the
	// generator, the plan and each subtask's arguments) from null or [].
	Generator json.RawMessage `json:"generator"`
	Plan      json.RawMessage `json:"plan"`
}

type validationJSON struct {
	ID            int64                    `json:"id"`
	State         string                   `json:"state"`
	ContentHash   string                   `json:"content_hash"`
	Current       bool                     `json:"current"`
	QueuedAt      int64                    `json:"queued_at"`
	FinishedAt    *int64                   `json:"finished_at"`
	QueuePosition *int                     `json:"queue_position"`
	Compile       []judgeapi.CompileResult `json:"compile"`
	Tests         []judgeapi.TestResult    `json:"tests"`
	Summary       *Summary                 `json:"summary"`
	Error         *string                  `json:"error"`
}

func summaryJSON(e BankEntry) problemSummaryJSON {
	return problemSummaryJSON{ID: e.ID, Slug: e.Slug, Title: e.Title, Difficulty: e.Difficulty, Tags: httpx.NonNil(e.Tags),
		Origin: e.Origin, Archived: e.Archived, BattleAllowed: e.BattleAllowed, BattleTopics: httpx.NonNil(e.BattleTopics),
		ArchivedSlug: e.ArchivedSlug, TestCount: e.TestCount, Points: e.Points, Validated: e.Validated,
		ValidatedAt: validatedAt(e.Validated, e.ValidatedAt), UpdatedAt: e.UpdatedAt.UnixMilli(), ShownInPractice: e.ShownInPractice}
}

func (d *Handlers) liveAcceptances(ctx context.Context) (map[int64]bool, error) {
	rows, err := d.Problems.DB.QueryContext(ctx, `SELECT a.problem_id FROM problem_acceptances a
		JOIN problems p ON p.id = a.problem_id
		WHERE a.withdrawn_at IS NULL AND a.content_hash = p.content_hash`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	accepted := make(map[int64]bool)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		accepted[id] = true
	}
	return accepted, rows.Err()
}

// validatedAt hides the time of a validation that no longer covers the
// problem, so the editor never shows a stale "Validated" time.
func validatedAt(valid bool, t time.Time) *int64 {
	if !valid {
		return nil
	}
	return httpx.Millis(t)
}

func optSource(s *Source) *sourceJSON {
	if s == nil {
		return nil
	}
	return &sourceJSON{s.Language, s.Source}
}

func fromSourceJSON(s *sourceJSON) *Source {
	if s == nil {
		return nil
	}
	return &Source{Language: s.Language, Source: s.Source}
}

// preview returns the start of a blob as valid UTF-8 text.
func (d *Handlers) preview(sha string) string {
	b, err := d.Problems.Blobs.Read(sha, previewBytes)
	if err != nil {
		return ""
	}
	for len(b) > 0 && !utf8.Valid(b) {
		b = b[:len(b)-1]
	}
	return string(b)
}

// problemJSON is Problem in docs/API.md, with its revisions.
func (d *Handlers) problemJSON(ctx context.Context, p *Problem) (problemJSON, error) {
	points := 0
	for _, st := range p.Subtasks {
		points += st.Points
	}
	out := problemJSON{
		problemSummaryJSON: problemSummaryJSON{ID: p.ID, Slug: p.Slug, Title: p.Title, Difficulty: p.Difficulty,
			Tags: httpx.NonNil(p.Tags), Origin: p.Origin, Archived: p.Archived,
			BattleAllowed: p.BattleAllowed, BattleTopics: httpx.NonNil(p.BattleTopics), ArchivedSlug: p.ArchivedSlug, TestCount: len(p.Tests), Points: points,
			Validated: p.Validated(), ValidatedAt: validatedAt(p.Validated(), p.ValidatedAt), UpdatedAt: p.UpdatedAt.UnixMilli()},
		StatementMD: p.Statement, TimeLimitMS: p.TimeLimitMS, MemoryLimitMB: p.MemoryLimitMB,
		Checker: p.Checker, Epsilon: p.Epsilon, CheckerSource: p.CheckerSource,
		Reference: sourceJSON{p.Reference.Language, p.Reference.Source},
		Brute:     optSource(p.Brute), Validator: optSource(p.Validator), Generator: optSource(p.Generator),
		Plan:    []planJSON{},
		Samples: p.Samples, Subtasks: []subtaskJSON{}, Tests: []testJSON{}, Starters: startersOrEmpty(p.Starters),
		Mode: modeOrWhole(p.Mode), LockedTop: startersOrEmpty(p.LockedTop), LockedBottom: startersOrEmpty(p.LockedBottom),
		ContentHash: p.ContentHash, Problems: httpx.NonNil(p.Problems()), Warnings: httpx.NonNil(p.Warnings()),
	}
	acceptance, err := d.Problems.Acceptance(ctx, p.ID)
	if err != nil {
		return problemJSON{}, err
	}
	out.Accepted = acceptance.Live
	if acceptance.At != 0 {
		out.Acceptance = &problemAcceptanceJSON{
			ByEmail: acceptance.ByEmail,
			At:      acceptance.At,
			Reason:  acceptance.Reason,
			Live:    acceptance.Live,
		}
	}
	if out.Samples == nil {
		out.Samples = []int{}
	}
	if p.ValidatedHash != "" {
		out.ValidatedHash = &p.ValidatedHash
	}
	for _, st := range p.Subtasks {
		out.Subtasks = append(out.Subtasks, subtaskJSON{st.Idx, st.Points, st.Title, st.Tests, httpx.NonNil(st.GeneratorArgs)})
	}
	for _, t := range p.Plan {
		out.Plan = append(out.Plan, planJSON{t.Test, t.Subtask, t.Seed, httpx.NonNil(t.Args)})
	}
	for _, t := range p.Tests {
		tj := testJSON{Idx: t.Idx, Sample: p.IsSample(t.Idx), InputSize: t.InputSize, OutputSize: t.OutputSize,
			InputPreview: d.preview(t.InputSHA), OutputMissing: t.OutputSHA == ""}
		if t.OutputSHA != "" {
			tj.OutputPreview = d.preview(t.OutputSHA)
		}
		if st := p.SubtaskOf(t.Idx); st > 0 {
			tj.SubtaskIdx = &st
		}
		out.Tests = append(out.Tests, tj)
	}
	return out, d.addRevisions(ctx, p, &out)
}

// writeProblem answers with Problem.
func (d *Handlers) writeProblem(w http.ResponseWriter, r *http.Request, status int, p *Problem, warnings ...string) {
	out, err := d.problemJSON(r.Context(), p)
	if err != nil {
		d.internalError(w, r, err)
		return
	}
	out.Warnings = append(out.Warnings, warnings...)
	httpx.WriteJSON(w, status, out)
}

func validationOut(v *Validation) validationJSON {
	out := validationJSON{ID: v.ID, State: v.State, ContentHash: v.ContentHash, Current: v.Current,
		QueuedAt: v.QueuedAt.UnixMilli(), FinishedAt: httpx.Millis(v.FinishedAt), Summary: v.Summary,
		Compile: v.Compile, Tests: v.Tests}
	if out.Compile == nil {
		out.Compile = []judgeapi.CompileResult{}
	}
	if out.Tests == nil {
		out.Tests = []judgeapi.TestResult{}
	}
	if v.State == ValidationQueued {
		out.QueuePosition = &v.QueuePosition
	}
	if v.Error != "" {
		out.Error = &v.Error
	}
	return out
}

// problemID reads the {id} path value; it writes a 404 and returns false
// when it is not a number.
func problemID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such problem.")
		return 0, false
	}
	return id, true
}

// problemError answers err for a handler of this package.
func (d *Handlers) problemError(w http.ResponseWriter, r *http.Request, err error) {
	WriteError(d.Log, w, r, err)
}

// WriteError maps the problems package's errors to responses. The problem
// routes use it, and so does a route outside this package that calls the bank
// (the AI fix route).
func WriteError(log *slog.Logger, w http.ResponseWriter, r *http.Request, err error) {
	var fields FieldErrors
	var pack *PackError
	var taken *SlugTakenError
	var notReady *NotReadyError
	var langLocked *LanguageLockedError
	var notAllowed *NotAllowedError
	var unended *UnendedContestsError
	var langState *LanguageStateError
	var rewrite *RewriteRefusal
	switch {
	case errors.As(err, &rewrite):
		httpx.WriteError(w, http.StatusConflict, rewrite.Code, rewrite.Message)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such problem.")
	case errors.Is(err, ErrDeleted):
		httpx.WriteError(w, http.StatusConflict, "deleted", err.Error())
	case errors.Is(err, ErrChecking):
		httpx.WriteError(w, http.StatusConflict, "checking", err.Error())
	case errors.Is(err, ErrNotFunction):
		httpx.WriteError(w, http.StatusConflict, "not_function", err.Error())
	case errors.Is(err, ErrChanged):
		httpx.WriteError(w, http.StatusConflict, "changed", err.Error())
	case errors.As(err, &langState):
		code := "not_offered"
		if langState.Offered {
			code = "already_offered"
		}
		httpx.WriteError(w, http.StatusConflict, code, err.Error())
	case errors.As(err, &notAllowed):
		httpx.WriteError(w, http.StatusForbidden, "not_allowed", notAllowed.Message)
	case errors.As(err, &unended):
		httpx.WriteJSON(w, http.StatusConflict, map[string]httpx.APIError{"error": {Code: "in_unended_contest",
			Message: unended.Error(), Existing: unended.Contests}})
	case errors.Is(err, ErrModeLocked):
		httpx.WriteError(w, http.StatusConflict, "mode_locked", ErrModeLocked.Error())
	case errors.As(err, &langLocked):
		httpx.WriteError(w, http.StatusConflict, "mode_locked", langLocked.Error())
	case errors.As(err, &taken):
		httpx.WriteJSON(w, http.StatusConflict, map[string]httpx.APIError{"error": {Code: "conflict", Message: taken.Error(),
			Fields: FieldErrors{"slug": taken.Error()}, SuggestedSlug: taken.Suggested}})
	case errors.As(err, &fields):
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]httpx.APIError{"error": {Code: "bad_request",
			Message: "Some fields need fixing.", Fields: fields}})
	case errors.As(err, &pack):
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]httpx.APIError{"error": {Code: "bad_pack",
			Message: "The pack cannot be imported. Fix these and upload it again.", Problems: pack.Problems}})
	case errors.As(err, &notReady):
		httpx.WriteJSON(w, http.StatusConflict, map[string]httpx.APIError{"error": {Code: "not_ready",
			Message: "The problem is not ready. Fix these first.", Problems: notReady.Problems}})
	default:
		httpx.InternalError(log, w, r, err)
	}
}

func (d *Handlers) ListProblems(w http.ResponseWriter, r *http.Request) {
	list, err := d.Problems.List(r.Context(), r.URL.Query().Get("archived") == "1")
	if err != nil {
		d.internalError(w, r, err)
		return
	}
	accepted, err := d.liveAcceptances(r.Context())
	if err != nil {
		d.internalError(w, r, err)
		return
	}
	out := make([]problemSummaryJSON, 0, len(list))
	for _, e := range list {
		summary := summaryJSON(e)
		summary.Accepted = accepted[e.ID]
		out = append(out, summary)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"problems": out})
}

// AcceptProblems accepts validated AI drafts for the current content hashes.
func (d *Handlers) AcceptProblems(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs    []int64 `json:"ids"`
		Reason string  `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > 500 {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Send between 1 and 500 problem ids.")
		return
	}
	for _, id := range req.IDs {
		if id <= 0 {
			httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Problem ids must be positive.")
			return
		}
	}
	accepted, refused, err := d.Problems.Accept(r.Context(), req.IDs, req.Reason, auth.UserFrom(r.Context()).ID)
	if err != nil {
		var fields FieldErrors
		if errors.As(err, &fields) {
			httpx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]httpx.APIError{"error": {
				Code: "reason", Message: fields["reason"], Fields: fields,
			}})
			return
		}
		d.internalError(w, r, err)
		return
	}
	if accepted == nil {
		accepted = []int64{}
	}
	if refused == nil {
		refused = []Refusal{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"accepted": accepted, "refused": refused})
}

// WithdrawAcceptance ends a live acceptance for a problem.
func (d *Handlers) WithdrawAcceptance(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	err := d.Problems.Withdraw(r.Context(), id, req.Reason, auth.UserFrom(r.Context()).ID)
	if err != nil {
		if errors.Is(err, ErrNotAccepted) {
			httpx.WriteError(w, http.StatusConflict, "not_accepted", "The problem has no live acceptance to withdraw.")
			return
		}
		var fields FieldErrors
		if errors.As(err, &fields) {
			httpx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]httpx.APIError{"error": {
				Code: "reason", Message: fields["reason"], Fields: fields,
			}})
			return
		}
		d.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (d *Handlers) CreateProblem(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title     string `json:"title"`
		Slug      string `json:"slug"`
		ClientKey string `json:"client_key"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	p, err := d.Problems.Create(r.Context(), req.Title, req.Slug, auth.UserFrom(r.Context()).ID, req.ClientKey)
	if err != nil {
		d.problemError(w, r, err)
		return
	}
	d.Log.Info("problem created", "by", auth.UserFrom(r.Context()).ID, "problem_id", p.ID)
	d.writeProblem(w, r, http.StatusCreated, p)
}

// readZipBody reads an application/zip request body up to the pack limit.
func readZipBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "application/zip" && mt != "application/x-zip-compressed" {
		httpx.WriteError(w, http.StatusUnsupportedMediaType, "bad_request", "Upload a .zip file.")
		return nil, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxPackBytes))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "too_large", "The zip is larger than 32 MB.")
		return nil, false
	}
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "The upload was interrupted. Try again.")
		return nil, false
	}
	return body, true
}

func (d *Handlers) ImportProblem(w http.ResponseWriter, r *http.Request) {
	body, ok := readZipBody(w, r)
	if !ok {
		return
	}
	release, ok := withPackSlot(w, r)
	if !ok {
		return
	}
	defer release()
	pk, err := ReadPack(body)
	if err != nil {
		d.problemError(w, r, err)
		return
	}
	q := r.URL.Query()
	p, err := d.Problems.ImportAs(r.Context(), pk, auth.UserFrom(r.Context()).ID,
		ImportOptions{OnConflict: q.Get("on_conflict"), Slug: q.Get("slug"), FileName: q.Get("file_name")})
	var conflict *SlugConflictError
	var live *ReplaceLiveError
	switch {
	case errors.As(err, &conflict):
		d.writeImportConflict(w, r, conflict.ExistingID, conflict.Suggested, "conflict", conflict.Error())
		return
	case errors.As(err, &live):
		d.writeImportConflict(w, r, live.ExistingID, "", "problem_live", d.replaceRefusal(r.Context(), live))
		return
	case err != nil:
		d.problemError(w, r, err)
		return
	}
	d.Log.Info("problem imported", "by", auth.UserFrom(r.Context()).ID, "problem_id", p.ID, "tests", len(p.Tests), "ignored", len(pk.Ignored))
	var ignored []string
	for _, name := range pk.Ignored {
		ignored = append(ignored, fmt.Sprintf("Ignored %s: podium does not use it yet.", name))
	}
	d.writeProblem(w, r, http.StatusCreated, p, ignored...)
}

// existingJSON is the problem a pack's slug collides with, as the import
// conflict answer describes it: the contests that use it are listed only
// when the viewer manages them and counted otherwise.
type existingJSON struct {
	ID                 int64         `json:"id"`
	Title              string        `json:"title"`
	Slug               string        `json:"slug"`
	LiveContests       []LiveContest `json:"live_contests"`
	HiddenLiveContests int           `json:"hidden_live_contests"`
	OpenContests       []LiveContest `json:"open_contests"`
	HiddenOpenContests int           `json:"hidden_open_contests"`
}

// manageable splits contests into those the viewer manages and a count of
// the rest. Without a way to tell, none are shown.
func (d *Handlers) manageable(ctx context.Context, list []LiveContest) ([]LiveContest, int, error) {
	shown := []LiveContest{}
	if d.CanManageContest == nil {
		return shown, len(list), nil
	}
	hidden := 0
	for _, c := range list {
		allowed, err := d.CanManageContest(ctx, c.ContestID, auth.UserFrom(ctx))
		if err != nil {
			return nil, 0, err
		}
		if allowed {
			shown = append(shown, c)
		} else {
			hidden++
		}
	}
	return shown, hidden, nil
}

func (d *Handlers) describeExisting(ctx context.Context, id int64) (*existingJSON, error) {
	p, err := d.Problems.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &existingJSON{ID: p.ID, Title: p.Title, Slug: p.Slug}
	live, err := d.Problems.LiveContests(ctx, id)
	if err != nil {
		return nil, err
	}
	if out.LiveContests, out.HiddenLiveContests, err = d.manageable(ctx, live); err != nil {
		return nil, err
	}
	open, err := d.Problems.OpenContests(ctx, id)
	if err != nil {
		return nil, err
	}
	// A running contest is open too; list each contest once, as live.
	notLive := open[:0:0]
	for _, c := range open {
		if !slices.ContainsFunc(live, func(l LiveContest) bool { return l.ContestID == c.ContestID }) {
			notLive = append(notLive, c)
		}
	}
	out.OpenContests, out.HiddenOpenContests, err = d.manageable(ctx, notLive)
	return out, err
}

func (d *Handlers) writeImportConflict(w http.ResponseWriter, r *http.Request, id int64, suggested, code, message string) {
	existing, err := d.describeExisting(r.Context(), id)
	if err != nil {
		d.problemError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusConflict, map[string]httpx.APIError{"error": {Code: code, Message: message,
		SuggestedSlug: suggested, Existing: existing}})
}

// replaceRefusal is the sentence for a replace refused by a running contest,
// naming the first contest the viewer manages.
func (d *Handlers) replaceRefusal(ctx context.Context, e *ReplaceLiveError) string {
	title := "This problem"
	if p, err := d.Problems.Get(ctx, e.ExistingID); err == nil {
		title = p.Title
	}
	shown, _, err := d.manageable(ctx, e.Live)
	if err != nil || len(shown) == 0 {
		return fmt.Sprintf("%s is in a running contest you do not manage. Edit it from the problem page, where you can update students.", title)
	}
	return fmt.Sprintf("%s is in %s, which is running. Edit it from the problem page, where you can update students.", title, shown[0].Title)
}

func (d *Handlers) GetProblem(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	p, err := d.Problems.Get(r.Context(), id)
	if err == nil && p.Deleted {
		err = ErrDeleted
	}
	if err != nil {
		d.problemError(w, r, err)
		return
	}
	d.writeProblem(w, r, http.StatusOK, p)
}

func (d *Handlers) UpdateProblem(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	var req problemEditJSON
	if !httpx.DecodeJSONLimit(w, r, &req, maxEditBody) {
		return
	}
	e := Edit{Title: req.Title, Slug: req.Slug, Statement: req.StatementMD,
		TimeLimitMS: req.TimeLimitMS, MemoryLimitMB: req.MemoryLimitMB,
		Checker: req.Checker, Epsilon: req.Epsilon, CheckerSource: req.CheckerSource,
		Reference: Source{Language: req.Reference.Language, Source: req.Reference.Source},
		Brute:     fromSourceJSON(req.Brute), Validator: fromSourceJSON(req.Validator),
		Tags: req.Tags, Difficulty: req.Difficulty, Samples: req.Samples,
		Starters: req.Starters, Mode: req.Mode, LockedTop: req.LockedTop, LockedBottom: req.LockedBottom,
		By: auth.UserFrom(r.Context()).ID, Reason: req.Reason}
	for _, st := range req.Subtasks {
		e.Subtasks = append(e.Subtasks, Subtask{Points: st.Points, Title: st.Title, Tests: st.Tests, GeneratorArgs: st.GeneratorArgs})
	}
	if req.Generator != nil || req.Plan != nil {
		g, err := d.generatorEdit(r, id, req.Generator, req.Plan)
		if err != nil {
			d.problemError(w, r, err)
			return
		}
		e.Generator = g
	}
	p, err := d.Problems.Update(r.Context(), id, e)
	if err != nil {
		d.problemError(w, r, err)
		return
	}
	d.writeProblem(w, r, http.StatusOK, p)
}

// generatorEdit builds the generator part of a save from the raw fields.
// When only one of them was sent, the other keeps its stored value.
func (d *Handlers) generatorEdit(r *http.Request, id int64, rawGen, rawPlan json.RawMessage) (*GeneratorEdit, error) {
	var cur *Problem
	if rawGen == nil || rawPlan == nil {
		var err error
		if cur, err = d.Problems.Get(r.Context(), id); err != nil {
			return nil, err
		}
	}
	g := &GeneratorEdit{}
	if rawGen != nil {
		var src *sourceJSON
		if err := json.Unmarshal(rawGen, &src); err != nil {
			return nil, FieldErrors{"generator": "Send the generator as {language, source} or null."}
		}
		g.Source = fromSourceJSON(src)
	} else {
		g.Source = cur.Generator
	}
	if rawPlan != nil {
		var plan []planJSON
		if err := json.Unmarshal(rawPlan, &plan); err != nil {
			return nil, FieldErrors{"plan": "Send the plan as a list of {idx, subtask, seed, args}."}
		}
		for _, t := range plan {
			g.Plan = append(g.Plan, PlannedTest{Test: t.Idx, Subtask: t.Subtask, Seed: t.Seed, Args: t.Args})
		}
	} else {
		g.Plan = cur.Plan
	}
	return g, nil
}

func (d *Handlers) ReplaceTests(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	body, ok := readZipBody(w, r)
	if !ok {
		return
	}
	release, ok := withPackSlot(w, r)
	if !ok {
		return
	}
	defer release()
	note := RevisionNote{By: auth.UserFrom(r.Context()).ID, Reason: r.URL.Query().Get("reason")}
	p, err := d.Problems.ReplaceTests(r.Context(), id, body, note)
	if err != nil {
		d.problemError(w, r, err)
		return
	}
	d.Log.Info("tests replaced", "by", auth.UserFrom(r.Context()).ID, "problem_id", id, "tests", len(p.Tests))
	d.writeProblem(w, r, http.StatusOK, p)
}

func (d *Handlers) DownloadTest(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	idx, err := strconv.Atoi(r.PathValue("idx"))
	part := r.PathValue("part")
	if err != nil || (part != "input" && part != "output") {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such test file.")
		return
	}
	sha, err := d.Problems.TestBlob(r.Context(), id, idx, part == "output")
	if errors.Is(err, ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such test file.")
		return
	}
	if err != nil {
		d.internalError(w, r, err)
		return
	}
	f, err := d.Problems.Blobs.Open(sha)
	if err != nil {
		d.internalError(w, r, err)
		return
	}
	defer f.Close()
	ext := map[string]string{"input": "in", "output": "out"}[part]
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="test-%02d.%s"`, idx, ext))
	w.Header().Set("Cache-Control", "no-store")
	io.Copy(w, f)
}

func (d *Handlers) ExportProblem(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	p, err := d.Problems.Get(r.Context(), id)
	if err == nil && p.Deleted {
		err = ErrDeleted
	}
	if err != nil {
		d.problemError(w, r, err)
		return
	}
	release, ok := withPackSlot(w, r)
	if !ok {
		return
	}
	defer release()
	// Streamed: only one test file is in memory at a time. An error part
	// way can no longer change the status, so it is logged and the
	// download ends short.
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.zip"`, p.PackSlug()))
	w.Header().Set("Cache-Control", "no-store")
	err = WritePack(w, p, func(sha string) ([]byte, error) { return d.Problems.Blobs.Read(sha, MaxPackFile+1) })
	if err != nil {
		d.Log.Error("export failed part way", "problem_id", id, "err", err)
	}
}

func (d *Handlers) ArchiveProblem(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	if err := d.Problems.Archive(r.Context(), id); err != nil {
		d.problemError(w, r, err)
		return
	}
	d.Log.Info("problem archived", "by", auth.UserFrom(r.Context()).ID, "problem_id", id)
	w.WriteHeader(http.StatusNoContent)
}

// DeleteProblem tombstones a problem. The route is guarded by admin; the
// service decides owner versus admin.
func (d *Handlers) DeleteProblem(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	u := auth.UserFrom(r.Context())
	if err := d.Problems.Delete(r.Context(), id, auth.Actor{ID: u.ID, Email: u.Email, Role: u.Role}); err != nil {
		d.problemError(w, r, err)
		return
	}
	d.Log.Info("problem deleted", "by", u.ID, "problem_id", id)
	w.WriteHeader(http.StatusNoContent)
}

// GetDeleteInfo is what the delete dialog shows: whether the problem was
// used and the contests that hold it.
func (d *Handlers) GetDeleteInfo(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	info, err := d.Problems.DeleteInfo(r.Context(), id)
	if err != nil {
		d.problemError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, info)
}

type deletedProblemJSON struct {
	ID        int64  `json:"id"`
	Slug      string `json:"slug"`
	Title     string `json:"title"`
	DeletedAt int64  `json:"deleted_at"`
	DeletedBy string `json:"deleted_by"`
	Used      bool   `json:"used"`
}

// ListDeletedProblems lists the tombstones for admins and the owner.
func (d *Handlers) ListDeletedProblems(w http.ResponseWriter, r *http.Request) {
	list, err := d.Problems.ListDeleted(r.Context())
	if err != nil {
		d.internalError(w, r, err)
		return
	}
	out := make([]deletedProblemJSON, 0, len(list))
	for _, e := range list {
		out = append(out, deletedProblemJSON{ID: e.ID, Slug: e.Slug, Title: e.Title, DeletedAt: e.DeletedAt.UnixMilli(), DeletedBy: e.DeletedBy, Used: e.Used})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"problems": out})
}

// RestoreProblem brings an archived problem back. The body's slug is optional:
// empty gives the original slug back, or answers 409 with a free one.
func (d *Handlers) RestoreProblem(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	var req struct {
		Slug string `json:"slug"`
	}
	if r.ContentLength != 0 && !httpx.DecodeJSON(w, r, &req) {
		return
	}
	p, err := d.Problems.Restore(r.Context(), id, strings.TrimSpace(req.Slug))
	if err != nil {
		d.problemError(w, r, err)
		return
	}
	d.Log.Info("problem restored", "by", auth.UserFrom(r.Context()).ID, "problem_id", id)
	d.writeProblem(w, r, http.StatusOK, p)
}

func (d *Handlers) ValidateProblem(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	v, err := d.Problems.RequestValidation(r.Context(), id, auth.UserFrom(r.Context()).ID)
	if err != nil {
		d.problemError(w, r, err)
		return
	}
	d.Log.Info("validation queued", "by", auth.UserFrom(r.Context()).ID, "problem_id", id, "validation_id", v.ID)
	httpx.WriteJSON(w, http.StatusAccepted, validationOut(v))
}

// ReplaceWithRewrite puts an AI rewrite on the problem in the path (stage W)
// and queues Validate on it. The body names the rewrite and the fingerprint
// the wizard gave when the rewrite began.
func (d *Handlers) ReplaceWithRewrite(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	var req struct {
		DraftID int64  `json:"draft_id"`
		Base    string `json:"base"`
		// TZ is the browser's IANA zone, so the copy's date is the day the
		// organiser saw in the confirm dialog.
		TZ string `json:"tz"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if req.DraftID <= 0 || req.Base == "" || len(req.Base) > maxRewriteBase {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Say which rewrite replaces the problem and what it was made from.")
		return
	}
	var loc *time.Location
	if req.TZ != "" && len(req.TZ) <= 64 {
		if l, err := time.LoadLocation(req.TZ); err == nil {
			loc = l
		}
	}
	u := auth.UserFrom(r.Context())
	p, kept, err := d.Problems.ReplaceWithRewrite(r.Context(), id, req.DraftID, req.Base, u.ID, loc)
	if err != nil {
		d.problemError(w, r, err)
		return
	}
	d.Log.Info("problem replaced by an AI rewrite", "by", u.ID, "problem_id", p.ID, "draft_id", req.DraftID, "copy_id", kept.ID)
	out := map[string]any{"problem_id": p.ID, "copy_id": kept.ID, "copy_title": kept.Title}
	out["validation_queued"], out["not_ready"] = d.queueValidation(r.Context(), id, u.ID)
	httpx.WriteJSON(w, http.StatusOK, out)
}

// queueValidation queues Validate on a problem a request just changed. It
// says whether that worked and, when the content cannot be validated yet,
// what is missing; a fault is logged and reads as not queued.
func (d *Handlers) queueValidation(ctx context.Context, id, by int64) (queued bool, notReady []string) {
	_, err := d.Problems.RequestValidation(ctx, id, by)
	var nr *NotReadyError
	switch {
	case err == nil:
		return true, []string{}
	case errors.As(err, &nr):
		return false, nr.Problems
	default:
		d.Log.Warn("validation not queued", "problem_id", id, "err", err)
		return false, []string{}
	}
}

// maxHistory bounds the history list.
const maxHistory = 50

type historyEntryJSON struct {
	ID           int64  `json:"id"`
	Rev          int    `json:"rev"`
	CreatedAt    int64  `json:"created_at"`
	CreatedBy    int64  `json:"created_by"`
	Reason       string `json:"reason"`
	Current      bool   `json:"current"`
	CanBringBack bool   `json:"can_bring_back"`
}

// ListRevisions answers a problem's history: its newest revisions, newest
// first, each with whether it can be brought back.
func (d *Handlers) ListRevisions(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	p, err := d.Problems.Get(r.Context(), id)
	if err == nil && p.Deleted {
		err = ErrDeleted
	}
	if err != nil {
		d.problemError(w, r, err)
		return
	}
	list, total, err := d.Problems.History(r.Context(), id, maxHistory)
	if err != nil {
		d.internalError(w, r, err)
		return
	}
	out := make([]historyEntryJSON, 0, len(list))
	for _, e := range list {
		out = append(out, historyEntryJSON{e.Revision.ID, e.Revision.Rev, e.Revision.CreatedAt.UnixMilli(), e.Revision.CreatedBy,
			e.Revision.Reason, e.Current, e.CanBringBack})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"revisions": out, "total": total})
}

// BringBack writes a revision in the path back onto the problem and queues
// Validate on it (stage H).
func (d *Handlers) BringBack(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	revID, err := strconv.ParseInt(r.PathValue("revision"), 10, 64)
	if err != nil || revID <= 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such version.")
		return
	}
	u := auth.UserFrom(r.Context())
	p, rev, err := d.Problems.BringBack(r.Context(), id, revID, u.ID)
	if err != nil {
		d.problemError(w, r, err)
		return
	}
	d.Log.Info("version brought back", "by", u.ID, "problem_id", p.ID, "from_revision_id", revID, "revision_id", rev.ID)
	out := map[string]any{"problem_id": p.ID, "revision_id": rev.ID, "rev": rev.Rev}
	out["validation_queued"], out["not_ready"] = d.queueValidation(r.Context(), id, u.ID)
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (d *Handlers) GetValidation(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	v, err := d.Problems.LatestValidation(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "This problem has not been validated yet.")
		return
	}
	if err != nil {
		d.internalError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, validationOut(v))
}

type revisionRefJSON struct {
	ID  int64 `json:"id"`
	Rev int   `json:"rev"`
}

// addRevisions fills Problem's revision fields: the newest revision and
// the running contests that pin the problem.
func (d *Handlers) addRevisions(ctx context.Context, p *Problem, out *problemJSON) error {
	list, _, _, err := d.Problems.Revisions(ctx, p.ID, 1)
	if err != nil {
		return err
	}
	if len(list) > 0 {
		out.Revision = &revisionRefJSON{list[0].ID, list[0].Rev}
	}
	out.LiveContests, err = d.Problems.LiveContests(ctx, p.ID)
	if err != nil {
		return err
	}
	open, err := d.Problems.OpenContests(ctx, p.ID)
	if err != nil {
		return err
	}
	out.OpenContests = []LiveContest{}
	if d.CanManageContest == nil {
		out.LiveContests = []LiveContest{}
		out.HiddenOpenContests = len(open)
		return nil
	}
	for _, contest := range open {
		allowed, err := d.CanManageContest(ctx, contest.ContestID, auth.UserFrom(ctx))
		if err != nil {
			return err
		}
		if allowed {
			out.OpenContests = append(out.OpenContests, contest)
		} else {
			out.HiddenOpenContests++
		}
	}
	visible := out.LiveContests[:0]
	for _, contest := range out.LiveContests {
		allowed, err := d.CanManageContest(ctx, contest.ContestID, auth.UserFrom(ctx))
		if err != nil {
			return err
		}
		if allowed {
			visible = append(visible, contest)
		}
	}
	out.LiveContests = visible
	return nil
}

// maxCheckBody bounds a language check: a 64 KB solution as JSON.
const maxCheckBody = 128 << 10

// GetProof returns the state of the problem's language checks.
func (d *Handlers) GetProof(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	st, err := d.Problems.ProofState(r.Context(), id)
	if err != nil {
		d.problemError(w, r, err)
		return
	}
	st.ServerNow = time.Now().UnixMilli()
	httpx.WriteJSON(w, http.StatusOK, st)
}

// CheckLanguage queues one proof round of an offered language from a pasted
// solution. It changes nothing on the problem, pass or fail.
func (d *Handlers) CheckLanguage(w http.ResponseWriter, r *http.Request) {
	id, ok := problemID(w, r)
	if !ok {
		return
	}
	lang := r.PathValue("language")
	if ExtByLanguage[lang] == "" {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", BadLanguageMessage)
		return
	}
	var body struct {
		Solution string `json:"solution"`
	}
	if !httpx.DecodeJSONLimit(w, r, &body, maxCheckBody) {
		return
	}
	if strings.TrimSpace(body.Solution) == "" || len(body.Solution) > MaxSource {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Paste a solution of at most 64 KB.")
		return
	}
	by := auth.UserFrom(r.Context()).ID
	if err := d.Problems.RequestLanguageProof(r.Context(), id, by, ProofRequest{Language: lang, Solution: body.Solution}); err != nil {
		d.problemError(w, r, err)
		return
	}
	d.Log.Info("language check queued", "by", by, "problem_id", id, "language", lang)
	httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"state": "checking", "language": lang, "server_now": time.Now().UnixMilli()})
}

// RemoveProblemTag removes one tag from multiple problems.
func (d *Handlers) RemoveProblemTag(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
		Tag string  `json:"tag"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > 500 {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Send between 1 and 500 problem ids.")
		return
	}
	for _, id := range req.IDs {
		if id <= 0 {
			httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Problem ids must be positive.")
			return
		}
	}
	if strings.TrimSpace(req.Tag) == "" {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Choose a tag to remove.")
		return
	}
	changed, err := d.Problems.RemoveTag(r.Context(), req.IDs, req.Tag, auth.UserFrom(r.Context()).ID)
	if err != nil {
		if errors.Is(err, ErrAIDraftTag) {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "ai_draft_tag", "The AI draft tag cannot be removed.")
			return
		}
		var fields FieldErrors
		if errors.As(err, &fields) {
			msg := fields["ids"]
			if msg == "" {
				for _, v := range fields {
					if v != "" {
						msg = v
						break
					}
				}
			}
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]httpx.APIError{"error": {
				Code: "bad_request", Message: msg, Fields: fields,
			}})
			return
		}
		d.internalError(w, r, err)
		return
	}
	if changed == nil {
		changed = []int64{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"changed": changed})
}
