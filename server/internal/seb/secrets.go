// File secrets.go generates per-contest SEB secrets and hashes the master code.

package seb

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
)

const (
	// 32 uppercase alphanumeric characters omitting look-alikes (0, O, 1, I).
	// Because 32 divides 256 evenly, indexing with byte & 0x1f has no modulo bias.
	masterCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	masterCodeLength   = 16
	quitPathBytes      = 32
)

// GenerateMasterCode returns a random 16-character master quit code drawn
// from a 32-character alphabet without look-alike characters (V300-8).
func GenerateMasterCode() (string, error) {
	raw := make([]byte, masterCodeLength)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("seb: read random bytes for master code: %w", err)
	}
	out := make([]byte, masterCodeLength)
	for i, b := range raw {
		out[i] = masterCodeAlphabet[b&0x1f]
	}
	return string(out), nil
}

// GenerateQuitPath returns 32 random bytes encoded as unpadded base64url,
// used as the secret per-contest quit URL path segment (V300-44).
func GenerateQuitPath() (string, error) {
	raw := make([]byte, quitPathBytes)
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
