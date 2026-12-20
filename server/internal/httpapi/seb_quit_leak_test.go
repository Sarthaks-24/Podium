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
	check := func(label, method, path string, body any, br *browser) {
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
		seen = append(seen, label)
		if strings.Contains(text, testQuitPath) {
			t.Errorf("%s (%s %s, status %d) contains the quit path", label, method, path, code)
		}
	}

	check("login page", "GET", "/seb/seb-exam/login", nil, nil)
	check("login page with next", "GET", "/seb/seb-exam/login?next=/api/contests/seb-exam/seb/exit&v=1", nil, nil)
	check("login page, wrong key", "GET", "/seb/seb-exam/login", nil, s.browser())
	check("file link, bad token", "GET", "/seb/seb-exam/file/nope/contest.seb", nil, nil)
	check("file link, used token", "HEAD", "/seb/seb-exam/file/"+tok+"/contest.seb", nil, nil)
	check("contest page data", "GET", "/api/contests/seb-exam", nil, b)
	check("problem", "GET", "/api/contests/seb-exam/problems/A", nil, b)
	check("standings", "GET", "/api/contests/seb-exam/standings", nil, b)
	check("me", "GET", "/api/me", nil, b)
	check("run password panel", "GET", "/api/contests/seb-exam/seb/run", nil, s.ravi)
	check("exit info", "GET", "/api/contests/seb-exam/seb/exit", nil, b)
	check("exit, wrong pin", "POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": "bad"}, b)
	check("login reply", "POST", sebLoginPath, map[string]any{"email": "ravi@college.edu", "password": "ravi-password"}, s.browser())
	check("login reply, wrong password", "POST", sebLoginPath, map[string]any{"email": "ravi@college.edu", "password": "nope"}, s.browser())
	check("staff contest json", "GET", "/api/admin/contests/"+itoa(s.id), nil, s.owner)
	check("staff seb page", "GET", "/api/admin/contests/"+itoa(s.id)+"/seb", nil, s.owner)
	check("staff run password reveal", "POST", "/api/admin/contests/"+itoa(s.id)+"/seb/1/run-password/reveal", nil, s.owner)

	// The right PIN is the only way to the quit URL.
	r := s.call(b, "POST", "/api/contests/seb-exam/seb/exit", map[string]any{"pin": pin}, sebMacUA, s.configKey("/api/contests/seb-exam/seb/exit"))
	if r.code != 200 || !strings.Contains(r.body, testQuitPath) {
		t.Fatalf("exit with the right pin: %d %s", r.code, r.body)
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
		if err != nil || fi.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		raw, _ := os.ReadFile(p)
		txt := string(raw)
		if (strings.Contains(txt, "QuitPath") || strings.Contains(txt, "seb_quit_path") || strings.Contains(txt, "QuitURL(")) && !allowed[rel] {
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
