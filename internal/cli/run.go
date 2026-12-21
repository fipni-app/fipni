package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fipni-app/fipni/internal/core"
)

// nameList collects --secret, which may be given more than once.
type nameList []string

func (l *nameList) String() string { return strings.Join(*l, ",") }

func (l *nameList) Set(name string) error {
	if err := core.ValidSecretName(name); err != nil {
		return err
	}
	*l = append(*l, name)
	return nil
}

// run is "fipni run --secret NAME [--secret NAME] -- COMMAND [ARGUMENTS]": it
// starts a program with each secret in an environment variable of the same
// name. The value is never shown, and never goes through an agent. The program
// runs as the user running fipni: under its own user, that is "fipni". So it
// hands out only secrets the person allowed for it, by name
// ("fipni secrets allow-run"), and it starts only a program that nobody but
// the administrator and that user could replace (startable).
func (e env) run(ctx context.Context, args []string) int {
	var names nameList
	dir, command, ok := e.parse("run", args, -1, func(f *flag.FlagSet) {
		f.Var(&names, "secret", "")
	})
	if !ok || len(names) == 0 || len(command) == 0 {
		fmt.Fprintln(e.stderr, e.text.T("run_usage"))
		return exitUsage
	}
	// The program is looked at first: one that somebody else could replace
	// is not started, and then no secret is unlocked for it either.
	file, err := startable(command[0])
	if err != nil {
		return e.failed(err)
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	values, err := core.SecretValues(a, loadUnlock(dir), slices.Compact(slices.Sorted(slices.Values(names))), filepath.Base(command[0]))
	a.Close()
	var notAllowed *core.RunNotAllowed
	if errors.As(err, &notAllowed) {
		// Nothing was started. Allowing a secret is a step of its own, which
		// shows the secret and asks: this command cannot ask, because what is
		// typed into it belongs to the program it starts.
		for _, name := range notAllowed.Names {
			fmt.Fprintln(e.stderr, e.text.T("run_not_allowed", name, name))
		}
		return exitFailed
	}
	if err != nil {
		return e.failed(err)
	}

	cmd := programCommand(ctx, file, command)
	// The program gets this program's environment with each secret added. A
	// variable of the same name from outside is replaced: when a name appears
	// twice, Go hands the program only the last.
	cmd.Env = os.Environ()
	for name, value := range values {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = e.stdin, e.stdout, e.stderr
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() >= 0 {
		return exit.ExitCode() // the program's own answer, passed on
	}
	if err != nil {
		return e.failed(err)
	}
	return exitOK
}

// programCommand is the command "fipni run" starts: the file that was checked,
// and no other, under the name it was called by, which some programs go by.
func programCommand(ctx context.Context, file string, command []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, file, command[1:]...)
	cmd.Args[0] = command[0]
	return cmd
}
