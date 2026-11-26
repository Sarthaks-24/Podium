package httpapi

import (
	"fmt"
	"testing"
)

// Who may call each stage G route, with battles off and on. want lists the
// status for a signed-out caller, a student, an organiser, an admin and an
// owner. The student routes are 404 while battles are off; the admin routes
// do not depend on the switch. The leaderboard stays 404 while hidden.
func TestBattleRatingRouteRoles(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	callers := []*browser{r.out, r.student, r.organiser, r.admin, r.owner}
	names := []string{"signed out", "student", "organiser", "admin", "owner"}
	uid := userIDOf(t, r.student)
	rating := map[string]any{"rating": 1300, "reason": "role test"}
	routes := []struct {
		method, path string
		body         any
		on           [5]int // battles on
		off          [5]int // battles off
	}{
		{"GET", "/api/battles/me", nil, [5]int{401, 200, 200, 200, 200}, [5]int{401, 404, 404, 404, 404}},
		{"GET", "/api/battles/leaderboard", nil, [5]int{401, 404, 404, 404, 404}, [5]int{401, 404, 404, 404, 404}},
		{"GET", "/api/battles/battles/999999", nil, [5]int{401, 404, 404, 404, 404}, [5]int{401, 404, 404, 404, 404}},
		{"GET", "/api/admin/battles", nil, [5]int{401, 403, 403, 200, 200}, [5]int{401, 403, 403, 200, 200}},
		{"GET", "/api/admin/battles/players", nil, [5]int{401, 403, 403, 200, 200}, [5]int{401, 403, 403, 200, 200}},
		{"GET", "/api/admin/battles/999999", nil, [5]int{401, 403, 403, 404, 404}, [5]int{401, 403, 403, 404, 404}},
		{"PUT", "/api/admin/battles/leaderboard", map[string]any{"shown": false}, [5]int{401, 403, 403, 200, 200}, [5]int{401, 403, 403, 200, 200}},
		{"PUT", fmt.Sprintf("/api/admin/battles/ratings/%d", uid), rating, [5]int{401, 403, 403, 403, 200}, [5]int{401, 403, 403, 403, 200}},
	}
	for _, on := range []bool{false, true} {
		s.battlesOn(on)
		for _, rt := range routes {
			want := rt.off
			if on {
				want = rt.on
			}
			for i, c := range callers {
				code, out := c.do(rt.method, rt.path, rt.body, s.srv.URL)
				if code != want[i] {
					t.Errorf("%s %s as %s with battles on=%v: %d %v, want %d", rt.method, rt.path, names[i], on, code, out, want[i])
				}
			}
		}
	}
}

func TestBattleLeaderboardSwitchAndOwnerEdit(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	s.battlesOn(true)
	uid := userIDOf(t, r.student)
	if code, out := r.student.do("GET", "/api/battles/leaderboard", nil, ""); code != 404 {
		t.Fatalf("hidden leaderboard: %d %v, want 404", code, out)
	}
	if code, out := r.admin.do("PUT", "/api/admin/battles/leaderboard", map[string]any{"shown": true}, s.srv.URL); code != 200 {
		t.Fatalf("show: %d %v", code, out)
	}
	code, out := r.student.do("GET", "/api/battles/leaderboard", nil, "")
	if code != 200 {
		t.Fatalf("shown leaderboard: %d %v", code, out)
	}
	if rows, ok := out["rows"].([]any); !ok || len(rows) != 0 {
		t.Errorf("rows %v, want an empty list", out["rows"])
	}
	// Showing it again changes nothing and writes no second audit row.
	r.admin.do("PUT", "/api/admin/battles/leaderboard", map[string]any{"shown": true}, s.srv.URL)
	if n := s.auditCount("battle_leaderboard"); n != 1 {
		t.Errorf("%d leaderboard audit rows, want 1", n)
	}
	if code, out := r.admin.do("PUT", "/api/admin/battles/leaderboard", map[string]any{}, s.srv.URL); code != 400 {
		t.Errorf("no value: %d %v, want 400", code, out)
	}

	// The owner edits a rating; the Ratings tab shows it.
	path := fmt.Sprintf("/api/admin/battles/ratings/%d", uid)
	if code, out := r.owner.do("PUT", path, map[string]any{"rating": 1500, "reason": "  "}, s.srv.URL); code != 400 {
		t.Errorf("blank reason: %d %v, want 400", code, out)
	}
	if code, out := r.owner.do("PUT", path, map[string]any{"reason": "x"}, s.srv.URL); code != 400 {
		t.Errorf("no rating: %d %v, want 400", code, out)
	}
	if code, out := r.owner.do("PUT", path, map[string]any{"rating": 1500, "reason": "seed"}, s.srv.URL); code != 200 || out["rating"] != float64(1500) {
		t.Fatalf("edit: %d %v", code, out)
	}
	if code, out := r.owner.do("PUT", "/api/admin/battles/ratings/999999", map[string]any{"rating": 1500, "reason": "x"}, s.srv.URL); code != 404 {
		t.Errorf("unknown student: %d %v, want 404", code, out)
	}
	if n := s.auditCount("battle_rating_edited"); n != 1 {
		t.Errorf("%d rating audit rows, want 1", n)
	}
	code, out = r.admin.do("GET", "/api/admin/battles/players", nil, "")
	if code != 200 {
		t.Fatalf("players: %d %v", code, out)
	}
	found := false
	for _, p := range out["players"].([]any) {
		row := p.(map[string]any)
		if row["email"] == "asha@college.edu" {
			found = true
			if row["rating"] != float64(1500) || row["battles"] != float64(0) {
				t.Errorf("asha row %v", row)
			}
		}
	}
	if !found {
		t.Errorf("asha missing from %v", out["players"])
	}
	// A student who has not played has 1200 and no change yet.
	code, me := r.student.do("GET", "/api/battles/me", nil, "")
	if code != 200 || me["rating"] != float64(1500) || me["last_change"] != nil || me["battles"] != float64(0) {
		t.Errorf("me: %d %v", code, me)
	}
}

func TestBattleResultsOverHTTP(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	s.battlePool(r)
	s.battlesOn(true)
	ben := s.signedIn("ben@college.edu", "Ben Lee")
	cy := s.signedIn("cy@college.edu", "Cy Ray")
	path := s.startedRoom(r, ben)
	_, room := r.student.do("GET", path, nil, "")
	id := int64(room["id"].(float64))
	results := fmt.Sprintf("/api/battles/battles/%d", id)
	// A running battle has no results.
	if code, out := r.student.do("GET", results, nil, ""); code != 404 {
		t.Fatalf("results of a running battle: %d %v, want 404", code, out)
	}
	if code, out := r.admin.do("POST", fmt.Sprintf("/api/admin/battles/%d/end", id), nil, s.srv.URL); code != 200 {
		t.Fatalf("end: %d %v", code, out)
	}
	code, out := r.student.do("GET", results, nil, "")
	if code != 200 || out["finalised"] != false || len(out["players"].([]any)) != 2 {
		t.Fatalf("player results: %d %v", code, out)
	}
	for _, p := range out["players"].([]any) {
		pl := p.(map[string]any)
		if _, ok := pl["battle_name"]; ok {
			t.Errorf("student sees a battle_name field: %v", pl)
		}
		if _, ok := pl["user_id"]; ok {
			t.Errorf("student sees a user id: %v", pl)
		}
	}
	if code, out := cy.do("GET", results, nil, ""); code != 404 {
		t.Errorf("results for a student who was not in it: %d %v, want 404", code, out)
	}
	code, out = r.admin.do("GET", fmt.Sprintf("/api/admin/battles/%d", id), nil, "")
	if code != 200 {
		t.Fatalf("admin results: %d %v", code, out)
	}
	first := out["players"].([]any)[0].(map[string]any)
	if first["battle_name"] == nil || first["user_id"] == nil {
		t.Errorf("admin sees %v, want real name, battle name and id", first)
	}
	code, list := r.admin.do("GET", "/api/admin/battles", nil, "")
	rows, _ := list["rows"].([]any)
	if code != 200 || len(rows) != 1 || rows[0].(map[string]any)["ended_by"] != "admin" || list["total"] != float64(1) {
		t.Errorf("list: %d %v", code, list)
	}
}
