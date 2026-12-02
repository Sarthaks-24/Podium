package contests

import (
	"context"
	"testing"

	"github.com/Sarthaks-24/podium/internal/problems"
)

func TestCloneTakesAcceptedAIDraft(t *testing.T) {
	r := newSvc(t)
	r.svc.Problems = &problems.Service{DB: r.svc.DB}
	ctx := context.Background()
	src := r.contest(t, nil)
	bankProblem(t, r, 1)
	if _, err := r.svc.AddProblems(ctx, src.ID, []int64{1}, owner); err != nil {
		t.Fatal(err)
	}
	execNoFK(t, r, `UPDATE problems SET tags='["ai draft"]', origin='ai', solution_by_person=0 WHERE id=1`)
	if _, refused, err := r.svc.Problems.Accept(ctx, []int64{1}, "Approved for use", 1); err != nil || len(refused) != 0 {
		t.Fatalf("accept refused=%+v err=%v", refused, err)
	}
	clone, err := r.svc.Clone(ctx, src.ID, "copy", "Copy", t0, at(120), owner)
	if err != nil {
		t.Fatalf("clone accepted AI draft: %v", err)
	}
	if len(clone.Problems) != 1 || clone.Problems[0].ProblemID != 1 {
		t.Fatalf("clone problems: %+v", clone.Problems)
	}
	if n := count(t, r, "SELECT count(*) FROM contest_audit WHERE contest_id=? AND action='ai_problem'", clone.ID); n != 0 {
		t.Errorf("accepted AI draft wrote %d ai_problem audit rows", n)
	}
}
