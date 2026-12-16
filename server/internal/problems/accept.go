package problems

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Sarthaks-24/podium/internal/auth"
)

const minAcceptanceReason = 10

// ValidateAcceptanceReason checks the shared acceptance reason length rules.
func ValidateAcceptanceReason(reason string) error {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < minAcceptanceReason || n > MaxReason {
		return FieldErrors{"reason": "Use a reason between 10 and 500 characters."}
	}
	return nil
}

// Queryer reads a single row from a database or transaction.
type Queryer interface {
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

// Refusal explains why a problem could not be accepted.
type Refusal struct {
	ID   int64  `json:"id"`
	Code string `json:"code"`
}

// AcceptanceView describes an acceptance for staff.
type AcceptanceView struct {
	ByEmail     string
	At          int64
	Reason      string
	ContentHash string
	Live        bool
}

// ErrNotAccepted is returned when no live acceptance can be withdrawn.
var ErrNotAccepted = errors.New("problem is not accepted")

// IsAIDraft is the one test for an AI draft defined by V225-21.
// It ignores case and surrounding spaces in the tag, and returns an error for invalid tag JSON so callers can fail closed.
func IsAIDraft(tagsJSON, origin string, solutionByPerson bool) (bool, error) {
	var tags []string
	if err := json.Unmarshal([]byte(tagsJSON), &tags); err != nil {
		return false, err
	}
	for _, tag := range tags {
		if isAIDraftTag(tag) {
			return true, nil
		}
	}
	return origin == "ai" && !solutionByPerson, nil
}

// Accepted reports whether the problem has a live acceptance for the supplied content hash.
func Accepted(ctx context.Context, q Queryer, problemID int64, contentHash string) (bool, error) {
	var accepted bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM problem_acceptances WHERE problem_id = ? AND content_hash = ? AND withdrawn_at IS NULL
	)`, problemID, contentHash).Scan(&accepted)
	return accepted, err
}

// Accept records acceptance only for validated AI drafts at their current hash.
func (s *Service) Accept(ctx context.Context, ids []int64, reason string, by int64) ([]int64, []Refusal, error) {
	reason = strings.TrimSpace(reason)
	if err := ValidateAcceptanceReason(reason); err != nil {
		return nil, nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	var accepted []int64
	var refused []Refusal
	for _, id := range ids {
		var slug, tags, origin, hash string
		var validated sql.NullString
		var solutionByPerson, deleted int
		err := tx.QueryRowContext(ctx, `SELECT slug, tags, origin, content_hash, validated_hash,
			solution_by_person, deleted FROM problems WHERE id = ?`, id).Scan(&slug, &tags, &origin, &hash, &validated, &solutionByPerson, &deleted)
		if errors.Is(err, sql.ErrNoRows) {
			refused = append(refused, Refusal{id, "not_found"})
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if deleted != 0 {
			refused = append(refused, Refusal{id, "deleted"})
			continue
		}
		open, err := OpenProof(ctx, tx, id)
		if err != nil {
			return nil, nil, err
		}
		if open {
			refused = append(refused, Refusal{id, "being_checked"})
			continue
		}
		if !validated.Valid || validated.String != hash {
			refused = append(refused, Refusal{id, "not_validated"})
			continue
		}
		isDraft, err := IsAIDraft(tags, origin, solutionByPerson != 0)
		if err != nil {
			return nil, nil, err
		}
		if !isDraft && origin != OriginAI {
			refused = append(refused, Refusal{id, "not_ai"})
			continue
		}
		live, err := Accepted(ctx, tx, id, hash)
		if err != nil {
			return nil, nil, err
		}
		if live {
			refused = append(refused, Refusal{id, "already_accepted"})
			continue
		}
		var byUser any
		if by > 0 {
			byUser = by
		}
		at := s.now().UnixMilli()
		var oldHash string
		err = tx.QueryRowContext(ctx, `SELECT content_hash FROM problem_acceptances WHERE problem_id = ? AND withdrawn_at IS NULL`, id).Scan(&oldHash)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, nil, err
		}
		if err == nil && oldHash != hash {
			if _, err := tx.ExecContext(ctx, `UPDATE problem_acceptances SET withdrawn_at = ?, withdrawn_by = ?, withdraw_reason = 'content changed' WHERE problem_id = ? AND withdrawn_at IS NULL`, at, byUser, id); err != nil {
				return nil, nil, err
			}
			if err := auth.RecordSite(ctx, tx, time.UnixMilli(at), auth.AuditProblemAcceptanceWithdrawn, "", map[string]any{"problem_id": id, "slug": slug, "content_hash": oldHash, "reason": "content changed"}); err != nil {
				return nil, nil, err
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO problem_acceptances (problem_id, content_hash, reason, by_user, at) VALUES (?, ?, ?, ?, ?)`, id, hash, reason, byUser, at); err != nil {
			return nil, nil, err
		}
		if err := auth.RecordSite(ctx, tx, time.UnixMilli(at), auth.AuditProblemAccepted, "", map[string]any{"problem_id": id, "slug": slug, "content_hash": hash, "reason": reason}); err != nil {
			return nil, nil, err
		}
		accepted = append(accepted, id)
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return accepted, refused, nil
}

// Withdraw ends the live acceptance for a problem using the supplied reason.
func (s *Service) Withdraw(ctx context.Context, id int64, reason string, by int64) error {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < minAcceptanceReason || n > MaxReason {
		return FieldErrors{"reason": "Use a reason between 10 and 500 characters."}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var slug, hash string
	err = tx.QueryRowContext(ctx, `SELECT p.slug, a.content_hash FROM problem_acceptances a JOIN problems p ON p.id=a.problem_id WHERE a.problem_id=? AND a.withdrawn_at IS NULL`, id).Scan(&slug, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotAccepted
	}
	if err != nil {
		return err
	}
	var user any
	if by > 0 {
		user = by
	}
	at := s.now().UnixMilli()
	result, err := tx.ExecContext(ctx, `UPDATE problem_acceptances SET withdrawn_at=?, withdrawn_by=?, withdraw_reason=? WHERE problem_id=? AND withdrawn_at IS NULL`, at, user, reason, id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotAccepted
	}
	if err := auth.RecordSite(ctx, tx, time.UnixMilli(at), auth.AuditProblemAcceptanceWithdrawn, "", map[string]any{"problem_id": id, "slug": slug, "content_hash": hash, "reason": reason}); err != nil {
		return err
	}
	return tx.Commit()
}

// Acceptance returns the latest acceptance for a problem and whether it applies to the current content.
func (s *Service) Acceptance(ctx context.Context, id int64) (*AcceptanceView, error) {
	v := new(AcceptanceView)
	var hash, current sql.NullString
	var withdrawn sql.NullInt64
	var at sql.NullInt64
	var reason sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT coalesce(u.email,''), a.at, a.reason, a.content_hash, a.withdrawn_at, p.content_hash
		FROM problems p LEFT JOIN problem_acceptances a ON a.problem_id=p.id
		LEFT JOIN users u ON u.id=a.by_user WHERE p.id=? ORDER BY a.id DESC LIMIT 1`, id).
		Scan(&v.ByEmail, &at, &reason, &hash, &withdrawn, &current)
	if err != nil {
		return nil, err
	}
	if at.Valid {
		v.At = at.Int64
	}
	v.Reason = reason.String
	v.ContentHash = hash.String
	v.Live = hash.Valid && current.Valid && !withdrawn.Valid && hash.String == current.String
	return v, nil
}
