package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

// answers runs cmd, and the commands of a batch, and returns what they answered; the clock is dropped.
func answers(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if batch, ok := msg.(tea.BatchMsg); ok {
			var all []tea.Msg
			for _, c := range batch {
				all = append(all, answers(c)...)
			}
			return all
		}
		return []tea.Msg{msg}
	case <-time.After(150 * time.Millisecond):
		return nil
	}
}

// count is how many requests went to the path.
func count(f *fake, path string) int {
	n := 0
	for _, r := range f.requests() {
		if r.Path == path {
			n++
		}
	}
	return n
}

func setRoute(f *fake, path, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.routes[path] = body
}

// refresh loads the screen again now.
func refresh(m *Model) {
	m.screen.lastAttempt = time.Time{}
	send(m, tickMsg{})
}

func ageLists(m *Model, age time.Duration) {
	for _, k := range m.kept {
		k.asked = time.Now().Add(-age)
	}
}

const newResID = "77777777-0000-0000-0000-000000000001"

func backupOf(id, resource string) string {
	return fmt.Sprintf(`{"id":%q,"backup_type":"db_snapshot","provider_resource_id":"db-1","provider_region":"eu-west-1","provider_kind":"aws","status":"AVAILABLE","restorable":true,"created_internally":true,"created_at":"2026-12-26T02:00:00Z","resource_id":%q,"connection_id":%q}`, id, resource, connID)
}

func resourceNamed(id, name string) string {
	return fmt.Sprintf(`{"id":%q,"name":%q,"resource_type":"database","provider_kind":"aws","provider_region":"eu-west-1","status":"AVAILABLE","connection_id":%q,"created_at":"2026-12-01T02:00:00Z","tags":[]}`, id, name, connID)
}

func TestNames_ShortFormUntilTheyArrive(t *testing.T) {
	m, _ := startApp(t, "shop")
	var next []tea.Cmd
	for _, msg := range answers(m.goTo("backups")) {
		_, cmd := m.Update(msg)
		next = append(next, cmd)
	}
	require.Contains(t, frame(m), "eeeeeeee", "the resource shows its short id while the names are read")
	require.Contains(t, frame(m), "cccccccc")

	settle(m, tea.Batch(next...))
	require.Contains(t, frame(m), "orders-db")
	require.Contains(t, frame(m), "prod-aws")
	require.NotContains(t, frame(m), "eeeeeeee")
}

func TestNames_ReadingFailsKeepsTheShortForm(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(f *fake) { f.failing["GET /project/shop/resource"] = 500 })
	goTo(m, "backups")
	require.Contains(t, frame(m), "eeeeeeee")
	require.Contains(t, frame(m), "prod-aws", "the other names still arrive")
	require.NotContains(t, frame(m), "deleted", "a failed read says nothing about the id")
}

func TestNames_ReadAfterThePageNotBefore(t *testing.T) {
	m, f := startApp(t, "shop")
	before := len(f.requests())
	goTo(m, "backups")
	var paths []string
	for _, r := range f.requests()[before:] {
		paths = append(paths, r.Path)
	}
	backups, resources := -1, -1
	for i, p := range paths {
		if p == "/project/shop/backup" && backups < 0 {
			backups = i
		}
		if p == "/project/shop/resource" && resources < 0 {
			resources = i
		}
	}
	require.GreaterOrEqual(t, backups, 0, "%v", paths)
	require.Greater(t, resources, backups, "the table does not wait for the names: %v", paths)
}

func TestNames_ReadAgainAfterAMinute(t *testing.T) {
	m, f := startApp(t, "shop")
	goTo(m, "backups")
	n := count(f, "/project/shop/resource")
	require.Equal(t, 1, n)

	ageLists(m, 30*time.Second)
	refresh(m)
	require.Equal(t, n, count(f, "/project/shop/resource"), "not yet a minute")

	ageLists(m, 61*time.Second)
	refresh(m)
	require.Equal(t, n+1, count(f, "/project/shop/resource"))
}

func TestNames_NewItemIsReadAgainAfter15Seconds(t *testing.T) {
	m, f := startAppWith(t, "shop", func(f *fake) {
		f.routes["/project/p/backup"] = list(backupOf(backupID, resID))
	})
	goTo(m, "backups")
	require.Contains(t, frame(m), "orders-db")
	n := count(f, "/project/shop/resource")

	setRoute(f, "/project/p/backup", list(backupOf(backupID, resID), backupOf(restoreID, newResID)))
	refresh(m)
	require.Contains(t, frame(m), "77777777", "a new id is shown short")
	require.NotContains(t, frame(m), "deleted")
	require.Equal(t, n, count(f, "/project/shop/resource"), "read less than 15 seconds ago")

	setRoute(f, "/project/p/resource", list(resourceNamed(resID, "orders-db"), resourceNamed(newResID, "fresh-db")))
	ageLists(m, 16*time.Second)
	refresh(m)
	require.Equal(t, n+1, count(f, "/project/shop/resource"))
	require.Contains(t, frame(m), "fresh-db")
}

func TestNames_DeletedAfterAReadThatLacksIt(t *testing.T) {
	m, f := startAppWith(t, "shop", func(f *fake) {
		f.routes["/project/p/backup"] = list(backupOf(backupID, goneID))
	})
	goTo(m, "backups")
	require.Contains(t, frame(m), "deleted")
	n := count(f, "/project/shop/resource")

	ageLists(m, 20*time.Second)
	refresh(m)
	require.Equal(t, n, count(f, "/project/shop/resource"), "a deleted id asks for no more reads")
	require.Contains(t, frame(m), "deleted")
}

func TestNames_TwoItemsOneName(t *testing.T) {
	m, _ := startApp(t, "shop")
	require.Empty(t, m.idsNamed("connections", "prod"), "none: nothing is read yet")

	rows := []Row{{"id": "1", "name": "Prod"}, {"id": "2", "name": "prod"}, {"id": "3", "name": "dev"}}
	m.onNames(namesMsg{project: "shop", kind: "connections", rows: rows[2:], started: time.Now()})
	require.Empty(t, m.idsNamed("connections", "prod"))
	require.Equal(t, []string{"3"}, m.idsNamed("connections", "DEV"), "one")

	m.onNames(namesMsg{project: "shop", kind: "connections", rows: rows, started: time.Now()})
	require.ElementsMatch(t, []string{"1", "2"}, m.idsNamed("connections", "prod"), "two share it, case ignored")
	require.Equal(t, "Prod", m.name("connections", "1"))
}

func TestNames_ControlCharactersAreRemoved(t *testing.T) {
	m, _ := startApp(t, "shop")
	m.onNames(namesMsg{project: "shop", kind: "connections", rows: []Row{{"id": "1", "name": "a\x1b[31mb\x07"}}, started: time.Now()})
	require.Equal(t, "a[31mb", m.name("connections", "1"))
}

func TestNames_AfterAnActionAndCtrlR(t *testing.T) {
	m, f := startApp(t, "shop")
	goTo(m, "backups")
	n := count(f, "/project/shop/resource")

	send(m, tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	require.Equal(t, n+1, count(f, "/project/shop/resource"), "Ctrl-R reads the lists again")

	goTo(m, "schedules")
	c := count(f, "/project/shop/connection")
	typ(m, "r")
	typ(m, "y")
	require.NotEmpty(t, f.changes(), "the schedule ran")
	refresh(m)
	require.Greater(t, count(f, "/project/shop/connection"), c, "an action makes the lists stale")
}

func TestNames_LateAnswerOfTheOldProjectIsDropped(t *testing.T) {
	m, _ := startApp(t, "shop")
	m.onNames(namesMsg{project: "acme", kind: "connections", rows: []Row{{"id": "1", "name": "elsewhere"}}, started: time.Now()})
	require.NotEqual(t, "elsewhere", m.name("connections", "1"))
}

func TestNames_SwitchingProjectForgetsThem(t *testing.T) {
	m, _ := startApp(t, "shop")
	m.onNames(namesMsg{project: "shop", kind: "connections", rows: []Row{{"id": "1", "name": "mine"}}, started: time.Now()})
	require.Equal(t, "mine", m.name("connections", "1"))
	send(m, tea.KeyPressMsg{Code: '1', Text: "1"})
	require.NotEqual(t, "mine", m.name("connections", "1"))
}

func TestActivity_AccountNamesAndSystem(t *testing.T) {
	entry := func(account string) string {
		extra := ""
		if account != "" {
			extra = fmt.Sprintf(`"account_id":%q,`, account)
		}
		return fmt.Sprintf(`{"id":"77777777-7777-7777-7777-777777777777",%s"occurred_at":"2026-12-26T04:00:00Z","project_id":%q,"action":"Project.Update","kind":"write","subject":"project","payload":{}}`, extra, shopID)
	}
	m, _ := startAppWith(t, "shop", withRoute("/activity-log", list(entry(memberID), entry(""))))
	goTo(m, "activity")
	require.Contains(t, frame(m), "ACCOUNT")
	require.Contains(t, frame(m), "Max")
	require.Contains(t, frame(m), "System")
	require.True(t, strings.Contains(frame(m), "Max") && strings.Index(frame(m), "ACCOUNT") < strings.Index(frame(m), "Max"))
}
