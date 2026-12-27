package tui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

func TestNumbers_SwitchAndStayOnTheScreen(t *testing.T) {
	for from, to := range map[string]string{
		"overview": "Overview(acme)", "connections": "Connections(acme)", "resources": "Resources(acme)", "schedules": "Schedules(acme)",
		"backups": "Backups(acme)", "restores": "Restores(acme)", "activity": "Activity(acme)", "members": "Members(acme)",
		"notifications": "Notifications(acme)", "runs": "Schedules(acme)", "copies": "Backups(acme)",
		"projects": "Connections(acme)", "accounts": "Connections(acme)", "tokens": "Connections(acme)",
	} {
		t.Run(from, func(t *testing.T) {
			m, _ := startApp(t, "shop")
			goTo(m, from)

			typ(m, "1")

			require.Contains(t, title(m), " "+to+"[")
			cfg, err := cli.LoadConfig()
			require.NoError(t, err)
			require.Equal(t, "acme", cfg.CurrentProject)
			require.Contains(t, header(m), "Project: acme")
		})
	}
}

func TestNumbers_DropWhatBelongsToTheOldProject(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "connections")
	press(m, tea.KeyEnter)
	typ(m, "/orders")
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "</orders>")

	typ(m, "1")

	require.Contains(t, title(m), " Resources(acme)[")
	require.NotContains(t, title(m), "orders")
	require.NotContains(t, title(m), "prod-aws")
	query, asked := platform.query("/project/acme/resource")
	require.True(t, asked)
	require.Empty(t, query.Get("connection_id"))
	press(m, tea.KeyEscape)
	require.Contains(t, title(m), " Resources(acme)[", "there is nowhere to go back to")
}

func TestNumbers_LatePageIsDropped(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "connections")
	old := m.gen

	typ(m, "1")
	send(m, pageMsg{gen: old, page: Page{Total: 1, Rows: []Row{{"id": "x", "name": "late-shop-connection"}}}})

	require.NotContains(t, frame(m), "late-shop-connection")
}

func TestNumbers_InDetailsFallBackToTheTable(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "connections")
	typ(m, "d")
	require.Contains(t, title(m), " Details ")

	typ(m, "1")

	require.Contains(t, title(m), " Connections(acme)[")
	require.Equal(t, modeList, m.mode)
}

func TestNumbers_KeepAShownToken(t *testing.T) {
	m, _ := startApp(t, "shop")
	m.showText("Created token: shown once, copy it now", "tt_secret_key")
	m.copy = "tt_secret_key"

	typ(m, "1")

	require.Contains(t, frame(m), "tt_secret_key")
	require.Equal(t, "shop", m.project)
	require.Equal(t, modeText, m.mode)
}

func TestNumbers_AreTypedInPromptsAndForms(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "connections")

	typ(m, "/1")
	require.Equal(t, "1", m.input.Value())
	require.Equal(t, "shop", m.project)
	press(m, tea.KeyEscape)

	typ(m, "n")
	typ(m, "1")
	require.Equal(t, "1", m.input.Value())
	require.Equal(t, "shop", m.project)
	press(m, tea.KeyEscape)

	ctrlD(m)
	typ(m, "1")
	require.Equal(t, "1", m.input.Value())
	require.Equal(t, "shop", m.project)
}

func TestNumbers_FreeNumberDoesNothing(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "schedules")

	typ(m, "9")

	require.Equal(t, "shop", m.project)
	require.Contains(t, title(m), " Schedules(shop)[")
}

func TestNumbers_OwnProjectDoesNothing(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "connections")
	press(m, tea.KeyEnter)
	before := len(platform.requests())

	typ(m, "2")

	require.Contains(t, title(m), " Resources(shop/prod-aws)[")
	require.Len(t, platform.requests(), before)
}

func TestProjects_UseStaysOnTheList(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "projects")
	typ(m, "j")
	require.Contains(t, keysOf(m), "<u> Use")
	require.Regexp(t, `(?m)^│  Shop \*`, frame(m), "the current project is marked")

	typ(m, "u")

	require.Equal(t, "acme", m.project)
	require.Contains(t, title(m), " Projects[")
	require.Regexp(t, `(?m)^│> Acme \*`, frame(m))
	require.NotRegexp(t, `(?m)Shop \*`, frame(m))
	cfg, err := cli.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, "acme", cfg.CurrentProject)
}

func TestProjects_OpenGivesANumber(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(p *fake) {
		var items []string
		for i := range 10 {
			items = append(items, fmt.Sprintf(`{"id":%q,"slug":"p%d","name":"P%d","active":true}`, shopID, i, i))
		}
		items = append(items, fmt.Sprintf(`{"id":%q,"slug":"shop","name":"Zz","active":true}`, shopID))
		p.routes["/project"] = list(items...)
		p.routes["/project/p9"] = fmt.Sprintf(`{"id":%q,"slug":"p9","name":"P9","active":true}`, shopID)
	})
	require.Len(t, m.numbers, 9)
	require.Equal(t, "shop", m.numbers[8], "the open project takes the ninth number when all are taken")

	goTo(m, "projects")
	for range 9 {
		press(m, tea.KeyDown)
	}
	press(m, tea.KeyEnter)

	require.Equal(t, "p9", m.project)
	require.Equal(t, "p9", m.numbers[8])
	cfg, err := cli.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, "p9", cfg.NumberedProjects[meID][8])
}

func TestCtrlR_RefreshesNow(t *testing.T) {
	f := newFakeView(3, rowNames)
	m := start(t, 120, 30, f.View)
	require.Len(t, f.asked(), 1)

	send(m, tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	require.Len(t, f.asked(), 2)

	m.screen.fetching = true
	send(m, tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	require.Len(t, f.asked(), 2, "none while one is running")
}
