package problems

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/Sarthaks-24/podium/internal/auth"
)

var acceptanceFixtureID int

func acceptanceProblem(t *testing.T, s *Service) *Problem {
	t.Helper()
	acceptanceFixtureID++
	ctx := context.Background()
	p := importExample(t, s, "a-plus-b")
	if _, err := s.DB.ExecContext(ctx, `UPDATE problems SET slug = ?, origin = 'ai', tags = '[" AI Draft "]',
		validated_hash = content_hash, validated_at = 1 WHERE id = ?`, fmt.Sprintf("acceptance-%d", acceptanceFixtureID), p.ID); err != nil {
		t.Fatal(err)
	}
	p, err := s.Get(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func acceptReason() string { return "Reviewed generated problem" }

func TestIsAIDraft(t *testing.T) {
	for _, tc := range []struct {
		tags, origin string
		person       bool
		want         bool
	}{{`["ai draft"]`, "", false, true}, {`[" AI Draft "]`, "", false, true}, {`[]`, "ai", false, true}, {`[]`, "ai", true, false}, {`["other"]`, "manual", false, false}} {
		got, err := IsAIDraft(tc.tags, tc.origin, tc.person)
		if err != nil || got != tc.want {
			t.Errorf("IsAIDraft(%q, %q, %v) = %v, %v", tc.tags, tc.origin, tc.person, got, err)
		}
	}
	if _, err := IsAIDraft("{", "ai", false); err == nil {
		t.Fatal("invalid tags JSON was accepted")
	}
}

func TestAcceptRefusesUnvalidated(t *testing.T) {
	s := newBank(t)
	p := acceptanceProblem(t, s)
	_, err := s.DB.Exec(`UPDATE problems SET validated_hash = NULL WHERE id = ?`, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, refusals, err := s.Accept(context.Background(), []int64{p.ID}, acceptReason(), 0)
	if err != nil || len(refusals) != 1 || refusals[0].Code != "not_validated" {
		t.Fatalf("refusals %+v, err %v", refusals, err)
	}
}

func TestAcceptRefusesNonAI(t *testing.T) {
	s := newBank(t)
	p := acceptanceProblem(t, s)
	if _, err := s.DB.Exec(`UPDATE problems SET tags = '[]', origin = 'manual' WHERE id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}
	_, refusals, err := s.Accept(context.Background(), []int64{p.ID}, acceptReason(), 0)
	if err != nil || len(refusals) != 1 || refusals[0].Code != "not_ai" {
		t.Fatalf("refusals %+v, err %v", refusals, err)
	}
}

func TestAcceptanceLapsesOnContentChange(t *testing.T) {
	s := newBank(t)
	p := acceptanceProblem(t, s)
	ctx := context.Background()
	if _, err := s.DB.Exec(`INSERT INTO users (id, email, role, created_at) VALUES
		(1, 'admin@college.edu', 'admin', 1), (2, 'owner@college.edu', 'owner', 1)`); err != nil {
		t.Fatal(err)
	}
	if ids, refusals, err := s.Accept(ctx, []int64{p.ID}, acceptReason(), 1); err != nil || len(ids) != 1 || len(refusals) != 0 {
		t.Fatalf("accept: %v %v %v", ids, refusals, err)
	}
	before, err := s.Get(context.Background(), p.ID)
	if err != nil {
		t.Fatal(err)
	}
	e := editOf(before)
	e.TimeLimitMS++
	updated, err := s.Update(context.Background(), p.ID, e)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := Accepted(context.Background(), s.DB, p.ID, updated.ContentHash); err != nil || ok {
		t.Fatalf("new hash accepted: %v %v", ok, err)
	}
	if ok, err := Accepted(context.Background(), s.DB, p.ID, before.ContentHash); err != nil || ok {
		t.Fatalf("old hash acceptance still live after content change: %v %v", ok, err)
	}
	if _, err := s.DB.Exec(`UPDATE problems SET validated_hash=content_hash WHERE id=?`, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, refusals, err := s.Accept(ctx, []int64{p.ID}, acceptReason(), 2); err != nil || len(refusals) != 0 {
		t.Fatalf("reaccept changed hash: %v %v", refusals, err)
	}
	if ok, err := Accepted(context.Background(), s.DB, p.ID, updated.ContentHash); err != nil || !ok {
		t.Fatalf("new hash not accepted: %v %v", ok, err)
	}
	if ok, err := Accepted(context.Background(), s.DB, p.ID, before.ContentHash); err != nil || ok {
		t.Fatalf("old hash still accepted: %v %v", ok, err)
	}
	var withdrawn int
	if err := s.DB.QueryRow(`SELECT count(*) FROM problem_acceptances WHERE problem_id=? AND withdrawn_at IS NOT NULL AND withdraw_reason='content changed'`, p.ID).Scan(&withdrawn); err != nil || withdrawn != 1 {
		t.Fatalf("auto-withdraw count %d: %v", withdrawn, err)
	}
	var oldHash string
	var withdrawnBy sql.NullInt64
	if err := s.DB.QueryRow(`SELECT content_hash, withdrawn_by FROM problem_acceptances WHERE problem_id=? AND withdrawn_at IS NOT NULL AND withdraw_reason='content changed'`, p.ID).Scan(&oldHash, &withdrawnBy); err != nil {
		t.Fatal(err)
	}
	if oldHash != before.ContentHash {
		t.Errorf("withdrawn hash %q, want old hash %q", oldHash, before.ContentHash)
	}
	if withdrawnBy.Valid {
		t.Errorf("withdrawn_by %+v, want NULL when the editing user is unknown", withdrawnBy)
	}
	var audits int
	if err := s.DB.QueryRow(`SELECT count(*) FROM site_audit WHERE action='problem_acceptance_withdrawn'
		AND json_extract(details, '$.problem_id')=? AND json_extract(details, '$.content_hash')=?
		AND json_extract(details, '$.reason')='content changed'`, p.ID, before.ContentHash).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Errorf("content-change withdrawal audit count %d, want 1", audits)
	}
}

func TestEditBackDoesNotReviveAcceptance(t *testing.T) {
	s := newBank(t)
	p := acceptanceProblem(t, s)
	ctx := context.Background()
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO users (id, email, role, created_at) VALUES (1, 'editor@college.edu', 'admin', 1)`); err != nil {
		t.Fatal(err)
	}
	editCtx := auth.WithActor(ctx, auth.Actor{ID: 1, Email: "editor@college.edu", Role: "admin"})
	acceptedHash := p.ContentHash
	if ids, refusals, err := s.Accept(ctx, []int64{p.ID}, acceptReason(), 0); err != nil || len(ids) != 1 || len(refusals) != 0 {
		t.Fatalf("accept ids %v, refusals %v, err %v", ids, refusals, err)
	}

	changed := editOf(p)
	if len(changed.Subtasks) < 2 {
		t.Fatalf("expected at least two subtasks, got %d", len(changed.Subtasks))
	}
	changed.Subtasks[0].Tests = "3"
	changed.Subtasks[1].Tests = "4-6"
	updated, err := s.Update(editCtx, p.ID, changed)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ContentHash == acceptedHash {
		t.Fatal("changing the test assignment did not change the content hash")
	}
	var live int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM problem_acceptances WHERE problem_id=? AND withdrawn_at IS NULL`, p.ID).Scan(&live); err != nil {
		t.Fatal(err)
	}
	if live != 0 {
		t.Errorf("live acceptances after content change %d, want 0", live)
	}

	restoredEdit := editOf(updated)
	restoredEdit.Subtasks[0].Tests = p.Subtasks[0].Tests
	restoredEdit.Subtasks[1].Tests = p.Subtasks[1].Tests
	restored, err := s.Update(editCtx, p.ID, restoredEdit)
	if err != nil {
		t.Fatal(err)
	}
	if restored.ContentHash != acceptedHash {
		t.Fatalf("restored hash %q, want accepted hash %q", restored.ContentHash, acceptedHash)
	}
	accepted, err := Accepted(ctx, s.DB, p.ID, acceptedHash)
	if err != nil || accepted {
		t.Errorf("accepted after restoring old content = %v, err %v", accepted, err)
	}
	if err := s.Withdraw(ctx, p.ID, "No longer approved", 0); !errors.Is(err, ErrNotAccepted) {
		t.Errorf("withdraw after content change: got %v, want ErrNotAccepted", err)
	}

	var oldHash string
	var withdrawnBy sql.NullInt64
	var withdrawReason string
	if err := s.DB.QueryRowContext(ctx, `SELECT content_hash, withdrawn_by, withdraw_reason FROM problem_acceptances
		WHERE problem_id=? AND withdrawn_at IS NOT NULL`, p.ID).Scan(&oldHash, &withdrawnBy, &withdrawReason); err != nil {
		t.Fatal(err)
	}
	if oldHash != acceptedHash || !withdrawnBy.Valid || withdrawnBy.Int64 != 1 || withdrawReason != "content changed" {
		t.Errorf("withdrawn acceptance hash=%q by=%+v reason=%q", oldHash, withdrawnBy, withdrawReason)
	}
	var audits int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM site_audit WHERE action='problem_acceptance_withdrawn'
		AND json_extract(details, '$.problem_id')=? AND json_extract(details, '$.content_hash')=?
		AND json_extract(details, '$.reason')='content changed'`, p.ID, acceptedHash).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Errorf("content-change withdrawal audit count %d, want 1", audits)
	}
}

func TestAcceptKeepsTagAndSolutionFlag(t *testing.T) {
	s := newBank(t)
	p := acceptanceProblem(t, s)
	ctx := context.Background()
	if _, _, err := s.Accept(ctx, []int64{p.ID}, acceptReason(), 0); err != nil {
		t.Fatal(err)
	}
	var tags string
	var person bool
	if err := s.DB.QueryRow(`SELECT tags, solution_by_person FROM problems WHERE id=?`, p.ID).Scan(&tags, &person); err != nil {
		t.Fatal(err)
	}
	var got []string
	if json.Unmarshal([]byte(tags), &got) != nil || len(got) != 1 || !isAIDraftTag(got[0]) || person {
		t.Fatalf("tags %v, solution_by_person %v", got, person)
	}
}

func TestAcceptWritesSiteAuditPerProblem(t *testing.T) {
	s := newBank(t)
	ctx := context.Background()
	ids := make([]int64, 0, 3)
	for i := 0; i < 3; i++ {
		ids = append(ids, acceptanceProblem(t, s).ID)
	}
	accepted, refusals, err := s.Accept(ctx, ids, acceptReason(), 0)
	if err != nil || len(accepted) != 3 || len(refusals) != 0 {
		t.Fatalf("accept %v %v %v", accepted, refusals, err)
	}
	var count int
	if err := s.DB.QueryRow(`SELECT count(*) FROM site_audit WHERE action='problem_accepted'`).Scan(&count); err != nil || count != 3 {
		t.Fatalf("audit count %d: %v", count, err)
	}
}

func TestWithdrawThenNotAccepted(t *testing.T) {
	s := newBank(t)
	p := acceptanceProblem(t, s)
	ctx := context.Background()
	if _, _, err := s.Accept(ctx, []int64{p.ID}, acceptReason(), 0); err != nil {
		t.Fatal(err)
	}
	view, err := s.Acceptance(ctx, p.ID)
	if err != nil || view == nil || !view.Live || view.Reason != acceptReason() || view.ContentHash != p.ContentHash {
		t.Fatalf("acceptance view %+v, err %v", view, err)
	}
	if err := s.Withdraw(ctx, p.ID, "No longer approved", 0); err != nil {
		t.Fatal(err)
	}
	view, err = s.Acceptance(ctx, p.ID)
	if err != nil || view.Live {
		t.Fatalf("acceptance remained live: %+v, err %v", view, err)
	}
	if ok, err := Accepted(context.Background(), s.DB, p.ID, p.ContentHash); err != nil || ok {
		t.Fatalf("accepted after withdrawal: %v %v", ok, err)
	}
	if err := s.Withdraw(ctx, p.ID, "No longer approved", 0); !errors.Is(err, ErrNotAccepted) {
		t.Fatalf("second withdrawal: %v", err)
	}
}

func TestAcceptTwiceSameHashRefused(t *testing.T) {
	s := newBank(t)
	p := acceptanceProblem(t, s)
	ctx := context.Background()
	if _, _, err := s.Accept(ctx, []int64{p.ID}, acceptReason(), 0); err != nil {
		t.Fatal(err)
	}
	_, refusals, err := s.Accept(ctx, []int64{p.ID}, acceptReason(), 0)
	if err != nil || len(refusals) != 1 || refusals[0].Code != "already_accepted" {
		t.Fatalf("refusals %+v, err %v", refusals, err)
	}
}
