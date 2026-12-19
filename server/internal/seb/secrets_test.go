// File secrets_test.go tests master code generation, quit path generation, and password hashing.

package seb

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestMasterCodeAlphabetAndLength(t *testing.T) {
	if len(MasterCodeAlphabet) != 32 {
		t.Fatalf("MasterCodeAlphabet length = %d, want 32", len(MasterCodeAlphabet))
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
		if len(code) != MasterCodeLength {
			t.Fatalf("master code length = %d, want %d", len(code), MasterCodeLength)
		}
		for _, r := range code {
			if !seenChars[r] {
				t.Fatalf("master code %q contains character %q outside alphabet", code, r)
			}
		}
		if seenCodes[code] {
			t.Fatalf("duplicate master code generated")
		}
		seenCodes[code] = true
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
