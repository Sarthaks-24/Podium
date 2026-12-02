package httpapi

import (
	"fmt"
	"strings"
	"testing"
)

// idOf reads the signed-in person's id from /api/me.
func userIDOf(t *testing.T, b *browser) int64 {
	t.Helper()
	code, me := b.do("GET", "/api/me", nil, "")
	if code != 200 {
		t.Fatalf("me: %d %v", code, me)
	}
	return int64(me["id"].(float64))
}

func (s *site) auditCount(action string) int {
	s.t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM site_audit WHERE action = ?`, action).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

// Who may call each stage D route: want lists the status for a signed-out
// caller, a student, an organiser, an admin and an owner. The name routes
// are student routes: staff have no battle name, so they get 404 even with
// battles on.
func TestBattleStageDRouteRoles(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	sid := userIDOf(t, r.student)
	callers := []*browser{r.out, r.student, r.organiser, r.admin, r.owner}
	names := []string{"signed out", "student", "organiser", "admin", "owner"}
	routes := []struct {
		method, path string
		body         any
		off, on      [5]int
	}{
		{"GET", "/api/battles/me/name", nil, [5]int{401, 404, 404, 404, 404}, [5]int{401, 200, 200, 200, 200}},
		// Staff reach the route too; the student already holds "Fast Fox", so they get 409.
		{"PUT", "/api/battles/me/name", map[string]any{"name": "Fast Fox"}, [5]int{401, 404, 404, 404, 404}, [5]int{401, 200, 409, 409, 409}},
		{"GET", "/api/admin/battles/settings", nil, [5]int{401, 403, 403, 200, 200}, [5]int{401, 403, 403, 200, 200}},
		{"PUT", "/api/admin/battles/settings", map[string]any{"players_max": 10}, [5]int{401, 403, 403, 403, 200}, [5]int{401, 403, 403, 403, 200}},
		{"PUT", fmt.Sprintf("/api/admin/battles/blocks/%d", sid), map[string]any{"reason": "test"}, [5]int{401, 403, 403, 200, 200}, [5]int{401, 403, 403, 200, 200}},
		{"DELETE", fmt.Sprintf("/api/admin/battles/blocks/%d", sid), nil, [5]int{401, 403, 403, 200, 200}, [5]int{401, 403, 403, 200, 200}},
		{"POST", fmt.Sprintf("/api/admin/battles/names/%d/reset", sid), nil, [5]int{401, 403, 403, 200, 200}, [5]int{401, 403, 403, 200, 200}},
		{"PUT", "/api/me/leaderboards", map[string]any{"hidden": true}, [5]int{401, 200, 200, 200, 200}, [5]int{401, 200, 200, 200, 200}},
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

func TestBattleNameRoutes(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	s.battlesOn(true)
	ben := s.signedIn("ben@college.edu", "Ben Lee")

	code, out := r.student.do("GET", "/api/battles/me/name", nil, "")
	if code != 200 || out["name"] != "Asha" {
		t.Fatalf("default name: %d %v", code, out)
	}
	code, out = r.student.do("PUT", "/api/battles/me/name", map[string]any{"name": "  Fast   Fox "}, s.srv.URL)
	if code != 200 || out["name"] != "Fast Fox" {
		t.Fatalf("set: %d %v", code, out)
	}
	cases := []struct {
		who  *browser
		name string
		code int
		msg  string
	}{
		{ben, "fast fox", 409, "That name is taken. Try another."},
		{ben, "ab", 400, "Use 3 to 20 letters, digits, spaces, _ or -."},
		{ben, "Ben!", 400, "Use 3 to 20 letters, digits, spaces, _ or -."},
		{ben, "owner", 400, "That name is not allowed. Try another."},
		{r.student, "ben lee", 400, "That name is not allowed. Try another."},
		{r.student, "OWNER", 400, "That name is not allowed. Try another."},
		{ben, "Ben Lee", 200, ""},
	}
	for _, c := range cases {
		code, out := c.who.do("PUT", "/api/battles/me/name", map[string]any{"name": c.name}, s.srv.URL)
		if code != c.code {
			t.Errorf("PUT name %q: %d %v, want %d", c.name, code, out, c.code)
			continue
		}
		if c.msg != "" && !strings.Contains(fmt.Sprint(out), c.msg) {
			t.Errorf("PUT name %q: %v, want message %q", c.name, out, c.msg)
		}
	}
}

func TestBattleSettingsRoutes(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	code, out := r.admin.do("GET", "/api/admin/battles/settings", nil, "")
	if code != 200 || out["on"] != false || out["players_max"] != float64(15) || out["during_contest"] != true || out["leaderboard_shown"] != false {
		t.Fatalf("defaults: %d %v", code, out)
	}
	code, out = r.owner.do("PUT", "/api/admin/battles/settings", map[string]any{"on": true, "players_max": 6}, s.srv.URL)
	if code != 200 || out["on"] != true || out["players_max"] != float64(6) || out["during_contest"] != true {
		t.Fatalf("partial update: %d %v", code, out)
	}
	if code, _ := r.student.do("GET", "/api/battles/topics", nil, ""); code != 200 {
		t.Errorf("topics after switching on: %d", code)
	}
	for _, bad := range []map[string]any{{"players_max": 1}, {"players_max": 16}, {"players_max": "x"}, {"leaderboard_shown": true}} {
		if code, out := r.owner.do("PUT", "/api/admin/battles/settings", bad, s.srv.URL); code != 400 {
			t.Errorf("PUT %v: %d %v, want 400", bad, code, out)
		}
	}
	if n := s.auditCount("battles_settings_changed"); n != 1 {
		t.Errorf("audit rows = %d, want 1", n)
	}
	r.owner.do("PUT", "/api/admin/battles/settings", map[string]any{"on": false}, s.srv.URL)
	if code, _ := r.student.do("GET", "/api/battles/topics", nil, ""); code != 404 {
		t.Errorf("topics after switching off: %d, want 404", code)
	}
}

func TestBattleBlockAndResetRoutes(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	sid := userIDOf(t, r.student)
	oid := userIDOf(t, r.organiser)
	if code, out := r.admin.do("PUT", fmt.Sprintf("/api/admin/battles/blocks/%d", sid), map[string]any{"reason": "spam"}, s.srv.URL); code != 200 || out["blocked"] != true {
		t.Fatalf("block: %d %v", code, out)
	}
	for _, id := range []int64{oid, 9999} {
		if code, _ := r.admin.do("PUT", fmt.Sprintf("/api/admin/battles/blocks/%d", id), map[string]any{"reason": "x"}, s.srv.URL); code != 404 {
			t.Errorf("block of %d: %d, want 404", id, code)
		}
	}
	if code, _ := r.admin.do("PUT", "/api/admin/battles/blocks/abc", map[string]any{}, s.srv.URL); code != 404 {
		t.Errorf("block of abc: %d, want 404", code)
	}
	if code, out := r.admin.do("DELETE", fmt.Sprintf("/api/admin/battles/blocks/%d", sid), nil, s.srv.URL); code != 200 || out["blocked"] != false {
		t.Fatalf("unblock: %d %v", code, out)
	}
	if s.auditCount("battle_blocked") != 1 || s.auditCount("battle_unblocked") != 1 {
		t.Error("block and unblock must each write one audit row")
	}
	s.battlesOn(true)
	r.student.do("PUT", "/api/battles/me/name", map[string]any{"name": "Fast Fox"}, s.srv.URL)
	code, out := r.admin.do("POST", fmt.Sprintf("/api/admin/battles/names/%d/reset", sid), nil, s.srv.URL)
	if code != 200 || out["name"] != "Asha" {
		t.Fatalf("reset: %d %v", code, out)
	}
	if code, _ := r.student.do("GET", "/api/battles/me/name", nil, ""); code != 200 {
		t.Errorf("name after reset: %d", code)
	}
	if code, _ := r.admin.do("POST", fmt.Sprintf("/api/admin/battles/names/%d/reset", oid), nil, s.srv.URL); code != 200 {
		t.Errorf("reset of staff: %d, want 200", code)
	}
	if s.auditCount("battle_name_reset") != 2 {
		t.Error("reset must write one audit row")
	}
}

func TestLeaderboardOptOut(t *testing.T) {
	s := newSite(t)
	b := s.signedIn("asha@college.edu", "Asha")
	_, me := b.do("GET", "/api/me", nil, "")
	if me["leaderboards_hidden"] != false {
		t.Fatalf("default: %v", me["leaderboards_hidden"])
	}
	if code, out := b.do("PUT", "/api/me/leaderboards", map[string]any{"hidden": true}, s.srv.URL); code != 200 || out["hidden"] != true {
		t.Fatalf("hide: %d %v", code, out)
	}
	_, me = b.do("GET", "/api/me", nil, "")
	if me["leaderboards_hidden"] != true {
		t.Errorf("me after hide: %v", me["leaderboards_hidden"])
	}
	if code, _ := b.do("PUT", "/api/me/leaderboards", map[string]any{}, s.srv.URL); code != 400 {
		t.Errorf("missing hidden: %d, want 400", code)
	}
	b.do("PUT", "/api/me/leaderboards", map[string]any{"hidden": false}, s.srv.URL)
	_, me = b.do("GET", "/api/me", nil, "")
	if me["leaderboards_hidden"] != false {
		t.Errorf("me after show: %v", me["leaderboards_hidden"])
	}
}
