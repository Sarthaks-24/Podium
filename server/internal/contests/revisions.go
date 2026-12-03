package contests

// Pins by revision. A contest pins a problem revision per
// label; the workspace serves that revision's title, statement and
// samples. "Update students now" moves a pin to the problem's newest
// validated revision, writes an audit row, and offers the organiser an
// announcement to post (the DOMjudge way: edit, validate, update,
// announce, rejudge).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/Sarthaks-24/podium/internal/problems"
)

// ErrRevisionNotReady refuses a revision that is not the validated
// content of its problem now.
var ErrRevisionNotReady = errors.New("revision not validated")

// ErrSamePin refuses pinning the revision already pinned.
var ErrSamePin = errors.New("revision already pinned")

// ErrPinMoved refuses an update when another one moved the same label's
// pin after this one read it: the "from" side of the record would be
// wrong.
var ErrPinMoved = errors.New("the pin changed since it was read")

// ErrProblemsChanged refuses a save of a contest's problems made from a list
// that no longer matches the contest: problems were added after it was
// loaded (409 problems_changed).
var ErrProblemsChanged = errors.New("Problems were added to this contest after you opened it. Reload to see them, then make your change again.")

// EventStatement tells a contest's members that a label now pins another
// revision.
const EventStatement = "statement"

// AuditRevision is the audit action of "Update students now".
const AuditRevision = "revision"

// AuditEndedRepin is the audit action of "Update students now" confirmed on
// a contest whose windows are over and whose points it changed. It takes
// the place of the revision row, so one update is one row.
const AuditEndedRepin = "ended_repin"

// PointsChange is one problem whose pinned points an update would change.
type PointsChange struct {
	Label string `json:"label"`
	From  []int  `json:"from"`
	To    []int  `json:"to"`
}

// EndedScoresChange refuses "Update students now" on a contest whose windows
// are over when it would change the pinned points: that rewrites final
// scores, so the caller must repeat the request with confirmation.
type EndedScoresChange struct {
	Problems []PointsChange
	// Students is how many students' totals the new points would change.
	Students int
}

func (e *EndedScoresChange) Error() string {
	return fmt.Sprintf("the update would change the final scores of %d students", e.Students)
}

// PinUpdate is what "Update students now" changed.
type PinUpdate struct {
	Label            string
	From, To         *problems.Revision
	StatementChanged bool
	JudgingChanged   bool
	// StartersChanged: the starter code students open with changed (v4 E5).
	StartersChanged           bool
	PointsChanged             bool
	At                        time.Time
	AnnouncementMD            string
	ProblemID, FromRevisionID int64
}

// UpdatePin moves a label of the contest to another revision of its
// problem, for by: the revision must be the validated content of the
// problem now (its content hash equals the problem's, and a passing
// validation covers it). The pin and the subtask points
// change in one transaction with an audit row.
// Students get a statement event. Once every window is over, an update that
// changes the pinned points is refused with *EndedScoresChange unless
// confirmEnded is set, and is then recorded as AuditEndedRepin.
func (s *Service) UpdatePin(ctx context.Context, contestID int64, label string, revisionID int64, by Actor, confirmEnded bool) (*PinUpdate, error) {
	c, err := s.Get(ctx, contestID)
	if err != nil {
		return nil, err
	}
	var cp *ContestProblem
	for i := range c.Problems {
		if c.Problems[i].Label == label {
			cp = &c.Problems[i]
		}
	}
	if cp == nil {
		return nil, ErrNotFound
	}
	if cp.Deleted {
		return nil, problems.ErrDeleted
	}
	to, err := s.Problems.RevisionByID(ctx, revisionID)
	if errors.Is(err, problems.ErrNotFound) || (err == nil && to.ProblemID != cp.ProblemID) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if to.ID == cp.RevisionID {
		return nil, ErrSamePin
	}
	var from *problems.Revision
	if cp.RevisionID > 0 {
		if from, err = s.Problems.RevisionByID(ctx, cp.RevisionID); err != nil {
			return nil, err
		}
	}
	// One clock read decides both the guard and the audit action, so a
	// contest that closes mid-request is never recorded as an unconfirmed ended_repin.
	ended := !s.now().Before(c.Final())
	if ended && !confirmEnded {
		if err := s.endedScoresChange(ctx, c, *cp, to); err != nil {
			return nil, err
		}
	}
	return s.applyPin(ctx, c, *cp, label, from, to, by, ended)
}

// endedScoresChange is nil when moving cp to revision to leaves the pinned
// points alone, and otherwise says which problem changes and how many
// students' totals move, scoring the contest's own submissions under the old
// and the new points.
func (s *Service) endedScoresChange(ctx context.Context, c *Contest, cp ContestProblem, to *problems.Revision) error {
	points := make([]int, 0, len(to.Subtasks))
	for _, st := range to.Subtasks {
		points = append(points, st.Points)
	}
	if slices.Equal(points, cp.Points) {
		return nil
	}
	people, err := s.participants(ctx, c)
	if err != nil {
		return err
	}
	entries, _, err := s.entries(ctx, c, 0)
	if err != nil {
		return err
	}
	board := s.scoringBoard(c)
	moved := board
	moved.Problems = slices.Clone(board.Problems)
	for i := range moved.Problems {
		if moved.Problems[i].Label == cp.Label {
			moved.Problems[i].Points = points
		}
	}
	was := map[int64]int{}
	for _, row := range Compute(board, people, entries, false) {
		was[row.UserID] = row.Total
	}
	students := 0
	for _, row := range Compute(moved, people, entries, false) {
		if was[row.UserID] != row.Total {
			students++
		}
	}
	return &EndedScoresChange{Problems: []PointsChange{{Label: cp.Label, From: cp.Points, To: points}}, Students: students}
}

// applyPin writes the update UpdatePin read and checked, in one
// transaction that first re-reads the label's pin: one moved since cp was
// read is ErrPinMoved, so two organisers never both update from the same
// revision.
func (s *Service) applyPin(ctx context.Context, c *Contest, cp ContestProblem, label string, from, to *problems.Revision, by Actor, ended bool) (*PinUpdate, error) {
	contestID := c.ID
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var current sql.NullInt64
	if err := tx.QueryRowContext(ctx, "SELECT revision_id FROM contest_problems WHERE contest_id = ? AND label = ?",
		contestID, label).Scan(&current); err != nil {
		return nil, err
	}
	if current.Int64 != cp.RevisionID {
		return nil, ErrPinMoved
	}
	var hash, tags, origin string
	var validated sql.NullString
	var solutionByPerson int
	if err := tx.QueryRowContext(ctx, "SELECT content_hash, validated_hash, tags, origin, solution_by_person FROM problems WHERE id = ?", cp.ProblemID).
		Scan(&hash, &validated, &tags, &origin, &solutionByPerson); err != nil {
		return nil, err
	}
	if err := refuseChecking(ctx, tx, cp.ProblemID, label); err != nil {
		return nil, err
	}
	aiDraft, accepted, err := acceptedAIDraft(ctx, tx, cp.ProblemID, hash, tags, origin, solutionByPerson != 0)
	if err != nil {
		return nil, err
	}
	if aiDraft && !accepted {
		if err := refuseAIDraft(tags, cp.ProblemID, label); err != nil {
			return nil, err
		}
		return nil, refusalError(RefuseAIDraft, label)
	}
	if to.Reconstructed || to.ContentHash != hash || validated.String != hash {
		return nil, fmt.Errorf("%w: revision %d", ErrRevisionNotReady, to.Rev)
	}
	points := make([]int, 0, len(to.Subtasks))
	for _, st := range to.Subtasks {
		points = append(points, st.Points)
	}
	pointsJSON, _ := json.Marshal(points)
	now := s.now()
	if _, err := tx.ExecContext(ctx, `UPDATE contest_problems SET revision_id = ?, points = ? WHERE contest_id = ? AND label = ?`,
		to.ID, string(pointsJSON), contestID, label); err != nil {
		return nil, err
	}
	u := &PinUpdate{Label: label, From: from, To: to, At: now, ProblemID: cp.ProblemID, FromRevisionID: cp.RevisionID,
		PointsChanged: !slices.Equal(points, cp.Points)}
	if from != nil {
		u.StatementChanged = problems.StatementChanged(from, to)
		u.JudgingChanged = from.ContentHash != to.ContentHash
		u.StartersChanged = !maps.Equal(from.Starters, to.Starters)
	} else {
		u.StatementChanged, u.JudgingChanged = true, true
	}
	details := map[string]any{"label": label, "problem_id": cp.ProblemID, "from_revision_id": nil, "from_rev": nil,
		"to_revision_id": to.ID, "to_rev": to.Rev, "statement_changed": u.StatementChanged, "judging_changed": u.JudgingChanged}
	if from != nil {
		details["from_revision_id"], details["from_rev"] = from.ID, from.Rev
	}
	action := AuditRevision
	if u.PointsChanged && ended {
		action = AuditEndedRepin
		details["points_from"], details["points_to"] = cp.Points, points
	}
	if err := s.recordTx(ctx, tx, contestID, by, action, details); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	u.AnnouncementMD = announcementFor(label, u)
	if u.PointsChanged || u.JudgingChanged {
		s.changed(contestID)
	}
	if c.Published {
		s.publish(ctx, c, false, EventStatement, map[string]any{"contest": c.Slug, "contest_id": c.ID, "label": label,
			"revision_id": to.ID, "statement_changed": u.StatementChanged, "pinned_at": now.UnixMilli()})
	}
	return u, nil
}

// announcementFor is the prefilled announcement the console offers after
// a pin update. It is never posted by itself.
func announcementFor(label string, u *PinUpdate) string {
	if u.JudgingChanged {
		return fmt.Sprintf("Problem %s was updated: its tests or limits changed, so submissions on it will be judged again. Your score on it may change once judging finishes.", label)
	}
	if u.StartersChanged && !u.StatementChanged {
		return fmt.Sprintf("Problem %s now opens with new starter code. If you have not written any code for it yet, open it again to get the new starter.", label)
	}
	return fmt.Sprintf("The statement of problem %s was updated. Open the problem again to read the new version.", label)
}
