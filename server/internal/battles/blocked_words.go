package battles

import "strings"

// blockedWords are whole words a battle name may not contain. It ships
// empty: the owner has not reviewed a list yet. Add lowercase words here
// once one is approved. A name is split at spaces, underscores and hyphens;
// each part is lowercased and has 0, 1, 3, @ and $ mapped to o, i, e, a and
// s before it is looked up.
var blockedWords = map[string]bool{}

var leet = strings.NewReplacer("0", "o", "1", "i", "3", "e", "@", "a", "$", "s")

// containsBlocked reports whether any whole word of name is in list.
func containsBlocked(list map[string]bool, name string) bool {
	if len(list) == 0 {
		return false
	}
	parts := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return r == ' ' || r == '_' || r == '-' })
	for _, p := range parts {
		if list[leet.Replace(p)] {
			return true
		}
	}
	return false
}
