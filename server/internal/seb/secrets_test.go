// File secrets_test.go tests master code generation, quit path generation, and password hashing.

package seb

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestMasterCodeAlphabetAndLength(t *testing.T) {
	if len(MasterCodeAlphabet) != 32 {
		t.Fatalf("MasterCodeAlphabet length = %d, want 32", len(MasterCodeAlphabet))
	}
	if MasterCodeLength != 12 {
		t.Fatalf("MasterCodeLength = %d, want 12", MasterCodeLength)
	}

	// Every character in the alphabet must be unique and exclude look-alikes.
	seenChars := make(map[rune]bool, len(MasterCodeAlphabet))
	for _, r := range MasterCodeAlphabet {
		if seenChars[r] {
			t.Fatalf("duplicate character %q in MasterCodeAlphabet", r)
		}
		seenChars[r] = true
		if strings.ContainsRune("0O1Iilo", r) {
			t.Fatalf("look-alike character %q found in MasterCodeAlphabet", r)
		}
	}

	seenCodes := make(map[string]bool, 64)
	for i := 0; i < 64; i++ {
		code, err := GenerateMasterCode()
		if err != nil {
			t.Fatalf("GenerateMasterCode failed: %v", err)
		}
		groups := strings.Split(code, "-")
		if len(groups) != 3 {
			t.Fatalf("master code %q has %d groups, want 3 groups of 4", code, len(groups))
		}
		for _, g := range groups {
			if len(g) != MasterCodeGroupSize {
				t.Fatalf("master code %q has group %q of len %d, want %d", code, g, len(g), MasterCodeGroupSize)
			}
			for _, r := range g {
				if !seenChars[r] {
					t.Fatalf("master code %q contains character %q outside alphabet", code, r)
				}
			}
		}
		if err := ValidateMasterCode(code); err != nil {
			t.Fatalf("generated master code %q failed validation: %v", code, err)
		}
		if seenCodes[code] {
			t.Fatalf("duplicate master code generated")
		}
		seenCodes[code] = true
	}
}

func TestValidateMasterCode(t *testing.T) {
	valid := []string{
		"23456789AB",
		"2345-6789-AB",
		"K7QM-2XWP-9HTD",
		"K7QM2XWP9HTD4RNA",
		strings.Repeat("A", MasterCodeMaxLen),
	}
	for _, code := range valid {
		if err := ValidateMasterCode(code); err != nil {
			t.Errorf("ValidateMasterCode(%q) = %v, want nil", code, err)
		}
	}

	tooShort := []string{
		"",
		"23456789A",
		"2345-6789-",
		"----------",
		"2345-6789-A",
	}
	for _, code := range tooShort {
		if err := ValidateMasterCode(code); !errors.Is(err, ErrMasterCodeLength) {
			t.Errorf("ValidateMasterCode(%q) = %v, want ErrMasterCodeLength", code, err)
		}
	}

	if err := ValidateMasterCode(strings.Repeat("A", MasterCodeMaxLen+1)); !errors.Is(err, ErrMasterCodeLength) {
		t.Errorf("too long code: %v, want ErrMasterCodeLength", err)
	}

	badAlphabet := []string{
		"234567890A",   // zero
		"234567891A",   // one
		"23456789IA",   // I
		"23456789OA",   // O
		"23456789ab",   // lowercase
		"2345 6789 AB", // space
		"23456789A!",   // punctuation
	}
	for _, code := range badAlphabet {
		if err := ValidateMasterCode(code); !errors.Is(err, ErrMasterCodeAlphabet) {
			t.Errorf("ValidateMasterCode(%q) = %v, want ErrMasterCodeAlphabet", code, err)
		}
	}
}

func TestQuitPathLengthAndEncoding(t *testing.T) {
	wantEncodedLen := base64.RawURLEncoding.EncodedLen(QuitPathBytes)
	seenPaths := make(map[string]bool, 64)
	for i := 0; i < 64; i++ {
		path, err := GenerateQuitPath()
		if err != nil {
			t.Fatalf("GenerateQuitPath failed: %v", err)
		}
		if len(path) != wantEncodedLen {
			t.Fatalf("quit path length = %d, want %d", len(path), wantEncodedLen)
		}
		raw, err := base64.RawURLEncoding.DecodeString(path)
		if err != nil {
			t.Fatalf("quit path %q is not valid raw base64url: %v", path, err)
		}
		if len(raw) != QuitPathBytes {
			t.Fatalf("decoded quit path length = %d bytes, want %d", len(raw), QuitPathBytes)
		}
		if seenPaths[path] {
			t.Fatalf("duplicate quit path generated (V300-44)")
		}
		seenPaths[path] = true
	}
}

func TestHashQuitPassword(t *testing.T) {
	// Verified lowercase hex SHA-256 of the fixture master code.
	got := HashQuitPassword("K7QM2XWP9HTD4RNA")
	const want = "95a0fe2e9d73b96ce44cb8eab840f0154d808440383f5cb598032292b351b3cf"
	if got != want {
		t.Fatalf("HashQuitPassword = %s, want %s", got, want)
	}
	if got != strings.ToLower(got) {
		t.Errorf("HashQuitPassword returned uppercase hex: %s", got)
	}
}
