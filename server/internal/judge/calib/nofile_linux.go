//go:build linux

package calib

import "syscall"

// RaiseNoFile sets the process's soft RLIMIT_NOFILE to min(n, hard) via an
// explicit Setrlimit call so Go's runtime stops restoring the shell's 1,024
// soft limit for child isolate processes, matching podium-judge.service
// (LimitNOFILE=65536). It returns a restore function.
func RaiseNoFile(n uint64) func() {
	var orig syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &orig); err != nil {
		return func() {}
	}
	lim := orig
	lim.Cur = min(n, orig.Max)
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &lim); err != nil {
		return func() {}
	}
	return func() { _ = syscall.Setrlimit(syscall.RLIMIT_NOFILE, &orig) }
}
