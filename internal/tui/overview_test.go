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

// homeRow is the line of the table that starts with the section.
func homeRow(m *Model, area string) string {
	for _, line := range strings.Split(frame(m), "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, "│ >*"), area+" ") {
			return line
		}
	}
	return ""
}

func TestHome_AProjectOpensOnIt(t *testing.T) {
	m, _ := startAppWith(t, "shop", protected)

	require.Contains(t, title(m), "Home")
	for _, section := range []string{"Connections", "Resources", "Schedules", "Backups", "Restores", "Notifications", "Activity", "Members"} {
		require.NotEmpty(t, homeRow(m, section), section)
	}
	require.Contains(t, homeRow(m, "Resources"), "1 resource")
	require.Contains(t, homeRow(m, "Restores"), "1 restore")
	require.Contains(t, frame(m), "Protected: ")
}

func TestHome_ColonOverviewGoesThere(t *testing.T) {
	m, _ := startAppWith(t, "shop", protected)
	goTo(m, "schedules")
	require.Contains(t, title(m), "Schedules")

	goTo(m, "overview")

	require.Contains(t, title(m), "Home")
}

func TestHome_ConnectionsNoneOneTwo(t *testing.T) {
	for name, c := range map[string]struct {
		connections []string
		state, said string
	}{
		"none": {nil, "Look here", "no connection"},
		"one":  {[]string{connectionWith(connID, "STATUS_OK")}, "OK", "1 connection: 1 OK, 0 failed"},
		"two":  {[]string{connectionWith(connID, "STATUS_OK"), connectionWith(goneID, "STATUS_FAILED")}, "Look here", "2 connections: 1 OK, 1 failed"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := startAppWith(t, "shop", func(f *fake) {
				protected(f)
				f.routes["/project/p/connection"] = list(c.connections...)
			})

			row := homeRow(m, "Connections")
			require.Contains(t, row, c.state)
			require.Contains(t, row, c.said)
		})
	}
}

func TestHome_AtRiskSaysWhy(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(f *fake) {
		protected(f)
		f.routes["/project/p/schedule"] = list(scheduleWith(schedID, "nightly", "DISABLED", connID))
	})

	require.Contains(t, homeRow(m, "Schedules"), "Look here")
	require.Contains(t, homeRow(m, "Schedules"), "0 enabled")
	require.Contains(t, frame(m), "At risk: ")
	require.Contains(t, frame(m), "At risk: 1 schedule: 0 enabled, 1 paused")
}

func TestHome_ASchedulePointingAtADeletedConnectionPutsTheProjectAtRisk(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(f *fake) {
		protected(f)
		f.routes["/project/p/schedule"] = list(scheduleWith(schedID, "nightly", "ENABLED", connID, goneID))
	})

	require.Contains(t, homeRow(m, "Schedules"), "1 with a deleted connection")
	require.Contains(t, frame(m), "At risk: ")
}

func TestHome_FailuresCountTheLastDayNoneOneTwo(t *testing.T) {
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
		"one":             {[]string{one, old}, "Look here", "1 failed backup in the last 24 hours"},
		"two":             {[]string{one, two, old}, "Look here", "2 failed backups in the last 24 hours"},
	} {
		t.Run(name, func(t *testing.T) {
			m, platform := startAppWith(t, "shop", func(f *fake) {
				protected(f)
				f.routes["/project/p/backup?status=FAILED"] = list(c.backups...)
			})

			row := homeRow(m, "Backups")
			require.Contains(t, row, c.state)
			require.Contains(t, row, c.said)
			require.True(t, platform.has("/project/shop/backup", "status", "FAILED"))
			if c.state == "Look here" {
				require.Contains(t, frame(m), "At risk: ")
			}
		})
	}
}

func TestHome_OpenNotificationsAreShownAndDoNotDecideProtection(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(f *fake) {
		protected(f)
		f.routes["/project/p/notification"] = list(notification("resource"))
	})

	require.Contains(t, homeRow(m, "Notifications"), "1 open notification")
	require.Contains(t, frame(m), "Protected: ")
}

func TestHome_EnterOpensTheSection(t *testing.T) {
	m, platform := startAppWith(t, "shop", protected)

	typ(m, "jjj")
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "Backups(shop)")
	require.True(t, platform.has("/project/shop/backup", "status", "FAILED"), "the failures of the last day were counted")

	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Home")
}

func TestHome_NAddsWhatTheRowIsAbout(t *testing.T) {
	for section, want := range map[string]string{"connections": "New connection", "resources": "New schedule", "schedules": "New schedule", "backups": "New schedule", "members": "Invite member"} {
		t.Run(section, func(t *testing.T) {
			m, _ := startApp(t, "shop")
			for text(m.visible()[m.screen.cursor]["area"]) != section {
				typ(m, "j")
			}
			typ(m, "n")
			require.Contains(t, title(m), want)
			press(m, tea.KeyEscape)
			press(m, tea.KeyEscape)
			require.Contains(t, title(m), "Home")
		})
	}
	m, _ := startApp(t, "shop")
	typ(m, "jjjj")
	typ(m, "n")
	require.Contains(t, footer(m), "nothing can be added here")
}

func TestHome_AnEmptyProjectSaysWhereToStart(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(f *fake) {
		protected(f)
		f.routes["/project/p/connection"] = list()
	})
	require.Contains(t, frame(m), "Start with a connection: press n on Connections")
}

func TestHome_TheProjectsScreenOpensAProjectOnIt(t *testing.T) {
	m, _ := startApp(t, "")
	typ(m, "j")
	press(m, tea.KeyEnter)

	require.Contains(t, title(m), "Home")
	require.Contains(t, header(m), "Project: acme")
}

func TestHome_AFailedReadShowsFailedAndNeverProtected(t *testing.T) {
	for _, read := range []string{"connection", "schedule", "backup", "notification"} {
		t.Run(read, func(t *testing.T) {
			m, _ := startAppWith(t, "shop", func(f *fake) {
				protected(f)
				f.failing["GET /project/shop/"+read] = 500
			})

			require.Contains(t, frame(m), "Failed")
			require.NotContains(t, frame(m), "Protected")
		})
	}
}
