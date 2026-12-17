// Package export builds a read-only personal data export for one user, in
// JSON or zip format, capped in memory and serialised to one build at a time
// (V225-25, V225-37). Every query passes through a fixed column allow-list.
package export

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// MaxBytes is the maximum size of a generated export file.
const MaxBytes = 50 << 20

// Export file formats accepted by Service.Build.
const (
	// FormatJSON produces a single JSON document with all requested sections.
	FormatJSON = "json"
	// FormatZip produces a zip archive of CSV tables and submitted code files.
	FormatZip = "zip"
)

// Export section identifiers accepted by Service.Build.
const (
	// SectionProfile exports the account row and sign-in timestamps.
	SectionProfile = "profile"
	// SectionContests exports contest starts, extensions, results and points.
	SectionContests = "contests"
	// SectionBans exports ban scopes and dates without staff reasons.
	SectionBans = "bans"
	// SectionDrafts exports saved practice and contest code drafts.
	SectionDrafts = "drafts"
	// SectionQuestions exports contest clarification questions and answers.
	SectionQuestions = "questions"
	// SectionSubmissions exports submissions and sample-only test outcomes.
	SectionSubmissions = "submissions"
	// SectionBattles exports battle name, rating, rooms (player count only) and code.
	SectionBattles = "battles"
	// SectionIntegrity exports integrity events and case decisions without staff reasons.
	SectionIntegrity = "integrity"
)

// AllSections lists every valid export section in display order.
var AllSections = []string{
	SectionProfile,
	SectionContests,
	SectionBans,
	SectionDrafts,
	SectionQuestions,
	SectionSubmissions,
	SectionBattles,
	SectionIntegrity,
}

// Sentinel errors returned by Service.Build.
var (
	// ErrBusy reports that another personal data export is already running.
	ErrBusy = errors.New("another export is already running")
	// ErrTooLarge reports that the generated export exceeds the 50 MB cap.
	ErrTooLarge = errors.New("export exceeds the 50 MB size limit")
	// ErrNotFound reports that no user exists with the requested id.
	ErrNotFound = errors.New("account not found")
	// ErrInvalidSection reports an empty or unknown section list.
	ErrInvalidSection = errors.New("unknown export section")
	// ErrInvalidFormat reports a format other than json or zip.
	ErrInvalidFormat = errors.New("unknown export format")
)

var buildMu sync.Mutex

type querySpec struct {
	name    string
	columns []string
	sql     string
}

var (
	qProfileAccount = querySpec{
		name:    "profile_account",
		columns: []string{"id", "email", "name", "role", "disabled", "created_at", "last_login_at", "theme", "verdicts", "leaderboards_hidden"},
		sql: `SELECT id, email, name, role, disabled, created_at, last_login_at, theme, verdicts, leaderboards_hidden
			FROM users WHERE id = ?`,
	}
	qProfileSessions = querySpec{
		name:    "profile_sessions",
		columns: []string{"created_at", "expires_at", "remember", "last_seen_at"},
		sql: `SELECT created_at, expires_at, remember, last_seen_at
			FROM sessions WHERE user_id = ? ORDER BY created_at ASC`,
	}
	qContestStarts = querySpec{
		name:    "contest_starts",
		columns: []string{"contest_id", "contest_slug", "contest_title", "started_at", "honour_accepted_at"},
		sql: `SELECT cs.contest_id, c.slug AS contest_slug, c.title AS contest_title, cs.started_at, cs.honour_accepted_at
			FROM contest_starts cs
			JOIN contests c ON c.id = cs.contest_id
			WHERE cs.user_id = ?
			ORDER BY cs.started_at ASC, cs.contest_id ASC`,
	}
	qContestExtensions = querySpec{
		name:    "contest_extensions",
		columns: []string{"contest_id", "contest_slug", "contest_title", "minutes"},
		sql: `SELECT ce.contest_id, c.slug AS contest_slug, c.title AS contest_title, ce.minutes
			FROM contest_extensions ce
			JOIN contests c ON c.id = ce.contest_id
			WHERE ce.user_id = ?
			ORDER BY ce.contest_id ASC`,
	}
	qContestResults = querySpec{
		name:    "contest_results",
		columns: []string{"contest_id", "contest_slug", "contest_title", "problem_id", "problem_slug", "problem_label", "best_score", "max_score", "submissions"},
		sql: `SELECT s.contest_id, c.slug AS contest_slug, c.title AS contest_title,
				s.problem_id, p.slug AS problem_slug, coalesce(cp.label, '') AS problem_label,
				max(s.score) AS best_score, max(s.max_score) AS max_score, count(*) AS submissions
			FROM submissions s
			JOIN contests c ON c.id = s.contest_id
			JOIN problems p ON p.id = s.problem_id
			LEFT JOIN contest_problems cp ON cp.contest_id = s.contest_id AND cp.problem_id = s.problem_id
			WHERE s.user_id = ? AND s.contest_id IS NOT NULL AND s.kind = 'submit' AND s.practice = 0
			GROUP BY s.contest_id, s.problem_id
			ORDER BY s.contest_id ASC, coalesce(cp.ord, 0) ASC, s.problem_id ASC`,
	}
	qContestPointsAwards = querySpec{
		name:    "contest_points_awards",
		columns: []string{"contest_id", "contest_slug", "contest_title", "place", "field", "points", "removed_at", "updated_at"},
		sql: `SELECT a.contest_id, c.slug AS contest_slug, c.title AS contest_title,
				a.place, a.field, a.points, a.removed_at, a.updated_at
			FROM contest_points_awards a
			JOIN contests c ON c.id = a.contest_id
			WHERE a.user_id = ?
			ORDER BY a.contest_id ASC`,
	}
	qContestPointsAdjustments = querySpec{
		name:    "contest_points_adjustments",
		columns: []string{"id", "delta", "at"},
		sql: `SELECT id, delta, at
			FROM contest_points_adjustments
			WHERE user_id = ?
			ORDER BY at ASC, id ASC`,
	}
	qBans = querySpec{
		name:    "bans",
		columns: []string{"id", "scope", "contest_id", "contest_slug", "contest_title", "at", "until", "lifted_at"},
		sql: `SELECT b.id, b.scope, b.contest_id, coalesce(c.slug, '') AS contest_slug, coalesce(c.title, '') AS contest_title,
				b.at, b.until, b.lifted_at
			FROM bans b
			LEFT JOIN contests c ON c.id = b.contest_id
			WHERE b.user_id = ?
			ORDER BY b.at ASC, b.id ASC`,
	}
	qDrafts = querySpec{
		name:    "drafts",
		columns: []string{"contest_id", "contest_slug", "problem_id", "problem_slug", "language", "source", "updated_at"},
		sql: `SELECT d.contest_id, coalesce(c.slug, '') AS contest_slug, d.problem_id, p.slug AS problem_slug,
				d.language, d.source, d.updated_at
			FROM drafts d
			JOIN problems p ON p.id = d.problem_id
			LEFT JOIN contests c ON c.id = d.contest_id AND d.contest_id > 0
			WHERE d.user_id = ?
			ORDER BY d.updated_at ASC, d.problem_id ASC, d.contest_id ASC`,
	}
	qQuestions = querySpec{
		name:    "questions",
		columns: []string{"id", "contest_id", "contest_slug", "contest_title", "problem_label", "question", "answer", "public", "created_at", "answered_at"},
		sql: `SELECT cl.id, cl.contest_id, c.slug AS contest_slug, c.title AS contest_title,
				coalesce(cl.problem_label, '') AS problem_label, cl.question, cl.answer, cl.public, cl.created_at, cl.answered_at
			FROM clarifications cl
			JOIN contests c ON c.id = cl.contest_id
			WHERE cl.asked_by = ?
			ORDER BY cl.created_at ASC, cl.id ASC`,
	}
	qSubmissions = querySpec{
		name: "submissions",
		columns: []string{
			"id", "contest_id", "contest_slug", "problem_label", "problem_id", "problem_slug",
			"kind", "language", "source", "state", "verdict", "score", "max_score",
			"max_time_ms", "max_memory_kb", "practice", "created_at", "judged_at",
		},
		sql: `SELECT s.id, s.contest_id, coalesce(c.slug, '') AS contest_slug,
				coalesce(cp.label, '') AS problem_label, s.problem_id, p.slug AS problem_slug,
				s.kind, s.language, s.source, s.state, s.verdict, s.score, s.max_score,
				s.max_time_ms, s.max_memory_kb, s.practice, s.created_at, s.judged_at
			FROM submissions s
			JOIN problems p ON p.id = s.problem_id
			LEFT JOIN contests c ON c.id = s.contest_id
			LEFT JOIN contest_problems cp ON cp.contest_id = s.contest_id AND cp.problem_id = s.problem_id
			WHERE s.user_id = ?
			ORDER BY s.created_at ASC, s.id ASC`,
	}
	qSubmissionSampleTests = querySpec{
		name:    "submission_sample_tests",
		columns: []string{"submission_id", "idx", "verdict", "time_ms", "memory_kb"},
		sql: `SELECT s.id AS submission_id, jr.idx, jr.verdict, jr.time_ms, jr.memory_kb
			FROM submissions s
			JOIN job_results jr ON jr.job_id = s.job_id AND jr.kind = 'test'
			JOIN revision_tests rt ON rt.revision_id = s.revision_id AND rt.idx = jr.idx AND rt.kind = 'sample'
			WHERE s.user_id = ? AND s.revision_id IS NOT NULL AND s.job_id IS NOT NULL
			ORDER BY s.id ASC, jr.idx ASC`,
	}
	qBattleName = querySpec{
		name:    "battle_name",
		columns: []string{"name", "updated_at"},
		sql:     `SELECT name, updated_at FROM battle_names WHERE user_id = ?`,
	}
	qBattleRating = querySpec{
		name:    "battle_rating",
		columns: []string{"rating", "battles", "streak", "best_streak", "updated_at"},
		sql:     `SELECT rating, battles, streak, best_streak, updated_at FROM battle_ratings WHERE user_id = ?`,
	}
	qBattleRatingChanges = querySpec{
		name:    "battle_rating_changes",
		columns: []string{"room_id", "before", "after", "place", "weight_note", "room_started_at"},
		sql: `SELECT rc.room_id, rc."before", rc."after", rc.place, rc.weight_note, br.started_at AS room_started_at
			FROM battle_rating_changes rc
			JOIN battle_rooms br ON br.id = rc.room_id
			WHERE rc.user_id = ?
			ORDER BY coalesce(br.started_at, br.created_at) ASC, rc.room_id ASC`,
	}
	qBattleRatingAdjustments = querySpec{
		name:    "battle_rating_adjustments",
		columns: []string{"id", "before", "after", "at"},
		sql: `SELECT id, "before", "after", at
			FROM battle_rating_adjustments
			WHERE user_id = ?
			ORDER BY at ASC, id ASC`,
	}
	qBattleRooms = querySpec{
		name: "battle_rooms",
		columns: []string{
			"room_id", "state", "topics", "difficulty", "problem_count", "minutes", "rated",
			"created_at", "started_at", "ended_at", "joined_at", "left_at", "gave_up_at", "player_count",
		},
		sql: `SELECT br.id AS room_id, br.state, br.topics, br.difficulty, br.problem_count, br.minutes, br.rated,
				br.created_at, br.started_at, br.ended_at, bp.joined_at, bp.left_at, bp.gave_up_at,
				(SELECT count(*) FROM battle_players bp2 WHERE bp2.room_id = br.id) AS player_count
			FROM battle_players bp
			JOIN battle_rooms br ON br.id = bp.room_id
			WHERE bp.user_id = ?
			ORDER BY br.created_at ASC, br.id ASC`,
	}
	qBattleSubmissions = querySpec{
		name: "battle_submissions",
		columns: []string{
			"id", "room_id", "position", "problem_id", "problem_slug",
			"kind", "language", "source", "created_at", "judged_at", "verdict", "solved",
		},
		sql: `SELECT bs.id, bs.room_id, bs.position, bs.problem_id, p.slug AS problem_slug,
				bs.kind, bs.language, bs.source, bs.created_at, bs.judged_at, bs.verdict, bs.solved
			FROM battle_submissions bs
			JOIN problems p ON p.id = bs.problem_id
			WHERE bs.user_id = ?
			ORDER BY bs.created_at ASC, bs.id ASC`,
	}
	qBattleDrafts = querySpec{
		name:    "battle_drafts",
		columns: []string{"room_id", "position", "problem_id", "language", "source", "updated_at"},
		sql: `SELECT bd.room_id, bd.position, coalesce(bp.problem_id, 0) AS problem_id, bd.language, bd.source, bd.updated_at
			FROM battle_drafts bd
			LEFT JOIN battle_problems bp ON bp.room_id = bd.room_id AND bp.position = bd.position
			WHERE bd.user_id = ?
			ORDER BY bd.updated_at ASC, bd.room_id ASC, bd.position ASC`,
	}
	qIntegrityEvents = querySpec{
		name:    "integrity_events",
		columns: []string{"id", "contest_id", "contest_slug", "problem_id", "problem_slug", "kind", "size", "created_at"},
		sql: `SELECT ie.id, ie.contest_id, coalesce(c.slug, '') AS contest_slug,
				ie.problem_id, coalesce(p.slug, '') AS problem_slug, ie.kind, ie.size, ie.created_at
			FROM integrity_events ie
			LEFT JOIN contests c ON c.id = ie.contest_id AND ie.contest_id > 0
			LEFT JOIN problems p ON p.id = ie.problem_id AND ie.problem_id > 0
			WHERE ie.user_id = ?
			ORDER BY ie.created_at ASC, ie.id ASC`,
	}
	qIntegrityCases = querySpec{
		name:    "integrity_cases",
		columns: []string{"id", "contest_id", "contest_slug", "contest_title", "decision", "decided_at"},
		sql: `SELECT ic.id, ic.contest_id, c.slug AS contest_slug, c.title AS contest_title, ic.decision, ic.decided_at
			FROM integrity_cases ic
			JOIN contests c ON c.id = ic.contest_id
			WHERE ic.user_id = ?
			ORDER BY ic.decided_at ASC, ic.id ASC`,
	}
	qExamExits = querySpec{
		name:    "exam_exits",
		columns: []string{"contest_id", "contest_slug", "at", "client_at"},
		sql: `SELECT ee.contest_id, coalesce(c.slug, '') AS contest_slug, ee.at, ee.client_at
			FROM exam_exits ee
			LEFT JOIN contests c ON c.id = ee.contest_id
			WHERE ee.user_id = ?
			ORDER BY ee.at ASC, ee.contest_id ASC`,
	}
	qExamSignals = querySpec{
		name:    "exam_signals",
		columns: []string{"id", "contest_id", "contest_slug", "kind", "at"},
		sql: `SELECT es.id, es.contest_id, coalesce(c.slug, '') AS contest_slug, es.kind, es.at
			FROM exam_signals es
			LEFT JOIN contests c ON c.id = es.contest_id
			WHERE es.user_id = ?
			ORDER BY es.at ASC, es.id ASC`,
	}
	qExamFlags = querySpec{
		name:    "exam_flags",
		columns: []string{"contest_id", "contest_slug", "kind", "page_w", "page_h", "screen_w", "screen_h", "at", "state"},
		sql: `SELECT ef.contest_id, coalesce(c.slug, '') AS contest_slug, ef.kind, ef.page_w, ef.page_h, ef.screen_w, ef.screen_h, ef.at, ef.state
			FROM exam_flags ef
			LEFT JOIN contests c ON c.id = ef.contest_id
			WHERE ef.user_id = ?
			ORDER BY ef.at ASC, ef.id ASC`,
	}
)

var sectionQueries = []querySpec{
	qProfileAccount,
	qProfileSessions,
	qContestStarts,
	qContestExtensions,
	qContestResults,
	qContestPointsAwards,
	qContestPointsAdjustments,
	qBans,
	qDrafts,
	qQuestions,
	qSubmissions,
	qSubmissionSampleTests,
	qBattleName,
	qBattleRating,
	qBattleRatingChanges,
	qBattleRatingAdjustments,
	qBattleRooms,
	qBattleSubmissions,
	qBattleDrafts,
	qIntegrityEvents,
	qIntegrityCases,
	qExamExits,
	qExamSignals,
	qExamFlags,
}

func checkColumns(got, allowed []string) error {
	if len(got) != len(allowed) {
		return fmt.Errorf("got %d columns %v, allow-list has %d %v", len(got), got, len(allowed), allowed)
	}
	allowSet := make(map[string]bool, len(allowed))
	for _, c := range allowed {
		allowSet[c] = true
	}
	seen := make(map[string]bool, len(got))
	for _, c := range got {
		if !allowSet[c] {
			return fmt.Errorf("column %q is not on the allow-list", c)
		}
		if seen[c] {
			return fmt.Errorf("duplicate column %q", c)
		}
		seen[c] = true
	}
	return nil
}

type rowBudget struct {
	used int
	max  int
}

func (b *rowBudget) charge(n int) error {
	if b == nil || b.max <= 0 {
		return nil
	}
	b.used += n
	if b.used > b.max {
		return ErrTooLarge
	}
	return nil
}

func queryRows(ctx context.Context, tx *sql.Tx, spec querySpec, budget *rowBudget, args ...any) ([]map[string]any, error) {
	rows, err := tx.QueryContext(ctx, spec.sql, args...)
	if err != nil {
		return nil, fmt.Errorf("export %s: %w", spec.name, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("export %s columns: %w", spec.name, err)
	}
	if err := checkColumns(cols, spec.columns); err != nil {
		return nil, fmt.Errorf("export %s: %w", spec.name, err)
	}
	out := []map[string]any{}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		for i := range vals {
			vals[i] = nil
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, fmt.Errorf("export %s scan: %w", spec.name, err)
		}
		row := make(map[string]any, len(cols))
		rowBytes := len(cols) * 16
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				s := string(b)
				row[c] = s
				rowBytes += len(s)
			} else if s, ok := vals[i].(string); ok {
				row[c] = s
				rowBytes += len(s)
			} else {
				row[c] = vals[i]
				if vals[i] != nil {
					rowBytes += 8
				}
			}
		}
		if err := budget.charge(rowBytes); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("export %s rows: %w", spec.name, err)
	}
	return out, nil
}

// Service builds personal data exports from a read-only SQLite transaction.
type Service struct {
	DB          *sql.DB
	Now         func() time.Time
	MaxBytes    int
	beforeBuild func()
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) limit() int {
	if s.MaxBytes > 0 {
		return s.MaxBytes
	}
	return MaxBytes
}

// NormalizeSections validates and deduplicates sections, preserving canonical order.
func NormalizeSections(sections []string) ([]string, error) {
	if len(sections) == 0 {
		return nil, ErrInvalidSection
	}
	wanted := make(map[string]bool, len(sections))
	for _, sec := range sections {
		valid := false
		for _, known := range AllSections {
			if sec == known {
				valid = true
				break
			}
		}
		if !valid {
			return nil, fmt.Errorf("%w: %q", ErrInvalidSection, sec)
		}
		wanted[sec] = true
	}
	out := make([]string, 0, len(wanted))
	for _, known := range AllSections {
		if wanted[known] {
			out = append(out, known)
		}
	}
	return out, nil
}

type document struct {
	ExportedAt int64          `json:"exported_at"`
	UserID     int64          `json:"user_id"`
	Sections   map[string]any `json:"sections"`
}

// Build builds the requested sections for userID in format ("json" or "zip").
func (s *Service) Build(ctx context.Context, userID int64, sections []string, format string) ([]byte, string, error) {
	if format != FormatJSON && format != FormatZip {
		return nil, "", fmt.Errorf("%w: %q", ErrInvalidFormat, format)
	}
	ordered, err := NormalizeSections(sections)
	if err != nil {
		return nil, "", err
	}
	if !buildMu.TryLock() {
		return nil, "", ErrBusy
	}
	defer buildMu.Unlock()
	if s.beforeBuild != nil {
		s.beforeBuild()
	}

	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback()

	budget := &rowBudget{max: s.limit()}
	accounts, err := queryRows(ctx, tx, qProfileAccount, budget, userID)
	if err != nil {
		return nil, "", err
	}
	if len(accounts) == 0 {
		return nil, "", ErrNotFound
	}

	now := s.now()
	doc := document{
		ExportedAt: now.UnixMilli(),
		UserID:     userID,
		Sections:   make(map[string]any, len(ordered)),
	}
	for _, sec := range ordered {
		val, err := s.buildSection(ctx, tx, userID, sec, accounts[0], budget)
		if err != nil {
			return nil, "", err
		}
		doc.Sections[sec] = val
	}

	name := fmt.Sprintf("podium-data-%d-%s.%s", userID, now.Format("2006-01-02"), format)
	switch format {
	case FormatJSON:
		lb := &limitedBuffer{max: s.limit()}
		enc := json.NewEncoder(lb)
		enc.SetIndent("", "  ")
		if err := enc.Encode(doc); err != nil {
			return nil, "", err
		}
		return lb.buf.Bytes(), name, nil
	case FormatZip:
		b, err := buildZip(ordered, doc.Sections, s.limit())
		if err != nil {
			return nil, "", err
		}
		return b, name, nil
	default:
		return nil, "", ErrInvalidFormat
	}
}

func (s *Service) buildSection(ctx context.Context, tx *sql.Tx, userID int64, section string, account map[string]any, budget *rowBudget) (any, error) {
	switch section {
	case SectionProfile:
		sessions, err := queryRows(ctx, tx, qProfileSessions, budget, userID)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"account":  account,
			"sessions": sessions,
		}, nil
	case SectionContests:
		starts, err := queryRows(ctx, tx, qContestStarts, budget, userID)
		if err != nil {
			return nil, err
		}
		exts, err := queryRows(ctx, tx, qContestExtensions, budget, userID)
		if err != nil {
			return nil, err
		}
		results, err := queryRows(ctx, tx, qContestResults, budget, userID)
		if err != nil {
			return nil, err
		}
		awards, err := queryRows(ctx, tx, qContestPointsAwards, budget, userID)
		if err != nil {
			return nil, err
		}
		adjs, err := queryRows(ctx, tx, qContestPointsAdjustments, budget, userID)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"starts":             starts,
			"extensions":         exts,
			"results":            results,
			"points_awards":      awards,
			"points_adjustments": adjs,
		}, nil
	case SectionBans:
		return queryRows(ctx, tx, qBans, budget, userID)
	case SectionDrafts:
		return queryRows(ctx, tx, qDrafts, budget, userID)
	case SectionQuestions:
		return queryRows(ctx, tx, qQuestions, budget, userID)
	case SectionSubmissions:
		subs, err := queryRows(ctx, tx, qSubmissions, budget, userID)
		if err != nil {
			return nil, err
		}
		tests, err := queryRows(ctx, tx, qSubmissionSampleTests, budget, userID)
		if err != nil {
			return nil, err
		}
		bySub := make(map[int64][]map[string]any, len(subs))
		for _, t := range tests {
			sid, _ := t["submission_id"].(int64)
			bySub[sid] = append(bySub[sid], map[string]any{
				"idx":       t["idx"],
				"verdict":   t["verdict"],
				"time_ms":   t["time_ms"],
				"memory_kb": t["memory_kb"],
			})
		}
		for _, sub := range subs {
			sid, _ := sub["id"].(int64)
			st := bySub[sid]
			if st == nil {
				st = []map[string]any{}
			}
			sub["sample_tests"] = st
		}
		return subs, nil
	case SectionBattles:
		names, err := queryRows(ctx, tx, qBattleName, budget, userID)
		if err != nil {
			return nil, err
		}
		ratings, err := queryRows(ctx, tx, qBattleRating, budget, userID)
		if err != nil {
			return nil, err
		}
		changes, err := queryRows(ctx, tx, qBattleRatingChanges, budget, userID)
		if err != nil {
			return nil, err
		}
		adjs, err := queryRows(ctx, tx, qBattleRatingAdjustments, budget, userID)
		if err != nil {
			return nil, err
		}
		rooms, err := queryRows(ctx, tx, qBattleRooms, budget, userID)
		if err != nil {
			return nil, err
		}
		subs, err := queryRows(ctx, tx, qBattleSubmissions, budget, userID)
		if err != nil {
			return nil, err
		}
		drafts, err := queryRows(ctx, tx, qBattleDrafts, budget, userID)
		if err != nil {
			return nil, err
		}
		var nameObj any
		if len(names) > 0 {
			nameObj = names[0]
		}
		var ratingObj any
		if len(ratings) > 0 {
			ratingObj = ratings[0]
		}
		return map[string]any{
			"name":               nameObj,
			"rating":             ratingObj,
			"rating_changes":     changes,
			"rating_adjustments": adjs,
			"rooms":              rooms,
			"submissions":        subs,
			"drafts":             drafts,
		}, nil
	case SectionIntegrity:
		events, err := queryRows(ctx, tx, qIntegrityEvents, budget, userID)
		if err != nil {
			return nil, err
		}
		cases, err := queryRows(ctx, tx, qIntegrityCases, budget, userID)
		if err != nil {
			return nil, err
		}
		examExits, err := queryRows(ctx, tx, qExamExits, budget, userID)
		if err != nil {
			return nil, err
		}
		examSignals, err := queryRows(ctx, tx, qExamSignals, budget, userID)
		if err != nil {
			return nil, err
		}
		examFlags, err := queryRows(ctx, tx, qExamFlags, budget, userID)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"events":       events,
			"cases":        cases,
			"exam_exits":   examExits,
			"exam_signals": examSignals,
			"exam_flags":   examFlags,
		}, nil
	default:
		return nil, fmt.Errorf("%w: %q", ErrInvalidSection, section)
	}
}
