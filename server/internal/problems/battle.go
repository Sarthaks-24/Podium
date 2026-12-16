package problems

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// ErrAIDraftNotAccepted refuses adding an unaccepted AI draft to battles.
var ErrAIDraftNotAccepted = errors.New("AI draft has not been accepted")

// SetBattle sets the problem's "Allowed in battles" flag and topic ids. It
// writes those two columns only: the content hash, the revisions, the
// validation and updated_at stay as they are, because neither value changes
// what a student is judged on. The caller has already checked the topic ids
// against the battle topic list and refused allowed with no topic; this
// package does not know the list. A deleted problem is refused (ErrDeleted).
func (s *Service) SetBattle(ctx context.Context, id int64, allowed bool, topics []string) error {
	topics = slices.Clone(topics)
	if topics == nil {
		topics = []string{}
	}
	b, err := json.Marshal(topics)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var deleted bool
	var tags, origin, contentHash string
	var solutionByPerson bool
	if err := tx.QueryRowContext(ctx, `SELECT deleted, tags, origin, solution_by_person, content_hash FROM problems WHERE id = ?`, id).
		Scan(&deleted, &tags, &origin, &solutionByPerson, &contentHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if deleted {
		return ErrDeleted
	}
	if allowed {
		aiDraft, err := IsAIDraft(tags, origin, solutionByPerson)
		if err != nil {
			return err
		}
		if origin == OriginAI || aiDraft {
			accepted, err := Accepted(ctx, tx, id, contentHash)
			if err != nil {
				return err
			}
			if !accepted {
				return ErrAIDraftNotAccepted
			}
		}
	}
	flag := 0
	if allowed {
		flag = 1
	}
	if _, err := tx.ExecContext(ctx, "UPDATE problems SET battle_allowed = ?, battle_topics = ? WHERE id = ?", flag, string(b), id); err != nil {
		return err
	}
	return tx.Commit()
}
