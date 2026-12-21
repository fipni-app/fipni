package core

import (
	"slices"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// "fipni run" hands a secret to a program as an environment variable of the
// same name. Two rules keep that from being used to steer the program.
//
// First, it hands out only the secrets a person has allowed for it, each one
// once, by name, after looking at it (AllowRun). An agent can make a secret
// under any name; it cannot allow one.
//
// Second, when a name looks like a variable that programs obey, the person is
// told so before deciding (ObeyedByPrograms). That is a hint and refuses
// nothing: no list of such names can be complete, so the lock is the person's
// own yes, not the list (the maintainer's decision, 2026-12-10).

// RunNotAllowed is the refusal when "fipni run" is asked for secrets that no
// person has allowed for it. Nothing was unlocked, and nothing was logged as
// handed out.
type RunNotAllowed struct {
	Names []string
}

func (e *RunNotAllowed) Error() string {
	return "not allowed for fipni run: " + strings.Join(e.Names, ", ")
}

// AllowRun lets "fipni run" hand a secret to the programs it starts, from now
// until the secret is removed. It is a person's command: no agent can reach
// it. made is when the secret the person was shown was made, so that the
// allowance goes to that secret and no other. It reports whether the secret
// was allowed already.
func AllowRun(a *store.Access, name string, made time.Time) (already bool, err error) {
	return a.AllowRun(name, made)
}

// Variables that programs obey rather than only read: they say what to load,
// what to run, where to look or whom to talk through. The three lists hold
// names in full, the starts of names and the ends of names.
var (
	obeyedNames = []string{
		"PATH", "HOME", "ENV", "IFS", "SHELL", "USER", "LOGNAME", "TMPDIR", "TMP", "TEMP", "TERM", "TERMINFO",
		"LANG", "LANGUAGE", "TZ", "TZDIR", "EDITOR", "VISUAL", "PAGER", "BROWSER", "CDPATH", "GLOBIGNORE",
		"SHELLOPTS", "BASHOPTS", "PS4", "PROMPT_COMMAND", "HISTFILE", "INPUTRC", "CLASSPATH",
		"GODEBUG", "GOPATH", "GOROOT", "GOPROXY", "PERL5LIB", "PERL5OPT", "PERLLIB", "RUBYLIB", "RUBYOPT",
		"NODE_EXTRA_CA_CERTS", "HOSTALIASES", "LOCALDOMAIN", "SSL_CERT_FILE", "SSL_CERT_DIR", "CURL_CA_BUNDLE",
		"REQUESTS_CA_BUNDLE", "SSH_AUTH_SOCK", "KUBECONFIG", "DOCKER_HOST", "DOCKER_CONFIG",
		"GIT_SSH", "GIT_DIR", "GIT_WORK_TREE", "GIT_EXTERNAL_DIFF", "GIT_TEMPLATE_DIR", "NLSPATH", "LOCPATH",
	}
	obeyedStarts = []string{"LD_", "DYLD_", "BASH_", "LC_", "XDG_", "PYTHON", "GIT_CONFIG"}
	obeyedEnds   = []string{"_PROXY", "_OPTIONS", "_OPTS", "_PRELOAD", "_PATH", "_HOME", "_COMMAND", "_ASKPASS",
		"_EDITOR", "_PAGER", "FLAGS"}
)

// ObeyedByPrograms reports whether a secret's name looks like a variable that
// programs obey, such as PATH, LD_PRELOAD or HTTPS_PROXY. It is a best guess
// for a hint to the person: a name it does not know is not thereby safe.
func ObeyedByPrograms(name string) bool {
	if slices.Contains(obeyedNames, name) {
		return true
	}
	for _, start := range obeyedStarts {
		if strings.HasPrefix(name, start) {
			return true
		}
	}
	for _, end := range obeyedEnds {
		if strings.HasSuffix(name, end) {
			return true
		}
	}
	return false
}
