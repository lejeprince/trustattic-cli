package commands

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

// refuseInReadOnly is the PreRunE of every command that changes something: in read-only mode it stops before any request is sent.
func refuseInReadOnly(*cobra.Command, []string) error {
	if cli.ReadOnly() {
		return cli.ErrReadOnly
	}
	return nil
}

// confirm asks for the confirmation the action needs. None asks nothing; the other levels pass with --yes, or with an answer at a terminal: yes or no, or the name typed out. Without either it fails with exit code 2.
func confirm(cmd *cobra.Command, act action.Action, yes bool, question, name string) error {
	if act.Confirm == action.ConfirmNone || yes {
		return nil
	}
	in := cmd.InOrStdin()
	// A reader the caller set is an answer; standard input counts only when it is a terminal.
	if f, ok := in.(*os.File); ok && !term.IsTerminal(int(f.Fd())) {
		return fmt.Errorf("%w: %s needs --yes, or a terminal to answer at", cli.ErrUsage, act.ID)
	}

	out := cmd.ErrOrStderr()
	fmt.Fprintln(out, strings.TrimSpace(question+" "+act.Warning))
	if act.Confirm == action.ConfirmType {
		fmt.Fprintf(out, "Type %q to confirm: ", name)
	} else {
		fmt.Fprint(out, "Continue? [y/N] ")
	}
	// The end of the input ends the answer: what was read decides.
	answer, _ := bufio.NewReader(in).ReadString('\n')
	answer = strings.TrimSpace(answer)
	if (act.Confirm == action.ConfirmType && answer != name) || (act.Confirm == action.ConfirmYes && !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes")) {
		return fmt.Errorf("%w: not confirmed, nothing was changed", cli.ErrUsage)
	}
	return nil
}
