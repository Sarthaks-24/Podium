package battles

import (
	"fmt"
	"math"
	"slices"
)

// Why a battle was not rated. The first that applies wins, in this order.
const (
	ReasonHostChose     = "host_chose"
	ReasonAdminEnded    = "admin_ended"
	ReasonHostEnded     = "host_ended"
	ReasonTooFewSolvers = "too_few_solvers"
)

// NoteJudgeError is the weight note of a player left out of the rating
// because a Submit of theirs failed to judge. Finalising reads it back to
// tell who was counted in earlier battles.
const NoteJudgeError = "judge_error"

// Rating constants.
const (
	// StartRating is what every student begins with.
	StartRating = 1200
	// kTotal is the most one player can move in one battle.
	kTotal = 32.0
	// WrongPenalty is the time added for each wrong submission on a problem
	// the player later solves, in milliseconds.
	WrongPenalty = int64(5 * 60 * 1000)
)

// RatedRule says whether a battle changes ratings, and if not why. It is
// rated only when the host chose Rated, the battle ended by the timer or
// because everyone finished, and at least 2 players solved a problem. A host
// end is never rated.
func RatedRule(hostChoseRated bool, endedBy string, solvers int) (bool, string) {
	switch {
	case !hostChoseRated:
		return false, ReasonHostChose
	case endedBy == "admin":
		return false, ReasonAdminEnded
	case endedBy == "host":
		return false, ReasonHostEnded
	case solvers < 2:
		return false, ReasonTooFewSolvers
	}
	return true, ""
}

// SubmitRow is one Submit of a player, as scoring reads it. At is the
// created_at in milliseconds; Verdict is empty while unjudged.
type SubmitRow struct {
	Position int
	At       int64
	Verdict  string
	Solved   bool
}

// SolveTime is one solved problem: the milliseconds from the start to the
// solving Submit.
type SolveTime struct {
	Position int   `json:"position"`
	Ms       int64 `json:"ms"`
}

// Standing is one player's score. TimeMs is the sum of the solve times plus
// the penalties. JudgeError is set when a Submit failed to judge on a
// problem the player never solved.
type Standing struct {
	UserID     int64
	Solved     int
	Wrong      int
	TimeMs     int64
	Solves     []SolveTime
	JudgeError bool
	Place      int
}

// Score reads one player's Submits (oldest first) against the start time. A
// solve time is the solving Submit's created_at minus the start, never the
// time the judge finished. Each wrong submission (judged, not solved, not a
// judge error) before the first solve of that problem adds WrongPenalty.
// Submits after the first solve change nothing.
func Score(startedAt, userID int64, rows []SubmitRow) Standing {
	st := Standing{UserID: userID}
	wrong := map[int]int{}
	solved := map[int]bool{}
	errored := map[int]bool{}
	for _, r := range rows {
		if solved[r.Position] {
			continue
		}
		switch {
		case r.Solved:
			solved[r.Position] = true
			st.Solves = append(st.Solves, SolveTime{r.Position, r.At - startedAt})
		case r.Verdict == VerdictJudgeError:
			errored[r.Position] = true
		case r.Verdict != "":
			wrong[r.Position]++
		}
	}
	for _, s := range st.Solves {
		st.Solved++
		st.Wrong += wrong[s.Position]
		st.TimeMs += s.Ms + int64(wrong[s.Position])*WrongPenalty
	}
	for pos := range errored {
		if !solved[pos] {
			st.JudgeError = true
		}
	}
	return st
}

// AssignPlaces sets Place: most solved first, then lower total time. Players
// equal on both share a place and the next place skips.
func AssignPlaces(st []Standing) {
	for i := range st {
		st[i].Place = 1
		for j := range st {
			if better(st[j], st[i]) {
				st[i].Place++
			}
		}
	}
}

func better(a, b Standing) bool {
	if a.Solved != b.Solved {
		return a.Solved > b.Solved
	}
	return a.TimeMs < b.TimeMs
}

// RatePlayer is one player going into the rating: the rating before the
// battle, the place, and whether a judge error leaves them out.
type RatePlayer struct {
	UserID     int64
	Rating     int
	Place      int
	JudgeError bool
}

// RateResult is the outcome for one player. Opponents are the players they
// were rated against (pairs with weight above 0). Note says in words when a
// repeat pair was down-weighted or a judge error left the player out.
type RateResult struct {
	UserID    int64
	Before    int
	After     int
	Opponents []int64
	Note      string
}

type pair struct{ a, b int64 }

func key(a, b int64) pair {
	if a > b {
		a, b = b, a
	}
	return pair{a, b}
}

// pairWeight is 1 for a pair that has not met in the window, 0.5 for one
// earlier battle, 0 for two or more.
func pairWeight(met int) float64 {
	switch met {
	case 0:
		return 1
	case 1:
		return 0.5
	}
	return 0
}

// Rate computes the rating of every player of a rated battle. prior lists,
// for each finalised rated battle in the 24 hours before this one ended, the
// players who were counted in it. Every two counted players form a pair
// (result 1, 0.5 or 0 by place). A pair's weight falls with the battles the
// two already shared. A player with no pair of weight above 0 changes by 0;
// otherwise K = 32 / the number of such pairs, and each pair adds
// weight x K x (result - expected), summed and rounded half away from zero.
func Rate(players []RatePlayer, prior [][]int64) []RateResult {
	met := map[pair]int{}
	for _, room := range prior {
		for i, a := range room {
			for _, b := range room[i+1:] {
				met[key(a, b)]++
			}
		}
	}
	out := make([]RateResult, len(players))
	for i, p := range players {
		res := RateResult{UserID: p.UserID, Before: p.Rating, After: p.Rating, Opponents: []int64{}}
		if p.JudgeError {
			res.Note = NoteJudgeError
		}
		out[i] = res
	}
	for i, p := range players {
		if p.JudgeError {
			continue
		}
		type opp struct {
			id int64
			w  float64
			r  float64
			e  float64
		}
		var opps []opp
		half, none := 0, 0
		for j, q := range players {
			if i == j || q.JudgeError {
				continue
			}
			w := pairWeight(met[key(p.UserID, q.UserID)])
			switch w {
			case 0.5:
				half++
			case 0:
				none++
			}
			if w == 0 {
				continue
			}
			r := 0.5
			if p.Place < q.Place {
				r = 1
			} else if p.Place > q.Place {
				r = 0
			}
			opps = append(opps, opp{q.UserID, w, r, 1 / (1 + math.Pow(10, float64(q.Rating-p.Rating)/400))})
		}
		res := &out[i]
		if half > 0 {
			res.Note = fmt.Sprintf("half weight with %d", half)
		}
		if none > 0 {
			if res.Note != "" {
				res.Note += ", "
			}
			res.Note += fmt.Sprintf("not counted with %d", none)
		}
		if len(opps) == 0 {
			continue
		}
		k := kTotal / float64(len(opps))
		sum := 0.0
		for _, o := range opps {
			sum += o.w * k * (o.r - o.e)
			res.Opponents = append(res.Opponents, o.id)
		}
		slices.Sort(res.Opponents)
		res.After = p.Rating + int(math.Round(sum))
	}
	return out
}
