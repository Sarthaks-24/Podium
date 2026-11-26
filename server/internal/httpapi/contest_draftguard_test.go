package httpapi

// The student contest payload carries the contest id (v2.2.0 stage A), so
// the browser keys its draft mirror by contest id rather than by slug and
// a new contest on a reused slug never shows an old contest's code.

import (
	"testing"
	"time"
)

func TestStudentContestPayloadHasID(t *testing.T) {
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	pa := s.importProblem(owner, "plus-a")
	start := time.Now().Add(time.Hour).Truncate(time.Minute)
	id := s.createContest(owner, "c1", start, map[string]int64{"A": pa}, nil)
	asha := s.signedIn("asha@college.edu", "Asha")

	code, out := asha.do("GET", "/api/contests/c1", nil, "")
	if code != 200 {
		t.Fatalf("student GET: %d", code)
	}
	if got, ok := out["id"].(float64); !ok || int64(got) != id {
		t.Errorf("student payload id = %v, want %d", out["id"], id)
	}
}
