package problems

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Sarthaks-24/podium/internal/judgeapi"
)

// SubmitPayload is the judge's payload for a Submit of prog on this problem:
// limits, checker, and the tests samples first, then each subtask's tests in
// subtask order. Open tests are Run's, never Submit's. Reveal asks the worker
// to report the output of the first failing hidden test; it is for
// submissions that never count. The caller sets StopOnSampleFail and the
// checker source hash.
//
// Contest, practice and battle Submits all build their payload here, so the
// three can never judge differently.
func (p *Problem) SubmitPayload(submissionID int64, prog judgeapi.Program, reveal bool) judgeapi.SubmitPayload {
	pl := judgeapi.SubmitPayload{SubmissionID: submissionID, Program: prog, TimeLimitMS: p.TimeLimitMS,
		MemoryLimitMB: p.MemoryLimitMB, Checker: judgeapi.Checker{Type: p.Checker, Epsilon: p.Epsilon},
		StopOnSampleFail: true, Reveal: reveal}
	byIdx := map[int]Test{}
	for _, t := range p.Tests {
		byIdx[t.Idx] = t
	}
	for _, t := range p.Tests {
		if p.IsSample(t.Idx) {
			pl.Tests = append(pl.Tests, judgeapi.SubmitTest{Idx: t.Idx, Sample: true, InputSHA: t.InputSHA, OutputSHA: t.OutputSHA})
		}
	}
	for _, st := range p.Subtasks {
		pl.Subtasks = append(pl.Subtasks, judgeapi.Subtask{Idx: st.Idx, Points: st.Points})
		nums, _ := ParseRanges(st.Tests)
		for _, n := range nums {
			if t, ok := byIdx[n]; ok {
				pl.Tests = append(pl.Tests, judgeapi.SubmitTest{Idx: n, Subtask: st.Idx, InputSHA: t.InputSHA, OutputSHA: t.OutputSHA})
			}
		}
	}
	return pl
}

// RunPayload is the judge's payload for a Run of prog on this problem: the
// limits and the checker, with no inputs yet. Add SampleInputs, or one
// custom input.
func (p *Problem) RunPayload(prog judgeapi.Program) judgeapi.RunPayload {
	return judgeapi.RunPayload{Program: prog, TimeLimitMS: p.TimeLimitMS, MemoryLimitMB: p.MemoryLimitMB,
		Checker: judgeapi.Checker{Type: p.Checker, Epsilon: p.Epsilon}}
}

// SampleInputs lists the samples (the open tests a Run shows) with their
// expected outputs.
func (p *Problem) SampleInputs() []judgeapi.RunInput {
	var in []judgeapi.RunInput
	for _, t := range p.Tests {
		if p.IsSample(t.Idx) {
			in = append(in, judgeapi.RunInput{Idx: t.Idx, InputSHA: t.InputSHA, ExpectedSHA: t.OutputSHA})
		}
	}
	return in
}

// AtRevision loads a problem as one of its revisions recorded it: title,
// statement, limits, checker, samples, subtasks, tests, starting and locked
// code. Everything else is the working copy. A later edit of the problem
// does not change what it returns, so a battle judges the version it
// started with. It returns ErrNotFound for a revision of another problem.
func (s *Service) AtRevision(ctx context.Context, problemID, revisionID int64) (*Problem, error) {
	rev, err := s.RevisionByID(ctx, revisionID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && rev.ProblemID != problemID) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	tests, err := s.RevisionTests(ctx, revisionID)
	if err != nil {
		return nil, err
	}
	p, err := s.Get(ctx, problemID)
	if err != nil {
		return nil, err
	}
	if rev.TimeLimitMS == nil || rev.MemoryLimitMB == nil || rev.Checker == nil || rev.Epsilon == nil {
		return nil, ErrNotFound
	}
	return s.problemAt(rev, tests, p)
}
