package test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The person's views in internal/core (PersonRead, PersonHistory and the
// rest) skip the check on an agent's rights, because the person is not an
// agent. So no agent door may call them: only the web page, behind its
// login. A REST or MCP route that did would let an agent read around the
// rights on its key. Dismissing a tidy-up warning, and bringing one back, is
// the person's alone (M12), in core and in the store, and so is giving one agent's
// pages to another, sharing a folder, automatic access to new secrets, changing
// the settings, unpausing, and what the web page asks about its password.
func TestNoAgentDoorUsesThePersonsViews(t *testing.T) {
	person := regexp.MustCompile(`\.(Person(Read|List|Shares|History|Revision|Meter|Health|Tidy|TidyOf|Log|Resume)|UseSettings|WebAdminName|WebConfirm|WebConfirmLocked|WebFreshLink|WebLinkProof|WebProofHolds|WebChangePassword|DismissTidy|UndismissTidy|PlanTransfer|TransferOwner|ActionTransferOwner|ShareFolder|UnshareFolder|SharedFolders|AutoGrant|AutoUngrant|AutoReaders|AddAutoReader|RemoveAutoReader)\b`)
	for _, door := range []string{"../internal/api", "../internal/mcp", "../internal/server"} {
		files, err := filepath.Glob(filepath.Join(door, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no files in %s: %v", door, err)
		}
		for _, name := range files {
			data, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			if found := person.Find(data); found != nil {
				t.Errorf("%s calls %s: agent doors must use the functions that check rights", name, found)
			}
		}
	}
}
