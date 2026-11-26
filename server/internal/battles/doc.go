// Package battles runs student-versus-student battles: rooms, the problems
// drawn for them, battle submissions and their judging handlers
// (battle_submit, battle_run), scoring and ratings. It owns every battle_*
// table and every battle setting key. It never imports contests,
// submissions, integrity, retention or points: contest code learns about
// battles only through a small interface that wire.go adapts, and the
// separation test fails the build if either side names the other's tables.
package battles
