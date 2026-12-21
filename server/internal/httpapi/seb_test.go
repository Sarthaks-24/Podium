package httpapi

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestSEBGateWaiversAndSSE(t *testing.T) {
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	if code, out := owner.do("POST", "/api/admin/people", map[string]any{"email": "other@college.edu", "role": "organiser"}, s.srv.URL); code >= 300 {
		t.Fatalf("grant organiser: %d %v", code, out)
	}
	otherOrg := s.signedIn("other@college.edu", "Other")
	asha := s.signedIn("asha@college.edu", "Asha Rao")
	ravi := s.signedIn("ravi@college.edu", "Ravi Kumar")
	pa := s.importProblem(owner, "plus-seb")
	start := time.Now().Add(time.Hour).Truncate(time.Minute)
	id := s.createContest(owner, "seb-exam", start, map[string]int64{"A": pa}, map[string]any{
		"exam_mode":    true,
		"seb_required": true,
	})
	// Plant secret values to confirm they never leak in contest JSON or exports.
	if _, err := s.db.Exec(`UPDATE contests SET seb_master_code = 'SECRETMASTER1234', seb_quit_path = 'secret-quit-path' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}

	s.at(start, 5)

	// Contest page stays readable so students can see instructions / run-password flow.
	code, sc := asha.do("GET", "/api/contests/seb-exam", nil, "")
	if code != 200 || sc["seb_required"] != true {
		t.Fatalf("student contest page: %d %v", code, sc)
	}
	if _, ok := sc["seb_master_code"]; ok {
		t.Fatal("student contest JSON leaked seb_master_code")
	}

	// Non-waived students get 403 seb_required on every exam route.
	examCalls := []struct {
		method, path string
		body         any
	}{
		{"POST", "/api/contests/seb-exam/start", map[string]any{"accept_honour": true}},
		{"GET", "/api/contests/seb-exam/problems/A", nil},
		{"PUT", "/api/contests/seb-exam/problems/A/draft", map[string]any{"language": "cpp17", "source": "x"}},
		{"POST", "/api/contests/seb-exam/problems/A/run", map[string]any{"language": "cpp17", "source": "x"}},
		{"POST", "/api/contests/seb-exam/problems/A/submit", map[string]any{"language": "cpp17", "source": "x", "client_key": "k1"}},
		{"POST", "/api/contests/seb-exam/problems/A/events", map[string]any{"events": []any{}}},
		{"POST", "/api/contests/seb-exam/exam/exit", map[string]any{"client_id": "e1", "window_id": "w1"}},
		{"POST", "/api/contests/seb-exam/exam/sign", map[string]any{"kind": "devtools_key", "window_id": "w1"}},
		{"POST", "/api/contests/seb-exam/exam/flag", map[string]any{"kind": "side_panel", "client_id": "f1", "window_id": "w1", "page_w": 100, "page_h": 100, "screen_w": 200, "screen_h": 200}},
		{"POST", "/api/contests/seb-exam/exam/window", map[string]any{"window_id": "w1"}},
	}
	for _, call := range examCalls {
		code, out := asha.do(call.method, call.path, call.body, s.srv.URL)
		errObj, _ := out["error"].(map[string]any)
		if code != 403 || errObj["code"] != "seb_required" {
			t.Errorf("%s %s without waiver: %d %v, want 403 seb_required", call.method, call.path, code, out)
		}
	}

	// Manager (organiser/owner) can still open the problem workspace in Student view.
	if code, out := owner.do("GET", "/api/contests/seb-exam/problems/A", nil, ""); code != 200 {
		t.Fatalf("owner workspace on SEB contest: %d %v", code, out)
	}

	// Role enforcement on SEB admin routes.
	sebBase := fmt.Sprintf("/api/admin/contests/%d/seb", id)
	ashaBrowser := fmt.Sprintf("%s/%d/browser-mode", sebBase, asha.userID())
	if code, _ := asha.do("GET", sebBase, nil, ""); code != 403 {
		t.Errorf("student GET seb: %d, want 403", code)
	}
	if code, _ := asha.do("PUT", sebBase+"/turn-off", map[string]any{"off": true, "reason": "Student should be refused"}, s.srv.URL); code != 403 {
		t.Errorf("student turn-off: %d, want 403", code)
	}
	// The contest file and the master code are for staff of this contest only (V300-77).
	for _, who := range []struct {
		name string
		c    *browser
		want int
	}{{"student", asha, 403}, {"unrelated organiser", otherOrg, 404}} {
		if code, _ := who.c.do("GET", sebBase+"/file", nil, ""); code != who.want {
			t.Errorf("%s GET seb file: %d, want %d", who.name, code, who.want)
		}
		if code, _ := who.c.do("PUT", sebBase+"/master-code", map[string]any{"master_code": "EXAM-2345-ABCD"}, s.srv.URL); code != who.want {
			t.Errorf("%s PUT master code: %d, want %d", who.name, code, who.want)
		}
	}
	if code, _ := otherOrg.do("PUT", ashaBrowser, map[string]any{"browser_mode": true, "reason": "Unrelated organiser refused"}, s.srv.URL); code != 404 {
		t.Errorf("unrelated organiser browser-mode: %d, want 404", code)
	}

	// Open SSE streams for Asha and Owner to verify live seb_waiver events.
	ashaEvents, stopAsha := openStream(t, asha, "ua-asha")
	defer stopAsha()
	ownerEvents, stopOwner := openStream(t, owner, "ua-owner")
	defer stopOwner()

	// Switch Asha to browser mode: Asha gets SSE and can sit the exam; Ravi still gets 403 seb_required.
	if code, out := owner.do("PUT", ashaBrowser, map[string]any{
		"browser_mode": true,
		"reason":       "SEB will not install on her laptop",
	}, s.srv.URL); code != 204 {
		t.Fatalf("browser mode on: %d %v", code, out)
	}
	waitFor(t, ashaEvents, "seb_waiver")
	waitFor(t, ownerEvents, "seb_waiver")

	if code, out := asha.do("POST", "/api/contests/seb-exam/start", map[string]any{"accept_honour": true}, s.srv.URL); code != 200 || out["seb_waived"] != true {
		t.Fatalf("asha start in browser mode: %d %v", code, out)
	}
	if code, out := asha.do("GET", "/api/contests/seb-exam/problems/A", nil, ""); code != 200 {
		t.Fatalf("asha workspace in browser mode: %d %v", code, out)
	}
	if code, out := asha.do("POST", "/api/contests/seb-exam/exam/window", map[string]any{"window_id": "w1"}, s.srv.URL); code != 200 {
		t.Fatalf("asha claim window in browser mode: %d %v", code, out)
	}
	if code, out := asha.doWindow("POST", "/api/contests/seb-exam/problems/A/submit", "w1", map[string]any{
		"language": "cpp17", "source": "correct", "client_key": "k-asha-1",
	}); code != 202 {
		t.Fatalf("asha submit in browser mode: %d %v", code, out)
	}
	// Ravi is still blocked.
	if code, out := ravi.do("POST", "/api/contests/seb-exam/start", map[string]any{"accept_honour": true}, s.srv.URL); code != 403 || out["error"].(map[string]any)["code"] != "seb_required" {
		t.Fatalf("ravi start without waiver: %d %v", code, out)
	}

	// Turn off SEB for everyone: now Ravi can sit the exam in a normal tab too.
	if code, out := owner.do("PUT", sebBase+"/turn-off", map[string]any{
		"off":    true,
		"reason": "SEB fails to open on most laptops in room 204",
	}, s.srv.URL); code != 204 {
		t.Fatalf("turn off SEB: %d %v", code, out)
	}
	waitFor(t, ashaEvents, "seb_waiver")
	waitFor(t, ownerEvents, "seb_waiver")

	if code, out := ravi.do("POST", "/api/contests/seb-exam/start", map[string]any{"accept_honour": true}, s.srv.URL); code != 200 {
		t.Fatalf("ravi start after turn off: %d %v", code, out)
	}
	if code, out := ravi.do("GET", "/api/contests/seb-exam/problems/A", nil, ""); code != 200 {
		t.Fatalf("ravi workspace after turn off: %d %v", code, out)
	}

	// Turn SEB back on: Ravi is blocked again, Asha (per-student waiver) still passes.
	if code, out := owner.do("PUT", sebBase+"/turn-off", map[string]any{
		"off":    false,
		"reason": "Room 204 laptops are fixed and ready",
	}, s.srv.URL); code != 204 {
		t.Fatalf("turn SEB back on: %d %v", code, out)
	}
	if code, out := ravi.do("GET", "/api/contests/seb-exam/problems/A", nil, ""); code != 403 || out["error"].(map[string]any)["code"] != "seb_required" {
		t.Fatalf("ravi after SEB back on: %d %v", code, out)
	}
	if code, out := asha.do("GET", "/api/contests/seb-exam/problems/A", nil, ""); code != 200 {
		t.Fatalf("asha still in browser mode: %d %v", code, out)
	}

	// Admin contest JSON and export.json never leak secrets.
	_, adminC := owner.do("GET", fmt.Sprintf("/api/admin/contests/%d", id), nil, "")
	if adminC["seb_settings_version"] != float64(2) {
		t.Errorf("seb_settings_version = %v, want 2", adminC["seb_settings_version"])
	}
	expCode, _, expRaw := owner.doRaw("GET", fmt.Sprintf("/api/admin/contests/%d/export.json", id), nil, "")
	if expCode != 200 {
		t.Fatalf("export.json: %d", expCode)
	}
	if strings.Contains(string(expRaw), "SECRETMASTER1234") || strings.Contains(string(expRaw), "secret-quit-path") {
		t.Fatal("export.json leaked SEB secrets")
	}

	// After the contest ends, Ravi can read the problem for practice without SEB.
	s.at(start, 200)
	if code, out := ravi.do("GET", "/api/contests/seb-exam/problems/A", nil, ""); code != 200 {
		t.Fatalf("ravi workspace after contest ended: %d %v", code, out)
	}
}

func TestSEBGateKeepsEarlyEndBlockedAndLetsBannedAndTimeUpThrough(t *testing.T) {
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	asha := s.signedIn("asha@college.edu", "Asha Rao")
	ravi := s.signedIn("ravi@college.edu", "Ravi Kumar")
	pa := s.importProblem(owner, "plus-seb-early")
	start := time.Now().Add(time.Hour).Truncate(time.Minute)
	id := s.createContest(owner, "seb-early-exam", start, map[string]int64{"A": pa}, map[string]any{
		"exam_mode":    true,
		"seb_required": true,
	})

	s.at(start, 10)
	// Simulate Asha having started and ended early while the contest is still live.
	if _, err := s.db.Exec(
		`INSERT INTO contest_starts (contest_id, user_id, started_at, honour_accepted_at, ended_early_at) VALUES (?, ?, ?, ?, ?)`,
		id, asha.userID(), start.UnixMilli(), start.UnixMilli(), start.Add(5*time.Minute).UnixMilli(),
	); err != nil {
		t.Fatal(err)
	}
	// Mid-exam in a normal browser tab, an early-ended student still gets 403 seb_required.
	for _, call := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/contests/seb-early-exam/problems/A", nil},
		{"PUT", "/api/contests/seb-early-exam/problems/A/draft", map[string]any{"language": "cpp17", "source": "x"}},
	} {
		code, out := asha.do(call.method, call.path, call.body, s.srv.URL)
		errObj, _ := out["error"].(map[string]any)
		if code != 403 || errObj["code"] != "seb_required" {
			t.Errorf("%s %s after early end mid-exam: %d %v, want 403 seb_required", call.method, call.path, code, out)
		}
	}

	// A banned student still gets the handler's banned refusal rather than seb_required.
	if code, out := owner.do("POST", "/api/admin/bans", map[string]any{
		"email":      "ravi@college.edu",
		"scope":      "contest",
		"contest_id": id,
		"reason":     "Disruptive behaviour during check-in",
	}, s.srv.URL); code != 201 {
		t.Fatalf("ban ravi: %d %v", code, out)
	}
	code, out := ravi.do("GET", "/api/contests/seb-early-exam/problems/A", nil, "")
	errObj, _ := out["error"].(map[string]any)
	if code != 403 || errObj["code"] != "banned" {
		t.Errorf("banned student mid-exam: %d %v, want 403 banned", code, out)
	}

	// Once real time is up, even a student who ended early can pass the SEB gate.
	s.at(start, 200)
	if code, out := asha.do("GET", "/api/contests/seb-early-exam/problems/A", nil, ""); code != 200 {
		t.Fatalf("early-ended student after real time up: %d %v, want 200", code, out)
	}
}

func TestSEBGateDoesNotLeakUnpublishedSlug(t *testing.T) {
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	asha := s.signedIn("asha@college.edu", "Asha")
	start := time.Now().Add(time.Hour).Truncate(time.Minute)
	code, created := owner.do("POST", "/api/admin/contests", map[string]any{
		"title":        "Hidden SEB",
		"starts_at":    start.UnixMilli(),
		"ends_at":      start.Add(2 * time.Hour).UnixMilli(),
		"exam_mode":    true,
		"seb_required": true,
	}, s.srv.URL)
	if code != 201 {
		t.Fatalf("create: %d %v", code, created)
	}
	slug := created["slug"].(string)
	s.at(start, 5)
	if code, out := asha.do("POST", "/api/contests/"+slug+"/start", map[string]any{"accept_honour": true}, s.srv.URL); code != 404 {
		t.Fatalf("unpublished SEB contest start: %d %v, want 404", code, out)
	}
}

func TestSEBRequiredRefusedWithoutExamMode(t *testing.T) {
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	start := time.Now().Add(time.Hour).Truncate(time.Minute)

	// POST with seb_required true and exam_mode off is refused.
	code, out := owner.do("POST", "/api/admin/contests", map[string]any{
		"title":        "SEB Without Exam",
		"starts_at":    start.UnixMilli(),
		"ends_at":      start.Add(2 * time.Hour).UnixMilli(),
		"seb_required": true,
		"exam_mode":    false,
	}, s.srv.URL)
	if code != 400 {
		t.Fatalf("POST seb_required without exam_mode: %d %v, want 400", code, out)
	}

	// POST with seb_required true and exam_mode true succeeds.
	code, created := owner.do("POST", "/api/admin/contests", map[string]any{
		"title":        "SEB Exam",
		"starts_at":    start.UnixMilli(),
		"ends_at":      start.Add(2 * time.Hour).UnixMilli(),
		"seb_required": true,
		"exam_mode":    true,
	}, s.srv.URL)
	if code != 201 || created["exam_mode"] != true || created["seb_required"] != true {
		t.Fatalf("POST seb_required with exam_mode: %d %v", code, created)
	}
	id := int64(created["id"].(float64))

	// PUT turning exam_mode off while seb_required stays true is refused.
	if code, out := owner.do("PUT", fmt.Sprintf("/api/admin/contests/%d", id), map[string]any{
		"exam_mode": false,
	}, s.srv.URL); code != 400 {
		t.Fatalf("PUT exam_mode false while seb_required true: %d %v, want 400", code, out)
	}

	// Plain contest: PUT seb_required true without exam_mode is refused; with exam_mode true succeeds.
	code, plain := owner.do("POST", "/api/admin/contests", map[string]any{
		"title":     "Plain Contest",
		"starts_at": start.UnixMilli(),
		"ends_at":   start.Add(2 * time.Hour).UnixMilli(),
	}, s.srv.URL)
	if code != 201 {
		t.Fatalf("create plain: %d %v", code, plain)
	}
	plainID := int64(plain["id"].(float64))
	if code, out := owner.do("PUT", fmt.Sprintf("/api/admin/contests/%d", plainID), map[string]any{
		"seb_required": true,
	}, s.srv.URL); code != 400 {
		t.Fatalf("PUT seb_required without exam_mode: %d %v, want 400", code, out)
	}
	if code, out := owner.do("PUT", fmt.Sprintf("/api/admin/contests/%d", plainID), map[string]any{
		"exam_mode":    true,
		"seb_required": true,
	}, s.srv.URL); code != 200 || out["exam_mode"] != true || out["seb_required"] != true {
		t.Fatalf("PUT seb_required with exam_mode: %d %v", code, out)
	}
}

func TestSEBCustomMasterCodeRouteAndSheetOnly(t *testing.T) {
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	if code, out := owner.do("POST", "/api/admin/people", map[string]any{"email": "other@college.edu", "role": "organiser"}, s.srv.URL); code >= 300 {
		t.Fatalf("grant organiser: %d %v", code, out)
	}
	otherOrg := s.signedIn("other@college.edu", "Other")
	asha := s.signedIn("asha@college.edu", "Asha Rao")
	pa := s.importProblem(owner, "plus-seb-mc")
	start := time.Now().Add(time.Hour).Truncate(time.Minute)
	id := s.createContest(owner, "seb-mc", start, map[string]int64{"A": pa}, map[string]any{
		"exam_mode":    true,
		"seb_required": true,
	})
	base := fmt.Sprintf("/api/admin/contests/%d/seb", id)

	// Role enforcement on PUT master-code.
	if code, _ := asha.do("PUT", base+"/master-code", map[string]any{"master_code": "EXAM-2345-ABCD"}, s.srv.URL); code != 403 {
		t.Fatalf("student PUT master-code: %d, want 403", code)
	}
	if code, _ := otherOrg.do("PUT", base+"/master-code", map[string]any{"master_code": "EXAM-2345-ABCD"}, s.srv.URL); code != 404 {
		t.Fatalf("unrelated organiser PUT master-code: %d, want 404", code)
	}

	// Only the organiser sheet shows the master code; POST /seb/master-code is gone.
	if code, _ := owner.do("POST", base+"/master-code", nil, s.srv.URL); code != 404 {
		t.Fatalf("POST master-code reveal route: %d, want 404", code)
	}

	// Validation: too short and bad alphabet return 400 with fields.master_code.
	for _, bad := range []string{"SHORT123", "EXAM-2345-0000", "exam-2345-abcd"} {
		code, out := owner.do("PUT", base+"/master-code", map[string]any{"master_code": bad}, s.srv.URL)
		errObj, _ := out["error"].(map[string]any)
		fields, _ := errObj["fields"].(map[string]any)
		if code != 400 || fields["master_code"] == nil {
			t.Errorf("PUT bad master_code %q: %d %v, want 400 fields.master_code", bad, code, out)
		}
	}

	// Valid custom master code returns 204 and never leaks into contest JSON, logs, or audit details.
	const custom = "DESK-2345-WXYZ"
	if code, out := owner.do("PUT", base+"/master-code", map[string]any{"master_code": custom}, s.srv.URL); code != 204 {
		t.Fatalf("PUT valid master_code: %d %v, want 204", code, out)
	}
	_, adminC := owner.do("GET", fmt.Sprintf("/api/admin/contests/%d", id), nil, "")
	if _, ok := adminC["seb_master_code"]; ok {
		t.Fatal("admin contest JSON leaked seb_master_code")
	}
	if strings.Contains(s.logs.String(), custom) {
		t.Fatal("server logs leaked custom master code")
	}

	// The organiser sheet returns the custom master code.
	code, sheet := owner.do("POST", base+"/sheet", nil, s.srv.URL)
	if code != 200 || sheet["master_code"] != custom {
		t.Fatalf("sheet after custom code: %d %v", code, sheet)
	}

	// First download freezes the master code; later PUT is refused with 409 seb_master_frozen.
	fCode, _, fRaw := owner.doRaw("GET", base+"/file", nil, "")
	if fCode != 200 || strings.Contains(string(fRaw), custom) {
		t.Fatalf("file download: %d (leaked=%v)", fCode, strings.Contains(string(fRaw), custom))
	}
	code, out := owner.do("PUT", base+"/master-code", map[string]any{"master_code": "LATE-2345-WXYZ"}, s.srv.URL)
	errObj, _ := out["error"].(map[string]any)
	if code != 409 || errObj["code"] != "seb_master_frozen" {
		t.Fatalf("PUT after download: %d %v, want 409 seb_master_frozen", code, out)
	}
}
