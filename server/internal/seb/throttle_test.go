package seb

import (
	"strconv"
	"testing"
	"time"
)

func TestLoginThrottleSchedule(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	th := NewLoginThrottle()
	th.Now = func() time.Time { return now }
	want := []time.Duration{0, 0, 2 * time.Second, 5 * time.Second, 10 * time.Second, 30 * time.Second, 30 * time.Second, 30 * time.Second}
	for i, w := range want {
		if got := th.Wait("a@x.test"); got != 0 {
			now = now.Add(got)
		}
		if got := th.Fail("a@x.test"); got != w {
			t.Fatalf("failure %d: delay %v, want %v", i+1, got, w)
		}
	}
	if th.Wait("a@x.test") != LoginDelayCap {
		t.Errorf("Wait after the cap = %v, want %v", th.Wait("a@x.test"), LoginDelayCap)
	}
	if th.Wait("b@x.test") != 0 {
		t.Error("another account must not wait")
	}
}

func TestLoginThrottleResets(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	th := NewLoginThrottle()
	th.Now = func() time.Time { return now }
	for range 4 {
		th.Fail("a@x.test")
	}
	if th.Wait("a@x.test") == 0 {
		t.Fatal("expected a wait after four failures")
	}
	now = now.Add(LoginDelayReset)
	if th.Wait("a@x.test") != 0 {
		t.Error("the delay must clear after the idle reset")
	}
	if got := th.Fail("a@x.test"); got != 0 {
		t.Errorf("first failure after the reset = %v, want 0", got)
	}
	th.Fail("a@x.test")
	th.Fail("a@x.test")
	th.Success("a@x.test")
	if th.Wait("a@x.test") != 0 || th.Len() != 0 {
		t.Error("success must clear the account")
	}
}

func TestLoginThrottleEvictsOldest(t *testing.T) {
	th := NewLoginThrottle()
	for i := range LoginDelayMapMax + 10 {
		th.Fail("u" + strconv.Itoa(i))
	}
	if th.Len() != LoginDelayMapMax {
		t.Fatalf("map holds %d, want %d", th.Len(), LoginDelayMapMax)
	}
	th.mu.Lock()
	_, oldest := th.entries["u0"]
	_, newest := th.entries["u"+strconv.Itoa(LoginDelayMapMax+9)]
	th.mu.Unlock()
	if oldest || !newest {
		t.Errorf("oldest present = %v, newest present = %v", oldest, newest)
	}
}

func TestLoginThrottleConcurrentCap(t *testing.T) {
	th := NewLoginThrottle()
	for range MaxConcurrentPasswordChecks {
		if !th.Acquire() {
			t.Fatal("slot refused under the cap")
		}
	}
	if th.Acquire() {
		t.Fatal("slot granted over the cap")
	}
	th.Release()
	if !th.Acquire() {
		t.Fatal("slot refused after a release")
	}
}

func TestLoginThrottleReserve(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	th := NewLoginThrottle()
	th.Now = func() time.Time { return now }
	for i := 1; i <= 3; i++ {
		if wait, _ := th.Reserve("a@x.test"); wait != 0 {
			t.Fatalf("reserve %d waited %v", i, wait)
		}
	}
	if wait, _ := th.Reserve("a@x.test"); wait != 2*time.Second {
		t.Fatalf("reserve during the delay: wait %v, want 2s", wait)
	}
	th.Success("a@x.test")
	if th.Len() != 0 {
		t.Error("Success must clear the entry")
	}
	th.Reserve("b@x.test")
	th.Refund("b@x.test")
	if th.Len() != 0 {
		t.Error("Refund of the only failure must clear the entry")
	}
}
