// Package db opens podium's SQLite database and applies its numbered
// migrations. The database is opened once per process, in WAL mode with a
// busy timeout, through the pure-Go modernc.org/sqlite driver so the server
// cross-compiles without cgo. Schema changes are only ever made by adding a
// file to migrations/; nothing alters tables at run time.
package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Sarthaks-24/podium/internal/db/migrations"
	"modernc.org/sqlite" // also registers the "sqlite" driver, used read-only by "podium-server check"
)

// migrationFS holds the schema files (package migrations).
var migrationFS = migrations.FS

// ErrInUse means another SQLite connection still has the database open.
var ErrInUse = errors.New("database is in use")

const (
	sqliteBusyCode   = 5
	sqliteLockedCode = 6
)

// MaxConns is the size of the connection pool.
const MaxConns = 8

// pragmas are applied to every pooled connection.
var pragmas = []string{
	"busy_timeout(5000)",
	"journal_mode(WAL)",
	"synchronous(NORMAL)",
	"foreign_keys(1)",
}

// Open opens (creating if needed) the database at path. Write transactions
// begin IMMEDIATE so concurrent writers queue on the busy timeout instead of
// failing with SQLITE_BUSY halfway through.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	groupWritable(path)
	q := make([]string, 0, len(pragmas)+1)
	for _, p := range pragmas {
		q = append(q, "_pragma="+p)
	}
	q = append(q, "_txlock=immediate")
	connector, err := sqlite.NewConnector(path + "?" + strings.Join(q, "&"))
	if err != nil {
		return nil, err
	}
	// Writes take turns in Go (writegate.go); reads run in parallel on the
	// other connections. Eight connections let reads go on while writers
	// queue; each carries its own page cache (2 MB at most).
	d := sql.OpenDB(gatedConnector{Connector: connector, gate: newWriteGate()})
	d.SetMaxOpenConns(MaxConns)
	d.SetMaxIdleConns(MaxConns)
	d.SetConnMaxIdleTime(5 * time.Minute)
	if err := d.PingContext(ctx); err != nil {
		d.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	var mode string
	if err := d.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		d.Close()
		return nil, fmt.Errorf("open database: journal_mode is %q, want wal (%v)", mode, err)
	}
	return d, nil
}

// OpenExclusive opens a database with one connection and holds an exclusive
// SQLite lock until the returned handle is closed. It returns ErrInUse when
// another connection has the database open.
func OpenExclusive(ctx context.Context, path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	q := make([]string, 0, len(pragmas)+2)
	for _, p := range pragmas {
		if strings.HasPrefix(p, "busy_timeout(") {
			p = "busy_timeout(0)"
		}
		q = append(q, "_pragma="+p)
	}
	q = append(q, "_pragma=locking_mode(EXCLUSIVE)", "_txlock=immediate")
	connector, err := sqlite.NewConnector(path + "?" + strings.Join(q, "&"))
	if err != nil {
		return nil, err
	}
	d := sql.OpenDB(connector)
	d.SetMaxOpenConns(1)
	d.SetMaxIdleConns(1)
	if err := d.PingContext(ctx); err != nil {
		return failExclusive(d, err)
	}
	var mode string
	if err := d.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return failExclusive(d, err)
	}
	if mode != "wal" {
		d.Close()
		return nil, fmt.Errorf("open database exclusively: journal_mode is %q, want wal", mode)
	}
	if _, err := d.ExecContext(ctx, "BEGIN EXCLUSIVE"); err != nil {
		return failExclusive(d, err)
	}
	if _, err := d.ExecContext(ctx, "COMMIT"); err != nil {
		return failExclusive(d, err)
	}
	groupWritable(path)
	return d, nil
}

func failExclusive(d *sql.DB, err error) (*sql.DB, error) {
	_ = d.Close()
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		code := sqliteErr.Code() & 0xff
		if code == sqliteBusyCode || code == sqliteLockedCode {
			return nil, fmt.Errorf("%w: %v", ErrInUse, err)
		}
	}
	return nil, err
}

// groupWritable makes the database file mode 0660, creating it empty
// when it does not exist (SQLite treats an empty file as a new database).
// Litestream runs as its own user in the server's group and must write
// the database for its checkpoints; SQLite gives the -wal and -shm
// files the database file's mode, so they follow. Best effort: on a
// filesystem without Unix modes nothing changes.
func groupWritable(path string) {
	if f, err := os.OpenFile(path, os.O_RDONLY|os.O_CREATE, 0o660); err == nil {
		f.Close()
	}
	if fi, err := os.Stat(path); err == nil && fi.Mode().Perm()&0o060 != 0o060 {
		os.Chmod(path, fi.Mode().Perm()|0o060)
	}
}

// Migrate applies every migration in migrations/ that has not run yet, in
// file-name order, each in its own transaction. It returns the names applied.
func Migrate(ctx context.Context, d *sql.DB) ([]string, error) {
	return MigrateTo(ctx, d, "")
}

// MigrateTo is Migrate stopping after the migration named last (without
// ".sql"); an empty last applies them all. Tests use it to build the
// schema of an older release and migrate it with fixtures in place.
func MigrateTo(ctx context.Context, d *sql.DB, last string) ([]string, error) {
	if _, err := d.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY,
		applied_at INTEGER NOT NULL
	) STRICT`); err != nil {
		return nil, fmt.Errorf("create schema_migrations: %w", err)
	}
	names, err := migrationNames()
	if err != nil {
		return nil, err
	}
	if err := refuseUnknown(ctx, d, names); err != nil {
		return nil, err
	}
	var applied []string
	for _, name := range names {
		version := strings.TrimSuffix(path.Base(name), ".sql")
		body, err := migrationFS.ReadFile(name)
		if err != nil {
			return applied, err
		}
		ran, err := apply(ctx, d, version, string(body))
		if err != nil {
			return applied, fmt.Errorf("migration %s: %w", version, err)
		}
		if ran {
			applied = append(applied, version)
		}
		if version == last {
			break
		}
	}
	return applied, nil
}

func migrationNames() ([]string, error) {
	return migrations.Files(), nil
}

// v2FirstMigration is the first migration of every database made before
// v3 squashed the schema into one file. v3 does not upgrade those.
const v2FirstMigration = "0001_identity"

// refuseUnknown fails when the database records a migration this binary
// does not have: either a database from before v3, or an older binary
// running against a newer schema.
func refuseUnknown(ctx context.Context, d *sql.DB, names []string) error {
	known := make(map[string]bool, len(names))
	for _, n := range names {
		known[strings.TrimSuffix(path.Base(n), ".sql")] = true
	}
	rows, err := d.QueryContext(ctx, "SELECT version FROM schema_migrations ORDER BY version")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return err
		}
		if v == v2FirstMigration && !known[v] {
			return fmt.Errorf("this database predates v3 (it has migration %s); v3 installs fresh and does not upgrade it. Move the database file away to start empty, or restore a v3 backup", v)
		}
		if !known[v] {
			return fmt.Errorf("database has migration %s, which this binary does not know; it was written by a newer podium-server, so upgrade instead of rolling back", v)
		}
	}
	return rows.Err()
}

// foreignKeysOff, as a migration's first line, runs it with foreign keys
// off: SQLite's 12-step table rebuild, the only way to change a CHECK,
// drops a table other tables reference, which with them on would run the
// children's ON DELETE actions.
const foreignKeysOff = "-- podium: foreign_keys off"

// apply runs one migration unless it already ran. The check and the change
// share one IMMEDIATE transaction, so two processes starting together
// cannot both apply it. PRAGMA foreign_keys cannot change inside a
// transaction, so a migration that needs them off says so on its first
// line and runs on a connection of its own (applyKeysOff).
func apply(ctx context.Context, d *sql.DB, version, body string) (bool, error) {
	if strings.HasPrefix(body, foreignKeysOff) {
		return applyKeysOff(ctx, d, version, body)
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	return applyIn(ctx, tx, version, body, false)
}

// applyKeysOff runs a migration with foreign keys off on a dedicated
// connection, refuses to commit if PRAGMA foreign_key_check finds a broken
// reference, and then discards the connection, so one with foreign keys
// off never serves a request.
func applyKeysOff(ctx context.Context, d *sql.DB, version, body string) (bool, error) {
	conn, err := d.Conn(ctx)
	if err != nil {
		return false, err
	}
	defer func() {
		conn.Raw(func(any) error { return driver.ErrBadConn })
		conn.Close()
	}()
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return false, err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	return applyIn(ctx, tx, version, body, true)
}

func applyIn(ctx context.Context, tx *sql.Tx, version, body string, checkKeys bool) (bool, error) {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations WHERE version = ?", version).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, body); err != nil {
		return false, err
	}
	if checkKeys {
		var broken int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check").Scan(&broken); err != nil {
			return false, err
		}
		if broken > 0 {
			return false, fmt.Errorf("%d rows would break a foreign key; nothing was changed", broken)
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)",
		version, time.Now().UnixMilli()); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
