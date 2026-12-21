// Package seb holds what Safe Exam Browser mode needs that is not about one
// contest's rows (v3.0.0 Sheru): the limits and timings every stage shares,
// the four flag kinds, the .seb file builder and its golden test vectors, the
// Config Key check, the SEB user agent parser, secret generation (master
// code, quit path, run password checks) and the in-memory sign-in throttle.
// The contests package owns the rows; httpapi owns the routes and the
// in-memory stream state.
package seb

import "time"

// Default limits and timings for Safe Exam Browser mode (V300-59).
// Every value is an initial assumption held here so stages A to E share one
// source of truth and stage C can tune them in one place.
const (
	// MasterCodeLength is the number of alphabet characters in a generated master quit code,
	// formatted in groups of MasterCodeGroupSize joined by hyphens (V300-95).
	MasterCodeLength = 12

	// MasterCodeGroupSize is the number of characters per hyphen-separated group in a generated master code.
	MasterCodeGroupSize = 4

	// MasterCodeMinLen is the minimum number of alphabet characters in a custom master code
	// (hyphens do not count). Assumption until Q-47 is answered: the code sits in the .seb
	// file as an unsalted SHA-256 hash.
	MasterCodeMinLen = 10

	// MasterCodeMaxLen is the maximum total byte length of a custom master code.
	MasterCodeMaxLen = 64

	// MasterCodeAlphabet is a 32-character alphabet without the look-alikes 0, 1, I and O.
	MasterCodeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

	// QuitPathBytes is the random byte length of a contest's base64url quit path.
	QuitPathBytes = 32

	// RunPasswordMinLen and RunPasswordMaxLen bound a student-made run password.
	RunPasswordMinLen = 8
	RunPasswordMaxLen = 128

	// RunPasswordMaxPerHour caps how many run passwords one student can make per hour.
	RunPasswordMaxPerHour = 5

	// FileTokenTTL is how long a one-use file token stays valid after creation.
	FileTokenTTL = 10 * time.Minute

	// FileEndGrace keeps the contest file accepted past the end time.
	FileEndGrace = 5 * time.Minute

	// SecretClearGrace waits after a contest's final end before Retain nulls
	// contest SEB secrets, keeping FileEndGrace and post-end plain exits working.
	SecretClearGrace = time.Hour

	// LoginDelayCap is the longest per-account delay after repeated wrong logins.
	LoginDelayCap = 30 * time.Second

	// LoginDelayReset clears an account's failed-login delay after this idle period.
	LoginDelayReset = 15 * time.Minute

	// LoginDelayMapMax bounds the in-memory login delay map, evicting the oldest entry.
	LoginDelayMapMax = 5000

	// MaxConcurrentPasswordChecks caps simultaneous password checks before returning 429.
	MaxConcurrentPasswordChecks = 4

	// StreamGrace is how long a SEB-tagged SSE stream may be absent before counting as lost
	// (3 clock ticks of 25 s).
	StreamGrace = 75 * time.Second

	// SecondLoginWindow is the active window within which a login from another
	// client hash raises a seb_second_login flag.
	SecondLoginWindow = 60 * time.Second

	// MaxReconnectLimit is the most reconnects staff can give one student.
	MaxReconnectLimit = 20
	// DefaultReconnectLimit is the default number of relaunch reconnects per student.
	DefaultReconnectLimit = 2

	// RevealWindow is how long a staff reveal remains visible on screen.
	RevealWindow = 60 * time.Second

	// NotInSEBQuietWindow deduplicates seb_not_in_seb flags per client hash.
	NotInSEBQuietWindow = 10 * time.Minute

	// MaxNotInSEBFlags caps contest-level seb_not_in_seb rows stored per contest.
	MaxNotInSEBFlags = 200

	// MaxFlagsPerUser caps SEB flag rows stored per (contest, user).
	MaxFlagsPerUser = 50

	// MaxFlagsPerContest caps anonymous contest-level SEB flag rows per contest.
	MaxFlagsPerContest = 200

	// MaxFailedFileFetchesPerUser and MaxFailedFileFetchesPerContest cap stored
	// failed ('gone' or 'refused') rows in seb_file_fetches so repeated requests
	// for a used, expired or refused token cannot grow the table without bound.
	MaxFailedFileFetchesPerUser    = 20
	MaxFailedFileFetchesPerContest = 500
)

// LoginDelays is the rising per-account delay schedule on failed SEB logins,
// capped at LoginDelayCap.
var LoginDelays = [...]time.Duration{
	0,
	0,
	2 * time.Second,
	5 * time.Second,
	10 * time.Second,
	LoginDelayCap,
}

// Registered SEB flag kinds (V300-58, V300-70).
const (
	// FlagNotInSEB records a login page request without a SEB user-agent token (contest-level).
	FlagNotInSEB = "seb_not_in_seb"
	// FlagEnvironment records a missing or mismatched Config Key header.
	FlagEnvironment = "seb_environment"
	// FlagSecondLogin records a second SEB login within SecondLoginWindow from another client hash.
	FlagSecondLogin = "seb_second_login"
	// FlagRelaunchNoPIN records a run-password login after heartbeats stopped during the exam.
	FlagRelaunchNoPIN = "seb_relaunch_no_pin"
)

// ValidFlagKind reports whether kind is one of the four registered SEB flag kinds.
func ValidFlagKind(kind string) bool {
	switch kind {
	case FlagNotInSEB, FlagEnvironment, FlagSecondLogin, FlagRelaunchNoPIN:
		return true
	}
	return false
}
