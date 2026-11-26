package battles

import (
	"fmt"
	"testing"
)

const minute = int64(60 * 1000)

func rp(id int64, rating, place int) RatePlayer {
	return RatePlayer{UserID: id, Rating: rating, Place: place}
}

func changes(t *testing.T, ps []RatePlayer, prior [][]int64) map[int64]RateResult {
	t.Helper()
	out := map[int64]RateResult{}
	for _, r := range Rate(ps, prior) {
		out[r.UserID] = r
	}
	return out
}

// The worked examples of the plan, section 3.6.
func TestRateGolden(t *testing.T) {
	cases := []struct {
		name  string
		ps    []RatePlayer
		prior [][]int64
		want  map[int64]int
	}{
		{"two players", []RatePlayer{rp(1, 1200, 1), rp(2, 1200, 2)}, nil, map[int64]int{1: 16, 2: -16}},
		{"unequal", []RatePlayer{rp(1, 1300, 1), rp(2, 1200, 2)}, nil, map[int64]int{1: 12, 2: -12}},
		{"tie", []RatePlayer{rp(1, 1200, 1), rp(2, 1200, 1)}, nil, map[int64]int{1: 0, 2: 0}},
		{"three players", []RatePlayer{rp(1, 1200, 1), rp(2, 1200, 2), rp(3, 1200, 3)}, nil, map[int64]int{1: 16, 2: 0, 3: -16}},
		{"repeat pair", []RatePlayer{rp(1, 1200, 1), rp(2, 1200, 2)}, [][]int64{{1, 2}}, map[int64]int{1: 8, 2: -8}},
		{"third repeat", []RatePlayer{rp(1, 1200, 1), rp(2, 1200, 2)}, [][]int64{{1, 2}, {2, 1}}, map[int64]int{1: 0, 2: 0}},
		{"three players one repeat pair", []RatePlayer{rp(1, 1200, 1), rp(2, 1200, 2), rp(3, 1200, 3)}, [][]int64{{1, 2}}, map[int64]int{1: 12, 2: 4, 3: -16}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := changes(t, c.ps, c.prior)
			for id, want := range c.want {
				r := got[id]
				if r.After-r.Before != want {
					t.Errorf("player %d: change %d, want %d", id, r.After-r.Before, want)
				}
			}
		})
	}
}

func TestRateRepeatPairOpponents(t *testing.T) {
	got := changes(t, []RatePlayer{rp(1, 1200, 1), rp(2, 1200, 2)}, [][]int64{{1, 2}, {1, 2}})
	if len(got[1].Opponents) != 0 || len(got[2].Opponents) != 0 {
		t.Fatalf("zero-weight pair listed as opponents: %v %v", got[1].Opponents, got[2].Opponents)
	}
}

func TestRateFifteenPlayers(t *testing.T) {
	var ps []RatePlayer
	for i := 1; i <= 15; i++ {
		ps = append(ps, rp(int64(i), 1200, i))
	}
	got := changes(t, ps, nil)
	sum := 0
	for i := 1; i <= 15; i++ {
		r := got[int64(i)]
		if len(r.Opponents) != 14 {
			t.Fatalf("player %d has %d opponents", i, len(r.Opponents))
		}
		sum += r.After - r.Before
	}
	// K = 32/14. First place wins 14 pairs: 14 x 0.5 x K = 16. Last loses 16.
	if got[1].After-got[1].Before != 16 || got[15].After-got[15].Before != -16 {
		t.Errorf("first %d last %d", got[1].After-got[1].Before, got[15].After-got[15].Before)
	}
	if got[8].After-got[8].Before != 0 {
		t.Errorf("middle %d", got[8].After-got[8].Before)
	}
	if sum != 0 {
		t.Errorf("changes sum to %d", sum)
	}
}

func TestRateJudgeErrorPlayerIsLeftOut(t *testing.T) {
	ps := []RatePlayer{rp(1, 1200, 1), {UserID: 2, Rating: 1200, Place: 2, JudgeError: true}, rp(3, 1200, 3)}
	got := changes(t, ps, nil)
	if r := got[2]; r.After != r.Before || len(r.Opponents) != 0 || r.Note != NoteJudgeError {
		t.Errorf("judge error player: %+v", r)
	}
	// With the judge-error player out, A and C are a plain two-player battle.
	if got[1].After-got[1].Before != 16 || got[3].After-got[3].Before != -16 {
		t.Errorf("A %d C %d", got[1].After-got[1].Before, got[3].After-got[3].Before)
	}
}

func TestRateRoundsHalfAwayFromZero(t *testing.T) {
	// 1300 vs 1200 gives 11.52; check a negative: B loses 11.52 -> -12.
	got := changes(t, []RatePlayer{rp(1, 1300, 1), rp(2, 1200, 2)}, nil)
	if got[2].After-got[2].Before != -12 {
		t.Errorf("got %d", got[2].After-got[2].Before)
	}
}

func sub(pos int, atMin int64, verdict string, solved bool) SubmitRow {
	return SubmitRow{Position: pos, At: 1000 + atMin*minute, Verdict: verdict, Solved: solved}
}

func TestScorePenalties(t *testing.T) {
	cases := []struct {
		name       string
		rows       []SubmitRow
		solved     int
		wrong      int
		timeMin    int64
		judgeError bool
	}{
		{"nothing", nil, 0, 0, 0, false},
		{"one solve", []SubmitRow{sub(1, 10, "accepted", true)}, 1, 0, 10, false},
		{"wrong then solve", []SubmitRow{sub(1, 4, "wrong_answer", false), sub(1, 10, "accepted", true)}, 1, 1, 15, false},
		{"wrong on unsolved costs nothing", []SubmitRow{sub(1, 4, "wrong_answer", false), sub(2, 6, "accepted", true)}, 1, 0, 6, false},
		{"submits after the solve are ignored", []SubmitRow{sub(1, 5, "accepted", true), sub(1, 8, "wrong_answer", false), sub(1, 9, "accepted", true)}, 1, 0, 5, false},
		{"two problems", []SubmitRow{sub(1, 5, "accepted", true), sub(2, 7, "wrong_answer", false), sub(2, 12, "accepted", true)}, 2, 1, 5 + 12 + 5, false},
		{"judge error before a later solve is no wrong", []SubmitRow{sub(1, 3, VerdictJudgeError, false), sub(1, 9, "accepted", true)}, 1, 0, 9, false},
		{"judge error on an unsolved problem", []SubmitRow{sub(1, 3, VerdictJudgeError, false)}, 0, 0, 0, true},
		{"unjudged is no wrong", []SubmitRow{sub(1, 3, "", false), sub(1, 9, "accepted", true)}, 1, 0, 9, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := Score(1000, 7, c.rows)
			if st.Solved != c.solved || st.Wrong != c.wrong || st.TimeMs != c.timeMin*minute || st.JudgeError != c.judgeError {
				t.Errorf("got solved %d wrong %d time %d min error %v", st.Solved, st.Wrong, st.TimeMs/minute, st.JudgeError)
			}
		})
	}
}

func TestPlaces(t *testing.T) {
	st := []Standing{
		{UserID: 1, Solved: 1, TimeMs: 10 * minute},
		{UserID: 2, Solved: 2, TimeMs: 40 * minute},
		{UserID: 3, Solved: 2, TimeMs: 30 * minute},
		{UserID: 4, Solved: 1, TimeMs: 10 * minute},
		{UserID: 5, Solved: 0},
		{UserID: 6, Solved: 0},
	}
	AssignPlaces(st)
	want := map[int64]int{3: 1, 2: 2, 1: 3, 4: 3, 5: 5, 6: 5}
	for _, s := range st {
		if s.Place != want[s.UserID] {
			t.Errorf("player %d place %d, want %d", s.UserID, s.Place, want[s.UserID])
		}
	}
}

func TestRatedRule(t *testing.T) {
	cases := []struct {
		choice  bool
		by      string
		solvers int
		rated   bool
		reason  string
	}{
		{true, "timer", 2, true, ""},
		{true, "all_finished", 3, true, ""},
		{true, "timer", 1, false, ReasonTooFewSolvers},
		{true, "timer", 0, false, ReasonTooFewSolvers},
		{true, "host", 5, false, ReasonHostEnded},
		{true, "admin", 5, false, ReasonAdminEnded},
		{false, "timer", 5, false, ReasonHostChose},
		{false, "host", 5, false, ReasonHostChose},
		{false, "admin", 0, false, ReasonHostChose},
		{true, "admin", 0, false, ReasonAdminEnded},
		{true, "host", 0, false, ReasonHostEnded},
	}
	for i, c := range cases {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			rated, reason := RatedRule(c.choice, c.by, c.solvers)
			if rated != c.rated || reason != c.reason {
				t.Errorf("got %v %q, want %v %q", rated, reason, c.rated, c.reason)
			}
		})
	}
}
