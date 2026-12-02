package httpapi

import "testing"

func TestRemoveTagRouteRefusesAIDraft(t *testing.T) {
	s := newSiteMode(t, "testing")
	organiser := s.testSignIn("organiser@college.edu", "organiser")
	code, body := organiser.do("POST", "/api/admin/problems/tags/remove", map[string]any{
		"ids": []int64{1}, "tag": " AI Draft ",
	}, s.srv.URL)
	if code != 422 {
		t.Fatalf("remove AI draft tag: %d %v, want 422", code, body)
	}
	apiError, ok := body["error"].(map[string]any)
	if !ok || apiError["code"] != "ai_draft_tag" {
		t.Fatalf("remove AI draft tag response = %v", body)
	}
}
