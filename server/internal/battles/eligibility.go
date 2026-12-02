package battles

import "context"

// Candidate is what the eligibility rule needs to know about one bank
// problem. Pinned in a contest is not part of it: that is asked through
// PinChecker, and only when everything else already passes.
type Candidate struct {
	ID int64
	// Allowed is the organiser's "Allowed in battles" flag.
	Allowed bool
	// Topics are the topic ids the organiser tagged the problem with.
	Topics []string
	// Validated: the problem's validated_hash equals its content_hash.
	Validated bool
	Deleted   bool
	Archived  bool
	// AIDraft is true when the shared problems predicate identifies this as an AI draft.
	AIDraft bool
	// Accepted is true when the current content hash has a live acceptance.
	Accepted bool
}

// PinChecker answers whether a problem is pinned in a contest that is not
// over for everyone (drafts, upcoming and running contests, and closed ones
// where a personal extension is still running). Archived contests do not
// count. wire.go adapts contests.Service.PinnedInOpenContest to it.
type PinChecker interface {
	PinnedInOpenContest(ctx context.Context, problemID int64) (bool, error)
}

// Eligible reports whether a problem may be drawn for a battle: allowed
// with at least one topic, validated, not deleted, not archived and not
// pinned in a contest that is still open for someone. An AI draft also needs
// a live acceptance for its current content hash.
func Eligible(ctx context.Context, c Candidate, pins PinChecker) (bool, error) {
	if !c.Allowed || len(c.Topics) == 0 || !c.Validated || c.Deleted || c.Archived || c.AIDraft && !c.Accepted {
		return false, nil
	}
	pinned, err := pins.PinnedInOpenContest(ctx, c.ID)
	if err != nil {
		return false, err
	}
	return !pinned, nil
}
