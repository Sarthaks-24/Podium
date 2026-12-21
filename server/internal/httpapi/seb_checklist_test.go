package httpapi

import (
	"fmt"
	"strings"
	"testing"
)

func TestSEBChecklistConfirmation(t *testing.T) {
	s := newSEBSite(t)
	// Move clock before contest start (the pre-start checklist window).
	s.at(s.start, -30)

	// Make one unrelated organiser (not managing s.id) and one co-organiser of s.id.
	otherOrg := s.signedIn("other-org@college.edu", "Other Org")
	coOrg := s.signedIn("co-org@college.edu", "Co Org")
	if _, err := s.db.Exec(`UPDATE users SET role = 'organiser' WHERE id IN (?, ?)`, otherOrg.userID(), coOrg.userID()); err != nil {
		t.Fatal(err)
	}
	if code, out := s.owner.do("POST", fmt.Sprintf("/api/admin/contests/%d/organisers", s.id), map[string]any{"email": "co-org@college.edu"}, s.srv.URL); code != 200 {
		t.Fatalf("add co-organiser: %d %v", code, out)
	}

	plainID := s.createContest(s.owner, "plain-exam", s.start, map[string]int64{"A": s.problem}, map[string]any{"exam_mode": true})

	path := fmt.Sprintf("/api/admin/contests/%d/seb/checklist", s.id)
	plainPath := fmt.Sprintf("/api/admin/contests/%d/seb/checklist", plainID)

	// Before confirmation, GET /seb reports no confirmation.
	code, before := s.owner.do("GET", fmt.Sprintf("/api/admin/contests/%d/seb", s.id), nil, "")
	if code != 200 {
		t.Fatalf("seb page before: %d %v", code, before)
	}
	if before["master_confirmed_at"] != nil {
		t.Fatalf("master_confirmed_at before = %v, want nil", before["master_confirmed_at"])
	}

	// Student gets 403; unrelated organiser gets 404 (contest-scoped); non-SEB gets 409.
	if code, _ := s.asha.do("POST", path, nil, s.srv.URL); code != 403 {
		t.Fatalf("student checklist: %d, want 403", code)
	}
	if code, _ := otherOrg.do("POST", path, nil, s.srv.URL); code != 404 {
		t.Fatalf("unrelated organiser checklist: %d, want 404", code)
	}
	if code, out := s.owner.do("POST", plainPath, nil, s.srv.URL); code != 409 {
		t.Fatalf("non-SEB checklist: %d %v, want 409", code, out)
	}

	// Listed organiser confirms in one click with no body required.
	code, out := coOrg.do("POST", path, nil, s.srv.URL)
	if code != 200 {
		t.Fatalf("co-organiser checklist: %d %v", code, out)
	}
	if out["confirmed_by"] != "co-org@college.edu" || out["confirmed_at"] == nil {
		t.Fatalf("checklist response = %v", out)
	}

	// One audit row recorded, never carrying the master code.
	var n int
	var actorEmail, details string
	if err := s.db.QueryRow(`SELECT count(*), coalesce(max(actor_email), ''), coalesce(max(details), '')
		FROM contest_audit WHERE contest_id = ? AND action = 'seb_master_confirmed'`, s.id).Scan(&n, &actorEmail, &details); err != nil {
		t.Fatal(err)
	}
	if n != 1 || actorEmail != "co-org@college.edu" || strings.Contains(details, testMasterCode) {
		t.Fatalf("checklist audit rows=%d actor=%q details=%q", n, actorEmail, details)
	}
	if strings.Contains(s.logs.String(), testMasterCode) {
		t.Fatal("the master code reached the server log")
	}

	// Subsequent GET /seb surfaces the confirmation.
	code, after := s.owner.do("GET", fmt.Sprintf("/api/admin/contests/%d/seb", s.id), nil, "")
	if code != 200 {
		t.Fatalf("seb page after: %d %v", code, after)
	}
	if after["master_confirmed_at"] != out["confirmed_at"] || after["master_confirmed_by"] != "co-org@college.edu" {
		t.Fatalf("seb page after = confirmed_at:%v confirmed_by:%v", after["master_confirmed_at"], after["master_confirmed_by"])
	}
}
