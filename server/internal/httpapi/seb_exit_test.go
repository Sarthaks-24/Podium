package httpapi

import (
	"strings"
	"testing"
)

// examBrowser signs asha in to the exam through a run password, as SEB would.
func (s *sebSite) examBrowser(email, password string, who *browser) *browser {
	s.t.Helper()
	if code, out := s.runPassword(who, password); code != 201 {
		s.t.Fatalf("run password: %d %v", code, out)
	}
	b := s.browser()
	if r := s.login(b, email, password, sebMacUA); r.code != 200 {
		s.t.Fatalf("login: %d %s", r.code, r.body)
	}
	if code, out := b.do("POST", "/api/contests/seb-exam/start", map[string]any{"accept_honour": true}, s.srv.URL); code != 200 {
		s.t.Fatalf("start: %d %v", code, out)
	}
	return b
}

func TestSEBExitRefusedMidExamAndPlainAfterTimeUp(t *testing.T) {
	s := newSEBSite(t)
	b := s.examBrowser("asha@college.edu", "right-password", s.asha)
	code, out := b.do("GET", "/api/contests/seb-exam/seb/exit", nil, "")
	if code != 200 || out["plain"] != false || out["secrets_gone"] != false {
		t.Fatalf("info mid-exam: %d %v", code, out)
	}
	if _, hasState := out["state"]; hasState {
		t.Fatalf("info mid-exam still returned exit state: %v", out)
	}
	if _, hasBlocked := out["blocked_for_s"]; hasBlocked {
		t.Fatalf("info mid-exam still returned blocked_for_s: %v", out)
	}
	// Mid-exam exit is refused and never returns the quit URL.
	code, out = b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{}, s.srv.URL)
	errObj, _ := out["error"].(map[string]any)
	if code != 403 || errObj["code"] != "exam_not_over" || out["quit_url"] != nil {
		t.Fatalf("mid-exam exit: %d %v", code, out)
	}
	// After time is up, plain exit returns the quit URL and costs no reconnect.
	s.at(s.start, 60*24*30)
	code, out = b.do("GET", "/api/contests/seb-exam/seb/exit", nil, "")
	if code != 200 || out["plain"] != true {
		t.Fatalf("info after end: %d %v", code, out)
	}
	code, out = b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{}, s.srv.URL)
	if q, _ := out["quit_url"].(string); code != 200 || out["plain"] != true || !strings.HasSuffix(q, "/"+testQuitPath) {
		t.Fatalf("plain exit: %d %v", code, out)
	}
	var used int
	if err := s.db.QueryRow(`SELECT reconnects_used FROM seb_students WHERE contest_id = ?`, s.id).Scan(&used); err != nil {
		t.Fatal(err)
	}
	if used != 0 {
		t.Fatalf("plain exit changed reconnects_used: %d", used)
	}
}

func TestSEBExitPlainAfterEarlyEnd(t *testing.T) {
	s := newSEBSite(t)
	b := s.examBrowser("asha@college.edu", "right-password", s.asha)
	if _, err := s.db.Exec(`UPDATE contest_starts SET ended_early_at = ? WHERE contest_id = ? AND user_id = ?`,
		s.clock.now().UnixMilli(), s.id, s.asha.userID()); err != nil {
		t.Fatal(err)
	}
	code, out := b.do("GET", "/api/contests/seb-exam/seb/exit", nil, "")
	if code != 200 || out["plain"] != true {
		t.Fatalf("info after early end: %d %v", code, out)
	}
	code, out = b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{}, s.srv.URL)
	if q, _ := out["quit_url"].(string); code != 200 || out["plain"] != true || !strings.HasSuffix(q, "/"+testQuitPath) {
		t.Fatalf("plain exit after early end: %d %v", code, out)
	}
}

func TestSEBExitPINRevealRouteRemoved(t *testing.T) {
	s := newSEBSite(t)
	s.examBrowser("asha@college.edu", "right-password", s.asha)
	uid := itoa(s.asha.userID())
	if code, _ := s.owner.do("POST", "/api/admin/contests/"+itoa(s.id)+"/seb/"+uid+"/exit-pin/reveal", nil, s.srv.URL); code != 404 {
		t.Fatalf("removed exit-pin reveal route answered %d, want 404", code)
	}
}
