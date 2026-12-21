//go:build race

package links

// raceEnabled says the tests were built with -race. The race detector makes
// the code several times slower, so a test's speed ceiling is checked only
// without it; everything else a test checks still runs.
const raceEnabled = true
