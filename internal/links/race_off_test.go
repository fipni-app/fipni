//go:build !race

package links

// raceEnabled says the tests were built with -race (race_on_test.go).
const raceEnabled = false
