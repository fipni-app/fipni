//go:build unix

package backup

const canSyncDirs = true

// busy is always false here: an open file never stops another program from
// opening it.
func busy(error) bool { return false }
