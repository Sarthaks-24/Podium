package battles

import "github.com/Sarthaks-24/podium/internal/auth"

// Shown is how one person appears to one viewer. Name is what to print.
// BattleName is set only when Name is a real name, so staff can see both.
type Shown struct {
	Name       string `json:"name"`
	BattleName string `json:"battle_name,omitempty"`
}

// Present is the one place that decides which name a viewer sees. Admins
// and owners see the real name with the battle name beside it; everyone
// else, students and organisers included, sees the battle name only. An
// unknown role is treated as a student.
func Present(viewer auth.Role, realName, battleName string) Shown {
	if viewer == auth.Admin || viewer == auth.Owner {
		return Shown{Name: realName, BattleName: battleName}
	}
	return Shown{Name: battleName}
}
