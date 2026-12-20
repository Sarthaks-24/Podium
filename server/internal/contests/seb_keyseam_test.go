package contests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestOnlyOneFunctionComputesTheExpectedConfigKey keeps the v3.1.0 seam
// (V300-84): outside the seb package, only ExpectedSEBConfigKey calls
// seb.ConfigKey, so a per-student key changes one function.
func TestOnlyOneFunctionComputesTheExpectedConfigKey(t *testing.T) {
	var hits []string
	err := filepath.Walk("..", func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		if strings.HasPrefix(filepath.ToSlash(p), "../seb/") {
			return nil
		}
		b, _ := os.ReadFile(p)
		for _, name := range []string{"seb.ConfigKey(", "seb.ExpectedConfigKeyHash("} {
			if strings.Contains(string(b), name) {
				hits = append(hits, filepath.ToSlash(p)+" "+name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || !strings.HasPrefix(hits[0], "../contests/seb_file.go") {
		t.Fatalf("expected key computed in seb_file.go only, got %v", hits)
	}
}
