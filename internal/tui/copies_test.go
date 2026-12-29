package tui

import (
	"context"
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

func TestCopiesView_NeedsABackup(t *testing.T) {
	api, platform := fullAPI(t)

	_, err := viewNamed(t, api, "copies").Fetch(context.Background(), Query{Project: "shop", Page: 1, PerPage: 100})

	require.ErrorContains(t, err, "backup")
	require.Empty(t, platform.requests())
}

func TestCopiesView_ReadsTheCopiesOfTheBackup(t *testing.T) {
	api, platform := fullAPI(t)

	page, err := viewNamed(t, api, "copies").Fetch(context.Background(), Query{Project: "shop", Page: 1, PerPage: 100, Filters: map[string]string{"backup_id": backupID}})

	require.NoError(t, err)
	require.Len(t, page.Rows, 1)
	require.Equal(t, 1, page.Total)
	query, ok := platform.query("/project/shop/backup/" + backupID + "/copy")
	require.True(t, ok, "%v", platform.requests())
	require.False(t, query.Has("backup_id"), "the id is in the path")
}

func TestCopies_FilterOnTheBackupShowsBucketAndStatus(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "copies")
	require.Contains(t, frame(m), "/backup_id=", "no backup yet: the screen says how to name one")

	typ(m, "/backup_id="+backupID)
	press(m, tea.KeyEnter)

	require.Contains(t, title(m), "Copies")
	require.Contains(t, frame(m), "archive")
	require.Contains(t, frame(m), "Available")
}

func TestActions_CopyAsksForTheBucketThenWarnsAndAsks(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "backups")
	require.Contains(t, keysOf(m), "<c> Copy")

	typ(m, "c")
	require.Contains(t, footer(m), "Bucket")
	require.Contains(t, footer(m), "costs money")
	press(m, tea.KeyEnter)
	require.Contains(t, footer(m), "Bucket is needed", "a bucket is required")
	require.Empty(t, platform.changes())

	fill(m, "archive")
	press(m, tea.KeyEnter)
	require.Empty(t, platform.changes(), "the bucket is not the answer to the warning")
	require.Contains(t, footer(m), "archive")
	require.Contains(t, footer(m), "costs money")
	require.Contains(t, footer(m), "[y]es")
	typ(m, "n")
	require.Empty(t, platform.changes())

	typ(m, "c")
	fill(m, "archive")
	press(m, tea.KeyEnter)
	typ(m, "y")

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "POST", got[0].Method)
	require.Equal(t, "/project/shop/backup/"+backupID+"/copy", got[0].Path)
	require.JSONEq(t, `{"bucket":"archive"}`, got[0].Body)
	require.Contains(t, footer(m), "Done: copy backup")
}

func TestActions_CopyEscSendsNothing(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "backups")

	typ(m, "c")
	fill(m, "archive")
	press(m, tea.KeyEnter)
	press(m, tea.KeyEscape)

	require.Empty(t, platform.changes())
	require.NotContains(t, footer(m), "costs money")
}

func TestActions_CopyNeedsThePermissionAndIsRefusedInReadOnlyMode(t *testing.T) {
	viewOnly := list(fmt.Sprintf(`{"account":{"id":%q,"name":"Jane","email":"jane@example.com","type":"USER","status":"ACTIVE"},"permissions_scope":[{"project_id":%q,"permissions":["project/view"]}]}`, meID, shopID))
	m, platform := startAppWith(t, "shop", withRoute("/account", viewOnly))
	goTo(m, "backups")
	require.NotContains(t, keysOf(m), "<c> Copy")

	typ(m, "c")

	require.Contains(t, footer(m), "project/manage")
	require.Empty(t, platform.changes())

	t.Setenv("TRUSTATTIC_READONLY", "1")
	m, platform = startApp(t, "shop")
	goTo(m, "backups")
	require.Contains(t, keysOf(m), "<c> Copy (read-only)")
	typ(m, "c")
	require.Contains(t, footer(m), "read-only")
	require.Empty(t, platform.changes())
}

func TestNotifications_ShowTheProblem(t *testing.T) {
	m, platform := startApp(t, "shop")

	goTo(m, "notifications")

	require.Contains(t, title(m), "Notifications")
	require.Contains(t, frame(m), "backup_failed")
	require.Contains(t, frame(m), "the backup of db-1 failed")
	require.Contains(t, frame(m), "open")
	require.True(t, platform.has("/project/shop/notification", "per_page", "100"), "%v", platform.requests())
}

func TestNotifications_EnterGoesToTheSubject(t *testing.T) {
	for subject, screen := range map[string]string{"resource": "Resources", "connection": "Connections", "schedule": "Schedules"} {
		t.Run(subject, func(t *testing.T) {
			m, _ := startAppWith(t, "shop", withRoute("/project/p/notification", list(notification(subject))))
			goTo(m, "notifications")

			press(m, tea.KeyEnter)

			require.Contains(t, title(m), screen)
			press(m, tea.KeyEscape)
			require.Contains(t, title(m), "Notifications")
		})
	}
	t.Run("a subject with no screen shows the details", func(t *testing.T) {
		m, _ := startAppWith(t, "shop", withRoute("/project/p/notification", list(notification("disk"))))
		goTo(m, "notifications")

		press(m, tea.KeyEnter)

		require.Contains(t, title(m), "Details")
		require.Contains(t, frame(m), "Subject type  disk")
	})
}
