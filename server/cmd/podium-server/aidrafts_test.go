package main

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Sarthaks-24/podium/internal/db"
	"github.com/Sarthaks-24/podium/internal/db/migrations"
)

func seedAIDraft(t *testing.T, d *sql.DB, id int64, slug string, allowed, validated bool) {
	t.Helper()
	var validatedHash any
	if validated {
		validatedHash = "hash-" + slug
	}
	if _, err := d.Exec(`INSERT INTO problems
		(id, slug, title, time_limit_ms, memory_limit_mb, checker, reference_language,
		 created_at, updated_at, content_hash, validated_hash, tags, origin,
		 solution_by_person, battle_allowed, battle_topics)
		VALUES (?, ?, ?, 1000, 256, 'tokens', 'cpp17', 0, 0, ?, ?, '["ai draft"]', 'ai', 0, ?, '["arrays"]')`,
		id, slug, "Title "+slug, "hash-"+slug, validatedHash, allowed); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO problem_revisions (problem_id, rev, content_hash, title, created_at)
		VALUES (?, 1, ?, ?, 0)`, id, "hash-"+slug, "Title "+slug); err != nil {
		t.Fatal(err)
	}
}

func seedCommandAdmin(t *testing.T, d *sql.DB) {
	t.Helper()
	if _, err := d.Exec(`INSERT INTO users (id, email, name, role, created_at)
		VALUES (1, 'admin@college.edu', 'Admin', 'admin', 0)`); err != nil {
		t.Fatal(err)
	}
}

func writeIDFile(t *testing.T, ids string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ids.txt")
	if err := os.WriteFile(path, []byte(ids), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func oldSchemaDB(t *testing.T) (string, *sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "podium.db")
	d, err := db.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	var base string
	for _, name := range migrations.Files() {
		version := strings.TrimSuffix(filepath.Base(name), ".sql")
		if strings.HasPrefix(version, "0020_") {
			break
		}
		base = version
	}
	if base == "" {
		d.Close()
		t.Fatal("no migrations before 0020 in embedded FS")
	}
	if _, err := db.MigrateTo(context.Background(), d, base); err != nil {
		d.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return path, d, base
}

func TestBattleAIDraftsListsOnlyUnaccepted(t *testing.T) {
	path, d, _ := oldSchemaDB(t)
	seedAIDraft(t, d, 1, "unaccepted", true, true)
	seedAIDraft(t, d, 2, "also-unaccepted", true, true)
	seedAIDraft(t, d, 3, "not-battle", false, true)
	seedAIDraft(t, d, 4, "not-validated", true, false)
	var out bytes.Buffer
	if code := battleAIDraftsCmd([]string{"-db", path}, &out); code != 0 {
		t.Fatalf("exit %d\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "ID\tSlug\tTitle\tValidated") ||
		!strings.Contains(out.String(), "1\tunaccepted\tTitle unaccepted\tyes") ||
		!strings.Contains(out.String(), "Title also-unaccepted") ||
		!strings.Contains(out.String(), "4\tnot-validated\tTitle not-validated\tno") ||
		strings.Contains(out.String(), "Title not-battle") {
		t.Fatalf("output includes the wrong problems:\n%s", out.String())
	}
}

func TestBattleAIDraftsCheckIds(t *testing.T) {
	path, d := historyDB(t)
	seedAIDraft(t, d, 1, "accepted", true, true)
	seedAIDraft(t, d, 2, "unaccepted", true, true)
	if _, err := d.Exec(`INSERT INTO problem_acceptances (problem_id, content_hash, reason, at)
		VALUES (1, 'hash-accepted', 'accepted before the upgrade', 0)`); err != nil {
		t.Fatal(err)
	}
	ids := writeIDFile(t, "# keep this one\n1\n")
	var out bytes.Buffer
	if code := battleAIDraftsCmd([]string{"-db", path, "-ids", ids}, &out); code != 0 {
		t.Fatalf("eligible list exit %d\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "1 stay in battles (accepted from your list), 0 leave") ||
		!strings.Contains(out.String(), "stay: 1") || !strings.Contains(out.String(), "leave: none") {
		t.Fatalf("eligible list summary:\n%s", out.String())
	}
	if err := os.WriteFile(ids, []byte("1\n2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := battleAIDraftsCmd([]string{"-db", path, "-ids", ids}, &out); code != 1 {
		t.Fatalf("ineligible list exit %d, want 1\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "1 stay in battles (accepted from your list), 1 leave") ||
		!strings.Contains(out.String(), "stay: 1") || !strings.Contains(out.String(), "leave: 2") {
		t.Fatalf("ineligible list summary:\n%s", out.String())
	}
}

func TestAcceptCmdAcceptsListAndReportsRefusals(t *testing.T) {
	path, d := historyDB(t)
	seedCommandAdmin(t, d)
	seedAIDraft(t, d, 1, "valid", false, true)
	seedAIDraft(t, d, 2, "not-validated", false, false)
	ids := writeIDFile(t, "# ready to review\n1\n2\n")
	var out bytes.Buffer
	code := acceptAIDraftsCmd([]string{"-db", path, "-ids", ids, "-reason", "Accepted for the next contest", "-by", "admin@college.edu"}, &out)
	if code != 1 || !strings.Contains(out.String(), "accepted: 1") || !strings.Contains(out.String(), "refused: 2 not_validated") {
		t.Fatalf("exit %d\n%s", code, out.String())
	}
	var accepted, refused int
	if err := d.QueryRow("SELECT count(*) FROM problem_acceptances WHERE problem_id = 1 AND withdrawn_at IS NULL").Scan(&accepted); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow("SELECT count(*) FROM problem_acceptances WHERE problem_id = 2 AND withdrawn_at IS NULL").Scan(&refused); err != nil {
		t.Fatal(err)
	}
	if accepted != 1 || refused != 0 {
		t.Fatalf("live acceptances: valid %d, refused %d", accepted, refused)
	}
}

func TestAcceptCmdRejectsNonAdminActor(t *testing.T) {
	path, d := historyDB(t)
	if _, err := d.Exec(`INSERT INTO users (id, email, name, role, created_at)
		VALUES (1, 'organiser@college.edu', 'Organiser', 'organiser', 0)`); err != nil {
		t.Fatal(err)
	}
	ids := writeIDFile(t, "1\n")
	var out bytes.Buffer
	if code := acceptAIDraftsCmd([]string{"-db", path, "-ids", ids, "-reason", "Accepted for the contest", "-by", "organiser@college.edu"}, &out); code != 2 || !strings.Contains(out.String(), "owner or admin") {
		t.Fatalf("exit %d, want 2 and an owner or admin refusal\n%s", code, out.String())
	}
}

func TestAcceptCmdRerunIsClean(t *testing.T) {
	path, d := historyDB(t)
	seedCommandAdmin(t, d)
	seedAIDraft(t, d, 1, "accepted-once", false, true)
	ids := writeIDFile(t, "1\n")
	args := []string{"-db", path, "-ids", ids, "-reason", "Accepted for the next contest", "-by", "admin@college.edu"}
	var out bytes.Buffer
	if code := acceptAIDraftsCmd(args, &out); code != 0 {
		t.Fatalf("first exit %d\n%s", code, out.String())
	}
	out.Reset()
	if code := acceptAIDraftsCmd(args, &out); code != 0 || !strings.Contains(out.String(), "already_accepted") {
		t.Fatalf("rerun exit %d\n%s", code, out.String())
	}
	var count int
	if err := d.QueryRow("SELECT count(*) FROM problem_acceptances WHERE problem_id = 1 AND withdrawn_at IS NULL").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("live acceptances = %d, want 1", count)
	}
}

func TestAcceptCmdMigratesStoppedDB(t *testing.T) {
	path, d, _ := oldSchemaDB(t)
	seedCommandAdmin(t, d)
	seedAIDraft(t, d, 1, "stopped-db", false, true)
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	ids := writeIDFile(t, "1\n")
	testsDir := t.TempDir()
	var out bytes.Buffer
	if code := acceptAIDraftsCmd([]string{"-db", path, "-ids", ids, "-reason", "Accepted for the next contest", "-by", "admin@college.edu", "-migrate", "-tests", testsDir}, &out); code != 0 {
		t.Fatalf("exit %d\n%s", code, out.String())
	}
	files := migrations.Files()
	if len(files) == 0 {
		t.Fatal("embedded migrations FS is empty")
	}
	latest := strings.TrimSuffix(filepath.Base(files[len(files)-1]), ".sql")
	dbAfter, err := db.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer dbAfter.Close()
	var got string
	if err := dbAfter.QueryRow("SELECT version FROM schema_migrations ORDER BY version DESC LIMIT 1").Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != latest {
		t.Fatalf("highest migration = %s, want embedded latest %s", got, latest)
	}
	for _, file := range files {
		version := strings.TrimSuffix(filepath.Base(file), ".sql")
		if version < "0020" {
			continue
		}
		var recorded bool
		if err := dbAfter.QueryRow("SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = ?)", version).Scan(&recorded); err != nil {
			t.Fatal(err)
		}
		if !recorded {
			t.Errorf("migration %s not recorded", version)
		}
	}
	var accepted int
	if err := dbAfter.QueryRow("SELECT count(*) FROM problem_acceptances WHERE problem_id = 1 AND withdrawn_at IS NULL").Scan(&accepted); err != nil {
		t.Fatal(err)
	}
	if accepted != 1 {
		t.Fatalf("live acceptances = %d, want 1", accepted)
	}
}

func TestAcceptCmdShortReasonMigratesNothing(t *testing.T) {
	path, d, _ := oldSchemaDB(t)
	seedCommandAdmin(t, d)
	seedAIDraft(t, d, 1, "short-reason", false, true)
	migrationsBefore := readMigrationState(t, d)
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	ids := writeIDFile(t, "1\n")
	testsDir := t.TempDir()
	var out bytes.Buffer
	code := acceptAIDraftsCmd([]string{"-db", path, "-ids", ids, "-reason", "too short", "-by", "admin@college.edu", "-migrate", "-tests", testsDir}, &out)
	if code != 2 {
		t.Fatalf("exit %d, want 2\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "Use a reason between 10 and 500 characters.") {
		t.Fatalf("missing reason validation message\n%s", out.String())
	}
	assertMigrationState(t, path, migrationsBefore)
}

func TestAcceptCmdMissingTestsDirMigratesNothing(t *testing.T) {
	path, d, _ := oldSchemaDB(t)
	seedCommandAdmin(t, d)
	seedAIDraft(t, d, 1, "missing-tests", false, true)
	migrationsBefore := readMigrationState(t, d)
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	ids := writeIDFile(t, "1\n")
	testsDir := filepath.Join(t.TempDir(), "missing")
	var out bytes.Buffer
	code := acceptAIDraftsCmd([]string{"-db", path, "-ids", ids, "-reason", "Accepted for the next contest", "-by", "admin@college.edu", "-migrate", "-tests", testsDir}, &out)
	if code != 2 {
		t.Fatalf("exit %d, want 2\n%s", code, out.String())
	}
	assertMigrationState(t, path, migrationsBefore)
}

func TestReadProblemIDsStripsUTF8BOM(t *testing.T) {
	ids := writeIDFile(t, "\uFEFF# Windows PowerShell output\n7\n11\n")
	got, err := readProblemIDs(ids)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []int64{7, 11}) {
		t.Fatalf("ids = %v, want [7 11]", got)
	}
}

func TestBattleAIDraftsEmptyIDsExitsTwo(t *testing.T) {
	path, d := historyDB(t)
	defer d.Close()
	ids := writeIDFile(t, "\n # no problems\n")
	var out bytes.Buffer
	if code := battleAIDraftsCmd([]string{"-db", path, "-ids", ids}, &out); code != 2 {
		t.Fatalf("exit %d, want 2\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "no problem ids in "+ids) {
		t.Fatalf("missing empty id list error\n%s", out.String())
	}
}

func TestAcceptCmdEmptyIDsExitsTwo(t *testing.T) {
	path, d := historyDB(t)
	defer d.Close()
	seedCommandAdmin(t, d)
	ids := writeIDFile(t, "# no problems\n\n")
	var out bytes.Buffer
	code := acceptAIDraftsCmd([]string{"-db", path, "-ids", ids, "-reason", "Accepted for the next contest", "-by", "admin@college.edu"}, &out)
	if code != 2 {
		t.Fatalf("exit %d, want 2\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "no problem ids in "+ids) {
		t.Fatalf("missing empty id list error\n%s", out.String())
	}
}

type migrationRecord struct {
	version   string
	appliedAt int64
}

func readMigrationState(t *testing.T, d *sql.DB) []migrationRecord {
	t.Helper()
	rows, err := d.Query("SELECT version, applied_at FROM schema_migrations ORDER BY version")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var state []migrationRecord
	for rows.Next() {
		var record migrationRecord
		if err := rows.Scan(&record.version, &record.appliedAt); err != nil {
			t.Fatal(err)
		}
		state = append(state, record)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return state
}

func assertMigrationState(t *testing.T, path string, want []migrationRecord) {
	t.Helper()
	d, err := db.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	got := readMigrationState(t, d)
	if !slices.Equal(got, want) {
		t.Fatalf("schema migrations changed: got %v, want %v", got, want)
	}
}

func TestAcceptCmdRefusesWhenDBHeld(t *testing.T) {
	path, held, base := oldSchemaDB(t)
	seedCommandAdmin(t, held)
	seedAIDraft(t, held, 1, "held-db", false, true)
	ids := writeIDFile(t, "1\n")
	testsDir := t.TempDir()
	var out bytes.Buffer
	code := acceptAIDraftsCmd([]string{"-db", path, "-ids", ids, "-reason", "Accepted for the next contest", "-by", "admin@college.edu", "-migrate", "-tests", testsDir}, &out)
	want := "something has the database open (podium-server, Litestream, the nightly backup or a sqlite3 shell); stop it and run this again"
	if code != 2 || !strings.Contains(out.String(), want) {
		t.Fatalf("exit %d\n%s", code, out.String())
	}
	var maxVersion string
	if err := held.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&maxVersion); err != nil {
		t.Fatal(err)
	}
	if maxVersion != base {
		t.Fatalf("highest migration after refusal = %s, want %s", maxVersion, base)
	}
	var acceptanceTable bool
	if err := held.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'problem_acceptances')").Scan(&acceptanceTable); err != nil {
		t.Fatal(err)
	}
	if acceptanceTable {
		t.Fatal("refused lock ran migrations")
	}
}
