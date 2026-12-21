// Package httpapi wires podium-server's HTTP routes: the JSON API under
// /api/, the health check, and the embedded web app for everything else.
// It holds the route table, with the role each route needs, and the
// cross-cutting middleware: security headers, the cross-site request
// check, sign-in and session authentication, rate limits, panic recovery
// and request logging. The handlers live next to their domain (http.go in
// auth, problems, submissions, contests, integrity and ai; ops for the
// health check and metrics). Route shapes are documented in docs/API.md.
package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/Sarthaks-24/podium/internal/ai"
	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/contests"
	"github.com/Sarthaks-24/podium/internal/events"
	"github.com/Sarthaks-24/podium/internal/export"
	"github.com/Sarthaks-24/podium/internal/httpx"
	"github.com/Sarthaks-24/podium/internal/integrity"
	"github.com/Sarthaks-24/podium/internal/jobs"
	"github.com/Sarthaks-24/podium/internal/ops"
	"github.com/Sarthaks-24/podium/internal/problems"
	"github.com/Sarthaks-24/podium/internal/safego"
	"github.com/Sarthaks-24/podium/internal/seb"
	"github.com/Sarthaks-24/podium/internal/submissions"
)

// Deps are the services the routes use.
type Deps struct {
	DB     *sql.DB
	Log    *slog.Logger
	WebApp http.Handler
	// Auth applies the identity rules; IdP is the sign-in provider.
	Auth *auth.Service
	IdP  IdentityProvider
	// BaseURL is the public origin, used for cookie flags and the
	// cross-site check.
	BaseURL string
	// SessionSecret signs the sign-in state cookie.
	SessionSecret []byte
	// Problems is the problem bank.
	Problems *problems.Service
	// Submissions runs and judges students' code; Hub carries live
	// updates to browsers.
	Submissions *submissions.Service
	Hub         *events.Hub
	// Battles is the shared battles service; nil builds one per Deps.
	Battles BattleService
	// Contests runs contests: schedules, access, standings, clarifications.
	Contests *contests.Service
	// Integrity runs integrity checks after a contest and keeps the review
	// cases. Its routes need Contests too.
	Integrity *integrity.Service
	// AI is the wizard's in-memory state: pasted keys, one call per
	// admin, wizard runs. Its routes are mounted only when it is set.
	AI *ai.Wizard
	// Export builds personal data exports; nil builds one from DB and now.
	Export *export.Service

	// reads limits heavy reads per user; New sets it.
	reads *readLimiter
	// preAuthLimit is the per-address budget before sign-in and flows the
	// sign-in attempts already finished (preauth.go). New sets both;
	// tests may set preAuthLimit first.
	preAuthLimit   *ipLimiter
	signInLimiter  *ipLimiter
	authFailLimit  *ipLimiter
	googleInFlight chan struct{}
	known          *knownSessions
	flows          *usedFlows
	// sebStreams and sebThrottle serve the SEB login (seb_login.go); New sets them.
	sebStreams *sebStreams
	// sebProcessStart is when this process started; a SEB session last seen
	// before it ended in an outage and its relaunch costs no reconnect.
	sebProcessStart time.Time
	sebThrottle     *seb.LoginThrottle
	// Mode is the run mode (testing, dev or production). Testing mode has
	// no Google sign-in; instead anyone at this machine signs in with a
	// form.
	Mode string
	// Version is the server's release version, shown in the metrics.
	Version string
	// DBPath and BackupDir feed the Dashboard's Live tab (database size,
	// disk free, the last backup); either may be empty.
	DBPath    string
	BackupDir string
}

// New returns the root handler.
func New(d Deps) http.Handler {
	d.reads = newReadLimiter()
	if d.preAuthLimit == nil {
		d.preAuthLimit = newIPLimiter(PreAuthBurst, PreAuthRate, nil)
	}
	if d.signInLimiter == nil {
		d.signInLimiter = newIPLimiter(SignInBurst, SignInRate, nil)
	}
	if d.authFailLimit == nil {
		d.authFailLimit = newIPLimiter(AuthFailBurst, AuthFailRate, nil)
	}
	if d.googleInFlight == nil {
		d.googleInFlight = make(chan struct{}, GoogleMaxInFlight)
	}
	if d.known == nil {
		d.known = newKnownSessions(nil)
	}
	d.flows = newUsedFlows()
	if d.sebProcessStart.IsZero() {
		d.sebProcessStart = d.now()
	}
	if d.sebStreams == nil {
		d.sebStreams = newSEBStreams()
	}
	if d.sebThrottle == nil {
		d.sebThrottle = seb.NewLoginThrottle()
		d.sebThrottle.Now = d.now
	}
	// A session the server ends takes its provider keys with it.
	if d.Auth != nil && d.AI != nil && d.Auth.OnSessionsEnded == nil {
		d.Auth.OnSessionsEnded = d.AI.ForgetSessions
	}

	health := &ops.Handlers{DB: d.DB, Log: d.Log, Jobs: d.queue(), Hub: d.Hub, Version: d.Version, DBPath: d.DBPath, BackupDir: d.BackupDir}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", d.preAuth(health.Health))

	mux.HandleFunc("GET /api/auth/config", d.preAuth(d.authConfig))
	if d.Mode == "testing" {
		mux.HandleFunc("POST /api/auth/test-signin", d.signInLimit(false, d.testSignIn))
	} else {
		// googleStart only seals a cookie (no outbound call); googleCallback
		// validates the sealed flow and state before acquiring googleInFlight
		// so one NAT insider cannot lock out a campus (V227-105, AU-1).
		mux.HandleFunc("GET /api/auth/google/start", d.googleStart)
		mux.HandleFunc("GET /api/auth/google/callback", d.googleCallback)
	}
	mux.HandleFunc("POST /api/auth/logout", d.preAuth(d.logout))
	people := &auth.Handlers{Auth: d.Auth, Log: d.Log, Now: d.now}
	mux.HandleFunc("GET /api/me", d.requireScopedRole(auth.Student, people.Me))
	mux.HandleFunc("GET /api/me/profile", d.requireRole(auth.Student, people.MyProfile))
	mux.HandleFunc("PUT /api/me/preferences", d.requireRole(auth.Student, people.SetPreferences))
	mux.HandleFunc("PUT /api/me/leaderboards", d.requireRole(auth.Student, people.SetLeaderboards))
	mux.HandleFunc("PUT /api/me/keep-signed-in", d.requireRole(auth.Student, d.setKeep))

	owner := func(h http.HandlerFunc) http.HandlerFunc { return d.requireRole(auth.Owner, h) }
	// Admins manage students and organisers; which person they may change
	// is decided per person inside auth (rules.go), not by the route alone.
	admin := func(h http.HandlerFunc) http.HandlerFunc { return d.requireRole(auth.Admin, h) }
	mux.HandleFunc("GET /api/admin/people", admin(people.ListPeople))
	mux.HandleFunc("POST /api/admin/people", admin(people.GrantRole))
	mux.HandleFunc("DELETE /api/admin/people/{id}", admin(people.RevokeRole))
	mux.HandleFunc("POST /api/admin/accounts/reset-google", owner(people.ResetGoogleAccount))
	mux.HandleFunc("POST /api/admin/accounts/end-sessions", admin(people.EndSessions))
	mux.HandleFunc("POST /api/admin/accounts/disable", admin(people.SetAccountDisabled(true)))
	mux.HandleFunc("POST /api/admin/accounts/enable", admin(people.SetAccountDisabled(false)))
	mux.HandleFunc("GET /api/admin/accounts", d.requireRole(auth.Organiser, d.limitReads(people.LookupAccount)))
	mux.HandleFunc("POST /api/admin/people/import", admin(people.ImportPeople))
	mux.HandleFunc("POST /api/admin/people/remove", admin(people.RemovePerson))
	mux.HandleFunc("POST /api/admin/people/let-in", admin(people.LetIn))
	mux.HandleFunc("PUT /api/admin/signin", admin(people.SetSignIn))
	mux.HandleFunc("GET /api/admin/site-audit", admin(people.SiteAudit))
	mux.HandleFunc("PUT /api/admin/site-settings", owner(people.SetSiteSettings))
	mux.HandleFunc("GET /api/admin/keep-signed-in", owner(people.KeepSettings))
	mux.HandleFunc("PUT /api/admin/keep-signed-in", owner(people.SetKeepSettings))

	organiser := func(h http.HandlerFunc) http.HandlerFunc { return d.requireRole(auth.Organiser, h) }
	bank := &problems.Handlers{Problems: d.Problems, Log: d.Log,
		CanManageContest: func(ctx context.Context, id int64, user auth.User) (bool, error) {
			c, err := d.Contests.Get(ctx, id)
			if errors.Is(err, contests.ErrNotFound) {
				return false, nil
			}
			if err != nil {
				return false, err
			}
			access, err := d.Contests.AccessFor(ctx, c, contests.Viewer{UserID: user.ID, Role: user.Role})
			return access == contests.AccessManage, err
		}}
	prompts := &ai.Prompts{DB: d.DB}
	if d.AI != nil {
		prompts.Keys = d.AI.Keys
	}
	bank.Prompts = prompts
	work := &submissions.Handlers{Submissions: d.Submissions, Log: d.Log}
	mux.HandleFunc("GET /api/admin/people/{id}/submissions", admin(work.ListPersonSubmissions))
	d.exportRoutes(mux, admin)
	if d.Contests != nil {
		work.CanReadContestCode = func(ctx context.Context, contestID int64, u auth.User) (bool, error) {
			c, err := d.Contests.Get(ctx, contestID)
			if err != nil {
				return false, err
			}
			a, err := d.Contests.AccessFor(ctx, c, contests.Viewer{UserID: u.ID, Email: u.Email, Role: u.Role})
			return a == contests.AccessManage, err
		}
		work.CodeViewed = d.queueCodeView
	}
	mux.HandleFunc("GET /api/admin/problems", organiser(bank.ListProblems))
	mux.HandleFunc("POST /api/admin/problems/accept", admin(bank.AcceptProblems))
	mux.HandleFunc("POST /api/admin/problems/tags/remove", organiser(bank.RemoveProblemTag))
	mux.HandleFunc("POST /api/admin/problems/{id}/accept/withdraw", admin(bank.WithdrawAcceptance))
	mux.HandleFunc("POST /api/admin/problems", organiser(bank.CreateProblem))
	mux.HandleFunc("POST /api/admin/problems/import", organiser(slowBody(bank.ImportProblem)))
	mux.HandleFunc("GET /api/admin/problems/pack-prompt", organiser(bank.GetPackPrompt))
	mux.HandleFunc("GET /api/admin/problems/{id}", organiser(bank.GetProblem))
	mux.HandleFunc("PUT /api/admin/problems/{id}", organiser(bank.UpdateProblem))
	mux.HandleFunc("DELETE /api/admin/problems/{id}", organiser(bank.ArchiveProblem))
	mux.HandleFunc("POST /api/admin/problems/{id}/restore", organiser(bank.RestoreProblem))
	mux.HandleFunc("GET /api/admin/problems/deleted", admin(bank.ListDeletedProblems))
	mux.HandleFunc("GET /api/admin/problems/{id}/delete-info", admin(bank.GetDeleteInfo))
	mux.HandleFunc("POST /api/admin/problems/{id}/delete", admin(bank.DeleteProblem))
	mux.HandleFunc("PUT /api/admin/problems/{id}/tests", organiser(slowBody(bank.ReplaceTests)))
	mux.HandleFunc("GET /api/admin/problems/{id}/tests/{idx}/{part}", organiser(bank.DownloadTest))
	mux.HandleFunc("GET /api/admin/problems/{id}/export", organiser(bank.ExportProblem))
	mux.HandleFunc("POST /api/admin/problems/{id}/validate", organiser(bank.ValidateProblem))
	mux.HandleFunc("POST /api/admin/problems/{id}/replace-with-rewrite", organiser(bank.ReplaceWithRewrite))
	mux.HandleFunc("GET /api/admin/problems/{id}/revisions", organiser(bank.ListRevisions))
	mux.HandleFunc("POST /api/admin/problems/{id}/revisions/{revision}/bring-back", organiser(bank.BringBack))
	mux.HandleFunc("GET /api/admin/problems/{id}/validation", organiser(bank.GetValidation))
	mux.HandleFunc("POST /api/admin/problems/{id}/generate", organiser(bank.GenerateOutputs))
	mux.HandleFunc("GET /api/admin/problems/{id}/generation", organiser(bank.GetGeneration))
	mux.HandleFunc("POST /api/admin/problems/{id}/generate-inputs", organiser(bank.GenerateInputs))
	mux.HandleFunc("GET /api/admin/problems/{id}/input-generation", organiser(bank.GetInputGeneration))
	mux.HandleFunc("GET /api/admin/problems/{id}/proof", organiser(bank.GetProof))
	mux.HandleFunc("POST /api/admin/problems/{id}/languages/{language}/check", organiser(bank.CheckLanguage))
	if d.AI != nil {
		wizard := &ai.Handlers{Wizard: d.AI, Problems: d.Problems, Prompts: prompts, Hub: d.Hub, Log: d.Log,
			Testing: d.Mode == "testing", SessionToken: d.sessionToken}
		mux.HandleFunc("GET /api/admin/ai/providers", organiser(wizard.GetAIProviders))
		mux.HandleFunc("GET /api/admin/ai/models", organiser(wizard.GetAIModels))
		mux.HandleFunc("GET /api/admin/ai/key", organiser(wizard.GetAIKey))
		mux.HandleFunc("PUT /api/admin/ai/key", organiser(wizard.PutAIKey))
		mux.HandleFunc("DELETE /api/admin/ai/key", organiser(wizard.DeleteAIKey))
		mux.HandleFunc("POST /api/admin/ai/wizard", organiser(wizard.StartWizard))
		mux.HandleFunc("GET /api/admin/ai/wizard/{id}", organiser(wizard.GetWizard))
		mux.HandleFunc("GET /api/admin/ai/wizard/{id}/answer", organiser(wizard.GetWizardAnswer))
		mux.HandleFunc("POST /api/admin/ai/drafts", organiser(slowBody(wizard.PostDraft)))
		mux.HandleFunc("POST /api/admin/ai/answers/open", admin(slowBody(wizard.PostOpenAnswer)))
		mux.HandleFunc("POST /api/admin/problems/{id}/ai-edit", organiser(wizard.AIEdit))
		mux.HandleFunc("POST /api/admin/problems/{id}/ai-edit/{draft}/accept", organiser(wizard.AIEditAccept))
		mux.HandleFunc("DELETE /api/admin/problems/{id}/ai-edit/{draft}", organiser(wizard.AIEditReject))
		mux.HandleFunc("POST /api/admin/problems/{id}/languages/{language}/ai-fix", organiser(wizard.AIFix))
		// Admins and the owner reach these; the role by kind (owner: the
		// rules, admin: the preferences) is checked inside.
		mux.HandleFunc("GET /api/admin/ai/prompts", admin(wizard.GetPrompts))
		mux.HandleFunc("PUT /api/admin/ai/prompts/{kind}", admin(wizard.PutPrompt))
		mux.HandleFunc("POST /api/admin/ai/prompts/{kind}/reset", admin(wizard.ResetPrompt))
	}

	// The organisers' workspace: an organiser tries a problem from the bank
	// ("Try as a student"). Students reach the same workspace through the
	// contest routes under /api/contests/{slug}/problems/{label} below.
	mux.HandleFunc("GET /api/workspace/{problem}", organiser(d.limitReads(work.GetWorkspace)))
	mux.HandleFunc("PUT /api/workspace/{problem}/draft", organiser(work.SaveDraft))
	mux.HandleFunc("POST /api/workspace/{problem}/run", organiser(work.RunCode))
	mux.HandleFunc("POST /api/workspace/{problem}/submit", organiser(work.SubmitCode))
	mux.HandleFunc("POST /api/workspace/{problem}/events", organiser(work.RecordEvents))
	mux.HandleFunc("GET /api/submissions/{id}", d.requireScopedRole(auth.Student, work.GetSubmission))
	mux.HandleFunc("GET /api/runs/{id}", d.requireScopedRole(auth.Student, work.GetRun))
	if d.Submissions != nil && d.Submissions.Jobs != nil {
		mux.HandleFunc("GET /api/admin/metrics", organiser(health.Metrics))
		mux.HandleFunc("GET /api/admin/live", admin(health.Live))
	}
	mux.HandleFunc("GET /api/events", d.requireScopedRole(auth.Student, d.eventStream))

	battleSvc := d.battleService()
	d.battleRoutes(mux, battleSvc, organiser)
	d.pointsRoutes(mux, admin, owner)
	d.bansRoutes(mux, organiser)
	if d.Contests != nil {
		console := &contests.Handlers{Contests: d.Contests, Auth: d.Auth, Submissions: d.Submissions, Problems: d.Problems, Log: d.Log,
			BaseURL: d.BaseURL, Battles: battleSvc, SEBLive: sebLive{d}}
		d.contestRoutes(mux, console)
		mux.HandleFunc("GET /seb/{slug}/file/{token}/contest.seb", d.preAuth(console.ServeSEBFile))
		mux.HandleFunc("GET /seb/{slug}/login", d.sebLoginPage)
		mux.HandleFunc("POST /api/seb/{slug}/login", d.sebLogin)
		mux.HandleFunc("GET /api/admin/contests/{id}/audit", organiser(console.ContestAudit))
		if d.Integrity != nil {
			review := &integrity.Handlers{Integrity: d.Integrity, Contests: d.Contests, Organised: console.OrganisedContest, Log: d.Log, CodeViewed: d.queueCodeView}
			mux.HandleFunc("POST /api/admin/contests/{id}/integrity/run", organiser(review.RunIntegrity))
			mux.HandleFunc("GET /api/admin/contests/{id}/integrity", organiser(d.limitReads(review.GetIntegrity)))
			mux.HandleFunc("GET /api/admin/contests/{id}/integrity/pairs.csv", organiser(d.limitReads(review.ExportPairs)))
			mux.HandleFunc("GET /api/admin/contests/{id}/integrity/signals/{signal}/pair", organiser(d.limitReads(review.GetIntegrityPair)))
			mux.HandleFunc("GET /api/admin/contests/{id}/integrity/timeline/{user}", organiser(d.limitReads(review.GetIntegrityTimeline)))
			mux.HandleFunc("GET /api/admin/contests/{id}/integrity/counts", organiser(d.limitReads(review.GetIntegrityCounts)))
			mux.HandleFunc("GET /api/admin/contests/{id}/integrity/cases", organiser(d.limitReads(review.ListIntegrityCases)))
			mux.HandleFunc("PUT /api/admin/contests/{id}/integrity/cases/{user}", organiser(review.DecideIntegrityCase))
		}
	}

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "This API route does not exist.")
	})
	mux.Handle("/", d.WebApp)
	// Recover sits inside LogRequests so a request that panics is still
	// logged with its 500. In testing mode localOnlyAll refuses anything
	// that did not come from this machine's own browser.
	return httpx.LogRequests(d.Log, httpx.Recover(d.Log, securityHeaders(d.localOnlyAll(newInFlight().limit(d.sessionCookieName(), d.sameOrigin(mux))))))
}

// contestRoutes mounts the contest API. Student routes need
// a signed-in user and apply the contest's own access rules; organiser
// routes need the organiser role or above.
func (d Deps) contestRoutes(mux *http.ServeMux, console *contests.Handlers) {
	signedIn := func(h http.HandlerFunc) http.HandlerFunc { return d.requireRole(auth.Student, h) }
	organiser := func(h http.HandlerFunc) http.HandlerFunc { return d.requireRole(auth.Organiser, h) }
	scoped := func(h http.HandlerFunc) http.HandlerFunc { return d.requireScopedRole(auth.Student, h) }
	admin := func(h http.HandlerFunc) http.HandlerFunc { return d.requireRole(auth.Admin, h) }
	mux.HandleFunc("GET /api/contests", signedIn(d.limitReads(console.ListContests)))
	mux.HandleFunc("GET /api/me/contests", signedIn(d.limitReads(console.MyContests)))
	mux.HandleFunc("GET /api/contests/{slug}", scoped(d.limitReads(console.GetContest)))
	mux.HandleFunc("POST /api/contests/{slug}/start", scoped(d.requireSEB(console.StartContest)))
	mux.HandleFunc("GET /api/contests/{slug}/problems/{label}", scoped(d.limitReads(d.requireSEB(console.GetContestWorkspace))))
	mux.HandleFunc("PUT /api/contests/{slug}/problems/{label}/draft", scoped(d.requireSEB(console.SaveContestDraft)))
	mux.HandleFunc("POST /api/contests/{slug}/problems/{label}/run", scoped(d.requireSEB(console.RunContestCode)))
	mux.HandleFunc("POST /api/contests/{slug}/problems/{label}/submit", scoped(d.requireSEB(console.SubmitContestCode)))
	mux.HandleFunc("POST /api/contests/{slug}/problems/{label}/events", scoped(d.requireSEB(console.RecordContestEvents)))
	mux.HandleFunc("POST /api/contests/{slug}/exam/exit", scoped(d.requireSEB(console.RecordExamExit)))
	mux.HandleFunc("POST /api/contests/{slug}/exam/finish", scoped(d.requireSEB(console.FinishExam)))
	mux.HandleFunc("POST /api/contests/{slug}/exam/sign", scoped(d.requireSEB(console.RecordExamSign)))
	mux.HandleFunc("POST /api/contests/{slug}/exam/flag", scoped(d.requireSEB(console.RecordExamFlag)))
	mux.HandleFunc("POST /api/contests/{slug}/exam/window", scoped(d.limitReads(d.requireSEB(console.ClaimExamWindow))))
	mux.HandleFunc("GET /api/contests/{slug}/standings", scoped(d.limitReads(console.GetStandings)))
	mux.HandleFunc("GET /api/contests/{slug}/seb/exit", scoped(d.requireSEB(console.GetSEBExit)))
	mux.HandleFunc("POST /api/contests/{slug}/seb/exit", scoped(d.requireSEB(console.PostSEBExit)))
	mux.HandleFunc("POST /api/contests/{slug}/seb/run-password", signedIn(console.CreateRunPassword))
	mux.HandleFunc("GET /api/contests/{slug}/seb/run", signedIn(console.GetRunPassword))
	mux.HandleFunc("POST /api/contests/{slug}/clarifications", scoped(console.AskClarification))

	mux.HandleFunc("GET /api/admin/contests", organiser(console.ListAdminContests))
	mux.HandleFunc("POST /api/admin/contests", organiser(console.CreateContest))
	mux.HandleFunc("GET /api/admin/contests/{id}", organiser(console.GetAdminContest))
	mux.HandleFunc("PUT /api/admin/contests/{id}", organiser(console.UpdateContest))
	mux.HandleFunc("GET /api/admin/contests/{id}/organisers", organiser(console.ListOrganisers))
	mux.HandleFunc("GET /api/admin/contests/{id}/organisers/candidates", organiser(d.limitReads(console.OrganiserCandidates)))
	mux.HandleFunc("POST /api/admin/contests/{id}/organisers", organiser(console.AddOrganiser))
	mux.HandleFunc("DELETE /api/admin/contests/{id}/organisers/{user}", organiser(console.RemoveOrganiser))
	mux.HandleFunc("GET /api/admin/contests/{id}/invites", organiser(console.ListInvites))
	mux.HandleFunc("GET /api/admin/contests/{id}/invites/candidates", organiser(d.limitReads(console.InviteCandidates)))
	mux.HandleFunc("POST /api/admin/contests/{id}/invites", organiser(console.AddInvites))
	mux.HandleFunc("POST /api/admin/contests/{id}/invites/paste", organiser(console.PasteInvites))
	mux.HandleFunc("DELETE /api/admin/contests/{id}/invites/{user}", organiser(console.RemoveInvite))
	mux.HandleFunc("DELETE /api/admin/contests/{id}", organiser(console.ArchiveContest))
	mux.HandleFunc("POST /api/admin/contests/{id}/restore", organiser(console.RestoreContest))
	mux.HandleFunc("POST /api/admin/contests/{id}/clone", organiser(console.CloneContest))
	mux.HandleFunc("PUT /api/admin/contests/{id}/problems", organiser(console.SetContestProblems))
	mux.HandleFunc("POST /api/admin/contests/{id}/problems/add", organiser(console.AddProblems))
	mux.HandleFunc("PUT /api/admin/contests/{id}/problems/{label}/revision", organiser(console.UpdatePin))
	mux.HandleFunc("PUT /api/admin/contests/{id}/extensions/{user}", organiser(console.SetExtension))
	mux.HandleFunc("POST /api/admin/contests/{id}/extend", organiser(console.ExtendContest))
	mux.HandleFunc("GET /api/admin/contests/{id}/exam", organiser(console.ExamPage))
	mux.HandleFunc("POST /api/admin/contests/{id}/exam/{user}/let-back", organiser(console.LetBackExam))
	mux.HandleFunc("PUT /api/admin/contests/{id}/exam/{user}/allowance", organiser(console.SetExamAllowance))
	mux.HandleFunc("POST /api/admin/contests/{id}/exam/{user}/reset-exits", organiser(console.ResetExamExits))
	mux.HandleFunc("PUT /api/admin/contests/{id}/exam/{user}/exempt", organiser(console.SetExamExempt))
	mux.HandleFunc("PUT /api/admin/contests/{id}/exam/on-limit", organiser(console.SetExamOnLimit))
	mux.HandleFunc("GET /api/admin/contests/{id}/exam/flags", organiser(console.ListExamFlags))
	mux.HandleFunc("POST /api/admin/contests/{id}/exam/flags/{flag}/review", organiser(console.ReviewExamFlag))
	mux.HandleFunc("PUT /api/admin/contests/{id}/exam/flags/{flag}/edit", admin(console.EditExamFlagReview))
	mux.HandleFunc("PUT /api/admin/contests/{id}/exam/panel-mode", organiser(console.SetExamPanelMode))
	mux.HandleFunc("GET /api/admin/contests/{id}/seb", organiser(console.SEBPage))
	mux.HandleFunc("PUT /api/admin/contests/{id}/seb/master-code", organiser(console.SetSEBMasterCode))
	mux.HandleFunc("GET /api/admin/contests/{id}/seb/file", organiser(console.DownloadSEBFile))
	mux.HandleFunc("PUT /api/admin/contests/{id}/seb/turn-off", organiser(console.SetSEBTurnOff))
	mux.HandleFunc("PUT /api/admin/contests/{id}/seb/{user}/browser-mode", organiser(console.SetSEBBrowserMode))
	mux.HandleFunc("POST /api/admin/contests/{id}/seb/{user}/reconnects/raise", organiser(console.RaiseSEBReconnects))
	mux.HandleFunc("POST /api/admin/contests/{id}/seb/sheet", organiser(console.OpenSEBSheet))
	mux.HandleFunc("POST /api/admin/contests/{id}/seb/checklist", organiser(console.ConfirmSEBMasterCode))
	mux.HandleFunc("POST /api/admin/contests/{id}/seb/{user}/run-password/reveal", organiser(console.RevealRunPassword))
	mux.HandleFunc("POST /api/admin/contests/{id}/seb/flags/{flag}/review", organiser(console.ReviewSEBFlag))
	mux.HandleFunc("POST /api/admin/contests/{id}/pause", organiser(console.PauseContest(true)))
	mux.HandleFunc("POST /api/admin/contests/{id}/resume", organiser(console.PauseContest(false)))
	mux.HandleFunc("GET /api/admin/contests/{id}/submissions", organiser(console.ContestFeed))
	mux.HandleFunc("POST /api/admin/contests/{id}/rejudge", organiser(console.Rejudge))
	mux.HandleFunc("GET /api/admin/contests/{id}/announcements", organiser(console.ListAnnouncements))
	mux.HandleFunc("POST /api/admin/contests/{id}/announcements", organiser(console.PostAnnouncement))
	mux.HandleFunc("GET /api/admin/contests/{id}/clarifications", organiser(console.ListClarifications))
	mux.HandleFunc("PUT /api/admin/contests/{id}/clarifications/{cid}", organiser(console.AnswerClarification))
	mux.HandleFunc("GET /api/admin/contests/{id}/standings", organiser(console.AdminStandings))
	mux.HandleFunc("GET /api/admin/contests/{id}/reveal", organiser(console.GetReveal))
	mux.HandleFunc("POST /api/admin/contests/{id}/reveal", organiser(console.PostReveal))
	mux.HandleFunc("GET /api/admin/contests/{id}/export.csv", organiser(console.ExportCSV))
	mux.HandleFunc("GET /api/admin/contests/{id}/export.json", organiser(console.ExportJSON))
	mux.HandleFunc("GET /api/admin/contests/{id}/stats", organiser(console.ContestStats))
	mux.HandleFunc("PUT /api/admin/contests/{id}/editorial", organiser(console.SetEditorial))
}

// now is the server's clock: the contests service's, which tests replace.
func (d Deps) now() time.Time {
	if d.Contests != nil {
		return d.Contests.Clock()
	}
	return time.Now()
}

func (d Deps) queueCodeView(_ context.Context, contestID, studentID int64, u auth.User) {
	if d.Contests == nil {
		return
	}
	safego.Go(d.Log, "contest-code-view-audit", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := d.Contests.RecordCodeView(ctx, contestID, studentID, contests.Actor{ID: u.ID, Email: u.Email, Role: string(u.Role)}); err != nil && d.Log != nil {
			d.Log.Error("record contest code view", "error", err, "contest_id", contestID)
		}
	})
}

// sessionToken is the request's session cookie; requireRole has already
// checked it.
func (d Deps) sessionToken(r *http.Request) string {
	c, err := r.Cookie(d.sessionCookieName())
	if err != nil {
		return ""
	}
	return c.Value
}

// forgetKey drops the AI key of a session that is ending.
func (d Deps) forgetKey(token string) { d.AI.ForgetKey(token) }

// queue is the judge queue the services share.
func (d Deps) queue() *jobs.Service {
	switch {
	case d.Problems != nil && d.Problems.Jobs != nil:
		return d.Problems.Jobs
	case d.Submissions != nil:
		return d.Submissions.Jobs
	}
	return nil
}

// internalError logs err and answers with a generic 500.
func (d Deps) internalError(w http.ResponseWriter, r *http.Request, err error) {
	httpx.InternalError(d.Log, w, r, err)
}

// contentSecurityPolicy allows only same-origin code. Google avatars are
// the one external image source; inline styles are needed by KaTeX.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: https://lh3.googleusercontent.com; font-src 'self'; connect-src 'self'; " +
	"object-src 'none'; base-uri 'none'; form-action 'self' https://accounts.google.com; frame-ancestors 'none'"

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}
