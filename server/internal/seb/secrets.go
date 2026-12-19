// File secrets.go generates per-contest SEB secrets and hashes the master code.

package seb

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
)

// GenerateMasterCode returns a random master quit code of length MasterCodeLength
// drawn from MasterCodeAlphabet without look-alike characters (V300-8, V300-59).
// Because 32 divides 256 evenly, indexing with byte & 0x1f has no modulo bias.
func GenerateMasterCode() (string, error) {
	raw := make([]byte, MasterCodeLength)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("seb: read random bytes for master code: %w", err)
	}
	out := make([]byte, MasterCodeLength)
	for i, b := range raw {
		out[i] = MasterCodeAlphabet[b&0x1f]
	}
	return string(out), nil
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
