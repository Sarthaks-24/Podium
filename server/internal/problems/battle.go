package problems

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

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
	if err := tx.QueryRowContext(ctx, "SELECT deleted FROM problems WHERE id = ?", id).Scan(&deleted); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if deleted {
		return ErrDeleted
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
