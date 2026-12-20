package contests

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/db"
	"github.com/Sarthaks-24/podium/internal/events"
	"github.com/Sarthaks-24/podium/internal/judge"
	"github.com/Sarthaks-24/podium/internal/problems"
	"github.com/Sarthaks-24/podium/internal/seb"
)

// Errors the API maps to status codes.
var (
	ErrNotFound = errors.New("contest not found")
)

// FieldErrors maps a field to a sentence saying what to fix.
type FieldErrors map[string]string

func (f FieldErrors) Error() string {
	parts := make([]string, 0, len(f))
	for _, m := range f {
		parts = append(parts, m)
	}
	sort.Strings(parts)
	return strings.Join(parts, " ")
}

// CheckingError refuses a pin of a problem whose languages Podium is still
// proving on the judge (409 checking). Label is the contest's label for it,
// never the problem's title.
type CheckingError struct{ Label string }

func (e *CheckingError) Error() string {
	return fmt.Sprintf("The problem for label %s is still being checked. Try again in a few minutes.", e.Label)
}

// DefaultHonour is the honour code shown when a contest has none of its
// own; the owner may change it per contest.
const DefaultHonour = `This contest counts. By starting you agree to these rules:

- Work alone. Do not share code or ideas with anyone until the contest ends.
- You may use your own templates and the documentation of your language.
- Do not use AI assistants, chatbots or code generators.
- Podium records your submissions, the number of characters you type and paste in its editor, paste sizes, and when you leave the page. Organisers use this only to review possible copying, and it is deleted 180 days after the contest unless a review is open.`

// Contest is one contest with its problems.
type Contest struct {
	ID   int64
	Slug string
	// ArchivedSlug is the slug an archived contest had before archiving freed
	// it; empty when the slug never moved.
	ArchivedSlug     string
	Title            string
	Description      string
	Schedule         Schedule
	Published        bool
	PracticeAfterEnd bool
	MinGap           time.Duration
	MaxPerProblem    int
	// UnlimitedSubmissions disables the per-problem cap and applies MinGap across problems.
	UnlimitedSubmissions bool
	Languages            []string
	HonourText           string
	Editorial            string
	EditorialPublished   bool
	Paused               bool
	// HoldReveal keeps students on the frozen board after the end until
	// an organiser reveals it (RevealedAt).
	HoldReveal bool
	RevealedAt time.Time
	Exam       ExamOptions
	// MaxExtension is the longest personal extension, loaded with the
	// contest: every window is over at the close plus this.
	MaxExtension time.Duration
	Archived     bool
	// Audience is AudienceEveryone or AudienceInvited (stage I): who may
	// take part besides staff.
	Audience string
	// ContactEmail is the address the contest page shows for questions
	// about this contest; "" shows none.
	ContactEmail string
	// LockedCode is how function problems show their locked code to
	// students: LockedShown, LockedFolded or LockedHidden (stage P).
	LockedCode string
	// Graded makes the contest's results earn contest points (v2.2.0). It
	// is chosen at creation, can change until the contest starts, and is
	// locked from then on. Every contest older than the upgrade is ungraded.
	Graded bool
	// FlagPolicy is how incoming suspicious flags arrive: FlagPolicyReview,
	// FlagPolicyApprove or FlagPolicyDecline (v2.2.7, stage I). Staff only.
	FlagPolicy string
	// PanelMode controls how the exam page handles a narrowed full-screen
	// viewport: PanelModeOff, PanelModeFlag or PanelModeCover (v2.2.7, stage I).
	PanelMode string
	// SEBRequired requires Safe Exam Browser for the contest (v3.0.0 Sheru).
	// Editable until the contest starts; staff can still waive it during the exam.
	SEBRequired bool
	// SEBSettings holds the organiser-configurable SEB policy options.
	// Editable until the contest starts.
	SEBSettings seb.Settings
	// SEBSettingsVersion increments on SEB settings changes and when SEB is
	// turned back on after a contest-wide waiver.
	SEBSettingsVersion int
	// SEBMasterFrozenAt records when the contest master code froze at the first
	// file fetch or organiser download.
	SEBMasterFrozenAt time.Time
	CreatedBy         int64
	CreatedAt         time.Time
	UpdatedAt         time.Time
	Problems          []ContestProblem
}

// ExamOptions are the measures an organiser can turn on for an
// examination. All are off by default, and a contest with none on
// is an ordinary contest. The JSON names are the API's, in the organiser's
// contest, its edit body and the student's rules.
type ExamOptions struct {
	// FullScreen asks for full screen when the student starts; each exit
	// is counted and shown to organisers.
	FullScreen bool `json:"full_screen"`
	// CountFocus shows organisers the focus losses, which are recorded in
	// every contest.
	CountFocus bool `json:"count_focus"`
	// BlockPaste refuses pastes into the editor.
	BlockPaste bool `json:"block_paste"`
	// BlockCopy refuses copies out of the statement.
	BlockCopy bool `json:"block_copy"`
	// ExamMode forces the four options above on and turns on the exit
	// limit. It is fixed once the contest starts.
	ExamMode bool `json:"exam_mode"`
	// ExamExitLimit is how many full-screen exits a student may make, 0 to 20.
	ExamExitLimit int `json:"exam_exit_limit"`
	// ExamOnLimit is OnLimitEnd or OnLimitRecord. It may change at any time.
	ExamOnLimit string `json:"exam_on_limit"`
}

// What happens to a student's attempt when the exit limit is passed.
const (
	OnLimitEnd    = "end"
	OnLimitRecord = "record"
)

// Honour returns the contest's honour code, or the default.
func (c *Contest) Honour() string {
	if strings.TrimSpace(c.HonourText) == "" {
		return DefaultHonour
	}
	return c.HonourText
}

// ContestProblem is a problem in a contest.
type ContestProblem struct {
	Label     string
	ProblemID int64
	// Title is the pinned revision's title (the bank's working copy for a
	// pin without a revision).
	Title string
	// PinnedHash is the pinned revision's content hash.
	PinnedHash string
	// Ready is false when the problem changed since it was added, or lost
	// its validation: the contest refuses to publish until it is re-added.
	// A deleted problem is never ready.
	Ready bool
	// Deleted: the problem was deleted. The pinned statement and every
	// submission still read; the workspace is closed.
	Deleted bool
	Points  []int
	// RevisionID and Rev name the pinned revision; Reconstructed
	// marks one the upgrade to v1.2.0 rebuilt from judging jobs.
	RevisionID    int64
	Rev           int
	Reconstructed bool
	// LatestRevisionID and LatestRev are the problem's newest revision.
	// LatestReady is true when it is the validated content of the problem
	// now (an update to it would be accepted); LatestStatementOnly when it
	// judges exactly as the pinned one (no rejudge after the update).
	LatestRevisionID    int64
	LatestRev           int
	LatestReady         bool
	LatestStatementOnly bool
}

// MaxScore is the sum of the problem's subtask points.
func (p ContestProblem) MaxScore() int {
	n := 0
	for _, v := range p.Points {
		n += v
	}
	return n
}

// Edit is everything the contest form can change in one save. The slug
// is derived from the title when the contest is created and never edited:
// Update ignores Slug.
type Edit struct {
	Slug, Title, Description string
	StartsAt, EndsAt         time.Time
	FreezeMinutes            int
	Published                bool
	PracticeAfterEnd         bool
	HoldReveal               bool
	MinGapS, MaxPerProblem   int
	// UnlimitedSubmissions disables the per-problem cap and applies the wait across problems.
	UnlimitedSubmissions bool
	Languages            []string
	HonourText           string
	Exam                 ExamOptions
	// Audience is AudienceEveryone (the default when empty) or
	// AudienceInvited.
	Audience string
	// ContactEmail is shown on the contest page; "" shows none.
	ContactEmail string
	// LockedCode is LockedShown, LockedFolded or LockedHidden (stage P). "" on
	// a create means shown; "" on an update keeps the stored value, so a page
	// that does not know the field cannot reset it.
	LockedCode string
	// Graded makes the results earn contest points. On an update it may
	// change only before the contest starts.
	Graded bool
	// FlagPolicy and PanelMode control exam suspicious flags and side panel
	// handling (v2.2.7, stage I). Blank on update preserves the stored value;
	// both may change after start.
	FlagPolicy string
	PanelMode  string
	// SEBRequired requires Safe Exam Browser for the contest. Editable until
	// the contest starts.
	SEBRequired bool
	// SEBSettings holds the organiser-configurable SEB options. Nil on create
	// uses seb.DefaultSettings(); nil on update preserves the stored value.
	SEBSettings *seb.Settings
}

// Incoming suspicious flag policies (v2.2.7, stage I).
const (
	FlagPolicyReview  = "review"
	FlagPolicyApprove = "approve"
	FlagPolicyDecline = "decline"
)

// ValidFlagPolicy reports whether s is one of the three flag policy values.
func ValidFlagPolicy(s string) bool {
	return s == FlagPolicyReview || s == FlagPolicyApprove || s == FlagPolicyDecline
}

func flagPolicyOrDefault(s string) string {
	if s == "" {
		return FlagPolicyReview
	}
	return s
}

// Side panel handling modes in exam mode (v2.2.7, stage I).
const (
	PanelModeOff   = "off"
	PanelModeFlag  = "flag"
	PanelModeCover = "cover"
)

// ValidPanelMode reports whether s is one of the three panel mode values.
func ValidPanelMode(s string) bool {
	return s == PanelModeOff || s == PanelModeFlag || s == PanelModeCover
}

func panelModeOrDefault(s string) string {
	if s == "" {
		return PanelModeFlag
	}
	return s
}

// The three ways a contest can show a function problem's locked code to
// students (stage P). Staff always see it.
const (
	// LockedShown sends the locked code and shows it, as before.
	LockedShown = "shown"
	// LockedFolded sends it and opens the editor with it folded.
	LockedFolded = "folded"
	// LockedHidden sends students no locked code. It is out of view, not secret.
	LockedHidden = "hidden"
)

// ValidLockedCode reports whether s is one of the three locked code values.
func ValidLockedCode(s string) bool {
	return s == LockedShown || s == LockedFolded || s == LockedHidden
}

// The two audiences a contest can have.
const (
	// AudienceEveryone lets every student who can sign in take part.
	AudienceEveryone = "everyone"
	// AudienceInvited lets only the students invited to the contest take
	// part; staff see it as before.
	AudienceInvited = "invited"
)

// Service runs contests.
type Service struct {
	DB       *sql.DB
	Problems *problems.Service
	// Now is the clock; tests replace it.
	Now func() time.Time
	// Changed is called after anything that changes a contest's standings
	// or schedule, outside any transaction.
	Changed func(contestID int64)
	// Hub, when set, carries contest events (standings, announcements,
	// clarifications, new end times) to the contest's connected members.
	Hub *events.Hub
	// Wake, when set, is called after judging is resumed, outside any
	// transaction: the contest's queued jobs are claimable again, and a judge
	// holding a claim should look (jobs.Service.Wake).
	Wake func()
	// StandingsEncodeOnce (PODIUM_STANDINGS_ENCODE_ONCE) sends a board's labels
	// and rows from bytes encoded once per board version.
	StandingsEncodeOnce bool
	// BoardEvery is the shortest time between two recomputes of a
	// contest's board (DefaultBoardEvery when zero).
	BoardEvery time.Duration
	afterFunc  func(time.Duration, func())

	// lastSign is each student's latest stored exam sign, for RecordSign's
	// one a second.
	signMu   sync.Mutex
	lastSign map[[2]int64]time.Time

	board      boardCache
	codeViewMu sync.Mutex
	codeViews  map[string]time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) after(delay time.Duration, fn func()) {
	if s.afterFunc != nil {
		s.afterFunc(delay, fn)
		return
	}
	time.AfterFunc(delay, fn)
}

// Clock is the service's current time, for handlers that answer with
// server_now and compare against contest times.
func (s *Service) Clock() time.Time { return s.now() }

// changed marks the contest's boards stale and schedules one refresh for
// the burst of changes; the standings event follows the refresh.
func (s *Service) changed(id int64) {
	s.board.bump(id)
	s.scheduleRefresh(id, standingsDelay)
	if s.Changed != nil {
		s.Changed(id)
	}
}

func (e *Edit) check() FieldErrors {
	errs := FieldErrors{}
	e.Title = strings.TrimSpace(e.Title)
	if e.Title == "" || utf8.RuneCountInString(e.Title) > 120 {
		errs["title"] = "Enter a title of at most 120 characters."
	}
	if len(e.Description) > 32<<10 || len(e.HonourText) > 8<<10 {
		errs["description_md"] = "The description or honour code is too long."
	}
	if e.StartsAt.IsZero() || e.EndsAt.IsZero() || !e.EndsAt.After(e.StartsAt) {
		errs["ends_at"] = "The contest must end after it starts."
	} else if e.EndsAt.Sub(e.StartsAt) > 14*24*time.Hour {
		errs["ends_at"] = "A contest can last at most 14 days."
	}
	if e.FreezeMinutes < 0 || time.Duration(e.FreezeMinutes)*time.Minute >= e.EndsAt.Sub(e.StartsAt) {
		errs["freeze_minutes"] = "The freeze must be shorter than the contest."
	}
	if e.MinGapS < 0 || e.MinGapS > 3600 {
		errs["min_gap_s"] = "Set a gap from 0 to 3600 seconds."
	} else if e.UnlimitedSubmissions && e.MinGapS < 10 {
		errs["min_gap_s"] = "With unlimited submissions, set a wait of at least 10 seconds."
	}
	if e.MaxPerProblem < 1 || e.MaxPerProblem > 1000 {
		errs["max_per_problem"] = "Allow from 1 to 1000 submissions per problem."
	}
	if len(e.Languages) == 0 {
		errs["languages"] = "Allow at least one language."
	}
	for _, l := range e.Languages {
		if _, ok := judge.Languages[l]; !ok {
			errs["languages"] = "Choose languages from the list."
		}
	}
	if e.Exam.ExamOnLimit == "" {
		e.Exam.ExamOnLimit = OnLimitEnd
	}
	if e.Exam.ExamOnLimit != OnLimitEnd && e.Exam.ExamOnLimit != OnLimitRecord {
		errs["exam_on_limit"] = "Choose end the attempt or record only."
	}
	if e.Exam.ExamExitLimit < 0 || e.Exam.ExamExitLimit > 20 {
		errs["exam_exit_limit"] = "Choose a limit from 0 to 20."
	}
	if e.Exam.ExamMode {
		e.Exam.FullScreen, e.Exam.CountFocus, e.Exam.BlockPaste, e.Exam.BlockCopy = true, true, true, true
	}
	if e.Audience == "" {
		e.Audience = AudienceEveryone
	}
	if e.Audience != AudienceEveryone && e.Audience != AudienceInvited {
		errs["audience"] = "Choose everyone who can sign in, or only invited students."
	}
	if e.LockedCode != "" && !ValidLockedCode(e.LockedCode) {
		errs["locked_code"] = "Choose shown, folded or hidden."
	}
	if e.FlagPolicy != "" && !ValidFlagPolicy(e.FlagPolicy) {
		errs["flag_policy"] = "Choose review, approve or decline."
	}
	if e.PanelMode != "" && !ValidPanelMode(e.PanelMode) {
		errs["panel_mode"] = "Choose off, flag or cover."
	}
	e.ContactEmail = strings.ToLower(strings.TrimSpace(e.ContactEmail))
	if !auth.ValidContactEmail(e.ContactEmail) {
		errs["contact_email"] = "Enter a single email address, such as contest@college.edu."
	}
	if len(errs) == 0 {
		return nil
	}
	return errs
}

func lockedOrDefault(s string) string {
	if s == "" {
		return LockedShown
	}
	return s
}

// Create adds a contest (unpublished). Its slug is derived from the
// title (Slugify), with -2, -3 added when another contest has it. A
// non-empty key (v4 U13) makes a repeated request by the same person
// return the contest the first one made.
func (s *Service) Create(ctx context.Context, e Edit, by int64, key string) (*Contest, error) {
	e.Published = false
	if errs := e.check(); errs != nil {
		return nil, errs
	}
	if err := checkClientKey(key); err != nil {
		return nil, err
	}
	const byKey = `SELECT id FROM contests WHERE coalesce(created_by, 0) = ? AND client_key = ? AND client_key <> ''`
	if c, err := s.repeated(ctx, byKey, by, key); c != nil || err != nil {
		return c, err
	}
	now := s.now().UnixMilli()
	langs, _ := json.Marshal(e.Languages)
	sebSettings := seb.DefaultSettings()
	if e.SEBSettings != nil {
		sebSettings = *e.SEBSettings
	}
	sebSettings, nerr := normalizeSEBSettings(sebSettings)
	if nerr != nil {
		return nil, nerr
	}
	sebSettingsJSON, err := json.Marshal(sebSettings)
	if err != nil {
		return nil, err
	}
	var sebMasterCode, sebQuitPath any
	if e.SEBRequired {
		mc, err := seb.GenerateMasterCode()
		if err != nil {
			return nil, err
		}
		qp, err := seb.GenerateQuitPath()
		if err != nil {
			return nil, err
		}
		sebMasterCode, sebQuitPath = mc, qp
	}
	base := Slugify(e.Title)
	for n := 1; n <= 100; n++ {
		slug := base
		if n > 1 {
			slug = fmt.Sprintf("%s-%d", base, n)
		}
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		var id int64
		err = tx.QueryRowContext(ctx, `INSERT INTO contests (slug, title, description_md, starts_at, ends_at,
			freeze_minutes, published, practice_after_end, min_gap_s, max_per_problem, unlimited_submissions, languages, honour_text, hold_reveal,
			full_screen, count_focus, block_paste, block_copy, exam_mode, exam_exit_limit, exam_on_limit, created_by, created_at, updated_at, client_key, audience, contact_email, locked_code, graded, flag_policy, panel_mode, seb_required, seb_settings, seb_master_code, seb_quit_path)
			VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			slug, e.Title, e.Description, e.StartsAt.UnixMilli(), e.EndsAt.UnixMilli(),
			e.FreezeMinutes, e.PracticeAfterEnd, e.MinGapS, e.MaxPerProblem, e.UnlimitedSubmissions, string(langs), e.HonourText, e.HoldReveal,
			e.Exam.FullScreen, e.Exam.CountFocus, e.Exam.BlockPaste, e.Exam.BlockCopy, e.Exam.ExamMode, e.Exam.ExamExitLimit, e.Exam.ExamOnLimit,
			nullID(by), now, now, key, e.Audience, e.ContactEmail, lockedOrDefault(e.LockedCode), e.Graded, flagPolicyOrDefault(e.FlagPolicy), panelModeOrDefault(e.PanelMode), e.SEBRequired, string(sebSettingsJSON), sebMasterCode, sebQuitPath).Scan(&id)
		if db.IsUnique(err) {
			tx.Rollback()
			// Either the slug is taken or an earlier copy of this request
			// won the key; the key's contest, if there is one, answers.
			if c, err := s.repeated(ctx, byKey, by, key); c != nil || err != nil {
				return c, err
			}
			continue
		}
		if err != nil {
			tx.Rollback()
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO contest_organisers (contest_id, user_id, added_by, added_at)
			VALUES (?, ?, ?, ?)`, id, by, by, now); err != nil {
			tx.Rollback()
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return s.Get(ctx, id)
	}
	return nil, FieldErrors{"title": "Too many contests have this title. Change it a little."}
}

var slugUnsafe = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify makes a contest's address from its title: lowercase letters and
// digits joined by single hyphens, at most 48 characters, "contest" when
// nothing is left.
func Slugify(title string) string {
	s := strings.Trim(slugUnsafe.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(s) > 48 {
		s = strings.TrimRight(s[:48], "-")
	}
	if s == "" {
		return "contest"
	}
	return s
}

// Update saves the contest form for by. Publishing checks every problem is
// still the validated version that was added. The settings that
// changed are recorded in the audit log in the same transaction.
func (s *Service) Update(ctx context.Context, id int64, e Edit, by Actor) (*Contest, error) {
	if errs := e.check(); errs != nil {
		return nil, errs
	}
	c, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if e.Published {
		if len(c.Problems) == 0 {
			return nil, FieldErrors{"published": "Add at least one problem before publishing."}
		}
		for _, p := range c.Problems {
			if !p.Ready {
				return nil, FieldErrors{"published": fmt.Sprintf("Problem %s changed or lost its validation since it was added. Validate it and add it again.", p.Label)}
			}
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Limiting a contest to invited students after someone started would
	// lock them out mid-contest; opening it to everyone is always allowed.
	if c.Audience == AudienceEveryone && e.Audience == AudienceInvited {
		var started bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM contest_starts WHERE contest_id = ?)`, id).Scan(&started); err != nil {
			return nil, err
		}
		if started {
			return nil, FieldErrors{"audience": "Students have already started this contest, so it can no longer be limited to invited students."}
		}
	}
	// Whether results earn points is part of what students sign up for, so
	// it is fixed once the contest has started.
	if e.Graded != c.Graded && !s.now().Before(c.Schedule.StartsAt) {
		return nil, FieldErrors{"graded": "Graded can't change after the contest starts."}
	}
	sebSettings := c.SEBSettings
	if e.SEBSettings != nil {
		sebSettings = *e.SEBSettings
	}
	if sebSettings, err = normalizeSEBSettings(sebSettings); err != nil {
		return nil, err
	}
	sebSettingsChanged := sebSettings != c.SEBSettings
	// Exam mode and its limit are part of what students sign up for, so they
	// are fixed once the contest has started. What happens at the limit is not.
	if !s.now().Before(c.Schedule.StartsAt) {
		if e.Exam.ExamMode != c.Exam.ExamMode {
			return nil, FieldErrors{"exam_mode": "Exam mode can't change after the contest starts."}
		}
		if (e.Exam.ExamMode || c.Exam.ExamMode) && e.Exam.ExamExitLimit != c.Exam.ExamExitLimit {
			return nil, FieldErrors{"exam_exit_limit": "The exit limit can't change after the contest starts."}
		}
		if e.SEBRequired != c.SEBRequired {
			return nil, FieldErrors{"seb_required": "Require Safe Exam Browser can't change after the contest starts."}
		}
		if sebSettingsChanged {
			return nil, ErrSEBSettingsLocked
		}
	}
	// The slug was derived at create and stays, so links keep working.
	e.Slug = c.Slug
	if e.LockedCode == "" {
		e.LockedCode = c.LockedCode
	}
	if e.FlagPolicy == "" {
		e.FlagPolicy = c.FlagPolicy
	}
	if e.PanelMode == "" {
		e.PanelMode = c.PanelMode
	}
	e.SEBSettings = &sebSettings
	langs, _ := json.Marshal(e.Languages)
	sebSettingsJSON, err := json.Marshal(sebSettings)
	if err != nil {
		return nil, err
	}
	versionBump := 0
	if sebSettingsChanged {
		versionBump = 1
	}
	if e.SEBRequired && s.now().Before(c.Schedule.StartsAt) {
		var curMaster, curQuit sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT seb_master_code, seb_quit_path FROM contests WHERE id = ?`, id).
			Scan(&curMaster, &curQuit); err != nil {
			return nil, err
		}
		if !curMaster.Valid || curMaster.String == "" {
			mc, err := seb.GenerateMasterCode()
			if err != nil {
				return nil, err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE contests SET seb_master_code = ? WHERE id = ?`, mc, id); err != nil {
				return nil, err
			}
		}
		if !curQuit.Valid || curQuit.String == "" {
			qp, err := seb.GenerateQuitPath()
			if err != nil {
				return nil, err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE contests SET seb_quit_path = ? WHERE id = ?`, qp, id); err != nil {
				return nil, err
			}
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE contests SET title = ?, description_md = ?, starts_at = ?, ends_at = ?,
		freeze_minutes = ?, published = ?, practice_after_end = ?, min_gap_s = ?, max_per_problem = ?, unlimited_submissions = ?, languages = ?, honour_text = ?,
		hold_reveal = ?, full_screen = ?, count_focus = ?, block_paste = ?, block_copy = ?, exam_mode = ?, exam_exit_limit = ?, exam_on_limit = ?, audience = ?, contact_email = ?, locked_code = ?, graded = ?, flag_policy = ?, panel_mode = ?, seb_required = ?, seb_settings = ?, seb_settings_version = seb_settings_version + ?, updated_at = ? WHERE id = ?`,
		e.Title, e.Description, e.StartsAt.UnixMilli(), e.EndsAt.UnixMilli(),
		e.FreezeMinutes, e.Published, e.PracticeAfterEnd,
		e.MinGapS, e.MaxPerProblem, e.UnlimitedSubmissions, string(langs), e.HonourText, e.HoldReveal,
		e.Exam.FullScreen, e.Exam.CountFocus, e.Exam.BlockPaste, e.Exam.BlockCopy, e.Exam.ExamMode, e.Exam.ExamExitLimit, e.Exam.ExamOnLimit, e.Audience, e.ContactEmail, e.LockedCode, e.Graded, e.FlagPolicy, e.PanelMode, e.SEBRequired, string(sebSettingsJSON), versionBump, s.now().UnixMilli(), id)
	if err != nil {
		return nil, err
	}
	if changes := settingChanges(c, e); len(changes) > 0 {
		if err := s.recordTx(ctx, tx, id, by, AuditSettings, map[string]any{"changes": changes}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.changed(id)
	return s.Get(ctx, id)
}

func nullID(id int64) any {
	if id > 0 {
		return id
	}
	return nil
}

// maxClientKey is the longest request key a create takes, as for Submit.
const maxClientKey = 64

func checkClientKey(key string) error {
	if len(key) > maxClientKey {
		return FieldErrors{"client_key": "The request key is too long."}
	}
	return nil
}

// repeated loads the contest an earlier request with this key made, or
// nil when there is none (or no key). byKey selects its id from (creator, key).
func (s *Service) repeated(ctx context.Context, byKey string, by int64, key string) (*Contest, error) {
	if key == "" {
		return nil, nil
	}
	var id int64
	err := s.DB.QueryRowContext(ctx, byKey, by, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

const contestColumns = `id, slug, title, description_md, starts_at, ends_at, freeze_minutes,
	published, practice_after_end, min_gap_s, max_per_problem, unlimited_submissions,
	languages, honour_text, editorial_md, editorial_published, paused, extended_minutes, hold_reveal, coalesce(revealed_at, 0),
	full_screen, count_focus, block_paste, block_copy, exam_mode, exam_exit_limit, exam_on_limit, archived,
	coalesce(created_by, 0), created_at, updated_at,
	(SELECT coalesce(max(minutes), 0) FROM contest_extensions e WHERE e.contest_id = contests.id), audience, archived_slug, contact_email, locked_code, graded, flag_policy, panel_mode, seb_required, seb_settings, seb_settings_version, coalesce(seb_master_frozen_at, 0)`

func scanContest(sc interface{ Scan(...any) error }) (*Contest, error) {
	var c Contest
	var starts, ends, revealed, created, updated, sebMasterFrozen int64
	var freeze, gap, extended, maxExt int
	var langs, sebSettingsJSON string
	err := sc.Scan(&c.ID, &c.Slug, &c.Title, &c.Description, &starts, &ends, &freeze,
		&c.Published, &c.PracticeAfterEnd, &gap,
		&c.MaxPerProblem, &c.UnlimitedSubmissions, &langs, &c.HonourText, &c.Editorial, &c.EditorialPublished, &c.Paused, &extended, &c.HoldReveal, &revealed,
		&c.Exam.FullScreen, &c.Exam.CountFocus, &c.Exam.BlockPaste, &c.Exam.BlockCopy, &c.Exam.ExamMode, &c.Exam.ExamExitLimit, &c.Exam.ExamOnLimit, &c.Archived, &c.CreatedBy, &created, &updated, &maxExt, &c.Audience, &c.ArchivedSlug, &c.ContactEmail, &c.LockedCode, &c.Graded, &c.FlagPolicy, &c.PanelMode, &c.SEBRequired, &sebSettingsJSON, &c.SEBSettingsVersion, &sebMasterFrozen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.Schedule.StartsAt, c.Schedule.EndsAt = time.UnixMilli(starts), time.UnixMilli(ends)
	c.Schedule.Freeze = time.Duration(freeze) * time.Minute
	c.Schedule.Extended = time.Duration(extended) * time.Minute
	c.MinGap = time.Duration(gap) * time.Second
	c.MaxExtension = time.Duration(maxExt) * time.Minute
	if err := json.Unmarshal([]byte(langs), &c.Languages); err != nil {
		return nil, fmt.Errorf("contest %d: languages: %w", c.ID, err)
	}
	c.SEBSettings = seb.DefaultSettings()
	if strings.TrimSpace(sebSettingsJSON) != "" {
		if err := json.Unmarshal([]byte(sebSettingsJSON), &c.SEBSettings); err != nil {
			return nil, fmt.Errorf("contest %d: seb_settings: %w", c.ID, err)
		}
	}
	if sebMasterFrozen > 0 {
		c.SEBMasterFrozenAt = time.UnixMilli(sebMasterFrozen)
	}
	if revealed > 0 {
		c.RevealedAt = time.UnixMilli(revealed)
	}
	c.CreatedAt, c.UpdatedAt = time.UnixMilli(created), time.UnixMilli(updated)
	return &c, nil
}

// Get loads a contest with its problems.
func (s *Service) Get(ctx context.Context, id int64) (*Contest, error) {
	c, err := scanContest(s.DB.QueryRowContext(ctx, "SELECT "+contestColumns+" FROM contests WHERE id = ?", id))
	if err != nil {
		return nil, err
	}
	return c, s.loadProblems(ctx, c)
}

// GetBySlug loads a contest by its slug.
func (s *Service) GetBySlug(ctx context.Context, slug string) (*Contest, error) {
	c, err := scanContest(s.DB.QueryRowContext(ctx, "SELECT "+contestColumns+" FROM contests WHERE slug = ?", slug))
	if err != nil {
		return nil, err
	}
	return c, s.loadProblems(ctx, c)
}

// refuseChecking refuses a pin while a proof of the problem is open. It runs
// in the pinning transaction, so a proof round cannot be queued between the
// check and the pin.
func refuseChecking(ctx context.Context, tx *sql.Tx, problemID int64, label string) error {
	open, err := problems.OpenProof(ctx, tx, problemID)
	if err != nil {
		return err
	}
	if open {
		return &CheckingError{Label: label}
	}
	return nil
}

// refuseAIDraft is a FieldErrors refusal when the problem's tags carry the AI
// draft tag, and an error when they cannot be read, so the guard never fails
// open. Both SetProblems and the pin update use it.
// Untagged AI-origin drafts without a person's solution are handled by unconfirmedAI, which requires a reason, so this guard checks only the tag.
func refuseAIDraft(tags string, problemID int64, label string) error {
	isTaggedDraft, err := problems.IsAIDraft(tags, "", true)
	if err != nil {
		return fmt.Errorf("problem %d tags: %w", problemID, err)
	}
	if isTaggedDraft {
		return FieldErrors{"problems": fmt.Sprintf("The problem for label %s is an AI draft. Read it and save it in the editor before adding it to a contest.", label)}
	}
	return nil
}

func (s *Service) loadProblems(ctx context.Context, c *Contest) error {
	return s.loadProblemsOf(ctx, []*Contest{c})
}

// loadProblemsOf fills in the problems of several contests with one query.
// Points are the subtask points pinned with each problem, so an edit to a
// problem never changes a contest's board until it is added again.
func (s *Service) loadProblemsOf(ctx context.Context, list []*Contest) error {
	if len(list) == 0 {
		return nil
	}
	byID := map[int64]*Contest{}
	ids := make([]int64, 0, len(list))
	for _, c := range list {
		c.Problems = []ContestProblem{}
		byID[c.ID] = c
		ids = append(ids, c.ID)
	}
	idsJSON, _ := json.Marshal(ids)
	rows, err := s.DB.QueryContext(ctx, `SELECT cp.contest_id, cp.label, cp.problem_id, coalesce(r.title, p.title), coalesce(r.content_hash, ''), cp.points,
		coalesce(p.deleted = 0 AND coalesce(p.validated_hash, '') = r.content_hash AND p.content_hash = r.content_hash, 0),
		coalesce(r.id, 0), coalesce(r.rev, 0), coalesce(r.reconstructed, 0), coalesce(l.id, 0), coalesce(l.rev, 0),
		l.id IS NOT NULL AND l.reconstructed = 0 AND p.deleted = 0 AND (NOT EXISTS (SELECT 1 FROM json_each(p.tags) WHERE lower(trim(value)) = ?) OR EXISTS (SELECT 1 FROM problem_acceptances pa WHERE pa.problem_id = p.id AND pa.content_hash = p.content_hash AND pa.withdrawn_at IS NULL)) AND coalesce(p.validated_hash, '') = l.content_hash AND p.content_hash = l.content_hash,
		coalesce(l.id IS NOT NULL AND l.content_hash = r.content_hash, 0), p.deleted
		FROM contest_problems cp JOIN problems p ON p.id = cp.problem_id
		LEFT JOIN problem_revisions r ON r.id = cp.revision_id
		LEFT JOIN problem_revisions l ON l.problem_id = cp.problem_id
			AND l.rev = (SELECT max(m.rev) FROM problem_revisions m WHERE m.problem_id = cp.problem_id)
		WHERE cp.contest_id IN (SELECT value FROM json_each(?)) ORDER BY cp.contest_id, cp.ord`, problems.AIDraftTag, string(idsJSON))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p ContestProblem
		var cid int64
		var points string
		if err := rows.Scan(&cid, &p.Label, &p.ProblemID, &p.Title, &p.PinnedHash, &points, &p.Ready,
			&p.RevisionID, &p.Rev, &p.Reconstructed, &p.LatestRevisionID, &p.LatestRev, &p.LatestReady, &p.LatestStatementOnly, &p.Deleted); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(points), &p.Points); err != nil {
			return fmt.Errorf("contest %d problem %s: points: %w", cid, p.Label, err)
		}
		if c := byID[cid]; c != nil {
			c.Problems = append(c.Problems, p)
		}
	}
	return rows.Err()
}

// List returns contests, newest start first, with their problems: two
// queries however many contests there are.
func (s *Service) List(ctx context.Context, archived bool) ([]*Contest, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT "+contestColumns+" FROM contests WHERE archived = 0 OR ? ORDER BY starts_at DESC, id DESC", archived)
	if err != nil {
		return nil, err
	}
	var out []*Contest
	for rows.Next() {
		c, err := scanContest(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, s.loadProblemsOf(ctx, out)
}

// ProblemChoice is one row of the problem picker.
type ProblemChoice struct {
	ProblemID int64
	Label     string
	// AIReason is an admin's reason to grade a problem the AI wizard made
	// when no person has written a solution for it. It is recorded in the
	// audit log; once recorded for this contest it is not asked again.
	AIReason string
}

var labelPattern = regexp.MustCompile(`^[A-Z][0-9]?$`)

// pin is one problem as the audit log records a problem change.
type pin struct {
	Label      string `json:"label"`
	ProblemID  int64  `json:"problem_id"`
	Hash       string `json:"pinned_hash"`
	RevisionID int64  `json:"revision_id"`
	Rev        int    `json:"rev"`
}

// SetProblems replaces the contest's problems for by. Each must be
// validated; its current content hash and newest revision are pinned. A
// problem the AI wizard made needs a person's solution (problems saved with
// a changed reference or brute force) or an admin's reason (AIReason),
// else the whole change is refused with AIProblemError. The change, and
// each new reason, is recorded in the audit log in the same transaction.
//
// loaded, when not nil, is the problem ids the caller last saw in the
// contest. A problem in the contest that is not in it was added since (by
// AddProblems), so the save is refused with ErrProblemsChanged instead of
// erasing it. An empty list is checked; nil is not (an old client).
func (s *Service) SetProblems(ctx context.Context, id int64, choices []ProblemChoice, by Actor, loaded *[]int64) (*Contest, error) {
	if len(choices) > 26 {
		return nil, FieldErrors{"problems": "Use at most 26 problems."}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var published, practice bool
	var startsAt, endsAt int64
	err = tx.QueryRowContext(ctx, "SELECT published, practice_after_end, starts_at, ends_at FROM contests WHERE id = ?", id).
		Scan(&published, &practice, &startsAt, &endsAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	// Once students could see hidden tests here (practice after the end),
	// its problems stay: the bank marks a problem as shown from the
	// contests that hold it, and taking it out would hide that
	// before an exam.
	nowMs := s.now().UnixMilli()
	shown := published && practice && endsAt <= nowMs
	var before []pin
	rows, err := tx.QueryContext(ctx, `SELECT cp.label, cp.problem_id, coalesce(r.content_hash, ''), coalesce(cp.revision_id, 0), coalesce(r.rev, 0)
		FROM contest_problems cp LEFT JOIN problem_revisions r ON r.id = cp.revision_id WHERE cp.contest_id = ? ORDER BY cp.ord`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p pin
		if err := rows.Scan(&p.Label, &p.ProblemID, &p.Hash, &p.RevisionID, &p.Rev); err != nil {
			rows.Close()
			return nil, err
		}
		before = append(before, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if loaded != nil {
		seen := map[int64]bool{}
		for _, pid := range *loaded {
			seen[pid] = true
		}
		for _, p := range before {
			if !seen[p.ProblemID] {
				return nil, ErrProblemsChanged
			}
		}
	}
	if shown {
		kept := map[int64]bool{}
		for _, ch := range choices {
			kept[ch.ProblemID] = true
		}
		for _, p := range before {
			if !kept[p.ProblemID] {
				return nil, FieldErrors{"problems": fmt.Sprintf("Problem %s stays in this contest: students have seen its hidden tests here in practice, and the problem bank shows that from this contest.", p.Label)}
			}
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM contest_problems WHERE contest_id = ?", id); err != nil {
		return nil, err
	}
	after := []pin{}
	var unconfirmed []string
	type confirmation struct {
		label     string
		problemID int64
		reason    string
	}
	var confirmations []confirmation
	seenLabel, seenProblem := map[string]bool{}, map[int64]bool{}
	for i, ch := range choices {
		if !labelPattern.MatchString(ch.Label) || seenLabel[ch.Label] {
			return nil, FieldErrors{"problems": fmt.Sprintf("Label %q must be a capital letter, used once.", ch.Label)}
		}
		if seenProblem[ch.ProblemID] {
			return nil, FieldErrors{"problems": "A problem appears twice."}
		}
		seenLabel[ch.Label], seenProblem[ch.ProblemID] = true, true
		cp, code, err := checkContestProblem(ctx, tx, id, ch.ProblemID)
		if err != nil {
			return nil, err
		}
		// The message names the label the organiser chose, never the
		// problem's title, so ids cannot be used to list the bank.
		if err := refusalError(code, ch.Label); err != nil {
			return nil, err
		}
		reason := strings.TrimSpace(ch.AIReason)
		switch {
		case !cp.NeedsAI:
		case utf8.RuneCountInString(reason) >= minAIReason:
			confirmations = append(confirmations, confirmation{ch.Label, ch.ProblemID, limitStr(reason, 1000)})
		default:
			unconfirmed = append(unconfirmed, ch.Label)
		}
		hash, points, revID, rev := cp.Hash, cp.Points, cp.RevisionID, cp.Rev
		if _, err := tx.ExecContext(ctx, `INSERT INTO contest_problems (contest_id, problem_id, label, ord, points, revision_id)
			VALUES (?, ?, ?, ?, ?, ?)`, id, ch.ProblemID, ch.Label, i, points, revID); err != nil {
			return nil, err
		}
		after = append(after, pin{ch.Label, ch.ProblemID, hash, revID, rev})
	}
	if len(unconfirmed) > 0 {
		return nil, &AIProblemError{Labels: unconfirmed}
	}
	for _, cf := range confirmations {
		if err := s.recordTx(ctx, tx, id, by, AuditAIProblem, map[string]any{"label": cf.label, "problem_id": cf.problemID,
			"reason": cf.reason}); err != nil {
			return nil, err
		}
	}
	if !slices.Equal(before, after) {
		if err := s.recordTx(ctx, tx, id, by, AuditProblems, map[string]any{"from": nonNilPins(before), "to": after}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.changed(id)
	return s.Get(ctx, id)
}

// Refusal codes of checkContestProblem, also the reasons AddProblems reports.
const (
	RefuseAlreadyAdded = "already_added"
	RefuseLimit        = "limit"
	RefuseNotFound     = "not_found"
	RefuseDeleted      = "deleted"
	RefuseBeingChecked = "being_checked"
	RefuseNotValidated = "not_validated"
	RefuseAIDraft      = "ai_draft"
	RefuseNeedsAI      = "needs_ai_reason"
)

// contestProblem is what a contest pins when it takes a problem.
type contestProblem struct {
	Hash       string
	Tags       string
	Points     string
	RevisionID int64
	Rev        int
	NeedsAI    bool
}

// checkContestProblem decides whether a problem may join a contest now, in
// tx. A refusal is a code and a nil error; an error is a failure to decide.
// NeedsAI is set, with no code, for a problem an admin must confirm.
func checkContestProblem(ctx context.Context, tx *sql.Tx, contestID, problemID int64) (contestProblem, string, error) {
	var cp contestProblem
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM contest_problems WHERE contest_id = ? AND problem_id = ?", contestID, problemID).Scan(&n); err != nil {
		return cp, "", err
	}
	if n > 0 {
		return cp, RefuseAlreadyAdded, nil
	}
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM contest_problems WHERE contest_id = ?", contestID).Scan(&n); err != nil {
		return cp, "", err
	}
	if n >= 26 {
		return cp, RefuseLimit, nil
	}
	var validated sql.NullString
	var origin string
	var solutionByPerson bool
	var deleted bool
	err := tx.QueryRowContext(ctx, "SELECT content_hash, validated_hash, tags, origin, solution_by_person, deleted FROM problems WHERE id = ? AND (archived = 0 OR deleted = 1)", problemID).
		Scan(&cp.Hash, &validated, &cp.Tags, &origin, &solutionByPerson, &deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return cp, RefuseNotFound, nil
	}
	if err != nil {
		return cp, "", err
	}
	if deleted {
		return cp, RefuseDeleted, nil
	}
	open, err := problems.OpenProof(ctx, tx, problemID)
	if err != nil {
		return cp, "", err
	}
	if open {
		return cp, RefuseBeingChecked, nil
	}
	if validated.String != cp.Hash {
		return cp, RefuseNotValidated, nil
	}
	// Unreadable tags are an error, so the guard never fails open.
	_, accepted, err := acceptedAIDraft(ctx, tx, problemID, cp.Hash, cp.Tags, origin, solutionByPerson)
	if err != nil {
		return cp, "", fmt.Errorf("problem %d tags AI draft check: %w", problemID, err)
	}
	if !accepted {
		if err := refuseAIDraft(cp.Tags, problemID, ""); err != nil {
			return cp, RefuseAIDraft, nil
		}
		if cp.NeedsAI, err = unconfirmedAI(ctx, tx, contestID, problemID); err != nil {
			return cp, "", err
		}
	}
	if cp.Points, err = subtaskPoints(ctx, tx, problemID); err != nil {
		return cp, "", err
	}
	// The newest revision records the working copy (every save writes
	// one), so it is the revision with this content hash.
	err = tx.QueryRowContext(ctx, `SELECT id, rev FROM problem_revisions WHERE problem_id = ? AND content_hash = ? AND reconstructed = 0
		ORDER BY rev DESC LIMIT 1`, problemID, cp.Hash).Scan(&cp.RevisionID, &cp.Rev)
	if errors.Is(err, sql.ErrNoRows) {
		return cp, "", fmt.Errorf("problem %d has no revision for its content", problemID)
	}
	return cp, "", err
}

func acceptedAIDraft(ctx context.Context, tx *sql.Tx, problemID int64, hash, tags, origin string, solutionByPerson bool) (bool, bool, error) {
	aiDraft, err := problems.IsAIDraft(tags, origin, solutionByPerson)
	if err != nil {
		return false, false, err
	}
	if !aiDraft {
		return false, false, nil
	}
	accepted, err := problems.Accepted(ctx, tx, problemID, hash)
	return true, accepted, err
}

// refusalError turns a checkContestProblem code into the error SetProblems
// has always returned for it, naming the label the organiser chose.
func refusalError(code, label string) error {
	var msg string
	switch code {
	case "":
		return nil
	case RefuseNotFound:
		msg = fmt.Sprintf("The problem for label %s no longer exists.", label)
	case RefuseDeleted:
		msg = fmt.Sprintf("The problem for label %s was deleted. Remove it from the contest.", label)
	case RefuseBeingChecked:
		return &CheckingError{Label: label}
	case RefuseNotValidated:
		msg = fmt.Sprintf("The problem for label %s is not validated. Validate it before adding it to a contest.", label)
	case RefuseAIDraft:
		msg = fmt.Sprintf("The problem for label %s is an AI draft. Read it and save it in the editor before adding it to a contest.", label)
	case RefuseLimit:
		msg = "Use at most 26 problems."
	case RefuseAlreadyAdded:
		msg = "A problem appears twice."
	default:
		return fmt.Errorf("unexpected problem refusal %q for label %s", code, label)
	}
	return FieldErrors{"problems": msg}
}

// AddedProblem is a problem AddProblems put in the contest, with its label.
type AddedProblem struct {
	ProblemID int64  `json:"problem_id"`
	Label     string `json:"label"`
}

// RefusedProblem is a problem AddProblems left out, with the Refuse code.
type RefusedProblem struct {
	ProblemID int64  `json:"problem_id"`
	Reason    string `json:"reason"`
}

// AddResult is what AddProblems did. Both lists are never nil.
type AddResult struct {
	Added   []AddedProblem   `json:"added"`
	Refused []RefusedProblem `json:"refused"`
	// BattleNote is set by the HTTP handler, not AddProblems: "running" when
	// an added problem is in a running battle, "recent" when one was used in
	// a battle that started in the last 30 days, "" otherwise.
	BattleNote string `json:"battle_note"`
}

// AddProblems adds the validated problems among ids to the contest in one
// transaction, each with the first unused single letter from A to Z, the
// next position and its current revision. The rest are refused with a code.
// Existing rows are not touched. The audit entry and the change event
// follow only when something was added.
func (s *Service) AddProblems(ctx context.Context, id int64, ids []int64, by Actor) (*AddResult, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var one int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM contests WHERE id = ?", id).Scan(&one); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	var before []pin
	used := map[string]bool{}
	rows, err := tx.QueryContext(ctx, `SELECT cp.label, cp.problem_id, coalesce(r.content_hash, ''), coalesce(cp.revision_id, 0), coalesce(r.rev, 0)
		FROM contest_problems cp LEFT JOIN problem_revisions r ON r.id = cp.revision_id WHERE cp.contest_id = ? ORDER BY cp.ord`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p pin
		if err := rows.Scan(&p.Label, &p.ProblemID, &p.Hash, &p.RevisionID, &p.Rev); err != nil {
			rows.Close()
			return nil, err
		}
		before = append(before, p)
		used[p.Label] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	res := &AddResult{Added: []AddedProblem{}, Refused: []RefusedProblem{}}
	after := slices.Clone(before)
	var ord int
	if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(ord) + 1, 0) FROM contest_problems WHERE contest_id = ?", id).Scan(&ord); err != nil {
		return nil, err
	}
	for _, pid := range ids {
		cp, code, err := checkContestProblem(ctx, tx, id, pid)
		if err != nil {
			return nil, err
		}
		if code == "" && cp.NeedsAI {
			code = RefuseNeedsAI
		}
		if code != "" {
			res.Refused = append(res.Refused, RefusedProblem{ProblemID: pid, Reason: code})
			continue
		}
		label := ""
		for c := 'A'; c <= 'Z'; c++ {
			if !used[string(c)] {
				label = string(c)
				break
			}
		}
		if label == "" {
			res.Refused = append(res.Refused, RefusedProblem{ProblemID: pid, Reason: RefuseLimit})
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO contest_problems (contest_id, problem_id, label, ord, points, revision_id)
			VALUES (?, ?, ?, ?, ?, ?)`, id, pid, label, ord, cp.Points, cp.RevisionID); err != nil {
			return nil, err
		}
		used[label] = true
		ord++
		res.Added = append(res.Added, AddedProblem{ProblemID: pid, Label: label})
		after = append(after, pin{label, pid, cp.Hash, cp.RevisionID, cp.Rev})
	}
	if len(res.Added) == 0 {
		return res, nil
	}
	if err := s.recordTx(ctx, tx, id, by, AuditProblems, map[string]any{"from": nonNilPins(before), "to": after}); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.changed(id)
	return res, nil
}

func nonNilPins(p []pin) []pin {
	if p == nil {
		return []pin{}
	}
	return p
}

// subtaskPoints returns a problem's subtask points as a JSON array, for
// pinning with the problem.
func subtaskPoints(ctx context.Context, tx *sql.Tx, problemID int64) (string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT points FROM subtasks WHERE problem_id = ? ORDER BY idx", problemID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	out := []int{}
	for rows.Next() {
		var p int
		if err := rows.Scan(&p); err != nil {
			return "", err
		}
		out = append(out, p)
	}
	b, _ := json.Marshal(out)
	return string(b), rows.Err()
}

// SubmissionCounts returns how many submissions a student made per problem
// id in the contest, practice and judge failures excluded. It counts rows
// by creation and never looks at how far judging got, so in exam mode it
// says nothing about hidden results.
func (s *Service) SubmissionCounts(ctx context.Context, c *Contest, userID int64) (map[int64]int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT problem_id, count(*) FROM submissions
		WHERE contest_id = ? AND user_id = ? AND kind = 'submit' AND practice = 0 AND state <> 'error' GROUP BY problem_id`, c.ID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var pid int64
		var n int
		if err := rows.Scan(&pid, &n); err != nil {
			return nil, err
		}
		out[pid] = n
	}
	return out, rows.Err()
}

func limitStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}

// SetExtension gives one student extra time (0 removes it), audited for
// by. The student is named by id only: the audit log outlives an erasure
// (forget-user rewrites no audit row).
func (s *Service) SetExtension(ctx context.Context, id, userID int64, minutes int, reason string, by Actor) error {
	if minutes < 0 || minutes > 1440 {
		return FieldErrors{"minutes": "Give from 0 to 1440 extra minutes."}
	}
	err := s.audited(ctx, id, by, AuditExtension, func(tx *sql.Tx) (any, bool, error) {
		d, err := setExtensionTx(ctx, tx, id, userID, minutes, reason)
		return d, true, err
	})
	if err == nil {
		s.changed(id)
	}
	return err
}

// setExtensionTx writes one student's extra time inside tx and returns the
// audit details; the caller records the row.
func setExtensionTx(ctx context.Context, tx *sql.Tx, id, userID int64, minutes int, reason string) (map[string]any, error) {
	var from int
	if err := tx.QueryRowContext(ctx, "SELECT coalesce((SELECT minutes FROM contest_extensions WHERE contest_id = ? AND user_id = ?), 0)",
		id, userID).Scan(&from); err != nil {
		return nil, err
	}
	var err error
	if minutes == 0 {
		_, err = tx.ExecContext(ctx, "DELETE FROM contest_extensions WHERE contest_id = ? AND user_id = ?", id, userID)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO contest_extensions (contest_id, user_id, minutes, reason) VALUES (?, ?, ?, ?)
			ON CONFLICT (contest_id, user_id) DO UPDATE SET minutes = excluded.minutes, reason = excluded.reason`,
			id, userID, minutes, limitStr(reason, 200))
	}
	return map[string]any{"user_id": userID, "from_minutes": from, "minutes": minutes, "reason_given": strings.TrimSpace(reason) != ""}, err
}

// Extend adds minutes to everyone's end, audited for by. Once the contest
// has closed it refuses with ErrExtendEnded (walk bug B3): the check and
// the change are one statement, so an extend sent just after the end
// cannot slip through.
func (s *Service) Extend(ctx context.Context, id int64, minutes int, by Actor) error {
	if minutes < 1 || minutes > 240 {
		return FieldErrors{"minutes": "Extend by 1 to 240 minutes."}
	}
	err := s.audited(ctx, id, by, AuditExtend, func(tx *sql.Tx) (any, bool, error) {
		var total int
		now := s.now().UnixMilli()
		err := tx.QueryRowContext(ctx, `UPDATE contests SET extended_minutes = extended_minutes + ?, updated_at = ?
			WHERE id = ? AND ends_at + extended_minutes * 60000 > ? RETURNING extended_minutes`,
			minutes, now, id, now).Scan(&total)
		if errors.Is(err, sql.ErrNoRows) {
			var one int
			if tx.QueryRowContext(ctx, "SELECT 1 FROM contests WHERE id = ?", id).Scan(&one) == nil {
				return nil, false, ErrExtendEnded
			}
			return nil, false, ErrNotFound
		}
		return map[string]int{"minutes": minutes, "extended_minutes": total}, true, err
	})
	if err == nil {
		s.changed(id)
	}
	return err
}

// SetPaused pauses or resumes judging of the contest's submissions,
// audited for by.
func (s *Service) SetPaused(ctx context.Context, id int64, paused bool, by Actor) error {
	action := AuditResume
	if paused {
		action = AuditPause
	}
	err := s.audited(ctx, id, by, action, func(tx *sql.Tx) (any, bool, error) {
		res, err := tx.ExecContext(ctx, "UPDATE contests SET paused = ?, updated_at = ? WHERE id = ?", paused, s.now().UnixMilli(), id)
		if err != nil {
			return nil, false, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, false, ErrNotFound
		}
		return nil, true, nil
	})
	if err == nil && !paused && s.Wake != nil {
		s.Wake()
	}
	return err
}

// extension returns a student's own extra time.
func (s *Service) extension(ctx context.Context, id, userID int64) (time.Duration, error) {
	var m int
	err := s.DB.QueryRowContext(ctx, "SELECT minutes FROM contest_extensions WHERE contest_id = ? AND user_id = ?", id, userID).Scan(&m)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return time.Duration(m) * time.Minute, err
}

// Viewer is the person asking.
type Viewer struct {
	UserID int64
	Email  string
	Role   auth.Role
}

// Access is the viewer's permission level for one contest.
type Access uint8

const (
	// AccessNone means no contest access.
	AccessNone Access = iota
	// AccessParticipate is the student contest path.
	AccessParticipate
	// AccessView is the read-only path for unlisted organisers.
	AccessView
	// AccessManage permits organiser and console routes.
	AccessManage
)

// contestAccess is the single rule for contest-scoped access.
func (s *Service) contestAccess(ctx context.Context, c *Contest, v Viewer) (Access, error) {
	if v.Role == auth.Admin || v.Role == auth.Owner {
		return AccessManage, nil
	}
	if v.Role == auth.Organiser {
		var listed bool
		err := s.DB.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM contest_organisers WHERE contest_id = ? AND user_id = ?)", c.ID, v.UserID).Scan(&listed)
		if err != nil {
			return AccessNone, err
		}
		if listed {
			return AccessManage, nil
		}
		if c.Published {
			return AccessView, nil
		}
		return AccessNone, ErrNotFound
	}
	if !c.Published || c.Archived {
		return AccessNone, ErrNotFound
	}
	if c.Audience == AudienceInvited {
		// One primary-key lookup on every request, so a change to the
		// invites applies at once.
		var invited bool
		err := s.DB.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM contest_invites WHERE contest_id = ? AND user_id = ?)", c.ID, v.UserID).Scan(&invited)
		if err != nil {
			return AccessNone, err
		}
		if !invited {
			return AccessNone, ErrNotFound
		}
	}
	return AccessParticipate, nil
}

// AccessFor reports the contest permission level for a viewer.
func (s *Service) AccessFor(ctx context.Context, c *Contest, v Viewer) (Access, error) {
	return s.contestAccess(ctx, c, v)
}

// StudentState is one student's place in a contest.
type StudentState struct {
	Accepted bool
	Started  time.Time
	Window   Window
	HasClock bool // always true since the start window was cut; kept for the handlers
	Open     bool // may submit for the score now
	Over     bool // their window has ended, or a ban or an early end closed it
	// EndedEarly is true when exam mode ended the attempt (exit limit).
	EndedEarly bool
	// Ban is the live ban that closed the window, nil when there is none.
	// Lifting it reopens the window; the personal end never moves.
	Ban *auth.Ban
	// Extension is the student's own extra time.
	Extension time.Duration
}

// State returns a student's place in the contest at now.
func (s *Service) State(ctx context.Context, c *Contest, userID int64) (StudentState, error) {
	return s.StateAt(ctx, c, userID, s.now())
}

// StateAt returns a student's place in the contest at the supplied request time.
func (s *Service) StateAt(ctx context.Context, c *Contest, userID int64, now time.Time) (StudentState, error) {
	var st StudentState
	var started, accepted int64
	var endedEarly sql.NullInt64
	err := s.DB.QueryRowContext(ctx, "SELECT started_at, honour_accepted_at, ended_early_at FROM contest_starts WHERE contest_id = ? AND user_id = ?", c.ID, userID).
		Scan(&started, &accepted, &endedEarly)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return st, err
	}
	if err == nil {
		st.Accepted, st.Started = true, time.UnixMilli(started)
	}
	ext, err := s.extension(ctx, c.ID, userID)
	if err != nil {
		return st, err
	}
	st.Extension = ext
	st.Window, st.HasClock = c.Schedule.StudentWindow(ext), true
	st.Over = !now.Before(st.Window.Ends) || endedEarly.Valid
	st.EndedEarly = endedEarly.Valid
	// A failed check refuses: the error is returned and no state with an open window.
	ban, err := auth.ActiveBan(ctx, s.DB, userID, auth.BanContest, c.ID, now)
	if err != nil {
		return StudentState{}, err
	}
	if ban != nil {
		st.Ban, st.Over = ban, true
	}
	st.Open = st.Accepted && !now.Before(st.Window.Opens) && !st.Over
	return st, nil
}

// Start records the student's acceptance of the honour code. Starting
// twice is harmless.
func (s *Service) Start(ctx context.Context, c *Contest, userID int64, accept bool) error {
	if !accept {
		return FieldErrors{"accept_honour": "Read the rules and agree to them to start."}
	}
	now := s.now()
	if ban, err := auth.ActiveBan(ctx, s.DB, userID, auth.BanContest, c.ID, now); err != nil {
		return err
	} else if ban != nil {
		return ErrBanned
	}
	if now.Before(c.Schedule.StartsAt) {
		return FieldErrors{"accept_honour": "The contest has not started yet."}
	}
	// Starting after the end would only add an empty row to the board;
	// the problems are open for reading (and practice) without it.
	ext, err := s.extension(ctx, c.ID, userID)
	if err != nil {
		return err
	}
	if !now.Before(c.Schedule.Close().Add(ext)) {
		return FieldErrors{"accept_honour": "The contest has ended."}
	}
	res, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO contest_starts (contest_id, user_id, started_at, honour_accepted_at) VALUES (?, ?, ?, ?)`,
		c.ID, userID, now.UnixMilli(), now.UnixMilli())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		s.changed(c.ID) // a new participant on the board
	}
	return nil
}

// PinnedInOpenContest reports whether a contest other than except pins
// the problem and has not closed for everyone yet (personal extensions
// included), drafts and upcoming contests too. Practice then keeps the
// problem's hidden tests to itself.
func (s *Service) PinnedInOpenContest(ctx context.Context, problemID, except int64) (bool, error) {
	var pending bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM contest_problems cp JOIN contests c ON c.id = cp.contest_id
		JOIN contest_final f ON f.contest_id = c.id
		WHERE cp.problem_id = ? AND c.id != ? AND c.archived = 0 AND f.final_at > ?)`,
		problemID, except, s.now().UnixMilli()).Scan(&pending)
	return pending, err
}

// normalizeSEBSettings fills the exit PIN format an older client leaves out
// and refuses one that is not digits, letters or mixed.
func normalizeSEBSettings(in seb.Settings) (seb.Settings, error) {
	if in.ExitPINFormat == "" {
		in.ExitPINFormat = seb.PINDigits
	}
	if !seb.ValidPINFormat(in.ExitPINFormat) {
		return in, FieldErrors{"exit_pin_format": "Pick digits, letters or mixed."}
	}
	return in, nil
}
