package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/service"
	"github.com/fipni-app/fipni/internal/tlscert"
)

// programs are the agent programs that "connect --for" has a text for. Each text was
// tried with the real program before it was written here (docs/connect.md says with
// which version). Any other program gets the general one.
var programs = []string{"claude", "codex", "grok", "opencode"}

// programNames are the same programs as people call them.
var programNames = map[string]string{"claude": "Claude Code", "codex": "Codex", "grok": "Grok Build", "opencode": "OpenCode"}

// shell is how commands are typed on a system.
type shell struct{ windows bool }

// thisShell is this system's: PowerShell on Windows, and sh, bash or zsh elsewhere.
var thisShell = shell{windows: runtime.GOOS == "windows"}

// word is text as one word of a command.
func (s shell) word(text string) string {
	if s.windows {
		return service.PowerShell(text)
	}
	return shellWord(text)
}

// keyAlone is a command that takes everything around the key out of its file. It writes in
// the file that is there, so who may open that stays as it is, and it shows no key.
func (s shell) keyAlone(file string) string {
	name := s.word(file)
	if s.windows {
		return "Set-Content -NoNewline -LiteralPath " + name + " -Value (Get-Content -Raw -LiteralPath " + name + ").Trim()"
	}
	return `(key="$(tr -d '[:space:]' <` + name + `)" && printf '%s\n' "$key" >` + name + `)`
}

// closeFile is a command after which only the person who types it can open the file.
func (s shell) closeFile(file string) string {
	if s.windows {
		return "icacls " + s.word(file) + ` /inheritance:r /grant:r "$(whoami):F"`
	}
	return "chmod 600 " + s.word(file)
}

// variable is one that a program is started with: a text, or what a file holds.
type variable struct{ name, text, file string }

// start is a command that starts a program with these variables. A file is read when
// the command runs, so what it holds is not in the command.
//
// Only that program gets them. PowerShell has no way to write that: a variable set there
// is every later program's too, and the key would be in it for as long as the window is open.
// So the command puts back what was there before, or nothing, however the program ends.
func (s shell) start(program string, variables ...variable) string {
	var set, names []string
	for _, v := range variables {
		switch {
		case s.windows && v.file != "":
			set = append(set, "$env:"+v.name+" = Get-Content -LiteralPath "+s.word(v.file)+"; ")
		case s.windows:
			set = append(set, "$env:"+v.name+" = "+s.word(v.text)+"; ")
		case v.file != "":
			set = append(set, v.name+`="$(cat `+s.word(v.file)+`)" `)
		default:
			set = append(set, v.name+"="+s.word(v.text)+" ")
		}
		names = append(names, "$env:"+v.name)
	}
	command, all := strings.Join(set, "")+program, strings.Join(names, ", ")
	if s.windows && len(names) > 0 {
		return "& { $before = " + all + "; try { " + command + " } finally { " + all + " = $before } }"
	}
	return command
}

// caVariable is the variable in which each program looks for one more certificate to
// trust. SSL_CERT_FILE would do for Codex too, but takes the place of all the others.
var caVariable = map[string]string{"claude": "NODE_EXTRA_CA_CERTS", "codex": "CODEX_CA_CERTIFICATE",
	"grok": "GROK_EXTRA_CA_BUNDLE", "opencode": "NODE_EXTRA_CA_CERTS"}

// paste is what a person does to have a program use Fipni.
type paste struct {
	once  string // a command to type once, or a text for a settings file
	file  string // the settings file that the text is for; empty for a command
	start string // how to start the program from then on
	reads bool   // the program reads the key from its file by itself
}

// pasteFor is that for one of programs. No text holds the key: only where it is.
func pasteFor(program string, at connection, s shell) paste {
	mcp := at.address + "/mcp"
	header := "Authorization: Bearer ${FIPNI_KEY}"
	key := variable{name: "FIPNI_KEY", file: at.key}
	var extra []variable
	if at.cert != "" {
		extra = append(extra, variable{name: caVariable[program], text: at.cert})
	}
	switch program {
	case "claude":
		if s.windows {
			// Which shell runs its headersHelper there is not known, so it gets the variable.
			return paste{once: "claude mcp add --transport http --scope user fipni " + s.word(mcp) + " --header " + s.word(header),
				start: s.start("claude", append([]variable{key}, extra...)...)}
		}
		// Claude Code runs this each time it connects, and takes the header from it.
		helper := `printf '{"Authorization":"Bearer %s"}' "$(cat ` + s.word(at.key) + `)"`
		return paste{once: "claude mcp add-json --scope user fipni " + s.word(jsonText(struct {
			Type          string `json:"type"`
			URL           string `json:"url"`
			HeadersHelper string `json:"headersHelper"`
		}{"http", mcp, helper}, "")),
			start: s.start("claude", extra...), reads: true}
	case "codex":
		return paste{once: "codex mcp add fipni --url " + s.word(mcp) + " --bearer-token-env-var FIPNI_KEY",
			start: s.start("codex", append([]variable{key}, extra...)...)}
	case "grok":
		return paste{once: "grok mcp add --transport http --scope user fipni " + s.word(mcp) + " --header " + s.word(header),
			start: s.start("grok", append([]variable{key}, extra...)...)}
	default: // opencode
		type object = map[string]any
		return paste{once: jsonText(object{"mcp": object{"servers": object{"fipni": struct {
			Type    string            `json:"type"`
			URL     string            `json:"url"`
			OAuth   bool              `json:"oauth"` // off: Fipni takes a key, not a login in the browser
			Headers map[string]string `json:"headers"`
		}{"remote", mcp, false, map[string]string{"Authorization": "Bearer {env:FIPNI_KEY}"}}}}}, "  "),
			file:  filepath.Join("~", ".config", "opencode", "opencode.json"),
			start: s.start("opencode", append([]variable{key}, extra...)...)}
	}
}

// jsonText is a value as JSON that a person can read: Go would write "&" as \u0026.
func jsonText(value any, indent string) string {
	var b bytes.Buffer
	encoder := json.NewEncoder(&b)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", indent)
	if err := encoder.Encode(value); err != nil {
		return "" // cannot happen: only texts and a "false"
	}
	return strings.TrimSpace(b.String())
}

// sayPaste prints what to give to the agent's program, or, with none named, what any
// program needs.
func (e env) sayPaste(program string, at connection, s shell) {
	if program == "" {
		e.say("connect_general", at.address, at.key)
		if at.cert != "" {
			e.say("connect_general_cert", at.cert)
		}
		rest := "FIPNI_URL=" + shellWord(at.address) + " FIPNI_KEY_FILE=" + shellWord(at.key) // the guide is for sh, also on Windows
		e.say("connect_rest", rest)
		if at.cert != "" {
			e.say("connect_rest_cert", "--cacert "+shellWord(at.cert))
		}
		e.say("connect_more", strings.Join(programs, ", "))
		return
	}
	name, p := programNames[program], pasteFor(program, at, s)
	if p.file != "" {
		e.say("connect_file", p.file, name)
	} else {
		e.say("connect_once", name)
	}
	e.sayText(p.once)
	if p.reads {
		e.say("connect_reads", name)
	}
	if p.start == program {
		e.say("connect_as_always", name)
	} else {
		e.say("connect_start", name)
		e.sayText(p.start)
	}
	e.say("connect_try")
}

// sayText prints a text that is to be copied, apart from the words around it.
func (e env) sayText(text string) {
	fmt.Fprintf(e.stdout, "\n    %s\n\n", strings.ReplaceAll(text, "\n", "\n    "))
}

// sayHowToConnect prints, under an invite, the command that uses it: for an agent on this
// computer, and for one on another when Fipni is on the network. The code is not in it,
// because others can see the commands that are typed on a computer.
func (e env) sayHowToConnect(dir, agent string) {
	settings, err := config.Load(dir)
	if err != nil {
		e.failed(err) // the invite holds all the same; only the addresses are not known
		return
	}
	// The address is one word, as zsh takes the brackets of an IPv6 address for a pattern.
	// The key's file is not in quotes, or the shell would not know "~". An agent's name
	// needs none (store.ValidAgentName).
	save := " --save ~/" + agent + ".key"
	e.say("invite_here")
	e.sayText(thisProgram() + " connect --url " + shellWord("http://"+settings.Listen) + save)
	if settings.NetworkListen != "" {
		certificate, err := tlscert.Look(certificateDir(dir))
		if address := networkAddress(settings, certificate); err == nil && address != "" {
			e.say("invite_there")
			// Which system is there is not known. What shellWord gives holds in PowerShell too.
			e.sayText("fipni connect --url " + shellWord("https://"+address) + " --fingerprint " + certificate.Fingerprint() + save)
		} else {
			e.say("invite_there_not_yet")
		}
	}
	e.say("invite_next", strings.Join(programs, ", "))
}

// networkAddress is where another computer finds Fipni, with the port: by name if it has
// one, as a name goes on working when an address changes. It is one that the certificate
// covers, or nothing.
//
// Of network_names, one like localhost comes last: on another computer it is that computer.
// It still comes before the addresses, because it is in network_names for a container, whose
// own address nobody outside can reach.
func networkAddress(settings config.Config, certificate *tlscert.Certificate) string {
	host, port, err := net.SplitHostPort(settings.NetworkListen)
	if err != nil || certificate == nil {
		return ""
	}
	var names, last []string
	for _, name := range settings.NetworkNames {
		if onlyHere(name) {
			last = append(last, name)
		} else {
			names = append(names, name)
		}
	}
	names = append(names, last...)
	if config.AnyIP(settings.NetworkListen) {
		names = append(names, anyIPAddresses()...)
	} else {
		names = append(names, host)
	}
	for _, name := range names {
		if certificate.Covers(name) {
			return net.JoinHostPort(name, port)
		}
	}
	return ""
}
