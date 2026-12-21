// File secrets.go generates per-contest SEB secrets and hashes the master code.

package seb

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// ErrMasterCodeLength refuses a custom master code with fewer than
// MasterCodeMinLen alphabet characters or more than MasterCodeMaxLen total bytes.
var ErrMasterCodeLength = errors.New("Master code must have at least 10 characters from A to Z and 2 to 9 (hyphens do not count), and at most 64 characters total.")

// ErrMasterCodeAlphabet refuses a custom master code containing characters
// outside MasterCodeAlphabet and plain hyphens.
var ErrMasterCodeAlphabet = errors.New("Master code can use only uppercase letters and digits 2 to 9 (no 0, 1, I or O); hyphens are optional.")

// GenerateMasterCode returns a random master quit code of MasterCodeLength
// characters drawn from MasterCodeAlphabet without look-alike characters,
// formatted in groups of MasterCodeGroupSize joined by hyphens (V300-8,
// V300-59, V300-95). Because 32 divides 256 evenly, indexing with byte & 0x1f
// has no modulo bias.
func GenerateMasterCode() (string, error) {
	raw := make([]byte, MasterCodeLength)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("seb: read random bytes for master code: %w", err)
	}
	groups := (MasterCodeLength + MasterCodeGroupSize - 1) / MasterCodeGroupSize
	out := make([]byte, 0, MasterCodeLength+groups-1)
	for i, b := range raw {
		if i > 0 && i%MasterCodeGroupSize == 0 {
			out = append(out, '-')
		}
		out = append(out, MasterCodeAlphabet[b&0x1f])
	}
	return string(out), nil
}

// ValidateMasterCode checks that a custom master code uses only characters
// from MasterCodeAlphabet and optional plain hyphens, with at least
// MasterCodeMinLen alphabet characters and at most MasterCodeMaxLen total bytes.
func ValidateMasterCode(code string) error {
	if len(code) > MasterCodeMaxLen {
		return ErrMasterCodeLength
	}
	alpha := 0
	for i := 0; i < len(code); i++ {
		c := code[i]
		if c == '-' {
			continue
		}
		if strings.IndexByte(MasterCodeAlphabet, c) < 0 {
			return ErrMasterCodeAlphabet
		}
		alpha++
	}
	if alpha < MasterCodeMinLen {
		return ErrMasterCodeLength
	}
	return nil
}

// GenerateQuitPath returns QuitPathBytes random bytes encoded as unpadded
// base64url, used as the secret per-contest quit URL path segment (V300-44).
func GenerateQuitPath() (string, error) {
	raw := make([]byte, QuitPathBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("seb: read random bytes for quit path: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// HashQuitPassword returns the lowercase hex SHA-256 digest of masterCode for
// SEB's hashedQuitPassword setting. Both Windows and macOS SEB accept this
// format (stage 0 t4).
func HashQuitPassword(masterCode string) string {
	return sha256Hex(masterCode)
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
