package calib

import (
	"slices"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/judge"
)

// The first touch of memory the cloud host has taken back is about five times
// slower: the v3.0.0 production check reached only 198 MB in 1,126 ms and
// stopped on time, not memory. At that speed the memory bomb must still reach
// its limit with time to spare, and time limit must not count as contained,
// or a broken memory limit could pass.
func TestMemoryBombHasTimeToReachItsLimitOnColdMemory(t *testing.T) {
	i := slices.IndexFunc(Hostile, func(c Case) bool { return c.File == "malloc_2g.cpp" })
	if i < 0 {
		t.Fatal("the memory bomb is missing from the hostile suite")
	}
	c := Hostile[i]
	const limitMB = 256 // RunCase's default, which this case uses
	cold := 1126 * time.Millisecond * limitMB / 198
	if c.MemoryMB != 0 || c.Time < 2*cold {
		t.Errorf("time %s, memory %d MB: want the default memory and at least %s", c.Time, c.MemoryMB, 2*cold)
	}
	if !slices.Equal(c.Want, []judge.Verdict{judge.MemoryLimit}) {
		t.Errorf("want verdicts %v: only a memory limit verdict proves the limit works", c.Want)
	}
}
