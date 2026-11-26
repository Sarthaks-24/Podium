package contests

import (
	"context"
	"fmt"
	"slices"
)

// GradedRow is one student in a graded contest's field.
type GradedRow struct {
	UserID int64
	Total  int
	// LastImprovementS is when the student reached their total, in seconds
	// from their start; it breaks ties as on the board.
	LastImprovementS int64
}

// GradedResult is what contest points need to know about a contest.
type GradedResult struct {
	ContestID int64
	// Graded is the contest's flag. For an ungraded contest nothing else is
	// filled.
	Graded bool
	// Final is true when the contest is over for everyone and, when results
	// are held, they were revealed: the moment students can see the full
	// board.
	Final bool
	// Version is the board version the field was read from.
	Version int64
	// Field is the students who took part, in board order: at least one
	// Submit outside practice. Opening the contest, a Run or practice does
	// not count. Students excluded by an integrity decision are not in it.
	Field []GradedRow
	// Excluded are the students an integrity decision excludes, whether or
	// not they submitted.
	Excluded []int64
}

// GradedResult reads a graded contest's field from the full board with the
// Submit rule on top. Every call checks the clock and the reveal state, so a
// held contest is final only once it was revealed. The field is filled
// whenever the contest is graded; the caller decides what to do with it.
func (s *Service) GradedResult(ctx context.Context, contestID int64) (*GradedResult, error) {
	c, err := s.Get(ctx, contestID)
	if err != nil {
		return nil, err
	}
	res := &GradedResult{ContestID: c.ID, Graded: c.Graded}
	if !c.Graded {
		return res, nil
	}
	res.Final = !s.now().Before(c.Final()) && (!c.HoldReveal || !c.RevealedAt.IsZero())
	board, err := s.Board(ctx, c, VariantFull)
	if err != nil {
		return nil, fmt.Errorf("graded result of contest %d: %w", c.ID, err)
	}
	res.Version = board.Version
	took, err := s.idSet(ctx, `SELECT DISTINCT user_id FROM submissions
		WHERE contest_id = ? AND kind = 'submit' AND practice = 0`, c.ID)
	if err != nil {
		return nil, err
	}
	for _, row := range board.Rows {
		if took[row.UserID] {
			res.Field = append(res.Field, GradedRow{UserID: row.UserID, Total: row.Total, LastImprovementS: row.LastImprovementS})
		}
	}
	excluded, err := s.idSet(ctx, `SELECT i.user_id FROM integrity_cases i JOIN users u ON u.id = i.user_id
		WHERE i.contest_id = ? AND i.decision = 'excluded' AND u.role = 'student' ORDER BY i.user_id`, c.ID)
	if err != nil {
		return nil, err
	}
	for id := range excluded {
		res.Excluded = append(res.Excluded, id)
	}
	slices.Sort(res.Excluded)
	return res, nil
}

// idSet runs a query that returns user ids.
func (s *Service) idSet(ctx context.Context, q string, args ...any) (map[int64]bool, error) {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
