package points

import (
	"slices"

	"github.com/Sarthaks-24/podium/internal/contests"
)

// AwardRow is the points one student earns from one contest's field.
type AwardRow struct {
	// ContestID is left zero by Award; the sweep sets it.
	ContestID int64
	UserID    int64
	// Place is 1 plus the number of students strictly ahead.
	Place int
	// Field is the number of students in the field.
	Field  int
	Points int
}

// Award gives every student of a field their points. The place is 1 plus the
// students strictly ahead (a higher total, or the same total reached
// sooner); equal students share a place. For a field of N, a total of 0 earns
// 10 and any other total earns 10 + round(90 x (N - p) / (N - 1)) with the
// half rounded up, or 100 when N is 1. The result does not depend on the
// order of the field.
func Award(field []contests.GradedRow) []AwardRow {
	n := len(field)
	sorted := slices.Clone(field)
	slices.SortStableFunc(sorted, func(a, b contests.GradedRow) int {
		switch {
		case a.Total != b.Total:
			return b.Total - a.Total
		case a.LastImprovementS < b.LastImprovementS:
			return -1
		case a.LastImprovementS > b.LastImprovementS:
			return 1
		}
		return 0
	})
	out := make([]AwardRow, n)
	place := 1
	for i, row := range sorted {
		if i > 0 && (row.Total != sorted[i-1].Total || row.LastImprovementS != sorted[i-1].LastImprovementS) {
			place = i + 1
		}
		out[i] = AwardRow{UserID: row.UserID, Place: place, Field: n, Points: pointsFor(row.Total, place, n)}
	}
	return out
}

// pointsFor is the formula of Award for one student.
func pointsFor(total, place, n int) int {
	switch {
	case total <= 0:
		return 10
	case n <= 1:
		return 100
	}
	num, den := 90*(n-place), n-1
	return 10 + (2*num+den)/(2*den)
}
