package contests

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// PinnedInOpenContest is the question battles ask before a problem may be
// used: is it pinned in a contest that is not over for everyone? The cases
// are the ones the battle eligibility rule names.
func TestPinnedInOpenContest(t *testing.T) {
	cases := []struct {
		name     string
		now      time.Time
		extend   int // personal extension in minutes, 0 for none
		archived bool
		want     bool
	}{
		{"upcoming", at(-60), 0, false, true},
		{"running", at(60), 0, false, true},
		{"closed with a personal extension still running", at(130), 30, false, true},
		{"closed for everyone", at(130), 0, false, false},
		{"closed once the personal extension is over", at(160), 30, false, false},
		{"archived and already over", at(130), 0, true, false},
		{"archived but still running does not pin", at(60), 0, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newSvc(t)
			ctx := context.Background()
			c := r.contest(t, nil)
			bankProblem(t, r, 1)
			if _, err := r.svc.SetProblems(ctx, c.ID, []ProblemChoice{{ProblemID: 1, Label: "A"}}, owner, nil); err != nil {
				t.Fatal(err)
			}
			if tc.extend > 0 {
				execNoFK(t, r, fmt.Sprintf("INSERT INTO contest_extensions (contest_id, user_id, minutes) VALUES (%d, 2, %d)", c.ID, tc.extend))
			}
			if tc.archived {
				execNoFK(t, r, fmt.Sprintf("UPDATE contests SET archived = 1 WHERE id = %d", c.ID))
			}
			*r.now = tc.now
			got, err := r.svc.PinnedInOpenContest(ctx, 1, 0)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("PinnedInOpenContest = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPinnedInOpenContestIgnoresUnpinnedProblems(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	r.contest(t, nil)
	bankProblem(t, r, 7)
	*r.now = at(60)
	if got, err := r.svc.PinnedInOpenContest(ctx, 7, 0); err != nil || got {
		t.Fatalf("unpinned problem: got %v, %v, want false", got, err)
	}
}
