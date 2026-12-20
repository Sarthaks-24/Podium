package seb

import "testing"

func TestVersion(t *testing.T) {
	const mac = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.3 Safari/605.1.15 SEB/3.7.1 SEB/3.5.4 SEB/3.6 SEB/3.6.1 SEB/3.7"
	tests := []struct {
		name, ua, want string
		ok             bool
	}{
		{"macOS first token", mac, "3.7.1", true},
		{"windows", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/124.0 Safari/537.36 SEB/3.10.3", "3.10.3", true},
		{"no token", "Mozilla/5.0 (X11; Linux x86_64) Firefox/130.0", "", false},
		{"empty", "", "", false},
		{"bare prefix", "Mozilla/5.0 SEB/", "", false},
		{"lowercase is not a token", "Mozilla/5.0 seb/3.7.1", "", false},
		{"embedded is not a token", "Mozilla/5.0 XSEB/3.7.1", "", false},
	}
	for _, tt := range tests {
		got, ok := Version(tt.ua)
		if got != tt.want || ok != tt.ok {
			t.Errorf("%s: Version = %q, %v; want %q, %v", tt.name, got, ok, tt.want, tt.ok)
		}
	}
}
