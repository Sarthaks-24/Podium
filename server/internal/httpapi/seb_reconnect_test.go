package httpapi

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/seb"
)

func (s *sebSite) reconnects() (used, limit int) {
	s.t.Helper()
	if err := s.db.QueryRow(`SELECT reconnects_used, reconnect_limit FROM seb_students WHERE contest_id = ?`, s.id).Scan(&used, &limit); err != nil {
		s.t.Fatal(err)
	}
	return used, limit
}

// crash signs asha in with a fresh run password after her stream stopped, as
// a crash or kill would, and returns the login reply.
func (s *sebSite) relaunch(password string) sebReply {
	s.t.Helper()
	if code, out := s.runPassword(s.asha, password); code != 201 {
		s.t.Fatalf("run password: %d %v", code, out)
	}
	return s.login(s.browser(), "asha@college.edu", password, sebMacUA)
}

func (s *sebSite) firstRun(password string) {
	s.t.Helper()
	if code, out := s.runPassword(s.asha, password); code != 201 {
		s.t.Fatalf("run password: %d %v", code, out)
	}
	b := s.browser()
	if r := s.login(b, "asha@college.edu", password, sebMacUA); r.code != 200 {
		s.t.Fatalf("login: %d %s", r.code, r.body)
	}
	openSEBStream(s.t, s, b)()
}

func TestSEBWifiDropAndFailedQuitCostNoReconnect(t *testing.T) {
	s := newSEBSite(t)
	b := s.examBrowser("asha@college.edu", "right-password", s.asha)
	openSEBStream(t, s, b)()
	// The stream stops for ten minutes, then the same window comes back: no sign-in happens.
	s.clock.set(s.clock.now().Add(10 * time.Minute))
	// A right PIN starts a pending exit, but the quit navigation fails and nothing signs in again.
	pin := s.revealPIN("asha@college.edu")
	if code, out := b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": pin}, s.srv.URL); code != 200 {
		t.Fatalf("exit: %d %v", code, out)
	}
	s.clock.set(s.clock.now().Add(2 * time.Minute))
	if used, _ := s.reconnects(); used != 0 {
		t.Fatalf("reconnects used = %d, want 0", used)
	}
}

func TestSEBCrashRelaunchCostsOneAndLimitIsEnforced(t *testing.T) {
	s := newSEBSite(t)
	s.firstRun("password-1")
	for i, want := range []int{1, 2} {
		s.clock.set(s.clock.now().Add(seb.StreamGrace + 10*time.Second))
		pw := fmt.Sprintf("password-r%d", i)
		if r := s.relaunch(pw); r.code != 200 {
			t.Fatalf("relaunch %d: %d %s", i, r.code, r.body)
		}
		if used, _ := s.reconnects(); used != want {
			t.Fatalf("after relaunch %d used = %d, want %d", i, used, want)
		}
		// Open and close a stream so the next relaunch sees a stopped session.
		last := s.browser()
		if r := s.login(last, "asha@college.edu", pw, sebMacUA); r.code == 200 {
			t.Fatalf("a spent run password signed in again")
		}
	}
	if got := s.flags(seb.FlagRelaunchNoPIN); got != 2 {
		t.Fatalf("seb_relaunch_no_pin flags = %d, want 2", got)
	}
	// The third relaunch is refused and leaves the run password usable.
	s.clock.set(s.clock.now().Add(seb.StreamGrace + 10*time.Second))
	r := s.relaunch("password-r3")
	if r.code != 403 || !strings.Contains(r.body, "reconnects_used") || !strings.Contains(r.body, "Ask room staff") {
		t.Fatalf("third relaunch: %d %s", r.code, r.body)
	}
	if used, limit := s.reconnects(); used != 2 || limit != 2 {
		t.Fatalf("used %d limit %d", used, limit)
	}
	// Staff give one more; the same run password now works.
	asha := s.asha.userID()
	path := fmt.Sprintf("/api/admin/contests/%d/seb/%d/reconnects/raise", s.id, asha)
	if code, _ := s.asha.do("POST", path, nil, s.srv.URL); code != 403 {
		t.Fatalf("student raise: %d, want 403", code)
	}
	if code, out := s.owner.do("POST", path, nil, s.srv.URL); code != 200 || out["reconnect_limit"] != float64(3) {
		t.Fatalf("raise: %d %v", code, out)
	}
	if r := s.login(s.browser(), "asha@college.edu", "password-r3", sebMacUA); r.code != 200 {
		t.Fatalf("relaunch after raise: %d %s", r.code, r.body)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM contest_audit WHERE contest_id = ? AND action = 'seb_reconnect_raise'`, s.id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("raise audit rows = %d, want 1", n)
	}
}

func TestSEBRelaunchAfterServerRestartCostsNothing(t *testing.T) {
	s := newSEBSite(t)
	s.firstRun("password-1")
	s.clock.set(s.clock.now().Add(10 * time.Minute))
	s.restart()
	if r := s.relaunch("password-2"); r.code != 200 {
		t.Fatalf("relaunch: %d %s", r.code, r.body)
	}
	if used, _ := s.reconnects(); used != 0 {
		t.Fatalf("outage relaunch used = %d, want 0", used)
	}
	if got := s.flags(seb.FlagRelaunchNoPIN); got != 1 {
		t.Fatalf("outage relaunch flags = %d, want 1", got)
	}
}

func TestSEBPINExitRelaunchCostsOneAndRaisesNoFlag(t *testing.T) {
	s := newSEBSite(t)
	b := s.examBrowser("asha@college.edu", "right-password", s.asha)
	pin := s.revealPIN("asha@college.edu")
	if code, out := b.do("POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": pin}, s.srv.URL); code != 200 {
		t.Fatalf("exit: %d %v", code, out)
	}
	if r := s.relaunch("second-password"); r.code != 200 {
		t.Fatalf("relaunch: %d %s", r.code, r.body)
	}
	if used, _ := s.reconnects(); used != 1 {
		t.Fatalf("used = %d, want 1", used)
	}
	if got := s.flags(seb.FlagRelaunchNoPIN); got != 0 {
		t.Fatalf("a PIN exit raised %d relaunch flags", got)
	}
}

func TestSEBRelaunchFlagFollowsFlagPolicy(t *testing.T) {
	s := newSEBSite(t)
	s.firstRun("password-1")
	s.clock.set(s.clock.now().Add(seb.StreamGrace + 10*time.Second))
	if r := s.relaunch("password-2"); r.code != 200 {
		t.Fatalf("relaunch: %d", r.code)
	}
	var state string
	if err := s.db.QueryRow(`SELECT state FROM seb_flags WHERE contest_id = ? AND kind = ?`, s.id, seb.FlagRelaunchNoPIN).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "pending" {
		t.Fatalf("default policy flag state = %q, want pending", state)
	}
	code, out := s.owner.do("GET", fmt.Sprintf("/api/admin/contests/%d/seb", s.id), nil, "")
	if code != 200 || len(out["flags"].([]any)) != 1 {
		t.Fatalf("flag list: %d %v", code, out["flags"])
	}
	run := out["runs"].([]any)[0].(map[string]any)
	if run["reconnects_used"] != float64(1) || run["reconnect_limit"] != float64(2) {
		t.Fatalf("run reconnects: %v", run)
	}
}

func TestSEBOrganiserSheet(t *testing.T) {
	s := newSEBSite(t)
	path := fmt.Sprintf("/api/admin/contests/%d/seb/sheet", s.id)
	if code, _ := s.asha.do("POST", path, nil, s.srv.URL); code != 403 {
		t.Fatalf("student sheet: %d, want 403", code)
	}
	code, out := s.owner.do("POST", path, nil, s.srv.URL)
	if code != 200 || out["master_code"] != testMasterCode || out["title"] == "" {
		t.Fatalf("sheet: %d %v", code, out)
	}
	var n int
	var details string
	if err := s.db.QueryRow(`SELECT count(*), coalesce(max(details), '') FROM contest_audit WHERE contest_id = ? AND action = 'seb_sheet_open'`, s.id).Scan(&n, &details); err != nil {
		t.Fatal(err)
	}
	if n != 1 || strings.Contains(details, testMasterCode) {
		t.Fatalf("sheet audit rows = %d details %q", n, details)
	}
	if strings.Contains(s.logs.String(), testMasterCode) {
		t.Fatal("the master code reached the log")
	}
}

func TestSEBMissingHeaderStudentReachesProblemInTwoClicks(t *testing.T) {
	s := newSEBSite(t)
	if code, out := s.runPassword(s.asha, "right-password"); code != 201 {
		t.Fatalf("run password: %d %v", code, out)
	}
	b := s.browser()
	// A request with no Config Key header signs in but is marked unverified.
	if r := s.call(b, "POST", sebLoginPath, map[string]any{"email": "asha@college.edu", "password": "right-password"}, sebMacUA, ""); r.code != 200 {
		t.Fatalf("login with no header: %d %s", r.code, r.body)
	}
	code, out := s.owner.do("GET", fmt.Sprintf("/api/admin/contests/%d/seb", s.id), nil, "")
	if code != 200 || out["key_unverified"] != float64(1) {
		t.Fatalf("staff page: %d key_unverified=%v", code, out["key_unverified"])
	}
	// Click 1: staff switch asha to browser mode. Click 2 is her own start.
	path := fmt.Sprintf("/api/admin/contests/%d/seb/%d/browser-mode", s.id, s.asha.userID())
	if code, out := s.owner.do("PUT", path, map[string]any{"browser_mode": true, "reason": "SEB sent no key header"}, s.srv.URL); code != 204 && code != 200 {
		t.Fatalf("browser mode: %d %v", code, out)
	}
	if code, out := s.asha.do("POST", "/api/contests/seb-exam/start", map[string]any{"accept_honour": true}, s.srv.URL); code != 200 {
		t.Fatalf("start in browser: %d %v", code, out)
	}
}

func TestSEBRevealsWriteAuditRows(t *testing.T) {
	s := newSEBSite(t)
	if code, out := s.runPassword(s.asha, "right-password"); code != 201 {
		t.Fatalf("run password: %d %v", code, out)
	}
	base := fmt.Sprintf("/api/admin/contests/%d/seb", s.id)
	uid := s.asha.userID()
	b := s.browser()
	if r := s.login(b, "asha@college.edu", "right-password", sebMacUA); r.code != 200 {
		t.Fatalf("login: %d", r.code)
	}
	if code, out := s.owner.do("POST", base+"/master-code", nil, s.srv.URL); code != 200 {
		t.Fatalf("master: %d %v", code, out)
	}
	s.revealPIN("asha@college.edu")
	if code, _ := s.runPassword(s.asha, "another-password"); code != 201 {
		t.Fatalf("second run password: %d", code)
	}
	if code, out := s.owner.do("POST", fmt.Sprintf("%s/%d/run-password/reveal", base, uid), nil, s.srv.URL); code != 200 {
		t.Fatalf("run reveal: %d %v", code, out)
	}
	for _, action := range []string{"seb_master_reveal", "seb_exit_pin_reveal", "seb_run_password_reveal"} {
		var n int
		var details string
		if err := s.db.QueryRow(`SELECT count(*), coalesce(max(details), '') FROM contest_audit WHERE contest_id = ? AND action = ?`, s.id, action).Scan(&n, &details); err != nil {
			t.Fatal(err)
		}
		if n != 1 || strings.Contains(details, testMasterCode) || strings.Contains(details, "another-password") {
			t.Errorf("%s: %d rows, details %q", action, n, details)
		}
	}
}

// A relaunch whose earlier session row is gone (expired or signed out, so
// seb_runs.session_id is NULL) still costs a reconnect and raises the flag.
func TestSEBRelaunchAfterSessionExpiredCostsOne(t *testing.T) {
	s := newSEBSite(t)
	s.firstRun("password-1")
	if _, err := s.db.Exec(`UPDATE seb_runs SET session_id = NULL WHERE contest_id = ?`, s.id); err != nil {
		t.Fatal(err)
	}
	s.clock.set(s.clock.now().Add(seb.StreamGrace + 10*time.Second))
	if r := s.relaunch("password-r1"); r.code != 200 {
		t.Fatalf("relaunch: %d %s", r.code, r.body)
	}
	if used, _ := s.reconnects(); used != 1 {
		t.Fatalf("used = %d, want 1", used)
	}
	if got := s.flags(seb.FlagRelaunchNoPIN); got != 1 {
		t.Fatalf("seb_relaunch_no_pin flags = %d, want 1", got)
	}
}
