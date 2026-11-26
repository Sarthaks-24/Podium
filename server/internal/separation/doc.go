// Package separation holds the tests that keep battles and contest points
// apart from contest data. It has no production code. The source scan fails
// when a file outside the owning package names a battle_* or
// contest_points_* table or imports the package that owns them; the
// byte-identical test (in httpapi, which owns the test server) proves
// contest output does not change when battle rows exist.
package separation
