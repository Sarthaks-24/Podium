package battles

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

type fakePins struct {
	pinned bool
	err    error
	calls  atomic.Int64 // Start is tested with several callers at once
}

func (f *fakePins) PinnedInOpenContest(context.Context, int64) (bool, error) {
	f.calls.Add(1)
	return f.pinned, f.err
}

func TestEligible(t *testing.T) {
	ok := Candidate{ID: 1, Allowed: true, Topics: []string{"arrays"}, Validated: true}
	cases := []struct {
		name   string
		mutate func(*Candidate)
		pinned bool // what the contest seam answers
		want   bool
	}{
		{"allowed with a topic", nil, false, true},
		{"allowed with two topics", func(c *Candidate) { c.Topics = []string{"arrays", "math"} }, false, true},
		{"not allowed", func(c *Candidate) { c.Allowed = false }, false, false},
		{"allowed but no topic", func(c *Candidate) { c.Topics = nil }, false, false},
		{"not validated", func(c *Candidate) { c.Validated = false }, false, false},
		{"deleted", func(c *Candidate) { c.Deleted = true }, false, false},
		{"archived", func(c *Candidate) { c.Archived = true }, false, false},
		{"pinned in a draft, upcoming, running or extended contest", nil, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := ok
			if tc.mutate != nil {
				tc.mutate(&c)
			}
			pins := &fakePins{pinned: tc.pinned}
			got, err := Eligible(context.Background(), c, pins)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("Eligible = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestEligibleRefusesUnacceptedAIDraft(t *testing.T) {
	got, err := Eligible(context.Background(), Candidate{ID: 1, Allowed: true, Topics: []string{"arrays"}, Validated: true, AIDraft: true}, &fakePins{})
	if err != nil || got {
		t.Fatalf("Eligible = %v, %v, want false without an error", got, err)
	}
}

func TestEligibleAllowsAcceptedAIDraft(t *testing.T) {
	got, err := Eligible(context.Background(), Candidate{ID: 1, Allowed: true, Topics: []string{"arrays"}, Validated: true, AIDraft: true, Accepted: true}, &fakePins{})
	if err != nil || !got {
		t.Fatalf("Eligible = %v, %v, want true", got, err)
	}
}

func TestEligibleDropsAfterAcceptanceLapses(t *testing.T) {
	c := Candidate{ID: 1, Allowed: true, Topics: []string{"arrays"}, Validated: true, AIDraft: true, Accepted: true}
	if got, err := Eligible(context.Background(), c, &fakePins{}); err != nil || !got {
		t.Fatalf("live acceptance: Eligible = %v, %v, want true", got, err)
	}
	c.Accepted = false
	if got, err := Eligible(context.Background(), c, &fakePins{}); err != nil || got {
		t.Fatalf("lapsed acceptance: Eligible = %v, %v, want false", got, err)
	}
}

func TestEligibleAsksTheContestSeamOnlyWhenTheRestPasses(t *testing.T) {
	pins := &fakePins{}
	Eligible(context.Background(), Candidate{ID: 1}, pins)
	if n := pins.calls.Load(); n != 0 {
		t.Errorf("the seam was asked %d times for a problem that is not allowed", n)
	}
}

func TestEligibleSeamFailureIsAnError(t *testing.T) {
	boom := errors.New("boom")
	got, err := Eligible(context.Background(), Candidate{ID: 1, Allowed: true, Topics: []string{"math"}, Validated: true}, &fakePins{err: boom})
	if !errors.Is(err, boom) || got {
		t.Errorf("got %v, %v, want false and the seam's error", got, err)
	}
}
