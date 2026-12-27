package commands

import (
	"github.com/spf13/cobra"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

// NewNotificationCommand builds `trustattic notification`: list.
func NewNotificationCommand() *cobra.Command {
	var project string
	notification := group("notification", "Problems the project has had")
	notification.PersistentFlags().StringVar(&project, "project", "", projectUsage)

	notification.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List the notifications of the project, newest first",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showAll(cmd, action.NotificationFetch(api, slug))
		},
	})
	return notification
}
