package httpapi

import (
	"fmt"
	"testing"
	"time"
)

// battleRoles signs in one person of each role.
type battleRoles struct {
	out, student, organiser, admin, owner *browser
}

func newBattleRoles(s *site) battleRoles {
	owner := s.signedIn("owner@college.edu", "Owner")
	for email, role := range map[string]string{"org@college.edu": "organiser", "boss@college.edu": "admin"} {
		if code, out := owner.do("POST", "/api/admin/people", map[string]any{"email": email, "role": role}, s.srv.URL); code >= 300 {
			s.t.Fatalf("grant %s: %d %v", role, code, out)
		}
	}
	return battleRoles{out: s.browser(), student: s.signedIn("asha@college.edu", "Asha"),
		organiser: s.signedIn("org@college.edu", "Org"), admin: s.signedIn("boss@college.edu", "Boss"), owner: owner}
}

func (s *site) battlesOn(on bool) {
	s.t.Helper()
	v := "0"
	if on {
		v = "1"
	}
	if _, err := s.db.Exec(`INSERT INTO settings (key, value, updated_at) VALUES ('battles_on', ?, 0)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, v); err != nil {
		s.t.Fatal(err)
	}
}

// Who may call each new battle route, in every state of the switch. The
// student routes answer 404 for every role while battles are off; the
// organiser routes do not depend on the switch.
func TestBattleRouteRoles(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	pid := s.importProblem(r.owner, "role-problem")
	callers := []struct {
		name string
		b    *browser
	}{{"signed out", r.out}, {"student", r.student}, {"organiser", r.organiser}, {"admin", r.admin}, {"owner", r.owner}}
	routes := []struct {
		method, path string
		body         any
		min          int // lowest caller index allowed: 1 student, 2 organiser
		gated        bool
	}{
		{"GET", "/api/battles/topics", nil, 1, true},
		{"GET", "/api/battles/pool", nil, 1, true},
		{"GET", "/api/admin/problems/battle-pool", nil, 2, false},
		{"PUT", fmt.Sprintf("/api/admin/problems/%d/battle", pid), map[string]any{"allowed": true, "topics": []string{"arrays"}}, 2, false},
	}
	for _, on := range []bool{false, true} {
		s.battlesOn(on)
		for _, rt := range routes {
			for i, c := range callers {
				code, out := c.b.do(rt.method, rt.path, rt.body, s.srv.URL)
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
					t.Errorf("%s %s as %s with battles on=%v: %d %v, want %d", rt.method, rt.path, c.name, on, code, out, want)
				}
			}
		}
	}
}

func TestSetProblemBattleFlag(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	pid := s.importProblem(r.owner, "flagged")
	path := fmt.Sprintf("/api/admin/problems/%d/battle", pid)
	get := func() map[string]any {
		code, out := r.organiser.do("GET", fmt.Sprintf("/api/admin/problems/%d", pid), nil, "")
		if code != 200 {
			t.Fatalf("get problem: %d %v", code, out)
		}
		return out
	}
	before := get()
	if before["battle_allowed"] != false || len(before["battle_topics"].([]any)) != 0 {
		t.Fatalf("new problem: %v %v", before["battle_allowed"], before["battle_topics"])
	}

	refusals := []struct {
		name string
		body map[string]any
		code int
		key  string
	}{
		{"allowed with no topic", map[string]any{"allowed": true, "topics": []string{}}, 400, "topics"},
		{"allowed with topics missing", map[string]any{"allowed": true}, 400, "topics"},
		{"unknown topic", map[string]any{"allowed": true, "topics": []string{"arrays", "witchcraft"}}, 400, "topics"},
		{"unknown topic while off", map[string]any{"allowed": false, "topics": []string{"nope"}}, 400, "topics"},
	}
	for _, rf := range refusals {
		code, out := r.organiser.do("PUT", path, rf.body, s.srv.URL)
		e, _ := out["error"].(map[string]any)
		fields, _ := e["fields"].(map[string]any)
		if code != rf.code || fields[rf.key] == nil {
			t.Errorf("%s: %d %v, want %d with a %q field error", rf.name, code, out, rf.code, rf.key)
		}
	}
	if got := get(); got["battle_allowed"] != false {
		t.Fatalf("a refused request changed the problem: %v", got["battle_allowed"])
	}

	code, out := r.organiser.do("PUT", path, map[string]any{"allowed": true, "topics": []string{"arrays", "math"}}, s.srv.URL)
	if code != 200 || out["battle_allowed"] != true {
		t.Fatalf("set: %d %v", code, out)
	}
	after := get()
	if after["battle_allowed"] != true || fmt.Sprint(after["battle_topics"]) != "[arrays math]" {
		t.Errorf("after: %v %v", after["battle_allowed"], after["battle_topics"])
	}
	for _, k := range []string{"content_hash", "validated_hash", "validated", "updated_at"} {
		if fmt.Sprint(after[k]) != fmt.Sprint(before[k]) {
			t.Errorf("%s changed: %v -> %v", k, before[k], after[k])
		}
	}
	if after["revision"] == nil || fmt.Sprint(after["revision"]) != fmt.Sprint(before["revision"]) {
		t.Errorf("revision changed: %v -> %v", before["revision"], after["revision"])
	}

	// The bank list carries both fields.
	code, list := r.organiser.do("GET", "/api/admin/problems", nil, "")
	if code != 200 {
		t.Fatalf("list: %d", code)
	}
	row := list["problems"].([]any)[0].(map[string]any)
	if row["battle_allowed"] != true || fmt.Sprint(row["battle_topics"]) != "[arrays math]" {
		t.Errorf("bank list row: %v", row)
	}

	if code, _ := r.organiser.do("PUT", "/api/admin/problems/999999/battle", map[string]any{"allowed": false, "topics": []string{}}, s.srv.URL); code != 404 {
		t.Errorf("missing problem: %d, want 404", code)
	}
	if code, _ := r.organiser.do("PUT", path, map[string]any{"allowed": false, "topics": []string{}}, s.srv.URL); code != 200 {
		t.Errorf("turn off: %d", code)
	}
}

func TestSetBattleRefusesUnacceptedAIDraft(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	pid := s.importProblem(r.owner, "unaccepted-ai-draft")
	if _, err := s.db.Exec(`UPDATE problems SET tags = '["ai draft"]', solution_by_person = 1 WHERE id = ?`, pid); err != nil {
		t.Fatal(err)
	}
	code, out := r.organiser.do("PUT", fmt.Sprintf("/api/admin/problems/%d/battle", pid), map[string]any{"allowed": true, "topics": []string{"arrays"}}, s.srv.URL)
	e, _ := out["error"].(map[string]any)
	if code != 422 || e["code"] != "ai_draft" || e["message"] != "This problem is an AI draft that nobody has reviewed or accepted. Review it, or accept it without review, before allowing it in battles." {
		t.Fatalf("response = %d %v, want 422 ai_draft with the eligibility message", code, out)
	}
}

func poolTopic(t *testing.T, out map[string]any, id string) map[string]any {
	t.Helper()
	for _, x := range out["topics"].([]any) {
		if m := x.(map[string]any); m["id"] == id {
			return m
		}
	}
	t.Fatalf("topic %q not in %v", id, out)
	return nil
}

func TestBattlePoolCounts(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	s.battlesOn(true)
	easy := s.importProblem(r.owner, "pool-easy")
	hard := s.importProblem(r.owner, "pool-hard")
	pinned := s.importProblem(r.owner, "pool-pinned")
	for id, diff := range map[int64]string{easy: "easy", hard: "hard", pinned: "easy"} {
		if _, err := s.db.Exec("UPDATE problems SET difficulty = ? WHERE id = ?", diff, id); err != nil {
			t.Fatal(err)
		}
		if code, out := r.organiser.do("PUT", fmt.Sprintf("/api/admin/problems/%d/battle", id), map[string]any{"allowed": true, "topics": []string{"arrays"}}, s.srv.URL); code != 200 {
			t.Fatalf("allow %d: %d %v", id, code, out)
		}
	}
	// A pinned problem leaves the pool while its contest is open for anyone.
	s.createContest(r.owner, "pool-contest", time.Now().Add(time.Hour).Truncate(time.Minute), map[string]int64{"A": pinned}, nil)

	for _, path := range []string{"/api/admin/problems/battle-pool", "/api/battles/pool"} {
		b := r.organiser
		if path == "/api/battles/pool" {
			b = r.student
		}
		code, out := b.do("GET", path, nil, "")
		if code != 200 {
			t.Fatalf("%s: %d %v", path, code, out)
		}
		a := poolTopic(t, out, "arrays")
		if a["easy"] != 1.0 || a["hard"] != 1.0 || a["medium"] != 0.0 || a["total"] != 2.0 || out["eligible"] != 2.0 {
			t.Errorf("%s arrays: %v, eligible %v", path, a, out["eligible"])
		}
		if m := poolTopic(t, out, "math"); m["total"] != 0.0 {
			t.Errorf("%s math: %v", path, m)
		}
		// Students learn counts only: no ids and no titles.
		if _, ok := out["problems"]; ok {
			t.Errorf("%s lists problems", path)
		}
	}

	code, out := r.student.do("GET", "/api/battles/topics", nil, "")
	list, _ := out["topics"].([]any)
	if code != 200 || len(list) != 14 || list[0].(map[string]any)["id"] != "arrays" || list[0].(map[string]any)["name"] != "Arrays" {
		t.Errorf("topics: %d %v", code, out)
	}
}

// The add-problem response always carries battle_note; with no battle it is
// empty.
func TestAddProblemsResponseHasBattleNote(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	first := s.importProblem(r.owner, "note-first")
	second := s.importProblem(r.owner, "note-second")
	id := s.createContest(r.owner, "note-route", time.Now().Add(time.Hour).Truncate(time.Minute), map[string]int64{"A": first}, nil)
	code, out := r.owner.do("POST", fmt.Sprintf("/api/admin/contests/%d/problems/add", id), map[string]any{"problem_ids": []int64{second}}, s.srv.URL)
	note, present := out["battle_note"]
	if code != 200 || !present || note != "" {
		t.Fatalf("add: %d %v", code, out)
	}
}
