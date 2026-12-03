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

const (
	FormatJSON = "json"
	FormatZip  = "zip"
)

const (
	SectionProfile     = "profile"
	SectionContests    = "contests"
	SectionBans        = "bans"
	SectionDrafts      = "drafts"
	SectionQuestions   = "questions"
	SectionSubmissions = "submissions"
	SectionBattles     = "battles"
	SectionIntegrity   = "integrity"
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

var (
	ErrBusy           = errors.New("another export is already running")
	ErrTooLarge       = errors.New("export exceeds the 50 MB size limit")
	ErrNotFound       = errors.New("account not found")
	ErrInvalidSection = errors.New("unknown export section")
	ErrInvalidFormat  = errors.New("unknown export format")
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

func queryRows(ctx context.Context, tx *sql.Tx, spec querySpec, args ...any) ([]map[string]any, error) {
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
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				row[c] = string(b)
			} else {
				row[c] = vals[i]
			}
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

	accounts, err := queryRows(ctx, tx, qProfileAccount, userID)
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
		val, err := s.buildSection(ctx, tx, userID, sec, accounts[0])
		if err != nil {
			return nil, "", err
		}
		doc.Sections[sec] = val
	}

	name := fmt.Sprintf("podium-data-%d-%s.%s", userID, now.Format("2006-01-02"), format)
	switch format {
	case FormatJSON:
		b, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return nil, "", err
		}
		b = append(b, '\n')
		if len(b) > s.limit() {
			return nil, "", ErrTooLarge
		}
		return b, name, nil
	case FormatZip:
		return nil, "", errors.New("zip format not implemented yet")
	default:
		return nil, "", ErrInvalidFormat
	}
}

func (s *Service) buildSection(ctx context.Context, tx *sql.Tx, userID int64, section string, account map[string]any) (any, error) {
	switch section {
	case SectionProfile:
		sessions, err := queryRows(ctx, tx, qProfileSessions, userID)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"account":  account,
			"sessions": sessions,
		}, nil
	case SectionContests:
		starts, err := queryRows(ctx, tx, qContestStarts, userID)
		if err != nil {
			return nil, err
		}
		exts, err := queryRows(ctx, tx, qContestExtensions, userID)
		if err != nil {
			return nil, err
		}
		results, err := queryRows(ctx, tx, qContestResults, userID)
		if err != nil {
			return nil, err
		}
		awards, err := queryRows(ctx, tx, qContestPointsAwards, userID)
		if err != nil {
			return nil, err
		}
		adjs, err := queryRows(ctx, tx, qContestPointsAdjustments, userID)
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
		return queryRows(ctx, tx, qBans, userID)
	case SectionDrafts:
		return queryRows(ctx, tx, qDrafts, userID)
	case SectionQuestions:
		return queryRows(ctx, tx, qQuestions, userID)
	default:
		return nil, fmt.Errorf("%w: %q", ErrInvalidSection, section)
	}
}
