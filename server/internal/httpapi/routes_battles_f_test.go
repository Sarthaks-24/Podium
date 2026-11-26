package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// startedRoom puts asha and ben in a running two-problem room and returns
// its path.
func (s *site) startedRoom(r battleRoles, ben *browser) string {
	s.t.Helper()
	code, room := r.student.do("POST", "/api/battles/rooms", roomBody, s.srv.URL)
	if code != 201 {
		s.t.Fatalf("create: %d %v", code, room)
	}
	path := "/api/battles/rooms/" + room["code"].(string)
	if code, out := ben.do("POST", path+"/join", nil, s.srv.URL); code != 200 {
		s.t.Fatalf("join: %d %v", code, out)
	}
	if code, out := r.student.do("POST", path+"/start", nil, s.srv.URL); code != 200 {
		s.t.Fatalf("start: %d %v", code, out)
	}
	return path
}

var correct = map[string]any{"language": "cpp17", "source": "correct"}

// Who may call each judging route: signed out is 401, anyone who is not a
// player of the room (a student outside it, or staff) is refused, and every
// route is 404 while battles are off.
func TestBattleJudgingRouteRoles(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	s.battlePool(r)
	ben := s.signedIn("ben@college.edu", "Ben Lee")
	cy := s.signedIn("cy@college.edu", "Cy")
	routes := []struct{ method, suffix string }{
		{"POST", "/problems/1/submit"}, {"POST", "/problems/1/run"}, {"PUT", "/problems/1/draft"},
	}
	for _, on := range []bool{false, true} {
		s.battlesOn(on)
		if on {
			path := s.startedRoom(r, ben)
			for _, rt := range routes {
				for name, c := range map[string]*browser{"signed out": r.out, "organiser": r.organiser, "admin": r.admin, "owner": r.owner, "outsider": cy} {
					code, out := c.do(rt.method, path+rt.suffix, correct, s.srv.URL)
					// Staff are not players of the room, like the outsider.
					want := 409
					if name == "signed out" {
						want = 401
					}
					if code != want {
						t.Errorf("%s %s as %s: %d %v, want %d", rt.method, rt.suffix, name, code, out, want)
					}
				}
			}
			continue
		}
		for _, rt := range routes {
			if code, out := r.student.do(rt.method, "/api/battles/rooms/ABCD"+rt.suffix, correct, s.srv.URL); code != 404 {
				t.Errorf("%s %s with battles off: %d %v, want 404", rt.method, rt.suffix, code, out)
			}
		}
		if code, _ := r.student.do("GET", "/api/battles/submissions/1", nil, s.srv.URL); code != 404 {
			t.Errorf("GET submission with battles off: %d, want 404", code)
		}
	}
}

// A battle Submit is judged by the same fake worker as any job, its verdict
// is the author's alone, and nothing of it reaches a contest: the
// submissions table, the jobs without a handler and the board do not move.
func TestBattleSubmitOverHTTP(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	s.battlePool(r)
	s.battlesOn(true)
	ben := s.signedIn("ben@college.edu", "Ben Lee")

	// A contest with one judged submission, to prove nothing moves.
	pa := s.importProblem(r.owner, "plus-a")
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	s.createContest(r.owner, "quiet", start, map[string]int64{"A": pa}, map[string]any{})
	s.at(start, 1)
	r.student.do("POST", "/api/contests/quiet/start", map[string]any{"accept_honour": true}, s.srv.URL)
	s.submit(r.student, "quiet", "A", "correct")
	snapshot := func() string {
		code, board := r.owner.do("GET", "/api/contests/quiet/standings", nil, s.srv.URL)
		// The clock moves between the snapshots, so only the standings and
		// the board's version are compared.
		b, _ := json.Marshal([]any{board["rows"], board["version"]})
		var subs string
		s.db.QueryRow(`SELECT group_concat(id || '|' || state || '|' || coalesce(verdict, '') || '|' || score || '|' || coalesce(judged_at, 0), ';') FROM submissions`).Scan(&subs)
		var plain string
		s.db.QueryRow(`SELECT group_concat(id || '|' || state || '|' || summary, ';') FROM jobs WHERE handler IS NULL`).Scan(&plain)
		return fmt.Sprintf("%d %s\n%s\n%s", code, b, subs, plain)
	}
	before := snapshot()

	s.at(start, 5) // the battle runs in contest time too; nothing here is a contest job
	// The battle needs no contest in progress: end the contest's window first.
	s.clock.set(start.Add(10 * 24 * time.Hour))
	path := s.startedRoom(r, ben)

	code, v := r.student.do("POST", path+"/problems/1/submit", correct, s.srv.URL)
	if code != 201 || v["state"] != "queued" {
		t.Fatalf("submit: %d %v", code, v)
	}
	id := fmt.Sprintf("%.0f", v["id"].(float64))
	if code, out := r.student.do("POST", path+"/problems/1/submit", correct, s.srv.URL); code != 409 || out["error"].(map[string]any)["code"] != "submit_pending" {
		t.Fatalf("second submit: %d %v", code, out)
	}
	if s.judgeAll() != 1 {
		t.Fatal("expected exactly the battle job to be judged")
	}
	code, got := r.student.do("GET", "/api/battles/submissions/"+id, nil, s.srv.URL)
	if code != 200 || got["state"] != "done" || got["verdict"] != "AC" || got["solved"] != true {
		t.Fatalf("read: %d %v", code, got)
	}
	if code, _ := ben.do("GET", "/api/battles/submissions/"+id, nil, s.srv.URL); code != 404 {
		t.Errorf("another player reads it: %d, want 404", code)
	}
	if code, _ := r.owner.do("GET", "/api/battles/submissions/"+id, nil, s.srv.URL); code != 404 {
		t.Errorf("staff read it: %d, want 404", code)
	}
	if _, room := r.student.do("GET", path, nil, s.srv.URL); room["players"].([]any)[0].(map[string]any)["solved"] != float64(1) {
		t.Errorf("room does not count the solve: %v", room["players"])
	}

	// A wrong answer names the failing test and nothing else.
	code, v = ben.do("POST", path+"/problems/1/submit", map[string]any{"language": "cpp17", "source": "int32"}, s.srv.URL)
	if code != 201 {
		t.Fatalf("ben submit: %d %v", code, v)
	}
	s.judgeAll()
	_, got = ben.do("GET", fmt.Sprintf("/api/battles/submissions/%.0f", v["id"].(float64)), nil, s.srv.URL)
	if got["verdict"] != "WA" || got["solved"] != false || got["failing_test"] == nil {
		t.Fatalf("wrong answer: %v", got)
	}
	for _, key := range []string{"results", "expected", "output", "input"} {
		if _, ok := got[key]; ok {
			t.Errorf("a Submit view carries %q: %v", key, got)
		}
	}

	// A Run shows the samples, and a draft saves.
	code, v = r.student.do("POST", path+"/problems/2/run", correct, s.srv.URL)
	if code != 201 {
		t.Fatalf("run: %d %v", code, v)
	}
	s.judgeAll()
	_, got = r.student.do("GET", fmt.Sprintf("/api/battles/submissions/%.0f", v["id"].(float64)), nil, s.srv.URL)
	if got["state"] != "done" || len(got["results"].([]any)) == 0 {
		t.Fatalf("run view: %v", got)
	}
	if code, out := r.student.do("PUT", path+"/problems/2/draft", correct, s.srv.URL); code != 204 {
		t.Fatalf("draft: %d %v", code, out)
	}
	if code, out := r.student.do("POST", path+"/problems/9/submit", correct, s.srv.URL); code != 404 {
		t.Fatalf("bad position: %d %v", code, out)
	}
	if code, out := r.student.do("POST", path+"/problems/1/submit", map[string]any{"language": "cobol", "source": "x"}, s.srv.URL); code != 400 {
		t.Fatalf("bad language: %d %v", code, out)
	}

	if after := snapshot(); after != before {
		t.Errorf("battle judging moved contest state:\n--- before\n%s\n--- after\n%s", before, after)
	}
}

// A battle job that dies in the queue (deadline, or every attempt used) is
// failed through its handler, even when its payload names the id of a real
// submission or run: the contest side is never written. The wire kind's
// Finish would overwrite that row, which is what the handler prevents.
func TestSweepFailsBattleJobThroughHandler(t *testing.T) {
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	pa := s.importProblem(owner, "plus-a")
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	s.createContest(owner, "real", start, map[string]int64{"A": pa}, map[string]any{})
	asha := s.signedIn("asha@college.edu", "Asha")
	s.at(start, 1)
	asha.do("POST", "/api/contests/real/start", map[string]any{"accept_honour": true}, s.srv.URL)
	s.submit(asha, "real", "A", "correct")
	if code, out := asha.do("POST", "/api/contests/real/problems/A/run", map[string]any{"language": "cpp17", "source": "correct"}, s.srv.URL); code != 202 && code != 200 && code != 201 {
		t.Fatalf("run: %d %v", code, out)
	}
	s.judgeAll()
	dump := func() string {
		var out string
		s.db.QueryRow(`SELECT group_concat(id || '|' || kind || '|' || state || '|' || coalesce(verdict, '') || '|' || error || '|' || coalesce(judged_at, 0), ';') FROM submissions`).Scan(&out)
		return out
	}
	before := dump()
	var ids []int64
	rows, _ := s.db.Query("SELECT id FROM submissions")
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) != 2 {
		t.Fatalf("submissions: %v", ids)
	}
	ctx := context.Background()
	for _, kind := range []string{"submit", "run"} {
		for i, reason := range []string{"deadline", "attempts"} {
			id := ids[0]
			if kind == "run" {
				id = ids[1]
			}
			payload := fmt.Sprintf(`{"submission_id":%d}`, id)
			now := s.clock.now().UnixMilli()
			deadline, lease, attempts := now+600_000, now+600_000, 1
			if reason == "deadline" {
				deadline = now - 1000
			} else {
				lease, attempts = now-1000, 3
			}
			res, err := s.db.Exec(`INSERT INTO jobs (kind, handler, priority, state, payload, created_at, deadline_at, lease_expires_at, lease_hash, attempts)
				VALUES (?, ?, 60, 'leased', ?, 1, ?, ?, 'x', ?)`, kind, "battle_"+kind, payload, deadline, lease, attempts)
			if err != nil {
				t.Fatal(err)
			}
			jid, _ := res.LastInsertId()
			if _, failed, err := s.subs.Jobs.Sweep(ctx); err != nil || failed != 1 {
				t.Fatalf("%s %s sweep: failed %d err %v", kind, reason, failed, err)
			}
			var state string
			s.db.QueryRow("SELECT state FROM jobs WHERE id = ?", jid).Scan(&state)
			if state != "failed" {
				t.Errorf("%s job %d (%d): state %s", kind, jid, i, state)
			}
			if after := dump(); after != before {
				t.Fatalf("%s %s: a submissions row changed:\n%s\n%s", kind, reason, before, after)
			}
		}
	}
}
