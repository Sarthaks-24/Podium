package points

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/contests"
)

// Source is what the sweep asks of the contests package.
type Source interface {
	// GradedResult reads one contest's field and finality.
	GradedResult(ctx context.Context, contestID int64) (*contests.GradedResult, error)
	// Version is the contest board's current version: a cheap way to tell
	// whether anything changed since the last read.
	Version(contestID int64) int64
}

// DefaultBudget is how long one sweep run may keep computing contests when
// no contest is in progress.
const DefaultBudget = 20 * time.Second

// Service is the points package's entry point. One value runs the sweep
// (its memory of what it has seen lives in it); any number of others may
// read.
type Service struct {
	DB       *sql.DB
	Contests Source
	Log      *slog.Logger
	// Now is the clock; tests replace it.
	Now func() time.Time
	// Budget is how long one run may compute (DefaultBudget when zero).
	Budget time.Duration

	mu       sync.Mutex
	seen     map[int64]seenKey // per contest, empty at boot
	computed int
}

// seenKey is what the sweep saw the last time it computed a contest.
type seenKey struct {
	version int64
	final   bool
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) logger() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// Computed is how many contests the sweep has computed since this value was
// made (tests count them).
func (s *Service) Computed() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.computed
}

// Setting keys owned by this package.
const (
	onKey          = "points_on"
	leaderboardKey = "points_leaderboard_shown"
)

// Site audit actions written here. Details hold fixed fields only.
const (
	AuditAdjusted    = "points_adjusted"
	AuditSwitched    = "points_switched"
	AuditLeaderboard = "points_leaderboard"
)

// On reports whether contest points are switched on. They are on until the
// setting is "0".
func (s *Service) On(ctx context.Context) (bool, error) {
	return flagIn(ctx, s.DB, onKey, true)
}

// LeaderboardShown reports whether students may see the points leaderboard.
// It is hidden until the setting is "1".
func (s *Service) LeaderboardShown(ctx context.Context) (bool, error) {
	return flagIn(ctx, s.DB, leaderboardKey, false)
}

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func flagIn(ctx context.Context, q rowQuerier, key string, def bool) (bool, error) {
	var v string
	err := q.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return def, nil
	}
	return v == "1", err
}

// SetOn switches contest points on or off and records the change in the site
// audit (the actor is the one WithActor put on ctx). Setting it to what it
// already is changes nothing and writes no audit row. Switching off stops the
// sweep and keeps every stored award.
func (s *Service) SetOn(ctx context.Context, on bool) error {
	return s.setFlag(ctx, onKey, true, on, AuditSwitched)
}

// SetLeaderboardShown shows or hides the leaderboard from students.
func (s *Service) SetLeaderboardShown(ctx context.Context, shown bool) error {
	return s.setFlag(ctx, leaderboardKey, false, shown, AuditLeaderboard)
}

func (s *Service) setFlag(ctx context.Context, key string, def, value bool, action string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	was, err := flagIn(ctx, tx, key, def)
	if err != nil || was == value {
		return err
	}
	v := "0"
	if value {
		v = "1"
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, key, v, s.now().UnixMilli()); err != nil {
		return err
	}
	if err := auth.RecordSite(ctx, tx, s.now(), action, "", map[string]any{"on": value}); err != nil {
		return err
	}
	return tx.Commit()
}

// Errors of an owner edit; each reads as a sentence.
var (
	// ErrNegativeTotal refuses a total below 0.
	ErrNegativeTotal = errors.New("A total can't be below 0.")
	// ErrReasonNeeded refuses an edit with no reason.
	ErrReasonNeeded = errors.New("Write the reason for the change.")
	// ErrReasonTooLong refuses a reason over 500 characters.
	ErrReasonTooLong = errors.New("Keep the reason under 500 characters.")
	// ErrNotStudent refuses an edit of someone who is not a student.
	ErrNotStudent = errors.New("Only a student has contest points.")
)

// rawSum is a student's awards not removed plus every adjustment, which may
// be below 0 (the total shown never is).
func rawSum(ctx context.Context, q rowQuerier, user int64) (int, error) {
	var sum int
	err := q.QueryRowContext(ctx, `SELECT
		coalesce((SELECT sum(points) FROM contest_points_awards WHERE user_id = ? AND removed_at IS NULL), 0)
		+ coalesce((SELECT sum(delta) FROM contest_points_adjustments WHERE user_id = ?), 0)`, user, user).Scan(&sum)
	return sum, err
}

// Total is a student's contest points: awards not removed plus adjustments,
// shown as at least 0.
func (s *Service) Total(ctx context.Context, user int64) (int, error) {
	sum, err := rawSum(ctx, s.DB, user)
	return max(sum, 0), err
}

// Change is the result of an owner edit.
type Change struct {
	Before, After int
}

// SetTotal sets a student's total to a new value of 0 or more. It is stored
// as the adjustment that moves the current sum to the new total, with the
// reason and the person who made it, and a site audit row (the actor is the
// one WithActor put on ctx). The audit row carries the old and new totals,
// never the reason's text.
func (s *Service) SetTotal(ctx context.Context, user int64, total int, reason string) (Change, error) {
	reason = strings.TrimSpace(reason)
	switch {
	case total < 0:
		return Change{}, ErrNegativeTotal
	case reason == "":
		return Change{}, ErrReasonNeeded
	case len([]rune(reason)) > 500:
		return Change{}, ErrReasonTooLong
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Change{}, err
	}
	defer tx.Rollback()
	var email, role string
	err = tx.QueryRowContext(ctx, `SELECT email, role FROM users WHERE id = ?`, user).Scan(&email, &role)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && role != string(auth.Student)) {
		return Change{}, ErrNotStudent
	}
	if err != nil {
		return Change{}, err
	}
	sum, err := rawSum(ctx, tx, user)
	if err != nil {
		return Change{}, err
	}
	ch := Change{Before: max(sum, 0), After: total}
	if total == sum {
		return ch, nil
	}
	var by any
	if a, ok := auth.ActorFrom(ctx); ok {
		by = a.ID
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO contest_points_adjustments (user_id, delta, reason, by_user, at) VALUES (?, ?, ?, ?, ?)`,
		user, total-sum, reason, by, s.now().UnixMilli()); err != nil {
		return Change{}, err
	}
	if err := auth.RecordSite(ctx, tx, s.now(), AuditAdjusted, email, map[string]any{"user_id": user, "from": ch.Before, "to": total}); err != nil {
		return Change{}, err
	}
	return ch, tx.Commit()
}
