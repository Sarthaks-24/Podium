package httpapi

// The SEB-only login (v3.0.0 stage C): the login page that only a request
// that looks like Safe Exam Browser gets, the email plus run password POST,
// and the bookkeeping for the contest-scoped exam session (V300-17 to V300-22,
// V300-55, V300-60, V300-63, V300-68, V300-71).

import (
	"context"
	"crypto/subtle"
	"errors"
	"html"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/contests"
	"github.com/Sarthaks-24/podium/internal/httpx"
	"github.com/Sarthaks-24/podium/internal/seb"
)

const (
	configKeyHeader      = "X-SafeExamBrowser-ConfigKeyHash"
	browserExamKeyHeader = "X-SafeExamBrowser-RequestHash"
)

// sebStreams remembers when each contest-scoped session last had a live
// event stream, and lets a new login tell the old window it was replaced. It
// is in memory only (V300-56): a restart forgets it, which at worst skips one
// seb_second_login flag.
type sebStreams struct {
	mu   sync.Mutex
	last map[string]time.Time
	kick map[string]map[chan struct{}]struct{}
}

func newSEBStreams() *sebStreams {
	return &sebStreams{last: map[string]time.Time{}, kick: map[string]map[chan struct{}]struct{}{}}
}

// touch records that session sid had a stream at now. Old entries are pruned
// once the map grows, so it stays small.
func (s *sebStreams) touch(sid string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last[sid] = now
	if len(s.last) > 2000 {
		for k, t := range s.last {
			if now.Sub(t) > 10*time.Minute {
				delete(s.last, k)
			}
		}
	}
}

// LastSeen is when session sid last had a live event stream: for the
// second-login and relaunch rules and the staff SEB page.
func (s *sebStreams) LastSeen(sid string) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.last[sid]
	return t, ok
}

// watch returns a channel that closes when a newer login replaces sid, and a
// function that stops watching.
func (s *sebStreams) watch(sid string) (<-chan struct{}, func()) {
	ch := make(chan struct{})
	s.mu.Lock()
	if s.kick[sid] == nil {
		s.kick[sid] = map[chan struct{}]struct{}{}
	}
	s.kick[sid][ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.kick[sid], ch)
		if len(s.kick[sid]) == 0 {
			delete(s.kick, sid)
		}
	}
}

// replace closes every watcher of sid.
func (s *sebStreams) replace(sid string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.kick[sid] {
		close(ch)
		delete(s.kick[sid], ch)
	}
	delete(s.kick, sid)
}

// scopeAllows reports whether a session scoped to contestID may use the
// route: a route with no {slug}, or the slug of its own contest.
func (d Deps) scopeAllows(r *http.Request, contestID int64) bool {
	slug := r.PathValue("slug")
	if slug == "" {
		return true
	}
	if d.Contests == nil {
		return false
	}
	c, err := d.Contests.GetBySlug(r.Context(), slug)
	return err == nil && c.ID == contestID
}

// clientHash is the device hash of a request, the same one streams carry.
func (d Deps) clientHash(r *http.Request) string {
	if d.Submissions == nil {
		return ""
	}
	return d.streamTag(r)
}

// sebKeyCheck compares the Config Key header with the key expected for this
// exact URL. known is false while the contest has no master code or quit path
// yet, so no expected key exists.
func (d Deps) sebKeyCheck(ctx context.Context, c *contests.Contest, r *http.Request) (header string, match, known bool, err error) {
	header = strings.TrimSpace(r.Header.Get(configKeyHeader))
	base := strings.TrimRight(d.BaseURL, "/")
	key, ok, err := d.Contests.ExpectedSEBConfigKey(ctx, c, base)
	if err != nil || !ok {
		return header, false, false, err
	}
	want := seb.RequestConfigKeyHash(base+r.URL.RequestURI(), key)
	match = header != "" && subtle.ConstantTimeCompare([]byte(strings.ToLower(header)), []byte(want)) == 1
	return header, match, true, nil
}

// sebKeyProblem records a key problem for the request as a seb_environment flag
// and says whether the run counts as key unverified. A present header that
// cannot be checked yet is unverified but not flagged.
func (d Deps) sebKeyProblem(ctx context.Context, c *contests.Contest, r *http.Request, userID *int64) (header string, unverified bool) {
	header, match, known, err := d.sebKeyCheck(ctx, c, r)
	if err != nil {
		d.Log.Warn("seb key check failed", "contest_id", c.ID, "err", err)
		return header, true
	}
	var detail string
	switch {
	case header == "":
		detail = "Config Key header missing"
	case known && !match:
		detail = "Config Key header does not match"
	case !known:
		return header, true
	default:
		return header, false
	}
	d.recordSEBFlag(ctx, c, contests.SEBFlagInput{UserID: userID, Kind: seb.FlagEnvironment, Detail: detail, ClientHash: d.clientHash(r)})
	return header, true
}

func (d Deps) recordSEBFlag(ctx context.Context, c *contests.Contest, in contests.SEBFlagInput) {
	if err := d.Contests.RecordSEBFlag(ctx, c, in); err != nil {
		d.Log.Warn("seb flag not recorded", "contest_id", c.ID, "kind", in.Kind, "err", err)
	}
}

// sebLoginPageNotInSEB is the plain page for a browser that is not SEB. It is
// the same for every contest, so it says nothing about the contest.
const sebLoginPageNotInSEB = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Open this contest in Safe Exam Browser</title></head>
<body><main><h1>Open this contest in Safe Exam Browser</h1>
<p>This page works only inside Safe Exam Browser. Go back to the contest page in your normal browser and choose Open in Safe Exam Browser.</p>
</main></body></html>
`

func sebPlainPage(w http.ResponseWriter, status int, body string) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// sebLoginPage is GET /seb/{slug}/login. A request with no SEB token gets the
// plain page and a seb_not_in_seb flag. A SEB token with a wrong or missing
// Config Key gets the login page and a seb_environment flag (V300-71).
func (d Deps) sebLoginPage(w http.ResponseWriter, r *http.Request) {
	c, ok := d.sebContest(w, r, true)
	if !ok {
		return
	}
	if _, isSEB := seb.Version(r.UserAgent()); !isSEB {
		d.recordSEBFlag(r.Context(), c, contests.SEBFlagInput{Kind: seb.FlagNotInSEB, Detail: "Login page opened without a SEB user agent token", ClientHash: d.clientHash(r)})
		sebPlainPage(w, http.StatusOK, sebLoginPageNotInSEB)
		return
	}
	d.sebKeyProblem(r.Context(), c, r, nil)
	w.Header().Set("Cache-Control", "no-store")
	d.WebApp.ServeHTTP(w, r)
}

// sebContest loads the contest named by {slug} when it requires SEB; any
// other case is the same plain 404 so the page does not reveal which
// contests exist.
func (d Deps) sebContest(w http.ResponseWriter, r *http.Request, page bool) (*contests.Contest, bool) {
	var c *contests.Contest
	var err error
	if d.Contests != nil {
		c, err = d.Contests.GetBySlug(r.Context(), r.PathValue("slug"))
	}
	switch {
	case d.Contests == nil, errors.Is(err, contests.ErrNotFound), err == nil && (!c.SEBRequired || !c.Published || c.Archived):
	case err != nil:
		d.internalError(w, r, err)
		return nil, false
	default:
		return c, true
	}
	if page {
		sebPlainPage(w, http.StatusNotFound, "<!doctype html><title>Not found</title><p>"+html.EscapeString("There is no such contest.")+"</p>\n")
	} else {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such contest.")
	}
	return nil, false
}

func retryAfter(w http.ResponseWriter, d time.Duration) int {
	s := int((d + time.Second - 1) / time.Second)
	w.Header().Set("Retry-After", strconv.Itoa(s))
	return s
}

// sebLogin is POST /api/seb/{slug}/login: email plus run password. Unknown
// email and wrong password get the same status and body; delays rise per
// account in memory and never lock (V300-60).
func (d Deps) sebLogin(w http.ResponseWriter, r *http.Request) {
	c, ok := d.sebContest(w, r, false)
	if !ok {
		return
	}
	ctx := r.Context()
	version, isSEB := seb.Version(r.UserAgent())
	if !isSEB {
		d.recordSEBFlag(ctx, c, contests.SEBFlagInput{Kind: seb.FlagNotInSEB, Detail: "Login attempted without a SEB user agent token", ClientHash: d.clientHash(r)})
		httpx.WriteError(w, http.StatusForbidden, "not_in_seb", "Open this contest in Safe Exam Browser to sign in.")
		return
	}
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	key := strings.ToLower(strings.TrimSpace(req.Email))
	if key == "" || len(key) > 254 || req.Password == "" || len(req.Password) > 4*seb.RunPasswordMaxLen {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Enter your email and your run password.")
		return
	}
	th := d.sebThrottle
	// The failure is counted before the password is checked, so parallel
	// attempts for one account meet the delay ladder. Success clears it.
	wait, delay := th.Reserve(key)
	if wait > 0 {
		s := retryAfter(w, wait)
		httpx.WriteJSON(w, http.StatusTooManyRequests, map[string]any{"error": map[string]any{
			"code": "login_wait", "message": "Wait before you try again.", "retry_after_s": s}})
		return
	}
	if !th.Acquire() {
		th.Refund(key)
		w.Header().Set("Retry-After", "2")
		httpx.WriteError(w, http.StatusTooManyRequests, "busy", "Many students are signing in. Wait a moment and try again.")
		return
	}
	defer th.Release()
	runID, userID, valid, err := d.Contests.CheckSEBRunPassword(ctx, c, key, req.Password)
	if err != nil {
		th.Refund(key)
		d.internalError(w, r, err)
		return
	}
	var out contests.SEBLoginOut
	var unverified bool
	var header string
	if valid {
		header, unverified = d.sebKeyProblem(ctx, c, r, &userID)
		out, err = d.Contests.SEBLogin(ctx, c, runID, userID, contests.SEBLoginIn{
			ClientHash: d.clientHash(r), ConfigKey: header, BrowserExamKey: strings.TrimSpace(r.Header.Get(browserExamKeyHeader)),
			KeyUnverified: unverified, SEBVersion: version, UserAgent: r.UserAgent(), IP: httpx.ClientIP(r),
			LastSeen: d.sebStreams.LastSeen, ProcessStart: d.sebProcessStart})
		if errors.Is(err, contests.ErrRunGone) {
			valid, err = false, nil
		}
		if errors.Is(err, contests.ErrSEBReconnectsUsed) {
			th.Success(key)
			httpx.WriteError(w, http.StatusForbidden, "reconnects_used", err.Error())
			return
		}
		if err != nil {
			th.Refund(key)
			d.internalError(w, r, err)
			return
		}
	}
	if !valid {
		httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{"error": map[string]any{
			"code": "login_failed", "message": "That email and run password do not match. Make a new run password in your normal browser if you forgot it.",
			"retry_after_s": int((delay + time.Second - 1) / time.Second)}})
		return
	}
	th.Success(key)
	d.startedCookie(w, out.Token, auth.Started{Expires: d.now().Add(auth.SessionTTL)})
	w.Header().Set("Cache-Control", "no-store")
	d.sebAfterLogin(ctx, c, r, userID, out)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"contest": c.Slug})
}

// sebAfterLogin raises the second-login flag when the replaced session was
// live in the last 60 s from another device, and tells the old window. A
// relaunch during the exam (crash, kill, Wi-Fi loss or master code, which the
// server cannot tell apart) raises seb_relaunch_no_pin with the time
// heartbeats stopped (V300-43, V300-90). Whether it cost a reconnect was
// decided in contests.SEBLogin (V300-85).
func (d Deps) sebAfterLogin(ctx context.Context, c *contests.Contest, r *http.Request, userID int64, out contests.SEBLoginOut) {
	hash := d.clientHash(r)
	now := d.now()
	second := false
	for _, p := range out.Previous {
		if last, seen := d.sebStreams.LastSeen(p.SessionID); seen && now.Sub(last) <= seb.SecondLoginWindow && p.ClientHash != hash {
			second = true
		}
		d.sebStreams.replace(p.SessionID)
	}
	switch {
	case second:
		d.recordSEBFlag(ctx, c, contests.SEBFlagInput{UserID: &userID, Kind: seb.FlagSecondLogin, Detail: "Second Safe Exam Browser login from another device within 60 seconds", ClientHash: hash})
	case out.Relaunch == contests.SEBRelaunchNormal || out.Relaunch == contests.SEBRelaunchOutage:
		// Raised once per login, also when the earlier session row is gone
		// and out.Previous is empty (V300-85).
		detail := "Signed in again during the exam."
		if out.LastSeen != nil {
			detail += " Heartbeats stopped at " + out.LastSeen.UTC().Format("15:04:05") + " UTC."
		}
		if out.Relaunch == contests.SEBRelaunchOutage {
			detail += " The server restarted after that, so no reconnect was used."
		}
		d.recordSEBFlag(ctx, c, contests.SEBFlagInput{UserID: &userID, Kind: seb.FlagRelaunchNoPIN, Detail: detail, ClientHash: hash})
	}
}

// sebLive gives the staff SEB page what this layer holds in memory.
type sebLive struct{ d Deps }

func (l sebLive) LastSeen(sid string) (time.Time, bool) { return l.d.sebStreams.LastSeen(sid) }

func (l sebLive) LoginWait(email string) time.Duration {
	return l.d.sebThrottle.Wait(strings.ToLower(strings.TrimSpace(email)))
}
