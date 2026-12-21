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

func TestSEBExitBannedStudentMidExamGetsNoQuitURL(t *testing.T) {
	s := newSEBSite(t)
	b := s.examBrowser("asha@college.edu", "right-password", s.asha)
	code, out := s.owner.do("POST", "/api/admin/bans", map[string]any{
		"email":      "asha@college.edu",
		"scope":      "contest",
		"contest_id": s.id,
		"reason":     "Copied code during the exam",
	}, s.srv.URL)
	if code != 201 {
		t.Fatalf("ban asha: %d %v", code, out)
	}
	code, out = b.do("GET", "/api/contests/seb-exam/seb/exit", nil, "")
	if code != 200 || out["plain"] != false {
		t.Fatalf("banned info mid-exam: %d %v", code, out)
	}
	code, out = b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{}, s.srv.URL)
	errObj, _ := out["error"].(map[string]any)
	if code != 403 || errObj["code"] != "exam_not_over" || out["quit_url"] != nil {
		t.Fatalf("banned exit mid-exam: %d %v", code, out)
	}
}

func TestSEBExitRefusesNormalBrowserWaivedAndNonParticipants(t *testing.T) {
	s := newSEBSite(t)
	if code, out := s.owner.do("POST", "/api/admin/people", map[string]any{"email": "viewer@college.edu", "role": "organiser"}, s.srv.URL); code >= 300 {
		t.Fatalf("grant organiser: %d %v", code, out)
	}
	viewer := s.signedIn("viewer@college.edu", "Viewer")
	// Restrict the contest to invited students and invite only asha.
	if _, err := s.db.Exec(`UPDATE contests SET audience = 'invited' WHERE id = ?`, s.id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO contest_invites (contest_id, user_id, invited_by, invited_at) VALUES (?, ?, ?, ?)`,
		s.id, s.asha.userID(), s.owner.userID(), s.clock.now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	// Grant asha a browser-mode waiver: waived students still never receive quit_url.
	uid := itoa(s.asha.userID())
	if code, out := s.owner.do("PUT", "/api/admin/contests/"+itoa(s.id)+"/seb/"+uid+"/browser-mode",
		map[string]any{"browser_mode": true, "reason": "Waived student test"}, s.srv.URL); code != 204 && code != 200 {
		t.Fatalf("waiver: %d %v", code, out)
	}

	// Move past the contest end so requireSEB lets normal browsers through to the handler.
	s.at(s.start, 60*24*30)

	// Unscoped (normal browser) session, even for an invited and waived participant: 403 seb_required.
	for _, method := range []string{"GET", "POST"} {
		code, out := s.asha.do(method, "/api/contests/seb-exam/seb/exit", map[string]any{}, s.srv.URL)
		errObj, _ := out["error"].(map[string]any)
		if code != 403 || errObj["code"] != "seb_required" || out["quit_url"] != nil {
			t.Fatalf("normal browser %s after end: %d %v", method, code, out)
		}
	}

	// Uninvited student, view-only organiser, and contest manager: 404 not_found.
	for name, who := range map[string]*browser{"uninvited": s.ravi, "view-only": viewer, "owner": s.owner} {
		for _, method := range []string{"GET", "POST"} {
			code, out := who.do(method, "/api/contests/seb-exam/seb/exit", map[string]any{}, s.srv.URL)
			if code != 404 || out["quit_url"] != nil {
				t.Fatalf("%s %s after end: %d %v, want 404", name, method, code, out)
			}
		}
	}
}

func TestSEBExitWithClearedSecrets(t *testing.T) {
	s := newSEBSite(t)
	b := s.examBrowser("asha@college.edu", "right-password", s.asha)
	s.at(s.start, 60*24*30)
	if _, err := s.db.Exec(`UPDATE contests SET seb_master_code = NULL, seb_quit_path = NULL WHERE id = ?`, s.id); err != nil {
		t.Fatal(err)
	}
	code, out := b.do("GET", "/api/contests/seb-exam/seb/exit", nil, "")
	if code != 200 || out["plain"] != true || out["secrets_gone"] != true {
		t.Fatalf("cleared secrets info: %d %v", code, out)
	}
	code, out = b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{}, s.srv.URL)
	errObj, _ := out["error"].(map[string]any)
	if code != 409 || errObj["code"] != "seb_secret_cleared" || out["quit_url"] != nil {
		t.Fatalf("cleared secrets exit: %d %v", code, out)
	}
}

func TestSEBFinishExamUnlocksPlainExit(t *testing.T) {
	s := newSEBSite(t)
	b := s.examBrowser("asha@college.edu", "right-password", s.asha)

	// Start the exam inside SEB.
	code, out := b.do("POST", "/api/contests/seb-exam/start", map[string]any{"accept_honour": true}, s.srv.URL)
	if code != 200 {
		t.Fatalf("start inside SEB: %d %v", code, out)
	}

	// Mid-exam: plain exit is false and POST /seb/exit is refused with no quit_url.
	code, out = b.do("GET", "/api/contests/seb-exam/seb/exit", nil, "")
	if code != 200 || out["plain"] != false {
		t.Fatalf("mid-exam exit info: %d %v", code, out)
	}
	code, out = b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{}, s.srv.URL)
	if code != 403 || out["quit_url"] != nil {
		t.Fatalf("mid-exam POST exit: %d %v", code, out)
	}

	// Normal browser cannot call finish on a SEB-required contest.
	code, out = s.asha.do("POST", "/api/contests/seb-exam/exam/finish", map[string]any{}, s.srv.URL)
	if code != 403 {
		t.Fatalf("normal browser finish: %d %v, want 403", code, out)
	}

	// Scoped SEB session finishes the exam -> unlocks plain exit and quit_url.
	code, out = b.do("POST", "/api/contests/seb-exam/exam/finish", map[string]any{}, s.srv.URL)
	if code != 200 || out["ended"] != true || out["finished"] != true {
		t.Fatalf("SEB finish: %d %v", code, out)
	}
	code, out = b.do("GET", "/api/contests/seb-exam/seb/exit", nil, "")
	if code != 200 || out["plain"] != true {
		t.Fatalf("post-finish exit info: %d %v", code, out)
	}
	code, out = b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{}, s.srv.URL)
	if code != 200 || out["plain"] != true || out["quit_url"] == nil || out["quit_url"] == "" {
		t.Fatalf("post-finish POST exit: %d %v", code, out)
	}
}
