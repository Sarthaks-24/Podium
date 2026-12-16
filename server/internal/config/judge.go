package config

import (
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"

	"github.com/Sarthaks-24/podium/internal/sizing"
)

// JudgeVars lists every variable podium-judge reads, in the order it reads
// them. judge/.env.example and docs/OPERATIONS.md mirror this list. The
// server URL and token are required only by "podium-judge work".
var JudgeVars = []Var{
	{Name: "PODIUM_MODE", Default: string(ModeProduction)},
	{Name: "PODIUM_SERVER_URL", Default: "http://127.0.0.1:8081"},
	{Name: "PODIUM_JUDGE_TOKEN", Secret: true},
	{Name: "PODIUM_ISOLATE_PATH", Default: "/usr/bin/isolate"},
	{Name: "PODIUM_JUDGE_LANES"},
	{Name: "PODIUM_JUDGE_MEMORY_BUDGET_MB"},
	{Name: "PODIUM_JUDGE_BOX_BASE", Default: "0"},
	{Name: "PODIUM_JUDGE_CACHE_DIR", Default: "/var/cache/podium-judge"},
	{Name: "PODIUM_JUDGE_BLOB_CACHE_MB", Default: "2048"},
	{Name: "PODIUM_JUDGE_ASYNC_REPORTS", Default: "off"},
	{Name: "PODIUM_JUDGE_PCH", Default: "on"},
	{Name: "PODIUM_JUDGE_JAVA_CDS", Default: "on"},
	{Name: "PODIUM_LOG_LEVEL", Default: "info"},
}

// Judge is the validated configuration of podium-judge.
type Judge struct {
	// Mode is testing, dev or production; outside production the token
	// may be left out and the testing token is used.
	Mode Mode
	// ServerURL is the server's judge API (its PODIUM_JUDGE_LISTEN).
	ServerURL string
	// Token authenticates this worker; it equals the server's.
	Token string
	// IsolatePath is the setuid isolate binary.
	IsolatePath string
	// Lanes is the number of sandboxes run in parallel; each is one box id.
	Lanes int
	// BudgetMB is the memory the runner lets boxes hold at once, set by
	// hand; zero means package sizing chooses. Lanes is zero for the same
	// reason when PODIUM_JUDGE_LANES is not set.
	BudgetMB int
	// BoxBase is the first lane's isolate box id; lane n uses BoxBase+n,
	// so a second judge on the same host can take other boxes.
	BoxBase int
	// CacheDir holds test blobs and compiled binaries.
	CacheDir string
	// BlobCacheMB caps the downloaded files in CacheDir/blobs; the least
	// recently used ones no running job holds are removed above it.
	BlobCacheMB int
	// AsyncReports is PODIUM_JUDGE_ASYNC_REPORTS: true batches a job's test
	// results and sends them while the next test runs (J6). Default false.
	AsyncReports bool
	// PCH is PODIUM_JUDGE_PCH: true compiles student C++ with the
	// precompiled <bits/stdc++.h> in judge.PCHDir when it is usable (J5).
	// Default true.
	PCH bool
	// JavaCDS is PODIUM_JUDGE_JAVA_CDS: true compiles Java 21 with the
	// javac class data sharing archive in judge.JavaCDSDir when it is
	// usable (v2.2.7, A1 to A3). Default true.
	JavaCDS bool
	// LogLevel is the minimum level written to the JSON log.
	LogLevel slog.Level
}

// SelfTestBox is the isolate box "podium-judge selftest" and "calibrate"
// use by default, clear of the lanes.
const SelfTestBox = 80

// MaxBoxBase keeps the last lane under isolate's default of 1,000 boxes.
const MaxBoxBase = 1000 - 16

// LoadWorker validates the configuration of "podium-judge work": the
// sandbox settings plus the server to pull work from.
func LoadWorker(get Getenv) (Judge, error) {
	r := newReader(get, JudgeService, JudgeVars)
	c := Judge{Mode: r.mode("PODIUM_MODE"), ServerURL: r.str("PODIUM_SERVER_URL")}
	if u, err := url.Parse(c.ServerURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || (u.Path != "" && u.Path != "/") {
		r.p.add("PODIUM_SERVER_URL must be the server's judge address, such as http://127.0.0.1:8081")
	} else if c.Mode == ModeProduction && u.Scheme == "http" && !IsLoopback(net.JoinHostPort(u.Hostname(), "0")) {
		// The token travels in every request: over plain http it must not
		// leave the machine. A remote judge uses the local end of a tunnel.
		r.p.add("PODIUM_SERVER_URL must be a loopback address in production, such as http://127.0.0.1:8081 (for a judge on another machine, the local end of the tunnel), so the judge token never crosses the network in clear")
	}
	c.ServerURL = strings.TrimSuffix(c.ServerURL, "/")
	switch {
	case r.str("PODIUM_JUDGE_TOKEN") != "":
		c.Token = r.token("PODIUM_JUDGE_TOKEN")
		if c.Mode == ModeProduction && c.Token == TestingJudgeToken {
			r.p.add("PODIUM_JUDGE_TOKEN is the public testing token; production needs the server's own token")
		}
	case c.Mode != ModeProduction:
		c.Token = TestingJudgeToken
	default:
		r.p.add("PODIUM_JUDGE_TOKEN is required in production mode but missing")
	}
	c.IsolatePath = r.str("PODIUM_ISOLATE_PATH")
	c.Lanes = r.int("PODIUM_JUDGE_LANES", 1, 16)
	c.BudgetMB = r.budget()
	c.BoxBase = r.int("PODIUM_JUDGE_BOX_BASE", 0, MaxBoxBase)
	if c.Lanes > 0 {
		if err := CheckBoxRange(c.BoxBase, c.Lanes); err != nil {
			r.p.add("%s", err)
		}
	}
	c.CacheDir = r.str("PODIUM_JUDGE_CACHE_DIR")
	c.BlobCacheMB = r.int("PODIUM_JUDGE_BLOB_CACHE_MB", 64, 1<<20)
	c.AsyncReports = r.onOff("PODIUM_JUDGE_ASYNC_REPORTS")
	c.PCH = r.onOff("PODIUM_JUDGE_PCH")
	c.JavaCDS = r.onOff("PODIUM_JUDGE_JAVA_CDS")
	c.LogLevel = r.level("PODIUM_LOG_LEVEL")
	return c, r.p.err()
}

// LoadJudge validates the sandbox settings, which is all "podium-judge
// calibrate" needs.
func LoadJudge(get Getenv) (Judge, error) {
	r := newReader(get, JudgeService, JudgeVars)
	c := Judge{
		IsolatePath: r.str("PODIUM_ISOLATE_PATH"),
		Lanes:       r.int("PODIUM_JUDGE_LANES", 1, 16),
		BudgetMB:    r.budget(),
		BoxBase:     r.int("PODIUM_JUDGE_BOX_BASE", 0, MaxBoxBase),
		CacheDir:    r.str("PODIUM_JUDGE_CACHE_DIR"),
		PCH:         r.onOff("PODIUM_JUDGE_PCH"),
		JavaCDS:     r.onOff("PODIUM_JUDGE_JAVA_CDS"),
		LogLevel:    r.level("PODIUM_LOG_LEVEL"),
	}
	return c, r.p.err()
}

// budget reads PODIUM_JUDGE_MEMORY_BUDGET_MB. Under sizing.MinBudgetMB it is
// refused: the slice cap is the budget plus 76 MB, and isolate lets one Java
// box take 1,280 MB, so a smaller cap lets the slice kill a correct program.
func (r *reader) budget() int {
	n := r.int("PODIUM_JUDGE_MEMORY_BUDGET_MB", 1, 1<<20)
	if n > 0 && n < sizing.MinBudgetMB {
		r.p.add("PODIUM_JUDGE_MEMORY_BUDGET_MB=%d is less than the minimum of %d MB, the budget of the smallest machine; raise it or leave it out", n, sizing.MinBudgetMB)
		return 0
	}
	return n
}

// CheckBoxRange refuses a box range that includes the selftest box. It is
// called again once the judge has chosen its lane count.
func CheckBoxRange(base, lanes int) error {
	if base <= SelfTestBox && base+lanes > SelfTestBox {
		return fmt.Errorf("PODIUM_JUDGE_BOX_BASE and PODIUM_JUDGE_LANES give boxes %d to %d, which include box %d that selftest and calibrate use; choose a base that keeps clear of it",
			base, base+lanes-1, SelfTestBox)
	}
	return nil
}
