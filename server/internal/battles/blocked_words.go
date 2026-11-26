package battles

import "strings"

// blockedWords are whole words a battle name may not contain: the list the
// owner approved on 2026-11-26 (English and transliterated Hindi). A name is
// split at spaces, underscores and hyphens; each part is lowercased and has
// 0, 1, 3, @ and $ mapped to o, i, e, a and s before it is looked up, so only
// whole words match ("Hancock" is allowed, "cock" is not).
var blockedWords = map[string]bool{
	"ass":          true,
	"asshole":      true,
	"bastard":      true,
	"bitch":        true,
	"bollocks":     true,
	"bullshit":     true,
	"cock":         true,
	"crap":         true,
	"cunt":         true,
	"damn":         true,
	"dick":         true,
	"dildo":        true,
	"douche":       true,
	"fag":          true,
	"faggot":       true,
	"fuck":         true,
	"fucker":       true,
	"fucking":      true,
	"motherfucker": true,
	"nigga":        true,
	"nigger":       true,
	"paki":         true,
	"penis":        true,
	"piss":         true,
	"porn":         true,
	"pussy":        true,
	"rape":         true,
	"rapist":       true,
	"retard":       true,
	"shit":         true,
	"shitty":       true,
	"slut":         true,
	"spastic":      true,
	"tit":          true,
	"tits":         true,
	"twat":         true,
	"vagina":       true,
	"wank":         true,
	"wanker":       true,
	"whore":        true,
	"chutiya":      true,
	"madarchod":    true,
	"behenchod":    true,
	"bhosdike":     true,
	"gandu":        true,
	"harami":       true,
	"lund":         true,
	"randi":        true,
}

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
