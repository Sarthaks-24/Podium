package submissions

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/db"
	"github.com/Sarthaks-24/podium/internal/events"
	"github.com/Sarthaks-24/podium/internal/jobs"
	"github.com/Sarthaks-24/podium/internal/judge"
	"github.com/Sarthaks-24/podium/internal/judgeapi"
	"github.com/Sarthaks-24/podium/internal/problems"
)

// Limits on what a student sends.
const (
	MaxSource    = 64 << 10
	MaxInput     = 64 << 10
	maxSampleTxt = 4 << 10
	listLimit    = 20
	maxEvents    = 100
)

// Priorities (lower runs first; validation is 90).
const (
	RunPriority      = 10
	SubmitPriority   = 20 // plus up to 10 for each earlier judged submission
	RejudgePriority  = 50
	PracticePriority = jobs.PracticePriority
	// runGap is the shortest time between two runs by one user.
	runGap = 2 * time.Second
	// maxEventsPerScope bounds integrity events per user, problem and
	// contest.
	maxEventsPerScope = 5000
)

// Errors the API maps to status codes.
var (
	ErrNotFound = errors.New("not found")
	// ErrPinMoved refuses a submit, run or rejudge whose problem changed
	// after the contest's Ready check, so the judged tests would not be
	// the pinned revision's. The words are contests'
	// ErrNotReady's, for a student.
	ErrPinMoved = errors.New("This problem is being updated by the organisers. Try again in a few minutes.")
	// ErrProblemDeleted refuses a submit, run or rejudge on a deleted
	// problem, and the workspace of one outside a contest (409 deleted).
	ErrProblemDeleted = errors.New("This problem was deleted. Your earlier submissions are still listed.")
	// ErrBanned refuses a contest submit from a banned student (403 banned).
	// The reason is never shown.
	ErrBanned = errors.New("You can't take part in this contest right now.")
	// ErrContestOver refuses a contest submit once the student's attempt has
	// ended early (403 contest_over).
	ErrContestOver = errors.New("The contest has ended.")
	// ErrOtherWindow refuses an exam-mode contest run or submit whose
	// window id is missing or is not the student's current window (409
	// other_window).
	ErrOtherWindow = errors.New("This exam is now open in another window.")
	// ErrChecking refuses a submit or run outside a contest pin while Podium
	// is still proving the languages of the problem (409 checking). A pinned
	// student is judged on the pinned revision and is not refused.
	ErrChecking = errors.New("This problem is being checked. Try again in a few minutes.")
)

// InputError is a request the student can fix (400).
type InputError struct{ Message string }

// Error returns the message.
func (e *InputError) Error() string { return e.Message }

// RateError is a request refused by a rate limit (429).
type RateError struct {
	Message    string
	RetryAfter time.Duration
}

// Error returns the message.
func (e *RateError) Error() string { return e.Message }

// Service runs the student side of judging.
type Service struct {
	DB       *sql.DB
	Jobs     *jobs.Service
	Problems *problems.Service
	Hub      *events.Hub
	// Now is the clock; tests replace it.
	Now func() time.Time
	// HashKey keys ClientHash (the server's session secret).
	HashKey []byte
	// ContestView, when set, says how a student sees a submission made in
	// a contest (rounding in graded contests, exam mode hiding results). It
	// is used for live updates; handlers pass the same options directly.
	ContestView func(ctx context.Context, contestID, userID int64) ViewOptions

	pub    publisher
	limits rateLimiter
	// beforeWrite, when set, runs after the problem is loaded and before the
	// write transaction begins; tests change the problem there.
	beforeWrite func()
}

// New returns the service. hashKey is HashKey; contestView is
// ContestView.
func New(db *sql.DB, j *jobs.Service, p *problems.Service, hub *events.Hub, hashKey []byte,
	contestView func(ctx context.Context, contestID, userID int64) ViewOptions) *Service {
	return &Service{DB: db, Jobs: j, Problems: p, Hub: hub, HashKey: hashKey, ContestView: contestView}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Scope says whose rules apply: outside a contest (organisers trying a
// problem) or inside one.
type Scope struct {
	ContestID int64
	// Exam marks a student's request in an exam-mode contest: WindowID,
	// from the X-Exam-Window header, must be the student's current window.
	Exam     bool
	WindowID string
	// LockedCode is the contest's setting for a function problem's locked
	// code: "shown" (also when empty), "folded" or "hidden". It is set
	// only for students; staff always get the code.
	LockedCode string
	// MinGap is the shortest time between two submits by one user to one problem.
	MinGap time.Duration
	// GapAcrossProblems measures the gap from the user's latest contest submit.
	GapAcrossProblems bool
	// MaxPerProblem caps submits per problem; 0 means no cap.
	MaxPerProblem int
	// Practice marks submissions made after the contest ended.
	Practice bool
	// Languages limits the languages allowed; empty allows all four.
	Languages []string
	// View is how the viewer sees the submissions listed in the workspace
	// and returned by Submit.
	View ViewOptions
	// RevisionID is the problem revision the contest pins: the
	// workspace serves its title, statement and samples, and submissions
	// and runs record it. 0 outside contests.
	RevisionID int64
	// Reveal marks submissions that never count (practice after the
	// window, the organisers' workspace): their
	// first failing hidden test is revealed to the author.
	Reveal bool
}

// allows reports whether the scope accepts a language.
func (sc Scope) allows(language string) bool {
	if len(sc.Languages) == 0 {
		return true
	}
	for _, l := range sc.Languages {
		if l == language {
			return true
		}
	}
	return false
}

// checkLanguage refuses a language the contest does not allow.
func (sc Scope) checkLanguage(language string) error {
	if sc.allows(language) {
		return nil
	}
	names := make([]string, 0, len(sc.Languages))
	for _, l := range languages {
		if sc.allows(l.ID) {
			names = append(names, l.Name)
		}
	}
	return &InputError{"This contest allows " + joinWords(names) + "."}
}

func joinWords(w []string) string {
	switch len(w) {
	case 0:
		return "no languages"
	case 1:
		return w[0]
	}
	return strings.Join(w[:len(w)-1], ", ") + " and " + w[len(w)-1]
}

// Sample is a sample test shown with the statement.
type Sample struct {
	Idx       int    `json:"idx"`
	Input     string `json:"input"`
	Output    string `json:"output"`
	Truncated bool   `json:"truncated"`
}

// Draft is the code last saved from the editor.
type Draft struct {
	Language  string `json:"language"`
	Source    string `json:"source"`
	UpdatedAt int64  `json:"updated_at"`
}

// Workspace is what the student's editor page needs.
type Workspace struct {
	ProblemID     int64      `json:"problem_id"`
	Title         string     `json:"title"`
	StatementMD   string     `json:"statement_md"`
	TimeLimitMS   int        `json:"time_limit_ms"`
	MemoryLimitMB int        `json:"memory_limit_mb"`
	Languages     []Language `json:"languages"`
	Samples       []Sample   `json:"samples"`
	// Starters is the problem's own starter code by language, {} when it
	// has none; the web app falls back to its own (v4 E5).
	Starters map[string]string `json:"starters"`
	// Mode is "whole" or "function". For a function problem LockedTop and
	// LockedBottom hold the locked code of each offered language, from the
	// same copy of the problem the judge uses: the pinned revision in a
	// contest, the working copy otherwise. Both are {} for a whole problem.
	Mode         string            `json:"mode"`
	LockedTop    map[string]string `json:"locked_top"`
	LockedBottom map[string]string `json:"locked_bottom"`
	// LockedCode is "shown", "folded" or "hidden". Hidden sends both
	// locked maps empty; folded sends them and asks the editor to fold them.
	LockedCode  string           `json:"locked_code"`
	Draft       *Draft           `json:"draft"`
	Submissions []SubmissionView `json:"submissions"`
	ServerNow   int64            `json:"server_now"`
}

// Language is a choice in the editor's language select.
type Language struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// TimeFactor multiplies the problem's time limit for this language
	// (the judge's table), so the editor can show the limit a program
	// really gets.
	TimeFactor float64 `json:"time_factor"`
}

// languages is the editor's list, in display order, with the judge's
// time factors.
var languages = func() []Language {
	out := []Language{{ID: "cpp17", Name: "C++17"}, {ID: "java21", Name: "Java 21"}, {ID: "python3", Name: "Python 3"}, {ID: "node22", Name: "JavaScript (Node 22)"}}
	for i := range out {
		out[i].TimeFactor = judge.Languages[out[i].ID].TimeFactor
	}
	return out
}()

// Workspace loads a problem for the editor. Organisers may try a problem
// before it is validated; students reach problems only through contests,
// which accept validated problems only. In a contest it serves the
// pinned revision (sc.RevisionID), never the bank's working copy, and
// records the first time a student is served it.
func (s *Service) Workspace(ctx context.Context, problemID, userID int64, sc Scope) (*Workspace, error) {
	p, err := s.Problems.Get(ctx, problemID)
	if errors.Is(err, problems.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	// In a contest the pinned revision is served, so a deleted problem's
	// statement still reads there; the bank's tombstone has nothing to show.
	if p.Deleted && sc.RevisionID <= 0 {
		return nil, ErrProblemDeleted
	}
	w := &Workspace{ProblemID: p.ID, Title: p.Title, StatementMD: p.Statement, TimeLimitMS: p.TimeLimitMS,
		MemoryLimitMB: p.MemoryLimitMB, Languages: []Language{}, Samples: []Sample{}, Submissions: []SubmissionView{},
		Starters: map[string]string{}, ServerNow: s.now().UnixMilli()}
	for l, code := range p.Starters {
		w.Starters[l] = code
	}
	// The copy that supplies the mode, the locked code and the offered
	// languages: the working copy, or the pinned revision below.
	offered := p
	tests := make([]problems.RevisionTest, 0, len(p.Tests))
	for _, t := range p.Tests {
		tests = append(tests, problems.RevisionTest{Idx: t.Idx, Kind: p.TestKind(t.Idx), InputSHA: t.InputSHA, OutputSHA: t.OutputSHA})
	}
	if sc.RevisionID > 0 {
		rev, err := s.Problems.RevisionByID(ctx, sc.RevisionID)
		if err != nil {
			return nil, err
		}
		// A revision reconstructed at the upgrade has no statement; the
		// working copy is what v1.1.0 served for it.
		// It predates function problems, and judging refuses it unless its
		// hash is the working copy's, so it is a whole problem: no locked code.
		if rev.Reconstructed {
			offered = &problems.Problem{Mode: problems.ModeWhole}
		}
		if !rev.Reconstructed && rev.ProblemID == p.ID {
			w.Title, w.StatementMD = rev.Title, rev.Statement
			w.Starters = map[string]string{}
			for l, code := range rev.Starters {
				w.Starters[l] = code
			}
			offered = &problems.Problem{Mode: rev.Mode, LockedTop: rev.LockedTop, LockedBottom: rev.LockedBottom}
			if rev.TimeLimitMS != nil && rev.MemoryLimitMB != nil {
				w.TimeLimitMS, w.MemoryLimitMB = *rev.TimeLimitMS, *rev.MemoryLimitMB
			}
			if tests, err = s.Problems.RevisionTests(ctx, rev.ID); err != nil {
				return nil, err
			}
		}
	}
	// A function problem lists only the languages it has locked code for.
	w.Mode, w.LockedTop, w.LockedBottom = problems.ModeWhole, map[string]string{}, map[string]string{}
	if offered.IsFunction() {
		w.Mode = problems.ModeFunction
	}
	w.LockedCode = sc.LockedCode
	if w.LockedCode == "" {
		w.LockedCode = "shown"
	}
	for _, l := range languages {
		if !sc.allows(l.ID) || !offered.Offers(l.ID) {
			continue
		}
		w.Languages = append(w.Languages, l)
		if offered.IsFunction() && w.LockedCode != "hidden" {
			w.LockedTop[l.ID], w.LockedBottom[l.ID] = offered.LockedTop[l.ID], offered.LockedBottom[l.ID]
		}
	}
	for _, t := range tests {
		if t.Kind != problems.KindSample || t.OutputSHA == "" {
			continue
		}
		in, _ := s.Problems.Blobs.Read(t.InputSHA, maxSampleTxt+1)
		out, _ := s.Problems.Blobs.Read(t.OutputSHA, maxSampleTxt+1)
		w.Samples = append(w.Samples, Sample{Idx: t.Idx, Input: clipText(in, maxSampleTxt), Output: clipText(out, maxSampleTxt),
			Truncated: len(in) > maxSampleTxt || len(out) > maxSampleTxt})
	}
	var d Draft
	err = s.DB.QueryRowContext(ctx, `SELECT language, source, updated_at FROM drafts WHERE user_id = ? AND problem_id = ? AND contest_id = ?`,
		userID, problemID, sc.ContestID).Scan(&d.Language, &d.Source, &d.UpdatedAt)
	if err == nil {
		w.Draft = &d
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	w.Submissions, err = s.listMine(ctx, userID, problemID, sc.ContestID, sc.View)
	return w, err
}

func clipText(b []byte, n int) string {
	if len(b) > n {
		b = b[:n]
	}
	for len(b) > 0 && !utf8.Valid(b) {
		b = b[:len(b)-1]
	}
	return string(b)
}

func checkCode(language, source string) error {
	if _, ok := judge.Languages[language]; !ok {
		return &InputError{"Choose C++17, Java 21, Python 3 or JavaScript."}
	}
	if len(source) > MaxSource {
		return &InputError{"The code is longer than 64 KB."}
	}
	if !utf8.ValidString(source) {
		return &InputError{"The code is not valid UTF-8 text."}
	}
	return nil
}

// SaveDraft stores the editor's code.
func (s *Service) SaveDraft(ctx context.Context, problemID, userID int64, sc Scope, language, source string) error {
	if err := checkCode(language, source); err != nil {
		return err
	}
	if err := sc.checkLanguage(language); err != nil {
		return err
	}
	// Only the mode and the offered languages are needed, not the tests.
	p := &problems.Problem{}
	var bottom string
	err := s.DB.QueryRowContext(ctx, "SELECT mode, locked_bottom FROM problems WHERE id = ?", problemID).Scan(&p.Mode, &bottom)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(bottom), &p.LockedBottom); err != nil {
		return fmt.Errorf("problem %d locked_bottom: %w", problemID, err)
	}
	if err := checkOffered(p, language); err != nil {
		return err
	}
	if err := s.limits.allow(userID, "draft", draftGap, s.now(), "Drafts are saved"); err != nil {
		return err
	}
	if s.beforeWrite != nil {
		s.beforeWrite()
	}
	// The mode is read again inside the write, as for Submit: a draft of the
	// wrong kind would load as the student's part.
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var mode string
	if err := tx.QueryRowContext(ctx, "SELECT mode FROM problems WHERE id = ?", problemID).Scan(&mode); err != nil {
		return err
	}
	if mode != p.Mode {
		return ErrPinMoved
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO drafts (user_id, problem_id, contest_id, language, source, updated_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (user_id, problem_id, contest_id) DO UPDATE SET language = excluded.language, source = excluded.source, updated_at = excluded.updated_at`,
		userID, problemID, sc.ContestID, language, source, s.now().UnixMilli())
	if db.IsForeignKey(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// SubmitRequest is one press of Submit.
type SubmitRequest struct {
	ProblemID, UserID   int64
	Scope               Scope
	Language, Source    string
	ClientKey           string
	Typed, Pasted, Blur int
	// Exits counts the times the student left full screen since the last
	// submission, in a contest that asks for it.
	Exits      int
	ClientHash string
	// At is the request arrival time used for contest-open decisions and gaps.
	// Zero keeps the service clock for callers without an earlier gate check.
	At time.Time
}

// ClientHash turns an IP address and user agent into the opaque value
// stored with a submission: enough to notice two people on one
// browser, not enough to recover either. It is keyed (HMAC with HashKey),
// so campus IP ranges cannot be brute-forced back out of it.
func (s *Service) ClientHash(ip, userAgent string) string {
	mac := hmac.New(sha256.New, s.HashKey)
	mac.Write([]byte(ip + "\x00" + userAgent))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// Submit queues a submission for judging. A repeated client key for the
// same problem returns the first submission instead of counting again;
// dup reports that case.
func (s *Service) Submit(ctx context.Context, r SubmitRequest) (v *SubmissionView, dup bool, err error) {
	if err := checkCode(r.Language, r.Source); err != nil {
		return nil, false, err
	}
	if err := r.Scope.checkLanguage(r.Language); err != nil {
		return nil, false, err
	}
	if len(r.ClientKey) > 64 {
		return nil, false, &InputError{"The request key is too long."}
	}
	// Loaded before the transaction: inside it, a second connection would
	// wait behind writers holding the others.
	p, err := s.problemForJudging(ctx, r.ProblemID)
	if err != nil {
		return nil, false, err
	}
	if err := checkOffered(p, r.Language); err != nil {
		return nil, false, err
	}
	r.Source = p.StripLocked(r.Language, r.Source)
	if s.beforeWrite != nil {
		s.beforeWrite()
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	// Read again inside the transaction: a ban or early end committed after
	// the handler's window check still refuses. Precedence matches PLAN: ban,
	// then ended early, then other window. A failed read refuses too.
	if r.Scope.ContestID != 0 {
		if b, err := auth.ActiveBan(ctx, tx, r.UserID, auth.BanContest, r.Scope.ContestID, s.now()); err != nil {
			return nil, false, err
		} else if b != nil {
			return nil, false, ErrBanned
		}
		// Not for practice, which opens after an early end too. Staff have
		// no start row, so they pass.
		if !r.Scope.Practice {
			var ended sql.NullInt64
			err := tx.QueryRowContext(ctx, `SELECT ended_early_at FROM contest_starts WHERE contest_id = ? AND user_id = ?`,
				r.Scope.ContestID, r.UserID).Scan(&ended)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, false, err
			}
			if ended.Valid {
				return nil, false, ErrContestOver
			}
		}
		if err := checkWindow(ctx, tx, r.UserID, r.Scope); err != nil {
			return nil, false, err
		}
	}
	if err := checkPin(ctx, tx, p, r.Scope.RevisionID); err != nil {
		return nil, false, err
	}
	if err := checkUnchanged(ctx, tx, p); err != nil {
		return nil, false, err
	}
	if r.ClientKey != "" {
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM submissions WHERE user_id = ? AND problem_id = ? AND coalesce(contest_id, 0) = ?
			AND client_key = ? AND client_key <> ''`, r.UserID, r.ProblemID, r.Scope.ContestID, r.ClientKey).Scan(&id)
		if err == nil {
			tx.Rollback()
			v, err := s.GetWith(ctx, id, r.Scope.View)
			return v, true, err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, false, err
		}
	}
	// After the repeat check, so a retried request still gets its stored
	// submission back.
	if err := checkNotBeingChecked(ctx, tx, p.ID, r.Scope.RevisionID); err != nil {
		return nil, false, err
	}
	now := r.At
	if now.IsZero() {
		now = s.now()
	}
	// After the repeat check, so a retried request still gets its
	// submission back.
	if err := checkCompileTimeout(r.UserID, r.Scope.ContestID, now); err != nil {
		return nil, false, err
	}
	var pending, judged, count int
	// A rejudge waiting in the queue is the organisers' work, not the
	// student's own pending submission.
	// A submission the judge could not finish is not counted, so it does
	// not use up one of the student's attempts either.
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(sum(state IN ('queued', 'running') AND rejudged_at IS NULL), 0),
		coalesce(sum(state = 'done'), 0), coalesce(sum(state <> 'error'), 0)
		FROM submissions WHERE user_id = ? AND problem_id = ? AND coalesce(contest_id, 0) = ? AND kind = 'submit'`,
		r.UserID, r.ProblemID, r.Scope.ContestID).Scan(&pending, &judged, &count); err != nil {
		return nil, false, err
	}
	if r.Scope.MaxPerProblem > 0 && count >= r.Scope.MaxPerProblem {
		return nil, false, &InputError{fmt.Sprintf("You have used all %d submissions for this problem.", r.Scope.MaxPerProblem)}
	}
	// In exam mode no refusal may depend on judging: "still being judged"
	// would tell the student when their hidden submission finished, a
	// timing channel on hidden tests. A new submission queues behind the
	// pending one instead, still bounded by the cap and the gap.
	if pending > 0 && !r.Scope.View.Hide {
		return nil, false, &RateError{"Your last submission for this problem is still being judged. Wait for its result.", 5 * time.Second}
	}
	// The gap is per problem unless the contest option makes it span problems.
	var last sql.NullInt64
	query := `SELECT max(created_at) FROM submissions WHERE user_id = ? AND problem_id = ? AND coalesce(contest_id, 0) = ? AND kind = 'submit'`
	args := []any{r.UserID, r.ProblemID, r.Scope.ContestID}
	if r.Scope.GapAcrossProblems && r.Scope.ContestID > 0 {
		query = `SELECT max(created_at) FROM submissions WHERE user_id = ? AND contest_id = ? AND kind = 'submit'`
		args = []any{r.UserID, r.Scope.ContestID}
	}
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&last); err != nil {
		return nil, false, err
	}
	if last.Valid && r.Scope.MinGap > 0 {
		wait := time.UnixMilli(last.Int64).Add(r.Scope.MinGap).Sub(now)
		if wait > 0 {
			secs := int(math.Ceil(wait.Seconds()))
			return nil, false, &RateError{fmt.Sprintf("Submissions are limited to one every %d seconds. Try again in %d s.", int(r.Scope.MinGap.Seconds()), secs),
				time.Duration(secs) * time.Second}
		}
	}
	comp := p.ComposeFor(r.Language, r.Source)
	srcSHA, err := s.Problems.Blobs.Put(ctx, tx, []byte(r.Source))
	if err != nil {
		return nil, false, err
	}
	var contest any
	if r.Scope.ContestID > 0 {
		contest = r.Scope.ContestID
	}
	maxScore := 0
	for _, st := range p.Subtasks {
		maxScore += st.Points
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO submissions (problem_id, contest_id, user_id, kind, language, source, source_sha,
		max_score, client_key, typed_chars, pasted_chars, focus_losses, fullscreen_exits, client_hash, practice, created_at, revision_id, top_lines)
		VALUES (?, ?, ?, 'submit', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		r.ProblemID, contest, r.UserID, r.Language, r.Source, srcSHA, maxScore, r.ClientKey,
		clamp(r.Typed), clamp(r.Pasted), clamp(r.Blur), clamp(r.Exits), r.ClientHash, r.Scope.Practice, now.UnixMilli(), nullID(r.Scope.RevisionID),
		comp.TopLines).Scan(&id)
	if err != nil {
		return nil, false, err
	}
	progSHA, err := s.programSHA(ctx, tx, p, srcSHA, comp)
	if err != nil {
		return nil, false, err
	}
	pl := submitPayload(p, id, judgeapi.Program{Language: r.Language, SourceSHA: progSHA})
	pl.StopOnSampleFail = true
	pl.Reveal = r.Scope.Reveal
	if p.Checker == problems.CheckerCustom {
		if pl.Checker.SourceSHA, err = s.Problems.Blobs.Put(ctx, tx, []byte(p.CheckerSource)); err != nil {
			return nil, false, err
		}
	}
	// Fair queue: a student's first submission on a
	// problem goes ahead of someone's tenth.
	priority := SubmitPriority + min(judged, 10)
	if r.Scope.Practice {
		priority = PracticePriority
	}
	jobID, err := s.Jobs.Enqueue(ctx, tx, judgeapi.KindSubmit, priority, pl, r.UserID)
	if err != nil {
		return nil, false, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE submissions SET job_id = ? WHERE id = ?", jobID, id); err != nil {
		return nil, false, err
	}
	if err := tagJob(ctx, tx, jobID, r.Scope); err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	s.Jobs.Wake()
	v, err = s.GetWith(ctx, id, r.Scope.View)
	return v, false, err
}

func clamp(n int) int { return max(0, min(n, 10_000_000)) }

// nullID stores a missing id as NULL.
func nullID(id int64) any {
	if id > 0 {
		return id
	}
	return nil
}

// checkOffered refuses a language a function problem does not offer: it
// has no locked code to compose with.
func checkOffered(p *problems.Problem, language string) error {
	if p.Offers(language) {
		return nil
	}
	names := []string{}
	for _, l := range p.Offered() {
		names = append(names, judge.Languages[l].Name)
	}
	if len(names) > 1 {
		names = append(names[:len(names)-2], names[len(names)-2]+" or "+names[len(names)-1])
	}
	return &InputError{"This problem takes " + strings.Join(names, ", ") + "."}
}

// programSHA stores the file the judge compiles: for a whole problem the
// student's own text (srcSHA), for a function problem the composed file,
// a separate blob that only the job payload names and pins (PLAN 3.3).
func (s *Service) programSHA(ctx context.Context, tx *sql.Tx, p *problems.Problem, srcSHA string, c problems.Composed) (string, error) {
	if !p.IsFunction() {
		return srcSHA, nil
	}
	return s.Problems.Blobs.Put(ctx, tx, []byte(c.Source))
}

// tagJob records a job's contest (so a paused contest's jobs wait) and the
// revision it judges against.
func tagJob(ctx context.Context, tx *sql.Tx, jobID int64, sc Scope) error {
	if sc.ContestID <= 0 && sc.RevisionID <= 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, "UPDATE jobs SET contest_id = ?, revision_id = ? WHERE id = ?", nullID(sc.ContestID), nullID(sc.RevisionID), jobID)
	return err
}

// NotReadyError says why nobody can submit to a problem yet.
type NotReadyError struct{ Problems []string }

// Error joins the reasons.
func (e *NotReadyError) Error() string { return strings.Join(e.Problems, " ") }

// checkPin refuses, inside the transaction, a problem whose loaded copy
// is not the revision the contest pins: a save between the Ready check
// and the load would otherwise judge new tests under the old revision's
// name. Outside a contest pin (revision 0) there is nothing to check.
func checkPin(ctx context.Context, tx *sql.Tx, p *problems.Problem, revisionID int64) error {
	if revisionID <= 0 {
		return nil
	}
	var hash string
	if err := tx.QueryRowContext(ctx, "SELECT content_hash FROM problem_revisions WHERE id = ?", revisionID).Scan(&hash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrPinMoved
		}
		return err
	}
	if hash != p.ContentHash {
		return ErrPinMoved
	}
	return nil
}

// checkUnchanged refuses, inside the write transaction, a problem whose
// mode or content changed after it was loaded (the load runs before the
// transaction, so that a second connection does not wait behind writers):
// composing with the stale copy would wrap a whole program or judge old
// locked code.
func checkUnchanged(ctx context.Context, tx *sql.Tx, p *problems.Problem) error {
	var mode, hash string
	if err := tx.QueryRowContext(ctx, "SELECT mode, content_hash FROM problems WHERE id = ?", p.ID).Scan(&mode, &hash); err != nil {
		return err
	}
	if mode != p.Mode || hash != p.ContentHash {
		return ErrPinMoved
	}
	return nil
}

// checkNotBeingChecked refuses, inside the write transaction, a student with
// no contest pin while a proof of the problem is open, so the attempt cannot
// be queued between a proof round being queued and its result being applied.
func checkNotBeingChecked(ctx context.Context, tx *sql.Tx, problemID, revisionID int64) error {
	if revisionID > 0 {
		return nil
	}
	open, err := problems.OpenProof(ctx, tx, problemID)
	if err != nil {
		return err
	}
	if open {
		return ErrChecking
	}
	return nil
}

// problemForJudging loads a problem that can be judged: tests, samples
// and subtasks fit together and every test has its expected output.
// (Contests also require validation; organisers may try an unvalidated
// problem.)
func (s *Service) problemForJudging(ctx context.Context, id int64) (*problems.Problem, error) {
	p, err := s.Problems.Get(ctx, id)
	if errors.Is(err, problems.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if p.Deleted {
		return nil, ErrProblemDeleted
	}
	if probs := p.Problems(); len(probs) > 0 {
		return nil, &NotReadyError{probs}
	}
	return p, nil
}

// submitPayload lists tests samples first, then each subtask's tests in
// subtask order. Open tests are Run's, never Submit's.
func submitPayload(p *problems.Problem, submissionID int64, prog judgeapi.Program) judgeapi.SubmitPayload {
	return p.SubmitPayload(submissionID, prog, false)
}

// RunRequest is one press of Run: on the samples, or on a custom input.
type RunRequest struct {
	ProblemID, UserID int64
	Scope             Scope
	Language, Source  string
	// Input is the custom input; nil runs the samples.
	Input *string
}

// Run queues a run. One run per user is pending at a time.
func (s *Service) Run(ctx context.Context, r RunRequest) (*RunView, error) {
	if err := checkCode(r.Language, r.Source); err != nil {
		return nil, err
	}
	if err := r.Scope.checkLanguage(r.Language); err != nil {
		return nil, err
	}
	if r.Input != nil && len(*r.Input) > MaxInput {
		return nil, &InputError{"The input is longer than 64 KB."}
	}
	if err := checkCompileTimeout(r.UserID, r.Scope.ContestID, s.now()); err != nil {
		return nil, err
	}
	p, err := s.problemForJudging(ctx, r.ProblemID)
	if err != nil {
		return nil, err
	}
	if err := checkOffered(p, r.Language); err != nil {
		return nil, err
	}
	r.Source = p.StripLocked(r.Language, r.Source)
	if s.beforeWrite != nil {
		s.beforeWrite()
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if r.Scope.ContestID != 0 {
		if b, err := auth.ActiveBan(ctx, tx, r.UserID, auth.BanContest, r.Scope.ContestID, s.now()); err != nil {
			return nil, err
		} else if b != nil {
			return nil, ErrBanned
		}
		if !r.Scope.Practice {
			var ended sql.NullInt64
			err := tx.QueryRowContext(ctx, `SELECT ended_early_at FROM contest_starts WHERE contest_id = ? AND user_id = ?`,
				r.Scope.ContestID, r.UserID).Scan(&ended)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
			if ended.Valid {
				return nil, ErrContestOver
			}
		}
		if err := checkWindow(ctx, tx, r.UserID, r.Scope); err != nil {
			return nil, err
		}
	}
	if err := checkPin(ctx, tx, p, r.Scope.RevisionID); err != nil {
		return nil, err
	}
	if err := checkUnchanged(ctx, tx, p); err != nil {
		return nil, err
	}
	if err := checkNotBeingChecked(ctx, tx, p.ID, r.Scope.RevisionID); err != nil {
		return nil, err
	}
	var pending int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM submissions WHERE user_id = ? AND kind = 'run' AND state IN ('queued', 'running')`,
		r.UserID).Scan(&pending); err != nil {
		return nil, err
	}
	if pending > 0 {
		return nil, &RateError{"Your last run is still going. Wait for it to finish.", 3 * time.Second}
	}
	var lastRun sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT max(created_at) FROM submissions WHERE user_id = ? AND kind = 'run'`, r.UserID).Scan(&lastRun); err != nil {
		return nil, err
	}
	if lastRun.Valid && time.UnixMilli(lastRun.Int64).Add(runGap).After(s.now()) {
		return nil, &RateError{"Runs are limited to one every 2 seconds.", runGap}
	}
	srcSHA, err := s.Problems.Blobs.Put(ctx, tx, []byte(r.Source))
	if err != nil {
		return nil, err
	}
	comp := p.ComposeFor(r.Language, r.Source)
	progSHA, err := s.programSHA(ctx, tx, p, srcSHA, comp)
	if err != nil {
		return nil, err
	}
	pl := p.RunPayload(judgeapi.Program{Language: r.Language, SourceSHA: progSHA})
	input := ""
	if r.Input != nil {
		input = *r.Input
		sha, err := s.Problems.Blobs.Put(ctx, tx, []byte(input))
		if err != nil {
			return nil, err
		}
		pl.Inputs = []judgeapi.RunInput{{Idx: 0, InputSHA: sha}}
	} else {
		pl.Inputs = p.SampleInputs()
		if len(pl.Inputs) == 0 {
			return nil, &InputError{"This problem has no samples. Run it on your own input instead."}
		}
		if p.Checker == problems.CheckerCustom {
			if pl.Checker.SourceSHA, err = s.Problems.Blobs.Put(ctx, tx, []byte(p.CheckerSource)); err != nil {
				return nil, err
			}
		}
	}
	var contest any
	if r.Scope.ContestID > 0 {
		contest = r.Scope.ContestID
	}
	// A run row keeps only the hash of its code: the text is in the blob
	// store already, and up to 128 KB inline per run would make every
	// later scan of the table walk overflow pages. The custom input is
	// likewise kept only as a blob (in the job payload).
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO submissions (problem_id, contest_id, user_id, kind, language, source, source_sha, input, created_at, revision_id, top_lines)
		VALUES (?, ?, ?, 'run', ?, '', ?, '', ?, ?, ?) RETURNING id`, r.ProblemID, contest, r.UserID, r.Language, srcSHA,
		s.now().UnixMilli(), nullID(r.Scope.RevisionID), comp.TopLines).Scan(&id); err != nil {
		return nil, err
	}
	pl.SubmissionID = id
	// A practice Run queues behind graded work (J0); with the end order off
	// it is queued as before.
	priority := RunPriority
	if r.Scope.Practice && !s.Jobs.EndOrderOff {
		priority = PracticePriority
	}
	jobID, err := s.Jobs.Enqueue(ctx, tx, judgeapi.KindRun, priority, pl, r.UserID)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE submissions SET job_id = ? WHERE id = ?", jobID, id); err != nil {
		return nil, err
	}
	if err := tagJob(ctx, tx, jobID, r.Scope); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.Jobs.Wake()
	return s.GetRunWith(ctx, id, r.Scope.View)
}

// Event is one integrity event from the editor. At is when it
// happened, in server Unix ms as the browser estimates it; events arrive
// in batches, so it is kept when plausible.
type Event struct {
	Kind string `json:"kind"`
	Size int    `json:"size"`
	At   int64  `json:"at"`
}

// eventAgeLimit is how old a batched event's time may be before the
// server's own clock is used instead.
const eventAgeLimit = 10 * time.Minute

// RecordEvents stores paste, blur, focus and full-screen exit events.
// Unknown kinds are refused; sizes are clamped.
func (s *Service) RecordEvents(ctx context.Context, problemID, userID int64, sc Scope, evs []Event) error {
	if len(evs) > maxEvents {
		return &InputError{"Too many events in one request."}
	}
	// Everything that can refuse the batch is checked before the write
	// lock is taken: kinds, the rate, and the cap (a plain read).
	for _, e := range evs {
		switch e.Kind {
		case "paste", "blur", "focus", "fullscreen_exit":
		default:
			return &InputError{"Unknown event kind."}
		}
	}
	if len(evs) == 0 {
		return nil
	}
	if err := s.limits.allow(userID, "events", eventsGap, s.now(), "Editor events are sent"); err != nil {
		return err
	}
	var have, exists int
	if err := s.DB.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM integrity_events WHERE user_id = ? AND problem_id = ? AND contest_id = ?),
		(SELECT count(*) FROM problems WHERE id = ? AND (deleted = 0 OR ? > 0))`, userID, problemID, sc.ContestID, problemID, sc.RevisionID).Scan(&have, &exists); err != nil {
		return err
	}
	if exists == 0 {
		return ErrNotFound
	}
	if have+len(evs) > maxEventsPerScope {
		return nil // enough recorded; dropping more loses nothing a reviewer needs
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.now().UnixMilli()
	for _, e := range evs {
		at := e.At
		if at > now || at < now-eventAgeLimit.Milliseconds() {
			at = now
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO integrity_events (user_id, problem_id, contest_id, kind, size, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			userID, problemID, sc.ContestID, e.Kind, clamp(e.Size), at); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Info is what access checks need to know about a submission or run.
type Info struct {
	UserID, ContestID, ProblemID int64
	Kind                         string
}

// Info returns who made a submission or run, and in which contest (0
// outside contests).
// Source returns a submission's code. Callers check who may read it.
func (s *Service) Source(ctx context.Context, id int64) (string, error) {
	var src string
	err := s.DB.QueryRowContext(ctx, "SELECT source FROM submissions WHERE id = ?", id).Scan(&src)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return src, err
}

func (s *Service) Info(ctx context.Context, id int64) (Info, error) {
	var i Info
	err := s.DB.QueryRowContext(ctx, "SELECT user_id, coalesce(contest_id, 0), problem_id, kind FROM submissions WHERE id = ?", id).
		Scan(&i.UserID, &i.ContestID, &i.ProblemID, &i.Kind)
	if errors.Is(err, sql.ErrNoRows) {
		return Info{}, ErrNotFound
	}
	return i, err
}

// checkWindow refuses an exam-mode request whose window id is not the
// student's current one. It reads inside the caller's transaction, so a take
// over committed meanwhile still refuses; a failed read refuses too.
func checkWindow(ctx context.Context, tx *sql.Tx, userID int64, sc Scope) error {
	if !sc.Exam || sc.Practice {
		return nil
	}
	var cur string
	err := tx.QueryRowContext(ctx, `SELECT window_id FROM contest_starts WHERE contest_id = ? AND user_id = ?`, sc.ContestID, userID).Scan(&cur)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrOtherWindow
	}
	if err != nil {
		return err
	}
	if sc.WindowID == "" || sc.WindowID != cur {
		return ErrOtherWindow
	}
	return nil
}
