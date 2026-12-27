package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

func connectionWith(id, status string) string {
	return fmt.Sprintf(`{"id":%q,"name":"c-%s","provider_kind":"aws","status":%q}`, id, status, status)
}

func scheduleWith(id, name, status string, connections ...string) string {
	return fmt.Sprintf(`{"id":%q,"name":%q,"cron_expression":"0 2 * * *","status":%q,"selector":{"connection_ids":[%s]},"settings":{}}`, id, name, status, `"`+strings.Join(connections, `","`)+`"`)
}

func failedBackup(id string, age time.Duration) string {
	return fmt.Sprintf(`{"id":%q,"backup_type":"db_snapshot","status":"FAILED","created_at":%q}`, id, time.Now().Add(-age).UTC().Format(time.RFC3339))
}

// protected is a project whose connection works, whose schedule runs, and that has no failed backup and no notification.
func protected(f *fake) {
	f.routes["/project/p/connection"] = list(connectionWith(connID, "STATUS_OK"))
	f.routes["/project/p/schedule"] = list(scheduleWith(schedID, "nightly", "ENABLED", connID))
	f.routes["/project/p/notification"] = list()
	f.routes["/project/p/backup?status=FAILED"] = list()
}

// overviewRow is the line of the table that starts with the area.
func overviewRow(m *Model, area string) string {
	for _, line := range strings.Split(frame(m), "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, "│ >*"), area+" ") {
			return line
		}
	}
	return ""
}

func TestOverview_AProjectOpensOnIt(t *testing.T) {
	m, _ := startAppWith(t, "shop", protected)

	require.Contains(t, title(m), "Overview")
	for _, area := range []string{"protection", "connections", "schedules", "failures", "notifications"} {
		require.NotEmpty(t, overviewRow(m, area), area)
	}
	require.Contains(t, overviewRow(m, "protection"), "PROTECTED")
}

func TestOverview_ColonOverviewGoesThere(t *testing.T) {
	m, _ := startAppWith(t, "shop", protected)
	goTo(m, "schedules")
	require.Contains(t, title(m), "Schedules")

	goTo(m, "overview")

	require.Contains(t, title(m), "Overview")
}

func TestOverview_ConnectionsNoneOneTwo(t *testing.T) {
	for name, c := range map[string]struct {
		connections []string
		state, said string
	}{
		"none": {nil, "ATTENTION", "no connection"},
		"one":  {[]string{connectionWith(connID, "STATUS_OK")}, "OK", "1 connection: 1 OK, 0 failed"},
		"two":  {[]string{connectionWith(connID, "STATUS_OK"), connectionWith(goneID, "STATUS_FAILED")}, "ATTENTION", "2 connections: 1 OK, 1 failed"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := startAppWith(t, "shop", func(f *fake) {
				protected(f)
				f.routes["/project/p/connection"] = list(c.connections...)
			})

			row := overviewRow(m, "connections")
			require.Contains(t, row, c.state)
			require.Contains(t, row, c.said)
		})
	}
}

func TestOverview_AtRiskSaysWhy(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(f *fake) {
		protected(f)
		f.routes["/project/p/schedule"] = list(scheduleWith(schedID, "nightly", "DISABLED", connID))
	})

	require.Contains(t, overviewRow(m, "schedules"), "ATTENTION")
	require.Contains(t, overviewRow(m, "schedules"), "0 enabled")
	require.Contains(t, overviewRow(m, "protection"), "AT RISK")
	require.Contains(t, overviewRow(m, "protection"), "1 schedule: 0 enabled, 1 paused")
}

func TestOverview_ASchedulePointingAtADeletedConnectionPutsTheProjectAtRisk(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(f *fake) {
		protected(f)
		f.routes["/project/p/schedule"] = list(scheduleWith(schedID, "nightly", "ENABLED", connID, goneID))
	})

	require.Contains(t, overviewRow(m, "schedules"), "1 with a deleted connection")
	require.Contains(t, overviewRow(m, "protection"), "AT RISK")
}

func TestOverview_FailuresCountTheLastDayNoneOneTwo(t *testing.T) {
	old := failedBackup("00000000-0000-0000-0000-00000000000a", 3*24*time.Hour)
	one := failedBackup("00000000-0000-0000-0000-00000000000b", time.Hour)
	two := failedBackup("00000000-0000-0000-0000-00000000000c", 2*time.Hour)
	for name, c := range map[string]struct {
		backups []string
		state   string
		said    string
	}{
		"none":            {nil, "OK", "none in the last 24 hours"},
		"only an old one": {[]string{old}, "OK", "none in the last 24 hours"},
		"one":             {[]string{one, old}, "ATTENTION", "1 failed backup in the last 24 hours"},
		"two":             {[]string{one, two, old}, "ATTENTION", "2 failed backups in the last 24 hours"},
	} {
		t.Run(name, func(t *testing.T) {
			m, platform := startAppWith(t, "shop", func(f *fake) {
				protected(f)
				f.routes["/project/p/backup?status=FAILED"] = list(c.backups...)
			})

			row := overviewRow(m, "failures")
			require.Contains(t, row, c.state)
			require.Contains(t, row, c.said)
			require.True(t, platform.has("/project/shop/backup", "status", "FAILED"))
			if c.state == "ATTENTION" {
				require.Contains(t, overviewRow(m, "protection"), "AT RISK")
			}
		})
	}
}

func TestOverview_OpenNotificationsAreShownAndDoNotDecideProtection(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(f *fake) {
		protected(f)
		f.routes["/project/p/notification"] = list(notification("resource"))
	})

	require.Contains(t, overviewRow(m, "notifications"), "1 open notification")
	require.Contains(t, overviewRow(m, "protection"), "PROTECTED")
}

func TestOverview_EnterOpensWhatTheRowSums(t *testing.T) {
	m, platform := startAppWith(t, "shop", protected)

	typ(m, "jjj")
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "Backups")
	require.Contains(t, title(m), "status=FAILED")
	require.True(t, platform.has("/project/shop/backup", "status", "FAILED"))

	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Overview")
	typ(m, "kk")
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "Connections")
}

func TestOverview_TheProjectsScreenOpensAProjectOnIt(t *testing.T) {
	m, _ := startApp(t, "")
	typ(m, "j")
	press(m, tea.KeyEnter)

	require.Contains(t, title(m), "Overview")
	require.Contains(t, header(m), "Project: acme")
}

func TestOverview_AFailedReadShowsFailedAndNeverProtected(t *testing.T) {
	for _, read := range []string{"connection", "schedule", "backup", "notification"} {
		t.Run(read, func(t *testing.T) {
			m, _ := startAppWith(t, "shop", func(f *fake) {
				protected(f)
				f.failing["GET /project/shop/"+read] = 500
			})

			require.Contains(t, frame(m), "Failed")
			require.NotContains(t, frame(m), "PROTECTED")
		})
	}
}
