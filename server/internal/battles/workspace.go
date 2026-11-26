package battles

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Sarthaks-24/podium/internal/judge"
	"github.com/Sarthaks-24/podium/internal/problems"
)

// WorkspaceView is one battle problem as the editor loads it: the same
// fields the practice workspace answers, from the revision the room pinned.
// Hidden tests are never in it, only the samples the statement shows.
type WorkspaceView struct {
	ProblemID     int64             `json:"problem_id"`
	Title         string            `json:"title"`
	StatementMD   string            `json:"statement_md"`
	TimeLimitMS   int               `json:"time_limit_ms"`
	MemoryLimitMB int               `json:"memory_limit_mb"`
	Languages     []LanguageView    `json:"languages"`
	Samples       []SampleView      `json:"samples"`
	Starters      map[string]string `json:"starters"`
	Mode          string            `json:"mode"`
	LockedTop     map[string]string `json:"locked_top"`
	LockedBottom  map[string]string `json:"locked_bottom"`
	LockedCode    string            `json:"locked_code"`
	Draft         *DraftView        `json:"draft"`
	// Submissions are the player's own Submits on this problem, newest first.
	Submissions []SubmissionView `json:"submissions"`
	ServerNow   int64            `json:"server_now"`
}

// LanguageView is a choice of the editor's language select.
type LanguageView struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	TimeFactor float64 `json:"time_factor"`
}

// SampleView is one public example of the statement.
type SampleView struct {
	Idx    int    `json:"idx"`
	Input  string `json:"input"`
	Output string `json:"output"`
}

// DraftView is the player's saved code for the problem.
type DraftView struct {
	Language  string `json:"language"`
	Source    string `json:"source"`
	UpdatedAt int64  `json:"updated_at"`
}

var editorLanguages = []string{"cpp17", "java21", "python3", "node22"}

// Workspace loads the problem at a position of a running room for a player
// who is still in it, including one who gave up (who reads but does not
// play). The statement, samples and locked code come from the pinned
// revision, so an edit of the bank mid-battle changes nothing.
func (s *Service) Workspace(ctx context.Context, code string, position int, userID int64) (*WorkspaceView, error) {
	pn, err := pin(ctx, s.DB, code, position)
	if err != nil {
		return nil, err
	}
	var left sql.NullInt64
	err = s.DB.QueryRowContext(ctx, "SELECT left_at FROM battle_players WHERE room_id = ? AND user_id = ?", pn.roomID, userID).Scan(&left)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && left.Valid) {
		return nil, ErrNotPlayer
	}
	if err != nil {
		return nil, err
	}
	p, err := s.Problems.AtRevision(ctx, pn.problemID, pn.revisionID)
	if err != nil {
		return nil, err
	}
	w := &WorkspaceView{ProblemID: p.ID, Title: p.Title, StatementMD: p.Statement, TimeLimitMS: p.TimeLimitMS, MemoryLimitMB: p.MemoryLimitMB,
		Languages: []LanguageView{}, Samples: []SampleView{}, Starters: map[string]string{}, Mode: problems.ModeWhole,
		LockedTop: map[string]string{}, LockedBottom: map[string]string{}, LockedCode: "shown", Submissions: []SubmissionView{},
		ServerNow: s.now().UnixMilli()}
	for l, c := range p.Starters {
		w.Starters[l] = c
	}
	if p.IsFunction() {
		w.Mode = problems.ModeFunction
	}
	for _, id := range editorLanguages {
		if !p.Offers(id) {
			continue
		}
		l := judge.Languages[id]
		w.Languages = append(w.Languages, LanguageView{ID: id, Name: l.Name, TimeFactor: l.TimeFactor})
		if p.IsFunction() {
			w.LockedTop[id], w.LockedBottom[id] = p.LockedTop[id], p.LockedBottom[id]
		}
	}
	for _, t := range p.Tests {
		if p.TestKind(t.Idx) != problems.KindSample || t.OutputSHA == "" {
			continue
		}
		in, _ := s.Problems.Blobs.Read(t.InputSHA, maxShown+1)
		out, _ := s.Problems.Blobs.Read(t.OutputSHA, maxShown+1)
		w.Samples = append(w.Samples, SampleView{Idx: t.Idx, Input: clip(string(in)), Output: clip(string(out))})
	}
	var d DraftView
	err = s.DB.QueryRowContext(ctx, "SELECT language, source, updated_at FROM battle_drafts WHERE room_id = ? AND user_id = ? AND position = ?",
		pn.roomID, userID, position).Scan(&d.Language, &d.Source, &d.UpdatedAt)
	if err == nil {
		w.Draft = &d
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM battle_submissions WHERE room_id = ? AND user_id = ? AND position = ? AND kind = 'submit'
		ORDER BY id DESC LIMIT 20`, pn.roomID, userID, position)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		v, err := s.Submission(ctx, id, userID)
		if err != nil {
			return nil, err
		}
		w.Submissions = append(w.Submissions, *v)
	}
	return w, nil
}
