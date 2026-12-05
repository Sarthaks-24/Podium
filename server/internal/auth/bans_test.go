package auth_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
)

const banReason = "Shared code during the contest"

type banFixture struct {
	*testing.T
	s *auth.Service
	c *clock
}

func newBanFixture(t *testing.T) *banFixture {
	s, c := newService(t, "stu@college.edu", "stu2@college.edu")
	ctx := asOwner(context.Background())
	for _, r := range []auth.Role{auth.Organiser, auth.Admin} {
		if _, err := s.GrantRole(ctx, roleEmails[r], r); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.DB.Exec(`INSERT INTO contests (id, slug, title, starts_at, ends_at, created_at, updated_at) VALUES (5, 'c5', 'Five', 0, 1000, 0, 0), (6, 'c6', 'Six', 0, 1000, 0, 0)`); err != nil {
		t.Fatal(err)
	}
	return &banFixture{t, s, c}
}

func (f *banFixture) actor(email string) auth.Actor {
	f.Helper()
	var a auth.Actor
	if err := f.s.DB.QueryRow("SELECT id, email, role FROM users WHERE email = ?", email).Scan(&a.ID, &a.Email, &a.Role); err != nil {
		f.Fatal(err)
	}
	return a
}

func (f *banFixture) ban(scope string, contest int64, until *int64) *auth.Ban {
	f.Helper()
	b, err := f.s.Ban(context.Background(), auth.BanInput{Email: "stu@college.edu", Scope: scope, ContestID: contest, Until: until, Reason: banReason}, f.actor(ownerEmail))
	if err != nil {
		f.Fatalf("ban %s: %v", scope, err)
	}
	return b
}

func (f *banFixture) active(scope string, contest int64) bool {
	f.Helper()
	b, err := auth.ActiveBan(context.Background(), f.s.DB, f.actor("stu@college.edu").ID, scope, contest, f.c.now())
	if err != nil {
		f.Fatal(err)
	}
	return b != nil
}

func TestBanScopeMatrix(t *testing.T) {
	// Each question is one column of the plan's matrix.
	questions := []struct {
		name, scope string
		contest     int64
	}{{"sign in", "site", 0}, {"any contest", "contests", 0}, {"contest 5", "contest", 5}, {"contest 6", "contest", 6}, {"battles", "battles", 0}}
	cases := []struct {
		ban     string
		contest int64
		refused [5]bool
	}{
		{"site", 0, [5]bool{true, true, true, true, true}},
		{"contests", 0, [5]bool{false, true, true, true, false}},
		{"contest", 5, [5]bool{false, false, true, false, false}},
		{"battles", 0, [5]bool{false, false, false, false, true}},
	}
	for _, c := range cases {
		t.Run(c.ban, func(t *testing.T) {
			f := newBanFixture(t)
			for _, q := range questions {
				if f.active(q.scope, q.contest) {
					t.Fatalf("%s refused before any ban", q.name)
				}
			}
			f.ban(c.ban, c.contest, nil)
			for i, q := range questions {
				if got := f.active(q.scope, q.contest); got != c.refused[i] {
					t.Errorf("%s ban, %s: refused %v, want %v", c.ban, q.name, got, c.refused[i])
				}
			}
		})
	}
}

func TestExpiredBanAllows(t *testing.T) {
	f := newBanFixture(t)
	until := f.c.now().Add(time.Hour).UnixMilli()
	f.ban("battles", 0, &until)
	if !f.active("battles", 0) {
		t.Fatal("ban not live before its end")
	}
	f.c.t = f.c.t.Add(time.Hour)
	if f.active("battles", 0) {
		t.Error("ban still live at its end")
	}
}

func TestLiftedBanAllows(t *testing.T) {
	f := newBanFixture(t)
	b := f.ban("site", 0, nil)
	by := f.actor(ownerEmail)
	if err := f.s.Lift(context.Background(), b.ID, "Apologised and agreed to the rules", by); err != nil {
		t.Fatal(err)
	}
	if f.active("site", 0) {
		t.Error("lifted ban still live")
	}
	if err := f.s.Lift(context.Background(), b.ID, "Apologised and agreed to the rules", by); err == nil {
		t.Error("a ban was lifted twice")
	}
	// The same scope can be banned again once lifted.
	f.ban("site", 0, nil)
	if !f.active("site", 0) {
		t.Error("new ban after a lift is not live")
	}
	var n int
	f.s.DB.QueryRow("SELECT count(*) FROM site_audit WHERE action IN ('ban_made', 'ban_lifted')").Scan(&n)
	if n != 3 {
		t.Errorf("%d ban audit rows, want 3", n)
	}
	for action, want := range map[string]string{
		auth.AuditBanMade:   banReason,
		auth.AuditBanLifted: "Apologised and agreed to the rules",
	} {
		var raw string
		if err := f.s.DB.QueryRow("SELECT details FROM site_audit WHERE action = ? ORDER BY id LIMIT 1", action).Scan(&raw); err != nil {
			t.Fatalf("%s audit row: %v", action, err)
		}
		var d map[string]any
		if err := json.Unmarshal([]byte(raw), &d); err != nil {
			t.Fatalf("%s details json: %v", action, err)
		}
		if d["reason"] != want {
			t.Errorf("%s audit reason = %v, want %q", action, d["reason"], want)
		}
	}
}

func TestOnlyOwnerBansStaff(t *testing.T) {
	f := newBanFixture(t)
	in := func(email string) auth.BanInput {
		return auth.BanInput{Email: email, Scope: "battles", Reason: banReason}
	}
	ctx := context.Background()
	if _, err := f.s.Ban(ctx, in(roleEmails[auth.Organiser]), f.actor(roleEmails[auth.Admin])); err == nil {
		t.Error("an admin banned an organiser")
	}
	if _, err := f.s.Ban(ctx, in(roleEmails[auth.Admin]), f.actor(roleEmails[auth.Admin])); err == nil {
		t.Error("an admin banned an admin")
	}
	if _, err := f.s.Ban(ctx, in("stu@college.edu"), f.actor(roleEmails[auth.Admin])); err != nil {
		t.Errorf("an admin could not ban a student: %v", err)
	}
	if _, err := f.s.Ban(ctx, in(roleEmails[auth.Organiser]), f.actor(ownerEmail)); err != nil {
		t.Errorf("the owner could not ban an organiser: %v", err)
	}
	// An organiser bans only from a contest.
	org := f.actor(roleEmails[auth.Organiser])
	if _, err := f.s.Ban(ctx, in("stu2@college.edu"), org); err == nil {
		t.Error("an organiser made a battles ban")
	}
	if _, err := f.s.Ban(ctx, auth.BanInput{Email: "stu2@college.edu", Scope: "contest", ContestID: 5, Reason: banReason}, org); err != nil {
		t.Errorf("an organiser could not ban from a contest: %v", err)
	}
	// A student bans nobody.
	if _, err := f.s.Ban(ctx, auth.BanInput{Email: "stu2@college.edu", Scope: "contest", ContestID: 6, Reason: banReason}, f.actor("stu@college.edu")); err == nil {
		t.Error("a student banned someone")
	}
}

func TestNoSelfOrOwnerBan(t *testing.T) {
	f := newBanFixture(t)
	ctx := context.Background()
	in := func(email string) auth.BanInput {
		return auth.BanInput{Email: email, Scope: "site", Reason: banReason}
	}
	if _, err := f.s.Ban(ctx, in(ownerEmail), f.actor(ownerEmail)); err == nil {
		t.Error("the owner banned themselves")
	}
	if _, err := f.s.Ban(ctx, in(ownerEmail), f.actor(roleEmails[auth.Admin])); err == nil {
		t.Error("an admin banned the owner")
	}
	if _, err := f.s.Ban(ctx, in(roleEmails[auth.Admin]), f.actor(roleEmails[auth.Admin])); err == nil {
		t.Error("an admin banned themselves")
	}
	var n int
	f.s.DB.QueryRow("SELECT count(*) FROM bans").Scan(&n)
	if n != 0 {
		t.Errorf("%d bans written by refused requests", n)
	}
}

func TestDuplicateBanRefused(t *testing.T) {
	f := newBanFixture(t)
	f.ban("contests", 0, nil)
	_, err := f.s.Ban(context.Background(), auth.BanInput{Email: "stu@college.edu", Scope: "contests", Reason: banReason}, f.actor(ownerEmail))
	var ce *auth.ChangeError
	if !errors.As(err, &ce) || ce.Kind != "already_banned" {
		t.Fatalf("second contests ban: %v, want already_banned", err)
	}
	// Another scope, another contest and another person are separate bans.
	f.ban("battles", 0, nil)
	f.ban("contest", 5, nil)
	f.ban("contest", 6, nil)
	if _, err := f.s.Ban(context.Background(), auth.BanInput{Email: "stu2@college.edu", Scope: "contests", Reason: banReason}, f.actor(ownerEmail)); err != nil {
		t.Errorf("another person: %v", err)
	}
	// Lifting one never touches another.
	var id int64
	f.s.DB.QueryRow("SELECT id FROM bans WHERE scope = 'battles'").Scan(&id)
	if err := f.s.Lift(context.Background(), id, "Reviewed and cleared", f.actor(ownerEmail)); err != nil {
		t.Fatal(err)
	}
	if !f.active("contests", 0) || !f.active("contest", 5) {
		t.Error("lifting the battles ban touched another ban")
	}
	// A ban that ran out does not block a new one.
	until := f.c.now().Add(time.Minute).UnixMilli()
	f.ban("site", 0, &until)
	f.c.t = f.c.t.Add(time.Hour)
	f.ban("site", 0, nil)
}

func TestBanNeedsAccount(t *testing.T) {
	f := newBanFixture(t)
	ctx := context.Background()
	_, err := f.s.Ban(ctx, auth.BanInput{Email: "nobody@college.edu", Scope: "site", Reason: banReason}, f.actor(ownerEmail))
	var ce *auth.ChangeError
	if !errors.As(err, &ce) || ce.Kind != "no_account" {
		t.Fatalf("ban without an account: %v, want no_account", err)
	}
	for name, in := range map[string]auth.BanInput{
		"short reason":        {Email: "stu@college.edu", Scope: "site", Reason: "too short"},
		"bad scope":           {Email: "stu@college.edu", Scope: "everything", Reason: banReason},
		"contest without id":  {Email: "stu@college.edu", Scope: "contest", Reason: banReason},
		"id on another scope": {Email: "stu@college.edu", Scope: "site", ContestID: 5, Reason: banReason},
	} {
		if _, err := f.s.Ban(ctx, in, f.actor(ownerEmail)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	past := f.c.now().Add(-time.Hour).UnixMilli()
	if _, err := f.s.Ban(ctx, auth.BanInput{Email: "stu@college.edu", Scope: "site", Until: &past, Reason: banReason}, f.actor(ownerEmail)); err == nil {
		t.Error("an end date in the past was accepted")
	}
}

// A database failure is an error, never "not banned", so callers refuse.
func TestBanCheckFailsClosed(t *testing.T) {
	f := newBanFixture(t)
	f.s.DB.Close()
	if b, err := auth.ActiveBan(context.Background(), f.s.DB, 2, "site", 0, f.c.now()); err == nil || b != nil {
		t.Errorf("closed database: ban %v, err %v", b, err)
	}
}

func signedIn(t *testing.T, f *banFixture) string {
	t.Helper()
	_, token, _, err := f.s.SignIn(context.Background(), id("stu@college.edu"), "", "")
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestSiteBanRefusesSignInAndEndsSessions(t *testing.T) {
	f := newBanFixture(t)
	ctx := context.Background()
	token := signedIn(t, f)
	f.ban("site", 0, nil)
	if _, _, err := f.s.Authenticate(ctx, token); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("session after a site ban: %v", err)
	}
	if _, _, _, err := f.s.SignIn(ctx, id("stu@college.edu"), "", ""); !errors.Is(err, auth.ErrDisabled) {
		t.Errorf("sign in under a site ban: %v", err)
	}
	// Only the site scope refuses sign-in.
	f2 := newBanFixture(t)
	f2.ban("contests", 0, nil)
	if _, _, _, err := f2.s.SignIn(ctx, id("stu@college.edu"), "", ""); err != nil {
		t.Errorf("sign in under a contests ban: %v", err)
	}
}

// A ban row that appears without Ban ending the sessions (another writer,
// a restore) still stops the session on its next check.
func TestSiteBanStopsStream(t *testing.T) {
	f := newBanFixture(t)
	ctx := context.Background()
	token := signedIn(t, f)
	if _, err := f.s.CheckSession(ctx, token); err != nil {
		t.Fatal(err)
	}
	uid := f.actor("stu@college.edu").ID
	if _, err := f.s.DB.Exec(`INSERT INTO bans (user_id, scope, reason, at) VALUES (?, 'site', ?, 0)`, uid, banReason); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.CheckSession(ctx, token); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("CheckSession under a site ban: %v", err)
	}
	var n int
	f.s.DB.QueryRow("SELECT count(*) FROM sessions WHERE user_id = ?", uid).Scan(&n)
	if n != 0 {
		t.Errorf("%d sessions left", n)
	}
}

// Several live bans: the widest scope is the one a student sees, and equal
// scopes show the latest end, a ban with no end counting as the latest.
func TestActiveBanShowsWidestThenLatest(t *testing.T) {
	f := newBanFixture(t)
	id := f.actor("stu@college.edu").ID
	soon := f.c.now().Add(time.Hour).UnixMilli()
	later := f.c.now().Add(48 * time.Hour).UnixMilli()
	add := func(scope string, contest any, until any) {
		t.Helper()
		if _, err := f.s.DB.Exec(`INSERT INTO bans (user_id, scope, contest_id, reason, at, until) VALUES (?, ?, ?, 'a long enough reason', 0, ?)`, id, scope, contest, until); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(scope string, contest int64) *auth.Ban {
		t.Helper()
		b, err := auth.ActiveBan(context.Background(), f.s.DB, id, scope, contest, f.c.now())
		if err != nil || b == nil {
			t.Fatalf("%s: %v %v", scope, b, err)
		}
		return b
	}
	add("battles", nil, soon)
	add("contest", 5, soon)
	add("contests", nil, soon)
	if b := ask("contest", 5); b.Scope != "contests" {
		t.Errorf("contests beats contest: %s", b.Scope)
	}
	add("contests", nil, later)
	if b := ask("contest", 5); b.Scope != "contests" || b.Until == nil || *b.Until != later {
		t.Errorf("equal scopes, latest end: %+v", b)
	}
	add("contests", nil, nil)
	if b := ask("contest", 5); b.Until != nil {
		t.Errorf("no end is the latest: %+v", b)
	}
	add("site", nil, soon)
	if b := ask("battles", 0); b.Scope != "site" {
		t.Errorf("site beats battles: %s", b.Scope)
	}
}

// A site ban refuses sign-in with an error that carries the end and still
// counts as a refused account.
func TestBannedErrorCarriesTheEnd(t *testing.T) {
	until := int64(5)
	err := error(&auth.BannedError{Until: &until})
	if !errors.Is(err, auth.ErrDisabled) {
		t.Error("a site ban is not a disabled account")
	}
	var be *auth.BannedError
	if !errors.As(err, &be) || be.Until == nil || *be.Until != 5 {
		t.Errorf("end lost: %+v", be)
	}
}

func TestBanHookErrorRollsBack(t *testing.T) {
	f := newBanFixture(t)
	afterCalled := false
	hookErr := errors.New("hook failed")
	f.s.OnBanned = func(_ context.Context, _ *sql.Tx, _ int64, _ string) (func(), error) {
		return func() { afterCalled = true }, hookErr
	}
	_, err := f.s.Ban(context.Background(), auth.BanInput{
		Email:  "stu@college.edu",
		Scope:  auth.BanBattles,
		Reason: "Testing rollback on hook error",
	}, f.actor(ownerEmail))
	if !errors.Is(err, hookErr) {
		t.Fatalf("Ban error = %v, want %v", err, hookErr)
	}
	if afterCalled {
		t.Error("after callback ran despite hook error")
	}
	if f.active(auth.BanBattles, 0) {
		t.Error("ban row persisted after hook error")
	}
}

func TestBlockedAmongMatchesActiveBan(t *testing.T) {
	f := newBanFixture(t)
	ctx := context.Background()
	owner := f.actor(ownerEmail)
	u1 := f.actor("stu@college.edu").ID
	u2 := f.actor("stu2@college.edu").ID
	u3 := f.actor(roleEmails[auth.Organiser]).ID

	// Site ban on u1, battles ban on u2, expired battles ban on u3.
	if _, err := f.s.Ban(ctx, auth.BanInput{Email: "stu@college.edu", Scope: auth.BanSite, Reason: banReason}, owner); err != nil {
		t.Fatal(err)
	}
	b2, err := f.s.Ban(ctx, auth.BanInput{Email: "stu2@college.edu", Scope: auth.BanBattles, Reason: banReason}, owner)
	if err != nil {
		t.Fatal(err)
	}
	past := f.c.now().Add(-time.Minute).UnixMilli()
	if _, err := f.s.DB.Exec(`INSERT INTO bans (user_id, scope, reason, at, until) VALUES (?, 'battles', 'expired', 0, ?)`, u3, past); err != nil {
		t.Fatal(err)
	}

	check := func(label string) {
		t.Helper()
		got, err := auth.BlockedAmong(ctx, f.s.DB, []int64{u1, u2, u3}, f.c.now(), auth.BanSite, auth.BanBattles)
		if err != nil {
			t.Fatalf("%s: BlockedAmong: %v", label, err)
		}
		for _, id := range []int64{u1, u2, u3} {
			ab, err := auth.ActiveBan(ctx, f.s.DB, id, auth.BanBattles, 0, f.c.now())
			if err != nil {
				t.Fatalf("%s: ActiveBan(%d): %v", label, id, err)
			}
			if got[id] != (ab != nil) {
				t.Errorf("%s: user %d BlockedAmong=%v, ActiveBan!=nil=%v", label, id, got[id], ab != nil)
			}
		}
	}
	check("before lift")
	if err := f.s.Lift(ctx, b2.ID, "Lifting ban for test check", owner); err != nil {
		t.Fatal(err)
	}
	check("after lift")
}
