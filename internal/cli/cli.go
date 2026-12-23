// Package cli implements the commands typed after "fipni".
package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/fipni-app/fipni/internal/i18n"
)

// Exit codes tell scripts whether a command worked.
const (
	exitOK     = 0
	exitFailed = 1 // the command ran but did not succeed, or found problems
	exitUsage  = 2 // the command was typed wrong
)

// geteuid says which user runs this program; tests replace it.
var geteuid = os.Geteuid

// administrator says whether "fipni service" may act for the whole computer; tests
// replace it.
var administrator = isAdministrator

// Run executes one command and returns the exit code.
//
// The environment, input and output are passed in, not read directly, so tests
// can supply their own. Cancelling ctx stops the server.
func Run(ctx context.Context, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) int {
	text := i18n.New(i18n.Detect(getenv))
	// Before anything can be said: a service that cannot start says why every 10 seconds,
	// also when it does not get as far as "serve".
	e := env{getenv: getenv, text: text, stdin: stdin, stdout: stdout, stderr: stderr}.keepSmall()
	stdout, stderr = e.stdout, e.stderr

	if len(args) == 0 {
		fmt.Fprintln(stderr, text.T("usage"))
		return exitUsage
	}

	command, rest := args[0], args[1:]
	if asksForHelp(rest) {
		fmt.Fprintln(stdout, text.T("usage"))
		return exitOK
	}
	switch command {
	case "version", "--version", "help", "--help", "-h":
	case "service":
		// The one command that needs the administrator: it makes Fipni's own user
		// and its service. It starts no Fipni itself, and makes no file in the data
		// folder.
	default:
		// As the administrator, Fipni could do more harm than it needs to, and
		// files it made would belong to the administrator, which Fipni's own
		// user could then not open.
		if geteuid() == 0 {
			fmt.Fprintln(stderr, text.T("no_root", typedAsOwn()))
			return exitFailed
		}
	}
	switch command {
	case "serve":
		return e.serve(ctx, rest)
	case "service":
		return e.serviceCommand(ctx, rest)
	case "setup":
		return e.setupCommand(rest)
	case "check", "reindex", "accept", "revert":
		return e.maintain(command, rest)
	case "cert":
		return e.cert(rest)
	case "invite":
		return e.invite(rest)
	case "agents":
		return e.agents(rest)
	case "web":
		return e.web(rest)
	case "revoke":
		return e.revoke(rest)
	case "log":
		return e.activity(rest)
	case "approvals":
		return e.approvals(rest)
	case "show":
		return e.show(rest)
	case "approve", "deny":
		return e.decide(command, rest)
	case "stop":
		return e.stop(rest)
	case "resume":
		return e.resume(rest)
	case "undo":
		return e.undo(ctx, rest)
	case "transfer-owner":
		return e.transferOwner(ctx, rest)
	case "share":
		return e.share(rest)
	case "todos":
		return e.todos(rest)
	case "rules":
		return e.rulesCommand(rest)
	case "templates":
		return e.templatesCommand(rest)
	case "links":
		return e.links(rest)
	case "tidy":
		return e.tidyCommand(rest)
	case "redact":
		return e.redact(rest)
	case "secrets":
		return e.secretsCommand(rest)
	case "run":
		return e.run(ctx, rest)
	case "join":
		return e.join(ctx, rest)
	case "connect":
		return e.connect(ctx, rest)
	case "backup":
		return e.backupNow(ctx, rest)
	case "backups":
		return e.backups(rest)
	case "restore":
		return e.restore(rest)
	case "export":
		return e.export(rest)
	case "version", "--version":
		if len(rest) > 0 {
			fmt.Fprintln(stderr, text.T("unexpected_argument", rest[0]))
			return exitUsage
		}
		fmt.Fprintln(stdout, text.T("version", Version()))
		return exitOK
	case "help", "--help", "-h":
		fmt.Fprintln(stdout, text.T("usage"))
		return exitOK
	default:
		fmt.Fprintln(stderr, text.T("unknown_command", command))
		fmt.Fprintln(stderr, text.T("usage"))
		return exitUsage
	}
}

// asksForHelp says whether "fipni COMMAND ... --help" asks for the help, which
// is the same for every command. Options parsed one by one took --help for a
// mistake ("flag: help requested"). Only arguments before "--" count: after
// it they belong to the program "fipni run" starts.
func asksForHelp(args []string) bool {
	for _, a := range args {
		switch a {
		case "--":
			return false
		case "-h", "-help", "--help":
			return true
		}
	}
	return false
}
