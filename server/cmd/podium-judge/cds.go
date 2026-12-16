package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/Sarthaks-24/podium/internal/judge"
)

// useJavaCDS decides at start whether the runner compiles Java 21 with the
// class data sharing archive (PODIUM_JUDGE_JAVA_CDS=on). The archive must
// exist, belong to uid and be writable by nobody else, and a probe compile
// with -J-Xshare:on must map it. Anything less logs the exact warning naming
// the rebuild command and leaves the runner compiling normally.
func useJavaCDS(ctx context.Context, r *judge.Runner, dir string, uid, box int, probe probeFunc, log *slog.Logger) {
	if err := judge.CheckJavaCDSFiles(dir, uid); err != nil {
		log.Warn("Java CDS off: archive unusable, run sudo podium-judge cds build", "reason", err.Error())
		return
	}
	r.SetJavaCDS(dir)
	used, why, err := probe(ctx, box)
	switch {
	case err != nil:
		r.SetJavaCDS("")
		log.Warn("Java CDS off: archive unusable, run sudo podium-judge cds build", "reason", err.Error())
	case !used:
		r.SetJavaCDS("")
		log.Warn("Java CDS off: archive unusable, run sudo podium-judge cds build", "reason", why)
	default:
		log.Info("Java CDS on", "dir", dir)
	}
}

// cds is "podium-judge cds build": build the javac class archive in
// judge.JavaCDSDir. install.sh runs it as root after installing the binaries,
// on a fresh install and on every upgrade.
func cds(args []string) error {
	if len(args) == 0 || args[0] != "build" {
		return fmt.Errorf("usage: podium-judge cds build [-dir DIR]")
	}
	fs := flag.NewFlagSet("cds build", flag.ExitOnError)
	dir := fs.String("dir", judge.JavaCDSDir, "directory for the Java class archive")
	fs.Parse(args[1:])
	if os.Geteuid() != 0 {
		return fmt.Errorf("cds build must run as root: the archive is owned by root so no one else can replace it")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := judge.BuildJavaCDS(ctx, *dir); err != nil {
		return err
	}
	fmt.Printf("Java class archive built in %s\n", *dir)
	return nil
}
