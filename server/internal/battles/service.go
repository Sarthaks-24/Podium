package battles

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Sarthaks-24/podium/internal/jobs"
	"github.com/Sarthaks-24/podium/internal/problems"
)

// Service is the battles package's entry point. Later stages add rooms,
// judging and ratings to it.
type Service struct {
	DB *sql.DB
	// Pins answers the contest question for the eligibility rule.
	Pins PinChecker
	// Contests answers whether a contest is in progress. Nil means none is.
	Contests ContestGate
	// Now is the clock; tests replace it.
	Now func() time.Time
	// Codes makes room codes. Nil uses random ones; tests replace it.
	Codes func() string
	// Jobs is the judge queue, for Submit, Run and the purge of job
	// payloads. Nil is fine for code that never judges.
	Jobs *jobs.Service
	// Problems loads a pinned revision and stores code blobs.
	Problems *problems.Service

	// Hub carries live room snapshots. Nil means none are sent.
	Hub Publisher

	joins joinLimiter
	live  liveState
	// purged is when the purge last ran (the sweep runs it once a day).
	purged time.Time
}

// ContestGate is the one question rooms ask the contests package: is a
// contest in progress (published, not archived, started, and not yet over
// for everyone)? httpapi adapts it, so battles never imports contests.
type ContestGate interface {
	ContestInProgress(ctx context.Context) (bool, error)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

const onKey = "battles_on"

// On reports whether battles are switched on. They are off until the
// setting is "1".
func (s *Service) On(ctx context.Context) (bool, error) {
	var v string
	err := s.DB.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", onKey).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return v == "1", err
}

// TopicCount is the number of eligible problems of one topic, by
// difficulty. Unset counts problems whose organiser chose no difficulty:
// only a mixed room can draw them. A problem with several topics counts
// under each.
type TopicCount struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Easy   int    `json:"easy"`
	Medium int    `json:"medium"`
	Hard   int    `json:"hard"`
	Unset  int    `json:"unset"`
	Total  int    `json:"total"`
}

// PoolCounts is the pool of eligible problems, counted. Eligible is the
// number of distinct problems; Topics lists every topic in display order,
// zero counts included.
type PoolCounts struct {
	Eligible int          `json:"eligible"`
	Topics   []TopicCount `json:"topics"`
}

// EligibleProblems loads every eligible problem. The bank is small, so it
// reads the allowed problems and asks the contest seam about each.
func (s *Service) EligibleProblems(ctx context.Context) ([]PoolProblem, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, difficulty, battle_topics, coalesce(validated_hash = content_hash, 0), archived, deleted,
		tags, origin, solution_by_person, content_hash
		FROM problems WHERE battle_allowed = 1 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	type row struct {
		c                Candidate
		diff             string
		tags             string
		origin           string
		contentHash      string
		solutionByPerson bool
	}
	var all []row
	for rows.Next() {
		var r row
		var topics string
		if err := rows.Scan(&r.c.ID, &r.diff, &topics, &r.c.Validated, &r.c.Archived, &r.c.Deleted,
			&r.tags, &r.origin, &r.solutionByPerson, &r.contentHash); err != nil {
			rows.Close()
			return nil, err
		}
		if err := json.Unmarshal([]byte(topics), &r.c.Topics); err != nil {
			rows.Close()
			return nil, fmt.Errorf("problem %d battle_topics: %w", r.c.ID, err)
		}
		r.c.Allowed = true
		draft, err := problems.IsAIDraft(r.tags, r.origin, r.solutionByPerson)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("problem %d AI draft: %w", r.c.ID, err)
		}
		r.c.AIDraft = draft || r.origin == problems.OriginAI
		all = append(all, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []PoolProblem{}
	for _, r := range all {
		if r.c.AIDraft {
			accepted, err := problems.Accepted(ctx, s.DB, r.c.ID, r.contentHash)
			if err != nil {
				return nil, err
			}
			r.c.Accepted = accepted
		}
		ok, err := Eligible(ctx, r.c, s.Pins)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, PoolProblem{ID: r.c.ID, Topics: r.c.Topics, Difficulty: r.diff})
		}
	}
	return out, nil
}

// Pool counts the eligible problems by topic and difficulty.
func (s *Service) Pool(ctx context.Context) (*PoolCounts, error) {
	pool, err := s.EligibleProblems(ctx)
	if err != nil {
		return nil, err
	}
	out := &PoolCounts{Eligible: len(pool), Topics: make([]TopicCount, len(Topics))}
	at := map[string]int{}
	for i, t := range Topics {
		out.Topics[i] = TopicCount{ID: t.ID, Name: t.Name}
		at[t.ID] = i
	}
	for _, p := range pool {
		for _, id := range p.Topics {
			i, ok := at[id]
			if !ok {
				continue
			}
			c := &out.Topics[i]
			switch p.Difficulty {
			case "easy":
				c.Easy++
			case "medium":
				c.Medium++
			case "hard":
				c.Hard++
			default:
				c.Unset++
			}
			c.Total++
		}
	}
	return out, nil
}

// Battle notes shown when an organiser adds a problem to a contest.
const (
	NoteRunning = "running"
	NoteRecent  = "recent"
)

// recentDays is how long after a battle started a problem still counts as
// recently used.
const recentDays = 30

// BattleNote says whether any of the problems is in a running battle
// (NoteRunning), or else was used in a battle that started in the last 30
// days (NoteRecent). It returns "" when neither applies. contests defines
// the interface this satisfies.
func (s *Service) BattleNote(ctx context.Context, problemIDs []int64) (string, error) {
	note := ""
	since := s.now().Add(-recentDays * 24 * time.Hour).UnixMilli()
	for _, id := range problemIDs {
		var running, recent bool
		err := s.DB.QueryRowContext(ctx, `SELECT
			coalesce(max(r.state = 'running'), 0),
			coalesce(max(r.state IN ('running', 'ended') AND r.started_at >= ?), 0)
			FROM battle_problems bp JOIN battle_rooms r ON r.id = bp.room_id WHERE bp.problem_id = ?`, since, id).Scan(&running, &recent)
		if err != nil {
			return "", err
		}
		if running {
			return NoteRunning, nil
		}
		if recent {
			note = NoteRecent
		}
	}
	return note, nil
}
