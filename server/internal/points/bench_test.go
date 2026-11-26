package points

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// BenchmarkSweep times one full sweep over 30 final graded contests of 300
// students each, with a fresh service (empty memory), so every contest is
// computed: the board, the field, the awards and their upserts. The students
// are written straight into the database the way judging leaves them.
func BenchmarkSweep(b *testing.B) {
	const contestCount, students = 30, 300
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		r := newRig(b)
		var users strings.Builder
		users.WriteString(`INSERT INTO users (id, email, name, role, created_at) VALUES `)
		for u := 0; u < students; u++ {
			if u > 0 {
				users.WriteString(",")
			}
			fmt.Fprintf(&users, "(%d, 'b%d@college.edu', 'B%d', 'student', 0)", 1000+u, u, u)
		}
		r.exec(users.String())
		for c := 0; c < contestCount; c++ {
			id := r.contest(true, false)
			tx, err := r.db.Begin()
			if err != nil {
				b.Fatal(err)
			}
			for u := 0; u < students; u++ {
				// Spread totals so places differ, with some ties.
				earned := (u * 7) % 101
				if _, err := tx.Exec(`INSERT INTO submissions (problem_id, contest_id, user_id, kind, language, source, source_sha, state, verdict, score, result, earned, created_at, practice)
					VALUES (1, ?, ?, 'submit', 'cpp17', 'x', 'x', 'done', 'WA', ?, '', ?, ?, 0)`, id, 1000+u, earned, fmt.Sprintf("[%d]", earned), at(10+u%60).UnixMilli()); err != nil {
					b.Fatal(err)
				}
			}
			if err := tx.Commit(); err != nil {
				b.Fatal(err)
			}
			r.cs.Invalidate(id)
		}
		*r.now = at(500)
		fresh := &Service{DB: r.db, Contests: r.cs, Now: r.pts.Now, Budget: time.Hour}
		b.StartTimer()
		if err := fresh.Sweep(context.Background()); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		if fresh.Computed() != contestCount {
			b.Fatalf("computed %d contests, want %d", fresh.Computed(), contestCount)
		}
		var n int
		if err := r.db.QueryRow(`SELECT count(*) FROM contest_points_awards`).Scan(&n); err != nil || n != contestCount*students {
			b.Fatalf("%d awards (%v), want %d", n, err, contestCount*students)
		}
	}
}
