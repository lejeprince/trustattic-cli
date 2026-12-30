package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"syscall"

	"github.com/charmbracelet/fang"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/commands"
	"github.com/trustattic/trustattic-cli/internal/update"
	"golang.org/x/term"
)

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	root := cli.NewRootCommand()
	// Setting root.Version here is effectively a no-op: fang.Execute
	// overwrites it (see the fang.WithVersion note below), which is what
	// actually supplies the version. Kept as harmless defensive wiring in case
	// the command is ever executed without going through fang.
	root.Version = version
	commands.Register(root)
	// WithNotifySignal is what makes fang install a signal.NotifyContext
	// around the context it passes to root.ExecuteContext (see fang's
	// Execute: it only does so when at least one signal is configured).
	// Without it, the cmd.Context() every command hands to its
	// client call is a plain context.Background(), and Ctrl-C kills the
	// process outright via Go's default signal disposition instead of
	// cancelling the in-flight request.
	//
	// WithVersion is what actually sets the reported version: fang.Execute
	// unconditionally overwrites root.Version from build info (falling back to
	// "unknown (built from source)") unless a version is supplied via this
	// option, so the root.Version assignment above does nothing on its own.
	notice := newVersion()
	err := fang.Execute(
		context.Background(),
		root,
		fang.WithVersion(version),
		fang.WithNotifySignal(os.Interrupt, syscall.SIGTERM),
	)
	if text := notice(); text != "" {
		fmt.Fprintln(os.Stderr, "\n"+text)
	}
	if err != nil {
		os.Exit(cli.ExitCode(err))
	}
}

// newVersion looks for a newer version while the command runs; the function it returns gives the notice. Only a person at a terminal gets one.
func newVersion() func() string {
	if !term.IsTerminal(int(os.Stderr.Fd())) || shellSetup(os.Args[1:]) {
		return func() string { return "" }
	}
	found := make(chan string, 1)
	go func() { found <- update.New(version).Newer(context.Background()) }()
	return func() string {
		if newer := <-found; newer != "" {
			return update.Notice(newer)
		}
		return ""
	}
}

// shellSetup tells whether a shell runs the command and not a person: at its start, or __complete at every Tab.
func shellSetup(args []string) bool {
	return len(args) > 0 && (args[0] == "completion" || args[0] == "man" || strings.HasPrefix(args[0], "__"))
}
