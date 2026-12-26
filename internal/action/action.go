// Package action describes what the CLI can do. The commands and the app call
// the same actions, so permission and confirmation rules cannot differ.
package action

import "slices"

// Confirm is how much a person must confirm before an action runs.
type Confirm int

const (
	ConfirmNone Confirm = iota
	ConfirmYes
	ConfirmType
)

// Permissions of platform's access package, as `permissions_scope` returns them.
const (
	ProjectView      = "project/view"
	ProjectManage    = "project/manage"
	ConnectionManage = "connection/manage"
	ScheduleManage   = "schedule/manage"
)

// Action is one thing a person can do, and the platform operations it calls.
type Action struct {
	ID string
	// Operations are operation ids of spec/api.yaml.
	Operations []string
	// Permission is needed in the project; empty when the action needs none.
	Permission string
	Confirm    Confirm
	// Warning is shown before the action runs: what it costs or what it removes; empty when there is nothing to warn about.
	Warning string
}

// All is every action the CLI has. TestEveryOperationIsClaimedOrSkipped fails
// for an API operation that no action names and no skip entry explains.
var All = []Action{
	{ID: "account.list", Operations: []string{"AccountGet"}},
	{ID: "token.list", Operations: []string{"AccountTokensGet"}},
	{ID: "project.list", Operations: []string{"ProjectGet"}},
	{ID: "project.get", Operations: []string{"ProjectSlugGet"}, Permission: ProjectView},
	{ID: "member.list", Operations: []string{"ProjectAccountsGet"}, Permission: ProjectView},
	{ID: "connection.list", Operations: []string{"ConnectionGet"}, Permission: ProjectView},
	{ID: "connection.get", Operations: []string{"ConnectionGet"}, Permission: ProjectView},
	{ID: "connection.check", Operations: []string{"ConnectionCheck"}, Permission: ConnectionManage},
	{ID: "connection.create", Operations: []string{"ConnectionPost", "CommonExternalTypes"}, Permission: ConnectionManage, Confirm: ConfirmYes},
	{ID: "connection.update", Operations: []string{"ConnectionPut"}, Permission: ConnectionManage, Confirm: ConfirmYes},
	{ID: "connection.keyless", Operations: []string{"ConnectionKeylessGet"}, Permission: ConnectionManage},
	{ID: "connection.delete", Operations: []string{"ConnectionDelete"}, Permission: ConnectionManage, Confirm: ConfirmType,
		Warning: "Its resource, backup and restore records are removed from Trustattic, and nothing changes in the cloud account."},
	{ID: "resource.list", Operations: []string{"ResourceGet"}, Permission: ProjectView},
	{ID: "resource.get", Operations: []string{"ResourceGet"}, Permission: ProjectView},
	{ID: "schedule.list", Operations: []string{"ScheduleGet"}, Permission: ProjectView},
	{ID: "schedule.get", Operations: []string{"ScheduleGet"}, Permission: ProjectView},
	{ID: "schedule.history", Operations: []string{"ScheduleGetHistory"}, Permission: ProjectView},
	{ID: "schedule.run", Operations: []string{"ScheduleRunPost"}, Permission: ScheduleManage, Confirm: ConfirmYes,
		Warning: "This runs the schedule now. It creates backups in the customer's cloud account and costs money."},
	{ID: "schedule.pause", Operations: []string{"SchedulePut"}, Permission: ScheduleManage, Confirm: ConfirmYes},
	{ID: "schedule.resume", Operations: []string{"SchedulePut"}, Permission: ScheduleManage},
	{ID: "schedule.delete", Operations: []string{"ScheduleDelete"}, Permission: ScheduleManage, Confirm: ConfirmYes},
	{ID: "backup.list", Operations: []string{"BackupGet"}, Permission: ProjectView},
	{ID: "backup.get", Operations: []string{"BackupGet"}, Permission: ProjectView},
	{ID: "backup.restore", Operations: []string{"BackupRestorePut"}, Permission: ProjectManage, Confirm: ConfirmYes},
	{ID: "restore.list", Operations: []string{"RestoreGet"}, Permission: ProjectView},
	{ID: "restore.get", Operations: []string{"RestoreGet"}, Permission: ProjectView},
	{ID: "activity.list", Operations: []string{"ActivityLogGet"}, Permission: ProjectManage},
}

// Get returns the action with the id. An id that is not in All is a mistake in the code, so it panics.
func Get(id string) Action {
	i := slices.IndexFunc(All, func(a Action) bool { return a.ID == id })
	if i < 0 {
		panic("no action " + id)
	}
	return All[i]
}
