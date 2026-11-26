package battles

import (
	"math/rand/v2"
	"slices"
)

// PoolProblem is an eligible problem as the picker sees it.
type PoolProblem struct {
	ID         int64
	Topics     []string
	Difficulty string // easy, medium, hard, or empty when the organiser set none
}

// RoomSpec is what a room asks for.
type RoomSpec struct {
	Topics     []string
	Difficulty string // easy, medium, hard or mixed
	Count      int
}

func (s RoomSpec) matches(p PoolProblem) bool {
	if s.Difficulty != "mixed" && p.Difficulty != s.Difficulty {
		return false
	}
	for _, t := range p.Topics {
		if slices.Contains(s.Topics, t) {
			return true
		}
	}
	return false
}

// Pick chooses up to spec.Count problem ids from the pool. A problem
// matches when it has any of the room's topics and, unless the room is
// mixed, the room's difficulty (a problem with no difficulty matches only
// mixed). Problems in solved, which a player solved in an earlier battle,
// come last. Inside each group the order is shuffled with rng after the ids
// are sorted, so the same pool and seed always give the same answer. Fewer
// matches than asked returns what there is; none returns an empty slice.
func Pick(pool []PoolProblem, spec RoomSpec, solved map[int64]bool, rng *rand.Rand) []int64 {
	var fresh, seen []int64
	for _, p := range pool {
		if !spec.matches(p) {
			continue
		}
		if solved[p.ID] {
			seen = append(seen, p.ID)
		} else {
			fresh = append(fresh, p.ID)
		}
	}
	shuffle := func(ids []int64) {
		slices.Sort(ids)
		rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	}
	shuffle(fresh)
	shuffle(seen)
	out := append(fresh, seen...)
	if spec.Count >= 0 && len(out) > spec.Count {
		out = out[:spec.Count]
	}
	if out == nil {
		out = []int64{}
	}
	return out
}
