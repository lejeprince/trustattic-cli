package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/trustattic/trustattic-cli/internal/cli"
)

// NewPermissionCommand builds `trustattic permission`: list.
func NewPermissionCommand() *cobra.Command {
	permission := group("permission", "The permissions an account can have in a project")
	permission.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List the permission names",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, _, err := connect()
			if err != nil {
				return err
			}
			resp, err := api.CommonPermissionsWithResponse(cmd.Context())
			if err != nil {
				return fmt.Errorf("list permissions: %w", err)
			}
			if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
				return fmt.Errorf("list permissions: %w", err)
			}
			return show(cmd, resp.Body)
		},
	})
	return permission
}
