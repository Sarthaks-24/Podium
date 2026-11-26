package httpapi

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// pointsSite is a test site with one graded contest and the points seed
// file (an award of 100 for asha; for ben an award removed after review and
// an adjustment of 15).
type pointsSite struct {
	*site
	roles   battleRoles
	contest int64
}

func newPointsSite(t *testing.T) pointsSite {
	t.Helper()
	s := newSite(t)
	r := newBattleRoles(s)
	pid := s.importProblem(r.owner, "points-problem")
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	id := s.createContest(r.owner, "graded-one", start, map[string]int64{"A": pid}, map[string]any{"graded": true})
	// Both students must exist before the seed file looks them up.
	s.signedIn("ben@college.edu", "Ben")
	sql, err := os.ReadFile(filepath.Join("..", "separation", "testdata", "points_seed.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(string(sql)); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return pointsSite{s, r, id}
}

func (p pointsSite) pointsOn(on bool) {
	p.t.Helper()
	if code, out := p.roles.owner.do("PUT", "/api/admin/points/settings", map[string]any{"points_on": on}, p.srv.URL); code != 200 {
		p.t.Fatalf("points_on=%v: %d %v", on, code, out)
	}
}

func (p pointsSite) userID(email string) int64 {
	p.t.Helper()
	var id int64
	if err := p.db.QueryRow(`SELECT id FROM users WHERE email = ?`, email).Scan(&id); err != nil {
		p.t.Fatal(err)
	}
	return id
}

// Who may call each points route, with points on and off. While points are
// off every route answers 404 for every role, except the owner's switch.
func TestPointsRouteRoles(t *testing.T) {
	p := newPointsSite(t)
	r := p.roles
	callers := []struct {
		name string
		b    *browser
	}{{"signed out", r.out}, {"student", r.student}, {"organiser", r.organiser}, {"admin", r.admin}, {"owner", r.owner}}
	asha := p.userID("asha@college.edu")
	routes := []struct {
		method, path string
		body         any
		min          int // lowest caller index allowed: 1 student, 3 admin, 4 owner
		gated        bool
	}{
		{"GET", "/api/points/me", nil, 1, true},
		{"PUT", "/api/admin/points/leaderboard", map[string]any{"shown": true}, 3, true},
		{"GET", "/api/admin/points/players", nil, 3, true},
		{"PUT", fmt.Sprintf("/api/admin/points/%d", asha), map[string]any{"total": 100, "reason": "same"}, 4, true},
		{"GET", "/api/admin/points/settings", nil, 3, false},
		{"PUT", "/api/admin/points/settings", map[string]any{"points_on": true}, 4, false},
	}
	for _, on := range []bool{true, false} {
		if on {
			p.pointsOn(true)
		}
		for _, rt := range routes {
			for i, c := range callers {
				if !on && rt.method == "PUT" && rt.path == "/api/admin/points/settings" && c.b == r.owner {
					// Switching on again is checked after the loop.
					continue
				}
				code, out := c.b.do(rt.method, rt.path, rt.body, p.srv.URL)
				want := 200
				switch {
				case i == 0:
					want = 401
				case i < rt.min:
					want = 403
				case rt.gated && !on:
					want = 404
				}
				if code != want {
					t.Errorf("%s %s as %s with points on=%v: %d %v, want %d", rt.method, rt.path, c.name, on, code, out, want)
				}
			}
		}
		if on {
			p.pointsOn(false)
		}
	}
	// The student leaderboard route is gated by both switches.
	if code, _ := r.student.do("GET", "/api/points/leaderboard", nil, p.srv.URL); code != 404 {
		t.Errorf("leaderboard with points off: %d, want 404", code)
	}
	// The owner's switch answers while points are off, and switches them on.
	if code, out := r.owner.do("GET", "/api/admin/points/settings", nil, p.srv.URL); code != 200 || out["points_on"] != false {
		t.Errorf("settings while off: %d %v", code, out)
	}
	p.pointsOn(true)
	if code, out := r.student.do("GET", "/api/points/me", nil, p.srv.URL); code != 200 || out["total"] != float64(100) {
		t.Errorf("me after switching on: %d %v, want the award kept", code, out)
	}
}

func TestPointsMeShowsAwardsRemovalsAndAdjustments(t *testing.T) {
	p := newPointsSite(t)
	code, out := p.roles.student.do("GET", "/api/points/me", nil, p.srv.URL)
	awards, _ := out["awards"].([]any)
	if code != 200 || out["total"] != float64(100) || len(awards) != 1 {
		t.Fatalf("asha: %d %v", code, out)
	}
	a := awards[0].(map[string]any)
	if a["place"] != float64(1) || a["field"] != float64(2) || a["title"] != "graded-one" || a["removed"] != false {
		t.Errorf("award %v", a)
	}
	ben := p.signedIn("ben@college.edu", "Ben")
	code, out = ben.do("GET", "/api/points/me", nil, p.srv.URL)
	awards, _ = out["awards"].([]any)
	adj, _ := out["adjustments"].([]any)
	if code != 200 || out["total"] != float64(15) || len(awards) != 1 || len(adj) != 1 {
		t.Fatalf("ben: %d %v", code, out)
	}
	if n := awards[0].(map[string]any)["note"]; n != "Removed after integrity review" {
		t.Errorf("removed award note %v", n)
	}
	if n := adj[0].(map[string]any); n["note"] != "Adjusted by staff" || n["delta"] != float64(15) || n["reason"] != nil {
		t.Errorf("adjustment shows %v: it must carry a fixed note and no reason", n)
	}
}

func TestOwnerEditsATotal(t *testing.T) {
	p := newPointsSite(t)
	r := p.roles
	asha := p.userID("asha@college.edu")
	path := fmt.Sprintf("/api/admin/points/%d", asha)
	if code, out := r.owner.do("PUT", path, map[string]any{"total": -5, "reason": "oops"}, p.srv.URL); code != 400 {
		t.Errorf("total below 0: %d %v, want 400", code, out)
	}
	if code, out := r.owner.do("PUT", path, map[string]any{"total": 40}, p.srv.URL); code != 400 {
		t.Errorf("no reason: %d %v, want 400", code, out)
	}
	if code, out := r.owner.do("PUT", path, map[string]any{"reason": "no total"}, p.srv.URL); code != 400 {
		t.Errorf("no total: %d %v, want 400", code, out)
	}
	if code, out := r.owner.do("PUT", path, map[string]any{"total": 40, "reason": "Late submission removed"}, p.srv.URL); code != 200 || out["total"] != float64(40) || out["before"] != float64(100) {
		t.Fatalf("edit: %d %v", code, out)
	}
	if _, out := r.student.do("GET", "/api/points/me", nil, p.srv.URL); out["total"] != float64(40) {
		t.Errorf("total after the edit %v, want 40", out["total"])
	}
	if code, _ := r.owner.do("PUT", fmt.Sprintf("/api/admin/points/%d", p.userID("owner@college.edu")), map[string]any{"total": 5, "reason": "not a student"}, p.srv.URL); code != 404 {
		t.Errorf("editing the owner: %d, want 404", code)
	}
	if code, _ := r.owner.do("PUT", "/api/admin/points/abc", map[string]any{"total": 5, "reason": "x"}, p.srv.URL); code != 404 {
		t.Errorf("bad id: %d, want 404", code)
	}
	var n int
	if err := p.db.QueryRow(`SELECT count(*) FROM site_audit WHERE action = 'points_adjusted'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("site audit rows %d (%v), want 1", n, err)
	}
}

func TestPointsLeaderboardVisibility(t *testing.T) {
	p := newPointsSite(t)
	r := p.roles
	if code, _ := r.student.do("GET", "/api/points/leaderboard", nil, p.srv.URL); code != 404 {
		t.Fatalf("hidden leaderboard for a student: %d, want 404", code)
	}
	if code, out := r.admin.do("GET", "/api/points/leaderboard", nil, p.srv.URL); code != 200 || out["shown"] != false {
		t.Errorf("hidden leaderboard for an admin: %d %v", code, out)
	}
	if code, out := r.admin.do("PUT", "/api/admin/points/leaderboard", map[string]any{"shown": true}, p.srv.URL); code != 200 {
		t.Fatalf("show: %d %v", code, out)
	}
	code, out := r.student.do("GET", "/api/points/leaderboard", nil, p.srv.URL)
	rows, _ := out["rows"].([]any)
	if code != 200 || len(rows) != 2 {
		t.Fatalf("shown leaderboard: %d %v", code, out)
	}
	first := rows[0].(map[string]any)
	if first["name"] != "Asha" || first["points"] != float64(100) || first["place"] != float64(1) || first["contests"] != float64(1) {
		t.Errorf("first row %v", first)
	}
	// A student who hides themselves leaves the public list but still reads
	// their own line.
	if _, err := p.db.Exec(`UPDATE users SET leaderboards_hidden = 1 WHERE email = 'asha@college.edu'`); err != nil {
		t.Fatal(err)
	}
	code, out = r.student.do("GET", "/api/points/leaderboard", nil, p.srv.URL)
	rows, _ = out["rows"].([]any)
	me, _ := out["me"].(map[string]any)
	if code != 200 || len(rows) != 1 || rows[0].(map[string]any)["name"] != "Ben" || me["place"] != float64(0) || me["points"] != float64(100) {
		t.Errorf("after hiding: %d %v", code, out)
	}
}

func TestPointsPlayers(t *testing.T) {
	p := newPointsSite(t)
	code, out := p.roles.admin.do("GET", "/api/admin/points/players", nil, p.srv.URL)
	players, _ := out["players"].([]any)
	if code != 200 || len(players) != 2 {
		t.Fatalf("players: %d %v", code, out)
	}
	first := players[0].(map[string]any)
	if first["email"] != "asha@college.edu" || first["total"] != float64(100) || first["contests"] != float64(1) {
		t.Errorf("first player %v", first)
	}
}

// graded is chosen at creation, may change until the contest starts and is
// locked after; a request that leaves it out makes an ungraded contest and
// keeps the value of a saved one.
func TestGradedOverTheAPI(t *testing.T) {
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	pid := s.importProblem(owner, "graded-problem")
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	plain := s.createContest(owner, "plain", start, map[string]int64{"A": pid}, nil)
	graded := s.createContest(owner, "graded", start.Add(24*time.Hour), map[string]int64{"A": pid}, map[string]any{"graded": true})
	read := func(id int64) map[string]any {
		_, out := owner.do("GET", fmt.Sprintf("/api/admin/contests/%d", id), nil, s.srv.URL)
		return out
	}
	if read(plain)["graded"] != false || read(graded)["graded"] != true {
		t.Fatalf("graded after create: plain %v, graded %v", read(plain)["graded"], read(graded)["graded"])
	}
	student := s.signedIn("asha@college.edu", "Asha")
	if _, out := student.do("GET", "/api/contests/graded", nil, s.srv.URL); out["graded"] != true {
		t.Errorf("student payload graded %v, want true before Start", out["graded"])
	}
	// A save that leaves the field out keeps it; a change before the start works.
	s.clock.set(start.Add(-time.Hour))
	if code, out := owner.do("PUT", fmt.Sprintf("/api/admin/contests/%d", graded), map[string]any{"title": "graded"}, s.srv.URL); code != 200 || out["graded"] != true {
		t.Fatalf("save without graded: %d graded=%v", code, out["graded"])
	}
	if code, out := owner.do("PUT", fmt.Sprintf("/api/admin/contests/%d", graded), map[string]any{"graded": false}, s.srv.URL); code != 200 || out["graded"] != false {
		t.Fatalf("change before the start: %d %v", code, out["graded"])
	}
	if code, out := owner.do("PUT", fmt.Sprintf("/api/admin/contests/%d", plain), map[string]any{"graded": true}, s.srv.URL); code != 200 || out["graded"] != true {
		t.Fatalf("make graded before the start: %d %v", code, out["graded"])
	}
	// Locked from the start.
	s.clock.set(start.Add(time.Minute))
	code, out := owner.do("PUT", fmt.Sprintf("/api/admin/contests/%d", plain), map[string]any{"graded": false}, s.srv.URL)
	if code != 400 {
		t.Fatalf("change after the start: %d %v, want 400", code, out)
	}
	if msg := fmt.Sprint(out["error"]); !strings.Contains(msg, "Graded can't change after the contest starts.") {
		t.Errorf("message %q", msg)
	}
	if read(plain)["graded"] != true {
		t.Error("graded changed after the start")
	}
}
