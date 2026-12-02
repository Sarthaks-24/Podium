package problems

// Problem revisions. The problems row
// is the editable working copy; every save that changes anything a
// revision records adds an immutable problem_revisions row with its tests
// in revision_tests. Contests pin a revision (package contests), so what a
// student was shown and what judged them can be read back later.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxReason bounds the reason a setter gives for a change.
const MaxReason = 500

// RevisionNote says who made a change and why. By is 0 for changes the
// server makes (generated outputs and inputs).
type RevisionNote struct {
	By     int64
	Reason string
	Force  bool
}

// RevisionSubtask is a subtask as a revision records it. GeneratorArgs is nil
// in a revision made before v2.1.0, which did not record them, and never nil
// in one made since.
type RevisionSubtask struct {
	Idx           int      `json:"idx"`
	Points        int      `json:"points"`
	Title         string   `json:"title"`
	Tests         string   `json:"tests"`
	GeneratorArgs []string `json:"generator_args"`
}

// Revision is one immutable version of a problem.
type Revision struct {
	ID, ProblemID int64
	Rev           int
	ContentHash   string
	// StatementHash is the SHA-256 of Statement; "" when not recorded.
	StatementHash     string
	Title, Statement  string
	StatementRecorded bool
	// The limits and checker are nil only in a reconstructed revision no
	// judging job recorded them for.
	TimeLimitMS, MemoryLimitMB *int
	Checker                    *string
	Epsilon                    *float64
	CheckerSHA                 string
	Reference, Brute           SourceRef
	Validator, Generator       SourceRef
	Samples                    []int
	Subtasks                   []RevisionSubtask
	// Starters is the starter code students see, by language (v4 E5);
	// empty in revisions from before it.
	Starters map[string]string
	// Mode, LockedTop and LockedBottom are the function problem fields
	// (v2.0.2); a revision from before them reads as a whole problem.
	Mode                    string
	LockedTop, LockedBottom map[string]string
	// Reconstructed marks a revision the upgrade to v1.2.0 made for a
	// contest pin older than the working copy: tests only.
	Reconstructed bool
	CreatedBy     int64
	CreatedAt     time.Time
	Reason        string
}

// SourceRef is a program as a revision records it: its language and the
// SHA-256 of its text ("" and "" when the problem has none).
type SourceRef struct {
	Language, SHA string
}

func refOf(s *Source) SourceRef {
	if s == nil {
		return SourceRef{}
	}
	return SourceRef{s.Language, SHA([]byte(s.Source))}
}

// RevisionTest is one test of a revision, by the hashes of its files.
type RevisionTest struct {
	Idx                   int
	Kind                  string
	InputSHA, OutputSHA   string
	InputSize, OutputSize int64
}

// revisionOf is the revision the working copy p is, without id, number,
// author or time.
func revisionOf(p *Problem) Revision {
	tl, mem, checker, eps := p.TimeLimitMS, p.MemoryLimitMB, p.Checker, p.Epsilon
	r := Revision{ProblemID: p.ID, ContentHash: p.ContentHash, StatementHash: SHA([]byte(p.Statement)),
		Title: p.Title, Statement: p.Statement, StatementRecorded: true,
		TimeLimitMS: &tl, MemoryLimitMB: &mem, Checker: &checker, Epsilon: &eps,
		Reference: refOf(&p.Reference), Brute: refOf(p.Brute), Validator: refOf(p.Validator), Generator: refOf(p.Generator),
		Samples: append([]int{}, p.Samples...), Subtasks: []RevisionSubtask{}, Starters: maps.Clone(startersOrEmpty(p.Starters)),
		Mode: modeOrWhole(p.Mode), LockedTop: maps.Clone(startersOrEmpty(p.LockedTop)), LockedBottom: maps.Clone(startersOrEmpty(p.LockedBottom))}
	if p.Checker == CheckerCustom {
		r.CheckerSHA = SHA([]byte(p.CheckerSource))
	}
	for _, st := range p.Subtasks {
		r.Subtasks = append(r.Subtasks, RevisionSubtask{st.Idx, st.Points, st.Title, st.Tests, append([]string{}, st.GeneratorArgs...)})
	}
	return r
}

// subtasksEqual compares two revisions' subtasks. Generator arguments are
// compared only when both revisions recorded them, so a problem whose newest
// revision predates v2.1.0 is not reported as changed.
func subtasksEqual(a, b []RevisionSubtask) bool {
	return slices.EqualFunc(a, b, func(x, y RevisionSubtask) bool {
		return x.Idx == y.Idx && x.Points == y.Points && x.Title == y.Title && x.Tests == y.Tests &&
			(x.GeneratorArgs == nil || y.GeneratorArgs == nil || slices.Equal(x.GeneratorArgs, y.GeneratorArgs))
	})
}

// sameRevision reports whether two revisions record the same problem:
// everything judging depends on (the content hash), the title and
// statement students read, the subtask titles they see, the starter code
// their editor opens with, the generator, and a function problem's mode
// and locked parts (also in the hash, but compared here so a revision
// never depends on that alone). Tags, slug, difficulty and
// the generator plan are bank details and make no revision.
func sameRevision(a, b Revision) bool {
	return a.ContentHash == b.ContentHash && a.StatementRecorded && b.StatementRecorded &&
		a.Title == b.Title && a.Statement == b.Statement && a.Generator == b.Generator &&
		subtasksEqual(a.Subtasks, b.Subtasks) && maps.Equal(startersOrEmpty(a.Starters), startersOrEmpty(b.Starters)) &&
		modeOrWhole(a.Mode) == modeOrWhole(b.Mode) && maps.Equal(startersOrEmpty(a.LockedTop), startersOrEmpty(b.LockedTop)) &&
		maps.Equal(startersOrEmpty(a.LockedBottom), startersOrEmpty(b.LockedBottom))
}

// StatementChanged reports whether the title or statement differ.
func StatementChanged(a, b *Revision) bool {
	return a.Title != b.Title || a.StatementHash != b.StatementHash || a.StatementRecorded != b.StatementRecorded
}

const revisionColumns = `id, problem_id, rev, content_hash, statement_hash, title, statement_md, statement_recorded,
	time_limit_ms, memory_limit_mb, checker, epsilon, checker_sha, reference_language, reference_sha, brute_language, brute_sha,
	validator_language, validator_sha, generator_language, generator_sha, samples, subtasks, reconstructed,
	coalesce(created_by, 0), created_at, reason, starters, mode, locked_top, locked_bottom`

func scanRevision(sc interface{ Scan(...any) error }) (*Revision, error) {
	var r Revision
	var tl, mem sql.NullInt64
	var checker sql.NullString
	var eps sql.NullFloat64
	var samples, subtasks, starters, top, bottom string
	var created int64
	err := sc.Scan(&r.ID, &r.ProblemID, &r.Rev, &r.ContentHash, &r.StatementHash, &r.Title, &r.Statement, &r.StatementRecorded,
		&tl, &mem, &checker, &eps, &r.CheckerSHA, &r.Reference.Language, &r.Reference.SHA, &r.Brute.Language, &r.Brute.SHA,
		&r.Validator.Language, &r.Validator.SHA, &r.Generator.Language, &r.Generator.SHA, &samples, &subtasks,
		&r.Reconstructed, &r.CreatedBy, &created, &r.Reason, &starters, &r.Mode, &top, &bottom)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if tl.Valid {
		v := int(tl.Int64)
		r.TimeLimitMS = &v
	}
	if mem.Valid {
		v := int(mem.Int64)
		r.MemoryLimitMB = &v
	}
	if checker.Valid {
		r.Checker = &checker.String
	}
	if eps.Valid {
		r.Epsilon = &eps.Float64
	}
	// An unreadable list is an error, never an empty one: a pin update
	// would store no points and score the problem at 0 for everyone.
	if err := json.Unmarshal([]byte(samples), &r.Samples); err != nil {
		return nil, fmt.Errorf("revision %d samples: %w", r.ID, err)
	}
	if err := json.Unmarshal([]byte(subtasks), &r.Subtasks); err != nil {
		return nil, fmt.Errorf("revision %d subtasks: %w", r.ID, err)
	}
	if err := json.Unmarshal([]byte(starters), &r.Starters); err != nil {
		return nil, fmt.Errorf("revision %d starters: %w", r.ID, err)
	}
	if err := json.Unmarshal([]byte(top), &r.LockedTop); err != nil {
		return nil, fmt.Errorf("revision %d locked_top: %w", r.ID, err)
	}
	if err := json.Unmarshal([]byte(bottom), &r.LockedBottom); err != nil {
		return nil, fmt.Errorf("revision %d locked_bottom: %w", r.ID, err)
	}
	r.Samples = nonNilInts(r.Samples)
	if r.Subtasks == nil {
		r.Subtasks = []RevisionSubtask{}
	}
	r.CreatedAt = time.UnixMilli(created)
	return &r, nil
}

// latestRevision returns the problem's newest revision, or nil when it has
// none.
func latestRevision(ctx context.Context, q queryer, problemID int64) (*Revision, error) {
	r, err := scanRevision(q.QueryRowContext(ctx, "SELECT "+revisionColumns+
		" FROM problem_revisions WHERE problem_id = ? ORDER BY rev DESC LIMIT 1", problemID))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return r, err
}

// writeRevision records p as a new revision unless its newest revision
// already records it. It returns the revision p now is and whether it was
// written. A new revision also stores the text of each program it holds a
// hash of, so the version can be brought back later (stage H).
func writeRevision(ctx context.Context, tx *sql.Tx, blobs Blobs, p *Problem, note RevisionNote, now time.Time) (*Revision, bool, error) {
	latest, err := latestRevision(ctx, tx, p.ID)
	if err != nil {
		return nil, false, err
	}
	r := revisionOf(p)
	if latest != nil && sameRevision(*latest, r) && !note.Force {
		return latest, false, nil
	}
	r.Rev = 1
	if latest != nil {
		r.Rev = latest.Rev + 1
	}
	r.CreatedBy, r.CreatedAt, r.Reason = note.By, now, limitReason(note.Reason)
	samples, _ := json.Marshal(nonNilInts(r.Samples))
	subtasks, _ := json.Marshal(r.Subtasks)
	starters, _ := json.Marshal(startersOrEmpty(r.Starters))
	top, _ := json.Marshal(startersOrEmpty(r.LockedTop))
	bottom, _ := json.Marshal(startersOrEmpty(r.LockedBottom))
	var by any
	if note.By > 0 {
		by = note.By
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO problem_revisions (problem_id, rev, content_hash, statement_hash, title, statement_md,
		statement_recorded, time_limit_ms, memory_limit_mb, checker, epsilon, checker_sha, reference_language, reference_sha,
		brute_language, brute_sha, validator_language, validator_sha, generator_language, generator_sha, samples,
		subtasks, reconstructed, created_by, created_at, reason, starters, mode, locked_top, locked_bottom)
		VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		p.ID, r.Rev, r.ContentHash, r.StatementHash, r.Title, r.Statement, *r.TimeLimitMS, *r.MemoryLimitMB, *r.Checker, *r.Epsilon,
		r.CheckerSHA, r.Reference.Language, r.Reference.SHA, r.Brute.Language, r.Brute.SHA, r.Validator.Language, r.Validator.SHA,
		r.Generator.Language, r.Generator.SHA, string(samples), string(subtasks), by, now.UnixMilli(), r.Reason, string(starters),
		modeOrWhole(r.Mode), string(top), string(bottom)).Scan(&r.ID)
	if err != nil {
		return nil, false, fmt.Errorf("record revision %d of problem %d: %w", r.Rev, p.ID, err)
	}
	for _, t := range p.Tests {
		if _, err := tx.ExecContext(ctx, `INSERT INTO revision_tests (revision_id, idx, kind, input_sha, output_sha, input_size, output_size)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, r.ID, t.Idx, p.TestKind(t.Idx), t.InputSHA, nullIfEmpty(t.OutputSHA), t.InputSize, t.OutputSize); err != nil {
			return nil, false, fmt.Errorf("record revision %d tests: %w", r.Rev, err)
		}
	}
	if blobs.Dir == "" {
		// A job kind built without a file store (ValidateKind may be) has
		// nowhere to put the texts; a Blobs with no Dir would write them into
		// the working directory.
		return &r, true, nil
	}
	texts := []string{p.Reference.Source}
	for _, src := range []*Source{p.Brute, p.Validator, p.Generator} {
		if src != nil {
			texts = append(texts, src.Source)
		}
	}
	if p.Checker == CheckerCustom {
		texts = append(texts, p.CheckerSource)
	}
	for _, text := range texts {
		if _, err := blobs.Put(ctx, tx, []byte(text)); err != nil {
			return nil, false, fmt.Errorf("record revision %d programs: %w", r.Rev, err)
		}
	}
	return &r, true, nil
}

func limitReason(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= MaxReason {
		return s
	}
	return strings.ToValidUTF8(s[:MaxReason], "")
}

// LiveContest is a running contest that pins a problem.
type LiveContest struct {
	ContestID int64  `json:"contest_id"`
	Slug      string `json:"slug"`
	Title     string `json:"title"`
	Label     string `json:"label"`
}

// liveContestsOf lists the published, unarchived contests pinning the
// problem that are running at now: from their start to their close plus
// the longest personal extension.
func liveContestsOf(ctx context.Context, q queryer, problemID int64, now time.Time) ([]LiveContest, error) {
	rows, err := q.QueryContext(ctx, `SELECT c.id, c.slug, c.title, cp.label FROM contest_problems cp JOIN contests c ON c.id = cp.contest_id
		JOIN contest_final f ON f.contest_id = c.id
		WHERE cp.problem_id = ? AND c.published = 1 AND c.archived = 0 AND c.starts_at <= ? AND ? < f.final_at
		ORDER BY c.starts_at, c.id`, problemID, now.UnixMilli(), now.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LiveContest{}
	for rows.Next() {
		var c LiveContest
		if err := rows.Scan(&c.ContestID, &c.Slug, &c.Title, &c.Label); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// LiveContests lists the running contests that pin the problem.
func (s *Service) LiveContests(ctx context.Context, problemID int64) ([]LiveContest, error) {
	return liveContestsOf(ctx, s.DB, problemID, s.now())
}

// requireReason refuses a save that would make a new revision while a live
// contest pins the problem, unless the setter says why.
func (s *Service) requireReason(ctx context.Context, tx *sql.Tx, p *Problem, note RevisionNote) error {
	if utf8.RuneCountInString(strings.TrimSpace(note.Reason)) > MaxReason {
		return FieldErrors{"reason": fmt.Sprintf("Keep the reason under %d characters.", MaxReason)}
	}
	if strings.TrimSpace(note.Reason) != "" {
		return nil
	}
	latest, err := latestRevision(ctx, tx, p.ID)
	if err != nil {
		return err
	}
	q := *p
	q.ContentHash = ContentHash(&q)
	if latest != nil && sameRevision(*latest, revisionOf(&q)) {
		return nil
	}
	live, err := liveContestsOf(ctx, tx, p.ID, s.now())
	if err != nil || len(live) == 0 {
		return err
	}
	return FieldErrors{"reason": fmt.Sprintf("This problem is %s in the live contest %s. Say why you are changing it; the reason is kept with the new revision.",
		live[0].Label, live[0].Title)}
}

// RevisionByID returns a revision by its id.
func (s *Service) RevisionByID(ctx context.Context, id int64) (*Revision, error) {
	return scanRevision(s.DB.QueryRowContext(ctx, "SELECT "+revisionColumns+" FROM problem_revisions WHERE id = ?", id))
}

// Revisions returns a problem's newest revisions, at most limit, and how
// many it has. Each is returned with the one before it, so callers can say
// what changed: prev[i] is the revision before list[i], or nil.
func (s *Service) Revisions(ctx context.Context, problemID int64, limit int) (list []*Revision, prev []*Revision, total int, err error) {
	if err := s.DB.QueryRowContext(ctx, "SELECT count(*) FROM problem_revisions WHERE problem_id = ?", problemID).Scan(&total); err != nil {
		return nil, nil, 0, err
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT "+revisionColumns+" FROM problem_revisions WHERE problem_id = ? ORDER BY rev DESC LIMIT ?", problemID, limit+1)
	if err != nil {
		return nil, nil, 0, err
	}
	defer rows.Close()
	var all []*Revision
	for rows.Next() {
		r, err := scanRevision(rows)
		if err != nil {
			return nil, nil, 0, err
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, 0, err
	}
	for i := range min(len(all), limit) {
		list = append(list, all[i])
		if i+1 < len(all) {
			prev = append(prev, all[i+1])
		} else {
			prev = append(prev, nil)
		}
	}
	return list, prev, total, nil
}

// RevisionTests returns a revision's tests in order.
func (s *Service) RevisionTests(ctx context.Context, revisionID int64) ([]RevisionTest, error) {
	return revisionTestsIn(ctx, s.DB, revisionID)
}

func revisionTestsIn(ctx context.Context, q queryer, revisionID int64) ([]RevisionTest, error) {
	rows, err := q.QueryContext(ctx, `SELECT idx, kind, input_sha, coalesce(output_sha, ''), input_size, output_size
		FROM revision_tests WHERE revision_id = ? ORDER BY idx`, revisionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RevisionTest{}
	for rows.Next() {
		var t RevisionTest
		if err := rows.Scan(&t.Idx, &t.Kind, &t.InputSHA, &t.OutputSHA, &t.InputSize, &t.OutputSize); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// CheckRevisions lists every live problem whose working copy is not recorded
// by its newest revision, and every contest pin without a revision. An empty
// list means no write skipped its revision; podium-server check
// reports it.
func CheckRevisions(ctx context.Context, db *sql.DB) ([]string, error) {
	// A tombstone keeps its old revisions but has no working copy to match.
	rows, err := db.QueryContext(ctx, "SELECT id FROM problems WHERE deleted = 0 ORDER BY id")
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
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, id := range ids {
		p, err := load(ctx, db, id)
		if err != nil {
			return nil, err
		}
		latest, err := latestRevision(ctx, db, id)
		if err != nil {
			return nil, err
		}
		switch {
		case latest == nil:
			out = append(out, fmt.Sprintf("problem %d (%s) has no revision", id, p.Slug))
		case !sameRevision(*latest, revisionOf(p)):
			out = append(out, fmt.Sprintf("problem %d (%s) differs from its newest revision %d", id, p.Slug, latest.Rev))
		default:
			tests, err := (&Service{DB: db}).RevisionTests(ctx, latest.ID)
			if err != nil {
				return nil, err
			}
			if !sameTests(p, tests) {
				out = append(out, fmt.Sprintf("problem %d (%s) has tests its newest revision %d does not list", id, p.Slug, latest.Rev))
			}
		}
	}
	// Every contest label is pinned to a revision (v3 has no retention job
	// that releases pins).
	var pins int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM contest_problems cp WHERE cp.revision_id IS NULL`).Scan(&pins); err != nil {
		return nil, err
	}
	if pins > 0 {
		out = append(out, fmt.Sprintf("%d contest pins have no revision", pins))
	}
	return out, nil
}

func sameTests(p *Problem, tests []RevisionTest) bool {
	if len(tests) != len(p.Tests) {
		return false
	}
	for i, t := range p.Tests {
		r := tests[i]
		if r.Idx != t.Idx || r.InputSHA != t.InputSHA || r.OutputSHA != t.OutputSHA || r.Kind != p.TestKind(t.Idx) {
			return false
		}
	}
	return true
}

// OpenContests lists the published, unarchived contests that pin the
// problem and have not ended, whether or not they have started.
func (s *Service) OpenContests(ctx context.Context, problemID int64) ([]LiveContest, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT c.id, c.slug, c.title, cp.label FROM contest_problems cp JOIN contests c ON c.id = cp.contest_id
		JOIN contest_final f ON f.contest_id = c.id
		WHERE cp.problem_id = ? AND c.published = 1 AND c.archived = 0 AND ? < f.final_at
		ORDER BY c.starts_at, c.id`, problemID, s.now().UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LiveContest{}
	for rows.Next() {
		var c LiveContest
		if err := rows.Scan(&c.ContestID, &c.Slug, &c.Title, &c.Label); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
