package test

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/fipni-app/fipni/internal/config"
)

// The docs must keep up with the program: every REST route is in api.md,
// every MCP tool in connect.md, and every command in the help, in both
// languages. At M6, docs that had fallen behind the program were found only
// by checking by hand; these tests make the check permanent.

func read(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// placeholder is a path part such as {id}, {number} or {path...}.
var placeholder = regexp.MustCompile(`\{[a-z.]+\}`)

func TestEveryRouteIsDocumented(t *testing.T) {
	code := read(t, "../internal/api/api.go")
	docs := placeholder.ReplaceAllString(read(t, "../docs/api.md"), "{}")
	routes := regexp.MustCompile(`HandleFunc\("([A-Z]+ /api/v1/[^"]*)"`).FindAllStringSubmatch(code, -1)
	if len(routes) < 20 {
		t.Fatalf("found only %d routes: the pattern no longer matches the code", len(routes))
	}
	for _, r := range routes {
		route := placeholder.ReplaceAllString(r[1], "{}")
		if !strings.Contains(docs, "`"+route) {
			t.Errorf("%s is not in docs/api.md", r[1])
		}
	}
}

func TestEveryToolIsDocumented(t *testing.T) {
	code := read(t, "../internal/mcp/mcp.go")
	docs := read(t, "../docs/connect.md")
	tools := regexp.MustCompile(`\b(?:looks|changes)\("([a-z_]+)"`).FindAllStringSubmatch(code, -1)
	if len(tools) < 20 {
		t.Fatalf("found only %d tools: the pattern no longer matches the code", len(tools))
	}
	for _, tool := range tools {
		if !strings.Contains(docs, "`"+tool[1]+"`") {
			t.Errorf("tool %s is not in docs/connect.md", tool[1])
		}
	}
}

func TestEveryCommandIsInTheHelp(t *testing.T) {
	code := read(t, "../internal/cli/cli.go")
	_, dispatch, _ := strings.Cut(code, "switch command {\n\tcase \"serve\"")
	var commands []string
	for _, c := range regexp.MustCompile(`\tcase ([^:]+):`).FindAllStringSubmatch("\tcase \"serve\""+dispatch, -1) {
		for _, name := range strings.Split(c[1], ",") {
			name = strings.Trim(strings.TrimSpace(name), `"`)
			if !strings.HasPrefix(name, "-") {
				commands = append(commands, name)
			}
		}
	}
	if len(commands) < 25 {
		t.Fatalf("found only %d commands: the pattern no longer matches the code", len(commands))
	}
	typed := map[string]string{}
	for _, lang := range []string{"en", "es"} {
		var messages map[string]string
		if err := json.Unmarshal([]byte(read(t, "../internal/i18n/messages/"+lang+".json")), &messages); err != nil {
			t.Fatal(err)
		}
		for _, name := range commands {
			if !regexp.MustCompile(`(?m)^  ` + regexp.QuoteMeta(name) + `\b`).MatchString(messages["usage"]) {
				t.Errorf("%s: the help does not list %q", lang, name)
			}
		}
		// Second words too, such as "service restart": the same lines in each language.
		typed[lang] = strings.Join(helpCommand.FindAllString(messages["usage"], -1), "\n")
	}
	if typed["en"] != typed["es"] {
		t.Errorf("the help lists other commands in Spanish than in English:\n%s\n--- and in English:\n%s", typed["es"], typed["en"])
	}
}

// helpCommand is what is to be typed in a line of the help: one word or two.
var helpCommand = regexp.MustCompile(`(?m)^  [a-z][a-z-]*(?: [a-z][a-z-]*)?\b`)

// Every command in the help is named in the docs for people, as "fipni
// COMMAND", in English and in Spanish, so the person can find out what it
// does. A help line's second word counts when it is a word to type, such as
// "tidy dismiss" or "rules on"; one in capitals is a value, such as NAME.
// Found missing at M12 step 7: no doc existed for the person's side of
// "fipni tidy" until then, though it was in the help.
func TestEveryCommandIsDocumented(t *testing.T) {
	var messages map[string]string
	if err := json.Unmarshal([]byte(read(t, "../internal/i18n/messages/en.json")), &messages); err != nil {
		t.Fatal(err)
	}
	var commands []string
	for _, m := range regexp.MustCompile(`(?m)^  ([a-z][a-z-]*(?: [a-z][a-z-]*)?)(?:\s|$)`).FindAllStringSubmatch(messages["usage"], -1) {
		if m[1] != "help" { // "fipni help" shows the help itself
			commands = append(commands, m[1])
		}
	}
	if len(commands) < 40 || !slices.Contains(commands, "tidy dismiss") {
		t.Fatalf("found %d commands: the pattern no longer matches the help", len(commands))
	}
	docs := map[string]string{}
	for lang, pattern := range map[string]string{"en": "../docs/*.md", "es": "../docs/es/*.md"} {
		files, _ := filepath.Glob(pattern)
		files = append(files, map[string]string{"en": "../README.md", "es": "../docs/es/README.md"}[lang])
		for _, file := range files {
			switch filepath.Base(file) {
			case "PLAN.md", "decisions.md", "licenses.md", "cleanup-review.md":
				continue // a record of the build, or local notes kept out of the repository
			}
			docs[lang] += read(t, file)
		}
	}
	for _, lang := range []string{"en", "es"} {
		for _, command := range commands {
			if !strings.Contains(docs[lang], "fipni "+command) {
				t.Errorf("%s: no doc names \"fipni %s\"", lang, command)
			}
		}
	}
}

// Every option of "fipni setup apply" is in docs/setup.md with its setting,
// and so is every safety setting it refuses, so the doc says what the
// wizard can and cannot change.
func TestEverySetupOptionIsDocumented(t *testing.T) {
	code := read(t, "../internal/cli/setup.go")
	docs := read(t, "../docs/setup.md")
	options := regexp.MustCompile(`\{"([a-z-]+)", "([a-z_]+)"\}`).FindAllStringSubmatch(code, -1)
	if len(options) < 7 {
		t.Fatalf("found only %d options: the pattern no longer matches the code", len(options))
	}
	for _, o := range options {
		if !strings.Contains(docs, "`--"+o[1]+"`") || !strings.Contains(docs, "`"+o[2]+"`") {
			t.Errorf("--%s (%s) is not in docs/setup.md", o[1], o[2])
		}
	}
	_, list, _ := strings.Cut(code, "var safetyOptions = []string{")
	list, _, _ = strings.Cut(list, "}")
	safety := regexp.MustCompile(`"([a-z-]+)"`).FindAllStringSubmatch(list, -1)
	if len(safety) < 4 {
		t.Fatalf("found only %d safety settings: the pattern no longer matches the code", len(safety))
	}
	for _, s := range safety {
		if setting := strings.ReplaceAll(s[1], "-", "_"); !strings.Contains(docs, "`"+setting+"`") {
			t.Errorf("the safety setting %s is not named in docs/setup.md", setting)
		}
	}
	_, list, _ = strings.Cut(code, "var aiOptions = []string{")
	list, _, _ = strings.Cut(list, "}")
	ai := regexp.MustCompile(`"([a-z-]+)"`).FindAllStringSubmatch(list, -1)
	if len(ai) < 2 {
		t.Fatalf("found only %d AI helper settings: the pattern no longer matches the code", len(ai))
	}
	for _, s := range ai {
		if setting := strings.ReplaceAll(s[1], "-", "_"); !strings.Contains(docs, "`"+setting+"`") {
			t.Errorf("the AI helper's setting %s is not named in docs/setup.md", setting)
		}
	}
}

// Every doc for people has a Spanish copy in docs/es, kept in step: the same
// headings at the same levels, the same number of code blocks, and the same
// commands in them (their # comments are translated, the commands are not).
// licenses.md is a record of the build and stays in English; the other names
// skipped are a maintainer's local notes, kept out of the repository.
func TestSpanishDocsKeepUp(t *testing.T) {
	english, err := filepath.Glob("../docs/*.md")
	if err != nil {
		t.Fatal(err)
	}
	pairs := map[string]string{"../README.md": "../docs/es/README.md"}
	for _, file := range english {
		switch filepath.Base(file) {
		case "PLAN.md", "decisions.md", "licenses.md", "cleanup-review.md":
			continue
		}
		pairs[file] = "../docs/es/" + filepath.Base(file)
	}
	if len(pairs) < 13 {
		t.Fatalf("only %d docs found", len(pairs))
	}
	for en, es := range pairs {
		if _, err := os.Stat(es); err != nil {
			t.Errorf("%s has no Spanish copy: %s", en, es)
			continue
		}
		a, b := docShape(read(t, en)), docShape(read(t, es))
		if !slices.Equal(a.headings, b.headings) {
			t.Errorf("%s: heading levels differ from %s:\n  en %v\n  es %v", es, en, a.headings, b.headings)
		}
		if a.blocks != b.blocks {
			t.Errorf("%s: %d code blocks, %s has %d", es, b.blocks, en, a.blocks)
		}
		if !slices.Equal(a.commands, b.commands) {
			t.Errorf("%s: its commands differ from %s's:\n  en %q\n  es %q", es, en, a.commands, b.commands)
		}
	}
}

type shape struct {
	headings []int    // the level of each heading, in order
	blocks   int      // fenced code blocks
	commands []string // command lines in code blocks, without # comments
}

var commandLine = regexp.MustCompile(`^\s*(fipni|sudo|curl|docker|\./|CGO_ENABLED|systemctl|journalctl)\b`)

func docShape(text string) shape {
	var s shape
	inBlock := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "```") {
			if !inBlock {
				s.blocks++
			}
			inBlock = !inBlock
			continue
		}
		if inBlock {
			if commandLine.MatchString(line) {
				command, _, _ := strings.Cut(line, " #")
				s.commands = append(s.commands, strings.Join(strings.Fields(command), " "))
			}
			continue
		}
		if level := len(line) - len(strings.TrimLeft(line, "#")); level > 0 && strings.HasPrefix(line[level:], " ") {
			s.headings = append(s.headings, level)
		}
	}
	return s
}

// Every relative link and picture in the docs, English and Spanish, and in the
// files at the top of the repository, leads to a file that exists.
func TestDocLinksLeadSomewhere(t *testing.T) {
	files, _ := filepath.Glob("../docs/*.md")
	spanish, _ := filepath.Glob("../docs/es/*.md")
	files = append(append(files, spanish...), "../README.md", "../CHANGELOG.md", "../ROADMAP.md", "../SECURITY.md", "../CONTRIBUTING.md")
	link := regexp.MustCompile(`\]\(([^)\s]+)\)|<(?:a|img|source)\s[^>]*(?:href|src|srcset)="([^"]+)"`)
	checked := 0
	for _, file := range files {
		for _, m := range link.FindAllStringSubmatch(read(t, file), -1) {
			m[1] += m[2] // one of the two is empty
			target, anchor, _ := strings.Cut(m[1], "#")
			if target == "..." || strings.Contains(target, "://") || strings.HasPrefix(target, "/") {
				continue // the web, or a page path in an example
			}
			checked++
			if target == "" { // within the page
				target = filepath.Base(file)
			}
			path := filepath.Join(filepath.Dir(file), target)
			if _, err := os.Stat(path); err != nil {
				t.Errorf("%s links to %s, which does not exist", file, m[1])
			} else if anchor != "" && strings.HasSuffix(target, ".md") && !slices.Contains(anchors(read(t, path)), anchor) {
				t.Errorf("%s links to %s, but %s has no heading with that anchor", file, m[1], target)
			}
		}
	}
	if checked < 30 {
		t.Errorf("only %d links checked: the search is broken", checked)
	}
}

// Both READMEs begin with the logo, which is their title: its words are there for whoever
// cannot see it. GitHub shows the one with white letters in its dark theme. Under it, also in
// the middle of the page, are the quick links, what Fipni is, and the badges.
func TestReadmesBeginWithTheLogo(t *testing.T) {
	for file, c := range map[string]struct{ up, links, what string }{
		"../README.md":         {"", "**Quick links:** [", "**Self-hosted "},
		"../docs/es/README.md": {"../../", "**Enlaces rápidos:** [", "**Memoria compartida"},
	} {
		text := read(t, file)
		title := `<div align="center">

<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="` + c.up + `logo/wordmark-dark.svg">
    <img src="` + c.up + `logo/wordmark-light.svg" alt="Fipni" height="64">
  </picture>
</h1>

` + c.links
		if !strings.HasPrefix(text, title) {
			t.Errorf("%s begins with\n%.420s\nwant\n%s", file, text, title)
		}
		middle, _, _ := strings.Cut(text, "\n\n</div>\n\n") // without the empty lines GitHub shows Markdown as it is typed
		if parts := strings.Split(middle, "\n\n"); len(parts) != 5 || !strings.HasPrefix(parts[3], c.what) || strings.Count(parts[4], "\n[![") != 5 {
			t.Errorf("%s: in the middle are %q", file, parts)
		}
	}
}

// The proxy guide's settings are copied as they stand, so what keeps them safe
// stays in them, the same in both languages. Nginx passes a browser's own
// X-Forwarded-For on when it is not told to write it, which would let a browser
// claim any address (tried on 2026-12-22), and does not check the certificate of
// an encrypted address unless asked. It also writes down each address it is asked
// for, with the code of a one-time link. And each proxy answers at one private
// address, not at a public one that the computer may have.
func TestProxyGuideKeepsItsSafeLines(t *testing.T) {
	block := regexp.MustCompile("(?s)```(nginx|caddyfile)\n(.*?)```")
	en := block.FindAllStringSubmatch(read(t, "../docs/reverse-proxy.md"), -1)
	es := block.FindAllStringSubmatch(read(t, "../docs/es/reverse-proxy.md"), -1)
	if len(en) != 5 || len(es) != len(en) {
		t.Fatalf("%d and %d blocks of settings, want 5", len(en), len(es))
	}
	nginx, sites := 0, 0
	at := map[string]*regexp.Regexp{"nginx": regexp.MustCompile(`(?m)^    listen (.*):443 ssl;$`), "caddyfile": regexp.MustCompile(`(?m)^    bind (.*)$`)}
	for i := range en {
		if first, _, _ := strings.Cut(en[i][2], "\n"); strings.HasSuffix(first, " {") && !strings.HasPrefix(first, " ") { // a whole site, not a part of one
			m := at[en[i][1]].FindAllStringSubmatch(en[i][2], -1)
			if len(m) != 1 || !config.Private(net.ParseIP(m[0][1])) || strings.Count(en[i][2], "listen ") > 1 {
				t.Errorf("block %d does not answer at one private address only:\n%s", i+1, en[i][2])
			}
			if off := strings.Contains(en[i][2], "\n    access_log off;\n"); en[i][1] == "nginx" && !off || regexp.MustCompile(`(?m)^\s*log\b`).MatchString(en[i][2]) {
				t.Errorf("block %d writes down the addresses it is asked for:\n%s", i+1, en[i][2])
			}
			sites++
		}
		if en[i][0] != es[i][0] {
			t.Errorf("block %d is not the same in Spanish:\n%s\n%s", i+1, en[i][0], es[i][0])
		}
		lines := []string{"tls_trust_pool file "}
		if en[i][1] == "nginx" {
			nginx++
			for _, line := range []string{"Host $host;", "X-Forwarded-For $proxy_add_x_forwarded_for;", "X-Forwarded-Proto $scheme;"} {
				if !strings.Contains(en[i][2], "\n        proxy_set_header "+line+"\n") {
					t.Errorf("Nginx, block %d: no line that writes %s", i+1, line)
				}
			}
			lines = []string{"proxy_ssl_verify on;", "proxy_ssl_trusted_certificate ", "proxy_ssl_name "}
		}
		for _, line := range lines {
			if strings.Contains(en[i][2], "https://") && !strings.Contains(en[i][2], "\n        "+line) && !strings.Contains(en[i][2], "\n            "+line) {
				t.Errorf("block %d goes to an encrypted address without %q", i+1, line)
			}
		}
	}
	if nginx != 2 || sites != 4 {
		t.Errorf("%d blocks for Nginx, want 2; %d whole sites, want 4", nginx, sites)
	}
}

// anchors are the link targets of a doc's headings, made as GitHub makes
// them: small letters, spaces to "-", punctuation left out, accents kept.
func anchors(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		title := strings.TrimLeft(line, "#")
		if title == line || !strings.HasPrefix(title, " ") {
			continue
		}
		var b strings.Builder
		for _, r := range strings.ToLower(strings.TrimSpace(title)) {
			switch {
			case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
				b.WriteRune(r)
			case r == ' ':
				b.WriteRune('-')
			}
		}
		out = append(out, b.String())
	}
	return out
}

// The short guide for agents that use REST (M15): one page per language that
// is also a skill, so it starts with a skill's name and description, and an
// agent reads all of it, so it stays at most 4,000 bytes. Its calls are real
// routes, and each one keeps the error in sight: a refusal or a warning that a
// filter hides never reaches the model. Since the step 10 review: the key
// reaches curl only through its standard input, each filter keeps what changes
// the agent's next step, an example that changes something names no real
// to-do, and both languages run the same code but for their placeholders.
func TestRESTGuide(t *testing.T) {
	const limit = 4000
	docs := read(t, "../docs/api.md")
	var routes []*regexp.Regexp
	for _, m := range regexp.MustCompile("`([A-Z]+) (/api/v1/[^`?]*)").FindAllStringSubmatch(docs, -1) {
		pattern := regexp.QuoteMeta(m[1] + " " + m[2])
		pattern = strings.ReplaceAll(pattern, `\{path\}`, `.+`)
		pattern = regexp.MustCompile(`\\\{[a-z]+\\\}`).ReplaceAllString(pattern, `[^/]+`)
		routes = append(routes, regexp.MustCompile("^"+pattern+"$"))
	}
	if len(routes) < 20 {
		t.Fatalf("found only %d routes in docs/api.md: the pattern no longer matches it", len(routes))
	}
	call := regexp.MustCompile(`(?m)^fipni_api ([A-Z]+) '?(/api/v1/[^ '?]*)[^|\n]*(?:\| (.*))?$`)
	// The Spanish guide's placeholders, read as the English ones.
	spanish := strings.NewReplacer("PALABRA+PALABRA", "WORD+WORD", "TU-NOMBRE", "YOUR-NAME", "AGENTE", "AGENT", "ID_TAREA", "TODO_ID")
	// What a filter must keep besides the error: a search that matched only
	// some words, where a moved page is now, that a page no longer holds, and
	// what Fipni warns about.
	keeps := []struct {
		route  *regexp.Regexp
		fields []string
	}{
		{regexp.MustCompile(`^GET /api/v1/search$`), []string{"partial", "replaced"}},
		{regexp.MustCompile(`^GET /api/v1/pages/`), []string{"warnings", "replaced"}},
		{regexp.MustCompile(`^(POST|PUT) /api/v1/pages`), []string{"warnings"}},
	}
	number := regexp.MustCompile(`/[0-9]+(/|$)`)
	// zsh does not split ${3:+a "$3"} into two words, as bash does.
	oneWord := regexp.MustCompile(`\$\{[^}]* [^}]*\}`)
	var code [2][]string
	for i, file := range []string{"../docs/rest-guide.md", "../docs/es/rest-guide.md"} {
		guide := read(t, file)
		if len(guide) > limit {
			t.Errorf("%s is %d bytes; at most %d", file, len(guide), limit)
		}
		if i == 1 {
			guide = spanish.Replace(guide)
		}
		if !regexp.MustCompile(`^---\nname: fipni-rest(-es)?\ndescription: .+\n---\n`).MatchString(guide) {
			t.Errorf("%s does not start with a skill's name and description", file)
		}

		// The key: from FIPNI_KEY_FILE (in connect.md, FIPNI_KEY is the key
		// itself), through printf, which is part of the shell, to curl's
		// standard input; never on a command line, where others can see it.
		code[i] = blockLines(guide)
		curls := 0
		for _, line := range code[i] {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "curl ") {
				curls++
				if !strings.HasPrefix(line, "curl -q ") || !strings.Contains(line, " -K - ") {
					t.Errorf("%s: curl must start with -q (no .curlrc) and read the key with -K -: %s", file, line)
				}
				if oneWord.MatchString(line) {
					t.Errorf("%s: in zsh, %s is one word: %s", file, oneWord.FindString(line), line)
				}
			}
			if strings.Contains(line, "Bearer") && !strings.HasPrefix(line, "printf ") {
				t.Errorf("%s: the key must reach curl only through printf and -K -: %s", file, line)
			}
		}
		if curls != 1 {
			t.Errorf("%s: %d curl lines, want the one in fipni_api", file, curls)
		}
		if strings.Count(guide, `"$(cat "$FIPNI_KEY_FILE")"`) != 1 || regexp.MustCompile(`FIPNI_KEY\b`).MatchString(guide) {
			t.Errorf("%s: the key file must be FIPNI_KEY_FILE, read once, and FIPNI_KEY never used", file)
		}

		found := call.FindAllStringSubmatch(guide, -1)
		if len(found) < 10 {
			t.Fatalf("%s: found only %d calls: the pattern no longer matches the guide", file, len(found))
		}
		started := false
		for _, c := range found {
			route := c[1] + " " + c[2]
			started = started || route == "GET /api/v1/start"
			if !slices.ContainsFunc(routes, func(r *regexp.Regexp) bool { return r.MatchString(route) }) {
				t.Errorf("%s: %s is not a route in docs/api.md", file, route)
			}
			if c[1] != "GET" && number.MatchString(c[2]) {
				t.Errorf("%s: %s changes a real to-do or request if copied: use a placeholder", file, route)
			}
			filter := c[3]
			python := strings.Contains(filter, `d.get("error") or`)
			if filter != "jq ." && !strings.HasPrefix(filter, "jq '.error // ") && !strings.HasPrefix(filter, "jq 'select(.error) // ") && !python {
				t.Errorf("%s: %s: the filter can hide an error: %s", file, route, filter)
			}
			if c[1] == "PUT" && !strings.HasPrefix(filter, "jq 'select(.error) // ") {
				t.Errorf("%s: %s: on 403 approval_needed the filter must keep the approval: %s", file, route, filter)
			}
			if filter == "jq ." {
				continue
			}
			want := []string{}
			for _, k := range keeps {
				if k.route.MatchString(route) {
					want = append(want, k.fields...)
				}
			}
			if strings.HasPrefix(route, "GET /api/v1/pages/") && !python {
				want = append(want, "path") // where a moved page is now
			}
			for _, field := range want {
				if !regexp.MustCompile(`\b` + field + `\b`).MatchString(filter) {
					t.Errorf("%s: %s: the filter drops %s: %s", file, route, field, filter)
				}
			}
		}
		if !started {
			t.Errorf("%s does not call GET /api/v1/start", file)
		}
	}
	if !slices.Equal(code[0], code[1]) {
		t.Errorf("the guides' code differs, placeholders aside:\n  en %q\n  es %q", code[0], code[1])
	}
}

// blockLines are the lines of a doc's code blocks, without "  #" comments.
func blockLines(text string) []string {
	var lines []string
	inBlock := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "```") {
			inBlock = !inBlock
			continue
		}
		if inBlock {
			line, _, _ = strings.Cut(line, "  #")
			lines = append(lines, strings.TrimRight(line, " "))
		}
	}
	return lines
}
