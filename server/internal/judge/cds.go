package judge

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A Java class data sharing archive (AppCDS) for javac (v2.2.7, stages A to C).
// javac spends most of a small Java compile loading its own classes from the
// JDK modules image. An archive built once at install time by root from a
// representative training program lets javac map those classes directly.
//
// Like PCHDir, the archive is root-owned, mounted read-only with noexec into
// the compile box, and verified at judge start with a probe compile under
// -J-Xshare:on. If the archive is missing or stale (after a manual OpenJDK
// upgrade), javac ignores it silently under -J-Xlog:cds=off and compiles
// normally, while the start probe logs the rebuild command.

// JavaCDSDir is where install and upgrade build the javac class archive,
// owned by root.
const JavaCDSDir = "/usr/local/lib/podium-java-cds"

const javaCDSFile = "javac.jsa"

//go:embed cds_training.java
var javaCDSTrainingSource []byte

const javaCDSProbeSource = "public class Main { public static void main(String[] args) {} }\n"

// SetJavaCDS points the Java compile at the class archive in dir, or turns it
// off with "". It is safe to call while lanes compile.
func (r *Runner) SetJavaCDS(dir string) { r.javaCDS.Store(&dir) }

// JavaCDS is the directory set by SetJavaCDS, or "".
func (r *Runner) JavaCDS() string {
	if p := r.javaCDS.Load(); p != nil {
		return *p
	}
	return ""
}

func javaCDSArchivePath(dir string) string {
	return strings.TrimRight(dir, "/") + "/" + javaCDSFile
}

// JavaCDSBuildArgs is the javac command that builds archivePath from
// sourcePath, reusing javaCompileJVMFlags so build-time and compile-time JVM
// ergonomics match (V227-48).
func JavaCDSBuildArgs(lang Language, archivePath, sourcePath string) []string {
	args := []string{lang.Compile[0]}
	args = append(args, javaCompileJVMFlags...)
	args = append(args,
		"-J-XX:ArchiveClassesAtExit="+archivePath,
		"-d", filepath.Dir(sourcePath),
		"-encoding", "UTF-8",
		sourcePath,
	)
	return args
}

// javaCDSProbeArgs builds the probe compile command from a CDS-enabled
// compile command: it replaces the CDS-log-off flags with -J-Xshare:on so
// javac fails if the archive cannot be mapped.
func javaCDSProbeArgs(compileArgs []string) []string {
	out := make([]string, 0, len(compileArgs))
	for _, a := range compileArgs {
		if slices.Contains(javaCDSLogOffFlags, a) {
			continue
		}
		if a == Languages["java21"].Source {
			out = append(out, "-J-Xshare:on")
		}
		out = append(out, a)
	}
	return out
}

// BuildJavaCDS builds the javac class data sharing archive in dir. It must run
// as root so the directory and archive are root-owned and read-only to
// everyone else. The archive appears atomically via rename.
func BuildJavaCDS(ctx context.Context, dir string) error {
	dir = filepath.Clean(dir)
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	// Root runs this, so dir must be a plain directory owned by the caller:
	// Mkdir does not follow symlinks, and Lstat rejects a planted link.
	if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("Java class archive: %s is a symbolic link or not a directory", dir)
	}
	if owner, ok := ownerOf(fi); ok && owner != os.Getuid() {
		return fmt.Errorf("Java class archive: %s is owned by uid %d, not %d", dir, owner, os.Getuid())
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(dir, ".build-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	src := filepath.Join(tmp, "Main.java")
	if err := os.WriteFile(src, javaCDSTrainingSource, 0o644); err != nil {
		return err
	}
	out := filepath.Join(tmp, javaCDSFile)
	args := JavaCDSBuildArgs(Languages["java21"], out, src)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if b, err := exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput(); err != nil {
		return fmt.Errorf("build the Java class archive: %w: %s", err, tail(string(b), 400))
	}
	if err := os.Chmod(out, 0o644); err != nil {
		return err
	}
	return os.Rename(out, filepath.Join(dir, javaCDSFile))
}

// CheckJavaCDSFiles checks that the Java class archive exists in dir and that
// only uid can change it: both dir and javac.jsa are owned by uid, neither is
// a symbolic link, neither is writable by the group or others, and javac.jsa
// is a regular file.
func CheckJavaCDSFiles(dir string, uid int) error {
	dir = filepath.Clean(dir)
	jsa := filepath.Join(dir, javaCDSFile)
	for _, p := range []string{dir, jsa} {
		fi, err := os.Lstat(p)
		if err != nil {
			return fmt.Errorf("Java class archive: %w", err)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("Java class archive: %s is a symbolic link", p)
		}
		if p == dir && !fi.IsDir() {
			return fmt.Errorf("Java class archive: %s is not a directory", p)
		}
		if p == jsa && !fi.Mode().IsRegular() {
			return fmt.Errorf("Java class archive: %s is not a regular file", p)
		}
		if owner, ok := ownerOf(fi); ok && owner != uid {
			return fmt.Errorf("Java class archive: %s is owned by uid %d, not %d", p, owner, uid)
		}
		if sharedWritable(fi) {
			return fmt.Errorf("Java class archive: %s is writable by its group or others", p)
		}
	}
	return nil
}

// ProbeJavaCDS compiles a minimal Java program in box with the student compile
// command plus -J-Xshare:on and reports whether javac mapped the archive.
func (r *Runner) ProbeJavaCDS(ctx context.Context, box int) (used bool, why string, err error) {
	if r.JavaCDS() == "" {
		return false, "", fmt.Errorf("no Java class archive is set")
	}
	lang := Languages["java21"]
	args, dirs := r.compileCommand(lang)
	args = javaCDSProbeArgs(args)
	r.exclusive.Lock()
	defer r.exclusive.Unlock()
	lim := r.compileLimits(lang)
	release, err := r.reserve(ctx, lim.MemoryKB)
	if err != nil {
		return false, "", err
	}
	defer release()
	dir, err := r.Iso.Init(ctx, box)
	if err != nil {
		return false, "", boxInitFailure(ctx, err)
	}
	defer r.cleanup(ctx, box)
	if err := os.WriteFile(filepath.Join(dir, lang.Source), []byte(javaCDSProbeSource), 0o644); err != nil {
		return false, "", err
	}
	meta, err := r.Iso.Run(ctx, RunRequest{
		Box: box, Limits: lim, Args: args,
		Stdout: "compile.txt", StderrToStdout: true,
		Env: sandboxEnv, Dirs: dirs,
	})
	if err != nil {
		return false, "", err
	}
	out, _ := readBoxHead(filepath.Join(dir, "compile.txt"), 1<<20)
	switch {
	case meta.Status == "TO" || meta.Status == "XX":
		return false, "", fmt.Errorf("the probe compile failed: %s", tail(string(out), 300))
	case meta.Status != "" || meta.ExitCode != 0:
		return false, strings.TrimSpace(tail(string(out), 300)), nil
	}
	return true, "", nil
}
