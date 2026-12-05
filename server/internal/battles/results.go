package battles

import (
	"context"
	"database/sql"
	"errors"
	"sort"

	"github.com/Sarthaks-24/podium/internal/auth"
)

// ErrLeaderboardHidden is what students get while the owner keeps the
// leaderboard switched off.
var ErrLeaderboardHidden = refuse(404, "not_found", "This API route does not exist.")

// leaderboardMax is how many rows the public leaderboard returns.
const leaderboardMax = 100

// HistoryItem is one battle in a student's rating history. Unrated battles
// appear with before equal to after.
type HistoryItem struct {
	BattleID int64 `json:"battle_id"`
	At       int64 `json:"at"`
	Before   int   `json:"before"`
	After    int   `json:"after"`
	Place    int   `json:"place"`
	Rated    bool  `json:"rated"`
}

// Adjustment is a staff edit of a student's rating as the student sees it:
// the amount and a fixed note, never the reason or who made it.
type Adjustment struct {
	Delta int    `json:"delta"`
	At    int64  `json:"at"`
	Note  string `json:"note"`
}

// MeView is a student's own rating. LastChange is the change in the most
// recent rated battle, or nil before the first. History lists the last 50
// finalised battles, newest first.
type MeView struct {
	Rating     int           `json:"rating"`
	LastChange *int          `json:"last_change"`
	Streak     int           `json:"streak"`
	BestStreak int           `json:"best_streak"`
	Battles    int           `json:"battles"`
	History    []HistoryItem `json:"history"`
	// Adjustments are staff rating edits, newest first, at most 50.
	Adjustments []Adjustment `json:"adjustments"`
}

const historyMax = 50

// Me reads one student's rating, streak and history.
func (s *Service) Me(ctx context.Context, userID int64) (*MeView, error) {
	out := &MeView{Rating: StartRating, History: []HistoryItem{}, Adjustments: []Adjustment{}}
	err := s.DB.QueryRowContext(ctx, "SELECT rating, battles, streak, best_streak FROM battle_ratings WHERE user_id = ?", userID).
		Scan(&out.Rating, &out.Battles, &out.Streak, &out.BestStreak)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT c.room_id, r.ended_at, c."before", c."after", c.place, r.rated
		FROM battle_rating_changes c JOIN battle_rooms r ON r.id = c.room_id
		WHERE c.user_id = ? AND r.finalised_at IS NOT NULL ORDER BY r.ended_at DESC, r.id DESC LIMIT ?`, userID, historyMax)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h HistoryItem
		if err := rows.Scan(&h.BattleID, &h.At, &h.Before, &h.After, &h.Place, &h.Rated); err != nil {
			return nil, err
		}
		if h.Rated && out.LastChange == nil {
			c := h.After - h.Before
			out.LastChange = &c
		}
		out.History = append(out.History, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	adj, err := s.DB.QueryContext(ctx, `SELECT "after" - "before", at FROM battle_rating_adjustments
		WHERE user_id = ? ORDER BY at DESC, id DESC LIMIT ?`, userID, historyMax)
	if err != nil {
		return nil, err
	}
	defer adj.Close()
	for adj.Next() {
		a := Adjustment{Note: "Adjusted by staff"}
		if err := adj.Scan(&a.Delta, &a.At); err != nil {
			return nil, err
		}
		out.Adjustments = append(out.Adjustments, a)
	}
	return out, adj.Err()
}

// LeaderRow is one line of the public leaderboard. Me marks the viewer.
type LeaderRow struct {
	Place   int    `json:"place"`
	Name    string `json:"name"`
	Rating  int    `json:"rating"`
	Battles int    `json:"battles"`
	Me      bool   `json:"me,omitempty"`
}

// Leaderboard lists students who have played a rated battle, best rating
// first, as battle names. Students who hid themselves from leaderboards are
// left out, and so are staff. Equal ratings share a place. It answers 404
// while the owner keeps the leaderboard off.
func (s *Service) Leaderboard(ctx context.Context, viewer int64) ([]LeaderRow, error) {
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	if !set.LeaderboardShown {
		return nil, ErrLeaderboardHidden
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT r.user_id, coalesce(n.name, ''), r.rating, r.battles
		FROM battle_ratings r JOIN users u ON u.id = r.user_id AND u.leaderboards_hidden = 0
		LEFT JOIN battle_names n ON n.user_id = r.user_id
		WHERE r.battles > 0 ORDER BY r.rating DESC, r.battles DESC, r.user_id LIMIT ?`, leaderboardMax)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LeaderRow{}
	for rows.Next() {
		var uid int64
		var row LeaderRow
		if err := rows.Scan(&uid, &row.Name, &row.Rating, &row.Battles); err != nil {
			return nil, err
		}
		if row.Name == "" {
			row.Name = fallbackNam
		}
		row.Me = uid == viewer
		row.Place = len(out) + 1
		if n := len(out); n > 0 && out[n-1].Rating == row.Rating {
			row.Place = out[n-1].Place
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// SolveView is one solved problem and how long it took.
type SolveView struct {
	Position int   `json:"position"`
	Seconds  int64 `json:"seconds"`
}

// ResultPlayer is one player in the results of a battle. Penalty is the 5
// minutes per wrong submission already inside Seconds. Before, After and
// Change are set once the battle is finalised. UserID is set for staff only.
type ResultPlayer struct {
	Shown
	UserID     int64       `json:"user_id,omitempty"`
	Me         bool        `json:"me"`
	Place      int         `json:"place"`
	Solved     int         `json:"solved"`
	Seconds    int64       `json:"seconds"`
	Wrong      int         `json:"wrong"`
	Penalty    int64       `json:"penalty_seconds"`
	Solves     []SolveView `json:"solves"`
	JudgeError bool        `json:"judge_error"`
	Left       bool        `json:"left"`
	GaveUp     bool        `json:"gave_up"`
	Before     *int        `json:"before,omitempty"`
	After      *int        `json:"after,omitempty"`
	Change     *int        `json:"change,omitempty"`
	Note       string      `json:"weight_note,omitempty"`
}

// Results is an ended battle: the standings, and once it is finalised the
// rating changes and whether it was rated.
type Results struct {
	ID            int64          `json:"id"`
	Code          string         `json:"code"`
	Minutes       int            `json:"minutes"`
	Problems      int            `json:"problem_count"`
	StartedAt     int64          `json:"started_at"`
	EndedAt       int64          `json:"ended_at"`
	EndedBy       string         `json:"ended_by"`
	Finalised     bool           `json:"finalised"`
	Rated         bool           `json:"rated"`
	UnratedReason string         `json:"unrated_reason,omitempty"`
	Players       []ResultPlayer `json:"players"`
}

// Results returns the results of an ended room by id. Players see it for
// rooms they were in; admins and owners see any. Anyone else, and any room
// that has not ended, gets ErrNoRoom. Before finalising, places are worked
// out live and no rating change is shown.
func (s *Service) Results(ctx context.Context, id int64, v Viewer) (*Results, error) {
	var out Results
	var reason sql.NullString
	var finalised sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT id, code, minutes, problem_count, coalesce(started_at, 0), coalesce(ended_at, 0),
		coalesce(ended_by, ''), finalised_at, rated, unrated_reason FROM battle_rooms WHERE id = ? AND state = 'ended'`, id).
		Scan(&out.ID, &out.Code, &out.Minutes, &out.Problems, &out.StartedAt, &out.EndedAt, &out.EndedBy, &finalised, &out.Rated, &reason)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoRoom
	}
	if err != nil {
		return nil, err
	}
	out.Finalised, out.UnratedReason = finalised.Valid, reason.String
	staff := v.Role == auth.Admin || v.Role == auth.Owner
	standings, err := roomStandings(ctx, s.DB, id, out.StartedAt)
	if err != nil {
		return nil, err
	}
	if !staff {
		in := false
		for _, st := range standings {
			in = in || st.UserID == v.ID
		}
		if !in {
			return nil, ErrNoRoom
		}
	}
	type extra struct {
		real, bname string
		left, gave  bool
		before      sql.NullInt64
		after       sql.NullInt64
		place       sql.NullInt64
		note        string
	}
	ex := map[int64]*extra{}
	rows, err := s.DB.QueryContext(ctx, `SELECT p.user_id, u.name, coalesce(n.name, ''), p.left_at IS NOT NULL, p.gave_up_at IS NOT NULL,
		c."before", c."after", c.place, coalesce(c.weight_note, '')
		FROM battle_players p JOIN users u ON u.id = p.user_id LEFT JOIN battle_names n ON n.user_id = p.user_id
		LEFT JOIN battle_rating_changes c ON c.room_id = p.room_id AND c.user_id = p.user_id WHERE p.room_id = ?`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var uid int64
		e := &extra{}
		if err := rows.Scan(&uid, &e.real, &e.bname, &e.left, &e.gave, &e.before, &e.after, &e.place, &e.note); err != nil {
			rows.Close()
			return nil, err
		}
		if e.bname == "" {
			e.bname = fallbackNam
		}
		ex[uid] = e
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out.Players = make([]ResultPlayer, 0, len(standings))
	for _, st := range standings {
		e := ex[st.UserID]
		p := ResultPlayer{Shown: Present(v.Role, e.real, e.bname), Me: st.UserID == v.ID, Place: st.Place, Solved: st.Solved,
			Seconds: st.TimeMs / 1000, Wrong: st.Wrong, Penalty: int64(st.Wrong) * WrongPenalty / 1000, Solves: []SolveView{},
			JudgeError: st.JudgeError, Left: e.left, GaveUp: e.gave, Note: e.note}
		if staff {
			p.UserID = st.UserID
		}
		sort.Slice(st.Solves, func(i, j int) bool { return st.Solves[i].Position < st.Solves[j].Position })
		for _, sv := range st.Solves {
			p.Solves = append(p.Solves, SolveView{sv.Position, sv.Ms / 1000})
		}
		if out.Finalised && e.before.Valid {
			b, a := int(e.before.Int64), int(e.after.Int64)
			c := a - b
			p.Before, p.After, p.Change = &b, &a, &c
			p.Place = int(e.place.Int64)
		}
		out.Players = append(out.Players, p)
	}
	sort.SliceStable(out.Players, func(i, j int) bool {
		a, b := out.Players[i], out.Players[j]
		if a.Place != b.Place {
			return a.Place < b.Place
		}
		return a.Name < b.Name
	})
	return &out, nil
}

// BattleRow is one line of the admin list of battles.
type BattleRow struct {
	ID            int64  `json:"id"`
	Code          string `json:"code"`
	State         string `json:"state"`
	Host          string `json:"host"`
	HostBattle    string `json:"host_battle_name"`
	Players       int    `json:"players"`
	Minutes       int    `json:"minutes"`
	CreatedAt     int64  `json:"created_at"`
	StartedAt     *int64 `json:"started_at"`
	EndedAt       *int64 `json:"ended_at"`
	EndedBy       string `json:"ended_by,omitempty"`
	Finalised     bool   `json:"finalised"`
	Rated         bool   `json:"rated"`
	UnratedReason string `json:"unrated_reason,omitempty"`
}

// BattlePage is one page of the admin list.
type BattlePage struct {
	Total int         `json:"total"`
	Page  int         `json:"page"`
	Per   int         `json:"per"`
	Rows  []BattleRow `json:"rows"`
}

// BattlesPerPage is the page size of the admin list.
const BattlesPerPage = 25

// Battles lists every room, newest first, one page at a time (page 1 is the
// newest). Hosts appear by real name with their battle name beside it.
func (s *Service) Battles(ctx context.Context, page int) (*BattlePage, error) {
	if page < 1 {
		page = 1
	}
	out := &BattlePage{Page: page, Per: BattlesPerPage, Rows: []BattleRow{}}
	if err := s.DB.QueryRowContext(ctx, "SELECT count(*) FROM battle_rooms").Scan(&out.Total); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT r.id, r.code, r.state, u.name, coalesce(n.name, ''),
		(SELECT count(*) FROM battle_players p WHERE p.room_id = r.id), r.minutes, r.created_at, r.started_at, r.ended_at,
		coalesce(r.ended_by, ''), r.finalised_at IS NOT NULL, r.rated, coalesce(r.unrated_reason, '')
		FROM battle_rooms r JOIN users u ON u.id = r.host_id LEFT JOIN battle_names n ON n.user_id = r.host_id
		ORDER BY r.id DESC LIMIT ? OFFSET ?`, BattlesPerPage, (page-1)*BattlesPerPage)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b BattleRow
		var started, ended sql.NullInt64
		if err := rows.Scan(&b.ID, &b.Code, &b.State, &b.Host, &b.HostBattle, &b.Players, &b.Minutes, &b.CreatedAt,
			&started, &ended, &b.EndedBy, &b.Finalised, &b.Rated, &b.UnratedReason); err != nil {
			return nil, err
		}
		b.StartedAt, b.EndedAt = opt(started), opt(ended)
		out.Rows = append(out.Rows, b)
	}
	return out, rows.Err()
}

// PlayerRow is one student on the admin Ratings tab.
type PlayerRow struct {
	UserID     int64  `json:"user_id"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	BattleName string `json:"battle_name"`
	Rating     int    `json:"rating"`
	Battles    int    `json:"battles"`
	Streak     int    `json:"streak"`
	BestStreak int    `json:"best_streak"`
	LastBattle *int64 `json:"last_battle"`
	Blocked    bool   `json:"blocked"`
}

// Players lists every student with their rating (1200 before a first rated
// battle), real name, email and battle name, by name.
func (s *Service) Players(ctx context.Context) ([]PlayerRow, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT u.id, u.name, u.email, coalesce(n.name, ''),
		coalesce(r.rating, ?), coalesce(r.battles, 0), coalesce(r.streak, 0), coalesce(r.best_streak, 0),
		(SELECT max(b.ended_at) FROM battle_players p JOIN battle_rooms b ON b.id = p.room_id WHERE p.user_id = u.id AND b.state = 'ended')
		FROM users u LEFT JOIN battle_names n ON n.user_id = u.id LEFT JOIN battle_ratings r ON r.user_id = u.id
		ORDER BY u.name COLLATE NOCASE, u.id`, StartRating)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlayerRow{}
	for rows.Next() {
		var p PlayerRow
		var last sql.NullInt64
		if err := rows.Scan(&p.UserID, &p.Name, &p.Email, &p.BattleName, &p.Rating, &p.Battles, &p.Streak, &p.BestStreak, &last); err != nil {
			return nil, err
		}
		p.LastBattle = opt(last)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if len(out) > 0 {
		ids := make([]int64, len(out))
		for i := range out {
			ids[i] = out[i].UserID
		}
		blocked, err := auth.BlockedAmong(ctx, s.DB, ids, s.now(), auth.BanSite, auth.BanBattles)
		if err != nil {
			return nil, err
		}
		for i := range out {
			out[i].Blocked = blocked[out[i].UserID]
		}
	}
	return out, nil
}
