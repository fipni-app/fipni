//go:build windows

package backup

// Windows has no way to force a folder to disk.
const canSyncDirs = false
