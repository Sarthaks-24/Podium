package contests

import (
	"context"
	"errors"
	"time"

	"github.com/Sarthaks-24/podium/internal/submissions"
)

// Refusals the API turns into 403 or 409 with the message as written.
var (
	ErrNotStarted = errors.New("Accept the rules on the contest page to start.")
	// ErrBeforeStart is ErrNotStarted before the contest's start time,
	// when accepting the rules is refused too.
	ErrBeforeStart = errors.New("The contest has not started yet. The contest page shows when it starts.")
	ErrContestOver = errors.New("The contest has ended.")
	// ErrBanned refuses a banned student. The reason is never shown.
	ErrBanned       = submissions.ErrBanned
	ErrPracticeWait = errors.New("Your time is up. Practice opens when every student's time is up.")
	ErrNotReady     = errors.New("This problem is being updated by the organisers. Try again in a few minutes.")
	// ErrPracticeChanged is ErrNotReady once practice is open: the problem
	// changed after the contest ended, so waiting will not help.
	ErrPracticeChanged = errors.New("This problem was changed after the contest ended, so practice for it is closed here.")
	ErrRevealEarly     = errors.New("The reveal opens when every student's time is up.")
	// ErrExtendEnded refuses "Extend for everyone" once the contest has
	// closed: adding minutes then would reopen it for every student.
	ErrExtendEnded = errors.New("The contest has ended, so it cannot be extended. Extending it now would reopen it for every student.")
)

// Final is when every student's window has closed: the close plus the
// longest personal extension (as loaded with the contest).
func (c *Contest) Final() time.Time { return c.Schedule.Close().Add(c.MaxExtension) }

// FinalAt is Final, kept for callers that pass a context.
func (s *Service) FinalAt(_ context.Context, c *Contest) (time.Time, error) { return c.Final(), nil }

// PracticeOpen reports whether a student may submit for practice now: the
// contest allows it, their own window is over, and every window is over.
// Opening it earlier would let students who finished test solutions
// against hidden tests (with full feedback) while a classmate with a later
// start or a personal extension is still competing.
func (c *Contest) PracticeOpen(st StudentState, now time.Time) bool {
	return c.PracticeAfterEnd && st.Over && st.Ban == nil && !now.Before(c.Final())
}

// StateFor is the contest's state word for one student at now: a personal
// extension keeps the contest live for them.
func (c *Contest) StateFor(st StudentState, now time.Time) string {
	sch := c.Schedule
	switch {
	case now.Before(sch.StartsAt):
		return StateUpcoming
	case !st.Over:
		if sch.Freeze > 0 && !now.Before(sch.Close().Add(-sch.Freeze)) {
			return StateFrozen
		}
		return StateLive
	case c.PracticeOpen(st, now):
		return StatePractice
	}
	return StateEnded
}

// ProblemsVisible reports whether a student may see the problems: once the
// contest has started and they accepted the rules, or once their window is
// over. A live ban hides them: the ban closes the window but is not an end.
func (c *Contest) ProblemsVisible(st StudentState, now time.Time) bool {
	if st.Ban != nil {
		return false
	}
	if st.Over {
		return !now.Before(c.Schedule.StartsAt)
	}
	return st.Accepted && st.HasClock && !now.Before(st.Window.Opens)
}

// StudentVariant is the board a student may see now: the full board
// until the freeze, the frozen board from the freeze until the contest
// and every extension have ended, then full; with HoldReveal the frozen board
// stays until an organiser reveals.
func (s *Service) StudentVariant(ctx context.Context, c *Contest, st StudentState) (string, error) {
	now := s.now()
	if c.Schedule.Freeze == 0 {
		return VariantFull, nil
	}
	held := c.HoldReveal && c.RevealedAt.IsZero()
	if now.Before(c.Schedule.Close().Add(-c.Schedule.Freeze)) {
		return VariantFull, nil
	}
	if now.Before(c.Final()) || held {
		return VariantFrozen, nil
	}
	return VariantFull, nil
}

// FrozenAt is when the frozen board stops counting submissions (zero
// without a freeze).
func (c *Contest) FrozenAt() time.Time {
	if c.Schedule.Freeze == 0 {
		return time.Time{}
	}
	return c.Schedule.Close().Add(-c.Schedule.Freeze)
}

// ViewOptions says how a student sees their own submissions in the
// contest: coarse figures always and times to 100 ms, since every contest
// counts.
func (c *Contest) ViewOptions(StudentState) submissions.ViewOptions {
	return submissions.ViewOptions{Coarse: true, RoundMS: 100, HideLocked: c.LockedCode == LockedHidden}
}

// ViewFor is ViewOptions for a contest and student by id, for the live
// event stream and the author's own reads (submissions.Service.ContestView).
// On any error it hides everything rather than show too much.
func (s *Service) ViewFor(ctx context.Context, contestID, userID int64) submissions.ViewOptions {
	c, err := s.Get(ctx, contestID)
	if err != nil {
		return submissions.ViewOptions{Coarse: true, RoundMS: 100, Hide: true}
	}
	st, err := s.State(ctx, c, userID)
	if err != nil {
		return submissions.ViewOptions{Coarse: true, RoundMS: 100, Hide: true}
	}
	return c.ViewOptions(st)
}

// MyScore is a student's own result: their total and a cell per problem,
// from all their non-practice submissions (never frozen: a student always
// knows their own results, unless exam mode hides them).
func (s *Service) MyScore(ctx context.Context, c *Contest, st StudentState, userID int64) (int, map[string]Cell, error) {
	entries, _, err := s.entries(ctx, c, userID)
	if err != nil {
		return 0, nil, err
	}
	b := s.scoringBoard(c)
	p := Participant{UserID: userID, Started: st.Window.Opens, Ends: st.Window.Ends}
	rows := Compute(b, []Participant{p}, entries, false)
	cells := map[string]Cell{}
	for _, cell := range rows[0].Cells {
		cells[cell.Label] = cell
	}
	return rows[0].Total, cells, nil
}

// MyPracticeScore is a student's best practice result per problem label,
// from their practice submissions only. It is read-only and separate from
// MyScore: practice never counts for the board or the contest score.
func (s *Service) MyPracticeScore(ctx context.Context, c *Contest, userID int64) (map[string]Cell, error) {
	entries, _, err := s.readEntries(ctx, c, practiceEntriesQuery, c.ID, userID)
	if err != nil {
		return nil, err
	}
	rows := Compute(s.scoringBoard(c), []Participant{{UserID: userID}}, entries, false)
	cells := map[string]Cell{}
	for _, cell := range rows[0].Cells {
		cells[cell.Label] = cell
	}
	return cells, nil
}
