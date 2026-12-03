package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Sarthaks-24/podium/internal/auth"
)

func (b *browser) doRaw(method, path string, body any, origin string) (int, http.Header, []byte) {
	b.s.t.Helper()
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			b.s.t.Fatal(err)
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, b.s.srv.URL+path, r)
	if err != nil {
		b.s.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		b.s.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		b.s.t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, data
}

func TestExportRefusedForAdminByDefault(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	asha := userIDOf(t, r.student)
	path := fmt.Sprintf("/api/admin/people/%d/export", asha)
	body := map[string]any{
		"sections": []string{"profile"},
		"format":   "json",
		"reason":   "Student requested a copy of their personal data",
	}

	// Organiser and student are refused by role middleware (403).
	for name, b := range map[string]*browser{"student": r.student, "organiser": r.organiser} {
		if code, _ := b.do("POST", path, body, s.srv.URL); code != http.StatusForbidden {
			t.Errorf("%s export: status %d, want 403", name, code)
		}
	}

	// Unauthenticated /api/auth/config must not expose the internal export_roles setting.
	if code, cfg := r.out.do("GET", "/api/auth/config", nil, ""); code != http.StatusOK {
		t.Fatalf("auth config: %d %v", code, cfg)
	} else if orgMap, _ := cfg["organisation"].(map[string]any); orgMap != nil {
		if _, leaked := orgMap["export_roles"]; leaked {
			t.Errorf("GET /api/auth/config leaked export_roles: %v", orgMap)
		}
	}

	// Admin is refused with 403 export_not_allowed by default (export_roles = owner),
	// even for a non-existent id (no user id probing).
	for _, p := range []string{path, "/api/admin/people/999999/export"} {
		code, out := r.admin.do("POST", p, body, s.srv.URL)
		if code != http.StatusForbidden || banErrCode(out) != "export_not_allowed" {
			t.Fatalf("admin export by default on %s: %d %v, want 403 export_not_allowed", p, code, out)
		}
	}

	// Owner succeeds and gets an attachment.
	status, hdr, data := r.owner.doRaw("POST", path, body, s.srv.URL)
	if status != http.StatusOK {
		t.Fatalf("owner export: status %d body %s", status, string(data))
	}
	if disp := hdr.Get("Content-Disposition"); !strings.Contains(disp, "attachment; filename=\"podium-data-") || !strings.Contains(disp, ".json\"") {
		t.Errorf("Content-Disposition = %q", disp)
	}

	// Owner switches export_roles to owner_admin; admin can now export zip too.
	code, out := r.owner.do("PUT", "/api/admin/site-settings", map[string]any{
		"name": "", "contact_email": "", "phone": "", "privacy_contact": "",
		"export_roles": auth.ExportRolesOwnerAdmin,
	}, s.srv.URL)
	if code != http.StatusOK {
		t.Fatalf("set export_roles: %d %v", code, out)
	}
	bodyZip := map[string]any{
		"sections": []string{"profile", "drafts"},
		"format":   "zip",
		"reason":   "Student requested a zip copy of their personal data",
	}
	status, hdr, data = r.admin.doRaw("POST", path, bodyZip, s.srv.URL)
	if status != http.StatusOK {
		t.Fatalf("admin export after owner_admin: status %d body %s", status, string(data))
	}
	if disp := hdr.Get("Content-Disposition"); !strings.Contains(disp, ".zip\"") {
		t.Errorf("zip Content-Disposition = %q", disp)
	}
}

func TestExportAuditedOnlyOnSuccess(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	asha := userIDOf(t, r.student)
	path := fmt.Sprintf("/api/admin/people/%d/export", asha)

	// 1. Refused admin export writes no audit row.
	code, _ := r.admin.do("POST", path, map[string]any{
		"sections": []string{"profile"},
		"format":   "json",
		"reason":   "Student requested a copy of their personal data",
	}, s.srv.URL)
	if code != http.StatusForbidden {
		t.Fatalf("admin default status %d, want 403", code)
	}
	if n := s.auditCount(auth.AuditPersonalDataExported); n != 0 {
		t.Fatalf("audit rows after refused export = %d, want 0", n)
	}

	// 2. Invalid reason writes no audit row.
	code, _ = r.owner.do("POST", path, map[string]any{
		"sections": []string{"profile"},
		"format":   "json",
		"reason":   "short",
	}, s.srv.URL)
	if code != http.StatusBadRequest {
		t.Fatalf("short reason status %d, want 400", code)
	}
	if n := s.auditCount(auth.AuditPersonalDataExported); n != 0 {
		t.Fatalf("audit rows after invalid request = %d, want 0", n)
	}

	// 3. Too-large export (413 export_too_large) writes no audit row.
	s.exportSvc.MaxBytes = 16
	code, out := r.owner.do("POST", path, map[string]any{
		"sections": []string{"profile"},
		"format":   "json",
		"reason":   "Student requested a copy of their personal data",
	}, s.srv.URL)
	s.exportSvc.MaxBytes = 0
	if code != http.StatusRequestEntityTooLarge || banErrCode(out) != "export_too_large" {
		t.Fatalf("too large export: %d %v, want 413 export_too_large", code, out)
	}
	if n := s.auditCount(auth.AuditPersonalDataExported); n != 0 {
		t.Fatalf("audit rows after 413 export = %d, want 0", n)
	}

	// 4. Successful owner export writes exactly 1 site audit row with required fields.
	reason := "Verified identity in person; student requested JSON copy"
	status, _, data := r.owner.doRaw("POST", path, map[string]any{
		"sections": []string{"profile", "bans"},
		"format":   "json",
		"reason":   reason,
	}, s.srv.URL)
	if status != http.StatusOK {
		t.Fatalf("owner export: status %d body %s", status, string(data))
	}
	if n := s.auditCount(auth.AuditPersonalDataExported); n != 1 {
		t.Fatalf("audit rows after successful export = %d, want 1", n)
	}
	var subject, detailsRaw string
	if err := s.db.QueryRow(`SELECT subject_email, details FROM site_audit WHERE action = ?`, auth.AuditPersonalDataExported).Scan(&subject, &detailsRaw); err != nil {
		t.Fatal(err)
	}
	if subject != "asha@college.edu" {
		t.Errorf("audit subject_email = %q, want asha@college.edu", subject)
	}
	var details map[string]any
	if err := json.Unmarshal([]byte(detailsRaw), &details); err != nil {
		t.Fatal(err)
	}
	if details["format"] != "json" || details["reason"] != reason || int(details["bytes"].(float64)) != len(data) {
		t.Errorf("audit details = %v", details)
	}
}
