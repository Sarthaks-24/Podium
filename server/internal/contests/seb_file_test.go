package contests

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/seb"
)

func TestSEBSettingsBumpVersionAndLockAtStart(t *testing.T) {
	r, c := sebRig(t, nil)
	ctx := context.Background()
	if c.SEBSettingsVersion != 1 || c.SEBSettings != seb.DefaultSettings() {
		t.Fatalf("new contest: version %d settings %+v", c.SEBSettingsVersion, c.SEBSettings)
	}
	s := seb.DefaultSettings()
	s.AllowExternalClipboard = true
	u, err := r.svc.Update(ctx, c.ID, examEdit(c, func(e *Edit) { e.SEBRequired = true; e.SEBSettings = &s }), owner)
	if err != nil || u.SEBSettingsVersion != 2 || !u.SEBSettings.AllowExternalClipboard {
		t.Fatalf("edit before start: err=%v version=%d settings=%+v", err, u.SEBSettingsVersion, u.SEBSettings)
	}
	// Saving the same settings again does not bump the version.
	u2, err := r.svc.Update(ctx, c.ID, examEdit(u, func(e *Edit) { e.SEBRequired = true; e.SEBSettings = &s }), owner)
	if err != nil || u2.SEBSettingsVersion != 2 {
		t.Fatalf("same settings: err=%v version=%d", err, u2.SEBSettingsVersion)
	}
	*r.now = at(1)
	s.AllowSecondScreen = true
	if _, err := r.svc.Update(ctx, c.ID, examEdit(u2, func(e *Edit) { e.SEBRequired = true; e.SEBSettings = &s }), owner); !errors.Is(err, ErrSEBSettingsLocked) {
		t.Fatalf("edit after start: %v, want ErrSEBSettingsLocked", err)
	}
}

func TestSEBSecretsMadeWhenRequired(t *testing.T) {
	r, c := sebRig(t, nil)
	var code, quit string
	if err := r.svc.DB.QueryRow(`SELECT seb_master_code, seb_quit_path FROM contests WHERE id = ?`, c.ID).Scan(&code, &quit); err != nil {
		t.Fatal(err)
	}
	if len(code) != seb.MasterCodeLength || quit == "" {
		t.Fatalf("master %q quit %q", code, quit)
	}
	plain := r.contest(t, nil)
	var n int
	if err := r.svc.DB.QueryRow(`SELECT count(*) FROM contests WHERE id = ? AND seb_master_code IS NULL`, plain.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("non-SEB contest got a master code: n=%d err=%v", n, err)
	}
}

func TestOrganiserSEBFileFreezesMasterAndAudits(t *testing.T) {
	r, c := sebRig(t, nil)
	ctx := context.Background()
	data, err := r.svc.BuildOrganiserSEBFile(ctx, c, "https://podium.example", owner)
	if err != nil {
		t.Fatal(err)
	}
	var code string
	if err := r.svc.DB.QueryRow(`SELECT seb_master_code FROM contests WHERE id = ?`, c.ID).Scan(&code); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(seb.HashQuitPassword(code))) || bytes.Contains(data, []byte(code)) {
		t.Fatal("file must hold the hashed master code only")
	}
	var frozen int64
	if err := r.svc.DB.QueryRow(`SELECT seb_master_frozen_at FROM contests WHERE id = ?`, c.ID).Scan(&frozen); err != nil || frozen == 0 {
		t.Fatalf("master not frozen: %v", err)
	}
	if _, err := r.svc.BuildOrganiserSEBFile(ctx, c, "https://podium.example", owner); err != nil {
		t.Fatal(err)
	}
	if n := r.auditN(t, c, AuditSEBFileDownload); n != 2 {
		t.Fatalf("download audit rows = %d, want 2", n)
	}
	if _, _, err := r.svc.RevealSEBMasterCode(ctx, c, owner); err != nil {
		t.Fatal(err)
	}
	if n := r.auditN(t, c, AuditSEBMasterReveal); n != 1 {
		t.Fatalf("reveal audit rows = %d, want 1", n)
	}
}

func TestOrganiserSEBFileCutoffAndExtension(t *testing.T) {
	r, c := sebRig(t, nil)
	ctx := context.Background()
	*r.now = c.Final().Add(seb.FileEndGrace - time.Second)
	if _, err := r.svc.BuildOrganiserSEBFile(ctx, c, "https://podium.example", owner); err != nil {
		t.Fatalf("inside grace: %v", err)
	}
	*r.now = c.Final().Add(seb.FileEndGrace + time.Second)
	if _, err := r.svc.BuildOrganiserSEBFile(ctx, c, "https://podium.example", owner); !errors.Is(err, ErrSEBFileExpired) {
		t.Fatalf("after grace: %v, want ErrSEBFileExpired", err)
	}
	// A contest extended while it runs keeps its file past the old cutoff.
	r2, c2 := sebRig(t, nil)
	*r2.now = at(60)
	ext, err := r2.svc.ExtendAll(ctx, c2.ID, 30, owner)
	if err != nil {
		t.Fatal(err)
	}
	*r2.now = c2.Final().Add(seb.FileEndGrace + time.Second)
	if _, err := r2.svc.BuildOrganiserSEBFile(ctx, ext, "https://podium.example", owner); err != nil {
		t.Fatalf("after extension: %v", err)
	}
}

func TestOrganiserSEBFileRefusesNonSEBContest(t *testing.T) {
	r := newSvc(t)
	c := r.contest(t, nil)
	if _, err := r.svc.BuildOrganiserSEBFile(context.Background(), c, "https://podium.example", owner); !errors.Is(err, ErrNotSEB) {
		t.Fatalf("non-SEB contest: %v, want ErrNotSEB", err)
	}
}
