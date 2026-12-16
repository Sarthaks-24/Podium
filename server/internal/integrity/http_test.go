package integrity

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/contests"
)

// TestExportPairsDropsReviewerSelfSignals (J11, CX-2): a reviewer named in
// a flagged pair never sees a row naming themselves in pairs.csv.
func TestExportPairsDropsReviewerSelfSignals(t *testing.T) {
	r := newRig(t)
	for _, u := range []struct {
		id          int64
		email, name string
	}{
		{101, "rev@college.edu", "Rev Admin"},
		{102, "asha@college.edu", "Asha"},
		{103, "ben@college.edu", "Ben"},
	} {
		if _, err := r.db.Exec(`INSERT INTO users(id, email, name, role, created_at) VALUES (?, ?, ?, 'student', 0)`, u.id, u.email, u.name); err != nil {
			t.Fatal(err)
		}
	}
	res, err := r.db.Exec(`INSERT INTO integrity_runs(contest_id, state, started_at, finished_at) VALUES (?, 'done', 100, 200)`, r.contest)
	if err != nil {
		t.Fatal(err)
	}
	runID, _ := res.LastInsertId()
	for _, sg := range []struct{ a, b int64 }{
		{101, 102},
		{102, 103},
	} {
		if _, err := r.db.Exec(`INSERT INTO integrity_signals(run_id, contest_id, problem_id, kind, strength, score, user_a, user_b) VALUES (?, ?, ?, 'similar', 'strong', 0.95, ?, ?)`,
			runID, r.contest, r.problem.ID, sg.a, sg.b); err != nil {
			t.Fatal(err)
		}
	}

	c := &contests.Contest{ID: r.contest, Slug: "week-6", Problems: []contests.ContestProblem{{ProblemID: r.problem.ID, Label: "A"}}}
	h := &Handlers{
		Integrity: r.svc,
		Organised: func(http.ResponseWriter, *http.Request) (*contests.Contest, bool) { return c, true },
		Log:       slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)),
	}
	req := httptest.NewRequest("GET", "/api/admin/contests/1/integrity/pairs.csv", nil)
	req = req.WithContext(auth.WithUser(req.Context(), auth.User{ID: 101, Email: "rev@college.edu", Role: auth.Admin}))
	w := httptest.NewRecorder()
	h.ExportPairs(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d, body %q", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if strings.Contains(body, "rev@college.edu") || strings.Contains(body, "Rev Admin") {
		t.Fatalf("pairs.csv leaked reviewer self-signal:\n%s", body)
	}
	if !strings.Contains(body, "asha@college.edu") || !strings.Contains(body, "ben@college.edu") {
		t.Fatalf("pairs.csv missing unrelated pair:\n%s", body)
	}
}
