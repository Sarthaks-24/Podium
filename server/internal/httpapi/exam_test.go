package httpapi

// Exam options (V3-25): the four switches are off by default, saved one at
// a time, sent to students with the rules, and a full-screen exit is an
// event and a count that organisers see in the feed, the timeline and the
// similar-code counts.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

var examOptions = []string{"full_screen", "count_focus", "block_paste", "block_copy"}

func TestExamOptionsOffByDefaultAndSavedAlone(t *testing.T) {
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	pa := s.importProblem(owner, "plus-a")
	start := time.Now().Add(time.Hour).Truncate(time.Minute)
	id := s.createContest(owner, "exam", start, map[string]int64{"A": pa}, nil)
	path := fmt.Sprintf("/api/admin/contests/%d", id)

	_, c := owner.do("GET", path, nil, "")
	for _, k := range examOptions {
		if v, ok := c[k]; !ok || v != false {
			t.Errorf("new contest %s = %v (present %v), want false", k, v, ok)
		}
	}
	asha := s.signedIn("asha@college.edu", "Asha")
	_, sc := asha.do("GET", "/api/contests/exam", nil, "")
	rules := sc["rules"].(map[string]any)
	for _, k := range examOptions {
		if rules[k] != false {
			t.Errorf("student rules %s = %v, want false", k, rules[k])
		}
	}

	// One switch at a time: the others keep their value.
	if code, out := owner.do("PUT", path, map[string]any{"block_paste": true}, s.srv.URL); code != 200 || out["block_paste"] != true || out["full_screen"] != false {
		t.Fatalf("block paste: %d %v", code, out)
	}
	if code, out := owner.do("PUT", path, map[string]any{"full_screen": true}, s.srv.URL); code != 200 || out["block_paste"] != true || out["full_screen"] != true {
		t.Fatalf("full screen: %d %v", code, out)
	}
	_, sc = asha.do("GET", "/api/contests/exam", nil, "")
	rules = sc["rules"].(map[string]any)
	if rules["block_paste"] != true || rules["full_screen"] != true || rules["count_focus"] != false || rules["block_copy"] != false {
		t.Errorf("student rules after the switches: %v", rules)
	}

	// The audit log names each switch that changed.
	_, audit := owner.do("GET", path+"/audit?action=settings", nil, "")
	var changed []string
	for _, e := range audit["entries"].([]any) {
		for k := range e.(map[string]any)["details"].(map[string]any)["changes"].(map[string]any) {
			changed = append(changed, k)
		}
	}
	if got := strings.Join(changed, " "); !strings.Contains(got, "block_paste") || !strings.Contains(got, "full_screen") {
		t.Errorf("audit changes: %v", changed)
	}

	// Duplicate keeps them.
	code, dup := owner.do("POST", path+"/clone", map[string]any{"title": "exam copy", "starts_at": start.Add(48 * time.Hour).UnixMilli(),
		"ends_at": start.Add(50 * time.Hour).UnixMilli()}, s.srv.URL)
	if code != 201 || dup["block_paste"] != true || dup["full_screen"] != true {
		t.Errorf("duplicate: %d %v", code, dup)
	}
}

func TestFullScreenExitIsCountedForOrganisers(t *testing.T) {
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	pa := s.importProblem(owner, "plus-a")
	start := time.Now().Add(time.Hour).Truncate(time.Minute)
	id := s.createContest(owner, "exam", start, map[string]int64{"A": pa}, map[string]any{"full_screen": true, "count_focus": true})
	asha := s.signedIn("asha@college.edu", "Asha Rao")
	s.at(start, 5)
	if code, out := asha.do("POST", "/api/contests/exam/start", map[string]any{"accept_honour": true}, s.srv.URL); code != 200 {
		t.Fatalf("start: %d %v", code, out)
	}
	events := []map[string]any{{"kind": "fullscreen_exit"}, {"kind": "blur"}, {"kind": "fullscreen_exit"}, {"kind": "paste", "size": 12}}
	if code, out := asha.do("POST", "/api/contests/exam/problems/A/events", map[string]any{"events": events}, s.srv.URL); code != 204 {
		t.Fatalf("events: %d %v", code, out)
	}
	if code, out := asha.do("POST", "/api/contests/exam/problems/A/events", map[string]any{"events": []map[string]any{{"kind": "fullscreen"}}}, s.srv.URL); code != 400 {
		t.Errorf("unknown kind: %d %v", code, out)
	}
	code, out := asha.do("POST", "/api/contests/exam/problems/A/submit", map[string]any{"language": "cpp17", "source": "correct",
		"client_key": "k1", "typed_chars": 30, "pasted_chars": 12, "focus_losses": 1, "fullscreen_exits": 2}, s.srv.URL)
	if code != 202 {
		t.Fatalf("submit: %d %v", code, out)
	}

	// The feed carries the exits beside the paste and focus counts.
	_, feed := owner.do("GET", fmt.Sprintf("/api/admin/contests/%d/submissions", id), nil, "")
	row := feed["submissions"].([]any)[0].(map[string]any)
	if row["fullscreen_exits"] != float64(2) || row["focus_losses"] != float64(1) || row["pasted_chars"] != float64(12) {
		t.Errorf("feed row: %v", row)
	}

	// The similar-code page's counts come from the events.
	code, counts := owner.do("GET", fmt.Sprintf("/api/admin/contests/%d/integrity/counts", id), nil, "")
	list, _ := counts["counts"].([]any)
	if code != 200 || len(list) != 1 {
		t.Fatalf("counts: %d %v", code, counts)
	}
	got := list[0].(map[string]any)
	if got["name"] != "Asha Rao" || got["fullscreen_exits"] != float64(2) || got["focus_losses"] != float64(1) ||
		got["pastes"] != float64(1) || got["pasted_chars"] != float64(12) {
		t.Errorf("counts row: %v", got)
	}
	if code, _ := asha.do("GET", fmt.Sprintf("/api/admin/contests/%d/integrity/counts", id), nil, ""); code != 403 {
		t.Errorf("student reading the counts: %d, want 403", code)
	}

	// The timeline says it in words.
	_, tl := owner.do("GET", fmt.Sprintf("/api/admin/contests/%d/integrity/timeline/%d", id, asha.userID()), nil, "")
	var texts []string
	for _, m := range tl["moments"].([]any) {
		texts = append(texts, m.(map[string]any)["text"].(string))
	}
	joined := strings.Join(texts, "\n")
	if strings.Count(joined, "Left full screen.") != 2 || !strings.Contains(joined, "Left full screen 2 times.") {
		t.Errorf("timeline: %s", joined)
	}
}

func (b *browser) doWindow(method, path, window string, body any) (int, map[string]any) {
	b.s.t.Helper()
	buf, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, b.s.srv.URL+path, bytes.NewReader(buf))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", b.s.srv.URL)
	if window != "" {
		req.Header.Set("X-Exam-Window", window)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		b.s.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestExamWindowRoute(t *testing.T) {
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	pa := s.importProblem(owner, "plus-a")
	start := time.Now().Add(time.Hour).Truncate(time.Minute)
	s.createContest(owner, "exam", start, map[string]int64{"A": pa}, map[string]any{"exam_mode": true, "exam_exit_limit": 3})
	asha := s.signedIn("asha@college.edu", "Asha Rao")
	s.at(start, 5)
	if code, out := asha.do("POST", "/api/contests/exam/start", map[string]any{"accept_honour": true}, s.srv.URL); code != 200 {
		t.Fatalf("start: %d %v", code, out)
	}
	win := func(id string, take bool) int {
		code, _ := asha.do("POST", "/api/contests/exam/exam/window", map[string]any{"window_id": id, "take_over": take}, s.srv.URL)
		return code
	}
	if code, _ := asha.do("POST", "/api/contests/exam/exam/window", map[string]any{"take_over": true}, s.srv.URL); code != 422 {
		t.Errorf("no id: %d, want 422", code)
	}
	if win("w1", false) != 200 || win("w1", false) != 200 {
		t.Fatal("the first window, claimed twice, was refused")
	}
	if win("w2", false) != 409 {
		t.Error("a second window took over without asking")
	}
	sub := map[string]any{"language": "cpp17", "source": "correct", "client_key": "k1"}
	path := "/api/contests/exam/problems/A/submit"
	if code, out := asha.doWindow("POST", path, "", sub); code != 409 || out["error"].(map[string]any)["code"] != "other_window" {
		t.Errorf("no header: %d %v", code, out)
	}
	if code, _ := asha.doWindow("POST", path, "w2", sub); code != 409 {
		t.Errorf("wrong window: %d, want 409", code)
	}
	if code, _ := asha.doWindow("POST", "/api/contests/exam/problems/A/run", "", map[string]any{"language": "cpp17", "source": "correct"}); code != 409 {
		t.Errorf("run without header: %d, want 409", code)
	}
	if code, out := asha.doWindow("POST", path, "w1", sub); code != 202 {
		t.Errorf("current window: %d %v", code, out)
	}
	if win("w2", true) != 200 {
		t.Fatal("take over refused")
	}
	if code, _ := asha.doWindow("POST", path, "w1", map[string]any{"language": "cpp17", "source": "correct", "client_key": "k2"}); code != 409 {
		t.Errorf("old window after take over: %d, want 409", code)
	}
	other := s.signedIn("ravi@college.edu", "Ravi")
	if code, _ := other.do("POST", "/api/contests/exam/exam/window", map[string]any{"window_id": "w9", "take_over": true}, s.srv.URL); code == 200 {
		t.Error("a student with no attempt claimed a window")
	}
}

func TestExamPageRoles(t *testing.T) {
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	pa := s.importProblem(owner, "plus-a")
	start := time.Now().Add(time.Hour).Truncate(time.Minute)
	id := s.createContest(owner, "exam", start, map[string]int64{"A": pa}, map[string]any{"exam_mode": true, "exam_exit_limit": 1})
	if code, out := owner.do("POST", "/api/admin/people", map[string]any{"email": "other@college.edu", "role": "organiser"}, s.srv.URL); code >= 300 {
		t.Fatalf("grant organiser: %d %v", code, out)
	}
	other := s.signedIn("other@college.edu", "Other")
	asha := s.signedIn("asha@college.edu", "Asha Rao")
	s.at(start, 5)
	if code, out := asha.do("POST", "/api/contests/exam/start", map[string]any{"accept_honour": true}, s.srv.URL); code != 200 {
		t.Fatalf("start: %d %v", code, out)
	}
	base := fmt.Sprintf("/api/admin/contests/%d/exam", id)
	user := fmt.Sprintf("%s/%d", base, asha.userID())
	good := map[string]any{"reason": "Wifi dropped in the lab"}
	calls := []struct {
		method, path string
		body         any
	}{
		{"GET", base, nil},
		{"POST", user + "/let-back", map[string]any{"reason": "Wifi dropped in the lab", "extra_minutes": 0}},
		{"POST", user + "/reset-exits", good},
		{"PUT", user + "/exempt", map[string]any{"exempt": true, "reason": "Wifi dropped in the lab"}},
		{"PUT", base + "/on-limit", map[string]any{"on_limit": "record", "reason": "Wifi dropped in the lab"}},
	}
	for _, c := range calls {
		if code, _ := asha.do(c.method, c.path, c.body, s.srv.URL); code != 403 {
			t.Errorf("student %s %s: %d, want 403", c.method, c.path, code)
		}
		if code, _ := other.do(c.method, c.path, c.body, s.srv.URL); code != 404 {
			t.Errorf("organiser of another contest %s %s: %d, want 404", c.method, c.path, code)
		}
	}
	code, out := owner.do("GET", base, nil, "")
	rows, _ := out["students"].([]any)
	if code != 200 || out["limit"] != float64(1) || out["on_limit"] != "end" || len(rows) != 1 {
		t.Fatalf("page: %d %v", code, out)
	}
	if code, out := owner.do("POST", user+"/let-back", good, s.srv.URL); code != 409 || out["error"].(map[string]any)["code"] != "not_ended" {
		t.Errorf("let back before the end: %d %v", code, out)
	}
	if code, _ := owner.do("POST", user+"/reset-exits", map[string]any{"reason": "short"}, s.srv.URL); code != 400 {
		t.Errorf("short reason: %d, want 400", code)
	}
	if code, _ := owner.do("POST", fmt.Sprintf("%s/%d/reset-exits", base, 999999), good, s.srv.URL); code != 404 {
		t.Errorf("student with no attempt: %d, want 404", code)
	}
	asha.do("POST", "/api/contests/exam/exam/window", map[string]any{"window_id": "w1"}, s.srv.URL)
	for _, cid := range []string{"c1", "c2"} {
		asha.do("POST", "/api/contests/exam/exam/exit", map[string]any{"client_id": cid, "window_id": "w1"}, s.srv.URL)
	}
	if code, out := owner.do("POST", user+"/let-back", map[string]any{"reason": "Wifi dropped in the lab", "extra_minutes": 5}, s.srv.URL); code != 204 {
		t.Fatalf("let back: %d %v", code, out)
	}
	for _, c := range calls[2:] {
		if code, out := owner.do(c.method, c.path, c.body, s.srv.URL); code != 204 {
			t.Errorf("owner %s %s: %d %v", c.method, c.path, code, out)
		}
	}
	for _, a := range []string{"exam_ended", "exam_let_back", "exam_exits_reset", "exam_exempt", "exam_on_limit"} {
		if s.contestAuditCount(id, a) != 1 {
			t.Errorf("audit rows for %s: %d, want 1", a, s.contestAuditCount(id, a))
		}
	}
}

// A let back reaches the student's open page as a contest event, so the ended
// screen refreshes into the contest without a reload.
func TestLetBackNudgesTheStudent(t *testing.T) {
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	pa := s.importProblem(owner, "plus-a")
	start := time.Now().Add(time.Hour).Truncate(time.Minute)
	id := s.createContest(owner, "exam", start, map[string]int64{"A": pa}, map[string]any{"exam_mode": true, "exam_exit_limit": 1})
	asha := s.signedIn("asha@college.edu", "Asha Rao")
	s.at(start, 5)
	asha.do("POST", "/api/contests/exam/start", map[string]any{"accept_honour": true}, s.srv.URL)
	asha.do("POST", "/api/contests/exam/exam/window", map[string]any{"window_id": "w1"}, s.srv.URL)
	for _, cid := range []string{"c1", "c2"} {
		asha.do("POST", "/api/contests/exam/exam/exit", map[string]any{"client_id": cid, "window_id": "w1"}, s.srv.URL)
	}
	events, stop := openStream(t, asha, "ua-a")
	defer stop()
	path := fmt.Sprintf("/api/admin/contests/%d/exam/%d/let-back", id, asha.userID())
	if code, out := owner.do("POST", path, map[string]any{"reason": "Wifi dropped in the lab"}, s.srv.URL); code != 204 {
		t.Fatalf("let back: %d %v", code, out)
	}
	waitFor(t, events, "contest")
}
