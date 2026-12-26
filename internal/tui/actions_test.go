package tui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

// footer is the last lines of the screen: the keys, a message, or the question of an action.
func footer(m *Model) string {
	lines := strings.Split(frame(m), "\n")
	return strings.Join(lines[len(lines)-4:], "\n")
}

func ctrlD(m *Model) { send(m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}) }

// withRoute makes the fake platform answer the route with the body.
func withRoute(path, body string) func(*fake) {
	return func(f *fake) { f.routes[path] = body }
}

func TestActions_RunAsksAndWarnsAboutCost(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "schedules")
	require.Contains(t, footer(m), "<r> run")

	typ(m, "r")
	require.Contains(t, footer(m), "nightly")
	require.Contains(t, footer(m), "costs money")
	typ(m, "n")
	require.Empty(t, platform.changes())
	require.NotContains(t, footer(m), "costs money")

	typ(m, "r")
	typ(m, "y")
	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "POST", got[0].Method)
	require.Equal(t, "/project/shop/schedule/"+schedID+"/run", got[0].Path)
	require.NotContains(t, footer(m), "costs money", "the prompt is closed")
}

func TestActions_PauseAsksAndSendsTheScheduleBack(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "schedules")
	require.Contains(t, footer(m), "<p> pause")
	require.NotContains(t, footer(m), "<p> resume")

	typ(m, "p")
	require.Empty(t, platform.changes(), "pause asks first")
	typ(m, "y")

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "PUT", got[0].Method)
	require.Equal(t, "/project/shop/schedule/"+schedID, got[0].Path)
	var list struct{ Data []map[string]any }
	require.NoError(t, json.Unmarshal([]byte(platform.routes["/project/p/schedule"]), &list))
	want := list.Data[0]
	want["status"] = "DISABLED"
	wantBody, err := json.Marshal(want)
	require.NoError(t, err)
	require.JSONEq(t, string(wantBody), got[0].Body)
}

func TestActions_ResumeDoesNotAsk(t *testing.T) {
	disabled := list(fmt.Sprintf(`{"id":%q,"name":"nightly","cron_expression":"0 2 * * *","status":"DISABLED","selector":{},"settings":{},"next_run":"2026-12-27T02:00:00Z"}`, schedID))
	m, platform := startAppWith(t, "shop", withRoute("/project/p/schedule", disabled))
	goTo(m, "schedules")
	require.Contains(t, footer(m), "<p> resume")

	typ(m, "p")

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "PUT", got[0].Method)
	require.JSONEq(t, `{"id":"`+schedID+`","name":"nightly","cron_expression":"0 2 * * *","status":"ENABLED","selector":{},"settings":{},"next_run":"2026-12-27T02:00:00Z"}`, got[0].Body)
}

func TestActions_DeleteConnectionAsksForTheName(t *testing.T) {
	m, platform := startApp(t, "shop")
	require.Contains(t, footer(m), "<ctrl+d> delete")

	ctrlD(m)
	require.Contains(t, footer(m), "prod-aws")
	require.Contains(t, footer(m), "nothing changes in the cloud account")
	typ(m, "prod")
	press(m, tea.KeyEnter)
	require.Empty(t, platform.changes(), "another name sends nothing")

	ctrlD(m)
	typ(m, "prod-aws")
	press(m, tea.KeyEnter)
	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "DELETE", got[0].Method)
	require.Equal(t, "/project/shop/connection/"+connID, got[0].Path)
}

func TestActions_CheckConnectionShowsTheReport(t *testing.T) {
	m, platform := startApp(t, "shop")
	require.Contains(t, footer(m), "<c> check")

	typ(m, "c")

	require.True(t, platform.has("/project/shop/connection/"+connID+"/check", "", ""))
	require.Contains(t, frame(m), "eu-west-1")
	require.Empty(t, platform.changes())
}

func TestActions_DeleteScheduleThatHasRunOffersPause(t *testing.T) {
	m, platform := startAppWith(t, "shop", func(f *fake) { f.failing["DELETE /project/shop/schedule/"+schedID] = 409 })
	goTo(m, "schedules")

	ctrlD(m)
	typ(m, "y")
	require.Len(t, platform.changes(), 1)
	require.Contains(t, footer(m), "has run")
	require.Contains(t, footer(m), "ause", "pause is offered")

	typ(m, "y")
	got := platform.changes()
	require.Len(t, got, 2)
	require.Equal(t, "PUT", got[1].Method)
	require.Contains(t, got[1].Body, `"status":"DISABLED"`)
}

func TestActions_RestoreOnlyWhenTheBackupCanBeRestored(t *testing.T) {
	t.Run("restorable: asks, then restores with defaults", func(t *testing.T) {
		m, platform := startApp(t, "shop")
		goTo(m, "backups")
		require.Contains(t, footer(m), "<r> restore")

		typ(m, "r")
		require.Contains(t, footer(m), "Restore")
		require.Contains(t, footer(m), "advanced")
		typ(m, "y")

		got := platform.changes()
		require.Len(t, got, 1)
		require.Equal(t, "POST", got[0].Method)
		require.Equal(t, "/project/shop/backup/"+backupID+"/restore", got[0].Path)
		require.JSONEq(t, `{}`, got[0].Body)
	})
	t.Run("advanced fields are typed as key=value", func(t *testing.T) {
		m, platform := startApp(t, "shop")
		goTo(m, "backups")

		typ(m, "r")
		typ(m, "a")
		typ(m, "name=copy size_gb=5")
		press(m, tea.KeyEnter)

		got := platform.changes()
		require.Len(t, got, 1)
		require.JSONEq(t, `{"disk":{"name":"copy","size_gb":5}}`, got[0].Body)
	})
	t.Run("a field the API does not have sends nothing", func(t *testing.T) {
		m, platform := startApp(t, "shop")
		goTo(m, "backups")

		typ(m, "r")
		typ(m, "a")
		typ(m, "colour=red")
		press(m, tea.KeyEnter)

		require.Empty(t, platform.changes())
		require.Contains(t, footer(m), "colour")
	})
	t.Run("not restorable: nothing is offered and the reason is given", func(t *testing.T) {
		notRestorable := list(fmt.Sprintf(`{"id":%q,"backup_type":"db_snapshot","provider_resource_id":"db-1","provider_region":"eu-west-1","provider_kind":"aws","status":"AVAILABLE","restorable":false,"created_internally":true,"last_seen_at":"2026-12-26T00:00:00Z"}`, backupID))
		m, platform := startAppWith(t, "shop", withRoute("/project/p/backup", notRestorable))
		goTo(m, "backups")
		require.NotContains(t, footer(m), "<r> restore")

		typ(m, "r")

		require.Contains(t, footer(m), "connection is down or not allowed")
		require.Empty(t, platform.changes())
	})
}

func TestActions_ReadOnlyShowsInTheHeaderAndStopsEveryChange(t *testing.T) {
	t.Setenv("TRUSTATTIC_READONLY", "1")
	m, platform := startApp(t, "shop")
	require.Contains(t, header(m), "READ-ONLY")

	goTo(m, "schedules")
	require.NotContains(t, footer(m), "<r> run")
	typ(m, "r")
	require.Contains(t, footer(m), "read-only")
	ctrlD(m)
	require.Contains(t, footer(m), "read-only")
	require.Empty(t, platform.changes())
}

func TestHeader_NoReadOnlyMarkByDefault(t *testing.T) {
	t.Setenv("TRUSTATTIC_READONLY", "")
	m, _ := startApp(t, "shop")
	require.NotContains(t, header(m), "READ-ONLY")
}

func TestActions_HiddenWithoutThePermission(t *testing.T) {
	viewOnly := list(fmt.Sprintf(`{"account":{"id":%q,"name":"Jane","email":"jane@example.com","type":"USER","status":"ACTIVE"},"permissions_scope":[{"project_id":%q,"permissions":["project/view","project/manage"]}]}`, meID, shopID))
	m, platform := startAppWith(t, "shop", withRoute("/account", viewOnly))
	goTo(m, "schedules")
	require.NotContains(t, footer(m), "<r> run")

	typ(m, "r")

	require.Contains(t, footer(m), "schedule/manage")
	require.Empty(t, platform.changes())
}

func TestActions_DeleteOfAPausedScheduleThatHasRunDoesNotResumeIt(t *testing.T) {
	paused := list(fmt.Sprintf(`{"id":%q,"name":"nightly","cron_expression":"0 2 * * *","status":"DISABLED","selector":{},"settings":{},"next_run":"2026-12-27T02:00:00Z"}`, schedID))
	m, platform := startAppWith(t, "shop", func(f *fake) {
		f.routes["/project/p/schedule"] = paused
		f.failing["DELETE /project/shop/schedule/"+schedID] = 409
	})
	goTo(m, "schedules")

	ctrlD(m)
	typ(m, "y")

	got := platform.changes()
	require.Len(t, got, 1, "only the refused delete was sent")
	require.Equal(t, "DELETE", got[0].Method)
	require.Contains(t, footer(m), "has run")
}
