package separation

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const modulePath = "github.com/Sarthaks-24/podium"

var battleTables = []string{
	"battle_rooms", "battle_players", "battle_problems", "battle_submissions", "battle_drafts",
	"battle_names", "battle_ratings", "battle_rating_changes", "battle_rating_adjustments", "battle_blocks",
}

var pointsTables = []string{"contest_points_awards", "contest_points_adjustments", "contest_points_finals"}

type rule struct {
	name    string
	tables  []string
	imports string   // import path prefix nobody outside the owner may use
	allowed []string // slash paths relative to server/; a trailing slash means a directory
}

// migrate_v220_test.go and migrate_v220_points_test.go are exempt by exact
// name: they seed and check the 0018 and 0019 schemas, so they must name the
// tables.
var rules = []rule{
	{
		name:    "battles",
		tables:  battleTables,
		imports: modulePath + "/internal/battles",
		allowed: []string{
			"internal/battles/", "internal/db/migrations/", "internal/separation/",
			// Read-only personal data export (V225-25).
			"internal/export/",
			"cmd/podium-server/wire.go", "internal/httpapi/routes_battles.go",
			"internal/db/migrate_v220_test.go", "internal/db/migrate_v225_bans_test.go", "internal/db/db_test.go",
		},
	},
	{
		name:    "points",
		tables:  pointsTables,
		imports: modulePath + "/internal/points",
		allowed: []string{
			"internal/points/", "internal/db/migrations/", "internal/separation/",
			// Read-only personal data export (V225-25).
			"internal/export/",
			"cmd/podium-server/wire.go", "internal/httpapi/routes_points.go",
			"internal/db/migrate_v220_points_test.go", "internal/db/db_test.go",
		},
	},
}

func isAllowed(rel string, allowed []string) bool {
	for _, a := range allowed {
		if rel == a || (strings.HasSuffix(a, "/") && strings.HasPrefix(rel, a)) {
			return true
		}
	}
	return false
}

// violations scans every .go file under root (comments and test files
// included) and returns one line per breach of the rules.
func violations(root string, rules []rule) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			if n := e.Name(); n == "node_modules" || n == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(b)
		for _, r := range rules {
			if isAllowed(rel, r.allowed) {
				continue
			}
			for _, tbl := range r.tables {
				if strings.Contains(text, tbl) {
					out = append(out, rel+": names "+tbl+" ("+r.name+" owns it)")
				}
			}
			if strings.Contains(text, `"`+r.imports) {
				out = append(out, rel+": imports "+r.imports)
			}
		}
		return nil
	})
	return out, err
}

func TestSeparation(t *testing.T) {
	got, err := violations("../..", rules)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range got {
		t.Error(v)
	}
}

func TestSeparationCatchesAPlant(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("internal/contests/a.go", "package contests\n// reads battle_rooms\n")
	write("internal/contests/b.go", "package contests\nimport _ \""+modulePath+"/internal/battles/sub\"\n")
	write("internal/submissions/c.go", "package submissions\nconst q = `SELECT 1 FROM contest_points_awards`\n")
	write("internal/battles/ok.go", "package battles\nconst q = `battle_rooms`\n")
	write("cmd/podium-server/wire.go", "package main\nimport _ \""+modulePath+"/internal/points\"\n")
	got, err := violations(dir, rules)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Errorf("want 3 violations, got %d: %v", len(got), got)
	}
}
