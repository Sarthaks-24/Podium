package battles

import (
	"context"
	"errors"
	"testing"
)

func TestBlockAndUnblock(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	r.user(t, 2, "o@college.edu", "Olga", "organiser")
	if b, err := r.svc.Blocked(ctx, 1); err != nil || b {
		t.Fatalf("fresh student blocked = %v, %v", b, err)
	}
	if err := r.svc.Block(ctx, 1, "spamming rooms"); err != nil {
		t.Fatal(err)
	}
	if b, _ := r.svc.Blocked(ctx, 1); !b {
		t.Error("not blocked after Block")
	}
	if err := r.svc.Block(ctx, 2, ""); !errors.Is(err, ErrNoStudent) {
		t.Errorf("staff: %v", err)
	}
	if err := r.svc.Block(ctx, 99, ""); !errors.Is(err, ErrNoStudent) {
		t.Errorf("unknown: %v", err)
	}
	if err := r.svc.Unblock(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if b, _ := r.svc.Blocked(ctx, 1); b {
		t.Error("still blocked after Unblock")
	}
	if err := r.svc.Unblock(ctx, 1); err != nil {
		t.Errorf("second unblock: %v", err)
	}
	if r.auditCount(t, "battle_blocked") != 1 || r.auditCount(t, "battle_unblocked") != 1 {
		t.Error("expected one blocked and one unblocked audit row")
	}
}

func TestBlockRemovesFromWaitingRoomsOnly(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	r.user(t, 2, "b@college.edu", "Ben", "student")
	r.user(t, 3, "c@college.edu", "Cy", "student")
	for _, q := range []string{
		`INSERT INTO battle_rooms (id, code, host_id, state, topics, difficulty, problem_count, minutes, rated_choice, created_at, rated) VALUES
		 (1, 'AAAA', 2, 'waiting', '[]', 'easy', 1, 20, 1, 0, 0)`,
		`INSERT INTO battle_rooms (id, code, host_id, state, topics, difficulty, problem_count, minutes, rated_choice, created_at, rated) VALUES
		 (2, 'BBBB', 3, 'running', '[]', 'easy', 1, 20, 1, 0, 0)`,
		`INSERT INTO battle_rooms (id, code, host_id, state, topics, difficulty, problem_count, minutes, rated_choice, created_at, rated) VALUES
		 (3, 'CCCC', 1, 'waiting', '[]', 'easy', 1, 20, 1, 0, 0)`,
		`INSERT INTO battle_players (room_id, user_id, joined_at) VALUES (1, 1, 0), (1, 2, 0), (2, 1, 0), (2, 2, 0), (3, 1, 0)`,
	} {
		if _, err := r.svc.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.svc.Block(ctx, 1, ""); err != nil {
		t.Fatal(err)
	}
	rows, _ := r.svc.DB.Query(`SELECT room_id, user_id FROM battle_players ORDER BY room_id, user_id`)
	defer rows.Close()
	var got [][2]int
	for rows.Next() {
		var a, b int
		rows.Scan(&a, &b)
		got = append(got, [2]int{a, b})
	}
	want := [][2]int{{1, 2}, {2, 1}, {2, 2}}
	if len(got) != len(want) {
		t.Fatalf("players left = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("players left = %v, want %v", got, want)
		}
	}
}
