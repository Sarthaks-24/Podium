package battles

import (
	"net/http"

	"github.com/Sarthaks-24/podium/internal/auth"
)

// RoomError is a refusal the routes show as it is: a status, a stable code
// and a message that says what happened and what to do.
type RoomError struct {
	Status  int
	Code    string
	Message string
	// Ban is the scope and end of the ban behind a battle_blocked refusal.
	Ban *auth.BanNote
}

func (e *RoomError) Error() string { return e.Message }

// blockedErr is ErrBlocked carrying what the ban lets the student know.
func blockedErr(b *auth.Ban) *RoomError {
	e := *ErrBlocked
	e.Ban = b.Note()
	return &e
}

func refuse(status int, code, msg string) *RoomError {
	return &RoomError{Status: status, Code: code, Message: msg}
}

// Room refusals. Callers compare with errors.Is.
var (
	ErrBlocked        = refuse(http.StatusForbidden, "battle_blocked", "You can't play battles right now. Ask an admin.")
	ErrContestRunning = refuse(http.StatusConflict, "contest_running", "Battles can't start while a contest is running. Try again after it ends.")
	ErrHasOpenRoom    = refuse(http.StatusConflict, "has_open_room", "You already have an open room. End it before making another.")
	ErrInOtherRoom    = refuse(http.StatusConflict, "in_other_room", "You are already in another room. Leave it first.")
	ErrCodeBusy       = refuse(http.StatusServiceUnavailable, "code_busy", "Try again.")
	ErrRateLimited    = refuse(http.StatusTooManyRequests, "rate_limited", "Too many battle requests. Try again in a little while.")
	ErrNoRoom         = refuse(http.StatusNotFound, "not_found", "There is no such room.")
	ErrNotHost        = refuse(http.StatusForbidden, "not_host", "Only the host can do that.")
	ErrNotPlayer      = refuse(http.StatusConflict, "not_player", "You are not in this room.")
	ErrNotWaiting     = refuse(http.StatusConflict, "not_waiting", "This room has already started.")
	ErrNotRunning     = refuse(http.StatusConflict, "not_running", "This battle is not running.")
	ErrNotOpen        = refuse(http.StatusConflict, "not_open", "This battle has already ended.")
	ErrRoomFull       = refuse(http.StatusConflict, "room_full", "This room is full.")
	ErrNoPlayers      = refuse(http.StatusConflict, "no_players", "Nobody is in the room. Join it before you start.")
	ErrNoProblems     = refuse(http.StatusConflict, "no_problems", "No problem matches the room's topics and difficulty right now. Change the settings and try again.")
	ErrGaveUp         = refuse(http.StatusConflict, "gave_up", "You already gave up.")
)

// Is lets errors.Is match a refusal by its code, so a copy still matches.
func (e *RoomError) Is(target error) bool {
	t, ok := target.(*RoomError)
	return ok && t.Code == e.Code
}

func invalid(msg string) *RoomError { return refuse(http.StatusBadRequest, "bad_request", msg) }

// Judging refusals.
var (
	ErrTimeUp        = refuse(http.StatusConflict, "time_up", "Time is up. This battle has ended.")
	ErrNoProblem     = refuse(http.StatusNotFound, "not_found", "There is no such problem in this battle.")
	ErrNoSubmission  = refuse(http.StatusNotFound, "not_found", "There is no such submission.")
	ErrSubmitPending = refuse(http.StatusConflict, "submit_pending", "Your last submission is still being judged. Wait for its result.")
	ErrRunPending    = refuse(http.StatusConflict, "run_pending", "Your last run is still going. Wait for it to finish.")
	ErrRunGap        = refuse(http.StatusTooManyRequests, "rate_limited", "Runs are limited to one every 2 seconds.")
	ErrNotReady      = refuse(http.StatusConflict, "not_ready", "This problem cannot be judged right now. Tell an organiser.")
)
