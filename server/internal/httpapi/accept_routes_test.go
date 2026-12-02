package httpapi

import (
	"fmt"
	"testing"
)

func TestAcceptRouteRoles(t *testing.T) {
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	if code, out := owner.do("POST", "/api/admin/people", map[string]any{"email": "organiser@college.edu", "role": "organiser"}, s.srv.URL); code >= 300 {
		t.Fatalf("grant organiser: %d %v", code, out)
	}
	if code, out := owner.do("POST", "/api/admin/people", map[string]any{"email": "admin@college.edu", "role": "admin"}, s.srv.URL); code >= 300 {
		t.Fatalf("grant admin: %d %v", code, out)
	}
	organiser := s.signedIn("organiser@college.edu", "Organiser")
	admin := s.signedIn("admin@college.edu", "Admin")
	problemID := s.importProblem(owner, "accept-route")
	if _, err := s.db.Exec(`UPDATE problems SET tags='["ai draft"]', origin='ai', solution_by_person=0 WHERE id=?`, problemID); err != nil {
		t.Fatal(err)
	}
	path := "/api/admin/problems/accept"
	if code, _ := organiser.do("POST", path, map[string]any{"ids": []int64{problemID}, "reason": "Reviewed generated problem"}, s.srv.URL); code != 403 {
		t.Fatalf("organiser accept: %d, want 403", code)
	}
	if code, out := admin.do("POST", path, map[string]any{"ids": []int64{problemID}, "reason": "short"}, s.srv.URL); code != 422 || fmt.Sprint(out["error"]) == "" {
		t.Fatalf("short reason: %d %v, want 422", code, out)
	}
	code, out := admin.do("POST", path, map[string]any{"ids": []int64{problemID}, "reason": "Reviewed generated problem"}, s.srv.URL)
	accepted, _ := out["accepted"].([]any)
	refused, _ := out["refused"].([]any)
	if code != 200 || len(accepted) != 1 || len(refused) != 0 || accepted[0] != float64(problemID) {
		t.Fatalf("accept: %d %v", code, out)
	}
	code, out = admin.do("GET", "/api/admin/problems", nil, s.srv.URL)
	rows, _ := out["problems"].([]any)
	found := false
	for _, row := range rows {
		problem, _ := row.(map[string]any)
		if problem["id"] == float64(problemID) {
			found = true
			if problem["accepted"] != true {
				t.Errorf("summary accepted = %v, want true", problem["accepted"])
			}
		}
	}
	if code != 200 || !found {
		t.Fatalf("admin problem list: %d %v", code, out)
	}
}

func TestWithdrawRoute(t *testing.T) {
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	problemID := s.importProblem(owner, "withdraw-route")
	if _, err := s.db.Exec(`UPDATE problems SET tags='["ai draft"]', origin='ai', solution_by_person=0 WHERE id=?`, problemID); err != nil {
		t.Fatal(err)
	}
	if code, out := owner.do("POST", "/api/admin/problems/accept", map[string]any{"ids": []int64{problemID}, "reason": "Reviewed generated problem"}, s.srv.URL); code != 200 {
		t.Fatalf("accept: %d %v", code, out)
	}
	path := fmt.Sprintf("/api/admin/problems/%d/accept/withdraw", problemID)
	if code, out := owner.do("POST", path, map[string]any{"reason": "No longer approved"}, s.srv.URL); code != 204 {
		t.Fatalf("withdraw: %d %v, want 204", code, out)
	}
	if code, out := owner.do("POST", path, map[string]any{"reason": "No longer approved"}, s.srv.URL); code != 409 {
		t.Fatalf("withdraw twice: %d %v, want 409", code, out)
	} else if e, _ := out["error"].(map[string]any); e["code"] != "not_accepted" {
		t.Fatalf("withdraw twice error: %v", out)
	}
}
