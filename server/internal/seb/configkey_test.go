// File configkey_test.go tests SEB Config Key and per-URL request hash calculation.

package seb

import (
	"strings"
	"testing"
)

// TestConfigKeyMatchesStage0Vectors verifies configKeyFromDict and
// RequestConfigKeyHash against exact test vectors generated with
// cache/sebtest/seb.go (settings, configKey with ignoreCase=true, and
// sha256Hex) using sebtest/main_test.go's deterministic seed (0x42 x 32).
// seb-verify.md records the live stage 0 t1 output hash (1590d6a7...) without
// that run's random master code and quit path, so these vectors use the
// deterministic seed with sebtest's exact functions.
func TestConfigKeyMatchesStage0Vectors(t *testing.T) {
	cases := []struct {
		name          string
		dict          plistDict
		requestURL    string
		wantConfigKey string
		wantReqHash   string
	}{
		{
			name: "t1-basic",
			dict: plistDict{
				"startURL":                 "http://localhost:8787/t/t1-basic/start?v=7&c=sebtest",
				"sebConfigPurpose":         0,
				"allowQuit":                true,
				"hashedQuitPassword":       "fa23070654478a6061b8850c5d1c1e0142afb495336a1f55c599fdd049b04fbb",
				"quitURL":                  "http://localhost:8787/q/2e16e9df6386aed39efd",
				"quitURLConfirm":           false,
				"sendBrowserExamKey":       true,
				"browserWindowAllowReload": true,
				"URLFilterEnable":          false,
			},
			requestURL:    "http://localhost:8787/t/t1-basic/start?v=7&c=sebtest",
			wantConfigKey: "29aed329923ab10349c01ca0f6524c164ac7b2fe5c75b3ffcc6bad480c9d8b74",
			wantReqHash:   "87fa16dbfcfd72bb9aa3f157e19ebfe4de8d5247141d454fcded18808635ab8a",
		},
		{
			name: "t6-filter",
			dict: plistDict{
				"startURL":                     "http://localhost:8787/t/t6-filter/start?v=7&c=sebtest",
				"sebConfigPurpose":             0,
				"allowQuit":                    true,
				"hashedQuitPassword":           "48c6cb89376a86ee4f29d43473180bc6cbd041b6f865efa50b99e370e3e9f3fc",
				"quitURL":                      "http://localhost:8787/q/6806f66ffee72f28ab50",
				"quitURLConfirm":               false,
				"sendBrowserExamKey":           true,
				"browserWindowAllowReload":     true,
				"URLFilterEnable":              true,
				"URLFilterEnableContentFilter": false,
				"URLFilterRules": []any{
					plistDict{"action": 0, "active": true, "expression": "localhost:8787/t/t6-filter/blocked", "regex": false},
					plistDict{"action": 1, "active": true, "expression": "localhost", "regex": false},
				},
			},
			requestURL:    "http://localhost:8787/t/t6-filter/start?v=7&c=sebtest",
			wantConfigKey: "42c5de629f9959b18a466190e3ba4974b9a21bf84167b750bb6968511c71c0f7",
			wantReqHash:   "514b1dcabff9234ed68ae3c216c832c92604116cdb6d4e09ad34fe583bb3a94d",
		},
		{
			name: "t7-strict",
			dict: plistDict{
				"startURL":                 "http://localhost:8787/t/t7-strict/start?v=7&c=sebtest",
				"sebConfigPurpose":         0,
				"allowQuit":                true,
				"hashedQuitPassword":       "65c400664d1b407464da347a6deaec2002e433a5d9bb7a450519241d2ac199a1",
				"quitURL":                  "http://localhost:8787/q/fb9211417e02d1c4bc64",
				"quitURLConfirm":           false,
				"sendBrowserExamKey":       true,
				"browserWindowAllowReload": true,
				"URLFilterEnable":          false,
				"allowVirtualMachine":      false,
				"allowSpellCheck":          false,
				"allowedDisplaysMaxNumber": 1,
				"enablePrivateClipboard":   true,
				"clipboardPolicy":          2,
				"enableZoomPage":           false,
				"enableZoomText":           false,
			},
			requestURL:    "http://localhost:8787/t/t7-strict/start?v=7&c=sebtest",
			wantConfigKey: "4c221fb8ae88c721e1192ce48c692642af1ebd166bead4c26b0a23471e97fc4a",
			wantReqHash:   "aa7cb2f0309ad450c844962dfcdefe94421ac6d2310ececc9dd8cc227a4fa3b2",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotCK := configKeyFromDict(tc.dict)
			if gotCK != tc.wantConfigKey {
				t.Fatalf("configKeyFromDict = %s, want %s", gotCK, tc.wantConfigKey)
			}
			gotReq := RequestConfigKeyHash(tc.requestURL, gotCK)
			if gotReq != tc.wantReqHash {
				t.Fatalf("RequestConfigKeyHash = %s, want %s", gotReq, tc.wantReqHash)
			}
			if !MatchConfigKeyHash(tc.wantReqHash, tc.requestURL, gotCK) {
				t.Errorf("MatchConfigKeyHash failed on exact lowercase hash")
			}
			if !MatchConfigKeyHash(strings.ToUpper(tc.wantReqHash), tc.requestURL, gotCK) {
				t.Errorf("MatchConfigKeyHash failed on uppercase hex header")
			}
		})
	}
}

func TestConfigKeyForPodiumFixture(t *testing.T) {
	// Cross-checked against cache/sebtest/seb.go configKey(..., true) for the
	// goldenFixtureConfig() dictionary.
	const (
		wantCK      = "e058887ac1db4e8366716926645e639aa3fa67b13f1709e62a5694f5001897c2"
		wantReqHash = "b7bbfc267795b2e49158b3e7618aa6bc7726b7df16e1fd4052970f198fee0e9b"
	)

	cfg := goldenFixtureConfig()
	ck, err := ConfigKey(cfg)
	if err != nil {
		t.Fatalf("ConfigKey failed: %v", err)
	}
	if ck != wantCK {
		t.Fatalf("ConfigKey = %s, want %s", ck, wantCK)
	}

	startURL, err := StartURL(cfg.BaseURL, cfg.ContestSlug, cfg.SettingsVersion)
	if err != nil {
		t.Fatalf("StartURL failed: %v", err)
	}
	reqHash, err := ExpectedConfigKeyHash(cfg, startURL)
	if err != nil {
		t.Fatalf("ExpectedConfigKeyHash failed: %v", err)
	}
	if reqHash != wantReqHash {
		t.Fatalf("ExpectedConfigKeyHash = %s, want %s", reqHash, wantReqHash)
	}

	// Fragment is stripped when hashing the request URL.
	if got := RequestConfigKeyHash(startURL+"#section", ck); got != wantReqHash {
		t.Errorf("fragment was not stripped: got %s, want %s", got, wantReqHash)
	}

	// Empty or wrong header must not match.
	if MatchConfigKeyHash("", startURL, ck) {
		t.Errorf("empty header matched")
	}
	if MatchConfigKeyHash("0000", startURL, ck) {
		t.Errorf("wrong header matched")
	}
	if MatchConfigKeyHash(wantReqHash, startURL, "") {
		t.Errorf("empty configKey matched")
	}

	// Changing settings version changes the Config Key.
	cfg2 := cfg
	cfg2.SettingsVersion = 2
	ck2, err := ConfigKey(cfg2)
	if err != nil {
		t.Fatalf("ConfigKey(v2) failed: %v", err)
	}
	if ck2 == ck {
		t.Errorf("ConfigKey did not change when SettingsVersion changed")
	}
}

func TestConfigKeyIgnoresOriginatorVersionAndEmptyDicts(t *testing.T) {
	base := plistDict{
		"allowQuit": true,
		"startURL":  "https://podium.example/seb/c/login?v=1",
	}
	withIgnored := plistDict{
		"allowQuit":         true,
		"startURL":          "https://podium.example/seb/c/login?v=1",
		"originatorVersion": "SEB_Win_3.10.3",
		"emptyDict":         plistDict{},
		"nestedEmpty":       plistDict{"inner": plistDict{}},
	}
	if got, want := configKeyFromDict(withIgnored), configKeyFromDict(base); got != want {
		t.Fatalf("originatorVersion or empty dicts affected Config Key: got %s, want %s", got, want)
	}
}
