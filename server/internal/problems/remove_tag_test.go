package problems

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sarthaks-24/podium/internal/auth"
)

func TestRemoveTagFromMany(t *testing.T) {
	s := newBank(t)
	ctx := context.Background()
	first, err := s.Create(ctx, "First", "first-tag-removal", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Create(ctx, "Second", "second-tag-removal", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`UPDATE problems SET tags = '["math","algebra"]' WHERE id = ?`, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`UPDATE problems SET tags = '["math"]' WHERE id = ?`, second.ID); err != nil {
		t.Fatal(err)
	}

	changed, err := s.RemoveTag(ctx, []int64{first.ID, second.ID}, "math", 0)
	if err != nil || len(changed) != 2 || changed[0] != first.ID || changed[1] != second.ID {
		t.Fatalf("RemoveTag = %v, %v", changed, err)
	}
	for id, want := range map[int64]string{first.ID: `["algebra"]`, second.ID: `[]`} {
		var tags string
		if err := s.DB.QueryRow(`SELECT tags FROM problems WHERE id = ?`, id).Scan(&tags); err != nil || tags != want {
			t.Errorf("problem %d tags = %q, %v; want %q", id, tags, err, want)
		}
		if n := revCount(t, s, id); n != 1 {
			t.Errorf("problem %d has %d revisions, want 1 (tag removal is a bank detail and makes no spurious revision)", id, n)
		}
	}
	var audited int
	if err := s.DB.QueryRow(`SELECT count(*) FROM site_audit WHERE action='problem_tags_removed'
		AND json_extract(details, '$.tag')='math' AND json_extract(details, '$.ids[0]')=?
		AND json_extract(details, '$.ids[1]')=?`, first.ID, second.ID).Scan(&audited); err != nil || audited != 1 {
		t.Errorf("bulk removal audit count = %d, %v", audited, err)
	}
}

func TestRemoveTagRefusesAIDraft(t *testing.T) {
	s := newBank(t)
	h := &Handlers{Problems: s}
	r := httptest.NewRequest(http.MethodPost, "/api/admin/problems/tags/remove", strings.NewReader(`{"ids":[1],"tag":" AI Draft "}`))
	r.Header.Set("Content-Type", "application/json")
	r = r.WithContext(auth.WithActor(r.Context(), auth.Actor{ID: 1, Email: "organiser@example.com", Role: auth.Organiser}))
	w := httptest.NewRecorder()
	h.RemoveProblemTag(w, r)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("AI draft tag response = %d %s", w.Code, w.Body.String())
	}
	var body map[string]map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["error"]["code"] != "ai_draft_tag" {
		t.Fatalf("AI draft tag response body = %v", body)
	}
}

func TestRemoveTagKeepsValidationAndAcceptance(t *testing.T) {
	s := newBank(t)
	ctx := context.Background()
	p := acceptanceProblem(t, s)
	if _, err := s.DB.Exec(`UPDATE problems SET tags='["AI Draft","math"]' WHERE id=?`, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, refused, err := s.Accept(ctx, []int64{p.ID}, acceptReason(), 0); err != nil || len(refused) != 0 {
		t.Fatalf("Accept: refused=%v err=%v", refused, err)
	}
	if _, err := s.RemoveTag(ctx, []int64{p.ID}, "math", 0); err != nil {
		t.Fatal(err)
	}
	var validatedHash, contentHash string
	var validatedAt int64
	if err := s.DB.QueryRow(`SELECT validated_hash, content_hash, validated_at FROM problems WHERE id=?`, p.ID).
		Scan(&validatedHash, &contentHash, &validatedAt); err != nil {
		t.Fatal(err)
	}
	accepted, err := Accepted(ctx, s.DB, p.ID, contentHash)
	if err != nil || !accepted || validatedHash != contentHash || validatedAt == 0 {
		t.Errorf("after tag removal validated=%q content=%q at=%d accepted=%v err=%v", validatedHash, contentHash, validatedAt, accepted, err)
	}
	var tags string
	if err := s.DB.QueryRow(`SELECT tags FROM problems WHERE id=?`, p.ID).Scan(&tags); err != nil || tags != `["AI Draft"]` {
		t.Errorf("tags = %q, %v", tags, err)
	}
}

func TestRemoveTagMatchesStoredSpelling(t *testing.T) {
	s := newBank(t)
	ctx := context.Background()
	p, err := s.Create(ctx, "Spelling", "tag-spelling", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`UPDATE problems SET tags = '["graphs","trees"]' WHERE id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}
	changed, err := s.RemoveTag(ctx, []int64{p.ID}, " Graphs ", 0)
	if err != nil || len(changed) != 1 || changed[0] != p.ID {
		t.Fatalf("RemoveTag with another spelling = %v, %v; want the problem changed", changed, err)
	}
	var tags string
	if err := s.DB.QueryRow(`SELECT tags FROM problems WHERE id = ?`, p.ID).Scan(&tags); err != nil || tags != `["trees"]` {
		t.Errorf("tags = %q, %v; want [\"trees\"]", tags, err)
	}
}

func TestRemoveTagFieldErrorFallback(t *testing.T) {
	s := newBank(t)
	h := &Handlers{Problems: s}
	// Empty ids triggers FieldErrors{"ids": ...}; confirm bad_request carries the message.
	r := httptest.NewRequest(http.MethodPost, "/api/admin/problems/tags/remove", strings.NewReader(`{"ids":[0],"tag":"graphs"}`))
	r.Header.Set("Content-Type", "application/json")
	r = r.WithContext(auth.WithActor(r.Context(), auth.Actor{ID: 1, Email: "organiser@example.com", Role: auth.Organiser}))
	w := httptest.NewRecorder()
	h.RemoveProblemTag(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d %s", w.Code, w.Body.String())
	}
	var body struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Message == "" {
		t.Errorf("expected non-empty error message, got %s", w.Body.String())
	}
}
