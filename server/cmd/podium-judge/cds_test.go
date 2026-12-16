package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Sarthaks-24/podium/internal/judge"
)

func cdsDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "javac.jsa"), []byte("jsa"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestUseJavaCDS(t *testing.T) {
	good := func(context.Context, int) (bool, string, error) { return true, "", nil }
	cases := []struct {
		name   string
		dir    func(*testing.T) string
		uid    int
		probe  probeFunc
		want   string
		inLine string
		unix   bool
	}{
		{"probe passes", cdsDir, os.Getuid(), good, "dir", "Java CDS on", false},
		{"missing file", func(t *testing.T) string { return t.TempDir() }, os.Getuid(), good, "", "Java CDS off: archive unusable, run sudo podium-judge cds build", false},
		{"wrong owner", cdsDir, os.Getuid() + 1, good, "", "Java CDS off: archive unusable, run sudo podium-judge cds build", true},
		{"probe rejects archive", cdsDir, os.Getuid(), func(context.Context, int) (bool, string, error) { return false, "Unable to map shared spaces", nil }, "", "Java CDS off: archive unusable, run sudo podium-judge cds build", false},
		{"probe error", cdsDir, os.Getuid(), func(context.Context, int) (bool, string, error) { return false, "", errors.New("box busy") }, "", "Java CDS off: archive unusable, run sudo podium-judge cds build", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.unix && runtime.GOOS == "windows" {
				t.Skip("owner checks need Unix")
			}
			var logs bytes.Buffer
			log := slog.New(slog.NewTextHandler(&logs, nil))
			r := &judge.Runner{}
			dir := c.dir(t)
			useJavaCDS(context.Background(), r, dir, c.uid, 0, c.probe, log)
			want := c.want
			if want == "dir" {
				want = dir
			}
			if r.JavaCDS() != want {
				t.Errorf("runner JavaCDS = %q, want %q", r.JavaCDS(), want)
			}
			if !strings.Contains(logs.String(), c.inLine) {
				t.Errorf("log %q does not contain %q", logs.String(), c.inLine)
			}
		})
	}
}

func TestCDSBuildNeedsRootAndAVerb(t *testing.T) {
	if err := cds(nil); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("no verb: %v", err)
	}
	if os.Geteuid() != 0 {
		if err := cds([]string{"build", "-dir", t.TempDir()}); err == nil || !strings.Contains(err.Error(), "must run as root") {
			t.Errorf("not root: %v", err)
		}
	}
}
