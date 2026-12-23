package service

import (
	"os"
	"path/filepath"
	"testing"
)

// Only the service's messages go to a file that Fipni keeps small.
func TestKeepsMessages(t *testing.T) {
	is := ""
	getenv := func(name string) string { return map[string]string{"XPC_SERVICE_NAME": is}[name] }
	if KeepsMessages(getenv) {
		t.Error("a Fipni that somebody typed")
	}
	if is = Label; !KeepsMessages(getenv) {
		t.Error("the service on a Mac")
	}
	is = "com.example.other"
	started = true
	defer func() { started = false }()
	if !KeepsMessages(getenv) {
		t.Error("the service on Windows")
	}
}

// Only the installed program looks into the service's folder by itself, and only the service
// lets a variable say which folder that is.
func TestTheDataOfTheInstalledProgram(t *testing.T) {
	dir := t.TempDir()
	p := Places{Program: filepath.Join(dir, "installed"), Data: filepath.Join(dir, "data")}
	other := filepath.Join(dir, "other")
	if err := os.WriteFile(other, []byte("a program"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := p.dataOf(other, "named"); got != "" || err != nil {
		t.Errorf("nothing is installed: %q, %v", got, err)
	}
	if err := os.WriteFile(p.Program, []byte("a program"), 0o755); err != nil {
		t.Fatal(err)
	}
	defer func() { started = false }()
	for _, c := range []struct {
		self, named string
		service     bool
		want        string
	}{
		{p.Program, "", false, p.Data},
		{p.Program, "named", false, p.Data},
		{p.Program, "", true, p.Data},
		{p.Program, "named", true, "named"},
		{other, "named", false, ""},
		{other, "", false, ""},
	} {
		started = c.service
		if got, err := p.dataOf(c.self, c.named); got != c.want || err != nil {
			t.Errorf("%s with %q, as the service %v: %q, %v, want %q", filepath.Base(c.self), c.named, c.service, got, err, c.want)
		}
	}

	// It is not known whether this is the installed program, so no folder is a good answer.
	started = false
	if got, err := p.dataOf(filepath.Join(dir, "none"), "named"); err == nil {
		t.Errorf("this program cannot be looked at: %q", got)
	}
	p.Program = "a name that no file can have\x00"
	if got, err := p.dataOf(other, "named"); err == nil {
		t.Errorf("the installed program cannot be looked at: %q", got)
	}
}
