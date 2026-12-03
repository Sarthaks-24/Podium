package httpapi

import (
	"fmt"
	"testing"
	"time"
)

// battlePool makes two problems eligible for battles: tagged arrays, easy,
// validated and in no contest.
func (s *site) battlePool(r battleRoles) []int64 {
	s.t.Helper()
	var ids []int64
	for _, slug := range []string{"pool-one", "pool-two"} {
		id := s.importProblem(r.owner, slug)
		if code, out := r.organiser.do("PUT", fmt.Sprintf("/api/admin/problems/%d/battle", id),
			map[string]any{"allowed": true, "topics": []string{"arrays"}}, s.srv.URL); code != 200 {
			s.t.Fatalf("tag %s: %d %v", slug, code, out)
		}
		if _, err := s.db.Exec("UPDATE problems SET difficulty = 'easy' WHERE id = ?", id); err != nil {
			s.t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

var roomBody = map[string]any{"topics": []string{"arrays"}, "difficulty": "easy", "problems": 2, "minutes": 30}

// Who may call each room route, with battles off and on. Every student
// route is 404 while off, for every role. With it on, staff play like students:
// a room that is not there is still 404. Every signed-in role creates.
// The admin end route does not depend on the switch.
func TestBattleRoomRouteRoles(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	s.battlePool(r)
	callers := []*browser{r.out, r.student, r.organiser, r.admin, r.owner}
	names := []string{"signed out", "student", "organiser", "admin", "owner"}
	routes := []struct {
		method, path string
		body         any
	}{
		{"POST", "/api/battles/rooms", roomBody},
		{"GET", "/api/battles/rooms/ABCD", nil},
		{"PUT", "/api/battles/rooms/ABCD", roomBody},
		{"POST", "/api/battles/rooms/ABCD/join", nil},
		{"POST", "/api/battles/rooms/ABCD/leave", nil},
		{"POST", "/api/battles/rooms/ABCD/start", nil},
		{"POST", "/api/battles/rooms/ABCD/end", nil},
		{"POST", "/api/battles/rooms/ABCD/give-up", nil},
	}
	for _, on := range []bool{false, true} {
		s.battlesOn(on)
		for _, rt := range routes {
			for i, c := range callers {
				code, out := c.do(rt.method, rt.path, rt.body, s.srv.URL)
				want := 404 // off, not a student, or a room that is not there
				switch {
				case i == 0:
					want = 401
				case !on:
					want = 404
				}
				if rt.method == "POST" && rt.path == "/api/battles/rooms" && on && i >= 1 {
					want = 201
				}
				if code != want {
					t.Errorf("%s %s as %s with battles on=%v: %d %v, want %d", rt.method, rt.path, names[i], on, code, out, want)
				}
			}
		}
	}
	// The admin end route: staff only, whatever the switch says.
	for _, on := range []bool{false, true} {
		s.battlesOn(on)
		for i, c := range callers {
			code, out := c.do("POST", "/api/admin/battles/999999/end", nil, s.srv.URL)
			want := 404
			switch {
			case i == 0:
				want = 401
			case i < 3:
				want = 403
			}
			if code != want {
				t.Errorf("admin end as %s with battles on=%v: %d %v, want %d", names[i], on, code, out, want)
			}
		}
	}
}

func TestBattleRoomLifecycleOverHTTP(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	s.battlePool(r)
	s.battlesOn(true)
	ben := s.signedIn("ben@college.edu", "Ben Lee")

	code, room := r.student.do("POST", "/api/battles/rooms", roomBody, s.srv.URL)
	if code != 201 || room["state"] != "waiting" {
		t.Fatalf("create: %d %v", code, room)
	}
	path := "/api/battles/rooms/" + room["code"].(string)
	id := int64(room["id"].(float64))

	// The room may be changed while it waits.
	upd := map[string]any{"topics": []string{"arrays"}, "difficulty": "easy", "problems": 1, "minutes": 20, "rated": false}
	if code, out := r.student.do("PUT", path, upd, s.srv.URL); code != 200 || out["rated"] != false || out["minutes"] != float64(20) {
		t.Fatalf("update: %d %v", code, out)
	}
	if code, out := ben.do("PUT", path, upd, s.srv.URL); code != 403 {
		t.Errorf("update by a non-host: %d %v, want 403", code, out)
	}
	if code, out := ben.do("POST", path+"/join", nil, s.srv.URL); code != 200 || len(out["players"].([]any)) != 2 {
		t.Fatalf("join: %d %v", code, out)
	}
	if code, out := ben.do("POST", path+"/start", nil, s.srv.URL); code != 403 {
		t.Errorf("start by a non-host: %d %v, want 403", code, out)
	}
	code, out := r.student.do("POST", path+"/start", nil, s.srv.URL)
	if code != 200 || out["state"] != "running" || len(out["problems"].([]any)) != 1 {
		t.Fatalf("start: %d %v", code, out)
	}
	if code, out := r.student.do("POST", path+"/start", nil, s.srv.URL); code != 409 {
		t.Errorf("second start: %d %v, want 409", code, out)
	}
	// A student sees battle names only, and never a problem body.
	p := out["problems"].([]any)[0].(map[string]any)
	if _, ok := p["statement"]; ok || p["title"] == nil {
		t.Errorf("problem view: %v", p)
	}
	for _, pl := range out["players"].([]any) {
		if _, ok := pl.(map[string]any)["battle_name"]; ok {
			t.Errorf("student sees a battle_name field: %v", pl)
		}
	}
	if code, out := ben.do("POST", path+"/give-up", nil, s.srv.URL); code != 200 {
		t.Fatalf("give up: %d %v", code, out)
	}
	if code, out := ben.do("POST", path+"/give-up", nil, s.srv.URL); code != 409 {
		t.Errorf("second give up: %d %v, want 409", code, out)
	}
	if code, out := ben.do("POST", path+"/leave", nil, s.srv.URL); code != 200 || out["you"].(map[string]any)["left"] != true {
		t.Fatalf("leave: %d %v", code, out)
	}
	if code, out := ben.do("POST", path+"/join", nil, s.srv.URL); code != 200 {
		t.Fatalf("rejoin: %d %v", code, out)
	}
	// An admin ends it by id; the code then names nothing.
	code, out = r.admin.do("POST", fmt.Sprintf("/api/admin/battles/%d/end", id), nil, s.srv.URL)
	if code != 200 || out["state"] != "ended" || out["ended_by"] != "admin" {
		t.Fatalf("admin end: %d %v", code, out)
	}
	players := out["players"].([]any)[0].(map[string]any)
	if players["battle_name"] == nil || players["name"] != "Asha" {
		t.Errorf("admin sees %v, want the real name with the battle name", players)
	}
	if code, out := r.student.do("GET", path, nil, ""); code != 404 {
		t.Errorf("get after the end: %d %v, want 404", code, out)
	}
	if code, out := r.admin.do("POST", fmt.Sprintf("/api/admin/battles/%d/end", id), nil, s.srv.URL); code != 409 {
		t.Errorf("second admin end: %d %v, want 409", code, out)
	}
}

func TestBattleCreateRefusals(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	s.battlePool(r)
	s.battlesOn(true)
	ben := s.signedIn("ben@college.edu", "Ben Lee")
	bad := map[string]any{"topics": []string{"graphs"}, "problems": 1, "minutes": 30}
	if code, out := r.student.do("POST", "/api/battles/rooms", bad, s.srv.URL); code != 400 {
		t.Errorf("topic with no problem: %d %v, want 400", code, out)
	}
	if code, out := r.student.do("POST", "/api/battles/rooms", roomBody, s.srv.URL); code != 201 {
		t.Fatalf("create: %d %v", code, out)
	}
	if code, out := r.student.do("POST", "/api/battles/rooms", roomBody, s.srv.URL); code != 409 {
		t.Errorf("second open room: %d %v, want 409", code, out)
	}
	// Students under a battles ban are refused with the admin message.
	benID := userIDOf(t, ben)
	if _, err := s.db.Exec(`INSERT INTO bans (user_id, scope, reason, at) VALUES (?, 'battles', 'test ban reason', 0)`, benID); err != nil {
		t.Fatal(err)
	}
	code, out := ben.do("POST", "/api/battles/rooms", roomBody, s.srv.URL)
	if code != 403 || fmt.Sprint(out) != "map[error:map[ban:map[scope:battles until:<nil>] code:battle_blocked message:You can't play battles right now. Ask an admin.]]" {
		t.Errorf("blocked create: %d %v", code, out)
	}
}

func TestBattleCreateDuringContest(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	s.battlePool(r)
	s.battlesOn(true)
	start := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	cp := s.importProblem(r.owner, "contest-problem")
	s.createContest(r.owner, "gate-contest", start, map[string]int64{"A": cp}, nil)
	if code, out := r.owner.do("PUT", "/api/admin/battles/settings", map[string]any{"during_contest": false}, s.srv.URL); code != 200 {
		t.Fatalf("settings: %d %v", code, out)
	}
	s.at(start, 30)
	code, out := r.student.do("POST", "/api/battles/rooms", roomBody, s.srv.URL)
	want := "Battles can't start while a contest is running. Try again after it ends."
	if code != 409 || fmt.Sprint(out) != "map[error:map[code:contest_running message:"+want+"]]" {
		t.Fatalf("during the contest: %d %v", code, out)
	}
	// After it is over for everyone, rooms may be made again.
	s.at(start, 130)
	if code, out := r.student.do("POST", "/api/battles/rooms", roomBody, s.srv.URL); code != 201 {
		t.Errorf("after the contest: %d %v", code, out)
	}
}

func TestBattleRoomGetHidesFromOutsiders(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	s.battlePool(r)
	s.battlesOn(true)
	ben := s.signedIn("ben@college.edu", "Ben Lee")
	_, room := r.student.do("POST", "/api/battles/rooms", roomBody, s.srv.URL)
	path := "/api/battles/rooms/" + room["code"].(string)
	if code, out := ben.do("GET", path, nil, ""); code != 200 {
		t.Errorf("waiting room for another student: %d %v", code, out)
	}
	if code, _ := r.student.do("POST", path+"/start", nil, s.srv.URL); code != 200 {
		t.Fatal("start")
	}
	if code, out := ben.do("GET", path, nil, ""); code != 404 {
		t.Errorf("running room for an outsider: %d %v, want 404", code, out)
	}
	if code, out := r.student.do("GET", path, nil, ""); code != 200 || out["server_now"] == nil {
		t.Errorf("running room for its player: %d %v", code, out)
	}
}
