package httpapi

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func (s *site) contestAuditCount(contestID int64, action string) int {
	s.t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM contest_audit WHERE contest_id = ? AND action = ?`, contestID, action).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func banErrCode(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}

// Who may call each bans route, and the refusals the route table lists.
func TestBansRoutes(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	asha := userIDOf(t, r.student)

	// Role checks on every route.
	for i, c := range []*browser{r.out, r.student} {
		for _, rt := range []struct{ method, path string }{{"GET", "/api/admin/bans"}, {"POST", "/api/admin/bans"}, {"POST", "/api/admin/bans/1/lift"}} {
			want := []int{401, 403}[i]
			if code, out := c.do(rt.method, rt.path, map[string]any{}, s.srv.URL); code != want {
				t.Errorf("%s %s as caller %d: %d %v, want %d", rt.method, rt.path, i, code, out, want)
			}
		}
	}
	for name, c := range map[string]*browser{"organiser": r.organiser, "admin": r.admin, "owner": r.owner} {
		if code, out := c.do("GET", "/api/admin/bans", nil, ""); code != 200 {
			t.Errorf("list as %s: %d %v", name, code, out)
		}
	}

	problem := s.importProblem(r.owner, "ban-problem")
	start := time.Now().Add(-time.Hour).Truncate(time.Minute)
	own := s.createContest(r.owner, "ban-own", start, map[string]int64{"A": problem}, nil)
	other := s.createContest(r.owner, "ban-other", start, map[string]int64{"A": problem}, nil)
	if _, err := s.db.Exec("INSERT INTO contest_organisers (contest_id, user_id, added_by, added_at) VALUES (?, ?, ?, ?)", own, r.organiser.userID(), r.owner.userID(), s.clock.now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	reason := "Copied code in the round"

	// Refusals.
	cases := []struct {
		who  *browser
		body map[string]any
		code int
		err  string
	}{
		{r.organiser, map[string]any{"email": "asha@college.edu", "scope": "site", "reason": reason}, 403, "scope_not_allowed"},
		{r.organiser, map[string]any{"email": "asha@college.edu", "scope": "battles", "reason": reason}, 403, "scope_not_allowed"},
		{r.organiser, map[string]any{"email": "asha@college.edu", "scope": "contest", "contest_id": other, "reason": reason}, 403, "scope_not_allowed"},
		{r.organiser, map[string]any{"email": "asha@college.edu", "scope": "contest", "reason": reason}, 422, "contest_required"},
		{r.admin, map[string]any{"email": "asha@college.edu", "scope": "contest", "reason": reason}, 422, "contest_required"},
		{r.admin, map[string]any{"email": "nobody@college.edu", "scope": "site", "reason": reason}, 404, "no_account"},
		{r.admin, map[string]any{"email": "asha@college.edu", "scope": "site", "reason": "short"}, 400, "bad_request"},
	}
	for i, c := range cases {
		if code, out := c.who.do("POST", "/api/admin/bans", c.body, s.srv.URL); code != c.code || banErrCode(out) != c.err {
			t.Errorf("case %d: %d %v, want %d %s", i, code, out, c.code, c.err)
		}
	}

	// An admin bans from battles; a second ban of the same kind is refused.
	code, ban := r.admin.do("POST", "/api/admin/bans", map[string]any{"email": "asha@college.edu", "scope": "battles", "reason": reason}, s.srv.URL)
	if code != 201 || ban["scope"] != "battles" || int64(ban["user_id"].(float64)) != asha {
		t.Fatalf("admin ban: %d %v", code, ban)
	}
	if code, out := r.admin.do("POST", "/api/admin/bans", map[string]any{"email": "asha@college.edu", "scope": "battles", "reason": reason}, s.srv.URL); code != 409 || banErrCode(out) != "already_banned" {
		t.Errorf("duplicate: %d %v", code, out)
	}
	if n := s.auditCount("ban_made"); n != 1 {
		t.Errorf("ban_made rows: %d", n)
	}

	// An organiser bans in their own contest and the contest audit records it.
	code, cban := r.organiser.do("POST", "/api/admin/bans", map[string]any{"email": "asha@college.edu", "scope": "contest", "contest_id": own, "reason": reason}, s.srv.URL)
	if code != 201 {
		t.Fatalf("organiser ban: %d %v", code, cban)
	}
	if cban["name"] != "Asha" || cban["contest_title"] == "" || cban["by_email"] == "" || cban["active"] != true {
		t.Errorf("contest ban missing plan fields: %v", cban)
	}
	if n := s.contestAuditCount(own, "ban"); n != 1 {
		t.Errorf("contest audit ban rows: %d", n)
	}

	// Lists: the organiser sees only the contest ban; the admin sees both and the filter works.
	_, list := r.organiser.do("GET", "/api/admin/bans", nil, "")
	if bans := list["bans"].([]any); len(bans) != 1 || bans[0].(map[string]any)["scope"] != "contest" {
		t.Errorf("organiser list: %v", list)
	}
	_, list = r.admin.do("GET", "/api/admin/bans?active=1", nil, "")
	if len(list["bans"].([]any)) != 2 {
		t.Errorf("admin list: %v", list)
	}
	_, list = r.admin.do("GET", "/api/admin/bans?scope=battles", nil, "")
	if len(list["bans"].([]any)) != 1 {
		t.Errorf("scope filter: %v", list)
	}
	_, list = r.admin.do("GET", fmt.Sprintf("/api/admin/bans?contest_id=%d", other), nil, "")
	if len(list["bans"].([]any)) != 0 {
		t.Errorf("contest filter: %v", list)
	}

	// Lifting.
	bid := fmt.Sprintf("/api/admin/bans/%d/lift", int64(ban["id"].(float64)))
	cid := fmt.Sprintf("/api/admin/bans/%d/lift", int64(cban["id"].(float64)))
	if code, out := r.organiser.do("POST", bid, map[string]any{"reason": reason}, s.srv.URL); code != 403 || banErrCode(out) != "scope_not_allowed" {
		t.Errorf("organiser lifts a battles ban: %d %v", code, out)
	}
	if code, out := r.admin.do("POST", bid, map[string]any{"reason": "short"}, s.srv.URL); code != 400 {
		t.Errorf("short lift reason: %d %v", code, out)
	}
	if code, out := r.admin.do("POST", "/api/admin/bans/99999/lift", map[string]any{"reason": reason}, s.srv.URL); code != 404 {
		t.Errorf("unknown ban: %d %v", code, out)
	}
	if code, out := r.admin.do("POST", bid, map[string]any{"reason": reason}, s.srv.URL); code != 204 && code != 200 {
		t.Errorf("admin lift: %d %v", code, out)
	}
	if code, out := r.admin.do("POST", bid, map[string]any{"reason": reason}, s.srv.URL); code != 409 || banErrCode(out) != "not_active" {
		t.Errorf("lift twice: %d %v", code, out)
	}
	if code, out := r.organiser.do("POST", cid, map[string]any{"reason": reason}, s.srv.URL); code != 204 && code != 200 {
		t.Errorf("organiser lift: %d %v", code, out)
	}
	_, allList := r.admin.do("GET", "/api/admin/bans", nil, "")
	liftedOK := false
	for _, raw := range allList["bans"].([]any) {
		m := raw.(map[string]any)
		if int64(m["id"].(float64)) == int64(cban["id"].(float64)) {
			liftedOK = m["active"] == false && m["lifted_by_email"] != ""
		}
	}
	if !liftedOK {
		t.Errorf("lifted ban missing active=false or lifted_by_email: %v", allList)
	}
	if n := s.contestAuditCount(own, "ban_lifted"); n != 1 {
		t.Errorf("contest audit lift rows: %d", n)
	}
	// An organiser of another contest cannot lift a ban in this one.
	code, again := r.admin.do("POST", "/api/admin/bans", map[string]any{"email": "asha@college.edu", "scope": "contest", "contest_id": other, "reason": reason}, s.srv.URL)
	if code != 201 {
		t.Fatalf("admin contest ban: %d %v", code, again)
	}
	if code, out := r.organiser.do("POST", fmt.Sprintf("/api/admin/bans/%d/lift", int64(again["id"].(float64))), map[string]any{"reason": reason}, s.srv.URL); code != 403 || banErrCode(out) != "scope_not_allowed" {
		t.Errorf("organiser lifts another contest's ban: %d %v", code, out)
	}

	// A banned student is turned away from battles with the ban's message.
	if code, out := r.admin.do("POST", "/api/admin/bans", map[string]any{"email": "asha@college.edu", "scope": "site", "reason": reason}, s.srv.URL); code != 201 {
		t.Fatalf("site ban: %d %v", code, out)
	}
	if code, _ := r.student.do("GET", "/api/me", nil, ""); code != 401 {
		t.Errorf("a site-banned student keeps a session: %d", code)
	}
}

// A banned student is told the scope and the end of the ban on the contest
// and on the battles refusal, and never the reason.
func TestStudentSeesBanScopeAndEndNotReason(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	s.battlePool(r)
	s.battlesOn(true)
	problem := s.importProblem(r.owner, "ban-note-problem")
	start := time.Now().Add(-time.Hour).Truncate(time.Minute)
	cid := s.createContest(r.owner, "ban-note", start, map[string]int64{"A": problem}, nil)
	reason := "Secret reason for staff"
	until := s.clock.now().Add(24 * time.Hour).UnixMilli()
	for _, body := range []map[string]any{
		{"email": "asha@college.edu", "scope": "contest", "contest_id": cid, "reason": reason, "until": until},
		{"email": "asha@college.edu", "scope": "battles", "reason": reason},
	} {
		if code, out := r.admin.do("POST", "/api/admin/bans", body, s.srv.URL); code != 201 {
			t.Fatalf("ban: %d %v", code, out)
		}
	}
	code, out := r.student.do("GET", "/api/contests/ban-note", nil, "")
	if code != 200 {
		t.Fatalf("contest: %d %v", code, out)
	}
	ban, _ := out["ban"].(map[string]any)
	if ban["scope"] != "contest" || int64(ban["until"].(float64)) != until {
		t.Errorf("contest ban note: %v", out["ban"])
	}
	if strings.Contains(fmt.Sprint(out), reason) {
		t.Errorf("the reason reached the student: %v", out)
	}
	code, out = r.student.do("POST", "/api/battles/rooms", roomBody, s.srv.URL)
	e, _ := out["error"].(map[string]any)
	ban, _ = e["ban"].(map[string]any)
	if code != 403 || e["code"] != "battle_blocked" || ban["scope"] != "battles" || ban["until"] != nil {
		t.Errorf("battles refusal: %d %v", code, out)
	}
	if strings.Contains(fmt.Sprint(out), reason) {
		t.Errorf("the reason reached the student: %v", out)
	}
}

func TestContestBanBlocksStandingsAndContestFeeds(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	problem := s.importProblem(r.owner, "ban-feed-problem")
	start := time.Now().Add(-time.Hour).Truncate(time.Minute)
	cid := s.createContest(r.owner, "ban-feed", start, map[string]int64{"A": problem}, nil)

	// Post an announcement before banning so we verify it is hidden after ban.
	if code, out := r.owner.do("POST", fmt.Sprintf("/api/admin/contests/%d/announcements", cid),
		map[string]any{"body_md": "Secret exam update", "client_key": "k1"}, s.srv.URL); code != 201 {
		t.Fatalf("announce: %d %v", code, out)
	}
	if code, out := r.admin.do("POST", "/api/admin/bans", map[string]any{
		"email": "asha@college.edu", "scope": "contest", "contest_id": cid, "reason": "Caught copying solutions",
	}, s.srv.URL); code != 201 {
		t.Fatalf("ban: %d %v", code, out)
	}
	if code, out := r.student.do("GET", "/api/contests/ban-feed/standings", nil, ""); code != 403 || banErrCode(out) != "banned" {
		t.Errorf("banned standings: %d %v, want 403 banned", code, out)
	}
	if code, out := r.student.do("POST", "/api/contests/ban-feed/clarifications",
		map[string]any{"question": "Can I ask?", "client_key": "q1"}, s.srv.URL); code != 403 || banErrCode(out) != "banned" {
		t.Errorf("banned clarification: %d %v, want 403 banned", code, out)
	}
	code, out := r.student.do("GET", "/api/contests/ban-feed", nil, "")
	if code != 200 {
		t.Fatalf("banned detail: %d %v", code, out)
	}
	if strings.Contains(fmt.Sprint(out), "Secret exam update") {
		t.Errorf("banned student received announcement: %v", out)
	}
}

func TestLiftContestBanTrimsAuditReason(t *testing.T) {
	s := newSite(t)
	r := newBattleRoles(s)
	problem := s.importProblem(r.owner, "ban-trim-problem")
	start := time.Now().Add(-time.Hour).Truncate(time.Minute)
	cid := s.createContest(r.owner, "ban-trim", start, map[string]int64{"A": problem}, nil)

	code, out := r.admin.do("POST", "/api/admin/bans", map[string]any{
		"email": "asha@college.edu", "scope": "contest", "contest_id": cid, "reason": "Caught copying solutions",
	}, s.srv.URL)
	if code != 201 {
		t.Fatalf("ban: %d %v", code, out)
	}
	id := int64(out["id"].(float64))
	if code, out := r.admin.do("POST", fmt.Sprintf("/api/admin/bans/%d/lift", id), map[string]any{
		"reason": "   Confirmed false alarm   ",
	}, s.srv.URL); code != 204 {
		t.Fatalf("lift: %d %v", code, out)
	}
	var details string
	if err := s.db.QueryRow(`SELECT details FROM contest_audit WHERE contest_id = ? AND action = 'ban_lifted'`, cid).Scan(&details); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(details, `"reason":"Confirmed false alarm"`) {
		t.Errorf("contest audit details not trimmed: %s", details)
	}
}
