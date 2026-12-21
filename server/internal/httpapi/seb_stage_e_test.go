package httpapi

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/seb"
)

// openSEBStream opens a SEB-tagged event stream for b and waits for the first
// clock event, so the server has recorded the session as live. The returned
// closer closes the stream and waits for the server to unsubscribe it (after
// its defer touches last_seen_at with the current clock), avoiding a race with
// tests that advance the fake clock immediately after closing.
func openSEBStream(t *testing.T, s *sebSite, b *browser) func() {
	t.Helper()
	before := s.hub.Connections()
	req, _ := http.NewRequest("GET", s.srv.URL+"/api/events", nil)
	req.Header.Set("User-Agent", sebMacUA)
	client := *b.client
	client.Timeout = 0
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		t.Fatalf("seb stream: %d, want 200", resp.StatusCode)
	}
	buf := make([]byte, 512)
	if _, err := resp.Body.Read(buf); err != nil {
		t.Fatal(err)
	}
	return func() {
		resp.Body.Close()
		deadline := time.Now().Add(2 * time.Second)
		for s.hub.Connections() > before && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if s.hub.Connections() > before {
			t.Fatalf("seb stream did not close on server (connections %d > %d)", s.hub.Connections(), before)
		}
	}
}

func TestSEBRelaunchFlagAndStaffPage(t *testing.T) {
	s := newSEBSite(t)
	if code, out := s.runPassword(s.asha, "password-one"); code != 201 {
		t.Fatalf("run password: %d %v", code, out)
	}
	first := s.browser()
	if r := s.login(first, "asha@college.edu", "password-one", sebMacUA); r.code != 200 {
		t.Fatalf("first login: %d %s", r.code, r.body)
	}
	closeStream := openSEBStream(t, s, first)

	// While the stream is open the staff page shows the run as live.
	page := func() map[string]any {
		t.Helper()
		code, out := s.owner.do("GET", fmt.Sprintf("/api/admin/contests/%d/seb", s.id), nil, "")
		if code != 200 {
			t.Fatalf("seb page: %d %v", code, out)
		}
		return out
	}
	run := page()["runs"].([]any)[0].(map[string]any)
	if run["live"] != true || run["last_seen_at"] == nil {
		t.Fatalf("live run on staff page: %v", run)
	}
	closeStream()

	// Heartbeats stop; past the grace the staff page shows the run is not live,
	// then the student signs in again during the exam.
	s.clock.set(s.clock.now().Add(seb.StreamGrace + 10*time.Second))
	if run = page()["runs"].([]any)[0].(map[string]any); run["live"] != false {
		t.Fatalf("run still reads live after stream closed and grace elapsed: %v", run)
	}
	if code, out := s.runPassword(s.asha, "password-two"); code != 201 {
		t.Fatalf("second run password: %d %v", code, out)
	}
	if r := s.login(s.browser(), "asha@college.edu", "password-two", sebMacUA); r.code != 200 {
		t.Fatalf("relaunch login: %d %s", r.code, r.body)
	}
	if got := s.flags(seb.FlagRelaunchNoPIN); got != 1 {
		t.Fatalf("seb_relaunch_no_pin flags = %d, want 1", got)
	}
	if got := s.flags(seb.FlagSecondLogin); got != 0 {
		t.Fatalf("a stopped stream raised seb_second_login: %d", got)
	}

	out := page()
	flags := out["flags"].([]any)
	if len(flags) != 1 {
		t.Fatalf("staff page flags = %v", flags)
	}
	f := flags[0].(map[string]any)
	if f["kind"] != seb.FlagRelaunchNoPIN || f["name"] != "Asha Rao" || f["state"] != "pending" {
		t.Fatalf("flag row: %v", f)
	}
	// The run that is not live yet has no last_seen_at and is not live.
	run = out["runs"].([]any)[0].(map[string]any)
	if run["live"] != false {
		t.Fatalf("new run without a stream reads live: %v", run)
	}

	// Review it once; a second review is refused; a student cannot review.
	path := fmt.Sprintf("/api/admin/contests/%d/seb/flags/%v/review", s.id, f["id"])
	body := map[string]any{"state": "declined", "reason": "Wi-Fi dropped in room 4, seen by staff"}
	if code, _ := s.asha.do("POST", path, body, s.srv.URL); code != 403 {
		t.Fatalf("student review: %d, want 403", code)
	}
	if code, _ := s.owner.do("POST", path, map[string]any{"state": "declined", "reason": "short"}, s.srv.URL); code != 400 {
		t.Fatalf("short reason: %d, want 400", code)
	}
	if code, out := s.owner.do("POST", path, body, s.srv.URL); code != 204 {
		t.Fatalf("review: %d %v", code, out)
	}
	if code, _ := s.owner.do("POST", path, body, s.srv.URL); code != 409 {
		t.Fatalf("second review: %d, want 409", code)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM contest_audit WHERE contest_id = ? AND action = 'exam_flag_reviewed'`, s.id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("review audit rows = %d, want 1", n)
	}
}
