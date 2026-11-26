package battles

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestWorkspaceServesPinnedSamplesDraftAndOwnSubmits(t *testing.T) {
	ctx := context.Background()
	r := newJudgeRig(t)
	if err := r.svc.SaveDraft(ctx, r.code, 1, 1, "cpp17", "int main(){return 1;}"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Submit(ctx, r.code, 1, 1, cpp); err != nil {
		t.Fatal(err)
	}
	w, err := r.svc.Workspace(ctx, r.code, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if w.Title == "" || w.StatementMD == "" || len(w.Languages) == 0 || w.Mode != "whole" {
		t.Fatalf("workspace: %+v", w)
	}
	if len(w.Samples) != 2 {
		t.Fatalf("samples %d, want the 2 public examples", len(w.Samples))
	}
	if w.Draft == nil || w.Draft.Source != "int main(){return 1;}" {
		t.Fatalf("draft: %+v", w.Draft)
	}
	if len(w.Submissions) != 1 || w.Submissions[0].Kind != "submit" {
		t.Fatalf("submissions: %+v", w.Submissions)
	}
	// Another player sees none of it.
	other, err := r.svc.Workspace(ctx, r.code, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if other.Draft != nil || len(other.Submissions) != 0 {
		t.Fatalf("player 2 sees player 1's work: %+v", other)
	}
	b, _ := json.Marshal(w)
	if strings.Contains(string(b), "hidden") {
		t.Errorf("answer mentions hidden tests: %s", b)
	}
}

func TestWorkspaceRefusals(t *testing.T) {
	ctx := context.Background()
	r := newJudgeRig(t)
	if _, err := r.svc.Workspace(ctx, r.code, 1, 9); !errors.Is(err, ErrNotPlayer) {
		t.Errorf("outsider: %v, want not_player", err)
	}
	if _, err := r.svc.Workspace(ctx, r.code, 7, 1); !errors.Is(err, ErrNoProblem) {
		t.Errorf("position 7: %v, want not_found", err)
	}
	if _, err := r.svc.GiveUp(ctx, r.code, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Workspace(ctx, r.code, 1, 2); err != nil {
		t.Errorf("a player who gave up still reads the problem: %v", err)
	}
}
