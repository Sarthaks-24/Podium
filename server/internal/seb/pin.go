// File pin.go makes the per-student exit PIN and names its three formats.

package seb

import (
	"crypto/rand"
	"fmt"
	"math/big"
)

// Exit PIN formats an organiser can pick (stage D). Digits is the default.
const (
	PINDigits  = "digits"
	PINLetters = "letters"
	PINMixed   = "mixed"

	// PINLength is the length of every exit PIN.
	PINLength = 6
)

// Alphabets leave out look-alike characters (0 O 1 I L) so a PIN read out
// across a room is typed right the first time.
const (
	pinDigitAlphabet  = "0123456789"
	pinLetterAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ"
	pinMixedAlphabet  = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
)

// ValidPINFormat reports whether f is one of the three formats.
func ValidPINFormat(f string) bool { return f == PINDigits || f == PINLetters || f == PINMixed }

// GeneratePIN returns a random PIN of PINLength characters in format. An empty
// format means digits.
func GeneratePIN(format string) (string, error) {
	var alphabet string
	switch format {
	case "", PINDigits:
		alphabet = pinDigitAlphabet
	case PINLetters:
		alphabet = pinLetterAlphabet
	case PINMixed:
		alphabet = pinMixedAlphabet
	default:
		return "", fmt.Errorf("seb: unknown exit PIN format %q", format)
	}
	n := big.NewInt(int64(len(alphabet)))
	out := make([]byte, PINLength)
	for i := range out {
		k, err := rand.Int(rand.Reader, n)
		if err != nil {
			return "", fmt.Errorf("seb: read random bytes for exit PIN: %w", err)
		}
		out[i] = alphabet[k.Int64()]
	}
	return string(out), nil
}
