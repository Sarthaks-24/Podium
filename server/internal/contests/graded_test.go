package contests

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// gradedRig is a graded contest with one problem worth 100 and four
// students (ids 2 to 5, plus user 1 the owner).
func gradedRig(t *testing.T, mutate func(*Edit)) (*svcRig, *Contest) {
	t.Helper()
	r := newSvc(t)
	execNoFK(t, r, `INSERT INTO users (id, email, name, role, created_at) VALUES
		(4, 'chen@college.edu', 'Chen', 'student', 0), (5, 'dara@college.edu', 'Dara', 'student', 0)`)
	bankProblem(t, r, 1)
	c := r.contest(t, func(e *Edit) {
		e.Graded = true
		if mutate != nil {
			mutate(e)
		}
	})
	if _, err := r.svc.SetProblems(context.Background(), c.ID, []ProblemChoice{{ProblemID: 1, Label: "A"}}, owner, nil); err != nil {
		t.Fatal(err)
	}
	return r, c
}

// submit writes one judged non-practice Submit for the user, earning n.
func (r *svcRig) submit(t *testing.T, c *Contest, user int64, n int, minute int, practice bool) {
	t.Helper()
	p := 0
	if practice {
		p = 1
	}
	execNoFK(t, r, fmt.Sprintf(`INSERT INTO submissions (problem_id, contest_id, user_id, kind, language, source, source_sha, state, verdict, score, result, earned, created_at, practice)
		VALUES (1, %d, %d, 'submit', 'cpp17', 'x', 'x', 'done', 'WA', %d, '', '[%d]', %d, %d)`, c.ID, user, n, n, at(minute).UnixMilli(), p))
}

func (r *svcRig) opened(t *testing.T, c *Contest, user int64) {
	t.Helper()
	execNoFK(t, r, fmt.Sprintf(`INSERT INTO contest_starts (contest_id, user_id, started_at, honour_accepted_at) VALUES (%d, %d, %d, %d)`, c.ID, user, t0.UnixMilli(), t0.UnixMilli()))
}

func TestGradedDefaultsToUngraded(t *testing.T) {
	r := newSvc(t)
	c := r.contest(t, nil)
	if c.Graded {
		t.Fatal("a contest made without graded is graded")
	}
	res, err := r.svc.GradedResult(context.Background(), c.ID)
	if err != nil || res.Graded || len(res.Field) != 0 {
		t.Fatalf("ungraded result %+v (%v)", res, err)
	}
}

func TestGradedLockedFromStart(t *testing.T) {
	r := newSvc(t) // the clock is an hour before the start
	ctx := context.Background()
	c := r.contest(t, nil)
	edit := func(c *Contest, graded bool) Edit {
		return Edit{Title: c.Title, StartsAt: c.Schedule.StartsAt, EndsAt: c.Schedule.EndsAt, PracticeAfterEnd: true, MinGapS: 30,
			MaxPerProblem: 15, Languages: c.Languages, FreezeMinutes: 30, Graded: graded}
	}
	u, err := r.svc.Update(ctx, c.ID, edit(c, true), owner)
	if err != nil || !u.Graded {
		t.Fatalf("change before the start: %v graded=%v", err, u != nil && u.Graded)
	}
	if n := count(t, r, `SELECT count(*) FROM contest_audit WHERE contest_id = ? AND action = ? AND details LIKE '%"graded"%'`, c.ID, AuditSettings); n != 1 {
		t.Errorf("audit rows naming graded: %d, want 1", n)
	}
	*r.now = at(1)
	_, err = r.svc.Update(ctx, c.ID, edit(u, false), owner)
	var fe FieldErrors
	if !errors.As(err, &fe) || fe["graded"] != "Graded can't change after the contest starts." {
		t.Fatalf("change after the start: %v", err)
	}
	if got, _ := r.svc.Get(ctx, c.ID); !got.Graded {
		t.Error("graded changed after the start")
	}
	// Saving the form with the same value still works after the start.
	if _, err := r.svc.Update(ctx, c.ID, edit(u, true), owner); err != nil {
		t.Errorf("same value after the start: %v", err)
	}
}

func TestContestBeforeTheUpgradeStaysUngraded(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	// A contest row written without the column, as every old row is.
	execNoFK(t, r, fmt.Sprintf(`INSERT INTO contests (id, slug, title, starts_at, ends_at, created_at, updated_at) VALUES (9, 'old', 'Old', %d, %d, 0, 0)`,
		at(-600).UnixMilli(), at(-480).UnixMilli()))
	c, err := r.svc.Get(ctx, 9)
	if err != nil || c.Graded {
		t.Fatalf("old contest graded=%v (%v)", c != nil && c.Graded, err)
	}
	e := Edit{Title: "Old", StartsAt: c.Schedule.StartsAt, EndsAt: c.Schedule.EndsAt, PracticeAfterEnd: true, MinGapS: 30,
		MaxPerProblem: 15, Languages: []string{"cpp17"}, Graded: true}
	if _, err := r.svc.Update(ctx, 9, e, owner); err == nil {
		t.Error("an old contest was made graded after it started")
	}
}

func TestGradedResultField(t *testing.T) {
	r, c := gradedRig(t, nil)
	ctx := context.Background()
	r.submit(t, c, 2, 100, 10, false) // Asha: top
	r.submit(t, c, 3, 40, 20, false)  // user 3: lower
	r.opened(t, c, 4)                 // Chen opened, no Submit
	r.submit(t, c, 5, 90, 30, true)   // Dara: practice only
	execNoFK(t, r, `INSERT INTO users (id, email, name, role, created_at) VALUES (6, 'eli@college.edu', 'Eli', 'student', 0)`)
	r.submit(t, c, 6, 70, 15, false) // Eli: submitted, then excluded
	execNoFK(t, r, fmt.Sprintf(`INSERT INTO integrity_cases (contest_id, user_id, decision, reason, decided_by, decided_at) VALUES (%d, 6, 'excluded', 'copied', 1, 1)`, c.ID))
	r.submit(t, c, 1, 100, 12, false) // the owner is not a student

	*r.now = at(130)
	res, err := r.svc.GradedResult(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Graded || !res.Final {
		t.Fatalf("graded %v final %v", res.Graded, res.Final)
	}
	if len(res.Field) != 2 || res.Field[0].UserID != 2 || res.Field[0].Total != 100 || res.Field[1].UserID != 3 || res.Field[1].Total != 40 {
		t.Errorf("field %+v, want users 2 (100) then 3 (40)", res.Field)
	}
	if len(res.Excluded) != 1 || res.Excluded[0] != 6 {
		t.Errorf("excluded %v, want [6]", res.Excluded)
	}
	if res.Version < 0 {
		t.Errorf("version %d", res.Version)
	}
}

func TestGradedResultFinality(t *testing.T) {
	cases := []struct {
		name   string
		hold   bool
		reveal bool
		now    time.Time
		ext    int
		want   bool
	}{
		{"running", false, false, at(60), 0, false},
		{"over for everyone", false, false, at(125), 0, true},
		{"still inside a personal extension", false, false, at(125), 30, false},
		{"after the personal extension", false, false, at(155), 30, true},
		{"held, not revealed", true, false, at(200), 0, false},
		{"held and revealed", true, true, at(200), 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, c := gradedRig(t, func(e *Edit) { e.HoldReveal = tc.hold })
			ctx := context.Background()
			r.submit(t, c, 2, 100, 10, false)
			if tc.ext > 0 {
				execNoFK(t, r, fmt.Sprintf("INSERT INTO contest_extensions (contest_id, user_id, minutes) VALUES (%d, 2, %d)", c.ID, tc.ext))
			}
			*r.now = tc.now
			if tc.reveal {
				cc, _ := r.svc.Get(ctx, c.ID)
				if err := r.svc.Reveal(ctx, cc, owner); err != nil {
					t.Fatal(err)
				}
			}
			res, err := r.svc.GradedResult(ctx, c.ID)
			if err != nil || res.Final != tc.want {
				t.Fatalf("final = %v (%v), want %v", res != nil && res.Final, err, tc.want)
			}
		})
	}
}
