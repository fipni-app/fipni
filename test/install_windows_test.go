package test

import "golang.org/x/sys/windows"

// wine says whether this is Wine, not Windows: its PowerShell is a program that does nothing.
func wine() bool {
	return windows.NewLazySystemDLL("ntdll.dll").NewProc("wine_get_version").Find() == nil
}
