package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

func TestFilterForm_PicksFromListsAndFillsInWhatIsOn(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "resources")
	require.Contains(t, keysOf(m), "<f> Filter")

	typ(m, "f")
	require.Contains(t, title(m), "Filter resources")
	pick(t, m, "database", "disk")
	pick(t, m, connID)
	skip(m, 1)
	pick(t, m, "env:prod")
	skip(m, 2)

	require.Nil(t, m.form)
	require.Contains(t, title(m), "Type=Database|Disk", "the filter in words")
	require.Contains(t, title(m), "Connection=prod-aws")
	query, _ := platform.query("/project/shop/resource")
	require.Equal(t, []string{"database", "disk"}, query["resource_type"])
	require.Equal(t, connID, query.Get("connection_id"))
	require.Equal(t, "env:prod", query.Get("tags"))

	typ(m, "f")
	require.Contains(t, frame(m), "[•] Database")
	press(m, tea.KeyEscape)
	press(m, tea.KeyEscape)
	require.NotContains(t, title(m), "Type=", "esc clears the filter")
}

func TestFilterForm_EveryScreenWithPicksOpens(t *testing.T) {
	for _, screen := range []string{"connections", "resources", "schedules", "backups", "restores", "activity"} {
		m, _ := startApp(t, "shop")
		goTo(m, screen)
		typ(m, "f")
		require.NotNil(t, m.form, "%s: %s", screen, footer(m))
		for range 8 {
			if m.form != nil {
				enter(m)
			}
		}
		require.Nil(t, m.form, screen)
		require.NotContains(t, title(m), "=", "nothing was picked: %s", screen)
	}
	m, _ := startApp(t, "shop")
	goTo(m, "members")
	typ(m, "f")
	require.Contains(t, footer(m), "no filters")
}

func TestFilterForm_SeveralConnectionStatuses(t *testing.T) {
	m, platform := connectionsApp(t, forms)
	typ(m, "f")
	skip(m, 1)
	point(t, m, "STATUS_OK")
	press(m, tea.KeySpace)
	point(t, m, "STATUS_FAILED")
	press(m, tea.KeySpace)
	require.Contains(t, keysOf(m), "<ctrl-s> Apply")
	send(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	require.Nil(t, m.form)
	query, _ := platform.query("/project/shop/connection")
	require.Equal(t, []string{"STATUS_OK", "STATUS_FAILED"}, query["status"])
}
