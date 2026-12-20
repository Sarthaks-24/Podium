package seb

import (
	"regexp"
	"testing"
)

func TestGeneratePINFormats(t *testing.T) {
	cases := map[string]string{
		"":         `^[0-9]{6}$`,
		PINDigits:  `^[0-9]{6}$`,
		PINLetters: `^[A-Z]{6}$`,
		PINMixed:   `^[2-9A-Z]{6}$`,
	}
	for format, re := range cases {
		for i := 0; i < 50; i++ {
			p, err := GeneratePIN(format)
			if err != nil || !regexp.MustCompile(re).MatchString(p) {
				t.Fatalf("format %q gave %q, %v", format, p, err)
			}
		}
	}
	if _, err := GeneratePIN("emoji"); err == nil {
		t.Fatal("unknown format accepted")
	}
	if !ValidPINFormat(PINMixed) || ValidPINFormat("") {
		t.Fatal("ValidPINFormat wrong")
	}
}
