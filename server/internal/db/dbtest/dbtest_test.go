package dbtest

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Sarthaks-24/podium/internal/db"
)

// A copy holds every migration, takes writes, and is separate from other copies.
func TestOpenGivesSeparateMigratedCopies(t *testing.T) {
	ctx := context.Background()
	a := Open(t, filepath.Join(t.TempDir(), "a.db"))
	b := Open(t, filepath.Join(t.TempDir(), "b.db"))
	if ran, err := db.Migrate(ctx, a); err != nil || len(ran) != 0 {
		t.Fatalf("copy is not fully migrated: ran %v, err %v", ran, err)
	}
	if _, err := a.Exec(`INSERT INTO users (id, email, role, created_at) VALUES (1, 'a@college.edu', 'owner', 0)`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := b.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("second copy sees %d users (err %v), want 0", n, err)
	}
}
