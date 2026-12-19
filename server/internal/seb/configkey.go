// File configkey.go computes SEB Config Keys and expected per-URL request hashes.

package seb

import (
	"crypto/subtle"
	"encoding/base64"
	"sort"
	"strconv"
	"strings"
)

// ConfigKey computes the 64-character lowercase hex SEB Config Key for cfg.
// Keys are sorted case-insensitively to match Windows SEB 3.10.3 and macOS
// SEB 3.7.1 measured in stage 0 (seb-verify.md).
func ConfigKey(cfg Config) (string, error) {
	d, err := buildDict(cfg)
	if err != nil {
		return "", err
	}
	return configKeyFromDict(d), nil
}

// RequestConfigKeyHash returns the expected X-SafeExamBrowser-ConfigKeyHash
// header value for requestURL and configKey: lowercase hex SHA-256 of
// url (without any #fragment) concatenated with configKey.
func RequestConfigKeyHash(requestURL, configKey string) string {
	if i := strings.IndexByte(requestURL, '#'); i >= 0 {
		requestURL = requestURL[:i]
	}
	return sha256Hex(requestURL + configKey)
}

// ExpectedConfigKeyHash computes the expected X-SafeExamBrowser-ConfigKeyHash
// header value for cfg and requestURL.
func ExpectedConfigKeyHash(cfg Config, requestURL string) (string, error) {
	ck, err := ConfigKey(cfg)
	if err != nil {
		return "", err
	}
	return RequestConfigKeyHash(requestURL, ck), nil
}

// MatchConfigKeyHash reports whether gotHeader matches the expected
// X-SafeExamBrowser-ConfigKeyHash value for requestURL and configKey.
func MatchConfigKeyHash(gotHeader, requestURL, configKey string) bool {
	got := strings.ToLower(strings.TrimSpace(gotHeader))
	if got == "" || configKey == "" {
		return false
	}
	want := RequestConfigKeyHash(requestURL, configKey)
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// configKeyFromDict returns the lowercase hex SHA-256 of d serialised as
// SEB-JSON with case-insensitive key ordering, matching cache/sebtest/seb.go.
func configKeyFromDict(d plistDict) string {
	clean := plistDict{}
	for k, v := range d {
		if k != "originatorVersion" {
			clean[k] = v
		}
	}
	var b strings.Builder
	sebJSON(&b, clean)
	return sha256Hex(b.String())
}

func isEmptyDict(v any) bool {
	d, ok := v.(plistDict)
	if !ok {
		return false
	}
	for _, x := range d {
		if !isEmptyDict(x) {
			return false
		}
	}
	return true
}

func sebJSON(b *strings.Builder, v any) {
	switch x := v.(type) {
	case plistDict:
		ks := make([]string, 0, len(x))
		for k, val := range x {
			if !isEmptyDict(val) {
				ks = append(ks, k)
			}
		}
		sort.Slice(ks, func(i, j int) bool {
			li, lj := strings.ToLower(ks[i]), strings.ToLower(ks[j])
			if li != lj {
				return li < lj
			}
			return ks[i] < ks[j]
		})
		b.WriteByte('{')
		for i, k := range ks {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(`"` + k + `":`)
			sebJSON(b, x[k])
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			sebJSON(b, item)
		}
		b.WriteByte(']')
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case int:
		b.WriteString(strconv.Itoa(x))
	case string:
		b.WriteString(`"` + x + `"`)
	case []byte:
		b.WriteString(`"` + base64.StdEncoding.EncodeToString(x) + `"`)
	}
}
