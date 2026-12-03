package auth_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/Sarthaks-24/podium/internal/auth"
)

func TestExportRoleDefaultOwner(t *testing.T) {
	s, _ := newService(t)
	o, err := s.Organisation(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if o.ExportRoles != auth.ExportRolesOwner {
		t.Fatalf("default export_roles = %q, want %q", o.ExportRoles, auth.ExportRolesOwner)
	}
	if !o.ExportAllowed(auth.Owner) {
		t.Error("owner not allowed to export by default")
	}
	if o.ExportAllowed(auth.Admin) {
		t.Error("admin allowed to export by default")
	}
	if o.ExportAllowed(auth.Organiser) || o.ExportAllowed(auth.Student) {
		t.Error("non-admin role allowed to export")
	}
}

func TestOwnerSwitchesExportToAdmins(t *testing.T) {
	s, _ := newService(t)
	ctx := asOwner(context.Background())

	// Invalid value is refused with a field error on export_roles.
	if _, err := s.SetOrganisation(ctx, auth.Organisation{ExportRoles: "everyone"}); err == nil {
		t.Fatal("invalid export_roles accepted")
	}

	saved, err := s.SetOrganisation(ctx, auth.Organisation{ExportRoles: auth.ExportRolesOwnerAdmin})
	if err != nil {
		t.Fatalf("set owner_admin: %v", err)
	}
	if saved.ExportRoles != auth.ExportRolesOwnerAdmin {
		t.Fatalf("saved export_roles = %q, want owner_admin", saved.ExportRoles)
	}
	if !saved.ExportAllowed(auth.Owner) || !saved.ExportAllowed(auth.Admin) || saved.ExportAllowed(auth.Organiser) {
		t.Errorf("ExportAllowed mismatch under owner_admin: %+v", saved)
	}

	// Reload from a fresh service (uncached) and confirm persistence.
	s2 := &auth.Service{DB: s.DB, OwnerEmail: s.OwnerEmail}
	got, err := s2.Organisation(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.ExportRoles != auth.ExportRolesOwnerAdmin {
		t.Errorf("reloaded export_roles = %q, want owner_admin", got.ExportRoles)
	}

	// Site audit records settings_changed with export_roles in fields.
	var raw string
	if err := s.DB.QueryRow(`SELECT details FROM site_audit WHERE action = ? ORDER BY id DESC LIMIT 1`, auth.AuditSettingsChanged).Scan(&raw); err != nil {
		t.Fatalf("site audit row missing: %v", err)
	}
	var details struct {
		Fields []string `json:"fields"`
	}
	if err := json.Unmarshal([]byte(raw), &details); err != nil {
		t.Fatalf("audit json: %v", err)
	}
	if !slices.Contains(details.Fields, "export_roles") {
		t.Errorf("audit fields = %v, want export_roles", details.Fields)
	}
}
