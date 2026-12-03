package battles

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
)

// Room limits.
const (
	// ProblemsMax is the most problems a room may ask for.
	ProblemsMax = 5
	// MinutesMin and MinutesMax bound the battle length.
	MinutesMin = 10
	MinutesMax = 90
	// waitingTTL is how long a room may wait for its host to start it.
	waitingTTL = 30 * time.Minute
	codeLen    = 4
	codeTries  = 10
	// codeAlphabet leaves out I, L, O, 0 and 1, which read alike.
	codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
)

// RoomInput is what a host chooses for a room, at creation and when
// changing it while the room waits.
type RoomInput struct {
	Topics     []string `json:"topics"`
	Difficulty string   `json:"difficulty"`
	Problems   int      `json:"problems"`
	Minutes    int      `json:"minutes"`
	// Rated is Rated (true, the default when left out) or Unrated.
	Rated *bool `json:"rated"`
}

// PlayerView is one player as a viewer sees them. Me marks the viewer.
type PlayerView struct {
	userID int64
	Shown
	Host     bool `json:"host"`
	Me       bool `json:"me"`
	Left     bool `json:"left"`
	GaveUp   bool `json:"gave_up"`
	Finished bool `json:"finished"`
	Solved   int  `json:"solved"`
}

// ProblemView is a battle problem. Only the title is ever shown here.
type ProblemView struct {
	Position int    `json:"position"`
	Title    string `json:"title"`
}

// YouView says what the viewer is in the room.
type YouView struct {
	Host   bool `json:"host"`
	Player bool `json:"player"`
	Left   bool `json:"left"`
	GaveUp bool `json:"gave_up"`
}

// Room is a room as one viewer sees it. Problems appear only once the
// battle has started; tests and sources never appear.
type Room struct {
	ID           int64         `json:"id"`
	Code         string        `json:"code"`
	State        string        `json:"state"`
	Topics       []string      `json:"topics"`
	Difficulty   string        `json:"difficulty"`
	ProblemCount int           `json:"problem_count"`
	Minutes      int           `json:"minutes"`
	Rated        bool          `json:"rated"`
	CreatedAt    int64         `json:"created_at"`
	StartedAt    *int64        `json:"started_at"`
	EndsAt       *int64        `json:"ends_at"`
	EndedAt      *int64        `json:"ended_at"`
	EndedBy      string        `json:"ended_by,omitempty"`
	PlayersMax   int           `json:"players_max"`
	Players      []PlayerView  `json:"players"`
	Problems     []ProblemView `json:"problems"`
	You          YouView       `json:"you"`
	ServerNow    int64         `json:"server_now"`
	// Note says when the room differs from what the host asked for.
	Note string `json:"note,omitempty"`
}

// Viewer is who is looking at a room.
type Viewer struct {
	ID   int64
	Role auth.Role
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

type roomRow struct {
	id, hostID                 int64
	code, state, topics, diff  string
	count, minutes             int
	ratedChoice                bool
	createdAt                  int64
	startedAt, endsAt, endedAt sql.NullInt64
	endedBy                    sql.NullString
}

const roomCols = `id, code, host_id, state, topics, difficulty, problem_count, minutes, rated_choice, created_at, started_at, ends_at, ended_at, ended_by`

func scanRoom(row *sql.Row) (roomRow, error) {
	var r roomRow
	err := row.Scan(&r.id, &r.code, &r.hostID, &r.state, &r.topics, &r.diff, &r.count, &r.minutes, &r.ratedChoice,
		&r.createdAt, &r.startedAt, &r.endsAt, &r.endedAt, &r.endedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNoRoom
	}
	return r, err
}

// openRoom loads the open room that has this code.
func openRoom(ctx context.Context, q querier, code string) (roomRow, error) {
	return scanRoom(q.QueryRowContext(ctx, "SELECT "+roomCols+" FROM battle_rooms WHERE code = ? AND state IN ('waiting', 'running')",
		strings.ToUpper(strings.TrimSpace(code))))
}

func roomByID(ctx context.Context, q querier, id int64) (roomRow, error) {
	return scanRoom(q.QueryRowContext(ctx, "SELECT "+roomCols+" FROM battle_rooms WHERE id = ?", id))
}

func opt(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	return &n.Int64
}

// view builds the room for one viewer.
func (s *Service) view(ctx context.Context, q querier, r roomRow, v Viewer) (*Room, error) {
	set, err := readSettings(ctx, q)
	if err != nil {
		return nil, err
	}
	out := &Room{ID: r.id, Code: r.code, State: r.state, Difficulty: r.diff, ProblemCount: r.count, Minutes: r.minutes,
		Rated: r.ratedChoice, CreatedAt: r.createdAt, StartedAt: opt(r.startedAt), EndsAt: opt(r.endsAt), EndedAt: opt(r.endedAt),
		EndedBy: r.endedBy.String, PlayersMax: set.PlayersMax, Players: []PlayerView{}, Problems: []ProblemView{},
		ServerNow: s.now().UnixMilli()}
	if err := json.Unmarshal([]byte(r.topics), &out.Topics); err != nil {
		return nil, fmt.Errorf("room %d topics: %w", r.id, err)
	}
	if out.Topics == nil {
		out.Topics = []string{}
	}
	var total int
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM battle_problems WHERE room_id = ?", r.id).Scan(&total); err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT p.user_id, u.name, coalesce(n.name, ''), p.left_at, p.gave_up_at,
		(SELECT count(DISTINCT s.position) FROM battle_submissions s
		  WHERE s.room_id = p.room_id AND s.user_id = p.user_id AND s.kind = 'submit' AND s.solved = 1)
		FROM battle_players p JOIN users u ON u.id = p.user_id LEFT JOIN battle_names n ON n.user_id = p.user_id
		WHERE p.room_id = ? ORDER BY p.joined_at, p.user_id`, r.id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var uid int64
		var real, bname string
		var left, gave sql.NullInt64
		var solved int
		if err := rows.Scan(&uid, &real, &bname, &left, &gave, &solved); err != nil {
			rows.Close()
			return nil, err
		}
		if bname == "" {
			bname = fallbackNam
		}
		pv := PlayerView{userID: uid, Shown: Present(v.Role, real, bname), Host: uid == r.hostID, Me: uid == v.ID,
			Left: left.Valid, GaveUp: gave.Valid, Solved: solved}
		pv.Finished = finished(left.Valid, gave.Valid, solved, total)
		if pv.Me {
			out.You.Player, out.You.Left, out.You.GaveUp = true, pv.Left, pv.GaveUp
		}
		out.Players = append(out.Players, pv)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out.You.Host = r.hostID == v.ID
	if r.state == "running" || r.state == "ended" {
		prow, err := q.QueryContext(ctx, `SELECT bp.position, rv.title FROM battle_problems bp
			JOIN problem_revisions rv ON rv.id = bp.revision_id WHERE bp.room_id = ? ORDER BY bp.position`, r.id)
		if err != nil {
			return nil, err
		}
		for prow.Next() {
			var p ProblemView
			if err := prow.Scan(&p.Position, &p.Title); err != nil {
				prow.Close()
				return nil, err
			}
			out.Problems = append(out.Problems, p)
		}
		prow.Close()
		if err := prow.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// finished is the one rule for "finished": gave up, or solved every
// problem. A player who left and did not give up is never finished. The
// sweep applies the same rule in SQL.
func finished(left, gaveUp bool, solved, problems int) bool {
	if gaveUp {
		return true
	}
	return !left && problems > 0 && solved >= problems
}

// Get returns an open room by code. A waiting room is visible to any
// student, so they can see it before joining; a running room only to its
// players and to staff. Anything else is "no such room".
func (s *Service) Get(ctx context.Context, code string, v Viewer) (*Room, error) {
	r, err := openRoom(ctx, s.DB, code)
	if err != nil {
		return nil, err
	}
	if r.state == "running" && v.Role == auth.Student {
		var n int
		if err := s.DB.QueryRowContext(ctx, "SELECT count(*) FROM battle_players WHERE room_id = ? AND user_id = ?", r.id, v.ID).Scan(&n); err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, ErrNoRoom
		}
	}
	return s.view(ctx, s.DB, r, v)
}

// cleaned is a host's choices after the checks.
type cleaned struct {
	topics  []string
	diff    string
	count   int
	minutes int
	rated   bool
	note    string
}

// clean checks a host's choices against the eligible pool. The problem
// count is lowered to what the matching pool holds, with a note.
func (s *Service) clean(ctx context.Context, in RoomInput) (cleaned, error) {
	var c cleaned
	if len(in.Topics) == 0 {
		return c, invalid("Choose at least one topic.")
	}
	seen := map[string]bool{}
	for _, t := range in.Topics {
		if !ValidTopic(t) {
			return c, invalid("Choose topics from the list.")
		}
		if !seen[t] {
			seen[t] = true
			c.topics = append(c.topics, t)
		}
	}
	switch in.Difficulty {
	case "easy", "medium", "hard", "mixed":
		c.diff = in.Difficulty
	case "":
		c.diff = "mixed"
	default:
		return c, invalid("Difficulty must be easy, medium, hard or mixed.")
	}
	if in.Problems < 1 || in.Problems > ProblemsMax {
		return c, invalid(fmt.Sprintf("Choose 1 to %d problems.", ProblemsMax))
	}
	if in.Minutes < MinutesMin || in.Minutes > MinutesMax {
		return c, invalid(fmt.Sprintf("Choose %d to %d minutes.", MinutesMin, MinutesMax))
	}
	c.minutes = in.Minutes
	c.rated = in.Rated == nil || *in.Rated
	pool, err := s.EligibleProblems(ctx)
	if err != nil {
		return c, err
	}
	for _, t := range c.topics {
		if !slices.ContainsFunc(pool, func(p PoolProblem) bool { return slices.Contains(p.Topics, t) }) {
			return c, invalid(fmt.Sprintf("No problem is available for %s yet. Choose other topics.", topicName(t)))
		}
	}
	spec := RoomSpec{Topics: c.topics, Difficulty: c.diff}
	matching := 0
	for _, p := range pool {
		if spec.matches(p) {
			matching++
		}
	}
	if matching == 0 {
		return c, invalid("No problem matches those topics and that difficulty. Change the difficulty or the topics.")
	}
	c.count = in.Problems
	if matching < c.count {
		c.count = matching
		c.note = fmt.Sprintf("Only %d matching problems are available, so the room asks for %d.", matching, matching)
	}
	return c, nil
}

func topicName(id string) string {
	for _, t := range Topics {
		if t.ID == id {
			return t.Name
		}
	}
	return id
}

func (s *Service) newCode() string {
	if s.Codes != nil {
		return s.Codes()
	}
	b := make([]byte, codeLen)
	for i := range b {
		b[i] = codeAlphabet[rand.IntN(len(codeAlphabet))]
	}
	return string(b)
}

// blockedTx returns the battles or site ban that refuses the student, inside
// tx, or nil. A database error is returned, so every caller refuses.
func (s *Service) blockedTx(ctx context.Context, q querier, id int64) (*auth.Ban, error) {
	return auth.ActiveBan(ctx, q, id, auth.BanBattles, 0, s.now())
}

// inOtherRoom reports whether the student is, or hosts, an open room other
// than except. A host who left still hosts.
func inOtherRoom(ctx context.Context, q querier, id, except int64) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM battle_rooms r WHERE r.state IN ('waiting', 'running') AND r.id != ?
		AND (r.host_id = ? OR EXISTS (SELECT 1 FROM battle_players p WHERE p.room_id = r.id AND p.user_id = ? AND p.left_at IS NULL))`,
		except, id, id).Scan(&n)
	return n > 0, err
}

func bit(b bool) int {
	if b {
		return 1
	}
	return 0
}

// finish loads the room again and builds its view for the viewer.
func (s *Service) finish(ctx context.Context, tx *sql.Tx, id int64, v Viewer, note string) (*Room, error) {
	r, err := roomByID(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	out, err := s.view(ctx, tx, r, v)
	if err != nil {
		return nil, err
	}
	out.Note = note
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.Touch(id)
	return out, nil
}

// Create makes a waiting room with the student as host and first player.
func (s *Service) Create(ctx context.Context, hostID int64, in RoomInput) (*Room, error) {
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	if !set.DuringContest && s.Contests != nil {
		running, err := s.Contests.ContestInProgress(ctx)
		if err != nil {
			return nil, err
		}
		if running {
			return nil, ErrContestRunning
		}
	}
	c, err := s.clean(ctx, in)
	if err != nil {
		return nil, err
	}
	tj, _ := json.Marshal(c.topics)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := s.ensureName(ctx, tx, hostID); err != nil {
		return nil, err
	}
	if b, err := s.blockedTx(ctx, tx, hostID); err != nil {
		return nil, err
	} else if b != nil {
		return nil, blockedErr(b)
	}
	now := s.now()
	var recent int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM battle_rooms WHERE host_id = ? AND created_at > ?",
		hostID, now.Add(-limitWindow).UnixMilli()).Scan(&recent); err != nil {
		return nil, err
	}
	if recent >= createPerHour {
		return nil, ErrRateLimited
	}
	var open int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM battle_rooms WHERE host_id = ? AND state IN ('waiting', 'running')", hostID).Scan(&open); err != nil {
		return nil, err
	}
	if open > 0 {
		return nil, ErrHasOpenRoom
	}
	if other, err := inOtherRoom(ctx, tx, hostID, 0); err != nil {
		return nil, err
	} else if other {
		return nil, ErrInOtherRoom
	}
	var id int64
	for try := 0; try < codeTries && id == 0; try++ {
		code := s.newCode()
		var taken int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM battle_rooms WHERE code = ? AND state IN ('waiting', 'running')", code).Scan(&taken); err != nil {
			return nil, err
		}
		if taken > 0 {
			continue
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO battle_rooms (code, host_id, topics, difficulty, problem_count, minutes, rated_choice, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, code, hostID, string(tj), c.diff, c.count, c.minutes, bit(c.rated), now.UnixMilli())
		if err != nil {
			return nil, err
		}
		if id, err = res.LastInsertId(); err != nil {
			return nil, err
		}
	}
	if id == 0 {
		return nil, ErrCodeBusy
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO battle_players (room_id, user_id, joined_at) VALUES (?, ?, ?)", id, hostID, now.UnixMilli()); err != nil {
		return nil, err
	}
	return s.finish(ctx, tx, id, Viewer{ID: hostID, Role: auth.Student}, c.note)
}

// Update changes a waiting room's settings. Only the host may.
func (s *Service) Update(ctx context.Context, code string, hostID int64, in RoomInput) (*Room, error) {
	c, err := s.clean(ctx, in)
	if err != nil {
		return nil, err
	}
	tj, _ := json.Marshal(c.topics)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	r, err := openRoom(ctx, tx, code)
	if err != nil {
		return nil, err
	}
	if r.hostID != hostID {
		return nil, ErrNotHost
	}
	if b, err := s.blockedTx(ctx, tx, hostID); err != nil {
		return nil, err
	} else if b != nil {
		return nil, blockedErr(b)
	}
	res, err := tx.ExecContext(ctx, `UPDATE battle_rooms SET topics = ?, difficulty = ?, problem_count = ?, minutes = ?, rated_choice = ?
		WHERE id = ? AND state = 'waiting'`, string(tj), c.diff, c.count, c.minutes, bit(c.rated), r.id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotWaiting
	}
	return s.finish(ctx, tx, r.id, Viewer{ID: hostID, Role: auth.Student}, c.note)
}

// Join adds a student to a waiting room, or puts back a player who left a
// waiting or running room. The whole check and write is one transaction, so
// parallel joins cannot pass the players limit.
func (s *Service) Join(ctx context.Context, code string, userID int64) (*Room, error) {
	if !s.joins.allow(userID, s.now()) {
		return nil, ErrRateLimited
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := s.ensureName(ctx, tx, userID); err != nil {
		return nil, err
	}
	if b, err := s.blockedTx(ctx, tx, userID); err != nil {
		return nil, err
	} else if b != nil {
		return nil, blockedErr(b)
	}
	r, err := openRoom(ctx, tx, code)
	if err != nil {
		return nil, err
	}
	var left sql.NullInt64
	member := true
	err = tx.QueryRowContext(ctx, "SELECT left_at FROM battle_players WHERE room_id = ? AND user_id = ?", r.id, userID).Scan(&left)
	if errors.Is(err, sql.ErrNoRows) {
		member = false
	} else if err != nil {
		return nil, err
	}
	switch {
	case member && !left.Valid:
		// Already in: nothing to write.
	case member && r.state == "running":
		if other, err := inOtherRoom(ctx, tx, userID, r.id); err != nil {
			return nil, err
		} else if other {
			return nil, ErrInOtherRoom
		}
		if _, err := tx.ExecContext(ctx, "UPDATE battle_players SET left_at = NULL WHERE room_id = ? AND user_id = ?", r.id, userID); err != nil {
			return nil, err
		}
	default:
		if r.state != "waiting" {
			return nil, ErrNotWaiting
		}
		if other, err := inOtherRoom(ctx, tx, userID, r.id); err != nil {
			return nil, err
		} else if other {
			return nil, ErrInOtherRoom
		}
		set, err := readSettings(ctx, tx)
		if err != nil {
			return nil, err
		}
		var active int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM battle_players WHERE room_id = ? AND left_at IS NULL", r.id).Scan(&active); err != nil {
			return nil, err
		}
		if active >= set.PlayersMax {
			return nil, ErrRoomFull
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO battle_players (room_id, user_id, joined_at) VALUES (?, ?, ?)
			ON CONFLICT (room_id, user_id) DO UPDATE SET left_at = NULL`, r.id, userID, s.now().UnixMilli()); err != nil {
			return nil, err
		}
	}
	return s.finish(ctx, tx, r.id, Viewer{ID: userID, Role: auth.Student}, "")
}

// Leave marks the player as left. They may join again until the battle
// ends. A host who leaves stays the host.
func (s *Service) Leave(ctx context.Context, code string, userID int64) (*Room, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	r, err := openRoom(ctx, tx, code)
	if err != nil {
		return nil, err
	}
	res, err := tx.ExecContext(ctx, "UPDATE battle_players SET left_at = coalesce(left_at, ?) WHERE room_id = ? AND user_id = ?",
		s.now().UnixMilli(), r.id, userID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotPlayer
	}
	return s.finish(ctx, tx, r.id, Viewer{ID: userID, Role: auth.Student}, "")
}

// Start moves a waiting room to running. Only the host may. Players who
// left while it waited are dropped. Problems are picked from the eligible
// pool (ones a player already solved in an earlier battle come last) and
// their current revisions pinned, in the same transaction that sets the
// times. A second Start finds the room running and is refused. Fewer
// problems than asked start anyway, with a note; none is refused.
func (s *Service) Start(ctx context.Context, code string, hostID int64) (*Room, error) {
	pool, err := s.EligibleProblems(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	r, err := openRoom(ctx, tx, code)
	if err != nil {
		return nil, err
	}
	if r.hostID != hostID {
		return nil, ErrNotHost
	}
	if b, err := s.blockedTx(ctx, tx, hostID); err != nil {
		return nil, err
	} else if b != nil {
		return nil, blockedErr(b)
	}
	if r.state != "waiting" {
		return nil, ErrNotWaiting
	}
	var topics []string
	if err := json.Unmarshal([]byte(r.topics), &topics); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM battle_players WHERE room_id = ? AND left_at IS NOT NULL", r.id); err != nil {
		return nil, err
	}
	var players int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM battle_players WHERE room_id = ?", r.id).Scan(&players); err != nil {
		return nil, err
	}
	if players == 0 {
		return nil, ErrNoPlayers
	}
	solved := map[int64]bool{}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT s.problem_id FROM battle_submissions s
		WHERE s.solved = 1 AND s.room_id != ? AND s.user_id IN (SELECT user_id FROM battle_players WHERE room_id = ?)`, r.id, r.id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		solved[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rng := rand.New(rand.NewPCG(rand.Uint64(), uint64(r.id)))
	picked := Pick(pool, RoomSpec{Topics: topics, Difficulty: r.diff, Count: r.count}, solved, rng)
	if len(picked) == 0 {
		return nil, ErrNoProblems
	}
	for i, pid := range picked {
		var rev int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM problem_revisions WHERE problem_id = ?
			AND content_hash = (SELECT content_hash FROM problems WHERE id = ?)`, pid, pid).Scan(&rev)
		if err != nil {
			return nil, fmt.Errorf("pin revision of problem %d: %w", pid, err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO battle_problems (room_id, position, problem_id, revision_id) VALUES (?, ?, ?, ?)",
			r.id, i+1, pid, rev); err != nil {
			return nil, err
		}
	}
	now := s.now()
	res, err := tx.ExecContext(ctx, "UPDATE battle_rooms SET state = 'running', started_at = ?, ends_at = ? WHERE id = ? AND state = 'waiting'",
		now.UnixMilli(), now.Add(time.Duration(r.minutes)*time.Minute).UnixMilli(), r.id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotWaiting
	}
	note := ""
	if len(picked) < r.count {
		note = fmt.Sprintf("Only %d of the %d problems you asked for matched, so this battle has %d.", len(picked), r.count, len(picked))
	}
	return s.finish(ctx, tx, r.id, Viewer{ID: hostID, Role: auth.Student}, note)
}

// GiveUp is final: the player stops competing and is counted as finished.
// They still watch.
func (s *Service) GiveUp(ctx context.Context, code string, userID int64) (*Room, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	r, err := openRoom(ctx, tx, code)
	if err != nil {
		return nil, err
	}
	var gave sql.NullInt64
	err = tx.QueryRowContext(ctx, "SELECT gave_up_at FROM battle_players WHERE room_id = ? AND user_id = ?", r.id, userID).Scan(&gave)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotPlayer
	}
	if err != nil {
		return nil, err
	}
	if r.state != "running" {
		return nil, ErrNotRunning
	}
	if gave.Valid {
		return nil, ErrGaveUp
	}
	if _, err := tx.ExecContext(ctx, "UPDATE battle_players SET gave_up_at = ? WHERE room_id = ? AND user_id = ? AND gave_up_at IS NULL",
		s.now().UnixMilli(), r.id, userID); err != nil {
		return nil, err
	}
	return s.finish(ctx, tx, r.id, Viewer{ID: userID, Role: auth.Student}, "")
}

// end writes the end of an open room at once. A running room becomes
// ended; a waiting one is closed, since it never started. by is "host" or
// "admin". Finalising and rating come later, in the sweep.
func (s *Service) end(ctx context.Context, tx *sql.Tx, id int64, by string) error {
	res, err := tx.ExecContext(ctx, `UPDATE battle_rooms SET state = CASE state WHEN 'running' THEN 'ended' ELSE 'closed' END,
		ended_at = ?, ended_by = ? WHERE id = ? AND state IN ('waiting', 'running')`, s.now().UnixMilli(), by, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotOpen
	}
	return nil
}

// HostEnd ends the room the host made.
func (s *Service) HostEnd(ctx context.Context, code string, hostID int64) (*Room, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	r, err := openRoom(ctx, tx, code)
	if err != nil {
		return nil, err
	}
	if r.hostID != hostID {
		return nil, ErrNotHost
	}
	if b, err := s.blockedTx(ctx, tx, hostID); err != nil {
		return nil, err
	} else if b != nil {
		return nil, blockedErr(b)
	}
	if err := s.end(ctx, tx, r.id, "host"); err != nil {
		return nil, err
	}
	return s.finish(ctx, tx, r.id, Viewer{ID: hostID, Role: auth.Student}, "")
}

// AdminEnd ends any open room by its id.
func (s *Service) AdminEnd(ctx context.Context, id int64, v Viewer) (*Room, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := roomByID(ctx, tx, id); err != nil {
		return nil, err
	}
	if err := s.end(ctx, tx, id, "admin"); err != nil {
		return nil, err
	}
	return s.finish(ctx, tx, id, v, "")
}
