package judge

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestCompileCommandUsesJavaCDSOnlyWhenSet(t *testing.T) {
	r := &Runner{}
	java := Languages["java21"]
	orig := slices.Clone(java.Compile)
	args, dirs := r.compileCommand(java)
	if !slices.Equal(args, java.Compile) || !slices.Equal(dirs, java.Dirs) {
		t.Fatalf("off: %v %v", args, dirs)
	}

	r.SetJavaCDS("/cds")
	args, dirs = r.compileCommand(java)
	shareFlag := "-J-XX:SharedArchiveFile=/cds/javac.jsa"
	idx := slices.Index(args, shareFlag)
	srcIdx := slices.Index(args, "Main.java")
	if idx < 0 || idx >= srcIdx {
		t.Fatalf("on: missing %s before Main.java in %v", shareFlag, args)
	}
	for _, f := range javaCDSLogOffFlags {
		fi := slices.Index(args, f)
		if fi < 0 || fi >= srcIdx {
			t.Errorf("on: missing %s before Main.java in %v", f, args)
		}
	}
	if !slices.Contains(dirs, "/cds:maybe:noexec") {
		t.Errorf("on: dirs %v lack the CDS directory", dirs)
	}
	if !slices.Equal(Languages["java21"].Compile, orig) {
		t.Error("the language table was mutated")
	}

	// C++, checkers, Python and Node never get Java CDS.
	for _, l := range []Language{Languages["cpp17"], CheckerLanguage(), Languages["python3"], Languages["node22"]} {
		a, d := r.compileCommand(l)
		if !slices.Equal(a, l.Compile) || !slices.Equal(d, l.Dirs) {
			t.Errorf("%s: got %v %v, want unchanged", l.ID, a, d)
		}
	}

	r.SetJavaCDS("")
	a, d := r.compileCommand(java)
	if !slices.Equal(a, java.Compile) || !slices.Equal(d, java.Dirs) {
		t.Errorf("after SetJavaCDS(\"\"): %v %v", a, d)
	}
}

// BuildJavaCDS, ProbeJavaCDS and compileCommand all read the same JVM flags
// slice so build-time and runtime heap/GC ergonomics cannot drift (V227-48).
func TestJavaCDSAllPathsShareJVMFlags(t *testing.T) {
	java := Languages["java21"]
	r := &Runner{}
	r.SetJavaCDS("/cds")
	compileArgs, _ := r.compileCommand(java)
	buildArgs := JavaCDSBuildArgs(java, "/cds/javac.jsa", "/tmp/Main.java")
	probeArgs := javaCDSProbeArgs(compileArgs)

	for name, args := range map[string][]string{
		"lang.Compile":   java.Compile,
		"compileCommand": compileArgs,
		"BuildJavaCDS":   buildArgs,
		"ProbeJavaCDS":   probeArgs,
	} {
		for _, flag := range javaCompileJVMFlags {
			if !slices.Contains(args, flag) {
				t.Errorf("%s lacks shared JVM flag %s: %v", name, flag, args)
			}
		}
	}
	if !slices.Contains(probeArgs, "-J-Xshare:on") {
		t.Errorf("ProbeJavaCDS lacks -J-Xshare:on: %v", probeArgs)
	}
	for _, flag := range javaCDSLogOffFlags {
		if slices.Contains(probeArgs, flag) {
			t.Errorf("ProbeJavaCDS should not silence CDS logs: %v", probeArgs)
		}
	}
}

func TestCheckJavaCDSFiles(t *testing.T) {
	dir := t.TempDir()
	uid := os.Getuid()
	if err := CheckJavaCDSFiles(dir, uid); err == nil || !strings.Contains(err.Error(), "javac.jsa") {
		t.Errorf("empty dir: %v", err)
	}
	jsa := filepath.Join(dir, javaCDSFile)
	if err := os.WriteFile(jsa, []byte("jsa"), 0o644); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		t.Skip("owner and mode checks need Unix")
	}
	if err := CheckJavaCDSFiles(dir, uid); err != nil {
		t.Errorf("good archive: %v", err)
	}
	if err := CheckJavaCDSFiles(dir, uid+1); err == nil || !strings.Contains(err.Error(), "owned by") {
		t.Errorf("wrong owner: %v", err)
	}
	for name, path := range map[string]string{"file": jsa, "dir": dir} {
		st, _ := os.Stat(path)
		os.Chmod(path, st.Mode()|0o020)
		if err := CheckJavaCDSFiles(dir, uid); err == nil || !strings.Contains(err.Error(), "writable") {
			t.Errorf("group-writable %s: %v", name, err)
		}
		os.Chmod(path, st.Mode())
	}
}

func TestCheckJavaCDSFilesRefusesSymlinks(t *testing.T) {
	good := func() string {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, javaCDSFile), []byte("jsa"), 0o644)
		return dir
	}
	link := func(target, name string) {
		if err := os.Symlink(target, name); err != nil {
			t.Skipf("symlinks not available: %v", err)
		}
	}
	uid := os.Getuid()
	real := good()
	dirLink := filepath.Join(t.TempDir(), "cds")
	link(real, dirLink)
	if err := CheckJavaCDSFiles(dirLink, uid); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("symlinked dir: %v", err)
	}
	d := good()
	os.Remove(filepath.Join(d, javaCDSFile))
	link(filepath.Join(real, javaCDSFile), filepath.Join(d, javaCDSFile))
	if err := CheckJavaCDSFiles(d, uid); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("symlinked file: %v", err)
	}
}

func TestBuildJavaCDSRefusesSymlink(t *testing.T) {
	elsewhere := t.TempDir()
	dir := filepath.Join(t.TempDir(), "cds")
	if err := os.Symlink(elsewhere, dir); err != nil {
		t.Skipf("symlinks not available: %v", err)
	}
	if err := BuildJavaCDS(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("symlinked dir: %v", err)
	}
	if ents, _ := os.ReadDir(elsewhere); len(ents) != 0 {
		t.Errorf("wrote through symlink: %v", ents)
	}
}
