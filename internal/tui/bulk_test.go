package tui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

func scheduleID(i int) string { return fmt.Sprintf("55555555-5555-5555-5555-%012d", i) }

// manySchedules is n enabled schedules, s-1 to s-n, each with its own route to be changed.
func manySchedules(n int, statuses ...string) func(*fake) {
	return func(f *fake) {
		var items []string
		for i := 1; i <= n; i++ {
			status := "ENABLED"
			if i <= len(statuses) {
				status = statuses[i-1]
			}
			items = append(items, scheduleWith(scheduleID(i), fmt.Sprintf("s-%d", i), status, connID))
			f.routes["/project/p/schedule/"+scheduleID(i)] = `{}`
		}
		f.routes["/project/p/connection"] = list(connectionWith(connID, "STATUS_OK"))
		f.routes["/project/p/schedule"] = list(items...)
	}
}

func space(m *Model) { press(m, tea.KeySpace) }

func TestBulk_SpaceSelectsRowsAndTheTitleCountsThem(t *testing.T) {
	m, _ := schedulesScreen(t, manySchedules(3))
	require.NotContains(t, title(m), "selected")

	space(m)
	space(m)

	require.Contains(t, title(m), "2 selected")
	require.Len(t, regexp.MustCompile(`(?m)^│[ >]\*`).FindAllString(frame(m), -1), 2, "a mark at each selected row")
	require.Contains(t, keysOf(m), "<space> Select")

	press(m, tea.KeyUp)
	space(m)
	require.Contains(t, title(m), "1 selected", "Space on a selected row clears it")
}

func TestBulk_EscClearsTheSelectionBeforeGoingBack(t *testing.T) {
	m, _ := schedulesScreen(t, manySchedules(2))
	space(m)

	press(m, tea.KeyEscape)

	require.NotContains(t, title(m), "selected")
	require.Contains(t, title(m), "Schedules")
}

func TestBulk_AnActionOnSeveralRowsAsksToTypeTheNumber(t *testing.T) {
	for name, c := range map[string]struct {
		selected int
		typed    string
		changes  int
	}{
		"one row":         {1, "1", 1},
		"two rows":        {2, "2", 2},
		"wrong number":    {2, "3", 0},
		"y is not enough": {2, "y", 0},
	} {
		t.Run(name, func(t *testing.T) {
			m, platform := schedulesScreen(t, manySchedules(3))
			for range c.selected {
				space(m)
			}

			typ(m, "p")
			require.Contains(t, footer(m), fmt.Sprintf("Type %d", c.selected))
			require.Empty(t, platform.changes(), "nothing is sent before the number is typed")
			typ(m, c.typed)
			press(m, tea.KeyEnter)

			require.Len(t, platform.changes(), c.changes)
			require.NotContains(t, footer(m), "Type ", "the question is closed")
			if c.changes == 0 {
				require.Contains(t, footer(m), "not confirmed")
			}
		})
	}
}

func TestBulk_EndsWithAListOfWhatWorkedAndWhatFailed(t *testing.T) {
	m, platform := schedulesScreen(t, manySchedules(3))
	platform.failing["PUT /project/shop/schedule/"+scheduleID(2)] = 500
	space(m)
	space(m)
	space(m)

	typ(m, "p")
	typ(m, "3")
	press(m, tea.KeyEnter)

	require.Len(t, platform.changes(), 3, "an error does not stop the rest")
	text := frame(m)
	require.Contains(t, text, "Done (2)")
	require.Contains(t, text, "Failed (1)")
	require.Regexp(t, `(?s)Done \(2\).*s-1.*s-3.*Failed \(1\).*s-2`, text)
	require.NotContains(t, title(m), "selected", "the selection is spent")
}

func TestBulk_RunsFourAtATime(t *testing.T) {
	m, platform := schedulesScreen(t, manySchedules(8))
	platform.delay = 40 * time.Millisecond
	for range 8 {
		space(m)
	}

	typ(m, "p")
	typ(m, "8")
	press(m, tea.KeyEnter)

	require.Len(t, platform.changes(), 8)
	platform.mu.Lock()
	defer platform.mu.Unlock()
	require.Equal(t, 4, platform.peak)
}

func TestBulk_ReadOnlyAndPermissionRefuseBeforeAnyRequest(t *testing.T) {
	t.Run("read-only", func(t *testing.T) {
		t.Setenv("TRUSTATTIC_READONLY", "1")
		m, platform := schedulesScreen(t, manySchedules(2))
		space(m)

		typ(m, "p")

		require.Contains(t, footer(m), "read-only")
		require.Empty(t, platform.changes())
	})
	t.Run("without schedule/manage", func(t *testing.T) {
		setup := manySchedules(2)
		m, platform := schedulesScreen(t, func(f *fake) {
			setup(f)
			f.routes["/account"] = list(strings.Replace(accountRow(meID, "Jane", "jane@example.com"), `,"schedule/manage"`, "", 1))
		})
		space(m)

		typ(m, "p")

		require.Contains(t, footer(m), "schedule/manage")
		require.Empty(t, platform.changes())
	})
}

func TestBulk_RowsThatNeedDifferentActionsAreRefused(t *testing.T) {
	m, platform := schedulesScreen(t, manySchedules(2, "ENABLED", "DISABLED"))
	space(m)
	space(m)

	typ(m, "p")

	require.Contains(t, footer(m), "pause")
	require.Contains(t, footer(m), "resume")
	require.Empty(t, platform.changes())
	require.Contains(t, title(m), "2 selected", "the selection stays to be corrected")
}

func TestBulk_TheFilterLimitsWhatTheActionTouches(t *testing.T) {
	m, platform := schedulesScreen(t, manySchedules(3))
	space(m)
	space(m)

	typ(m, "/s-2")
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "1 selected", "the row the filter hides is not counted")
	typ(m, "p")
	require.Contains(t, footer(m), "Type 1")
	typ(m, "1")
	press(m, tea.KeyEnter)

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "/project/shop/schedule/"+scheduleID(2), got[0].Path)
}

func TestBulk_ASelectionSurvivesARefresh(t *testing.T) {
	m, _ := schedulesScreen(t, manySchedules(3))
	space(m)
	space(m)

	m.screen.lastAttempt = time.Time{}
	send(m, tickMsg{})

	require.Contains(t, title(m), "2 selected")
}

func TestBulk_AnActionThatAsksForAnAnswerWorksOnOneRow(t *testing.T) {
	m, platform := startApp(t, "")
	space(m)
	space(m)

	typ(m, "e")

	require.Contains(t, footer(m), "one row")
	require.Empty(t, platform.changes())
	require.NotContains(t, footer(m), "Name:")
}

func TestBulk_ARowTheActionDoesNotFitIsReportedAsFailedWithoutARequest(t *testing.T) {
	good := `{"id":"` + backupID + `","backup_type":"db_snapshot","provider_resource_id":"db-1","status":"AVAILABLE","restorable":true,"created_at":"2026-12-26T02:00:00Z"}`
	bad := `{"id":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbc","backup_type":"db_snapshot","provider_resource_id":"db-2","status":"FAILED","restorable":false,"created_at":"2026-12-26T01:00:00Z"}`
	m, platform := startAppWith(t, "shop", func(f *fake) {
		f.routes["/project/p/backup"] = list(good, bad)
		f.routes["/project/p/backup/bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbc/restore"] = `{}`
	})
	goTo(m, "backups")
	space(m)
	space(m)

	typ(m, "r")
	typ(m, "2")
	press(m, tea.KeyEnter)

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "/project/shop/backup/"+backupID+"/restore", got[0].Path)
	require.Contains(t, frame(m), "Done (1)")
	require.Regexp(t, `(?s)Failed \(1\).*bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbc.*The backup failed`, frame(m))
}

func TestBulk_TheReportOfEachRowIsKept(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(f *fake) {
		f.routes["/project/p/connection"] = list(connectionWith(connID, "STATUS_OK"), connectionWith(goneID, "STATUS_OK"))
		f.routes["/project/p/connection/"+goneID+"/check"] = `{"regions":{"status":"FAILED","message":"no access"}}`
	})
	goTo(m, "connections")
	space(m)
	space(m)

	typ(m, "c")
	typ(m, "2")
	press(m, tea.KeyEnter)

	require.Contains(t, frame(m), "eu-west-1 reachable")
	require.Contains(t, frame(m), "no access")
}
