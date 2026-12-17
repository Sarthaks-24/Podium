//go:build sandbox && linux

package judge

import (
	"bytes"
	"context"
	"crypto/rand"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

var (
	cdsBenchDir        = flag.String("cds-dir", JavaCDSDir, "directory containing javac.jsa for Java CDS benchmarks")
	cdsBenchDamagedDir = flag.String("damaged-dir", "", "root-owned directory containing a damaged javac.jsa for B4")
	cdsBenchRepo       = flag.String("repo", "", "directory containing problems/ and tools/loadtest/corpus/ Java files")
	cdsBenchBox        = flag.Int("box", 91, "isolate box id for Java CDS benchmarks")
	cdsBenchReps       = flag.Int("reps", 23, "total alternating compiles per arm in TestJavaCDSSingle")
	cdsBenchDrop       = flag.Int("drop", 3, "initial warmup compiles dropped per arm in TestJavaCDSSingle")
)

func cdsBenchRunner(t *testing.T) *Runner {
	t.Helper()
	path := os.Getenv("PODIUM_ISOLATE_PATH")
	if path == "" {
		path = "/usr/bin/isolate"
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("isolate not found at %s: %v", path, err)
	}
	r := &Runner{Iso: Isolate{Path: path}}
	if err := r.Iso.Cleanup(context.Background(), *cdsBenchBox); err != nil {
		t.Fatalf("cleanup box %d: %v", *cdsBenchBox, err)
	}
	return r
}

func requireCDSArchive(t *testing.T) string {
	t.Helper()
	dir := *cdsBenchDir
	if _, err := os.Stat(filepath.Join(dir, javaCDSFile)); err != nil {
		t.Fatalf("Java class archive missing at %s: %v (run sudo podium-judge cds build)", dir, err)
	}
	return dir
}

// collectJavaCases returns every .java file under problems/ and
// tools/loadtest/corpus/ inside repo, plus the assembled array-sum source and
// the embedded CDS training program.
func collectJavaCases(t *testing.T, repo string) map[string][]byte {
	t.Helper()
	cases := map[string][]byte{
		"embedded/cds_training.java": javaCDSTrainingSource,
	}
	if repo == "" {
		return cases
	}
	for _, sub := range []string{"problems", filepath.Join("tools", "loadtest", "corpus")} {
		root := filepath.Join(repo, sub)
		if _, err := os.Stat(root); err != nil {
			continue
		}
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || filepath.Ext(p) != ".java" {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(repo, p)
			cases[filepath.ToSlash(rel)] = b
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	// array-sum splits its Java source into top, starter and bottom fragments.
	var parts [][]byte
	for _, name := range []string{"top.java", "starter.java", "bottom.java"} {
		b, err := os.ReadFile(filepath.Join(repo, "problems", "array-sum", name))
		if err != nil {
			parts = nil
			break
		}
		parts = append(parts, b)
	}
	if len(parts) == 3 {
		cases["problems/array-sum/assembled.java"] = bytes.Join(parts, []byte("\n"))
	}
	return cases
}

func readClassFiles(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir %s: %v", dir, err)
	}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".class" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		out[e.Name()] = b
	}
	return out
}

// TestJavaCDSBytes (B2) proves javac emits byte-identical .class files with
// and without the Java class archive across every Java file in the corpus.
func TestJavaCDSBytes(t *testing.T) {
	dir := requireCDSArchive(t)
	r := cdsBenchRunner(t)
	ctx := context.Background()
	lang := Languages["java21"]

	cases := collectJavaCases(t, *cdsBenchRepo)
	names := make([]string, 0, len(cases))
	for k := range cases {
		names = append(names, k)
	}
	sort.Strings(names)

	compiled := 0
	for _, name := range names {
		src := cases[name]
		offDir := t.TempDir()
		onDir := t.TempDir()

		r.SetJavaCDS("")
		_, offRes, err := r.Compile(ctx, *cdsBenchBox, lang, src, offDir)
		if err != nil {
			t.Fatalf("%s off compile error: %v", name, err)
		}
		r.SetJavaCDS(dir)
		_, onRes, err := r.Compile(ctx, *cdsBenchBox, lang, src, onDir)
		if err != nil {
			t.Fatalf("%s on compile error: %v", name, err)
		}
		if offRes.Verdict != onRes.Verdict {
			t.Fatalf("%s verdict mismatch: off=%s on=%s", name, offRes.Verdict, onRes.Verdict)
		}
		if offRes.Verdict != OK {
			t.Logf("%s: both arms returned %s", name, offRes.Verdict)
			continue
		}
		offClasses := readClassFiles(t, offDir)
		onClasses := readClassFiles(t, onDir)
		if len(offClasses) != len(onClasses) {
			t.Fatalf("%s class file count mismatch: off=%d on=%d", name, len(offClasses), len(onClasses))
		}
		if len(offClasses) == 0 {
			t.Logf("%s: both arms compiled with 0 class files", name)
			continue
		}
		compiled++
		for cls, want := range offClasses {
			got, ok := onClasses[cls]
			if !ok {
				t.Fatalf("%s missing class file %s with CDS on", name, cls)
			}
			if !bytes.Equal(want, got) {
				t.Fatalf("%s %s differs between CDS off (%d bytes) and CDS on (%d bytes)", name, cls, len(want), len(got))
			}
		}
		t.Logf("%s: %d class file(s) byte-identical", name, len(offClasses))
	}
	if compiled == 0 {
		t.Fatal("no Java file compiled cleanly")
	}
	t.Logf("B2 passed: %d compiling files checked, all .class files byte-identical", compiled)
}

func medianMs(vals []float64) float64 {
	s := slices.Clone(vals)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// p95Ms returns the 19th sorted value for n=20 (generalized as index ceil(0.95*n)-1).
func p95Ms(vals []float64) float64 {
	s := slices.Clone(vals)
	sort.Float64s(s)
	idx := (95*len(s) + 99) / 100
	if idx < 1 {
		idx = 1
	}
	if idx > len(s) {
		idx = len(s)
	}
	return s[idx-1]
}

// TestJavaCDSSingle (B3 single) measures alternating Java compiles inside
// isolate with CDS off vs on, reporting median, p95 and peak CgMemKB.
func TestJavaCDSSingle(t *testing.T) {
	dir := requireCDSArchive(t)
	r := cdsBenchRunner(t)
	ctx := context.Background()
	lang := Languages["java21"]

	src := javaCDSTrainingSource
	if *cdsBenchRepo != "" {
		p := filepath.Join(*cdsBenchRepo, "problems", "average-speed", "solution.java")
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		src = b
	}

	reps := *cdsBenchReps
	drop := *cdsBenchDrop
	if reps <= drop {
		t.Fatalf("reps (%d) must be greater than drop (%d)", reps, drop)
	}

	var offAll, onAll []float64
	var offPeakKB, onPeakKB int
	for i := 0; i < reps; i++ {
		r.SetJavaCDS("")
		_, offRes, err := r.Compile(ctx, *cdsBenchBox, lang, src, t.TempDir())
		if err != nil || offRes.Verdict != OK {
			t.Fatalf("off run %d failed: verdict=%s err=%v out=%s", i, offRes.Verdict, err, offRes.Output)
		}
		offAll = append(offAll, float64(offRes.Wall)/float64(time.Millisecond))
		if i >= drop && offRes.CgMemKB > offPeakKB {
			offPeakKB = offRes.CgMemKB
		}

		r.SetJavaCDS(dir)
		_, onRes, err := r.Compile(ctx, *cdsBenchBox, lang, src, t.TempDir())
		if err != nil || onRes.Verdict != OK {
			t.Fatalf("on run %d failed: verdict=%s err=%v out=%s", i, onRes.Verdict, err, onRes.Output)
		}
		onAll = append(onAll, float64(onRes.Wall)/float64(time.Millisecond))
		if i >= drop && onRes.CgMemKB > onPeakKB {
			onPeakKB = onRes.CgMemKB
		}
	}

	offKept := offAll[drop:]
	onKept := onAll[drop:]
	offMed, onMed := medianMs(offKept), medianMs(onKept)
	offP95, onP95 := p95Ms(offKept), p95Ms(onKept)
	gainPct := (offMed - onMed) / offMed * 100

	fmt.Printf("CDS_SINGLE off_kept_ms=%v\n", offKept)
	fmt.Printf("CDS_SINGLE on_kept_ms=%v\n", onKept)
	fmt.Printf("CDS_SINGLE off_median_ms=%.2f off_p95_ms=%.2f off_peak_cgmem_kb=%d\n", offMed, offP95, offPeakKB)
	fmt.Printf("CDS_SINGLE on_median_ms=%.2f on_p95_ms=%.2f on_peak_cgmem_kb=%d\n", onMed, onP95, onPeakKB)
	fmt.Printf("CDS_SINGLE median_gain_pct=%.2f\n", gainPct)

	const maxCgMemKB = 400 * 1024
	if onPeakKB > maxCgMemKB {
		t.Fatalf("CDS on peak CgMemKB %d exceeds 400 MB (%d KiB) limit", onPeakKB, maxCgMemKB)
	}
}

// TestJavaCDSDamagedFallback (B4) bypasses the start probe by calling
// SetJavaCDS directly on a damaged archive and proves javac still compiles
// cleanly with no cds warning line in the student compile output.
func TestJavaCDSDamagedFallback(t *testing.T) {
	r := cdsBenchRunner(t)
	ctx := context.Background()
	lang := Languages["java21"]

	badDir := *cdsBenchDamagedDir
	if badDir == "" {
		var err error
		badDir, err = os.MkdirTemp("", "podium-cds-bad-*")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(badDir)
		if err := os.Chmod(badDir, 0o755); err != nil {
			t.Fatal(err)
		}
		junk := make([]byte, 4096)
		if _, err := rand.Read(junk); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(badDir, javaCDSFile), junk, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	r.SetJavaCDS(badDir)
	outDir := t.TempDir()
	_, res, err := r.Compile(ctx, *cdsBenchBox, lang, javaCDSTrainingSource, outDir)
	if err != nil {
		t.Fatalf("compile with damaged archive: %v", err)
	}
	if res.Verdict != OK {
		t.Fatalf("verdict = %s, want OK (output: %q)", res.Verdict, res.Output)
	}
	if strings.Contains(strings.ToLower(res.Output), "cds") {
		t.Fatalf("student compile output leaked a cds line: %q", res.Output)
	}
	if len(readClassFiles(t, outDir)) == 0 {
		t.Fatal("damaged archive fallback produced no .class files")
	}
	t.Logf("B4 direct-bypass passed: compiled OK with damaged archive, output=%q", res.Output)
}
