package points

import (
	"testing"

	"github.com/Sarthaks-24/podium/internal/contests"
)

// field builds a field from totals, best first, giving everyone a distinct
// last improvement so only equal totals with equal times tie.
func field(totals ...int) []contests.GradedRow {
	out := make([]contests.GradedRow, len(totals))
	for i, t := range totals {
		out[i] = contests.GradedRow{UserID: int64(i + 1), Total: t, LastImprovementS: int64(10 * (i + 1))}
	}
	return out
}

// The golden table of the plan (section 3.7).
func TestAwardGolden(t *testing.T) {
	cases := []struct {
		name  string
		field []contests.GradedRow
		user  int64
		place int
		pts   int
	}{
		{"N=1 gives 100", field(50), 1, 1, 100},
		{"N=2 first", field(50, 40), 1, 1, 100},
		{"N=2 second", field(50, 40), 2, 2, 10},
		{"N=20 first", twenty(), 1, 1, 100},
		{"N=20 place 11", twenty(), 11, 11, 53},
		{"N=20 last", twenty(), 20, 20, 10},
		{"N=20 two tied at 3", tiedAtThree(), 3, 3, 91},
		{"N=20 the other tied at 3", tiedAtThree(), 4, 3, 91},
		{"N=20 after the tie is place 5", tiedAtThree(), 5, 5, 81},
		{"N=5 place 4 rounds half up", field(50, 40, 30, 20, 10), 4, 4, 33},
		{"N=1 with a total of 0 gives 10", field(0), 1, 1, 10},
		{"a total of 0 gets 10 even in front", []contests.GradedRow{{UserID: 1}, {UserID: 2}}, 1, 1, 10},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got *AwardRow
			rows := Award(tc.field)
			if len(rows) != len(tc.field) {
				t.Fatalf("%d awards for a field of %d", len(rows), len(tc.field))
			}
			for i := range rows {
				if rows[i].UserID == tc.user {
					got = &rows[i]
				}
				if rows[i].Field != len(tc.field) {
					t.Errorf("field %d, want %d", rows[i].Field, len(tc.field))
				}
			}
			if got == nil || got.Place != tc.place || got.Points != tc.pts {
				t.Errorf("user %d: %+v, want place %d points %d", tc.user, got, tc.place, tc.pts)
			}
		})
	}
}

func twenty() []contests.GradedRow {
	t := make([]int, 20)
	for i := range t {
		t[i] = 200 - i
	}
	return field(t...)
}

// Two students share place 3 (same total and same time); N is 20.
func tiedAtThree() []contests.GradedRow {
	f := twenty()
	f[3].Total, f[3].LastImprovementS = f[2].Total, f[2].LastImprovementS
	for i := 4; i < len(f); i++ {
		f[i].Total = 100 - i
	}
	return f
}

func TestAwardEmptyField(t *testing.T) {
	if got := Award(nil); len(got) != 0 {
		t.Errorf("empty field gave %v", got)
	}
}

// Award does not depend on the order it is given the field in.
func TestAwardIgnoresInputOrder(t *testing.T) {
	f := field(50, 40, 30)
	f[0], f[2] = f[2], f[0]
	for _, a := range Award(f) {
		want := map[int64]int{1: 100, 2: 55, 3: 10}[a.UserID]
		if a.Points != want {
			t.Errorf("user %d got %d, want %d", a.UserID, a.Points, want)
		}
	}
}
