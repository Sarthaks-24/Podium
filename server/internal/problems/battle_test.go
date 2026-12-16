package problems

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

// Setting the battle flag changes the two columns and nothing else: not the
// content hash, not the revisions, not the validation, not the update time.
func TestSetBattleChangesOnlyTheFlagAndTopics(t *testing.T) {
	s := newBank(t)
	ctx := context.Background()
	p := importExample(t, s, "a-plus-b")
	if p.BattleAllowed || len(p.BattleTopics) != 0 {
		t.Fatalf("new problem: allowed %v topics %v, want off and none", p.BattleAllowed, p.BattleTopics)
	}
	if _, err := s.DB.Exec("UPDATE problems SET validated_hash = content_hash, validated_at = 5 WHERE id = ?", p.ID); err != nil {
		t.Fatal(err)
	}
	before, err := s.Get(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	revs := revisionCount(t, s, p.ID)

	if err := s.SetBattle(ctx, p.ID, true, []string{"arrays", "math"}); err != nil {
		t.Fatal(err)
	}
	after, err := s.Get(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !after.BattleAllowed || !reflect.DeepEqual(after.BattleTopics, []string{"arrays", "math"}) {
		t.Errorf("after: allowed %v topics %v", after.BattleAllowed, after.BattleTopics)
	}
	if after.ContentHash != before.ContentHash || after.ValidatedHash != before.ValidatedHash || !after.Validated() {
		t.Errorf("content hash or validation changed: %q/%q -> %q/%q", before.ContentHash, before.ValidatedHash, after.ContentHash, after.ValidatedHash)
	}
	if !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Errorf("updated_at moved: %v -> %v", before.UpdatedAt, after.UpdatedAt)
	}
	if got := revisionCount(t, s, p.ID); got != revs {
		t.Errorf("revisions %d -> %d", revs, got)
	}

	// Turning it off keeps the topics so switching back on is one click.
	if err := s.SetBattle(ctx, p.ID, false, []string{"arrays", "math"}); err != nil {
		t.Fatal(err)
	}
	off, _ := s.Get(ctx, p.ID)
	if off.BattleAllowed || len(off.BattleTopics) != 2 {
		t.Errorf("off: allowed %v topics %v", off.BattleAllowed, off.BattleTopics)
	}
}

func TestSetBattleRefusals(t *testing.T) {
	s := newBank(t)
	ctx := context.Background()
	p := importExample(t, s, "a-plus-b")
	if err := s.SetBattle(ctx, 9999, true, []string{"arrays"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing problem: %v", err)
	}
	if _, err := s.DB.Exec("UPDATE problems SET deleted = 1 WHERE id = ?", p.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetBattle(ctx, p.ID, true, []string{"arrays"}); !errors.Is(err, ErrDeleted) {
		t.Errorf("deleted problem: %v", err)
	}
}

func TestSetBattleRequiresAcceptanceForOriginAI(t *testing.T) {
	s := newBank(t)
	ctx := context.Background()
	p := importExample(t, s, "a-plus-b")
	if _, err := s.DB.Exec(`UPDATE problems SET origin = 'ai', tags = '["ai draft"]', solution_by_person = 0 WHERE id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}
	// A one-line organiser edit drops the ai draft tag and sets solution_by_person = 1,
	// but battles still require an admin's acceptance of the current hash (J8, PA-1).
	cur, err := s.Get(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	e := editOf(cur)
	e.Reference.Source += "\n// x\n"
	if _, err := s.Update(ctx, p.ID, e); err != nil {
		t.Fatal(err)
	}
	if err := s.SetBattle(ctx, p.ID, true, []string{"arrays"}); !errors.Is(err, ErrAIDraftNotAccepted) {
		t.Fatalf("SetBattle after one-line edit = %v, want ErrAIDraftNotAccepted", err)
	}
	// Mark the edited content hash validated and accept it as an admin; SetBattle now passes.
	if _, err := s.DB.Exec(`UPDATE problems SET validated_hash = content_hash, validated_at = 5 WHERE id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}
	accepted, refused, err := s.Accept(ctx, []int64{p.ID}, "Checked reference and tests by hand.", 0)
	if err != nil || len(accepted) != 1 || len(refused) != 0 {
		t.Fatalf("Accept after edit: accepted=%v refused=%v err=%v", accepted, refused, err)
	}
	if err := s.SetBattle(ctx, p.ID, true, []string{"arrays"}); err != nil {
		t.Fatalf("SetBattle after admin acceptance: %v", err)
	}
}

func TestBankListCarriesTheBattleFields(t *testing.T) {
	s := newBank(t)
	ctx := context.Background()
	p := importExample(t, s, "a-plus-b")
	if err := s.SetBattle(ctx, p.ID, true, []string{"math"}); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx, false)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %d", err, len(list))
	}
	if !list[0].BattleAllowed || !reflect.DeepEqual(list[0].BattleTopics, []string{"math"}) {
		t.Errorf("list entry: %+v", list[0])
	}
}
