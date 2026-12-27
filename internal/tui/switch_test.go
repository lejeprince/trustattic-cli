package tui

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

const otherID = "abababab-abab-abab-abab-abababababab"

func TestHeader_LateAnswerOfTheOldProjectIsDropped(t *testing.T) {
	m, _ := startApp(t, "shop")
	m.project, m.granted = "acme", nil

	send(m, headerMsg{project: "shop", account: "late", granted: []string{"schedule/manage"}})

	require.Empty(t, m.granted)
	require.NotEqual(t, "late", m.account)
}

func TestSwitch_ForgetsPermissionsUntilTheNewOnesLoad(t *testing.T) {
	m, _ := startApp(t, "shop")
	require.NotEmpty(t, m.granted)

	m.switchProject("acme")

	require.Empty(t, m.granted)
	require.Equal(t, "…", m.permissions)
}

func TestAction_EndsAfterASwitch(t *testing.T) {
	m, _ := startApp(t, "shop")
	m.project = "acme"
	ra := RowAction{Label: "create", Noun: "token"}

	send(m, actionMsg{act: ra, report: "a report", project: "shop"})
	require.Equal(t, modeList, m.mode)
	require.Contains(t, m.message, "shop")
	require.Contains(t, m.message, "create token")

	send(m, actionMsg{act: ra, err: fmt.Errorf("API error 500"), project: "shop"})
	require.Equal(t, modeList, m.mode)
	require.Contains(t, m.message, "shop")
	require.Contains(t, m.message, "API error 500")
}

func TestAction_ASecretShownOnceIsNotLostAfterASwitch(t *testing.T) {
	m, _ := startApp(t, "shop")
	m.project = "acme"

	send(m, actionMsg{act: RowAction{Label: "create", Noun: "token", Copy: true}, report: "tt_secret_key", project: "shop"})

	require.Equal(t, modeText, m.mode)
	require.Equal(t, "tt_secret_key", m.copy)
	require.Contains(t, frame(m), "tt_secret_key")
}

func TestBulk_EndsAfterASwitch(t *testing.T) {
	m, _ := startApp(t, "shop")
	m.project = "acme"

	send(m, bulkMsg{act: RowAction{Label: "check", Noun: "connection"}, rows: []Row{{"id": "1"}}, errs: []error{nil}, reports: []string{""}, project: "shop"})

	require.Equal(t, modeList, m.mode)
	require.Contains(t, m.message, "shop")
}

func TestEditRead_AfterASwitchOpensNoEditor(t *testing.T) {
	t.Setenv("EDITOR", "true")
	m, _ := startApp(t, "shop")
	m.project = "acme"

	_, cmd := m.Update(editReadMsg{edit: &YAMLEdit{Noun: "schedule"}, original: []byte(`{"name":"x"}`), project: "shop"})

	require.Nil(t, cmd)
	require.Nil(t, m.editing)
	require.Contains(t, m.message, "shop")
}

func TestNumbers_SavedPerAccount(t *testing.T) {
	m, _ := startApp(t, "shop")
	require.Equal(t, []string{"acme", "shop"}, m.numbers)
	first, err := cli.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, map[string][]string{meID: {"acme", "shop"}}, first.NumberedProjects)

	second, _ := startAppWith(t, "shop", func(p *fake) {
		require.NoError(t, cli.SaveConfig(first))
		p.routes["/account"] = list(accountRow(otherID, "Max", "max@example.com"))
		p.routes["/project"] = list(`{"id":"` + shopID.String() + `","slug":"shop","name":"Shop","active":true}`)
	})

	require.Equal(t, []string{"shop"}, second.numbers)
	cfg, err := cli.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, map[string][]string{meID: {"acme", "shop"}, otherID: {"shop"}}, cfg.NumberedProjects)
}

func TestNumbers_UnknownAccountSavesNothing(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(p *fake) { p.failing["GET /account"] = 401 })

	require.Empty(t, m.numbers)
	cfg, err := cli.LoadConfig()
	require.NoError(t, err)
	require.Empty(t, cfg.NumberedProjects)
}

func TestNumbers_ProjectListFails(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(p *fake) {
		require.NoError(t, cli.SaveConfig(cli.Config{NumberedProjects: map[string][]string{meID: {"shop", "", "acme"}}}))
		p.failing["GET /project"] = 503
	})

	require.Equal(t, []string{"shop", "", "acme"}, m.numbers)
	cfg, err := cli.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, []string{"shop", "", "acme"}, cfg.NumberedProjects[meID])
}

func TestNumbers_OverlappingHeaderLoadsKeepEveryNumber(t *testing.T) {
	m, _ := startAppWith(t, "p0", func(p *fake) {
		var items []string
		for i := range 9 {
			items = append(items, fmt.Sprintf(`{"id":%q,"slug":"p%d","name":"P%d","active":true}`, shopID, i, i))
		}
		p.routes["/project"] = list(items...)
		require.NoError(t, cli.SaveConfig(cli.Config{NumberedProjects: map[string][]string{meID: {"p0"}}}))
	})
	var wg sync.WaitGroup
	for i := 1; i < 9; i++ {
		load := &Model{api: m.api, project: fmt.Sprintf("p%d", i)}
		wg.Go(func() { load.loadHeader()() })
	}
	wg.Wait()

	cfg, err := cli.LoadConfig()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"p0", "p1", "p2", "p3", "p4", "p5", "p6", "p7", "p8"}, cfg.NumberedProjects[meID])
}

func TestNumbers_AFailedHeaderLoadKeepsTheProjects(t *testing.T) {
	m, _ := startApp(t, "shop")
	require.NotEmpty(t, m.projects)

	numbers := slices.Clone(m.numbers)
	require.NotEmpty(t, numbers)

	send(m, headerMsg{project: "shop", account: "unknown account"})

	require.NotEmpty(t, m.projects)
	require.Equal(t, numbers, m.numbers)
}

func TestNumbers_AProjectThatIsGoneLosesItsNumber(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(p *fake) {
		require.NoError(t, cli.SaveConfig(cli.Config{NumberedProjects: map[string][]string{meID: {"old", "shop"}}}))
	})

	require.Equal(t, []string{"", "shop"}, m.numbers)
}
