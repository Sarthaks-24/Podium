package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/events"
	"github.com/Sarthaks-24/podium/internal/seb"
)

const (
	// sebMacUA is the exact macOS user agent measured in stage 0 (V300-39).
	sebMacUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.3 Safari/605.1.15 SEB/3.7.1 SEB/3.5.4 SEB/3.6 SEB/3.6.1 SEB/3.7"
	sebWinUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36 SEB/3.10.3"
	plainUA  = "Mozilla/5.0 (X11; Linux x86_64; rv:130.0) Gecko/20100101 Firefox/130.0"

	testMasterCode = "SECRETMASTER1234"
	testQuitPath   = "secret-quit-path-value"
)

// sebSite is a started SEB contest with two students.
type sebSite struct {
	*site
	owner, asha, ravi *browser
	id                int64
	problem           int64
	start             time.Time
}

func newSEBSite(t *testing.T) *sebSite {
	t.Helper()
	s := newSite(t)
	owner := s.signedIn("owner@college.edu", "Owner")
	asha := s.signedIn("asha@college.edu", "Asha Rao")
	ravi := s.signedIn("ravi@college.edu", "Ravi Kumar")
	pa := s.importProblem(owner, "plus-seb")
	start := time.Now().Add(time.Hour).Truncate(time.Minute)
	id := s.createContest(owner, "seb-exam", start, map[string]int64{"A": pa}, map[string]any{"exam_mode": true, "seb_required": true})
	if _, err := s.db.Exec(`UPDATE contests SET seb_master_code = ?, seb_quit_path = ? WHERE id = ?`, testMasterCode, testQuitPath, id); err != nil {
		t.Fatal(err)
	}
	s.at(start, 5)
	return &sebSite{site: s, owner: owner, asha: asha, ravi: ravi, id: id, problem: pa, start: start}
}

// configKey is the header SEB would send for path on this site.
func (s *sebSite) configKey(path string) string {
	s.t.Helper()
	c, err := s.contests.GetBySlug(context.Background(), "seb-exam")
	if err != nil {
		s.t.Fatal(err)
	}
	cfg, ok, err := s.contests.SEBConfig(context.Background(), c, s.srv.URL)
	if err != nil || !ok {
		s.t.Fatalf("seb config: ok=%v err=%v", ok, err)
	}
	k, err := seb.ExpectedConfigKeyHash(cfg, s.srv.URL+path)
	if err != nil {
		s.t.Fatal(err)
	}
	return k
}

type sebReply struct {
	code   int
	body   string
	header http.Header
	took   time.Duration
}

// call sends a request as b with the given user agent and Config Key header.
func (s *sebSite) call(b *browser, method, path string, body any, ua, key string) sebReply {
	s.t.Helper()
	var r io.Reader
	if body != nil {
		buf, _ := json.Marshal(body)
		r = bytes.NewReader(buf)
	}
	req, _ := http.NewRequest(method, s.srv.URL+path, r)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", ua)
	if method != http.MethodGet {
		req.Header.Set("Origin", s.srv.URL)
	}
	if key != "" {
		req.Header.Set("X-SafeExamBrowser-ConfigKeyHash", key)
	}
	t0 := time.Now()
	resp, err := b.client.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return sebReply{code: resp.StatusCode, body: string(raw), header: resp.Header, took: time.Since(t0)}
}

const sebLoginPath = "/api/seb/seb-exam/login"

// login signs email in as a SEB window and returns the reply.
func (s *sebSite) login(b *browser, email, password, ua string) sebReply {
	s.t.Helper()
	return s.call(b, "POST", sebLoginPath, map[string]any{"email": email, "password": password}, ua, s.configKey(sebLoginPath))
}

func (s *sebSite) runPassword(b *browser, password string) (int, map[string]any) {
	s.t.Helper()
	return b.do("POST", "/api/contests/seb-exam/seb/run-password", map[string]any{"password": password}, s.srv.URL)
}

func (s *sebSite) flags(kind string) int {
	s.t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM seb_flags WHERE contest_id = ? AND kind = ?`, s.id, kind).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func TestSEBRunPasswordCreation(t *testing.T) {
	s := newSEBSite(t)
	if code, out := s.runPassword(s.asha, "short"); code != 400 {
		t.Fatalf("7 characters: %d %v, want 400", code, out)
	}
	if code, out := s.runPassword(s.asha, strings.Repeat("x", 129)); code != 400 {
		t.Fatalf("129 characters: %d %v, want 400", code, out)
	}
	code, first := s.runPassword(s.asha, "first-password")
	tok, _ := first["file_token"].(string)
	if code != 201 || tok == "" || first["file_token_expires_at"] == nil {
		t.Fatalf("first run password: %d %v", code, first)
	}
	if code, out := s.runPassword(s.asha, strings.Repeat("y", 128)); code != 201 || out["file_token"] == tok {
		t.Fatalf("128 characters, new token: %d %v", code, out)
	}
	// A new run password replaces the unused one.
	var unused, replaced int
	if err := s.db.QueryRow(`SELECT count(*) FROM seb_runs WHERE contest_id = ? AND password IS NOT NULL AND ended_at IS NULL`, s.id).Scan(&unused); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM seb_runs WHERE contest_id = ? AND end_reason = 'replaced' AND password IS NULL AND file_token IS NULL`, s.id).Scan(&replaced); err != nil {
		t.Fatal(err)
	}
	if unused != 1 || replaced != 1 {
		t.Fatalf("unused %d, replaced %d; want 1 and 1", unused, replaced)
	}
	for i := 0; i < 3; i++ {
		if code, out := s.runPassword(s.asha, fmt.Sprintf("password-number-%d", i)); code != 201 {
			t.Fatalf("run password %d: %d %v", i+3, code, out)
		}
	}
	req, _ := http.NewRequest("POST", s.srv.URL+"/api/contests/seb-exam/seb/run-password", strings.NewReader(`{"password":"one-too-many"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", s.srv.URL)
	resp, err := s.asha.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("sixth in an hour: %d Retry-After %q, want 429 with Retry-After", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
	// Ravi has his own budget; the page can read his own state back.
	if code, out := s.runPassword(s.ravi, "ravi-password"); code != 201 {
		t.Fatalf("ravi: %d %v", code, out)
	}
	code, run := s.asha.do("GET", "/api/contests/seb-exam/seb/run", nil, "")
	if r, _ := run["run"].(map[string]any); code != 200 || r["file_token"] == nil {
		t.Fatalf("own run state: %d %v", code, run)
	}
	if code, _ := s.runPassword(s.owner, "owner-password"); code != 404 {
		t.Errorf("a manager making a run password: %d, want 404", code)
	}
}

func TestSEBLoginPage(t *testing.T) {
	s := newSEBSite(t)
	page := "/seb/seb-exam/login?v=1"
	b := s.browser()

	r := s.call(b, "GET", page, nil, plainUA, "")
	if r.code != 200 || !strings.Contains(r.body, "Open this contest in Safe Exam Browser") || strings.Contains(r.body, "web app") {
		t.Fatalf("no SEB token: %d %q", r.code, r.body)
	}
	if got := s.flags(seb.FlagNotInSEB); got != 1 {
		t.Fatalf("seb_not_in_seb flags = %d, want 1", got)
	}
	// A repeat from the same device inside the quiet window adds no row.
	s.call(b, "GET", page, nil, plainUA, "")
	if got := s.flags(seb.FlagNotInSEB); got != 1 {
		t.Fatalf("repeat seb_not_in_seb flags = %d, want 1", got)
	}

	r = s.call(b, "GET", page, nil, sebMacUA, s.configKey(page))
	if r.code != 200 || r.body != "web app" || s.flags(seb.FlagEnvironment) != 0 {
		t.Fatalf("matching key: %d %q, environment flags %d", r.code, r.body, s.flags(seb.FlagEnvironment))
	}
	r = s.call(b, "GET", page, nil, sebMacUA, strings.Repeat("0", 64))
	if r.code != 200 || r.body != "web app" || s.flags(seb.FlagEnvironment) != 1 {
		t.Fatalf("wrong key: %d %q, environment flags %d, want the login page and 1 flag", r.code, r.body, s.flags(seb.FlagEnvironment))
	}
	r = s.call(b, "GET", page, nil, sebWinUA, "")
	if r.code != 200 || r.body != "web app" || s.flags(seb.FlagEnvironment) != 2 {
		t.Fatalf("missing key: %d %q, environment flags %d, want the login page and 2 flags", r.code, r.body, s.flags(seb.FlagEnvironment))
	}
	// The key is for this exact URL: the hash of another version is wrong.
	otherUA := strings.Replace(sebWinUA, "SEB/3.10.3", "SEB/3.10.4", 1)
	if r = s.call(b, "GET", "/seb/seb-exam/login?v=2", nil, otherUA, s.configKey(page)); s.flags(seb.FlagEnvironment) != 3 {
		t.Errorf("key for another URL was accepted: %d %q", r.code, r.body)
	}
	// Repeated loads from the same client inside the quiet window add no row,
	// so forged page loads cannot fill the flag cap.
	for range 5 {
		s.call(b, "GET", page, nil, sebWinUA, "")
		s.call(b, "GET", "/seb/seb-exam/login?v=2", nil, otherUA, s.configKey(page))
	}
	if got := s.flags(seb.FlagEnvironment); got != 3 {
		t.Errorf("repeat environment flags = %d, want 3", got)
	}
	// A contest that does not use SEB, or does not exist, has no page.
	if r = s.call(b, "GET", "/seb/nope/login", nil, sebMacUA, ""); r.code != 404 {
		t.Errorf("unknown contest page: %d", r.code)
	}
}

func TestSEBLoginFailuresLookAlike(t *testing.T) {
	s := newSEBSite(t)
	if code, out := s.runPassword(s.asha, "right-password"); code != 201 {
		t.Fatalf("run password: %d %v", code, out)
	}
	b := s.browser()
	if r := s.call(b, "POST", sebLoginPath, map[string]any{"email": "asha@college.edu", "password": "right-password"}, plainUA, ""); r.code != 403 || s.flags(seb.FlagNotInSEB) != 1 {
		t.Fatalf("login without a SEB token: %d %s, not_in_seb flags %d", r.code, r.body, s.flags(seb.FlagNotInSEB))
	}
	var known, unknown []sebReply
	for range 2 {
		known = append(known, s.login(b, "asha@college.edu", "wrong-password", sebMacUA))
		unknown = append(unknown, s.login(b, "nobody@college.edu", "wrong-password", sebMacUA))
	}
	for i := range known {
		if known[i].code != 401 || known[i].code != unknown[i].code || known[i].body != unknown[i].body {
			t.Fatalf("attempt %d: known %d %s, unknown %d %s; want the same", i+1, known[i].code, known[i].body, unknown[i].code, unknown[i].body)
		}
		if known[i].header.Get("Set-Cookie") != "" {
			t.Error("a failed login set a cookie")
		}
	}
	if d := known[0].took - unknown[0].took; d > 250*time.Millisecond || d < -250*time.Millisecond {
		t.Errorf("timing differs: known %v, unknown %v", known[0].took, unknown[0].took)
	}
	// The third wrong attempt waits 2 s, for the known and the unknown email alike.
	k, u := s.login(b, "asha@college.edu", "wrong-password", sebMacUA), s.login(b, "nobody@college.edu", "wrong-password", sebMacUA)
	if k.code != 401 || k.body != u.body {
		t.Fatalf("third attempt: known %d %s, unknown %d %s", k.code, k.body, u.code, u.body)
	}
	k, u = s.login(b, "asha@college.edu", "right-password", sebMacUA), s.login(b, "nobody@college.edu", "right-password", sebMacUA)
	if k.code != 429 || u.code != 429 || k.body != u.body || k.header.Get("Retry-After") != "2" || u.header.Get("Retry-After") != "2" {
		t.Fatalf("during the delay: known %d %q %s, unknown %d %q; want 429 with Retry-After 2 for both",
			k.code, k.header.Get("Retry-After"), k.body, u.code, u.header.Get("Retry-After"))
	}
	// A delay never locks: after it, the right password works.
	s.clock.set(s.clock.now().Add(3 * time.Second))
	if r := s.login(b, "asha@college.edu", "right-password", sebMacUA); r.code != 200 {
		t.Fatalf("right password after the delay: %d %s", r.code, r.body)
	}
	if r := s.call(b, "POST", sebLoginPath, map[string]any{"email": "", "password": ""}, sebMacUA, ""); r.code != 400 {
		t.Errorf("empty login: %d, want 400", r.code)
	}
}

// Parallel wrong attempts for one account meet the delay ladder: the failure
// is counted before the check, so they cannot all pass the wait test first.
func TestSEBLoginParallelWrongAttempts(t *testing.T) {
	s := newSEBSite(t)
	if code, out := s.runPassword(s.asha, "right-password"); code != 201 {
		t.Fatalf("run password: %d %v", code, out)
	}
	const n = 12
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = s.login(s.browser(), "asha@college.edu", "wrong-password", sebMacUA).code
		}()
	}
	wg.Wait()
	var failed, waited int
	for _, c := range codes {
		switch c {
		case 401:
			failed++
		case 429:
			waited++
		default:
			t.Errorf("unexpected status %d", c)
		}
	}
	if failed > 3 || waited < n-3 {
		t.Fatalf("%d parallel wrong attempts: %d answered 401 and %d answered 429; want at most 3 checked", n, failed, waited)
	}
}

func TestSEBLoginBusyCap(t *testing.T) {
	s := newSEBSite(t)
	th := seb.NewLoginThrottle()
	d := Deps{Contests: s.contests, Submissions: s.subs, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), BaseURL: s.srv.URL,
		sebThrottle: th, sebStreams: newSEBStreams()}
	try := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", sebLoginPath, strings.NewReader(`{"email":"asha@college.edu","password":"wrong-password"}`))
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("slug", "seb-exam")
		req.Header.Set("User-Agent", sebMacUA)
		rec := httptest.NewRecorder()
		d.sebLogin(rec, req)
		return rec
	}
	for range seb.MaxConcurrentPasswordChecks {
		if !th.Acquire() {
			t.Fatal("could not fill the check slots")
		}
	}
	if rec := try(); rec.Code != 429 || rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), `"busy"`) {
		t.Fatalf("over the cap: %d Retry-After %q %s, want 429 busy with Retry-After", rec.Code, rec.Header().Get("Retry-After"), rec.Body.String())
	}
	th.Release()
	if rec := try(); rec.Code != 401 {
		t.Fatalf("under the cap: %d %s, want 401", rec.Code, rec.Body.String())
	}
}

func TestSEBScopedSession(t *testing.T) {
	s := newSEBSite(t)
	s.createContest(s.owner, "other-contest", s.start, map[string]int64{"A": s.problem}, nil)
	if code, out := s.runPassword(s.asha, "right-password"); code != 201 {
		t.Fatalf("run password: %d %v", code, out)
	}
	seb1 := s.browser()
	r := s.login(seb1, "ASHA@college.edu ", "right-password", sebMacUA)
	if r.code != 200 || !strings.Contains(r.header.Get("Set-Cookie"), "HttpOnly") {
		t.Fatalf("login: %d %s %v", r.code, r.body, r.header)
	}
	var used, unverified int
	var pw, tok *string
	var version, ua string
	if err := s.db.QueryRow(`SELECT used_at IS NOT NULL, key_unverified, password, file_token, seb_version, user_agent FROM seb_runs WHERE contest_id = ?`, s.id).
		Scan(&used, &unverified, &pw, &tok, &version, &ua); err != nil {
		t.Fatal(err)
	}
	if used != 1 || unverified != 0 || pw != nil || tok != nil || version != "3.7.1" || ua != sebMacUA {
		t.Fatalf("run row: used %d unverified %d password %v token %v version %q ua %q", used, unverified, pw, tok, version, ua)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM sessions WHERE scope_contest_id = ?`, s.id).Scan(&used); err != nil || used != 1 {
		t.Fatalf("scoped sessions = %d, %v", used, err)
	}
	// The run password works once.
	if r := s.login(s.browser(), "asha@college.edu", "right-password", sebMacUA); r.code != 401 {
		t.Fatalf("reused run password: %d %s, want 401", r.code, r.body)
	}
	// The session reaches its own contest's exam routes and nothing else.
	if code, me := seb1.do("GET", "/api/me", nil, ""); code != 200 || me["seb_contest_id"] != float64(s.id) {
		t.Fatalf("me: %d %v", code, me)
	}
	if code, out := seb1.do("POST", "/api/contests/seb-exam/start", map[string]any{"accept_honour": true}, s.srv.URL); code != 200 {
		t.Fatalf("start with an exam session: %d %v", code, out)
	}
	if code, out := seb1.do("GET", "/api/contests/seb-exam/problems/A", nil, ""); code != 200 {
		t.Fatalf("workspace with an exam session: %d %v", code, out)
	}
	for _, path := range []string{"/api/contests", "/api/me/contests", "/api/me/profile", "/api/contests/other-contest", "/api/contests/other-contest/standings"} {
		code, out := seb1.do("GET", path, nil, "")
		if e, _ := out["error"].(map[string]any); code != 403 || e["code"] != "scoped_session" {
			t.Errorf("GET %s with an exam session: %d %v, want 403 scoped_session", path, code, out)
		}
	}
	if code, out := seb1.do("POST", "/api/contests/seb-exam/seb/run-password", map[string]any{"password": "make-another-one"}, s.srv.URL); code != 403 {
		t.Errorf("run password from an exam session: %d %v, want 403", code, out)
	}
}

// scopedAllowed are the routes a contest-scoped exam session may use.
var scopedAllowed = map[string]bool{
	"GET /api/me":                                       true,
	"GET /api/events":                                   true,
	"GET /api/submissions/{id}":                         true,
	"GET /api/runs/{id}":                                true,
	"GET /api/contests/{slug}":                          true,
	"POST /api/contests/{slug}/start":                   true,
	"GET /api/contests/{slug}/problems/{label}":         true,
	"PUT /api/contests/{slug}/problems/{label}/draft":   true,
	"POST /api/contests/{slug}/problems/{label}/run":    true,
	"POST /api/contests/{slug}/problems/{label}/submit": true,
	"POST /api/contests/{slug}/problems/{label}/events": true,
	"POST /api/contests/{slug}/exam/exit":               true,
	"POST /api/contests/{slug}/exam/sign":               true,
	"POST /api/contests/{slug}/exam/flag":               true,
	"POST /api/contests/{slug}/exam/window":             true,
	"GET /api/contests/{slug}/standings":                true,
	"GET /api/contests/{slug}/seb/exit":                 true,
	"POST /api/contests/{slug}/seb/exit":                true,
	"POST /api/contests/{slug}/clarifications":          true,
}

func TestSEBScopedSessionDetailAndContestRoutes(t *testing.T) {
	s := newSEBSite(t)
	s.createContest(s.owner, "other-contest", s.start, map[string]int64{"A": s.problem}, nil)
	if code, out := s.runPassword(s.asha, "right-password"); code != 201 {
		t.Fatalf("run password asha: %d %v", code, out)
	}
	sebAsha := s.browser()
	if r := s.login(sebAsha, "asha@college.edu", "right-password", sebMacUA); r.code != 200 {
		t.Fatalf("login asha: %d %s", r.code, r.body)
	}
	if code, out := sebAsha.do("POST", "/api/contests/seb-exam/start", map[string]any{"accept_honour": true}, s.srv.URL); code != 200 {
		t.Fatalf("start seb-exam asha: %d %v", code, out)
	}
	if code, out := sebAsha.do("POST", "/api/contests/seb-exam/exam/window", map[string]any{"window_id": "w-asha"}, s.srv.URL); code != 200 {
		t.Fatalf("window asha: %d %v", code, out)
	}
	postWin := func(b *browser, path, win string, body any) (int, map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", s.srv.URL+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", s.srv.URL)
		req.Header.Set("X-Exam-Window", win)
		resp, err := b.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	code, ownRun := postWin(sebAsha, "/api/contests/seb-exam/problems/A/run", "w-asha", map[string]any{"language": "python3", "source": "print(1)"})
	if code != 202 {
		t.Fatalf("own run: %d %v", code, ownRun)
	}
	code, ownSub := postWin(sebAsha, "/api/contests/seb-exam/problems/A/submit", "w-asha", map[string]any{"language": "python3", "source": "print(1)"})
	if code != 202 {
		t.Fatalf("own submit: %d %v", code, ownSub)
	}
	if _, err := s.db.Exec(`UPDATE submissions SET state = 'done' WHERE id = ?`, int64(ownRun["id"].(float64))); err != nil {
		t.Fatal(err)
	}
	s.clock.set(s.clock.now().Add(3 * time.Second))
	// Asha also runs and submits in another contest from her normal browser.
	if code, out := s.asha.do("POST", "/api/contests/other-contest/start", map[string]any{"accept_honour": true}, s.srv.URL); code != 200 {
		t.Fatalf("start other-contest: %d %v", code, out)
	}
	code, otherRun := s.asha.do("POST", "/api/contests/other-contest/problems/A/run", map[string]any{"language": "python3", "source": "print(2)"}, s.srv.URL)
	if code != 202 {
		t.Fatalf("other run: %d %v", code, otherRun)
	}
	code, otherSub := s.asha.do("POST", "/api/contests/other-contest/problems/A/submit", map[string]any{"language": "python3", "source": "print(2)"}, s.srv.URL)
	if code != 202 {
		t.Fatalf("other submit: %d %v", code, otherSub)
	}
	// Ravi runs and submits in the same SEB contest.
	if code, out := s.runPassword(s.ravi, "ravi-password"); code != 201 {
		t.Fatalf("run password ravi: %d %v", code, out)
	}
	sebRavi := s.browser()
	if r := s.login(sebRavi, "ravi@college.edu", "ravi-password", sebWinUA); r.code != 200 {
		t.Fatalf("login ravi: %d %s", r.code, r.body)
	}
	if code, out := sebRavi.do("POST", "/api/contests/seb-exam/start", map[string]any{"accept_honour": true}, s.srv.URL); code != 200 {
		t.Fatalf("start seb-exam ravi: %d %v", code, out)
	}
	if code, out := sebRavi.do("POST", "/api/contests/seb-exam/exam/window", map[string]any{"window_id": "w-ravi"}, s.srv.URL); code != 200 {
		t.Fatalf("window ravi: %d %v", code, out)
	}
	code, raviRun := postWin(sebRavi, "/api/contests/seb-exam/problems/A/run", "w-ravi", map[string]any{"language": "python3", "source": "print(3)"})
	if code != 202 {
		t.Fatalf("ravi run: %d %v", code, raviRun)
	}
	code, raviSub := postWin(sebRavi, "/api/contests/seb-exam/problems/A/submit", "w-ravi", map[string]any{"language": "python3", "source": "print(3)"})
	if code != 202 {
		t.Fatalf("ravi submit: %d %v", code, raviSub)
	}

	ownRunID := int64(ownRun["id"].(float64))
	ownSubID := int64(ownSub["id"].(float64))
	otherRunID := int64(otherRun["id"].(float64))
	otherSubID := int64(otherSub["id"].(float64))
	raviRunID := int64(raviRun["id"].(float64))
	raviSubID := int64(raviSub["id"].(float64))

	if code, out := sebAsha.do("GET", fmt.Sprintf("/api/runs/%d", ownRunID), nil, ""); code != 200 {
		t.Errorf("own run in scoped contest: %d %v, want 200", code, out)
	}
	if code, out := sebAsha.do("GET", fmt.Sprintf("/api/submissions/%d", ownSubID), nil, ""); code != 200 {
		t.Errorf("own submission in scoped contest: %d %v, want 200", code, out)
	}
	if code, out := sebAsha.do("GET", "/api/contests/seb-exam/standings", nil, ""); code != 200 {
		t.Errorf("own contest standings: %d %v, want 200", code, out)
	}
	if code, out := sebAsha.do("POST", "/api/contests/seb-exam/clarifications", map[string]any{"problem_label": "A", "question": "Is input sorted?"}, s.srv.URL); code != 201 {
		t.Errorf("own contest clarification: %d %v, want 201", code, out)
	}

	for _, path := range []string{
		fmt.Sprintf("/api/runs/%d", otherRunID),
		fmt.Sprintf("/api/submissions/%d", otherSubID),
		"/api/contests/other-contest/standings",
	} {
		code, out := sebAsha.do("GET", path, nil, "")
		if e, _ := out["error"].(map[string]any); code != 403 || e["code"] != "scoped_session" {
			t.Errorf("GET %s with scoped session: %d %v, want 403 scoped_session", path, code, out)
		}
	}
	if code, out := sebAsha.do("POST", "/api/contests/other-contest/clarifications", map[string]any{"question": "Wrong contest"}, s.srv.URL); code != 403 {
		t.Errorf("other contest clarification: %d %v, want 403", code, out)
	} else if e, _ := out["error"].(map[string]any); e["code"] != "scoped_session" {
		t.Errorf("other contest clarification code: %v, want scoped_session", e["code"])
	}
	for _, path := range []string{
		fmt.Sprintf("/api/runs/%d", raviRunID),
		fmt.Sprintf("/api/submissions/%d", raviSubID),
	} {
		if code, out := sebAsha.do("GET", path, nil, ""); code != 404 {
			t.Errorf("GET %s (another student): %d %v, want 404", path, code, out)
		}
	}
}

// TestScopedSessionRefusedEverywhereElse probes every registered route with
// an exam session: only scopedAllowed routes of its own contest are let past.
func TestScopedSessionRefusedEverywhereElse(t *testing.T) {
	s := newSEBSite(t)
	s.createContest(s.owner, "other-contest", s.start, map[string]int64{"A": s.problem}, nil)
	if code, out := s.runPassword(s.asha, "right-password"); code != 201 {
		t.Fatalf("run password: %d %v", code, out)
	}
	b := s.browser()
	if r := s.login(b, "asha@college.edu", "right-password", sebMacUA); r.code != 200 {
		t.Fatalf("login: %d %s", r.code, r.body)
	}
	for _, route := range registeredRoutes(t) {
		role := routeRoles[route]
		if role == "public" || role == "judge" || strings.HasSuffix(role, " testing") {
			continue
		}
		method, pattern, _ := strings.Cut(route, " ")
		path := probePath(pattern)
		client := &http.Client{Jar: b.client.Jar, Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		if !scopedAllowed[route] {
			code, errCode := probe(t, client, s.srv.URL, method, path, s.srv.URL)
			// The role check runs first, so a route above student level answers
			// forbidden; either way the exam session is refused.
			if code != 403 || (errCode != "scoped_session" && (errCode != "forbidden" || role == "student")) {
				t.Errorf("%s with an exam session: %d %s, want 403", route, code, errCode)
			}
			continue
		}
		if strings.Contains(path, "no-such-contest") {
			own := strings.Replace(path, "no-such-contest", "seb-exam", 1)
			if code, errCode := probe(t, client, s.srv.URL, method, own, s.srv.URL); code == 403 && errCode == "scoped_session" {
				t.Errorf("%s on its own contest was refused as scoped", route)
			}
			elsewhere := strings.Replace(path, "no-such-contest", "other-contest", 1)
			if code, errCode := probe(t, client, s.srv.URL, method, elsewhere, s.srv.URL); code != 403 || errCode != "scoped_session" {
				t.Errorf("%s on another contest: %d %s, want 403 scoped_session", route, code, errCode)
			}
		}
	}
}

func TestSEBSecondLogin(t *testing.T) {
	s := newSEBSite(t)
	makeRun := func(pw string) {
		t.Helper()
		if code, out := s.runPassword(s.asha, pw); code != 201 {
			t.Fatalf("run password: %d %v", code, out)
		}
	}
	makeRun("password-one")
	first := s.browser()
	if r := s.login(first, "asha@college.edu", "password-one", sebMacUA); r.code != 200 {
		t.Fatalf("first login: %d %s", r.code, r.body)
	}
	if code, out := first.do("POST", "/api/contests/seb-exam/start", map[string]any{"accept_honour": true}, s.srv.URL); code != 200 {
		t.Fatalf("start seb-exam: %d %v", code, out)
	}
	// The first window has a SEB-tagged stream.
	req, _ := http.NewRequest("GET", s.srv.URL+"/api/events", nil)
	req.Header.Set("User-Agent", sebMacUA)
	client := *first.client
	client.Timeout = 0
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	streamEvents := make(chan sse, 16)
	go func() {
		defer close(streamEvents)
		buf := make([]byte, 4096)
		var typ string
		var carry string
		for {
			n, err := resp.Body.Read(buf)
			carry += string(buf[:n])
			for {
				line, rest, ok := strings.Cut(carry, "\n")
				if !ok {
					break
				}
				carry = rest
				switch {
				case strings.HasPrefix(line, "event: "):
					typ = strings.TrimPrefix(line, "event: ")
				case strings.HasPrefix(line, "data: "):
					streamEvents <- sse{typ, line}
				}
			}
			if err != nil {
				return
			}
		}
	}()
	waitFor(t, streamEvents, "clock")

	// Normal-browser streams next to a SEB stream are not a second session, and
	// filling MaxPerUser normal tabs must never evict the SEB stream.
	for i := range events.MaxPerUser {
		nReq, _ := http.NewRequest("GET", s.srv.URL+"/api/events", nil)
		nReq.Header.Set("User-Agent", plainUA)
		nc := *s.asha.client
		nc.Timeout = 0
		nResp, err := nc.Do(nReq)
		if err != nil {
			t.Fatalf("normal stream %d: %v", i, err)
		}
		defer nResp.Body.Close()
		nbuf := make([]byte, 256)
		if _, err := nResp.Body.Read(nbuf); err != nil {
			t.Fatalf("normal stream %d clock: %v", i, err)
		}
	}
	var second int
	if err := s.db.QueryRow(`SELECT count(*) FROM integrity_events WHERE contest_id = ? AND kind = 'second_session'`, s.id).Scan(&second); err != nil {
		t.Fatal(err)
	}
	if second != 0 {
		t.Fatalf("a normal-browser stream next to a SEB stream raised second_session: %d", second)
	}

	makeRun("password-two")
	secondWin := s.browser()
	if r := s.login(secondWin, "asha@college.edu", "password-two", sebWinUA); r.code != 200 {
		t.Fatalf("second login: %d %s", r.code, r.body)
	}
	waitFor(t, streamEvents, "seb_signed_elsewhere")
	if got := s.flags(seb.FlagSecondLogin); got != 1 {
		t.Fatalf("seb_second_login flags = %d, want 1 (live old stream, different device)", got)
	}
	if code, _ := first.do("GET", "/api/me", nil, ""); code != 401 {
		t.Errorf("the replaced session still works: %d", code)
	}
	var active int
	if err := s.db.QueryRow(`SELECT count(*) FROM seb_runs WHERE contest_id = ? AND used_at IS NOT NULL AND ended_at IS NULL`, s.id).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if active != 1 {
		t.Errorf("active runs = %d, want 1", active)
	}

	// Same device again: replaced without a flag even with a live stream.
	stream2 := s.browser()
	stream2.client.Jar = secondWin.client.Jar
	req2, _ := http.NewRequest("GET", s.srv.URL+"/api/events", nil)
	req2.Header.Set("User-Agent", sebWinUA)
	c2 := *secondWin.client
	c2.Timeout = 0
	resp2, err := c2.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	buf := make([]byte, 256)
	resp2.Body.Read(buf) // the first clock event
	makeRun("password-three")
	if r := s.login(s.browser(), "asha@college.edu", "password-three", sebWinUA); r.code != 200 {
		t.Fatalf("third login: %d %s", r.code, r.body)
	}
	if got := s.flags(seb.FlagSecondLogin); got != 1 {
		t.Fatalf("same-device replacement flagged: %d flags, want 1", got)
	}

	// An old window with no live stream is replaced silently.
	makeRun("password-four")
	if r := s.login(s.browser(), "asha@college.edu", "password-four", sebMacUA); r.code != 200 {
		t.Fatalf("fourth login: %d %s", r.code, r.body)
	}
	if got := s.flags(seb.FlagSecondLogin); got != 1 {
		t.Fatalf("replacement of a window with no stream flagged: %d flags, want 1", got)
	}
}

func TestSEBKeyUnverifiedRun(t *testing.T) {
	s := newSEBSite(t)
	if code, out := s.runPassword(s.asha, "right-password"); code != 201 {
		t.Fatalf("run password: %d %v", code, out)
	}
	r := s.call(s.browser(), "POST", sebLoginPath, map[string]any{"email": "asha@college.edu", "password": "right-password"}, sebWinUA, "")
	if r.code != 200 {
		t.Fatalf("login with no key header: %d %s", r.code, r.body)
	}
	var unverified int
	var version string
	if err := s.db.QueryRow(`SELECT key_unverified, seb_version FROM seb_runs WHERE contest_id = ?`, s.id).Scan(&unverified, &version); err != nil {
		t.Fatal(err)
	}
	if unverified != 1 || version != "3.10.3" || s.flags(seb.FlagEnvironment) != 1 {
		t.Fatalf("unverified %d, version %q, environment flags %d; want 1, 3.10.3, 1", unverified, version, s.flags(seb.FlagEnvironment))
	}
	_, page := s.owner.do("GET", fmt.Sprintf("/api/admin/contests/%d/seb", s.id), nil, "")
	if page["key_unverified"] != float64(1) {
		t.Errorf("staff page key_unverified = %v, want 1", page["key_unverified"])
	}
}

func TestSEBRevealRunPassword(t *testing.T) {
	s := newSEBSite(t)
	if code, out := s.owner.do("POST", "/api/admin/people", map[string]any{"email": "other@college.edu", "role": "organiser"}, s.srv.URL); code >= 300 {
		t.Fatalf("grant organiser: %d %v", code, out)
	}
	other := s.signedIn("other@college.edu", "Other")
	if code, out := s.runPassword(s.asha, "reveal-me-please"); code != 201 {
		t.Fatalf("run password: %d %v", code, out)
	}
	path := fmt.Sprintf("/api/admin/contests/%d/seb/%d/run-password/reveal", s.id, s.asha.userID())
	if code, _ := s.asha.do("POST", path, map[string]any{}, s.srv.URL); code != 403 {
		t.Errorf("student reveal: %d, want 403", code)
	}
	if code, _ := other.do("POST", path, map[string]any{}, s.srv.URL); code != 404 {
		t.Errorf("unrelated organiser reveal: %d, want 404", code)
	}
	if got := s.contestAuditCount(s.id, "seb_run_password_reveal"); got != 0 {
		t.Fatalf("audit rows before a reveal: %d", got)
	}
	code, out := s.owner.do("POST", path, map[string]any{}, s.srv.URL)
	if code != 200 || out["password"] != "reveal-me-please" {
		t.Fatalf("reveal: %d %v", code, out)
	}
	if got := s.contestAuditCount(s.id, "seb_run_password_reveal"); got != 1 {
		t.Fatalf("audit rows after a reveal: %d, want 1", got)
	}
	var details string
	if err := s.db.QueryRow(`SELECT details FROM contest_audit WHERE action = 'seb_run_password_reveal'`).Scan(&details); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(details, "reveal-me-please") {
		t.Errorf("audit details hold the password: %s", details)
	}
	// Nothing to reveal for a student with no unused run password.
	rpath := fmt.Sprintf("/api/admin/contests/%d/seb/%d/run-password/reveal", s.id, s.ravi.userID())
	if code, _ := s.owner.do("POST", rpath, map[string]any{}, s.srv.URL); code != 404 {
		t.Errorf("reveal with no run password: %d, want 404", code)
	}
	if got := s.contestAuditCount(s.id, "seb_run_password_reveal"); got != 1 {
		t.Errorf("a failed reveal wrote an audit row: %d", got)
	}
}

// TestSEBSecretsNeverLeak plants every secret and reads every contest JSON,
// export and audit text that could carry one.
func TestSEBSecretsNeverLeak(t *testing.T) {
	s := newSEBSite(t)
	code, made := s.runPassword(s.asha, "RunPassword-Marker-77")
	if code != 201 {
		t.Fatalf("run password: %d %v", code, made)
	}
	token := made["file_token"].(string)
	revealPath := fmt.Sprintf("/api/admin/contests/%d/seb/%d/run-password/reveal", s.id, s.asha.userID())
	if code, _ := s.owner.do("POST", revealPath, map[string]any{}, s.srv.URL); code != 200 {
		t.Fatalf("reveal: %d", code)
	}
	if code, _ := s.owner.do("PUT", fmt.Sprintf("/api/admin/contests/%d/seb/turn-off", s.id), map[string]any{"off": true, "reason": "Testing the leak scan"}, s.srv.URL); code != 204 {
		t.Fatalf("turn off: %d", code)
	}
	secrets := []string{testMasterCode, testQuitPath, "RunPassword-Marker-77", token}
	base := fmt.Sprintf("/api/admin/contests/%d", s.id)
	paths := []string{
		"/api/contests", "/api/me/contests", "/api/contests/seb-exam", "/api/contests/seb-exam/standings",
		"/api/contests/seb-exam/seb/run",
		"/api/admin/contests", base, base + "/seb", base + "/exam", base + "/exam/flags", base + "/audit", base + "/stats",
		base + "/standings", base + "/export.csv", base + "/export.json", base + "/submissions", base + "/organisers", base + "/invites",
		"/api/admin/site-audit",
	}
	for _, p := range paths {
		for who, b := range map[string]*browser{"owner": s.owner, "asha": s.asha} {
			req, _ := http.NewRequest("GET", s.srv.URL+p, nil)
			resp, err := b.client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			for _, secret := range secrets {
				if p == "/api/contests/seb-exam/seb/run" && secret == token {
					continue // the student's own run state carries their own file token
				}
				if bytes.Contains(raw, []byte(secret)) {
					t.Errorf("GET %s as %s leaks a secret (%d bytes of %q)", p, who, len(secret), secret[:4])
				}
			}
		}
	}
	var dump string
	if err := s.db.QueryRow(`SELECT coalesce(group_concat(action || details), '') FROM contest_audit`).Scan(&dump); err != nil {
		t.Fatal(err)
	}
	for _, secret := range secrets {
		if strings.Contains(dump, secret) {
			t.Errorf("the contest audit log leaks %q", secret[:4])
		}
	}
}

// TestSEBRunStateReportsUsedExpiredAndReconnects verifies GET /seb/run tells
// the student screen whether their link was used or expired, whether they have
// signed in before, and how many reconnects remain (stage H3, V300-94, F4).
func TestSEBRunStateReportsUsedExpiredAndReconnects(t *testing.T) {
	s := newSEBSite(t)

	// Before any run: null run, default reconnect limit, not signed in.
	code, out := s.asha.do("GET", "/api/contests/seb-exam/seb/run", nil, "")
	if code != 200 || out["run"] != nil || out["reconnects_used"] != float64(0) || out["reconnect_limit"] != float64(seb.DefaultReconnectLimit) || out["signed_in"] != false {
		t.Fatalf("initial run state: %d %v", code, out)
	}

	// Make a run password -> active token, neither used nor expired.
	code, made := s.runPassword(s.asha, "first-run-pw")
	if code != 201 {
		t.Fatalf("run password: %d %v", code, made)
	}
	tok, _ := made["file_token"].(string)
	code, out = s.asha.do("GET", "/api/contests/seb-exam/seb/run", nil, "")
	r, _ := out["run"].(map[string]any)
	if code != 200 || r["file_token"] != tok || r["file_used"] == true || r["file_expired"] == true {
		t.Fatalf("active run state: %d %v", code, out)
	}

	// Fetch the .seb file -> link is now marked used, token omitted.
	if resp := s.call(s.browser(), "GET", "/seb/seb-exam/file/"+tok+"/contest.seb", nil, sebMacUA, ""); resp.code != 200 {
		t.Fatalf("file fetch: %d %s", resp.code, resp.body)
	}
	code, out = s.asha.do("GET", "/api/contests/seb-exam/seb/run", nil, "")
	r, _ = out["run"].(map[string]any)
	if code != 200 || r["file_token"] != "" || r["file_used"] != true || r["file_expired"] == true {
		t.Fatalf("used link state: %d %v", code, out)
	}

	// New run password whose token expires -> marked expired, not used.
	code, made2 := s.runPassword(s.asha, "second-run-pw")
	if code != 201 {
		t.Fatalf("second run password: %d %v", code, made2)
	}
	s.clock.set(s.clock.now().Add(seb.FileTokenTTL + time.Minute))
	code, out = s.asha.do("GET", "/api/contests/seb-exam/seb/run", nil, "")
	r, _ = out["run"].(map[string]any)
	if code != 200 || r["file_token"] != "" || r["file_used"] == true || r["file_expired"] != true {
		t.Fatalf("expired link state: %d %v", code, out)
	}

	// First sign-in, stream drops, relaunch -> signed_in true and reconnects_used = 1.
	b1 := s.browser()
	if resp := s.login(b1, "asha@college.edu", "second-run-pw", sebMacUA); resp.code != 200 {
		t.Fatalf("first login: %d %s", resp.code, resp.body)
	}
	openSEBStream(t, s, b1)()
	s.clock.set(s.clock.now().Add(seb.StreamGrace + 10*time.Second))
	if code, out := s.runPassword(s.asha, "rejoin-run-pw"); code != 201 {
		t.Fatalf("rejoin run password: %d %v", code, out)
	}
	if resp := s.login(s.browser(), "asha@college.edu", "rejoin-run-pw", sebMacUA); resp.code != 200 {
		t.Fatalf("rejoin login: %d %s", resp.code, resp.body)
	}
	code, out = s.asha.do("GET", "/api/contests/seb-exam/seb/run", nil, "")
	if code != 200 || out["run"] != nil || out["signed_in"] != true || out["reconnects_used"] != float64(1) || out["reconnect_limit"] != float64(seb.DefaultReconnectLimit) {
		t.Fatalf("after relaunch state: %d %v", code, out)
	}
}

func TestSEBRefusesUnpublishedArchivedAndBanned(t *testing.T) {
	s := newSEBSite(t)
	tok := s.newToken(s.asha, "before-changes")

	// Unpublished contest: login page, login POST and file fetch all answer 404.
	if _, err := s.db.Exec(`UPDATE contests SET published = 0 WHERE id = ?`, s.id); err != nil {
		t.Fatal(err)
	}
	if r := s.call(s.browser(), "GET", "/seb/seb-exam/login", nil, sebMacUA, ""); r.code != 404 {
		t.Errorf("unpublished login page: %d, want 404", r.code)
	}
	if r := s.call(s.browser(), "POST", sebLoginPath, map[string]any{"email": "asha@college.edu", "password": "before-changes"}, sebMacUA, ""); r.code != 404 {
		t.Errorf("unpublished login POST: %d, want 404", r.code)
	}
	if code, _ := s.fileFetch("GET", tok, sebMacUA); code != 404 {
		t.Errorf("unpublished file GET: %d, want 404", code)
	}

	// Re-publish, then ban Asha from this contest.
	if _, err := s.db.Exec(`UPDATE contests SET published = 1 WHERE id = ?`, s.id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO bans (user_id, scope, contest_id, reason, at) VALUES (?, 'contest', ?, 'Rule breach in exam', 0)`, s.asha.userID(), s.id); err != nil {
		t.Fatal(err)
	}
	if r := s.login(s.browser(), "asha@college.edu", "before-changes", sebMacUA); r.code != 401 {
		t.Errorf("banned student login POST: %d %s, want 401", r.code, r.body)
	}
	if code, _ := s.fileFetch("HEAD", tok, sebMacUA); code != 403 {
		t.Errorf("banned student file HEAD: %d, want 403", code)
	}
	if code, _ := s.fileFetch("GET", tok, sebMacUA); code != 403 {
		t.Errorf("banned student file GET: %d, want 403", code)
	}

	// Lifting the ban lets the untouched file token work.
	if _, err := s.db.Exec(`UPDATE bans SET lifted_at = 1 WHERE user_id = ?`, s.asha.userID()); err != nil {
		t.Fatal(err)
	}
	if code, _ := s.fileFetch("GET", tok, sebMacUA); code != 200 {
		t.Errorf("file GET after ban lifted: %d, want 200", code)
	}

	// Archived contest (keeping slug) refuses login page, login POST and file fetch with 404.
	if _, err := s.db.Exec(`UPDATE contests SET archived = 1 WHERE id = ?`, s.id); err != nil {
		t.Fatal(err)
	}
	if r := s.call(s.browser(), "GET", "/seb/seb-exam/login", nil, sebMacUA, ""); r.code != 404 {
		t.Errorf("archived login page: %d, want 404", r.code)
	}
	if r := s.call(s.browser(), "POST", sebLoginPath, map[string]any{"email": "asha@college.edu", "password": "before-changes"}, sebMacUA, ""); r.code != 404 {
		t.Errorf("archived login POST: %d, want 404", r.code)
	}
	if code, _ := s.fileFetch("GET", tok, sebMacUA); code != 404 {
		t.Errorf("archived file GET: %d, want 404", code)
	}
}
