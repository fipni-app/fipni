package service

import (
	"testing"

	"github.com/fipni-app/fipni/internal/whocan"
)

// Windows makes the number of a service's user from the name of the service. The first is
// known to everybody: it owns Windows' own files.
func TestServiceUser(t *testing.T) {
	for name, want := range map[string]string{
		"TrustedInstaller": whocan.InstallsParts,
		"trustedinstaller": whocan.InstallsParts,
		"fipni":            "S-1-5-80-668240058-175548961-4087268691-240791387-2092246897",
	} {
		if got := serviceUser(name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

// The two folders, in Windows' own way of writing such a list.
func TestFolderLists(t *testing.T) {
	const both = "O:S-1-5-32-544D:P(A;OICI;FA;;;S-1-5-18)(A;OICI;FA;;;S-1-5-32-544)(A;OICI;RC;;;S-1-3-4)"
	if got, want := onlyThese(mayRead(everyone)), both+"(A;OICI;0x1200a9;;;S-1-1-0)"; got != want {
		t.Errorf("the program's folder:\n%s\nwant\n%s", got, want)
	}
	// Fipni may do more in its folder than with the folder itself, which it cannot delete.
	if got, want := onlyThese(mayWrite("S-1-5-80-1")), both+"(A;;0x1201bf;;;S-1-5-80-1)(A;OICIIO;0x1301bf;;;S-1-5-80-1)"; got != want {
		t.Errorf("Fipni's folder:\n%s\nwant\n%s", got, want)
	}
}
