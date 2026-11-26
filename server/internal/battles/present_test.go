package battles

import (
	"testing"

	"github.com/Sarthaks-24/podium/internal/auth"
)

func TestPresent(t *testing.T) {
	cases := []struct {
		viewer auth.Role
		want   Shown
	}{
		{auth.Student, Shown{Name: "Fast Fox"}},
		{auth.Role(""), Shown{Name: "Fast Fox"}},
		{auth.Organiser, Shown{Name: "Fast Fox"}},
		{auth.Admin, Shown{Name: "Asha Rao", BattleName: "Fast Fox"}},
		{auth.Owner, Shown{Name: "Asha Rao", BattleName: "Fast Fox"}},
	}
	for _, c := range cases {
		if got := Present(c.viewer, "Asha Rao", "Fast Fox"); got != c.want {
			t.Errorf("Present(%q) = %+v, want %+v", c.viewer, got, c.want)
		}
	}
}
