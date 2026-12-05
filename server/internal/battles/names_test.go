package battles

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCleanName(t *testing.T) {
	cases := []struct {
		in, want string
		err      error
	}{
		{"  Asha   Rao ", "Asha Rao", nil},
		{"abc", "abc", nil},
		{"ab", "", ErrNameInvalid},
		{"", "", ErrNameInvalid},
		{strings.Repeat("a", 20), strings.Repeat("a", 20), nil},
		{strings.Repeat("a", 21), "", ErrNameInvalid},
		{"a_b-c 9", "a_b-c 9", nil},
		{"Asha!", "", ErrNameInvalid},
		{"Åsa Rao", "", ErrNameInvalid},
		{"a\tb c", "a b c", nil},
	}
	for _, c := range cases {
		got, err := CleanName(c.in)
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("CleanName(%q) = %q, %v; want %q, %v", c.in, got, err, c.want, c.err)
		}
	}
}

func TestBlockedMatcher(t *testing.T) {
	list := map[string]bool{"badword": true, "rude": true}
	cases := []struct {
		name string
		want bool
	}{
		{"badword", true},
		{"BadWord", true},
		{"b@dw0rd", true},
		{"ba$dword", false},
		{"B4DWORD", false},
		{"my rude pal", true},
		{"my_rude-pal", true},
		{"rudeness", false},
		{"prude", false},
		{"ru3d3", false},
		{"rud3", true},
		{"fine name", false},
	}
	for _, c := range cases {
		if got := containsBlocked(list, c.name); got != c.want {
			t.Errorf("containsBlocked(%q) = %v, want %v", c.name, got, c.want)
		}
	}
	// The shipped list: whole words only, with the digit mapping.
	for name, want := range map[string]bool{"Sh1t happens": true, "big-b1tch": true, "Hancock": false, "Asha": false, "Fast Fox": false} {
		if got := containsBlocked(blockedWords, name); got != want {
			t.Errorf("shipped list on %q = %v, want %v", name, got, want)
		}
	}
}

func TestDefaultBase(t *testing.T) {
	cases := []struct{ real, want string }{
		{"Asha Rao", "Asha"},
		{"  Ben   Lee", "Ben"},
		{"Jo Kim", "Player"},
		{"Zoë Park", "Player"},
		{"Zoëy Park", "Zoy"},
		{"Zoë", "Player"},
		{"O'Neil Kane", "ONeil"},
		{"", "Player"},
		{"Alexandrina-Victoria-Isabella Q", "Alexandrina-Victoria"},
	}
	for _, c := range cases {
		if got := defaultBase(c.real); got != c.want {
			t.Errorf("defaultBase(%q) = %q, want %q", c.real, got, c.want)
		}
	}
	if got := withNumber("Alexandrina-Victoria", 12); len(got) != 20 || !strings.HasSuffix(got, "12") {
		t.Errorf("withNumber = %q", got)
	}
}

func (r *rig) user(t *testing.T, id int64, email, name, role string) {
	t.Helper()
	if _, err := r.svc.DB.Exec(`INSERT INTO users (id, email, name, role, created_at) VALUES (?, ?, ?, ?, 0)`, id, email, name, role); err != nil {
		t.Fatal(err)
	}
}

func TestLazyDefaultNames(t *testing.T) {
	ctx := context.Background()
	r := newRig(t) // user 1 is Asha
	r.user(t, 2, "b@college.edu", "Asha Menon", "student")
	r.user(t, 3, "c@college.edu", "Asha Nair", "student")
	r.user(t, 4, "d@college.edu", "Jo Kim", "student")
	for _, c := range []struct {
		id   int64
		want string
	}{{1, "Asha"}, {2, "Asha2"}, {3, "Asha3"}, {4, "Player"}} {
		id, want := c.id, c.want
		got, err := r.svc.Name(ctx, id)
		if err != nil || got != want {
			t.Errorf("Name(%d) = %q, %v; want %q", id, got, err, want)
		}
	}
	again, _ := r.svc.Name(ctx, 2)
	if again != "Asha2" {
		t.Errorf("second read changed the name: %q", again)
	}
	if _, err := r.svc.Name(ctx, 99); err == nil {
		t.Error("an unknown user has no name")
	}
}

func TestDefaultNameClashKeepsTwentyCharacters(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	long := strings.Repeat("a", 25)
	r.user(t, 2, "b@college.edu", long+" One", "student")
	r.user(t, 3, "c@college.edu", long+" Two", "student")
	a, _ := r.svc.Name(ctx, 2)
	b, _ := r.svc.Name(ctx, 3)
	if a != strings.Repeat("a", 20) || b != strings.Repeat("a", 19)+"2" {
		t.Errorf("got %q and %q", a, b)
	}
}

func TestSetName(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	r.user(t, 2, "b@college.edu", "Ben Lee", "student")
	r.user(t, 3, "o@college.edu", "Olga Staff", "organiser")
	if got, err := r.svc.SetName(ctx, 1, "  Fast   Fox "); err != nil || got != "Fast Fox" {
		t.Fatalf("set: %q %v", got, err)
	}
	cases := []struct {
		who  int64
		name string
		err  error
	}{
		{2, "fast fox", ErrNameTaken},
		{2, "FAST  FOX", ErrNameTaken},
		{1, "FAST FOX", nil},
		{2, "ab", ErrNameInvalid},
		{2, "Ben*Lee", ErrNameInvalid},
		{1, "ben lee", ErrNameNotAllowed},
		{1, "Olga  staff", ErrNameNotAllowed},
		{2, "Ben Lee", nil},
		{2, "Asha K", nil},
		{2, "Asha", ErrNameNotAllowed},
	}
	for _, c := range cases {
		if _, err := r.svc.SetName(ctx, c.who, c.name); !errors.Is(err, c.err) {
			t.Errorf("SetName(%d, %q) err = %v, want %v", c.who, c.name, err, c.err)
		}
	}
	withBlocked(t, "badword")
	if _, err := r.svc.SetName(ctx, 2, "B4dw0rd"); err != nil {
		t.Errorf("4 is not mapped: %v", err)
	}
	if _, err := r.svc.SetName(ctx, 2, "badw0rd x"); !errors.Is(err, ErrNameNotAllowed) {
		t.Errorf("blocked word: %v", err)
	}
}

func TestResetName(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	if _, err := r.svc.SetName(ctx, 1, "Fast Fox"); err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.ResetName(ctx, 1)
	if err != nil || got != "Asha" {
		t.Errorf("reset = %q, %v", got, err)
	}
	if _, err := r.svc.ResetName(ctx, 99); !errors.Is(err, ErrNoStudent) {
		t.Errorf("unknown user: %v", err)
	}
}

func TestSetNamePassesDBErrorThrough(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	if err := r.svc.DB.Close(); err != nil {
		t.Fatal(err)
	}
	_, err := r.svc.SetName(ctx, 1, "Fast Fox")
	if err == nil {
		t.Fatal("expected error on closed DB")
	}
	if errors.Is(err, ErrNoStudent) {
		t.Fatalf("closed DB error was masked as ErrNoStudent: %v", err)
	}
}

// withBlocked swaps the shipped (empty) list for a test list.
func withBlocked(t *testing.T, words ...string) {
	t.Helper()
	old := blockedWords
	blockedWords = map[string]bool{}
	for _, w := range words {
		blockedWords[w] = true
	}
	t.Cleanup(func() { blockedWords = old })
}
