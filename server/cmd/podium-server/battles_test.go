package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/config"
	"github.com/Sarthaks-24/podium/internal/db"
)

// The server builds with the battle routes mounted and the battle sweep
// scheduled every 10 seconds, and a sweep over an empty database succeeds.
func TestBootMountsBattleRoutesAndSweep(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	database, err := db.Open(ctx, filepath.Join(dir, "podium.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := db.Migrate(ctx, database); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Server{OwnerEmail: "owner@college.edu", Mode: config.ModeTesting, BaseURL: "http://localhost",
		TestsDir: filepath.Join(dir, "tests"), SessionSecret: []byte("0123456789abcdef0123456789abcdef")}
	svc, err := newServices(ctx, cfg, database, log)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, task := range svc.tasks() {
		if task.Name == "battle sweep" {
			found = true
			if task.Every != 10*time.Second {
				t.Errorf("battle sweep every %v, want 10s", task.Every)
			}
			task.Run(ctx)
		}
	}
	if !found {
		t.Error("no battle sweep among the background tasks")
	}
	h := svc.handler(cfg, nil)
	// A mounted route is refused for a signed-out caller; an unknown one is
	// not found.
	get := func(method, path string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, nil)
		req.Host = "localhost"
		req.Header.Set("Origin", cfg.BaseURL)
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	base := get("GET", "/api/battles/no-such-route")
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/battles/rooms"}, {"GET", "/api/battles/rooms/ABCD"}, {"POST", "/api/admin/battles/1/end"},
	} {
		if code := get(c.method, c.path); code == base || code == http.StatusOK {
			t.Errorf("%s %s: %d, looks unmounted (unknown route gives %d)", c.method, c.path, code, base)
		}
	}
}
