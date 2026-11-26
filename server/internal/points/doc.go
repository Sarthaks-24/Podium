// Package points keeps contest points: what a student earns from the
// results of graded contests. It owns the contest_points_* tables and the
// settings keys points_on and points_leaderboard_shown.
//
// An award is one student's points from one graded contest, stored with the
// place and field that earned them. Awards only go up: a rejudge, a late
// extension or a smaller field never lowers or removes one. The only thing
// that removes an award is an integrity exclusion, and a reversal restores
// it. Points are written by a sweep that reads each contest through
// contests.Service.GradedResult, only after the contest is final (over for
// everyone and, when results are held, revealed) and only from then on.
//
// The package imports contests, auth, httpx and db. It never imports
// battles, submissions or integrity, and nothing outside it may name its
// tables (the separation test in internal/separation enforces both).
package points
