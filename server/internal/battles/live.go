package battles

import (
	"context"
	"sync"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/judgeapi"
)

// EventRoom is the event type of a room snapshot.
const EventRoom = "battle_room"

// Timing of room snapshots. A room sends at most one per liveEvery. A
// change waits liveSettle first, so the transaction that made it has
// committed before the snapshot reads the room.
const (
	liveEvery  = time.Second
	liveSettle = 50 * time.Millisecond
)

// Publisher is what live updates need from the event hub. Publishing must
// never block; events.Hub drops a client that cannot keep up.
type Publisher interface {
	PublishMany(userIDs []int64, typ string, v any)
}

// LiveProblem is one player's standing on one problem. It carries no source
// and no verdict beyond solved, pending and the wrong count.
type LiveProblem struct {
	Position int   `json:"position"`
	Solved   bool  `json:"solved"`
	SolveMs  int64 `json:"solve_ms,omitempty"`
	Wrong    int   `json:"wrong"`
	Pending  bool  `json:"pending"`
}

// LiveRow is one player of the table.
type LiveRow struct {
	Shown
	Left     bool          `json:"left"`
	GaveUp   bool          `json:"gave_up"`
	Problems []LiveProblem `json:"problems"`
}

// LiveRoom is the data of a battle_room event: the room as the receiving
// player sees it, and the whole table.
type LiveRoom struct {
	Room  *Room     `json:"room"`
	Table []LiveRow `json:"table"`
}

type roomTimer struct {
	last      time.Time
	scheduled bool
}

// liveState is the per-room coalescer.
type liveState struct {
	mu    sync.Mutex
	rooms map[int64]*roomTimer
}

// Touch says a room changed. It returns at once: one timer per room sends
// the snapshot, at most once per second, always after the last change.
func (s *Service) Touch(roomID int64) {
	if s.Hub == nil {
		return
	}
	l := &s.live
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.rooms == nil {
		l.rooms = map[int64]*roomTimer{}
	}
	t := l.rooms[roomID]
	if t == nil {
		if len(l.rooms) > 64 {
			for id, o := range l.rooms {
				if !o.scheduled && time.Since(o.last) > 2*liveEvery {
					delete(l.rooms, id)
				}
			}
		}
		t = &roomTimer{}
		l.rooms[roomID] = t
	}
	if t.scheduled {
		return
	}
	t.scheduled = true
	wait := time.Until(t.last.Add(liveEvery))
	if wait < liveSettle {
		wait = liveSettle
	}
	time.AfterFunc(wait, func() {
		l.mu.Lock()
		t.scheduled = false
		t.last = time.Now()
		l.mu.Unlock()
		s.publishRoom(roomID)
	})
}

// OnJobChange is the job queue's watcher: a battle Submit that closed has a
// verdict now, so its room changed.
func (s *Service) OnJobChange(jobID int64, kind string, _ int64, closed bool) {
	if s.Hub == nil || !closed || kind != judgeapi.KindSubmit {
		return
	}
	var room int64
	if err := s.DB.QueryRow("SELECT room_id FROM battle_submissions WHERE job_id = ?", jobID).Scan(&room); err == nil {
		s.Touch(room)
	}
}

// publishRoom sends the room's snapshot to its current players.
func (s *Service) publishRoom(id int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r, err := roomByID(ctx, s.DB, id)
	if err != nil {
		return
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT user_id FROM battle_players WHERE room_id = ? AND left_at IS NULL", id)
	if err != nil {
		return
	}
	var ids []int64
	for rows.Next() {
		var u int64
		if rows.Scan(&u) == nil {
			ids = append(ids, u)
		}
	}
	rows.Close()
	if rows.Err() != nil || len(ids) == 0 {
		return
	}
	table, err := s.table(ctx, r)
	if err != nil {
		return
	}
	for _, u := range ids {
		room, err := s.view(ctx, s.DB, r, Viewer{ID: u, Role: auth.Student})
		if err != nil {
			continue
		}
		s.Hub.PublishMany([]int64{u}, EventRoom, LiveRoom{Room: room, Table: table})
	}
}

// table builds the room's table with names as a student sees them.
func (s *Service) table(ctx context.Context, r roomRow) ([]LiveRow, error) {
	base, err := s.view(ctx, s.DB, r, Viewer{Role: auth.Student})
	if err != nil {
		return nil, err
	}
	subs := map[int64][]liveSub{}
	rows, err := s.DB.QueryContext(ctx, `SELECT user_id, position, created_at, coalesce(verdict, ''), solved
		FROM battle_submissions WHERE room_id = ? AND kind = 'submit' ORDER BY created_at, id`, r.id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var u int64
		var x liveSub
		if err := rows.Scan(&u, &x.pos, &x.at, &x.verdict, &x.solved); err != nil {
			return nil, err
		}
		subs[u] = append(subs[u], x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	started := r.startedAt.Int64
	out := make([]LiveRow, 0, len(base.Players))
	for _, p := range base.Players {
		row := LiveRow{Shown: p.Shown, Left: p.Left, GaveUp: p.GaveUp, Problems: []LiveProblem{}}
		for _, pr := range base.Problems {
			row.Problems = append(row.Problems, liveProblem(pr.Position, started, subs[p.userID]))
		}
		out = append(out, row)
	}
	return out, nil
}

type liveSub struct {
	pos     int
	at      int64
	verdict string
	solved  bool
}

// liveProblem scores one problem the way Score does: a wrong Submit is
// judged, not solved and not a judge error, and counts only before the
// first solve.
func liveProblem(pos int, started int64, subs []liveSub) LiveProblem {
	lp := LiveProblem{Position: pos}
	for _, x := range subs {
		if x.pos != pos || lp.Solved {
			continue
		}
		switch {
		case x.solved:
			lp.Solved, lp.SolveMs = true, x.at-started
		case x.verdict == "":
			lp.Pending = true
		case x.verdict != VerdictJudgeError:
			lp.Wrong++
		}
	}
	return lp
}
