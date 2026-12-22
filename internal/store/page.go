package store

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/fipni-app/fipni/internal/i18n"
)

// Record is what the database knows about a page.
type Record struct {
	ID       string   `json:"id"`
	Path     string   `json:"path"`
	Title    string   `json:"title"`
	Tags     []string `json:"tags"`
	Revision int      `json:"revision"`
	// Owner and BackupOwner are agent names; UpdatedBy is who saved this
	// version. They may be empty for pages made before agents had names.
	Owner       string    `json:"owner"`
	BackupOwner string    `json:"backup_owner"`
	UpdatedBy   string    `json:"updated_by"`
	Hash        string    `json:"hash"`
	Created     time.Time `json:"created"`
	Updated     time.Time `json:"updated"`
	DeletedAt   time.Time `json:"deleted_at,omitzero"` // zero unless in the trash
}

// Deleted reports whether the page is in the trash.
func (r Record) Deleted() bool { return !r.DeletedAt.IsZero() }

// file is where the page's file is, inside the data folder. The trash keeps the
// original path in the file's location, so it can be rebuilt from files alone.
func (r Record) file() string {
	if r.Deleted() {
		return "trash/" + r.ID + "/" + r.Path + ".md"
	}
	return liveFile(r.Path)
}

func liveFile(pagePath string) string { return "pages/" + pagePath + ".md" }

func revisionFile(id string, n int) string { return fmt.Sprintf("revisions/%s/%d.md", id, n) }

// header is the info block at the top of a page file.
type header struct {
	ID       string   `yaml:"id"`
	Title    string   `yaml:"title"`
	Revision int      `yaml:"revision"`
	Tags     []string `yaml:"tags,omitempty"`
	// The owners and the author are in the file, so they can be rebuilt.
	Owner       string    `yaml:"owner,omitempty"`
	BackupOwner string    `yaml:"backup_owner,omitempty"`
	UpdatedBy   string    `yaml:"updated_by,omitempty"`
	Created     time.Time `yaml:"created"`
	Updated     time.Time `yaml:"updated"`
	// Sources say where the page's facts came from. They live only in the
	// file, so they come back with the page whatever happens to the database.
	Sources []Source `yaml:"sources,omitempty"`
}

// Source is one place a page's facts came from: a web address, another page,
// a command that was run, "the owner said so in chat". Checked is the day it was
// last checked, as 2026-12-01, or empty. Quote is the exact words the fact
// rests on, in one line, or empty (M14); a page without one has the same file
// as before there were quotes.
type Source struct {
	From    string `yaml:"from" json:"from"`
	Checked string `yaml:"checked,omitempty" json:"checked,omitempty"`
	Quote   string `yaml:"quote,omitempty" json:"quote,omitempty"`
}

const fence = "---\n"

// encodePage builds the bytes of a page file. The content is kept exactly.
func encodePage(h header, content string) ([]byte, error) {
	info, err := yaml.Marshal(h)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.WriteString(fence)
	out.Write(info)
	out.WriteString(fence)
	out.WriteString(content)
	return out.Bytes(), nil
}

var errNotAPage = i18n.Err("err_not_a_page")

// decodePage reads a page file. Fipni ends every line of the info block with
// "\n"; some editors on Windows turn that into "\r\n" when a person saves the
// file, and it is read just the same. The content is kept exactly, line ends too.
func decodePage(data []byte) (header, string, error) {
	var h header
	rest, ok := cutFence(string(data))
	if !ok {
		return h, "", errNotAPage
	}
	for at := 0; ; {
		next := strings.Index(rest[at:], "\n---")
		if next < 0 {
			return h, "", errNotAPage
		}
		end := at + next // of the line before the dashes
		at = end + 1
		content, ok := cutFence(rest[at:])
		if !ok {
			continue // a line that only starts with dashes
		}
		if err := yaml.Unmarshal([]byte(strings.TrimSuffix(rest[:end], "\r")), &h); err != nil {
			return h, "", i18n.Err("err_pair", errNotAPage, err)
		}
		return h, content, nil
	}
}

// cutFence takes the line that opens or closes the info block off the start of a
// text, whichever way the line ends.
func cutFence(text string) (rest string, ok bool) {
	rest, ok = strings.CutPrefix(text, fence)
	if !ok {
		rest, ok = strings.CutPrefix(text, strings.TrimSuffix(fence, "\n")+"\r\n")
	}
	return rest, ok
}

const (
	maxPathBytes    = 800
	maxSegmentBytes = 100
)

// Names that Windows refuses to use for files.
var reservedNames = []string{"con", "prn", "aux", "nul",
	"com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9",
	"lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9"}

// ValidPath checks a page path such as "projects/garden/watering-plan". The
// rules keep every path a safe file name on Linux, macOS and Windows. Only
// small letters are allowed because some systems treat "Notes" and "notes" as
// the same file. Letters such as ñ and á are fine. Titles can hold any text.
func ValidPath(p string) error {
	bad := func(key string, args ...any) error {
		return i18n.Err("err_pair", ErrInvalidPath, i18n.Err(key, args...))
	}
	if p == "" || len(p) > maxPathBytes || !utf8.ValidString(p) {
		return bad("err_path_text")
	}
	for _, part := range strings.Split(p, "/") {
		switch {
		case part == "":
			return bad("err_path_empty_part")
		case len(part) > maxSegmentBytes:
			return bad("err_path_long_part")
		case strings.HasPrefix(part, ".") || strings.HasSuffix(part, "."):
			return bad("err_path_dot")
		case strings.HasSuffix(part, ".md"):
			return bad("err_path_md")
		}
		if base, _, _ := strings.Cut(part, "."); slices.Contains(reservedNames, base) {
			return bad("err_path_windows", base)
		}
		for _, r := range part {
			small := unicode.IsLetter(r) && unicode.ToLower(r) == r
			if !small && !unicode.IsDigit(r) && r != '-' && r != '_' && r != '.' {
				return bad("err_path_letters")
			}
		}
	}
	return nil
}

func validID(id string) bool {
	return len(id) == 32 && strings.Trim(id, "0123456789abcdef") == ""
}

// ValidName reports whether a name follows the one rule for the names of
// agents, rule packs and templates: 1 to 32 small English letters, digits,
// '-' or '_', starting with a letter or digit.
func ValidName(name string) bool {
	if len(name) < 1 || len(name) > 32 || name[0] == '-' || name[0] == '_' {
		return false
	}
	return strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789-_") == ""
}

// ValidAgentName reports whether a name can belong to an agent: a valid name
// that is not the one the log uses for the person.
func ValidAgentName(name string) bool { return ValidName(name) && name != Person }
