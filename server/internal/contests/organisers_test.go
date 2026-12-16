package contests

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/Sarthaks-24/podium/internal/auth"
)

func TestOrganiserEditAccess(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	if _, err := r.svc.DB.Exec(`INSERT INTO users(id,email,name,role,disabled,created_at) VALUES
		(4,'creator@college.edu','Creator','organiser',0,0),
		(5,'co@college.edu','Co','organiser',0,0),
		(6,'extra@college.edu','Extra','organiser',0,0),
		(7,'admin@college.edu','Admin','admin',0,0)`); err != nil {
		t.Fatal(err)
	}
	e := Edit{
		Title: "Week 1", StartsAt: t0, EndsAt: at(120), PracticeAfterEnd: true,
		MinGapS: 30, MaxPerProblem: 15, Languages: []string{"cpp17"}, FreezeMinutes: 30,
	}
	c, err := r.svc.Create(ctx, e, 4, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.AddOrganiser(ctx, c.ID, 5, Actor{ID: 4, Email: "creator@college.edu", Role: "organiser"}); err != nil {
		t.Fatal(err)
	}

	h := &Handlers{
		Contests: r.svc,
		Auth:     &auth.Service{DB: r.svc.DB, OwnerEmail: "owner@college.edu"},
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	ownerUser := auth.User{ID: 1, Email: "owner@college.edu", Name: "Owner", Role: auth.Owner}
	creatorUser := auth.User{ID: 4, Email: "creator@college.edu", Name: "Creator", Role: auth.Organiser}
	coUser := auth.User{ID: 5, Email: "co@college.edu", Name: "Co", Role: auth.Organiser}
	adminUser := auth.User{ID: 7, Email: "admin@college.edu", Name: "Admin", Role: auth.Admin}

	call := func(u auth.User, method string, body string, fn http.HandlerFunc, contestID, userID int64) (int, map[string]any) {
		t.Helper()
		var reader io.Reader
		if body != "" {
			reader = bytes.NewBufferString(body)
		}
		req := httptest.NewRequest(method, "/test", reader)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req.SetPathValue("id", strconv.FormatInt(contestID, 10))
		if userID > 0 {
			req.SetPathValue("user", strconv.FormatInt(userID, 10))
		}
		req = req.WithContext(auth.WithUser(req.Context(), u))
		rec := httptest.NewRecorder()
		fn(rec, req)
		var out map[string]any
		if rec.Body.Len() > 0 {
			_ = json.Unmarshal(rec.Body.Bytes(), &out)
		}
		return rec.Code, out
	}

	wantDenied := func(name string, code int, out map[string]any) {
		t.Helper()
		if code != http.StatusForbidden {
			t.Fatalf("%s: status = %d, want 403 (%v)", name, code, out)
		}
		errObj, _ := out["error"].(map[string]any)
		if errObj["code"] != "forbidden" {
			t.Errorf("%s: error code = %v, want forbidden", name, errObj["code"])
		}
		if errObj["message"] != "Only the contest's creator or an admin can change its organisers." {
			t.Errorf("%s: message = %q", name, errObj["message"])
		}
	}

	// Second listed organiser can list (can_edit=false) but gets 403 on candidates, add and remove.
	code, out := call(coUser, "GET", "", h.ListOrganisers, c.ID, 0)
	if code != http.StatusOK {
		t.Fatalf("co list: status = %d %v", code, out)
	}
	if canEdit, ok := out["can_edit"].(bool); !ok || canEdit {
		t.Errorf("co list can_edit = %v (present=%v), want false", out["can_edit"], ok)
	}
	code, out = call(coUser, "GET", "", h.OrganiserCandidates, c.ID, 0)
	wantDenied("co candidates", code, out)
	code, out = call(coUser, "POST", `{"email":"extra@college.edu"}`, h.AddOrganiser, c.ID, 0)
	wantDenied("co add", code, out)
	code, out = call(coUser, "DELETE", "", h.RemoveOrganiser, c.ID, 4)
	wantDenied("co remove", code, out)

	// Creator, admin and owner can list (can_edit=true), read candidates, add and remove.
	for _, tc := range []struct {
		name string
		user auth.User
	}{
		{"creator", creatorUser},
		{"admin", adminUser},
		{"owner", ownerUser},
	} {
		code, out = call(tc.user, "GET", "", h.ListOrganisers, c.ID, 0)
		if code != http.StatusOK || out["can_edit"] != true {
			t.Fatalf("%s list: status=%d can_edit=%v", tc.name, code, out["can_edit"])
		}
		code, out = call(tc.user, "GET", "", h.OrganiserCandidates, c.ID, 0)
		if code != http.StatusOK {
			t.Fatalf("%s candidates: status=%d %v", tc.name, code, out)
		}
		code, out = call(tc.user, "POST", `{"email":"extra@college.edu"}`, h.AddOrganiser, c.ID, 0)
		if code != http.StatusOK {
			t.Fatalf("%s add: status=%d %v", tc.name, code, out)
		}
		code, out = call(tc.user, "DELETE", "", h.RemoveOrganiser, c.ID, 6)
		if code != http.StatusNoContent {
			t.Fatalf("%s remove: status=%d %v", tc.name, code, out)
		}
	}

	// A creatorless contest refuses a listed organiser and allows an admin.
	if _, err := r.svc.DB.Exec(`UPDATE contests SET created_by = NULL WHERE id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}
	code, out = call(creatorUser, "GET", "", h.ListOrganisers, c.ID, 0)
	if code != http.StatusOK || out["can_edit"] != false {
		t.Fatalf("creatorless organiser list: status=%d can_edit=%v", code, out["can_edit"])
	}
	code, out = call(creatorUser, "GET", "", h.OrganiserCandidates, c.ID, 0)
	wantDenied("creatorless organiser candidates", code, out)
	code, out = call(creatorUser, "POST", `{"email":"extra@college.edu"}`, h.AddOrganiser, c.ID, 0)
	wantDenied("creatorless organiser add", code, out)
	code, out = call(creatorUser, "DELETE", "", h.RemoveOrganiser, c.ID, 5)
	wantDenied("creatorless organiser remove", code, out)

	code, out = call(adminUser, "GET", "", h.ListOrganisers, c.ID, 0)
	if code != http.StatusOK || out["can_edit"] != true {
		t.Fatalf("creatorless admin list: status=%d can_edit=%v", code, out["can_edit"])
	}
	code, out = call(adminUser, "GET", "", h.OrganiserCandidates, c.ID, 0)
	if code != http.StatusOK {
		t.Fatalf("creatorless admin candidates: status=%d %v", code, out)
	}
	code, out = call(adminUser, "POST", `{"email":"extra@college.edu"}`, h.AddOrganiser, c.ID, 0)
	if code != http.StatusOK {
		t.Fatalf("creatorless admin add: status=%d %v", code, out)
	}
	code, out = call(adminUser, "DELETE", "", h.RemoveOrganiser, c.ID, 6)
	if code != http.StatusNoContent {
		t.Fatalf("creatorless admin remove: status=%d %v", code, out)
	}
}
