package points

import (
	"context"
	"sort"
)

// The notes the student sees beside an award or adjustment that is not a
// plain result.
const (
	NoteRemoved  = "Removed after integrity review"
	NoteAdjusted = "Adjusted by staff"
)

// AwardView is one award as the student's page shows it.
type AwardView struct {
	ContestID int64  `json:"contest_id"`
	Title     string `json:"title"`
	Place     int    `json:"place"`
	Field     int    `json:"field"`
	Points    int    `json:"points"`
	At        int64  `json:"at"`
	Removed   bool   `json:"removed"`
	Note      string `json:"note,omitempty"`
}

// AdjustmentView is one owner adjustment as the student sees it: the amount
// and a fixed note, never the reason or who made it.
type AdjustmentView struct {
	Delta int    `json:"delta"`
	At    int64  `json:"at"`
	Note  string `json:"note"`
}

// Me is a student's own points.
type Me struct {
	Total       int              `json:"total"`
	Contests    int              `json:"contests"`
	Awards      []AwardView      `json:"awards"`
	Adjustments []AdjustmentView `json:"adjustments"`
}

// Me reads one student's total with the awards and adjustments behind it,
// newest first.
func (s *Service) Me(ctx context.Context, user int64) (*Me, error) {
	out := &Me{Awards: []AwardView{}, Adjustments: []AdjustmentView{}}
	rows, err := s.DB.QueryContext(ctx, `SELECT a.contest_id, c.title, a.place, a.field, a.points, a.updated_at, a.removed_at IS NOT NULL
		FROM contest_points_awards a JOIN contests c ON c.id = a.contest_id
		WHERE a.user_id = ? ORDER BY a.updated_at DESC, a.contest_id DESC`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a AwardView
		if err := rows.Scan(&a.ContestID, &a.Title, &a.Place, &a.Field, &a.Points, &a.At, &a.Removed); err != nil {
			return nil, err
		}
		if a.Removed {
			a.Note = NoteRemoved
		} else {
			out.Contests++
		}
		out.Awards = append(out.Awards, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	adj, err := s.DB.QueryContext(ctx, `SELECT delta, at FROM contest_points_adjustments WHERE user_id = ? ORDER BY at DESC, id DESC`, user)
	if err != nil {
		return nil, err
	}
	defer adj.Close()
	for adj.Next() {
		a := AdjustmentView{Note: NoteAdjusted}
		if err := adj.Scan(&a.Delta, &a.At); err != nil {
			return nil, err
		}
		out.Adjustments = append(out.Adjustments, a)
	}
	if err := adj.Err(); err != nil {
		return nil, err
	}
	out.Total, err = s.Total(ctx, user)
	return out, err
}

// Standing is one student's line of the leaderboard.
type Standing struct {
	Place    int    `json:"place"`
	Name     string `json:"name"`
	Points   int    `json:"points"`
	Contests int    `json:"contests"`
	// Me marks the viewer's own row, so ties never highlight someone else.
	Me bool `json:"me,omitempty"`
}

// MyStanding is the viewer's own line. Place is 0 when the viewer is hidden
// from the public list.
type MyStanding struct {
	Place    int `json:"place"`
	Points   int `json:"points"`
	Contests int `json:"contests"`
}

// LeaderboardMaxRows is how many lines the public leaderboard returns.
const LeaderboardMaxRows = 200

// LeaderboardView is the public points leaderboard.
type LeaderboardView struct {
	Rows []Standing  `json:"rows"`
	Me   *MyStanding `json:"me,omitempty"`
}

// player is one student with their points, as the lists read them.
type player struct {
	id       int64
	name     string
	hidden   bool
	total    int
	contests int
	last     int64
}

func (s *Service) players(ctx context.Context) ([]player, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT u.id, coalesce(nullif(trim(u.name), ''), 'Student ' || u.id), u.leaderboards_hidden,
		coalesce((SELECT sum(points) FROM contest_points_awards a WHERE a.user_id = u.id AND a.removed_at IS NULL), 0)
			+ coalesce((SELECT sum(delta) FROM contest_points_adjustments j WHERE j.user_id = u.id), 0),
		(SELECT count(*) FROM contest_points_awards a WHERE a.user_id = u.id AND a.removed_at IS NULL),
		max(coalesce((SELECT max(updated_at) FROM contest_points_awards a WHERE a.user_id = u.id), 0),
			coalesce((SELECT max(at) FROM contest_points_adjustments j WHERE j.user_id = u.id), 0))
		FROM users u WHERE u.role = 'student' ORDER BY u.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []player
	for rows.Next() {
		var p player
		if err := rows.Scan(&p.id, &p.name, &p.hidden, &p.total, &p.contests, &p.last); err != nil {
			return nil, err
		}
		p.total = max(p.total, 0)
		out = append(out, p)
	}
	return out, rows.Err()
}

// ranked sorts by points, highest first, then name, and gives equal points
// the same place (1, 1, 3).
func ranked(ps []player) []Standing {
	sort.SliceStable(ps, func(i, j int) bool {
		if ps[i].total != ps[j].total {
			return ps[i].total > ps[j].total
		}
		return ps[i].name < ps[j].name
	})
	out := make([]Standing, len(ps))
	for i, p := range ps {
		place := i + 1
		if i > 0 && p.total == ps[i-1].total {
			place = out[i-1].Place
		}
		out[i] = Standing{Place: place, Name: p.name, Points: p.total, Contests: p.contests}
	}
	return out
}

// Leaderboard is the public list: students who took part in a graded contest
// or were adjusted, highest points first, leaving out students who hid
// themselves. The viewer also gets their own line, with place 0 when hidden.
func (s *Service) Leaderboard(ctx context.Context, viewer int64) (*LeaderboardView, error) {
	all, err := s.players(ctx)
	if err != nil {
		return nil, err
	}
	var shown []player
	var mine *player
	for i, p := range all {
		if p.id == viewer {
			mine = &all[i]
		}
		if !p.hidden && (p.contests > 0 || p.total > 0) {
			shown = append(shown, p)
		}
	}
	rows := ranked(shown) // sorts shown in place, so rows[i] is shown[i]
	for i := range rows {
		rows[i].Me = shown[i].id == viewer
	}
	out := &LeaderboardView{Rows: rows}
	if mine != nil {
		me := &MyStanding{Points: mine.total, Contests: mine.contests}
		if !mine.hidden {
			me.Place = placeOf(shown, viewer)
		}
		out.Me = me
	}
	if len(out.Rows) > LeaderboardMaxRows {
		out.Rows = out.Rows[:LeaderboardMaxRows]
	}
	return out, nil
}

// placeOf is the viewer's place among ps, with ties as ranked gives them.
func placeOf(ps []player, viewer int64) int {
	sorted := append([]player(nil), ps...)
	st := ranked(sorted)
	for i, p := range sorted {
		if p.id == viewer {
			return st[i].Place
		}
	}
	return 0
}

// Player is one student in the admin list.
type Player struct {
	UserID int64  `json:"user_id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Total  int    `json:"total"`
	// Contests is the graded contests whose award counts.
	Contests int `json:"contests"`
	// Hidden is true when the student left the public leaderboards.
	Hidden bool `json:"hidden"`
	// LastActivity is the latest award or adjustment, in Unix milliseconds;
	// 0 when there is none.
	LastActivity int64 `json:"last_activity"`
}

// Players lists every student with their points, highest first.
func (s *Service) Players(ctx context.Context) ([]Player, error) {
	all, err := s.players(ctx)
	if err != nil {
		return nil, err
	}
	emails := map[int64]string{}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, email FROM users WHERE role = 'student'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var e string
		if err := rows.Scan(&id, &e); err != nil {
			return nil, err
		}
		emails[id] = e
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].total != all[j].total {
			return all[i].total > all[j].total
		}
		return all[i].id < all[j].id
	})
	out := make([]Player, len(all))
	for i, p := range all {
		out[i] = Player{UserID: p.id, Name: p.name, Email: emails[p.id], Total: p.total, Contests: p.contests, Hidden: p.hidden, LastActivity: p.last}
	}
	return out, nil
}
