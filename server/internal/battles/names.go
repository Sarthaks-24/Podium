package battles

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/Sarthaks-24/podium/internal/auth"
)

// Name errors. The messages are shown to the student as they are.
var (
	// ErrNameInvalid is a name of the wrong length or with other characters.
	ErrNameInvalid = errors.New("Use 3 to 20 letters, digits, spaces, _ or -.")
	// ErrNameTaken is a name another player already has.
	ErrNameTaken = errors.New("That name is taken. Try another.")
	// ErrNameNotAllowed is another account's real name or a blocked word.
	ErrNameNotAllowed = errors.New("That name is not allowed. Try another.")
	// ErrNoStudent is a user id that names no account.
	ErrNoStudent = errors.New("There is no such account.")
)

const (
	nameMin     = 3
	nameMax     = 20
	fallbackNam = "Player"
)

var nameChars = regexp.MustCompile(`^[A-Za-z0-9 _-]+$`)

// CleanName trims a chosen name, squeezes runs of white space to one space
// and checks the length and characters.
func CleanName(raw string) (string, error) {
	s := strings.Join(strings.Fields(raw), " ")
	if len(s) < nameMin || len(s) > nameMax || !nameChars.MatchString(s) {
		return "", ErrNameInvalid
	}
	return s, nil
}

// squeeze folds a name for comparison: lower case, single spaces.
func squeeze(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// defaultBase is the first word of the account name cut down to allowed
// characters, or "Player" when fewer than 3 are left or the word is blocked.
func defaultBase(real string) string {
	var first string
	if f := strings.Fields(real); len(f) > 0 {
		first = f[0]
	}
	var b strings.Builder
	for _, r := range first {
		if r < 128 && (r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			b.WriteRune(r)
		}
	}
	s := b.String()
	if len(s) > nameMax {
		s = s[:nameMax]
	}
	if len(s) < nameMin || containsBlocked(blockedWords, s) {
		return fallbackNam
	}
	return s
}

// withNumber adds n to base, cutting base so the result stays within 20
// characters.
func withNumber(base string, n int) string {
	suffix := strconv.Itoa(n)
	if len(base)+len(suffix) > nameMax {
		base = base[:nameMax-len(suffix)]
	}
	return base + suffix
}

// ensureName returns the student's battle name, creating the default one
// when there is none. It runs inside tx, so two students asking at once
// cannot take the same name: the loser of the unique index tries the next
// number.
func (s *Service) ensureName(ctx context.Context, tx *sql.Tx, userID int64) (string, error) {
	var name string
	err := tx.QueryRowContext(ctx, "SELECT name FROM battle_names WHERE user_id = ?", userID).Scan(&name)
	if err == nil {
		return name, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	var real string
	err = tx.QueryRowContext(ctx, "SELECT name FROM users WHERE id = ?", userID).Scan(&real)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoStudent
	}
	if err != nil {
		return "", err
	}
	base := defaultBase(real)
	for n := 1; n < 10000; n++ {
		cand := base
		if n > 1 {
			cand = withNumber(base, n)
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO battle_names (user_id, name, name_key, updated_at) VALUES (?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, userID, cand, strings.ToLower(cand), s.now().UnixMilli())
		if err != nil {
			return "", err
		}
		if k, _ := res.RowsAffected(); k == 1 {
			return cand, nil
		}
		// Nothing inserted: the name is taken, or this student's own row
		// appeared in the meantime.
		if err := tx.QueryRowContext(ctx, "SELECT name FROM battle_names WHERE user_id = ?", userID).Scan(&name); err == nil {
			return name, nil
		}
	}
	return "", errors.New("no free default battle name")
}

// Name returns a student's battle name, making the default one the first
// time it is needed.
func (s *Service) Name(ctx context.Context, userID int64) (string, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	name, err := s.ensureName(ctx, tx, userID)
	if err != nil {
		return "", err
	}
	return name, tx.Commit()
}

// SetName saves a chosen battle name after the rules: valid characters and
// length, not another account's real name (staff included), no blocked
// word, and unique ignoring case. A student's own real name is allowed.
func (s *Service) SetName(ctx context.Context, userID int64, raw string) (string, error) {
	name, err := CleanName(raw)
	if err != nil {
		return "", err
	}
	if containsBlocked(blockedWords, name) {
		return "", ErrNameNotAllowed
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM users WHERE id = ?", userID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNoStudent
		}
		return "", err
	}
	want := squeeze(name)
	rows, err := tx.QueryContext(ctx, "SELECT name FROM users WHERE id <> ?", userID)
	if err != nil {
		return "", err
	}
	for rows.Next() {
		var real string
		if err := rows.Scan(&real); err != nil {
			rows.Close()
			return "", err
		}
		if squeeze(real) == want {
			rows.Close()
			return "", ErrNameNotAllowed
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	var other int64
	err = tx.QueryRowContext(ctx, "SELECT user_id FROM battle_names WHERE name_key = ? AND user_id <> ?", want, userID).Scan(&other)
	if err == nil {
		return "", ErrNameTaken
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO battle_names (user_id, name, name_key, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET name = excluded.name, name_key = excluded.name_key, updated_at = excluded.updated_at`,
		userID, name, want, s.now().UnixMilli()); err != nil {
		if strings.Contains(err.Error(), "name_key") {
			return "", ErrNameTaken
		}
		return "", err
	}
	return name, tx.Commit()
}

// ResetName gives a student the default battle name again and records it
// in the site audit.
func (s *Service) ResetName(ctx context.Context, userID int64) (string, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var email string
	if err := tx.QueryRowContext(ctx, "SELECT email FROM users WHERE id = ?", userID).Scan(&email); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNoStudent
		}
		return "", err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM battle_names WHERE user_id = ?", userID); err != nil {
		return "", err
	}
	name, err := s.ensureName(ctx, tx, userID)
	if err != nil {
		return "", err
	}
	if err := auth.RecordSite(ctx, tx, s.now(), AuditNameReset, email, map[string]any{"user_id": userID}); err != nil {
		return "", err
	}
	return name, tx.Commit()
}

// Forget deletes the battle name and battle drafts of a forgotten account,
// inside the forget transaction (auth.Service.OnForget). Results and ratings
// stay; they show the account's "Removed user" placeholder.
func (s *Service) Forget(ctx context.Context, tx *sql.Tx, userID int64) ([]auth.ForgetCount, error) {
	var counts []auth.ForgetCount
	for _, st := range []struct{ what, q string }{
		{"battle names", "DELETE FROM battle_names WHERE user_id = ?"},
		{"battle drafts", "DELETE FROM battle_drafts WHERE user_id = ?"},
	} {
		res, err := tx.ExecContext(ctx, st.q, userID)
		if err != nil {
			return nil, err
		}
		n, _ := res.RowsAffected()
		counts = append(counts, auth.ForgetCount{What: st.what, N: n})
	}
	return counts, nil
}
