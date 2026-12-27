package commands

import "github.com/spf13/cobra"

// Register attaches every hand-written command onto root, and makes the root
// command with no arguments open the app.
func Register(root *cobra.Command) {
	root.RunE = runApp
	root.AddCommand(NewLoginCommand())
	root.AddCommand(NewLogoutCommand())
	root.AddCommand(NewWhoamiCommand())
	root.AddCommand(NewUseCommand())
	root.AddCommand(NewProjectCommand())
	root.AddCommand(NewMemberCommand())
	root.AddCommand(NewOverviewCommand())
	root.AddCommand(NewConnectionCommand())
	root.AddCommand(NewResourceCommand())
	root.AddCommand(NewScheduleCommand())
	root.AddCommand(NewBackupCommand())
	root.AddCommand(NewRestoreCommand())
	root.AddCommand(NewCopyCommand())
	root.AddCommand(NewNotificationCommand())
	root.AddCommand(NewActivityCommand())
	root.AddCommand(NewAccountCommand())
	root.AddCommand(NewTokenCommand())
	root.AddCommand(NewPermissionCommand())
}
