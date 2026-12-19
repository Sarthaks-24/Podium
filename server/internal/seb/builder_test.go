// File builder_test.go tests .seb plist generation, per-OS golden files, and policy invariants.

package seb

import (
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func goldenFixtureConfig() Config {
	return Config{
		BaseURL:         "https://podium.example",
		ContestSlug:     "dsa-midsem",
		SettingsVersion: 1,
		MasterCode:      "K7QM2XWP9HTD4RNA",
		QuitPath:        "qpath-fixed-test-token-for-golden-file-0123",
		Settings:        DefaultSettings(),
	}
}

func TestGoldenPerOS(t *testing.T) {
	cfg := goldenFixtureConfig()

	for _, target := range SupportedOSes {
		t.Run(string(target), func(t *testing.T) {
			// Verify every logical setting has an explicit key mapping for this OS (V300-37).
			for _, setting := range AllLogicalSettings {
				perOS, ok := settingKeyMap[setting]
				if !ok {
					t.Fatalf("logical setting %q has no entry in settingKeyMap", setting)
				}
				mapper, ok := perOS[target]
				if !ok || mapper == nil {
					t.Fatalf("logical setting %q has no key for OS %s", setting, target)
				}
				emitted := mapper(cfg.Settings)
				if len(emitted) == 0 {
					t.Fatalf("logical setting %q emitted no keys for OS %s", setting, target)
				}
			}

			got, err := buildForOS(cfg, target)
			if err != nil {
				t.Fatalf("buildForOS(%s) failed: %v", target, err)
			}

			goldenPath := filepath.Join("testdata", string(target)+".seb")
			want, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatalf("read golden file %s: %v", goldenPath, err)
			}
			want = bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))
			if !bytes.Equal(got, want) {
				t.Fatalf("golden mismatch for %s (%s)\n--- got ---\n%s\n--- want ---\n%s", target, goldenPath, got, want)
			}
		})
	}
}

func TestGoldenCombinedContestFile(t *testing.T) {
	cfg := goldenFixtureConfig()

	got, err := Build(cfg)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	// Plain uncompressed XML plist: not gzipped, no plnd wrapper (V300-36).
	if bytes.HasPrefix(got, []byte{0x1f, 0x8b}) {
		t.Fatalf("output appears gzip-compressed; want plain uncompressed XML")
	}
	if !bytes.HasPrefix(got, []byte("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")) {
		t.Fatalf("output does not start with XML declaration")
	}

	// Well-formed XML check.
	dec := xml.NewDecoder(bytes.NewReader(got))
	for {
		if _, err := dec.Token(); err != nil {
			if err == io.EOF {
				break
			}
			t.Fatalf("built .seb is not valid XML: %v", err)
		}
	}

	// Master code must never appear in plain text inside the file.
	if bytes.Contains(got, []byte(cfg.MasterCode)) {
		t.Fatalf("plain master code leaked into .seb XML")
	}

	goldenPath := filepath.Join("testdata", "contest.seb")
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden file %s: %v", goldenPath, err)
	}
	want = bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))
	if !bytes.Equal(got, want) {
		t.Fatalf("combined golden mismatch (%s)\n--- got ---\n%s\n--- want ---\n%s", goldenPath, got, want)
	}
}

func TestApplyLogicalSettingsFailsWhenOSKeyMissing(t *testing.T) {
	err := applyLogicalSettings(plistDict{}, DefaultSettings(), []OS{"linux"})
	if err == nil {
		t.Fatalf("expected error when logical settings have no mapping for OS linux")
	}
	if !strings.Contains(err.Error(), "has no key for linux") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSpellCheckAndZoomAlwaysOff(t *testing.T) {
	cases := []struct {
		name     string
		settings Settings
	}{
		{"default_strict", DefaultSettings()},
		{"all_relaxed", Settings{
			BlockVM:                false,
			AllowSecondScreen:      true,
			AllowExternalClipboard: true,
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := goldenFixtureConfig()
			cfg.Settings = tc.settings

			d, err := buildDict(cfg)
			if err != nil {
				t.Fatalf("buildDict failed: %v", err)
			}
			for _, key := range []string{"allowSpellCheck", "enableZoomPage", "enableZoomText"} {
				val, ok := d[key]
				if !ok {
					t.Errorf("missing required off-key %q", key)
					continue
				}
				if b, ok := val.(bool); !ok || b {
					t.Errorf("key %q = %v, want false (V300-38)", key, val)
				}
			}

			// Verify per-OS dictionaries also keep spell check and zoom off.
			winDict, err := buildDictForOS(cfg, OSWindows)
			if err != nil {
				t.Fatalf("buildDictForOS(windows) failed: %v", err)
			}
			if winDict["allowSpellCheck"] != false || winDict["enableZoomPage"] != false {
				t.Errorf("Windows spell check or zoom not false: %v", winDict)
			}
			if _, hasMacKey := winDict["enableZoomText"]; hasMacKey {
				t.Errorf("Windows plist should not include macOS-only key enableZoomText")
			}
			if _, hasMacKey := winDict["enablePrivateClipboard"]; hasMacKey {
				t.Errorf("Windows plist should not include macOS-only key enablePrivateClipboard")
			}

			macDict, err := buildDictForOS(cfg, OSMacOS)
			if err != nil {
				t.Fatalf("buildDictForOS(macos) failed: %v", err)
			}
			if macDict["allowSpellCheck"] != false || macDict["enableZoomPage"] != false || macDict["enableZoomText"] != false {
				t.Errorf("macOS spell check or zoom not false: %v", macDict)
			}
			if _, hasWinKey := macDict["clipboardPolicy"]; hasWinKey {
				t.Errorf("macOS plist should not include Windows-only key clipboardPolicy")
			}
		})
	}
}

func TestConfigurableSettingsToggle(t *testing.T) {
	cfg := goldenFixtureConfig()
	cfg.Settings = Settings{
		BlockVM:                false,
		AllowSecondScreen:      true,
		AllowExternalClipboard: true,
	}

	d, err := buildDict(cfg)
	if err != nil {
		t.Fatalf("buildDict failed: %v", err)
	}
	if d["allowVirtualMachine"] != true {
		t.Errorf("allowVirtualMachine = %v, want true", d["allowVirtualMachine"])
	}
	if d["allowedDisplaysMaxNumber"] != 2 {
		t.Errorf("allowedDisplaysMaxNumber = %v, want 2", d["allowedDisplaysMaxNumber"])
	}
	if d["clipboardPolicy"] != 0 {
		t.Errorf("clipboardPolicy = %v, want 0", d["clipboardPolicy"])
	}
	if d["enablePrivateClipboard"] != false {
		t.Errorf("enablePrivateClipboard = %v, want false", d["enablePrivateClipboard"])
	}
}

func TestBaseURLPortStrippedInURLFilter(t *testing.T) {
	cfg := goldenFixtureConfig()
	cfg.BaseURL = "http://localhost:8787/"
	cfg.SettingsVersion = 3

	d, err := buildDict(cfg)
	if err != nil {
		t.Fatalf("buildDict failed: %v", err)
	}
	if got := d["startURL"]; got != "http://localhost:8787/seb/dsa-midsem/login?v=3" {
		t.Errorf("startURL = %v", got)
	}
	if got := d["quitURL"]; got != "http://localhost:8787/seb/quit/"+cfg.QuitPath {
		t.Errorf("quitURL = %v", got)
	}
	rules, ok := d["URLFilterRules"].([]any)
	if !ok || len(rules) != 1 {
		t.Fatalf("URLFilterRules = %#v, want 1 rule", d["URLFilterRules"])
	}
	rule := rules[0].(plistDict)
	if rule["expression"] != "localhost" || rule["action"] != 1 || rule["active"] != true || rule["regex"] != false {
		t.Errorf("unexpected URLFilterRules[0]: %#v", rule)
	}
}

func TestStartURLAndQuitURL(t *testing.T) {
	start, err := StartURL("https://podium.example/", "spring-2026", 4)
	if err != nil {
		t.Fatalf("StartURL failed: %v", err)
	}
	if start != "https://podium.example/seb/spring-2026/login?v=4" {
		t.Errorf("StartURL = %q", start)
	}

	quit, err := QuitURL("https://podium.example/", "abc_123-XYZ")
	if err != nil {
		t.Fatalf("QuitURL failed: %v", err)
	}
	if quit != "https://podium.example/seb/quit/abc_123-XYZ" {
		t.Errorf("QuitURL = %q", quit)
	}
	if _, err := StartURL("https://podium.example/", "spring-2026", 0); err == nil {
		t.Error("StartURL accepted settingsVersion 0, want error")
	}
}

func TestBuildValidationErrors(t *testing.T) {
	bad := []struct {
		name   string
		mutate func(*Config)
	}{
		{"empty_base_url", func(c *Config) { c.BaseURL = "" }},
		{"bad_scheme", func(c *Config) { c.BaseURL = "ftp://podium.example" }},
		{"missing_host", func(c *Config) { c.BaseURL = "https://" }},
		{"query_in_base_url", func(c *Config) { c.BaseURL = "https://podium.example?a=1" }},
		{"fragment_in_base_url", func(c *Config) { c.BaseURL = "https://podium.example#frag" }},
		{"empty_slug", func(c *Config) { c.ContestSlug = "" }},
		{"slash_in_slug", func(c *Config) { c.ContestSlug = "a/b" }},
		{"zero_version", func(c *Config) { c.SettingsVersion = 0 }},
		{"negative_version", func(c *Config) { c.SettingsVersion = -1 }},
		{"empty_master_code", func(c *Config) { c.MasterCode = "" }},
		{"empty_quit_path", func(c *Config) { c.QuitPath = "" }},
		{"slash_in_quit_path", func(c *Config) { c.QuitPath = "a/b" }},
	}

	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			cfg := goldenFixtureConfig()
			tc.mutate(&cfg)
			if _, err := Build(cfg); err == nil {
				t.Errorf("Build succeeded for %s, want error", tc.name)
			}
		})
	}
}
