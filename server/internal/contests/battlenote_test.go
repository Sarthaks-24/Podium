package contests

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

type fakeNoter struct {
	note string
	err  error
	got  []int64
}

func (f *fakeNoter) BattleNote(_ context.Context, ids []int64) (string, error) {
	f.got = ids
	return f.note, f.err
}

func TestBattleNoteForAddedProblems(t *testing.T) {
	added := []AddedProblem{{ProblemID: 4, Label: "A"}, {ProblemID: 9, Label: "B"}}
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	cases := []struct {
		name  string
		noter *fakeNoter
		added []AddedProblem
		want  string
	}{
		{"running", &fakeNoter{note: "running"}, added, "running"},
		{"recent", &fakeNoter{note: "recent"}, added, "recent"},
		{"none", &fakeNoter{}, added, ""},
		{"nothing added is not asked", &fakeNoter{note: "running"}, nil, ""},
	}
	for _, tc := range cases {
		d := &Handlers{Log: log, Battles: tc.noter}
		if got := d.battleNote(context.Background(), tc.added); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	f := &fakeNoter{note: "recent"}
	(&Handlers{Log: log, Battles: f}).battleNote(context.Background(), added)
	if len(f.got) != 2 || f.got[0] != 4 || f.got[1] != 9 {
		t.Errorf("asked about %v, want [4 9]", f.got)
	}
	if got := (&Handlers{Log: log}).battleNote(context.Background(), added); got != "" {
		t.Errorf("no battles wired: got %q", got)
	}
}

func TestBattleNoteFailureLogsAndReturnsEmpty(t *testing.T) {
	var logs bytes.Buffer
	d := &Handlers{Log: slog.New(slog.NewTextHandler(&logs, nil)), Battles: &fakeNoter{note: "running", err: errors.New("db is down")}}
	if got := d.battleNote(context.Background(), []AddedProblem{{ProblemID: 1}}); got != "" {
		t.Errorf("got %q, want empty on failure", got)
	}
	if !strings.Contains(logs.String(), "db is down") {
		t.Errorf("the failure was not logged: %q", logs.String())
	}
}
