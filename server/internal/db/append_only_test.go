package db

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"strings"
	"testing"
)

// released pins every migration file. The runner records only a version's
// name, so a database that already applied a file never sees a later edit
// to it: 0001_v3.sql was changed four times after dev databases applied it
// (2026-10-28 to 2026-10-30), and those databases then failed with "no such
// column: full_screen" and "no such column: stderr". Schema changes go in a
// new numbered file (V4-23); add its hash here in the same commit.
var released = map[string]string{
	"0001_v3.sql":                      "a4e642ded2914a10b31a36cacd396092e73ca268d612cda49e62cca96e231c94",
	"0002_v4_roles.sql":                "fff24a5a4c01bf2a39dab88f106c01fc48d7ddde54d67585cb78ed9de0228a19",
	"0003_v4_signin.sql":               "2c637090a832f1be0b0f88b809a8cc1ef15dfe3cd754a36cccc6e6adfc941c04",
	"0004_v4_starters.sql":             "129e51a73d2be9440822e08627edf78792def156cd82c51d41a8591b929b5171",
	"0005_v4_client_keys.sql":          "d6044502bee31557338c8a21b3fdf8faadbf059ddace1ca53c9a3fe3f7dc9814",
	"0006_v4_indexes.sql":              "85187096dced004b5582f9d1fc95728b472cf1755c2f6920dd741c95c836beeb",
	"0007_v401_integrity_hash.sql":     "001f72df6a8bf5646720ffb7ebe765641b90fce039d16e9cb9f5024ca5d2005b",
	"0008_v401_contest_organisers.sql": "0496174caf441182ba0264e8b74475c13544cee4360c4d4937e65b6a0a6b32e3",
	"0009_v401_contest_invites.sql":    "d7b1c651dfe2429f9543831ba9d2ef841858e7234be9ba6b3abfac630874e339",
	"0010_v201.sql":                    "2b36b03392a81d52154f4684b0e31636dfef563839225ed03e7878d63abd1cc2",
	"0011_v201_contact.sql":            "81388c2f4936de486ed9e3e0fe34031df7b8a491e972c6d1b7c1bb13e0249e11",
	"0012_v201_theme.sql":              "e1d57bba371f0a0f13f64f94d9b36e8dab1e10f7e561fe920671f01bda2b87fb",
	"0013_v202_delete.sql":             "ad6a7c27f14eb3da7d4fb0fbc2b32cca9fa92b8f2e3a5e7b1723d16511f3ff32",
	"0014_v202_function.sql":           "12b59271111174101833b588da18c6be0f3bebf42be218f32fdf836f1e93a4f2",
	"0015_v202_prompts.sql":            "9ebf024e1d66d387b8a319ec8c10d21e19fd579bcac677748800eb0079313c32",
	"0016_v210_sessions.sql":           "6978d8543ad83c5293396044fb0c5830d90968e9e4712394303b16efdd1ce298",
	"0017_v211_locked_code.sql":        "85810243e25d4089886dec4e1a449dcd36463d269e5fac0281f19ae7a576e444",
	"0018_v220_battles.sql":            "e9df5d7e0193644e9ee644e6aba5cada181188b14ae8535628dc9892d011583b",
	"0019_v220_points.sql":             "64e75d436543192c6d3c90d31e93603a3cfd4957b8ba50561a9e999e233226a7",
	"0020_v225_acceptance.sql":         "8f558d7e0ec412091b2052d5cc86cdd9ec09f853685b8bd965a5da686bbfb3b9",
	"0021_v225_unlimited.sql":          "1d811d3b61c0b1866d6ea2e35852c0da19a796222ddc79c0d33e755b9a12f0ea",
	"0022_v225_bans.sql":               "729b6b994973b91c4eb78e751f30a312d775e1e592e804586b2f30f0ae9f4a1b",
	"0023_v225_exam.sql":               "26ff952477c40eaa3b2781dfe0608b1a6aa06b4d420000b5f635e769e276b412",
	"0024_v227_flags.sql":              "1586c101560dd6e6a8f45a4ebe6885a48ce75c6b91ae8cc8acbf1db86e1adcfd",
	"0025_v300_seb.sql":                "673a7c720693cac8ded524ed639c1390969154098b7d7c25df538e63bd54d919",
}

func TestMigrationsAreAppendOnly(t *testing.T) {
	names, err := fs.Glob(migrationFS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, n := range names {
		seen[n] = true
		b, err := fs.ReadFile(migrationFS, n)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(strings.ReplaceAll(string(b), "\r\n", "\n")))
		got := hex.EncodeToString(sum[:])
		want, ok := released[n]
		switch {
		case !ok:
			t.Errorf("%s is new: add %q to released in this file", n, got)
		case got != want:
			t.Errorf("%s changed after it was released: databases that applied it never see the change. Put the change in a new numbered migration and restore this file", n)
		}
	}
	for n := range released {
		if !seen[n] {
			t.Errorf("%s was removed: a database that applied it is then refused as unknown", n)
		}
	}
}
