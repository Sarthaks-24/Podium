package battles

import (
	"math/rand/v2"
	"reflect"
	"testing"
)

var pool = []PoolProblem{
	{ID: 1, Topics: []string{"arrays"}, Difficulty: "easy"},
	{ID: 2, Topics: []string{"arrays", "math"}, Difficulty: "medium"},
	{ID: 3, Topics: []string{"graphs"}, Difficulty: "hard"},
	{ID: 4, Topics: []string{"math"}, Difficulty: "easy"},
	{ID: 5, Topics: []string{"math"}, Difficulty: ""},
}

func pick(spec RoomSpec, solved map[int64]bool) []int64 {
	return Pick(pool, spec, solved, rand.New(rand.NewPCG(1, 2)))
}

func contains(got []int64, want ...int64) bool {
	set := map[int64]bool{}
	for _, g := range got {
		set[g] = true
	}
	for _, w := range want {
		if !set[w] {
			return false
		}
	}
	return true
}

func TestPickMatchesTopicsAndDifficulty(t *testing.T) {
	cases := []struct {
		name string
		spec RoomSpec
		want []int64 // the set that may be returned, count permitting
	}{
		{"any of the topics", RoomSpec{Topics: []string{"arrays"}, Difficulty: "mixed", Count: 5}, []int64{1, 2}},
		{"two topics", RoomSpec{Topics: []string{"arrays", "graphs"}, Difficulty: "mixed", Count: 5}, []int64{1, 2, 3}},
		{"easy only", RoomSpec{Topics: []string{"arrays", "math"}, Difficulty: "easy", Count: 5}, []int64{1, 4}},
		{"mixed takes a problem with no difficulty", RoomSpec{Topics: []string{"math"}, Difficulty: "mixed", Count: 5}, []int64{2, 4, 5}},
		{"a fixed difficulty skips a problem with none", RoomSpec{Topics: []string{"math"}, Difficulty: "hard", Count: 5}, []int64{}},
	}
	for _, tc := range cases {
		got := pick(tc.spec, nil)
		if len(got) != len(tc.want) || !contains(got, tc.want...) {
			t.Errorf("%s: got %v, want the set %v", tc.name, got, tc.want)
		}
	}
}

func TestPickFewerThanAskedAndNone(t *testing.T) {
	if got := pick(RoomSpec{Topics: []string{"graphs"}, Difficulty: "mixed", Count: 3}, nil); !reflect.DeepEqual(got, []int64{3}) {
		t.Errorf("fewer than asked: got %v, want [3]", got)
	}
	if got := pick(RoomSpec{Topics: []string{"trees"}, Difficulty: "mixed", Count: 3}, nil); len(got) != 0 {
		t.Errorf("none: got %v, want none", got)
	}
	if got := pick(RoomSpec{Topics: []string{"arrays"}, Difficulty: "mixed", Count: 1}, nil); len(got) != 1 {
		t.Errorf("count 1: got %v", got)
	}
}

func TestPickPutsSolvedProblemsLast(t *testing.T) {
	spec := RoomSpec{Topics: []string{"arrays", "math"}, Difficulty: "mixed", Count: 3}
	solved := map[int64]bool{1: true, 2: true}
	for seed := uint64(0); seed < 20; seed++ {
		got := Pick(pool, spec, solved, rand.New(rand.NewPCG(seed, 9)))
		if !contains(got, 4, 5) || len(got) != 3 {
			t.Fatalf("seed %d: got %v, want 4 and 5 first, then one solved problem", seed, got)
		}
		if got[2] != 1 && got[2] != 2 {
			t.Fatalf("seed %d: got %v, the solved problem must come last", seed, got)
		}
	}
	// All solved: still returned, nothing refused.
	all := map[int64]bool{1: true, 2: true, 4: true, 5: true}
	if got := pick(spec, all); len(got) != 3 {
		t.Errorf("all solved: got %v, want 3 problems", got)
	}
}

func TestPickIsDeterministicForASeedAndIgnoresInputOrder(t *testing.T) {
	spec := RoomSpec{Topics: []string{"arrays", "math", "graphs"}, Difficulty: "mixed", Count: 3}
	a := Pick(pool, spec, nil, rand.New(rand.NewPCG(5, 5)))
	rev := make([]PoolProblem, len(pool))
	for i, p := range pool {
		rev[len(pool)-1-i] = p
	}
	b := Pick(rev, spec, nil, rand.New(rand.NewPCG(5, 5)))
	if !reflect.DeepEqual(a, b) {
		t.Errorf("same seed, different order of the pool: %v vs %v", a, b)
	}
}
