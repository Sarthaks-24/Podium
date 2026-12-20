// File useragent.go reads the SEB token from a user agent (V300-39).

package seb

import "strings"

// Version returns the version of the first "SEB/" token in userAgent and
// whether any token exists. macOS SEB sends several tokens ("SEB/3.7.1
// SEB/3.5.4 ..."), and only the first is right. The user agent alone never
// grants or blocks anything; it only tells the login page which screen to show.
func Version(userAgent string) (string, bool) {
	for _, f := range strings.Fields(userAgent) {
		if v, ok := strings.CutPrefix(f, "SEB/"); ok && v != "" {
			return v, true
		}
	}
	return "", false
}
