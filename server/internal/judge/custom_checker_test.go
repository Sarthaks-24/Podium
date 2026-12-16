package judge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRunCheckerWrapsBoxInitFailure(t *testing.T) {
	iso, _ := newFakeIsolate(t, "fail")
	r := &Runner{Iso: iso}
	dir := t.TempDir()
	in := filepath.Join(dir, "in")
	os.WriteFile(in, nil, 0o644)
	_, err := r.RunChecker(context.Background(), 11, Program{Lang: CheckerLanguage(), Dir: dir}, in, in, in)
	if !errors.Is(err, ErrBoxInit) {
		t.Fatalf("RunChecker Init error = %v, want ErrBoxInit", err)
	}
}

func TestRunCheckerFailedCleanupMarksBoxBroken(t *testing.T) {
	iso, _ := newFakeIsolate(t, "cleanupfail")
	r := &Runner{Iso: iso}
	dir := t.TempDir()
	in := filepath.Join(dir, "in")
	os.WriteFile(in, nil, 0o644)
	_, _ = r.RunChecker(context.Background(), 11, Program{Lang: CheckerLanguage(), Dir: dir}, in, in, in)
	if !r.BoxBroken(11) {
		t.Fatal("box 11 is not marked broken after RunChecker cleanup failed")
	}
}
