package commands

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// credentialFlags adds a flag for each credential and returns where the values land by key. A secret has no flag of its own, only `--<name>-file`: flags end up in shell history and process lists.
func credentialFlags(cmd *cobra.Command) map[string]*string {
	flags := map[string]*string{}
	for _, c := range action.Credentials {
		flags[c.Key] = new(string)
		name := strings.ReplaceAll(c.Key, "_", "-")
		if c.Secret {
			cmd.Flags().StringVar(flags[c.Key], name+"-file", "", fmt.Sprintf("%s of a %s connection, read from this file (- for standard input)", c.Label, c.Kind))
		} else {
			cmd.Flags().StringVar(flags[c.Key], name, "", fmt.Sprintf("%s of a %s connection", c.Label, c.Kind))
		}
	}
	return flags
}

// accessData builds the access data of a connection to the provider from the flags. A secret that no flag gave is asked hidden at a terminal, and is missing anywhere else.
func accessData(cmd *cobra.Command, flags map[string]*string, kind string) (client.AccessData, error) {
	values := map[string]string{}
	for _, c := range action.Credentials {
		value := *flags[c.Key]
		if value == "" || !c.Secret {
			values[c.Key] = value
			continue
		}
		var content []byte
		var err error
		if value == "-" {
			content, err = io.ReadAll(cmd.InOrStdin())
		} else {
			content, err = os.ReadFile(value)
			if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
				err = pathErr.Err
			}
		}
		if err != nil {
			return client.AccessData{}, fmt.Errorf("read %s: %w", strings.ToLower(c.Label), err)
		}
		values[c.Key] = string(content)
		if !c.File {
			values[c.Key] = strings.TrimRight(values[c.Key], "\r\n")
		}
	}

	in, ok := cmd.InOrStdin().(*os.File)
	for _, c := range action.CredentialsFor(kind, values["role_arn"] != "") {
		if !c.Secret || c.File || values[c.Key] != "" || !ok || !term.IsTerminal(int(in.Fd())) {
			continue
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "%s: ", c.Label)
		secret, err := term.ReadPassword(int(in.Fd()))
		fmt.Fprintln(cmd.ErrOrStderr())
		if err != nil {
			return client.AccessData{}, fmt.Errorf("read %s: %w", strings.ToLower(c.Label), err)
		}
		values[c.Key] = string(secret)
	}
	return action.AccessData(kind, values)
}
