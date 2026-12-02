package db

import (
	"context"
	"path/filepath"
	"testing"
)

// 0022 copies each battle_blocks row as a live battles ban. An empty or
// whitespace-only reason gets the filler (over the 10-character minimum);
// a real reason and a NULL by_user (the blocker was deleted) are kept.
func TestBattleBlocksCopiedOnMigrate(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := MigrateTo(ctx, d, "0021_v225_unlimited"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, email, role, created_at) VALUES (1, 'owner@x.edu', 'owner', 1), (2, 'a@x.edu', 'student', 2), (3, 'b@x.edu', 'student', 2), (4, 'c@x.edu', 'student', 2)`,
		`INSERT INTO battle_blocks (user_id, reason, by_user, at) VALUES (2, '', 1, 10), (3, '   ', 1, 20), (4, 'Cheated in a room', NULL, 30)`,
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatalf("%v: %s", err, q)
		}
	}
	if _, err := MigrateTo(ctx, d, "0022_v225_bans"); err != nil {
		t.Fatal(err)
	}
	const filler = "Copied from the battles block list"
	type row struct {
		reason string
		hasBy  bool
		at     int64
	}
	want := map[int64]row{2: {filler, true, 10}, 3: {filler, true, 20}, 4: {"Cheated in a room", false, 30}}
	rows, err := d.QueryContext(ctx, `SELECT user_id, scope, reason, by_user, at, until, lifted_at, lifted_by FROM bans`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var uid, at int64
		var scope, reason string
		var by, until, liftedAt, liftedBy *int64
		if err := rows.Scan(&uid, &scope, &reason, &by, &at, &until, &liftedAt, &liftedBy); err != nil {
			t.Fatal(err)
		}
		w := want[uid]
		if scope != "battles" || reason != w.reason || at != w.at || (by != nil) != w.hasBy || until != nil || liftedAt != nil || liftedBy != nil {
			t.Errorf("user %d: %s %q by %v at %d until %v lifted %v %v", uid, scope, reason, by, at, until, liftedAt, liftedBy)
		}
		n++
	}
	if n != 3 {
		t.Errorf("%d bans, want 3", n)
	}
	var kept int
	if err := d.QueryRowContext(ctx, `SELECT count(*) FROM battle_blocks`).Scan(&kept); err != nil || kept != 3 {
		t.Errorf("battle_blocks has %d rows (%v), want 3", kept, err)
	}
}
