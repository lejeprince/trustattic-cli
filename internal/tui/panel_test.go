package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

// focusedLine is the line of the page that Tab stopped on, without the frame.
func focusedLine(m *Model) string {
	for _, l := range frameLines(m) {
		if strings.HasPrefix(l, "│>") {
			return strings.TrimSpace(strings.Trim(l, "│> "))
		}
	}
	return ""
}

// tabTo presses Tab until the focused line holds text.
func tabTo(t *testing.T, m *Model, text string) {
	t.Helper()
	for range 40 {
		press(m, tea.KeyTab)
		if strings.Contains(focusedLine(m), text) {
			return
		}
	}
	t.Fatalf("Tab never stopped on %q; page:\n%s", text, frame(m))
}

// panelApp opens the app tall enough for a whole page, on the screen, with d pressed.
func panelApp(t *testing.T, screen string, setup ...func(*fake)) (*Model, *fake) {
	t.Helper()
	m, f := startAppWith(t, "shop", func(f *fake) {
		for _, s := range setup {
			s(f)
		}
	})
	send(m, tea.WindowSizeMsg{Width: 160, Height: 70})
	goTo(m, screen)
	typ(m, "d")
	return m, f
}

func TestPanel_ConnectionSections(t *testing.T) {
	limited := fmt.Sprintf(`{"id":%q,"name":"prod-aws","provider_kind":"aws","status":"STATUS_DEGRADED","status_details":{"regions":{"status":"OK"},"resource_types":{"DATABASE":{"read":{"status":"NOK","missing":["rds:Describe"]},"backup":{"DATABASE_SNAPSHOT":{"status":"NOK","missing":["rds:Create"]}}}}}}`, connID)
	m, _ := panelApp(t, "connections", withRoute("/project/p/connection", list(limited)))
	f := frame(m)
	require.Contains(t, f, "General")
	require.Regexp(t, `Provider\s+AWS`, f)
	require.Regexp(t, `Status\s+Degraded`, f)
	require.Contains(t, f, "Last Check")
	require.Contains(t, f, "prod-aws is missing 2 permissions. Backups that need them are skipped")
	require.Contains(t, f, "Database: read resources (missing rds:Describe)")
	require.Contains(t, f, "Database: back up as Database Snapshot (missing rds:Create)")

	pending := fmt.Sprintf(`{"id":%q,"name":"prod-aws","provider_kind":"aws","status":"STATUS_PENDING"}`, connID)
	m, _ = panelApp(t, "connections", withRoute("/project/p/connection", list(pending)))
	require.Contains(t, frame(m), "Its access is being verified")
	require.Contains(t, frame(m), "Pending")
}

func TestPanel_ResourceSections(t *testing.T) {
	m, f := panelApp(t, "resources")
	page := frame(m)
	require.Regexp(t, `Type\s+Database`, page)
	require.Regexp(t, `Connection\s+prod-aws`, page)
	require.Regexp(t, `Provider Region\s+eu-west-1`, page)
	require.Regexp(t, `Created at\s+2026-12-01 \d\d:00:00`, page)
	require.Contains(t, page, "Tags")
	require.Regexp(t, `env\s+prod`, page)
	require.Regexp(t, `team\s+a, b`, page)
	require.Contains(t, page, "Backups")
	require.Contains(t, page, "Db Snapshot", "the latest backups of the resource")
	query, ok := f.query("/project/shop/backup")
	require.True(t, ok)
	require.Equal(t, resID, query.Get("resource_id"))
	require.Equal(t, "5", query.Get("per_page"))
	require.Equal(t, "DESC", query.Get("order_direction"))
}

func TestPanel_ResourceBackupsEmptyAndFailed(t *testing.T) {
	m, _ := panelApp(t, "resources", withRoute("/project/p/backup", list()))
	require.Contains(t, frame(m), "No backups here yet")
	m, _ = panelApp(t, "resources", func(f *fake) { f.failing["GET /project/shop/backup"] = 500 })
	require.Contains(t, frame(m), "Failed to load backups")
}

func schedule(selector, extra string) string {
	return fmt.Sprintf(`{"id":%q,"name":"nightly","cron_expression":"0 2 * * *","status":"ENABLED","selector":%s,"settings":{%s},"next_run":"2026-12-27T02:00:00Z","last_run":"2026-12-26T02:00:00Z"}`, schedID, selector, extra)
}

func TestPanel_ScheduleSections(t *testing.T) {
	m, _ := panelApp(t, "schedules")
	page := frame(m)
	require.Regexp(t, `Cron\s+0 2 \* \* \*`, page)
	require.Regexp(t, `Status\s+Active`, page)
	require.Regexp(t, `Next Run\s+2026-12-27`, page)
	require.Regexp(t, `Last Run\s+—`, page, "no run yet")
	require.Contains(t, page, "1 selected connection no longer exists")
	require.Regexp(t, `Selection Mode\s+Smart Select`, page)
	require.Regexp(t, `Connections\s+prod-aws`, page)
	require.Contains(t, page, "Deleted connection")
	require.Contains(t, page, "Retention")
	require.Contains(t, page, "Your backups will not be deleted automatically")

	withRetention := schedule(fmt.Sprintf(`{"connection_ids":[%q]}`, connID), `"backup":{"retention":{"days":30,"amount":7}}`)
	m, _ = panelApp(t, "schedules", withRoute("/project/p/schedule", list(withRetention)))
	require.Regexp(t, `Days\s+30`, frame(m))
	require.Regexp(t, `Amount\s+7`, frame(m))
}

func TestPanel_ScheduleShowsTenResourcesAndHowManyMore(t *testing.T) {
	var rows []string
	for i := range 10 {
		rows = append(rows, resourceNamed(fmt.Sprintf("00000000-0000-0000-0000-%012d", i), fmt.Sprintf("db-%02d", i)))
	}
	more := fmt.Sprintf(`{"data":[%s],"meta":{"total":13}}`, strings.Join(rows, ","))
	m, f := panelApp(t, "schedules", withRoute("/project/p/resource", more))
	page := frame(m)
	require.Contains(t, page, "db-00")
	require.Contains(t, page, "db-09")
	require.Contains(t, page, "+3 more")
	query, _ := f.query("/project/shop/resource")
	require.Equal(t, "10", query.Get("per_page"))
	require.Equal(t, "ACTIVE", query.Get("status"))
	require.Equal(t, connID, query.Get("connection_id"))
	require.Contains(t, page, "View resources")

	fixed := schedule(fmt.Sprintf(`{"resource_ids":[%q,%q]}`, resID, goneID), "")
	m, _ = panelApp(t, "schedules", withRoute("/project/p/schedule", list(fixed)))
	require.NotContains(t, frame(m), "Deleted resource", "the lists have not settled the id yet")
	ageLists(m, 20*time.Second)
	refresh(m)
	page = frame(m)
	require.Regexp(t, `Selection Mode\s+Specific resources`, page)
	require.Contains(t, page, "2 resources selected")
	require.Contains(t, page, "orders-db")
	require.Contains(t, page, "Deleted resource")
}

func TestPanel_RunSections(t *testing.T) {
	skipped := fmt.Sprintf(`{"id":"88888888-8888-8888-8888-888888888888","run_id":"abc123","schedule_id":%q,"run_at":"2026-12-26T02:00:00Z","status":"COMPLETED","status_details":{"skipped":[{"resource_id":%q,"code":"MISSING_FROM_CLOUD","connection_id":%q,"connection_name":"prod-aws","resource_type":"DATABASE"},{"resource_id":%q,"code":"BACKUP_DENIED","backup_type":"DATABASE_SNAPSHOT","missing_permissions":["rds:Create"],"connection_id":%q,"resource_type":"DATABASE"}]}}`, schedID, resID, connID, goneID, connID)
	m, _ := startAppWith(t, "shop", withRoute("/project/p/schedule/"+schedID+"/history", list(skipped)))
	send(m, tea.WindowSizeMsg{Width: 160, Height: 70})
	goTo(m, "schedules")
	typ(m, "H")
	typ(m, "d")
	page := frame(m)
	require.Regexp(t, `Status\s+Completed`, page)
	require.Regexp(t, `Schedule\s+nightly`, page)
	require.Contains(t, page, "2 resources skipped")
	require.Contains(t, page, "Database")
	require.Contains(t, page, "No longer exists in the cloud")
	require.Contains(t, page, "No permission to back up as Database Snapshot")
	require.Contains(t, page, "missing rds:Create")
}

func TestPanel_BackupSections(t *testing.T) {
	m, _ := panelApp(t, "backups")
	page := frame(m)
	require.Regexp(t, `Status\s+Available`, page)
	require.Regexp(t, `Origin\s+Created by Trustattic`, page)
	require.Contains(t, page, "Source")
	require.Regexp(t, `Resource\s+orders-db`, page)
	require.Regexp(t, `Connection\s+prod-aws`, page)
	require.Regexp(t, `Resource Type\s+Database`, page)
	require.Contains(t, page, "This backup can be restored")
	require.Contains(t, page, "View restores")
	require.Regexp(t, `Run ID\s+0abc1230`, page)

	failed := fmt.Sprintf(`{"id":%q,"backup_type":"db_snapshot","provider_resource_id":"db-1","provider_region":"eu-west-1","provider_kind":"aws","status":"FAILED","restorable":false,"created_internally":true,"created_at":"2026-12-26T02:00:00Z","connection_id":%q,"status_details":{"code":"PROVIDER_ERROR","message":"quota exceeded"}}`, backupID, connID)
	m, _ = panelApp(t, "backups", withRoute("/project/p/backup", list(failed)))
	require.Contains(t, frame(m), "Provider error")
	require.Contains(t, frame(m), "quota exceeded")
	require.Contains(t, frame(m), "The backup failed")
}

func TestPanel_RestoreSections(t *testing.T) {
	m, _ := panelApp(t, "restores")
	page := frame(m)
	require.Regexp(t, `Status\s+Completed`, page)
	require.Contains(t, page, "Source")
	require.Contains(t, page, "Restored Resource")
	require.Contains(t, page, "Not available yet")
	require.Contains(t, page, "Backup")
}

func TestPanel_OthersShowTheFields(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "activity")
	typ(m, "d")
	require.Contains(t, title(m), "Details")
	require.Contains(t, frame(m), "Project.Update")
	require.False(t, m.screen.panel)
}

func TestPanel_TabEnterFollowsALinkAndEscRetraces(t *testing.T) {
	m, _ := panelApp(t, "resources")
	tabTo(t, m, "prod-aws")
	press(m, tea.KeyEnter)
	require.NotNil(t, m.screen.one)
	require.Equal(t, "connections", m.screen.view.Name)
	require.Regexp(t, `Provider\s+AWS`, frame(m))
	require.Contains(t, footer(m), "prod-aws")

	press(m, tea.KeyEscape)
	require.Nil(t, m.screen.one)
	require.True(t, m.screen.panel, "back on the page of the resource")
	require.Contains(t, frame(m), "Provider Region")

	press(m, tea.KeyEscape)
	require.False(t, m.screen.panel, "back on the table")
	require.Contains(t, title(m), "Resources")
}

func TestPanel_ALinkToSeveralOpensTheTable(t *testing.T) {
	m, f := panelApp(t, "connections")
	tabTo(t, m, "View backups")
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "Backups")
	require.True(t, f.has("/project/shop/backup", "connection_id", connID))
	press(m, tea.KeyEscape)
	require.True(t, m.screen.panel)
	require.Contains(t, title(m), "Details")
}

func TestPanel_DeletedItemIsPlainText(t *testing.T) {
	orphan := fmt.Sprintf(`{"id":%q,"backup_type":"db_snapshot","provider_resource_id":"db-1","provider_region":"eu-west-1","provider_kind":"aws","status":"AVAILABLE","restorable":true,"created_internally":true,"created_at":"2026-12-26T02:00:00Z","resource_id":%q,"connection_id":%q}`, backupID, goneID, goneID)
	m, _ := panelApp(t, "backups", withRoute("/project/p/backup", list(orphan)))
	require.Regexp(t, `Connection\s+Deleted connection`, frame(m))
	require.Regexp(t, `Resource\s+Deleted resource`, frame(m))
	for range 30 {
		press(m, tea.KeyTab)
		require.NotContains(t, focusedLine(m), "Deleted", "not a link")
	}
}

func TestPanel_RefreshesWithTheTable(t *testing.T) {
	m, f := panelApp(t, "backups")
	require.Regexp(t, `Status\s+Available`, frame(m))
	failed := fmt.Sprintf(`{"id":%q,"backup_type":"db_snapshot","provider_resource_id":"db-1","provider_region":"eu-west-1","provider_kind":"aws","status":"FAILED","restorable":false,"created_internally":true,"created_at":"2026-12-26T02:00:00Z","resource_id":%q,"connection_id":%q}`, backupID, resID, connID)
	setRoute(f, "/project/p/backup", list(failed))
	refresh(m)
	require.Regexp(t, `Status\s+Failed`, frame(m))
}

func TestPanel_LinkPanelReadsOnceAndOnCtrlR(t *testing.T) {
	m, f := panelApp(t, "restores")
	require.NotNil(t, m.screen.view)
	tabTo(t, m, backupID)
	press(m, tea.KeyEnter)
	require.NotNil(t, m.screen.one)
	require.Equal(t, "backups", m.screen.view.Name)
	n := count(f, "/project/shop/backup")
	require.Positive(t, n)
	require.Contains(t, frame(m), "Source")

	refresh(m)
	refresh(m)
	require.Equal(t, n, count(f, "/project/shop/backup"), "not read every 5 seconds")
	send(m, tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	require.Equal(t, n+1, count(f, "/project/shop/backup"))
}

func TestPanel_LoadingThenTheItem(t *testing.T) {
	restore := fmt.Sprintf(`{"id":%q,"status":"AVAILABLE","provider_kind":"aws","provider_resource_id":"db-1","provider_region":"eu-west-1","backup_id":%q,"original_resource_id":%q,"created_at":"2026-12-26T03:00:00Z"}`, restoreID, backupID, resID)
	m, _ := panelApp(t, "restores", withRoute("/project/p/restore", list(restore)))
	tabTo(t, m, backupID)
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.Contains(t, frame(m), "Loading…")
	settle(m, cmd)
	require.NotContains(t, frame(m), "Loading…")
	require.Contains(t, frame(m), "Source")
}

func TestPanel_RowKeysWork(t *testing.T) {
	m, f := panelApp(t, "backups")
	require.Contains(t, keysOf(m), "<r> Restore")
	typ(m, "r")
	require.Contains(t, footer(m), "Restore backup")
	typ(m, "y")
	require.NotEmpty(t, f.changes())
	require.Contains(t, f.changes()[0].Path, backupID+"/restore")
}

func TestPanel_CopyValue(t *testing.T) {
	m, _ := panelApp(t, "backups")
	tabTo(t, m, backupID)
	press(m, tea.KeyEnter)
	require.Contains(t, footer(m), "copied")
}

func TestPanel_RestoreFindsItsConnectionThroughTheBackup(t *testing.T) {
	orphan := fmt.Sprintf(`{"id":%q,"status":"AVAILABLE","provider_kind":"aws","provider_resource_id":"db-1","provider_region":"eu-west-1","backup_id":%q,"created_at":"2026-12-26T03:00:00Z"}`, restoreID, backupID)
	m, f := panelApp(t, "restores", withRoute("/project/p/restore", list(orphan)))
	require.Regexp(t, `Connection\s+prod-aws`, frame(m))
	require.Positive(t, count(f, "/project/shop/backup"), "the backup was searched")
}

func TestPanel_ScrollKeys(t *testing.T) {
	m, _ := startApp(t, "shop")
	send(m, tea.WindowSizeMsg{Width: 100, Height: 14})
	goTo(m, "resources")
	typ(m, "d")
	require.NotContains(t, frame(m), "View restores", "the last section is below the fold")
	for range 40 {
		press(m, tea.KeyDown)
	}
	require.Contains(t, frame(m), "View restores")
	press(m, tea.KeyHome)
	require.Contains(t, frame(m), "General")
}

func TestPanel_EveryPathByKeysOnly(t *testing.T) {
	m, _ := startApp(t, "shop")
	send(m, tea.WindowSizeMsg{Width: 160, Height: 70})
	goTo(m, "connections")
	typ(m, "R") // resources of the connection
	typ(m, "B") // its backups
	typ(m, "d")
	tabTo(t, m, "View restores")
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "Restores")
	typ(m, "d")
	tabTo(t, m, backupID)
	press(m, tea.KeyEnter)
	require.Equal(t, "backups", m.screen.view.Name)
	for _, want := range []string{"Details", "Restores", "Details", "Backups", "Resources", "Connections"} {
		press(m, tea.KeyEscape)
		require.Contains(t, title(m), want)
	}
}

func TestFrames_PanelFitsEverySize(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 40}, {160, 50}, {60, 15}} {
		for _, screen := range []string{"connections", "resources", "schedules", "backups", "restores"} {
			m, _ := startApp(t, "shop")
			send(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			goTo(m, screen)
			typ(m, "d")
			require.True(t, m.screen.panel, screen)
			lines := frameLines(m)
			require.LessOrEqual(t, len(lines), size[1], "%s at %v", screen, size)
			for _, l := range lines {
				require.LessOrEqual(t, ansi.StringWidth(l), size[0], "%s at %v: %q", screen, size, l)
			}
		}
	}
}

func TestPanel_ShiftTabWhenTheStopsShrank(t *testing.T) {
	m, _ := panelApp(t, "connections")
	m.screen.focus = 99

	require.NotPanics(t, func() { send(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}) })
	require.LessOrEqual(t, m.screen.focus, len(m.stops()))
}

func TestPanel_BreadcrumbNamesTheFilteredRow(t *testing.T) {
	two := list(
		`{"id":"`+connID+`","name":"alpha","provider_kind":"aws","status":"STATUS_HEALTHY"}`,
		`{"id":"22222222-2222-2222-2222-222222222222","name":"beta","provider_kind":"aws","status":"STATUS_HEALTHY"}`,
	)
	m, _ := startAppWith(t, "shop", withRoute("/project/p/connection", two))
	goTo(m, "connections")
	typ(m, "/beta")
	press(m, tea.KeyEnter)
	typ(m, "d")

	require.Contains(t, frame(m), "<beta>")
	require.NotContains(t, frame(m), "<alpha>")
}

const otherBackupID = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbb2"

func TestPanel_RowKeysActOnThePageNotOnTheSelection(t *testing.T) {
	m, f := startAppWith(t, "shop", withRoute("/project/p/backup", list(backupOf(backupID, resID), backupOf(otherBackupID, resID))))
	send(m, tea.WindowSizeMsg{Width: 160, Height: 70})
	goTo(m, "backups")
	space(m)
	require.Contains(t, title(m), "1 selected")
	typ(m, "d")
	require.True(t, m.screen.panel)

	typ(m, "r")
	typ(m, "y")

	require.Len(t, f.changes(), 1)
	require.Contains(t, f.changes()[0].Path, otherBackupID+"/restore", "the backup the page shows, not the selected one")
}

func TestPanel_LeavingBeforeTheRelatedReadAnswersReadsItAgain(t *testing.T) {
	m, _ := startApp(t, "shop")
	send(m, tea.WindowSizeMsg{Width: 160, Height: 70})
	goTo(m, "resources")
	_, pending := m.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
	tabTo(t, m, "prod-aws")
	press(m, tea.KeyEnter)
	require.NotNil(t, m.screen.one)

	settle(m, pending)
	press(m, tea.KeyEscape)

	require.True(t, m.screen.panel)
	require.NotContains(t, frame(m), "Loading…")
}

func TestPanel_AnItemOpensAndComesBackAtTheTop(t *testing.T) {
	m, _ := startApp(t, "shop")
	send(m, tea.WindowSizeMsg{Width: 160, Height: 10})
	goTo(m, "resources")
	typ(m, "d")
	tabTo(t, m, "prod-aws")
	typ(m, "G")
	require.Positive(t, m.viewport.YOffset(), "the page is longer than the window")
	press(m, tea.KeyEnter)
	require.NotNil(t, m.screen.one)
	require.Zero(t, m.viewport.YOffset(), "the page of the item opens at its top")

	typ(m, "G")
	press(m, tea.KeyEscape)
	require.True(t, m.screen.panel)
	require.Zero(t, m.viewport.YOffset(), "the page we came back to is at its top")
}

func TestPanel_ConnectionSaysWhatWorks(t *testing.T) {
	doc := fmt.Sprintf(`{"id":%q,"name":"prod-aws","provider_kind":"aws","status":"STATUS_DEGRADED","status_details":{"regions":{"status":"OK"},"resource_types":{"DATABASE":{"read":{"status":"OK"},"backup":{"DATABASE_SNAPSHOT":{"status":"NOK","missing":["rds:Create"]}}}}}}`, connID)
	m, _ := panelApp(t, "connections", withRoute("/project/p/connection", list(doc)))
	page := frame(m)
	require.Regexp(t, `Database\s+can read; cannot back up \(Database Snapshot\)`, page)
	require.Regexp(t, `Resources\s+1 resource ›`, page)
	require.NotContains(t, page, "{")
}

func TestPanel_ResourceShowsWhereTheOtherBackupsAre(t *testing.T) {
	more := fmt.Sprintf(`{"data":[%s],"meta":{"total":9}}`, backupOf(backupID, resID))
	m, _ := panelApp(t, "resources", withRoute("/project/p/backup", more))
	require.Contains(t, frame(m), "+8 more ›")
	tabTo(t, m, "+8 more")
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "Backups(shop/orders-db)")
}

func TestPanel_ArrowsMoveOverTheLinks(t *testing.T) {
	m, _ := panelApp(t, "connections")
	for range 2 {
		press(m, tea.KeyDown)
	}
	require.Contains(t, focusedLine(m), "View resources")
	press(m, tea.KeyUp)
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "Resources(shop/prod-aws)")
}
