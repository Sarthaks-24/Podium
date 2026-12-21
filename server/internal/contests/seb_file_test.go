package contests

import (
	"bytes"
	"context"
	"errors"
	"strings"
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
	if err := seb.ValidateMasterCode(code); err != nil || strings.Count(code, "-") != 2 || len(code) != 14 || quit == "" {
		t.Fatalf("master %q (err=%v) quit %q", code, err, quit)
	}
	plain := r.contest(t, nil)
	var n int
	if err := r.svc.DB.QueryRow(`SELECT count(*) FROM contests WHERE id = ? AND seb_master_code IS NULL`, plain.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("non-SEB contest got a master code: n=%d err=%v", n, err)
	}
}

func TestSetCustomMasterCodeValidationAndFreeze(t *testing.T) {
	r, c := sebRig(t, nil)
	ctx := context.Background()

	// Invalid length and alphabet are refused as field errors on master_code.
	for _, bad := range []string{"", "23456789A", "2345-6789-", "234567890A", "23456789IA", "23456789ab", "2345 6789 AB"} {
		err := r.svc.SetSEBMasterCode(ctx, c, bad, owner)
		if fe, ok := err.(FieldErrors); !ok || fe["master_code"] == "" {
			t.Errorf("SetSEBMasterCode(%q) = %v, want FieldErrors on master_code", bad, err)
		}
	}

	// Valid custom master code saves before the first download, writes an audit
	// row without the code value, appears on the organiser sheet, and hashes into the file.
	const custom = "EXAM-2345-ABCD"
	if err := r.svc.SetSEBMasterCode(ctx, c, custom, owner); err != nil {
		t.Fatalf("SetSEBMasterCode valid: %v", err)
	}
	var details string
	if err := r.svc.DB.QueryRow(`SELECT details FROM contest_audit WHERE contest_id = ? AND action = ?`, c.ID, AuditSEBMasterSet).Scan(&details); err != nil {
		t.Fatalf("audit row: %v", err)
	}
	if strings.Contains(details, custom) {
		t.Fatalf("audit row leaked custom master code: %s", details)
	}
	sheet, err := r.svc.OpenSEBSheet(ctx, c, owner)
	if err != nil || sheet.MasterCode != custom {
		t.Fatalf("sheet after custom code: err=%v code=%q", err, sheet.MasterCode)
	}

	// Downloading the organiser file hashes the custom code and freezes it.
	data, err := r.svc.BuildOrganiserSEBFile(ctx, c, "https://podium.example", owner)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(seb.HashQuitPassword(custom))) || bytes.Contains(data, []byte(custom)) {
		t.Fatal("file must hold hashed custom master code only")
	}
	if err := r.svc.SetSEBMasterCode(ctx, c, "NEXT-2345-ABCD", owner); !errors.Is(err, ErrSEBMasterFrozen) {
		t.Fatalf("SetSEBMasterCode after organiser download: %v, want ErrSEBMasterFrozen", err)
	}

	// Student file fetch (GET, not HEAD) also freezes the master code.
	r2, c2 := sebRig(t, nil)
	if _, err := r2.svc.DB.Exec(`INSERT INTO seb_runs (contest_id, user_id, password, file_token, file_token_expires_at, made_at) VALUES (?, 2, 'runpass123', 'tok-freeze', ?, 100)`,
		c2.ID, r2.now.Add(time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if _, err := r2.svc.ServeSEBFile(ctx, c2, "tok-freeze", "HEAD", false, "https://podium.example", "SEB/3.10"); err != nil {
		t.Fatalf("HEAD fetch: %v", err)
	}
	if err := r2.svc.SetSEBMasterCode(ctx, c2, "HEAD-2345-ABCD", owner); err != nil {
		t.Fatalf("SetSEBMasterCode after HEAD only: %v", err)
	}
	if _, err := r2.svc.ServeSEBFile(ctx, c2, "tok-freeze", "GET", true, "https://podium.example", "SEB/3.10"); err != nil {
		t.Fatalf("GET fetch: %v", err)
	}
	if err := r2.svc.SetSEBMasterCode(ctx, c2, "LATE-2345-ABCD", owner); !errors.Is(err, ErrSEBMasterFrozen) {
		t.Fatalf("SetSEBMasterCode after student GET: %v, want ErrSEBMasterFrozen", err)
	}

	// Non-SEB contest returns ErrNotSEB.
	plain := r.contest(t, nil)
	if err := r.svc.SetSEBMasterCode(ctx, plain, custom, owner); !errors.Is(err, ErrNotSEB) {
		t.Fatalf("non-SEB SetSEBMasterCode: %v, want ErrNotSEB", err)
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
	if _, err := r.svc.OpenSEBSheet(ctx, c, owner); err != nil {
		t.Fatal(err)
	}
	if n := r.auditN(t, c, AuditSEBSheetOpen); n != 1 {
		t.Fatalf("sheet open audit rows = %d, want 1", n)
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

func TestServeSEBFileAlreadyUsedInsideTxDoesNotDeadlock(t *testing.T) {
	r, c := sebRig(t, nil)
	if _, err := r.svc.DB.Exec(`INSERT INTO seb_runs (contest_id, user_id, password, file_token, file_token_expires_at, made_at) VALUES (?, 2, 'runpass123', 'tok-race', ?, 100)`,
		c.ID, r.now.Add(time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	// Mark the token as fetched after the early read and before tx starts so
	// ServeSEBFile hits the n != 1 branch inside the write transaction.
	r.svc.sebFileBeforeTx = func() {
		if _, err := r.svc.DB.Exec(`UPDATE seb_runs SET file_fetched_at = ? WHERE file_token = 'tok-race'`, r.now.UnixMilli()); err != nil {
			t.Errorf("spend token before tx: %v", err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	_, err := r.svc.ServeSEBFile(ctx, c, "tok-race", "GET", true, "https://podium.example", "SEB/3.10")
	elapsed := time.Since(start)
	if !errors.Is(err, ErrSEBFileGone) {
		t.Fatalf("ServeSEBFile err = %v, want ErrSEBFileGone", err)
	}
	if ctx.Err() != nil {
		t.Fatalf("ServeSEBFile stalled until timeout (%v): %v", elapsed, ctx.Err())
	}
	fetches, err := r.svc.SEBFileFetches(context.Background(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(fetches) != 1 || fetches[0].Outcome != "gone" {
		t.Fatalf("fetches = %+v, want one gone row", fetches)
	}
	// A raced/gone GET must not freeze the master code.
	var frozen any
	if err := r.svc.DB.QueryRow(`SELECT seb_master_frozen_at FROM contests WHERE id = ?`, c.ID).Scan(&frozen); err != nil {
		t.Fatal(err)
	}
	if frozen != nil {
		t.Fatalf("gone GET froze master code: %v", frozen)
	}
}

func TestServeSEBFileUsesMasterCodeAtFreezeTime(t *testing.T) {
	r, c := sebRig(t, nil)
	ctx := context.Background()
	var initialCode string
	if err := r.svc.DB.QueryRow(`SELECT seb_master_code FROM contests WHERE id = ?`, c.ID).Scan(&initialCode); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.DB.Exec(`INSERT INTO seb_runs (contest_id, user_id, password, file_token, file_token_expires_at, made_at) VALUES (?, 2, 'runpass123', 'tok-snap', ?, 100)`,
		c.ID, r.now.Add(time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	const updatedCode = "RACE-2345-WXYZ"
	r.svc.sebFileBeforeTx = func() {
		if err := r.svc.SetSEBMasterCode(ctx, c, updatedCode, owner); err != nil {
			t.Errorf("SetSEBMasterCode before tx: %v", err)
		}
	}
	data, err := r.svc.ServeSEBFile(ctx, c, "tok-snap", "GET", true, "https://podium.example", "SEB/3.10")
	if err != nil {
		t.Fatalf("ServeSEBFile: %v", err)
	}
	if !bytes.Contains(data, []byte(seb.HashQuitPassword(updatedCode))) {
		t.Fatal("served file does not hash the master code present at freeze time")
	}
	if bytes.Contains(data, []byte(seb.HashQuitPassword(initialCode))) || bytes.Contains(data, []byte(updatedCode)) {
		t.Fatal("served file contains stale or plain master code")
	}
	wantKey, ok, err := r.svc.ExpectedSEBConfigKey(ctx, c, "https://podium.example")
	if err != nil || !ok {
		t.Fatalf("ExpectedSEBConfigKey: ok=%v err=%v", ok, err)
	}
	var storedKey string
	if err := r.svc.DB.QueryRow(`SELECT file_config_key FROM seb_runs WHERE file_token = 'tok-snap'`).Scan(&storedKey); err != nil {
		t.Fatal(err)
	}
	if storedKey != wantKey {
		t.Fatalf("stored file_config_key = %q, want %q", storedKey, wantKey)
	}
	if err := r.svc.SetSEBMasterCode(ctx, c, "LATE-2345-WXYZ", owner); !errors.Is(err, ErrSEBMasterFrozen) {
		t.Fatalf("SetSEBMasterCode after freeze: %v, want ErrSEBMasterFrozen", err)
	}
}
