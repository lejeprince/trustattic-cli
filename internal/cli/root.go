package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

// NewRootCommand builds the trustattic root command. Resource subcommands are
// registered onto it by internal/commands.
func NewRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:           "trustattic",
		Short:         "Command-line client for the TrustAttic Platform API",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          Args(cobra.NoArgs),
		RunE:          func(cmd *cobra.Command, args []string) error { return cmd.Help() },
		// Cobra runs only the nearest PersistentPreRunE in the chain, and
		// no subcommand defines one, so this runs for every command and is
		// the single place --output is validated. Every command reads the
		// flag's value again for itself; this just refuses a value none of
		// them would understand, before any request is made.
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			out, err := cmd.Flags().GetString("output")
			if err != nil {
				return err
			}
			if _, err = ParseMode(out); err != nil {
				return err
			}
			readonly, err := cmd.Flags().GetBool("readonly")
			if err != nil {
				return err
			}
			if readonly {
				// The transport and the app's header read the variable, so the flag and the variable are one switch.
				return os.Setenv("TRUSTATTIC_READONLY", "1")
			}
			return nil
		},
	}
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return fmt.Errorf("%w: %w", ErrUsage, err) })
	root.PersistentFlags().Bool("readonly", false, "stop every change before a request is sent (also TRUSTATTIC_READONLY=1)")
	root.PersistentFlags().StringP("output", "o", "", `output format: "table", "json" or "yaml" (default: table on a terminal, json when piped)`)
	return root
}
