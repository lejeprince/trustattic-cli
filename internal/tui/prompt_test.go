package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

func TestPrompt_ShortNames(t *testing.T) {
	for short, want := range map[string]string{
		"proj": " Projects[", "conn": " Connections(shop)[", "res": " Resources(shop)[", "sched": " Schedules(shop)[", "bk": " Backups(shop)[",
		"rs": " Restores(shop)[", "act": " Activity(shop)[", "acc": " Accounts[", "tok": " Tokens[",
	} {
		t.Run(short, func(t *testing.T) {
			m, _ := startApp(t, "shop")
			goTo(m, short)
			require.Contains(t, title(m), want)
		})
	}
}

func TestPrompt_TabCompletes(t *testing.T) {
	m, _ := startApp(t, "shop")
	typ(m, ":back")
	press(m, tea.KeyTab)
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), " Backups(shop)[")

	typ(m, ":backups ac")
	press(m, tea.KeyTab)
	require.Equal(t, "backups acme", m.input.Value())
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), " Backups(acme)[")

	goTo(m, "connections")
	typ(m, "/sta")
	press(m, tea.KeyTab)
	require.Equal(t, "status=", m.input.Value())
}

func TestPrompt_ScreenInAProject(t *testing.T) {
	m, _ := startApp(t, "shop")

	goTo(m, "backups acme")
	require.Contains(t, title(m), " Backups(acme)[")
	require.Equal(t, "acme", m.project)
	cfg, err := cli.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, "acme", cfg.CurrentProject)

	goTo(m, "restores nope")
	require.Contains(t, title(m), " Backups(acme)[")
	require.Equal(t, "acme", m.project)
	require.Contains(t, footer(m), `unknown project "nope"`)

	goTo(m, "accounts acme")
	require.Contains(t, title(m), " Backups(acme)[")
	require.Contains(t, footer(m), "accounts belong to no project")
}

func TestPrompt_ProjectsNotLoaded(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(p *fake) { p.failing["GET /project"] = 503 })
	goTo(m, "connections")

	goTo(m, "backups acme")

	require.Contains(t, title(m), " Connections(shop)[")
	require.Equal(t, "shop", m.project)
	require.Contains(t, footer(m), "the projects are not loaded yet, try again")
}

func TestPrompt_ASlugWithControlCharactersIsNotSuggested(t *testing.T) {
	m, _ := startApp(t, "shop")
	m.projects = append(m.projects, project{Slug: "ev\x1b[2Jil", Name: "Evil"})

	typ(m, ":")

	for _, s := range m.input.AvailableSuggestions() {
		require.NotContains(t, s, "\x1b")
	}
	require.Contains(t, m.input.AvailableSuggestions(), "backups acme")
}

func TestPrompt_NoCompletionInForms(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "connections")
	typ(m, "n")

	typ(m, "pr")
	press(m, tea.KeyTab)

	require.Equal(t, "pr", m.input.Value())
}

func TestPrompt_NoCompletionAfterThePromptClosed(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "connections")
	typ(m, ":back")
	press(m, tea.KeyEscape)

	typ(m, "n")
	typ(m, "back")
	press(m, tea.KeyTab)

	require.Equal(t, "back", m.input.Value())
}
