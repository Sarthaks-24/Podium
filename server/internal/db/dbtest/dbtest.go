// Package dbtest gives tests a fully migrated database without paying for
// the migrations every time. The schema is migrated once per test binary into
// a template file; each Open writes a copy of that file and opens it through
// db.Open, so the copy behaves exactly like a freshly migrated database.
// Migrating takes about 150 ms (several seconds under the race detector),
// and the suites open hundreds of databases.
package dbtest

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Sarthaks-24/podium/internal/db"
)

var (
	once     sync.Once
	template []byte
	buildErr error
)

// Open writes a migrated database to path and opens it with db.Open. The
// database is closed when the test ends.
func Open(t testing.TB, path string) *sql.DB {
	t.Helper()
	once.Do(func() { template, buildErr = build() })
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, template, 0o640); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

// build migrates an empty database and returns its file. The checkpoint
// moves every page from the WAL into the main file before it is read.
func build() ([]byte, error) {
	dir, err := os.MkdirTemp("", "podium-dbtest-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "template.db")
	ctx := context.Background()
	d, err := db.Open(ctx, path)
	if err != nil {
		return nil, err
	}
	if _, err := db.Migrate(ctx, d); err != nil {
		d.Close()
		return nil, fmt.Errorf("migrate template: %w", err)
	}
	if _, err := d.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		d.Close()
		return nil, err
	}
	if err := d.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}
