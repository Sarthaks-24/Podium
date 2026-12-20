package httpapi

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestQuitURLNeverReachesAStudentPage is the quit-URL leak scan (V300-44). It
// walks every student-visible page and payload of a Safe Exam Browser contest,
// including error replies and the staff contest JSON, and fails if the quit
// path appears in any of them. The one exception is the exit reply of a
// student who gave the right PIN, and the .seb file, whose job is to carry it.
func TestQuitURLNeverReachesAStudentPage(t *testing.T) {
	s := newSEBSite(t)
	b := s.examBrowser("asha@college.edu", "right-password", s.asha)
	pin := s.revealPIN("asha@college.edu")
	tok := s.newToken(s.ravi, "ravi-password")

	var seen []string
	check := func(label string, want int, method, path string, body any, br *browser) {
		t.Helper()
		var code int
		var text string
		if br == nil {
			req, _ := http.NewRequest(method, s.srv.URL+path, nil)
			req.Header.Set("User-Agent", sebMacUA)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(res.Body)
			res.Body.Close()
			code, text = res.StatusCode, string(raw)
			for k, v := range res.Header {
				text += "\n" + k + ": " + strings.Join(v, ",")
			}
		} else {
			r := s.call(br, method, path, body, sebMacUA, s.configKey(path))
			code, text = r.code, r.body
			for k, v := range r.header {
				text += "\n" + k + ": " + strings.Join(v, ",")
			}
		}
		if code != want {
			t.Errorf("%s (%s %s): status %d, want %d: %.200s", label, method, path, code, want, text)
		}
		seen = append(seen, label)
		if strings.Contains(text, testQuitPath) {
			t.Errorf("%s (%s %s, status %d) contains the quit path", label, method, path, code)
		}
	}

	uid := itoa(s.asha.userID())
	ravi := itoa(s.ravi.userID())
	examBase := "/api/contests/seb-exam/exam"
	check("login page", 200, "GET", "/seb/seb-exam/login", nil, nil)
	check("login page with next", 200, "GET", "/seb/seb-exam/login?next=/api/contests/seb-exam/seb/exit&v=1", nil, nil)
	check("login page, wrong key", 200, "GET", "/seb/seb-exam/login", nil, s.browser())
	check("file link, bad token", 404, "GET", "/seb/seb-exam/file/nope/contest.seb", nil, nil)
	check("file link, head on an unused token", 200, "HEAD", "/seb/seb-exam/file/"+tok+"/contest.seb", nil, nil)
	check("contest page data", 200, "GET", "/api/contests/seb-exam", nil, b)
	check("problem", 200, "GET", "/api/contests/seb-exam/problems/A", nil, b)
	check("standings, scoped session refused", 403, "GET", "/api/contests/seb-exam/standings", nil, b)
	check("me", 200, "GET", "/api/me", nil, b)
	check("run password panel", 200, "GET", "/api/contests/seb-exam/seb/run", nil, s.ravi)
	check("exit info", 200, "GET", "/api/contests/seb-exam/seb/exit", nil, b)
	check("exit, wrong pin", 403, "POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": "bad"}, b)
	check("exam sign", 204, "POST", examBase+"/sign", map[string]any{"kind": "devtools_key", "window_id": "w1"}, b)
	check("exam window, not an exam-mode contest", 409, "POST", examBase+"/window", map[string]any{"window_id": "w1", "take_over": true}, b)
	check("exam flag", 204, "POST", examBase+"/flag", map[string]any{
		"kind": "side_panel", "client_id": "f1", "window_id": "w1",
		"page_w": 1500, "page_h": 1080, "screen_w": 1920, "screen_h": 1080}, b)
	check("staff run password reveal", 200, "POST", "/api/admin/contests/"+itoa(s.id)+"/seb/"+ravi+"/run-password/reveal", nil, s.owner)
	check("login reply", 200, "POST", sebLoginPath, map[string]any{"email": "ravi@college.edu", "password": "ravi-password"}, s.browser())
	check("login reply, wrong password", 401, "POST", sebLoginPath, map[string]any{"email": "ravi@college.edu", "password": "nope"}, s.browser())
	check("staff contest json", 200, "GET", "/api/admin/contests/"+itoa(s.id), nil, s.owner)
	check("staff seb page", 200, "GET", "/api/admin/contests/"+itoa(s.id)+"/seb", nil, s.owner)

	// The right PIN is the only way to the quit URL.
	r := s.call(b, "POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": pin}, sebMacUA, s.configKey("/api/contests/seb-exam/seb/exit"))
	if r.code != 200 || !strings.Contains(r.body, testQuitPath) {
		t.Fatalf("exit with the right pin: %d %s", r.code, r.body)
	}
	// The student event stream: a waiver event reaches the student and a
	// flag event reaches staff, and neither carries the quit path.
	stream, closeStream := openStream(t, s.asha, sebMacUA)
	defer closeStream()
	staffStream, closeStaff := openStream(t, s.owner, sebMacUA)
	defer closeStaff()
	waiver := map[string]any{"browser_mode": true, "reason": "Leak scan waiver"}
	if code, out := s.owner.do("PUT", "/api/admin/contests/"+itoa(s.id)+"/seb/"+uid+"/browser-mode", waiver, s.srv.URL); code != 204 && code != 200 {
		t.Fatalf("waiver: %d %v", code, out)
	}
	if ev := waitFor(t, stream, "seb_waiver"); strings.Contains(ev.data, testQuitPath) {
		t.Errorf("seb_waiver event carries the quit path: %s", ev.data)
	}
	if code := s.call(s.browser(), "GET", "/seb/seb-exam/login", nil, sebWinUA, "").code; code != 200 {
		t.Fatalf("flag trigger: %d", code)
	}
	if ev := waitFor(t, staffStream, "seb_flag"); strings.Contains(ev.data, testQuitPath) {
		t.Errorf("seb_flag event carries the quit path: %s", ev.data)
	}

	// After the contest ends the plain exit reply carries the quit path by design.
	s.at(s.start, 60*24*30)
	r = s.call(b, "POST", "/api/contests/seb-exam/seb/exit", map[string]any{}, sebMacUA, s.configKey("/api/contests/seb-exam/seb/exit"))
	if r.code != 200 || !strings.Contains(r.body, testQuitPath) {
		t.Fatalf("plain exit after the end: %d %s", r.code, r.body)
	}
	if len(seen) < 15 {
		t.Fatalf("scan covered only %d pages", len(seen))
	}
}

// TestQuitPathIsReadByAFewFilesOnly keeps the static half of the scan: Go code
// that touches the quit path is on a short allow list, so a new template or
// handler cannot start printing it without this test changing.
func TestQuitPathIsReadByAFewFilesOnly(t *testing.T) {
	allowed := map[string]bool{
		"seb/builder.go": true, "seb/secrets.go": true, "seb/limits.go": true,
		"contests/seb.go": true, "contests/seb_run.go": true, "contests/seb_exit.go": true,
		"contests/seb_file.go": true, "contests/store.go": true, "contests/integrity.go": true,
		"contests/http.go": true, "contests/admin.go": true,
	}
	root := ".."
	err := filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if fi.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		txt := string(raw)
		if (strings.Contains(txt, "QuitPath") || strings.Contains(txt, "seb_quit_path") || strings.Contains(txt, "QuitURL(") ||
			strings.Contains(txt, "quit_url") || strings.Contains(txt, "quitUrl")) && !allowed[rel] {
			t.Errorf("%s reads the quit path and is not on the allow list", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Web templates and the built front end never mention it either.
	for _, dir := range []string{"../../../web/src"} {
		_ = filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
			if err != nil || fi.IsDir() || strings.HasSuffix(p, ".test.ts") {
				return nil
			}
			raw, _ := os.ReadFile(p)
			if strings.Contains(string(raw), "quit_path") {
				t.Errorf("%s mentions quit_path", filepath.ToSlash(p))
			}
			return nil
		})
	}
}

func TestTwoContestsNeverShareAQuitURL(t *testing.T) {
	s := newSEBSite(t)
	pa := s.importProblem(s.owner, "plus-seb-two")
	var paths []string
	for _, slug := range []string{"seb-two", "seb-three", "seb-four"} {
		id := s.createContest(s.owner, slug, s.start, map[string]int64{"A": pa}, map[string]any{"seb_required": true})
		var q *string
		if err := s.db.QueryRow(`SELECT seb_quit_path FROM contests WHERE id = ?`, id).Scan(&q); err != nil || q == nil || len(*q) < 20 {
			t.Fatalf("%s quit path: %v %v", slug, q, err)
		}
		paths = append(paths, *q)
	}
	seen := map[string]bool{testQuitPath: true}
	for _, p := range paths {
		if seen[p] {
			t.Fatalf("quit path %q is shared between contests", p)
		}
		seen[p] = true
	}
	if _, err := s.db.Exec(`UPDATE contests SET seb_quit_path = ? WHERE slug = 'seb-two'`, paths[1]); err == nil {
		t.Fatal("the database accepted a shared quit path")
	}
}
