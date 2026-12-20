package httpapi

import (
	"regexp"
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

func (s *sebSite) revealPIN(userEmail string) string {
	s.t.Helper()
	var uid int64
	if err := s.db.QueryRow(`SELECT id FROM users WHERE email = ?`, userEmail).Scan(&uid); err != nil {
		s.t.Fatal(err)
	}
	code, out := s.owner.do("POST", "/api/admin/contests/"+itoa(s.id)+"/seb/"+itoa(uid)+"/exit-pin/reveal", nil, s.srv.URL)
	pin, _ := out["pin"].(string)
	if code != 200 || pin == "" {
		s.t.Fatalf("reveal pin: %d %v", code, out)
	}
	return pin
}

func TestSEBExitCancelledKeepsPINAndCompletedRotatesIt(t *testing.T) {
	s := newSEBSite(t)
	b := s.examBrowser("asha@college.edu", "right-password", s.asha)
	pin := s.revealPIN("asha@college.edu")
	if !regexp.MustCompile(`^[0-9]{6}$`).MatchString(pin) {
		t.Fatalf("default pin %q is not 6 digits", pin)
	}
	if code, out := b.do("GET", "/api/contests/seb-exam/seb/exit", nil, ""); code != 200 || out["plain"] != false || out["state"] != "none" {
		t.Fatalf("info: %d %v", code, out)
	}
	// Wrong PIN: no quit URL.
	if code, out := b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": "000000"}, s.srv.URL); code != 403 || out["quit_url"] != nil {
		t.Fatalf("wrong pin: %d %v", code, out)
	}
	// Right PIN: quit URL, state pending, PIN rotated.
	code, out := b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": pin}, s.srv.URL)
	if q, _ := out["quit_url"].(string); code != 200 || !strings.HasSuffix(q, "/"+testQuitPath) {
		t.Fatalf("exit: %d %v", code, out)
	}
	if code, out := b.do("GET", "/api/contests/seb-exam/seb/exit", nil, ""); code != 200 || out["state"] != "pending" {
		t.Fatalf("pending: %d %v", code, out)
	}
	next := s.revealPIN("asha@college.edu")
	if next == pin {
		t.Fatal("PIN did not rotate after a PIN exit")
	}
	// Cancelled prompt: 91 seconds later the state reads none, and the new PIN works.
	s.at(s.start, 5+1.6)
	if code, out := b.do("GET", "/api/contests/seb-exam/seb/exit", nil, ""); code != 200 || out["state"] != "none" {
		t.Fatalf("after cancelled prompt: %d %v", code, out)
	}
	if code, out := b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": next}, s.srv.URL); code != 200 {
		t.Fatalf("exit with rotated pin after cancel: %d %v", code, out)
	}
	// Completed quit: a new run password login while pending uses the exit,
	// costs one reconnect and rotates the PIN again.
	before := s.revealPIN("asha@college.edu")
	s.examBrowser("asha@college.edu", "second-password", s.asha)
	var state string
	var used int
	if err := s.db.QueryRow(`SELECT exit_state, reconnects_used FROM seb_students WHERE contest_id = ?`, s.id).Scan(&state, &used); err != nil {
		t.Fatal(err)
	}
	if state != "consumed" || used != 1 {
		t.Fatalf("after completed quit: state %q reconnects %d", state, used)
	}
	if after := s.revealPIN("asha@college.edu"); after == before {
		t.Fatal("PIN did not rotate after a completed quit")
	}
}

func TestSEBExitPlainAfterTimeUp(t *testing.T) {
	s := newSEBSite(t)
	b := s.examBrowser("asha@college.edu", "right-password", s.asha)
	if code, out := b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": ""}, s.srv.URL); code != 403 {
		t.Fatalf("mid-exam exit with no pin: %d %v", code, out)
	}
	s.at(s.start, 60*24*30)
	code, out := b.do("GET", "/api/contests/seb-exam/seb/exit", nil, "")
	if code != 200 || out["plain"] != true {
		t.Fatalf("info after end: %d %v", code, out)
	}
	code, out = b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{}, s.srv.URL)
	if q, _ := out["quit_url"].(string); code != 200 || out["plain"] != true || q == "" {
		t.Fatalf("plain exit: %d %v", code, out)
	}
	var state string
	var used int
	if err := s.db.QueryRow(`SELECT exit_state, reconnects_used FROM seb_students WHERE contest_id = ?`, s.id).Scan(&state, &used); err != nil {
		t.Fatal(err)
	}
	if state != "none" || used != 0 {
		t.Fatalf("plain exit changed state: %q %d", state, used)
	}
}

func TestSEBExitPINGuessCapPersists(t *testing.T) {
	s := newSEBSite(t)
	b := s.examBrowser("asha@college.edu", "right-password", s.asha)
	pin := s.revealPIN("asha@college.edu")
	wrong := "999999"
	if pin == wrong {
		wrong = "888888"
	}
	for i := 0; i < 4; i++ {
		if code, _ := b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": wrong}, s.srv.URL); code != 403 {
			t.Fatalf("guess %d: %d, want 403", i+1, code)
		}
	}
	if code, out := b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": wrong}, s.srv.URL); code != 429 {
		t.Fatalf("fifth wrong guess: %d %v, want 429", code, out)
	}
	// Even the right PIN waits out the delay; the delay is in the row, so a
	// restarted server (a new Service on the same database) still enforces it.
	if code, _ := b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": pin}, s.srv.URL); code != 429 {
		t.Fatalf("right pin during delay: %d, want 429", code)
	}
	var blocked *int64
	if err := s.db.QueryRow(`SELECT pin_blocked_until FROM seb_students WHERE contest_id = ?`, s.id).Scan(&blocked); err != nil || blocked == nil {
		t.Fatalf("delay not stored in the row: %v %v", blocked, err)
	}
	s.at(s.start, 5+1.2)
	if code, out := b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": pin}, s.srv.URL); code != 200 {
		t.Fatalf("right pin after delay: %d %v", code, out)
	}
}

// The cap and its delay live in the database row. After a restart (fresh
// services and a fresh throttle on the same database file) the next attempt
// is still blocked, and the remaining delay is the stored one.
func TestSEBExitPINCapSurvivesRestart(t *testing.T) {
	s := newSEBSite(t)
	b := s.examBrowser("asha@college.edu", "right-password", s.asha)
	pin := s.revealPIN("asha@college.edu")
	wrong := "999999"
	if pin == wrong {
		wrong = "888888"
	}
	for i := 0; i < 5; i++ {
		b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": wrong}, s.srv.URL)
	}
	var before int64
	if err := s.db.QueryRow(`SELECT pin_blocked_until FROM seb_students WHERE contest_id = ?`, s.id).Scan(&before); err != nil || before == 0 {
		t.Fatalf("delay not stored: %d %v", before, err)
	}
	if _, err := s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	s.restart()
	if code, out := b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": pin}, s.srv.URL); code != 429 {
		t.Fatalf("right pin after restart, inside the delay: %d %v, want 429", code, out)
	}
	var after int64
	if err := s.db.QueryRow(`SELECT pin_blocked_until FROM seb_students WHERE contest_id = ?`, s.id).Scan(&after); err != nil || after != before {
		t.Fatalf("delay changed across the restart: %d to %d (%v)", before, after, err)
	}
	s.at(s.start, 5+1.2)
	if code, out := b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": pin}, s.srv.URL); code != 200 {
		t.Fatalf("right pin after the delay: %d %v", code, out)
	}
}

func TestSEBExitRevealClearsDelayAndOtherStudentsAreRefused(t *testing.T) {
	s := newSEBSite(t)
	b := s.examBrowser("asha@college.edu", "right-password", s.asha)
	for i := 0; i < 5; i++ {
		b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": "123450"}, s.srv.URL)
	}
	pin := s.revealPIN("asha@college.edu")
	if code, out := b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": pin}, s.srv.URL); code != 200 {
		t.Fatalf("after staff reveal: %d %v", code, out)
	}
	var uid int64
	if err := s.db.QueryRow(`SELECT id FROM users WHERE email = ?`, "asha@college.edu").Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if code, _ := s.asha.do("POST", "/api/admin/contests/"+itoa(s.id)+"/seb/"+itoa(uid)+"/exit-pin/reveal", nil, s.srv.URL); code != 403 {
		t.Fatalf("student reveal: %d, want 403", code)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM contest_audit WHERE contest_id = ? AND action = 'seb_exit_pin_reveal' AND details LIKE ?`, s.id, "%"+pin+"%").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("audit row holds the PIN")
	}
}
