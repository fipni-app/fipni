package core

import (
	"errors"
	"slices"
	"strings"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// A person can share a folder with agents, with "fipni share". Each of them may
// then edit any page in it, and in its subfolders, without waiting for
// approval. Nothing else changes: trashing, moving and bringing back another
// agent's page still wait, its owners stay as they are, and a folder that is
// not shared works as before. Only Service.update asks sharedWith, so no other
// change can go through this way. No REST address or MCP tool reaches the
// functions that share.

// folderName checks a folder as a person types it. A closing "/" is allowed.
func folderName(folder string) (string, error) {
	folder = strings.TrimSuffix(folder, "/")
	if folder == "" {
		// Sharing everything would be no approvals at all, under another name.
		return "", invalid("err_share_everything")
	}
	return folder, store.ValidPath(folder)
}

// inFolder reports whether a page is in a folder or one of its subfolders.
// "games/one" is not the folder of "games/one-old/rules", nor of "games/one".
func inFolder(pagePath, folder string) bool { return strings.HasPrefix(pagePath, folder+"/") }

// ShareFolder shares a folder with one agent, which must not be revoked. It
// returns the folder's name as kept, whether that changed anything, and how
// many pages in use are in the folder now: none may mean a mistyped name.
func ShareFolder(a *store.Access, folder, agent string) (name string, changed bool, pages int, err error) {
	if name, err = folderName(folder); err != nil {
		return name, false, 0, err
	}
	active, err := a.ActiveAgent(agent)
	if err != nil {
		return name, false, 0, err
	}
	if !active {
		return name, false, 0, invalid("err_no_agent_with_key", agent)
	}
	all, err := a.PagesInUse()
	if err != nil {
		return name, false, 0, err
	}
	for _, p := range all {
		if inFolder(p.Path, name) {
			pages++
		}
	}
	changed, err = a.ShareFolder(name, agent)
	return name, changed, pages, err
}

// UnshareFolder stops sharing a folder with one agent: its next edit of
// another agent's page there waits again. It returns the folder's name as kept.
func UnshareFolder(a *store.Access, folder, agent string) (string, error) {
	name, err := folderName(folder)
	if err != nil {
		return name, err
	}
	if err := a.UnshareFolder(name, agent); err != nil {
		return name, i18n.Err("err_not_shared_with", err, name+"/", agent)
	}
	return name, nil
}

// WritesPages reports whether an agent has a key, and whether that key may
// write pages. Without both, a folder shared with it lets it edit nothing, and
// the person is told. Rights that cannot be read count as none.
func WritesPages(a *store.Access, agent string) (hasKey, may bool, err error) {
	stored, err := a.AgentRights(agent)
	if errors.Is(err, store.ErrNoSuchAgent) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	rights, err := ParseRights(stored)
	return true, err == nil && slices.Contains(rights, RightPagesWrite), nil
}

// sharedWith returns the folder through which an agent may edit a page
// without waiting: the nearest one that a person shared with it, or "".
func (s *Service) sharedWith(who, pagePath string) (string, error) {
	all, err := s.store.SharedFolders()
	if err != nil {
		return "", err
	}
	nearest := ""
	for _, f := range all {
		if f.Agent == who && inFolder(pagePath, f.Folder) && len(f.Folder) > len(nearest) {
			nearest = f.Folder
		}
	}
	return nearest, nil
}

// sharingCounts reports whether sharing makes any difference. When the person
// approves every change, or none, it does not: then nobody is told of shared
// folders, because "you may edit here without asking" would be wrong, or say
// nothing.
func (s *Service) sharingCounts() bool { return s.Settings().ApprovalFor == config.ApprovalOthersPages }

// foldersSharedWith lists the folders a person shared with an agent, in order,
// for its session start. It gives none when sharing makes no difference.
func (s *Service) foldersSharedWith(who string) ([]string, error) {
	out := []string{}
	if !s.sharingCounts() {
		return out, nil
	}
	all, err := s.store.SharedFolders()
	if err != nil {
		return nil, err
	}
	for _, f := range all {
		if f.Agent == who {
			out = append(out, f.Folder)
		}
	}
	return out, nil
}

// FolderShare is a shared folder, and the agents it is shared with.
type FolderShare struct {
	Folder string
	Agents []string
}

// PersonShares lists the shared folders a page is in, the outermost first, for
// the person's web page. It gives none when sharing makes no difference.
func (s *Service) PersonShares(pagePath string) ([]FolderShare, error) {
	if !s.sharingCounts() {
		return nil, nil
	}
	all, err := s.store.SharedFolders() // by folder, so one folder's agents are together
	if err != nil {
		return nil, err
	}
	var out []FolderShare
	for _, f := range all {
		if !inFolder(pagePath, f.Folder) {
			continue
		}
		if len(out) == 0 || out[len(out)-1].Folder != f.Folder {
			out = append(out, FolderShare{Folder: f.Folder})
		}
		last := &out[len(out)-1]
		last.Agents = append(last.Agents, f.Agent)
	}
	return out, nil
}
