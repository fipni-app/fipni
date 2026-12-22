package test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Agents must never be able to change Fipni's settings, including the safety
// settings in config.json. The packages agents reach (REST, MCP, the front door
// and core) therefore write no files at all: everything they change goes
// through the store, which writes only pages and the database. This test is a
// tripwire: if one of them starts writing files, or names the settings file, it
// fails, and the change must be looked at on purpose.
func TestAgentDoorsCannotWriteSettings(t *testing.T) {
	forbidden := []string{`"config.json"`, "os.WriteFile", "os.Create", "os.OpenFile", "os.Rename", "os.Remove",
		"os.Mkdir", "os.Chmod", "os.Truncate", "os.Symlink", "os.Link", "ioutil.", ".WriteFile(", "config.Save",
		".UseSettings("}
	for _, dir := range []string{"api", "mcp", "server", "core"} {
		files, err := filepath.Glob(filepath.Join("..", "internal", dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %v (found %d files)", dir, err, len(files))
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			code, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, word := range forbidden {
				if strings.Contains(string(code), word) {
					t.Errorf("%s uses %s: code that agents reach must not write files or touch settings", file, word)
				}
			}
		}
	}
}

// The Settings page's own package changes config.json, so only the web page and
// the command that starts Fipni use it. The front door names it once, to hand
// it to the web page, and calls nothing in it; REST, MCP and core do not know it.
func TestAgentDoorsDoNotUseTheSettingsPage(t *testing.T) {
	handed := []string{"manager *settings.Manager", "web.New(service, text, log, manager)"}
	for _, dir := range []string{"api", "mcp", "server", "core"} {
		files, err := filepath.Glob(filepath.Join("..", "internal", dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %v (found %d files)", dir, err, len(files))
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			code := string(data)
			if dir == "server" {
				for _, line := range handed {
					code = strings.Replace(code, line, "", 1)
				}
				code = strings.Replace(code, `"github.com/fipni-app/fipni/internal/settings"`, "", 1)
			}
			for _, word := range []string{`fipni/internal/settings"`, "settings.Manager", "manager."} {
				if strings.Contains(code, word) {
					t.Errorf("%s uses %s: only the person's web page changes settings", file, word)
				}
			}
		}
	}
}

// What only a person may do (approve or deny, resume, undo, invite, revoke,
// redact, set up, grant, carry out or remove secrets, and change rule packs or
// whom they are on for) is never used by the code agents reach: REST, MCP and
// the front door.
// Whole names are matched, called or not, so "Decided" is fine and
// "t.core.Undo" is caught.
var personOnly = regexp.MustCompile(`\.(Decide|Resume|ResumeConfirmed|Undo|PlanUndo|Invite|Revoke|RevokeAllKeys|SaveInvite|Redact|PlanRedact|InitSecrets|GrantSecret|UngrantSecret|ApplySecretRequest|RemoveSecret|SecretValues|RecoverSecrets|SetRulePack|RemoveRulePack|UseRules|StopRules|SetTemplate|RemoveTemplate|ApplyRulesProposal)\b|\bstore\.Person\b|\bbackup\.`)

func TestAgentDoorsCannotDoAPersonsJob(t *testing.T) {
	for _, dir := range []string{"api", "mcp", "server"} {
		files, err := filepath.Glob(filepath.Join("..", "internal", dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %v (found %d files)", dir, err, len(files))
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			code, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, found := range personOnly.FindAllString(string(code), -1) {
				t.Errorf("%s uses %s, which only a person may do", file, found)
			}
		}
	}
}

// The code agents reach never holds the store itself: every page write must go
// through core, where the rights check and the write scanner are. If REST, MCP
// or the front door could reach the store, one of them could save page text
// the scanner never saw.
var storeHandle = regexp.MustCompile(`\*store\.(Store|Access)\b|\bstore\.(Open|OpenAccess)\(|\.Access\b`)

func TestAgentDoorsHoldNoStore(t *testing.T) {
	for _, dir := range []string{"api", "mcp", "server"} {
		files, err := filepath.Glob(filepath.Join("..", "internal", dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %v (found %d files)", dir, err, len(files))
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			code, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, found := range storeHandle.FindAllString(string(code), -1) {
				t.Errorf("%s uses %s: REST, MCP and the front door must change pages only through core", file, found)
			}
		}
	}
}

// The unlock key is a file only the fipni command reads or writes. Core gets a
// way to read it from the command that starts the server; REST, MCP and the
// front door never name it at all.
var unlockFile = regexp.MustCompile(`\bsecrets\.(LoadUnlockKey|SaveUnlockKey|UnlockFile)\b`)

func TestOnlyTheCommandTouchesTheUnlockKey(t *testing.T) {
	for _, dir := range []string{"api", "mcp", "server", "core"} {
		files, err := filepath.Glob(filepath.Join("..", "internal", dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %v (found %d files)", dir, err, len(files))
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			code, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, found := range unlockFile.FindAllString(string(code), -1) {
				t.Errorf("%s uses %s: only the fipni command reads or writes the unlock key", file, found)
			}
		}
	}
}
