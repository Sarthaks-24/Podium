package seb

import (
	"strings"
	"testing"
)

func TestLimitsInvariants(t *testing.T) {
	if len(MasterCodeAlphabet) != 32 {
		t.Fatalf("MasterCodeAlphabet len = %d, want 32", len(MasterCodeAlphabet))
	}
	seen := map[rune]bool{}
	for _, r := range MasterCodeAlphabet {
		if seen[r] {
			t.Errorf("duplicate character %q in MasterCodeAlphabet", r)
		}
		seen[r] = true
		if strings.ContainsRune("01IO", r) {
			t.Errorf("look-alike character %q in MasterCodeAlphabet", r)
		}
	}
	for i := 1; i < len(LoginDelays); i++ {
		if LoginDelays[i] < LoginDelays[i-1] {
			t.Errorf("LoginDelays[%d] (%v) < LoginDelays[%d] (%v)", i, LoginDelays[i], i-1, LoginDelays[i-1])
		}
	}
	if LoginDelays[len(LoginDelays)-1] != LoginDelayCap {
		t.Errorf("last LoginDelays = %v, want LoginDelayCap %v", LoginDelays[len(LoginDelays)-1], LoginDelayCap)
	}
	for _, k := range []string{FlagNotInSEB, FlagEnvironment, FlagSecondLogin, FlagRelaunchNoPIN} {
		if !ValidFlagKind(k) {
			t.Errorf("ValidFlagKind(%q) = false, want true", k)
		}
	}
	if ValidFlagKind("seb_invigilator_code") || ValidFlagKind("side_panel") || ValidFlagKind("") {
		t.Error("unregistered flag kind accepted")
	}
	if SecretClearGrace < FileEndGrace {
		t.Errorf("SecretClearGrace (%v) < FileEndGrace (%v)", SecretClearGrace, FileEndGrace)
	}
}
