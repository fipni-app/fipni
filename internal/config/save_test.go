package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Save replaces the whole file, readable only by Fipni's user, and leaves nothing
// else behind. When it fails, the old file is still whole.
func TestSave(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new", "data")
	for _, text := range []string{"{\"backup_keep\": 3}\n", "{}\n"} {
		if err := Save(dir, []byte(text)); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(filepath.Join(dir, FileName)); err != nil || string(got) != text {
			t.Errorf("%q %v", got, err)
		}
	}
	info, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Errorf("%v %v", info.Mode(), err)
	}
	if all, err := os.ReadDir(dir); err != nil || len(all) != 1 {
		t.Errorf("left behind: %v %v", all, err)
	}

	// A folder in the file's place cannot be replaced.
	blocked := t.TempDir()
	if err := os.MkdirAll(filepath.Join(blocked, FileName, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Save(blocked, []byte("{}")); err == nil {
		t.Error("no error")
	}
	if all, err := os.ReadDir(blocked); err != nil || len(all) != 1 {
		t.Errorf("left behind: %v %v", all, err)
	}
}

// Raw gives every setting as it is written, and refuses a name written twice,
// however it is spelled, and whatever Parse refuses.
func TestRaw(t *testing.T) {
	for data, want := range map[string]map[string]string{
		"null":                {},
		"{}":                  {},
		`{"Backup_Keep": 07}`: nil,
		`{"Backup_Keep" : 7, "network_names": [ ], "backup_dir": null}`: {"Backup_Keep": "7", "network_names": "[ ]", "backup_dir": "null"},
		`{"backup_keep": 7, "Backup_Keep": 5}`:                          nil,
		`{"backup_keep": 7, "listen": "127.0.0.1:1", "backup_keep": 7}`: nil,
		// Go takes this letter, a long s, for an s: so it is the same name.
		"{\"listen\": \"127.0.0.1:1\", \"li\u017ften\": \"127.0.0.1:2\"}": nil,
		`{"backup_kep": 7}`: nil,
		`[]`:                nil,
		``:                  nil,
	} {
		got, err := Raw([]byte(data))
		if (err == nil) != (want != nil) || len(got) != len(want) {
			t.Errorf("%s: %s %v", data, got, err)
			continue
		}
		for name, value := range want {
			if string(got[name]) != value {
				t.Errorf("%s: %s is %s", data, name, got[name])
			}
		}
	}
}
