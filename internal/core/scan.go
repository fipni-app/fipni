package core

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/i18n"
)

// The write scanner looks for secrets in page text before it is saved. It is a
// net, not a guarantee: it knows common shapes of keys and tokens, and lines
// such as "PASSWORD=...". What it finds is refused, never rewritten, and the
// value it matched is never shown, logged or kept.

// Kinds of secret-like text.
const (
	SecretPrivateKey = "private_key" // a private key block
	SecretToken      = "token"       // a key or token in a known format
	SecretPassword   = "password"    // a password or token given a value, or a password in an address
)

type pattern struct {
	kind string
	re   *regexp.Regexp
	// end is set for a block that runs over several lines, such as a private
	// key: the block ends at the first line from here that contains it.
	end string
}

var patterns = []pattern{
	// Private key blocks: PEM ("BEGIN RSA PRIVATE KEY" and the like), OpenSSH, PGP.
	{SecretPrivateKey, regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`), "-----END "},
	{SecretPrivateKey, regexp.MustCompile(`PuTTY-User-Key-File-\d+:`), "Private-MAC:"},
	{SecretPrivateKey, regexp.MustCompile(`AGE-SECRET-KEY-1[0-9A-Z]{50,}`), ""},

	// Tokens whose shape gives them away.
	// Fipni's own keys and codes, also with the "fifi_" start they had before
	// the program was renamed: agents still hold keys made then.
	{SecretToken, regexp.MustCompile(`(?:fipni|fifi)_(?:key_[0-9a-f]{64}|invite_[0-9a-f]{40}|login_[0-9a-f]{40}|session_[0-9a-f]{64})`), ""},
	{SecretToken, regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{36,}`), ""},
	{SecretToken, regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{22,}`), ""},
	{SecretToken, regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`), ""},
	{SecretToken, regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{10,}`), ""},
	{SecretToken, regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}(?:\.[A-Za-z0-9_-]+)*`), ""},
	{SecretToken, regexp.MustCompile(`\bdo[opr]_v1_[0-9a-f]{64}`), ""},
	{SecretToken, regexp.MustCompile(`\bhf_[A-Za-z0-9]{30,}`), ""},
	{SecretToken, regexp.MustCompile(`\bxai-[A-Za-z0-9]{40,}`), ""},
	// A Telegram bot's token, also where an address joins it to the word "bot".
	{SecretToken, regexp.MustCompile(`\d{5,16}:A[A-Za-z0-9_-]{34,}`), ""},
	{SecretToken, skKey, ""},
	{SecretToken, regexp.MustCompile(`\b[rs]k_(?:live|test)_[0-9A-Za-z]{16,}`), ""},
	{SecretToken, regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}`), ""},
	{SecretToken, regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`), ""},
	{SecretToken, regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]{20,}`), ""},

	// A password in an address, such as scheme://user:password@host.
	{SecretPassword, regexp.MustCompile(`\b[a-zA-Z][a-zA-Z0-9+.-]*://[^/\s:@]+:([^/\s@]{3,})@`), ""},
	// A name that means "secret", then a value: see namedValues.
	{SecretPassword, secretLabel, ""},
}

// skKey is the key shape of OpenAI, Anthropic and others (sk-), and of Tailscale
// (tskey-). It must also hold a digit: without one it is a page's name, such as
// sk-learn-for-beginners.
var skKey = regexp.MustCompile(`\b(?:sk|tskey)-[A-Za-z0-9_-]{20,}`)

const (
	// A name that means "secret". It must end with the word, so "tokenizer:
	// unicode61" is not one. The ñ may be one character, or an n and its mark,
	// or a plain n.
	secretWord = `(?i)(pass(?:word|wd|phrase)?|contrase(?:ñ|n\x{303}?)a|secret(?:[_-]?key)?|token|api[_-]?key|access[_-]?key|private[_-]?key|client[_-]?secret|credentials?)`
	// Quotes and Markdown marks, as in "name": and **name**:
	labelMarks = `["'*_~\x60]*`
	// What may stand before the value: marks that close the name's, as in
	// **name:** value, then a quote or a code mark that opens the value.
	beforeValue = `\s*(?:[*_~\x60]+\s+)?(?:[*_~]*["'\x60])?`
)

// secretLabel is a name that means "secret", then : or =, up to where its value
// starts. In a row of a table (tableLabel), the value may also stand in the next
// cell: | name | value |.
var (
	secretLabel = regexp.MustCompile(secretWord + labelMarks + `\s*[:=]` + beforeValue)
	tableLabel  = regexp.MustCompile(secretWord + labelMarks + `\s*(?:[:=]?` + labelMarks + `\s*\||[:=])` + beforeValue)
)

// matches lists the secret-like pieces of one line, each as its start and its
// end. Where a pattern marks the value (as in PASSWORD=value), the piece is
// only the value. The write scanner and the redaction both use it.
func (p pattern) matches(line string) [][2]int {
	if p.re == secretLabel {
		return namedValues(line)
	}
	var out [][2]int
	for _, m := range p.re.FindAllStringSubmatchIndex(line, -1) {
		from, to := m[0], m[1]
		if len(m) > 2 {
			from, to = m[2], m[3]
			if placeholder(line[from:to], line[from:to]) {
				continue
			}
		}
		if p.re == skKey && !strings.ContainsAny(line[from:to], "0123456789") {
			continue
		}
		out = append(out, [2]int{from, to})
	}
	return out
}

// markdown holds the marks that may stand at either end of a value without being
// part of it: bold, italics, strikethrough, and the bar of a table.
const markdown = "*_~|"

// namedValues lists the values in a line that a secret-like name stands before
// and that look like a secret. A value runs to the next space, quote, comma or
// semicolon, and in a row of a table to the end of its cell.
func namedValues(line string) [][2]int {
	label, table := secretLabel, strings.HasPrefix(strings.TrimLeft(line, " \t"), "|")
	if table {
		label = tableLabel
	}
	var out [][2]int
	done := 0 // what comes before this has been judged
	for _, m := range label.FindAllStringSubmatchIndex(line, -1) {
		from := m[1]
		// Only the short name is the end of ordinary words: compass, bypass.
		if m[0] < done || strings.EqualFold(line[m[2]:m[3]], "pass") && !startsWord(line, m[0]) {
			continue
		}
		to := from + valueEnd(line[from:], table)
		value := line[from:to]
		// The marks and punctuation around a value do not make a plain word a
		// secret. The punctuation may be part of it, so it counts for the length.
		core := strings.TrimRight(value, markdown+".:!?)]}>…")
		core = strings.TrimLeft(core, markdown+"([{<")
		start := to - len(strings.TrimLeft(value, markdown))
		switch {
		case utf8.RuneCountInString(value)-marksAround(value, core) < 8:
		case placeholder(strings.Trim(value, markdown), line[start:]):
			done = to
		case datedPass(line, m[0]) || opensCommand(line, from):
			// Not the secret, but the rest of the line may hold one.
		case digitOrSymbol(core) && !onlyDate.MatchString(core):
			out = append(out, [2]int{from, to})
			done = to
		}
		// A value let through for another reason may end in a name of its own,
		// as in "Token: password: ...", so the next name is looked at too.
	}
	return out
}

// onlyDate is a date and nothing more, as in | Token | 2026-12-14 |: when a
// secret was made or changed, not the secret.
var onlyDate = regexp.MustCompile(`^\d{4}-(?:0[1-9]|1[0-2])-(?:0[1-9]|[12]\d|3[01])$`)

// datedPassShape is a round of work with its date, then the first of a list of
// packages: "The 2026-12-17 pass: libtiff6 4.7, ntfy". A package is in small
// letters, digits, and + - . signs; a comma must follow it or its version.
var datedPassShape = regexp.MustCompile(`^\s?(?i:the) \d{4}-(?:0[1-9]|1[0-2])-(?:0[1-9]|[12]\d|3[01]) pass: [a-z][a-z0-9.+-]*(?: \d[\d.]*)?, `)

// datedPass reports whether the name at this place in the line is the word
// "pass" in such a list. Every part of the shape must be there, because the name
// of a package alone (libtiff6) looks like a weak password.
func datedPass(line string, at int) bool {
	// From the character before "The", if there is one: it must be a space.
	return datedPassShape.MatchString(line[max(0, at-len(" The 2026-12-17 ")):])
}

// commandShape is one or more settings and then a command, as in
// DISPLAY=:0 SUDO_ASKPASS=/usr/bin/ask sudo. Each setting must be the number of a
// screen or a file path: any other may be a secret (MYSQL_PWD=...).
var commandShape = regexp.MustCompile(`^(?:[A-Z][A-Z0-9_]*=(?::\d+(?:\.\d+)?|/[\w./-]+) )+[a-z]`)

// opensCommand reports whether the value that starts here is such a command,
// written as code: the sentence before it ended in a word such as "password:".
func opensCommand(line string, from int) bool {
	return line[from-1] == '`' && commandShape.MatchString(line[from:])
}

// valueEnd returns where the value that starts a text ends. In a table a bar ends
// it, but not one written \|, which is a character of the cell.
func valueEnd(text string, table bool) int {
	for i, r := range text {
		if strings.ContainsRune("\t\n\f\r \"'`,;", r) || table && r == '|' && !strings.HasSuffix(text[:i], `\`) {
			return i
		}
	}
	return len(text)
}

// marksAround counts the Markdown marks of a value that stand before or after
// its core.
func marksAround(value, core string) int {
	before, after, _ := strings.Cut(value, core)
	n := 0
	for _, r := range before + after {
		if strings.ContainsRune(markdown, r) {
			n++
		}
	}
	return n
}

// startsWord reports whether a word starts at this place in the line: after
// anything but a letter (DB_PASS), or where a joined name goes on with a capital
// (dbPass, DBPass). So "compass" holds no "pass".
func startsWord(line string, at int) bool {
	before, _ := utf8.DecodeLastRuneInString(line[:at])
	if !unicode.IsLetter(before) {
		return true
	}
	first, size := utf8.DecodeRuneInString(line[at:])
	second, _ := utf8.DecodeRuneInString(line[at+size:])
	return unicode.IsUpper(first) && (unicode.IsLower(before) || unicode.IsLower(second))
}

// digitOrSymbol reports whether a value holds anything but letters (with their
// accents) and the - _ . that join words. Without it, the value is taken for
// ordinary words.
func digitOrSymbol(value string) bool {
	return strings.ContainsFunc(value, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && !strings.ContainsRune("-_.", r)
	})
}

var (
	// What starts with one of these is not a secret, whatever follows it:
	// <in Fipni secrets>, a command $(...), a link [text](address) or [[page]],
	// and a file path, also one that starts with a variable. (The ~ of ~/ is
	// left out before this is asked, as a Markdown mark.)
	placeholderStart = regexp.MustCompile(`^(?:<[^<>]*>|\$\([^()]*\)|!?\[?\[[^\[\]]*\][(\[\]]|(?:\.\.?|\$\w+|\$\{\w+\})?/)`)
	// The whole value is one or more of these, with marks or punctuation after
	// each: ${NAME}, {{name}}, [words], %NAME%, $NAME, $name, $env:NAME.
	placeholderWhole = regexp.MustCompile(`^(?:(?:\$?\{+[^{}]*\}+|\[[^\[\]0-9]*\]|%\w+%|\$(?i:env:)?(?:[A-Z_][A-Z0-9_]*|[a-z_]+))[*_~|.:!?)\]}>…]*)+$`)
)

// placeholder reports whether a value is clearly not a real secret, such as
// <in Fipni secrets>, ${TOKEN}, ******** or "changeme". A sign at its start is not
// enough: the shape must be whole. rest is the line from where the value starts,
// because a shape such as <in Fipni secrets> may hold spaces.
func placeholder(value, rest string) bool {
	if placeholderStart.MatchString(rest) || placeholderWhole.MatchString(value) {
		return true
	}
	_, size := utf8.DecodeRuneInString(value)
	if strings.Trim(value, value[:size]) == "" { // the same character repeated
		return true
	}
	lower := strings.ToLower(value)
	// "fifi-secret" is the placeholder word from before the program was renamed.
	for _, word := range []string{"changeme", "redacted", "example", "placeholder", "your_", "your-", "yourpass", "xxxxxx", "secret_here", "notreal", "fipni-secret", "fifi-secret"} {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}

// Finding is one piece of secret-like text: what kind, and where. It never
// holds the text itself.
type Finding struct {
	Field string // "title", "content" or "path", for a page
	Line  int    // counted from 1
	Kind  string
}

// FindSecrets lists the secret-like text in one field of a page.
func FindSecrets(field, text string) []Finding {
	var out []Finding
	for i, line := range strings.Split(text, "\n") {
		for _, p := range patterns {
			if len(p.matches(line)) > 0 {
				out = append(out, Finding{field, i + 1, p.kind})
			}
		}
	}
	return out
}

// ErrSecretLike means text (a page, a to-do or a rule pack) looked like it held
// a secret. Nothing was saved. The error says which field and line.
var ErrSecretLike = i18n.Err("err_secret_like")

// SecretFound is the error for a refused write. It says where, never what.
type SecretFound struct {
	Findings []Finding
}

func (e *SecretFound) Error() string {
	var where []string
	for _, f := range e.Findings {
		where = append(where, fmt.Sprintf("%s in the %s, line %d", strings.ReplaceAll(f.Kind, "_", " "), f.Field, f.Line))
	}
	return fmt.Sprintf("%v (%s). Remove it, or write a placeholder such as <in Fipni secrets>", ErrSecretLike, strings.Join(where, "; "))
}

func (e *SecretFound) Unwrap() error { return ErrSecretLike }

// scan refuses page text that looks like it holds a secret. Every way an agent
// writes page text goes through it: create, update, restore, and approved
// changes, which are carried out by the same three.
func scan(title, content *string) error {
	var found []Finding
	if title != nil {
		found = append(found, FindSecrets("title", *title)...)
	}
	if content != nil {
		found = append(found, FindSecrets("content", *content)...)
	}
	if len(found) > 0 {
		return &SecretFound{found}
	}
	return nil
}

// scanPath refuses a page's path that looks like it holds a secret: a path is in
// every list, link and log line. It is asked only when a path is chosen (a new
// page, a move, a page brought back to a new path), so a page that has such a
// path from before can still be changed, and moved to a better one.
func scanPath(path string) error {
	if found := FindSecrets("path", path); len(found) > 0 {
		return &SecretFound{found}
	}
	return nil
}
