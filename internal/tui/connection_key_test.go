package tui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

func TestO_ShowsTheConnectionWithTheCursorOnIt(t *testing.T) {
	others := make([]string, 0, 130)
	for i := range 130 {
		others = append(others, fmt.Sprintf(`{"id":"00000000-0000-0000-0000-%012d","name":"conn-%03d","provider_kind":"aws","status":"STATUS_OK"}`, i, i))
	}
	last := fmt.Sprintf(`{"id":%q,"name":"prod-aws","provider_kind":"aws","status":"STATUS_OK"}`, connID)
	m, _ := startAppWith(t, "shop", withRoute("/project/p/connection", list(append(others, last)...)))
	goTo(m, "backups")
	require.Contains(t, keysOf(m), "<o> Connection")

	press(m, 'o')
	require.Contains(t, title(m), "Connections")
	rows := m.visible()
	require.Equal(t, connID, text(rows[m.screen.cursor]["id"]), "the cursor is on the connection, though it is past the first page")
	require.Contains(t, footer(m), "<backups>")

	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Backups")
}

func TestO_LeftOutWhenTheConnectionIsGone(t *testing.T) {
	gone := fmt.Sprintf(`{"id":%q,"backup_type":"db_snapshot","provider_resource_id":"db-1","provider_region":"eu-west-1","provider_kind":"aws","status":"AVAILABLE","restorable":true,"created_internally":true,"created_at":"2026-12-26T02:00:00Z","resource_id":%q,"connection_id":%q}`, backupID, resID, goneID)
	m, _ := startAppWith(t, "shop", withRoute("/project/p/backup", list(gone)))
	goTo(m, "backups")
	require.NotContains(t, keysOf(m), "<o>")
	press(m, 'o')
	require.Contains(t, title(m), "Backups", "o does nothing")

	goTo(m, "connections")
	require.NotContains(t, keysOf(m), "<o>", "only rows that belong to a connection")
	goTo(m, "schedules")
	require.NotContains(t, keysOf(m), "<o>")
}

func TestO_RestoreUsesItsSourceResource(t *testing.T) {
	restore := func(id, original string) string {
		ids := ""
		if original != "" {
			ids = fmt.Sprintf(`"original_resource_id":%q,`, original)
		}
		return fmt.Sprintf(`{"id":%q,"status":"AVAILABLE","provider_kind":"aws","provider_resource_id":"db-1","provider_region":"eu-west-1","backup_id":%q,%s"created_at":"2026-12-26T03:00:00Z"}`, id, backupID, ids)
	}
	m, _ := startAppWith(t, "shop", withRoute("/project/p/restore", list(restore(restoreID, resID), restore(copyID, ""))))
	goTo(m, "restores")
	require.Contains(t, keysOf(m), "<o> Connection", "the connection of the resource it restored from")
	press(m, 'o')
	require.Contains(t, title(m), "Connections")
	press(m, tea.KeyEscape)

	press(m, tea.KeyDown)
	require.NotContains(t, keysOf(m), "<o>", "a restore with no source resource has no connection")

	goTo(m, "resources")
	require.Contains(t, keysOf(m), "<o> Connection")
}
