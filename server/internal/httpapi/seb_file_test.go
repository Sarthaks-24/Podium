package httpapi

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/seb"
)

func (s *sebSite) fileFetch(method, token, ua string) (int, string) {
	s.t.Helper()
	req, _ := http.NewRequest(method, s.srv.URL+"/seb/seb-exam/file/"+token+"/contest.seb", nil)
	req.Header.Set("User-Agent", ua)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func (s *sebSite) newToken(b *browser, pw string) string {
	s.t.Helper()
	code, out := s.runPassword(b, pw)
	tok, _ := out["file_token"].(string)
	if code != 201 || tok == "" {
		s.t.Fatalf("run password: %d %v", code, out)
	}
	return tok
}

func TestSEBFileHeadHeadGetServesOnce(t *testing.T) {
	s := newSEBSite(t)
	tok := s.newToken(s.asha, "first-password")
	for i := 0; i < 2; i++ {
		if code, body := s.fileFetch("HEAD", tok, sebWinUA); code != 200 || body != "" {
			t.Fatalf("HEAD %d: %d %q", i, code, body)
		}
	}
	code, body := s.fileFetch("GET", tok, sebWinUA)
	if code != 200 || len(body) == 0 {
		t.Fatalf("GET: %d, %d bytes", code, len(body))
	}
	if code, _ := s.fileFetch("GET", tok, sebWinUA); code != 410 {
		t.Fatalf("second GET: %d, want 410", code)
	}
	if code, _ := s.fileFetch("HEAD", tok, sebWinUA); code != 410 {
		t.Fatalf("HEAD after use: %d, want 410", code)
	}
}

func TestSEBFileRefusedGetsLeaveFreshTokenUnused(t *testing.T) {
	s := newSEBSite(t)
	tok := s.newToken(s.asha, "first-password")
	for i := 0; i < 3; i++ {
		if code, _ := s.fileFetch("GET", "not-a-token-"+strings.Repeat("x", i), plainUA); code != 404 {
			t.Fatalf("refused GET %d: %d, want 404", i, code)
		}
	}
	var rows int
	if err := s.db.QueryRow(`SELECT count(*) FROM seb_file_fetches WHERE contest_id = ?`, s.id).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatalf("unknown tokens wrote %d fetch rows, want 0", rows)
	}
	if code, _ := s.fileFetch("GET", tok, sebMacUA); code != 200 {
		t.Fatalf("fresh token after refusals: %d, want 200", code)
	}
}

func TestSEBFileExpiredAndReplacedTokensGetNoFile(t *testing.T) {
	s := newSEBSite(t)
	old := s.newToken(s.asha, "first-password")
	cur := s.newToken(s.asha, "second-password")
	if code, _ := s.fileFetch("GET", old, plainUA); code != 404 {
		t.Fatalf("replaced token: %d, want 404", code)
	}
	// Another student's token is a different token: it serves only its own link.
	other := s.newToken(s.ravi, "ravi-password")
	if other == cur {
		t.Fatal("tokens must differ")
	}
	if _, err := s.db.Exec(`UPDATE seb_runs SET file_token_expires_at = ? WHERE file_token = ?`, time.Now().Add(-time.Hour).UnixMilli(), cur); err != nil {
		t.Fatal(err)
	}
	if code, _ := s.fileFetch("GET", cur, plainUA); code != 410 {
		t.Fatalf("expired token: %d, want 410", code)
	}
	if code, _ := s.fileFetch("GET", other, plainUA); code != 200 {
		t.Fatalf("other student's own token: %d, want 200", code)
	}
}

func TestSEBFileNoStaffRouteForStudents(t *testing.T) {
	s := newSEBSite(t)
	for _, p := range []string{"/api/admin/contests/1/seb/file", "/api/admin/contests/1/seb/master-code"} {
		method := "GET"
		var body any
		if strings.HasSuffix(p, "master-code") {
			method = "PUT"
			body = map[string]any{"master_code": "EXAM-2345-ABCD"}
		}
		if code, _ := s.asha.do(method, p, body, s.srv.URL); code != 403 {
			t.Fatalf("student %s %s: %d, want 403", method, p, code)
		}
	}
}

func TestSEBFileEveryFetchRecordsUserAgentAndKey(t *testing.T) {
	s := newSEBSite(t)
	tok := s.newToken(s.asha, "first-password")
	s.fileFetch("HEAD", tok, sebWinUA)
	s.fileFetch("GET", "nope", plainUA)
	s.fileFetch("GET", tok, sebMacUA)
	s.fileFetch("GET", tok, sebMacUA)
	rows, err := s.db.Query(`SELECT outcome, user_agent FROM seb_file_fetches WHERE contest_id = ? ORDER BY id`, s.id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var o, ua string
		if err := rows.Scan(&o, &ua); err != nil {
			t.Fatal(err)
		}
		if ua == "" {
			t.Fatalf("outcome %s has no user agent", o)
		}
		got = append(got, o)
	}
	if strings.Join(got, ",") != "head_ok,served,gone" {
		t.Fatalf("outcomes %v", got)
	}
	if n := s.flags(seb.FlagNotInSEB) + s.flags(seb.FlagEnvironment); n != 0 {
		t.Fatalf("a file fetch raised %d flags, want 0", n)
	}
	var stored, ua string
	if err := s.db.QueryRow(`SELECT file_config_key, file_fetch_user_agent FROM seb_runs WHERE contest_id = ? AND user_id IS NOT NULL AND file_fetched_at IS NOT NULL`, s.id).Scan(&stored, &ua); err != nil {
		t.Fatal(err)
	}
	c, _ := s.contests.GetBySlug(t.Context(), "seb-exam")
	want, ok, err := s.contests.ExpectedSEBConfigKey(t.Context(), c, s.srv.URL)
	if err != nil || !ok || stored != want || ua != sebMacUA {
		t.Fatalf("stored key %q ua %q, want %q (ok %v err %v)", stored, ua, want, ok, err)
	}
}

// A known token whose secrets were cleared answers 410 and leaves a refused
// row; an internal failure answers 500, not a 404 that hides it.
func TestSEBFileStatusForClearedSecretsAndInternalErrors(t *testing.T) {
	s := newSEBSite(t)
	tok := s.newToken(s.asha, "first-password")
	if _, err := s.db.Exec(`UPDATE contests SET seb_settings = '"not an object"' WHERE id = ?`, s.id); err != nil {
		t.Fatal(err)
	}
	if code, _ := s.fileFetch("GET", tok, sebMacUA); code != 500 {
		t.Fatalf("broken settings: %d, want 500", code)
	}
	if _, err := s.db.Exec(`UPDATE contests SET seb_settings = '{}', seb_master_code = NULL, seb_quit_path = NULL WHERE id = ?`, s.id); err != nil {
		t.Fatal(err)
	}
	if code, _ := s.fileFetch("GET", tok, sebMacUA); code != 410 {
		t.Fatalf("cleared secrets: %d, want 410", code)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM seb_file_fetches WHERE contest_id = ? AND outcome = 'refused'`, s.id).Scan(&n); err != nil || n != 1 {
		t.Fatalf("refused rows = %d (%v), want 1", n, err)
	}
}

func TestSEBFileRateLimitedBeforeInsert(t *testing.T) {
	s := newSEBSite(t)
	tok := s.newToken(s.asha, "rate-limit-pw")
	h := New(Deps{
		DB:           s.db,
		Log:          slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)),
		WebApp:       http.NotFoundHandler(),
		Contests:     s.contests,
		Submissions:  s.subs,
		BaseURL:      s.srv.URL,
		preAuthLimit: newIPLimiter(2, 0.01, nil),
	})
	var okCount, limited int
	for range 5 {
		req := httptest.NewRequest("GET", "/seb/seb-exam/file/"+tok+"/contest.seb", nil)
		req.RemoteAddr = "203.0.113.9:4000"
		req.Header.Set("User-Agent", sebMacUA)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		switch rec.Code {
		case http.StatusOK, http.StatusGone:
			okCount++
		case http.StatusTooManyRequests:
			limited++
			if rec.Header().Get("Retry-After") == "" {
				t.Errorf("429 response missing Retry-After")
			}
		default:
			t.Fatalf("unexpected status %d: %s", rec.Code, rec.Body.String())
		}
	}
	if okCount != 2 || limited != 3 {
		t.Fatalf("ok/gone=%d limited=%d, want 2 and 3", okCount, limited)
	}
	var rows int
	if err := s.db.QueryRow(`SELECT count(*) FROM seb_file_fetches WHERE contest_id = ?`, s.id).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 2 {
		t.Fatalf("seb_file_fetches rows = %d, want 2 (rate limited before insert)", rows)
	}
}

func TestSEBFileFailedFetchRowsBounded(t *testing.T) {
	s := newSEBSite(t)
	tok := s.newToken(s.asha, "bound-pw")
	if code, _ := s.fileFetch("GET", tok, sebMacUA); code != 200 {
		t.Fatalf("initial GET: %d, want 200", code)
	}
	for range 30 {
		if code, _ := s.fileFetch("GET", tok, sebMacUA); code != 410 {
			t.Fatalf("repeat GET: %d, want 410", code)
		}
	}
	var gone int
	if err := s.db.QueryRow(`SELECT count(*) FROM seb_file_fetches WHERE contest_id = ? AND outcome = 'gone'`, s.id).Scan(&gone); err != nil {
		t.Fatal(err)
	}
	if gone == 0 || gone > 20 {
		t.Fatalf("gone fetch rows = %d, want bounded in 1..20", gone)
	}
}
