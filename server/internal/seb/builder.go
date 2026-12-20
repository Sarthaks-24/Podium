// File builder.go builds plain uncompressed XML .seb contest files using per-OS key mappings.

package seb

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// OS identifies a target operating system supported by SEB mode (V300-4).
type OS string

const (
	// OSWindows is Safe Exam Browser for Windows.
	OSWindows OS = "windows"
	// OSMacOS is Safe Exam Browser for macOS.
	OSMacOS OS = "macos"
)

// SupportedOSes lists every OS that every logical setting must map to (V300-37).
var SupportedOSes = []OS{OSWindows, OSMacOS}

// LogicalSetting names one conceptual SEB policy independent of OS key names (V300-37).
type LogicalSetting string

const (
	// SettingBlockVM controls whether SEB blocks virtual machines.
	SettingBlockVM LogicalSetting = "block_vm"
	// SettingSecondScreen controls whether SEB permits a second display.
	SettingSecondScreen LogicalSetting = "second_screen"
	// SettingClipboard controls whether SEB isolates the clipboard from other apps.
	SettingClipboard LogicalSetting = "clipboard"
	// SettingSpellCheck controls browser spell checking (always written off, V300-38).
	SettingSpellCheck LogicalSetting = "spell_check"
	// SettingZoom controls page and text zoom (always written off, V300-38).
	SettingZoom LogicalSetting = "zoom"
)

// AllLogicalSettings lists every logical setting applied to a contest .seb file.
var AllLogicalSettings = []LogicalSetting{
	SettingBlockVM,
	SettingSecondScreen,
	SettingClipboard,
	SettingSpellCheck,
	SettingZoom,
}

// Settings holds the organiser-configurable SEB options for a contest.
// Spell check and zoom are always written off and are not configurable (V300-38).
type Settings struct {
	BlockVM                bool `json:"block_vm"`
	AllowSecondScreen      bool `json:"allow_second_screen"`
	AllowExternalClipboard bool `json:"allow_external_clipboard"`
	// ExitPINFormat is digits, letters or mixed. It does not change the file.
	ExitPINFormat string `json:"exit_pin_format"`
}

// DefaultSettings returns the default SEB settings for a new contest:
// virtual machines blocked, one screen only, and private clipboard.
func DefaultSettings() Settings {
	return Settings{
		BlockVM:                true,
		AllowSecondScreen:      false,
		AllowExternalClipboard: false,
		ExitPINFormat:          PINDigits,
	}
}

// Config holds all inputs needed to build one contest .seb file and compute
// its Config Key.
type Config struct {
	BaseURL         string
	ContestSlug     string
	SettingsVersion int
	MasterCode      string
	QuitPath        string
	Settings        Settings
}

// plistDict is one SEB settings dictionary. Values are bool, int, string,
// []byte, []any or plistDict, matching the plist types SEB uses.
type plistDict = map[string]any

type osKeyMapper func(Settings) plistDict

// settingKeyMap maps each logical setting to each OS's own SEB plist keys (V300-37).
// Key names were verified against SEB 3.10.3 (Windows) and SEB 3.7.1 (macOS) in stage 0.
var settingKeyMap = map[LogicalSetting]map[OS]osKeyMapper{
	SettingBlockVM: {
		OSWindows: func(s Settings) plistDict {
			return plistDict{"allowVirtualMachine": !s.BlockVM}
		},
		OSMacOS: func(s Settings) plistDict {
			return plistDict{"allowVirtualMachine": !s.BlockVM}
		},
	},
	SettingSecondScreen: {
		OSWindows: func(s Settings) plistDict {
			return plistDict{"allowedDisplaysMaxNumber": displayLimit(s)}
		},
		OSMacOS: func(s Settings) plistDict {
			return plistDict{"allowedDisplaysMaxNumber": displayLimit(s)}
		},
	},
	SettingClipboard: {
		// Windows reads clipboardPolicy (2 = private, 0 = allow); macOS reads enablePrivateClipboard.
		OSWindows: func(s Settings) plistDict {
			return plistDict{"clipboardPolicy": windowsClipboardPolicy(s)}
		},
		OSMacOS: func(s Settings) plistDict {
			return plistDict{"enablePrivateClipboard": !s.AllowExternalClipboard}
		},
	},
	// Spell check and zoom are always written off on every OS (V300-38).
	SettingSpellCheck: {
		OSWindows: func(Settings) plistDict {
			return plistDict{"allowSpellCheck": false}
		},
		OSMacOS: func(Settings) plistDict {
			return plistDict{"allowSpellCheck": false}
		},
	},
	SettingZoom: {
		// Windows reads enableZoomPage; macOS reads enableZoomPage and enableZoomText.
		OSWindows: func(Settings) plistDict {
			return plistDict{"enableZoomPage": false}
		},
		OSMacOS: func(Settings) plistDict {
			return plistDict{"enableZoomPage": false, "enableZoomText": false}
		},
	},
}

func displayLimit(s Settings) int {
	if s.AllowSecondScreen {
		return 2
	}
	return 1
}

func windowsClipboardPolicy(s Settings) int {
	if s.AllowExternalClipboard {
		return 0
	}
	return 2
}

// StartURL returns the contest's SEB start URL with its slug and settings version.
func StartURL(baseURL, contestSlug string, settingsVersion int) (string, error) {
	base, _, err := normalizeBaseURL(baseURL)
	if err != nil {
		return "", err
	}
	if err := validateSlug(contestSlug); err != nil {
		return "", err
	}
	if settingsVersion < 1 {
		return "", errors.New("seb: settings version must be at least 1")
	}
	return base + "/seb/" + url.PathEscape(contestSlug) + "/login?v=" + strconv.Itoa(settingsVersion), nil
}

// QuitURL returns the contest's secret quit URL built from baseURL and quitPath.
func QuitURL(baseURL, quitPath string) (string, error) {
	base, _, err := normalizeBaseURL(baseURL)
	if err != nil {
		return "", err
	}
	if err := validateQuitPath(quitPath); err != nil {
		return "", err
	}
	return base + "/seb/quit/" + quitPath, nil
}

// Build renders the contest's .seb file as a plain uncompressed Apple XML
// property list (V300-36) carrying the keys for every supported OS (V300-37).
func Build(cfg Config) ([]byte, error) {
	d, err := buildDict(cfg)
	if err != nil {
		return nil, err
	}
	return plistXML(d), nil
}

// buildForOS renders the .seb XML plist with only the target OS's key names.
func buildForOS(cfg Config, target OS) ([]byte, error) {
	d, err := buildDictForOS(cfg, target)
	if err != nil {
		return nil, err
	}
	return plistXML(d), nil
}

func buildDict(cfg Config) (plistDict, error) {
	d, err := baseDict(cfg)
	if err != nil {
		return nil, err
	}
	if err := applyLogicalSettings(d, cfg.Settings, SupportedOSes); err != nil {
		return nil, err
	}
	return d, nil
}

func buildDictForOS(cfg Config, target OS) (plistDict, error) {
	d, err := baseDict(cfg)
	if err != nil {
		return nil, err
	}
	if err := applyLogicalSettings(d, cfg.Settings, []OS{target}); err != nil {
		return nil, err
	}
	return d, nil
}

func baseDict(cfg Config) (plistDict, error) {
	base, hostname, err := normalizeBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	if err := validateSlug(cfg.ContestSlug); err != nil {
		return nil, err
	}
	if cfg.SettingsVersion < 1 {
		return nil, errors.New("seb: settings version must be at least 1")
	}
	if cfg.MasterCode == "" {
		return nil, errors.New("seb: master code is required")
	}
	if err := validateQuitPath(cfg.QuitPath); err != nil {
		return nil, err
	}

	startURL := base + "/seb/" + url.PathEscape(cfg.ContestSlug) + "/login?v=" + strconv.Itoa(cfg.SettingsVersion)
	quitURL := base + "/seb/quit/" + cfg.QuitPath

	return plistDict{
		"startURL":                     startURL,
		"sebConfigPurpose":             0,
		"allowQuit":                    true,
		"hashedQuitPassword":           HashQuitPassword(cfg.MasterCode),
		"quitURL":                      quitURL,
		"quitURLConfirm":               true,
		"sendBrowserExamKey":           true,
		"browserWindowAllowReload":     true,
		"URLFilterEnable":              true,
		"URLFilterEnableContentFilter": false,
		"URLFilterRules": []any{
			plistDict{
				"action":     1,
				"active":     true,
				"expression": hostname,
				"regex":      false,
			},
		},
	}, nil
}

func applyLogicalSettings(d plistDict, s Settings, targetOSes []OS) error {
	for _, setting := range AllLogicalSettings {
		perOS, ok := settingKeyMap[setting]
		if !ok {
			return fmt.Errorf("seb: logical setting %q has no OS key mapping", setting)
		}
		for _, target := range targetOSes {
			mapper, ok := perOS[target]
			if !ok || mapper == nil {
				return fmt.Errorf("seb: logical setting %q has no key for %s", setting, target)
			}
			kv := mapper(s)
			if len(kv) == 0 {
				return fmt.Errorf("seb: logical setting %q emitted no keys for %s", setting, target)
			}
			for k, v := range kv {
				if prev, exists := d[k]; exists && prev != v {
					return fmt.Errorf("seb: conflicting values for key %q across OSes", k)
				}
				d[k] = v
			}
		}
	}
	return nil
}

func normalizeBaseURL(raw string) (string, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", errors.New("seb: base URL is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", "", fmt.Errorf("seb: parse base URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", "", fmt.Errorf("seb: base URL scheme must be http or https, got %q", u.Scheme)
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", "", errors.New("seb: base URL must include a host")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", "", errors.New("seb: base URL must not include credentials, query or fragment")
	}
	base := strings.TrimRight(u.String(), "/")
	return base, u.Hostname(), nil
}

func validateSlug(slug string) error {
	if slug == "" || strings.TrimSpace(slug) != slug {
		return errors.New("seb: contest slug is required")
	}
	if strings.ContainsAny(slug, "/\\?# \t\r\n") {
		return fmt.Errorf("seb: invalid contest slug %q", slug)
	}
	return nil
}

func validateQuitPath(quitPath string) error {
	if quitPath == "" || strings.TrimSpace(quitPath) != quitPath {
		return errors.New("seb: quit path is required")
	}
	if strings.ContainsAny(quitPath, "/\\?# \t\r\n") {
		return errors.New("seb: quit path must be a single path segment")
	}
	return nil
}

// plistXML writes d as a plain uncompressed Apple XML property list.
func plistXML(d plistDict) []byte {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0">` + "\n")
	writePlist(&b, d, 0)
	b.WriteString("</plist>\n")
	return b.Bytes()
}

func writePlist(b *bytes.Buffer, v any, depth int) {
	ind := strings.Repeat("\t", depth)
	switch x := v.(type) {
	case plistDict:
		b.WriteString(ind + "<dict>\n")
		ks := make([]string, 0, len(x))
		for k := range x {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			b.WriteString(ind + "\t<key>")
			_ = xml.EscapeText(b, []byte(k))
			b.WriteString("</key>\n")
			writePlist(b, x[k], depth+1)
		}
		b.WriteString(ind + "</dict>\n")
	case []any:
		b.WriteString(ind + "<array>\n")
		for _, item := range x {
			writePlist(b, item, depth+1)
		}
		b.WriteString(ind + "</array>\n")
	case bool:
		if x {
			b.WriteString(ind + "<true/>\n")
		} else {
			b.WriteString(ind + "<false/>\n")
		}
	case int:
		b.WriteString(ind + "<integer>" + strconv.Itoa(x) + "</integer>\n")
	case string:
		b.WriteString(ind + "<string>")
		_ = xml.EscapeText(b, []byte(x))
		b.WriteString("</string>\n")
	case []byte:
		b.WriteString(ind + "<data>" + base64.StdEncoding.EncodeToString(x) + "</data>\n")
	}
}
