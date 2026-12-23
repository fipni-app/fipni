package cli

import "golang.org/x/sys/windows"

// wine says whether this is Wine and not Windows: it has no PowerShell of its own that works,
// keeps no lists of who may do what, and does not say that a link is one.
func wine() bool {
	return windows.NewLazySystemDLL("ntdll.dll").NewProc("wine_get_version").Find() == nil
}
