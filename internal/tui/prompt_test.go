package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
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

// promptBox is the prompt's lines on the screen.
func promptBox(m *Model) string {
	lines := frameLines(m)
	header := m.layout().header
	return strings.Join(lines[header:header+m.layout().prompt], "\n")
}

func TestPrompt_HintsNarrowAsYouType(t *testing.T) {
	m, _ := startApp(t, "shop")
	require.Contains(t, keysOf(m), "<:> Go to")
	typ(m, ":")
	for _, want := range []string{"home", "connections", "resources", "schedules", "backups", "restores", "quit"} {
		require.Contains(t, promptBox(m), want)
	}
	require.NotContains(t, promptBox(m), "runs", "a screen that needs a row")

	typ(m, "re")
	require.Contains(t, promptBox(m), "resources")
	require.Contains(t, promptBox(m), "restores")
	require.NotContains(t, promptBox(m), "connections")
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), " Resources(shop)[", "Enter opens the completed screen")

	typ(m, ":nope")
	require.Contains(t, promptBox(m), "connections")
	require.Contains(t, m.View().Content, lipgloss.NewStyle().Foreground(statusYellow).Render("connections"))
	send(m, tea.WindowSizeMsg{Width: 200, Height: 30})
	require.Contains(t, promptBox(m), "no such screen, there is:")
	press(m, tea.KeyEscape)
	require.Contains(t, title(m), " Resources(shop)[")
}

func TestPrompt_HintsAreTheProjectsAfterAScreen(t *testing.T) {
	m, _ := startApp(t, "shop")
	typ(m, ":backups ")
	require.Contains(t, promptBox(m), "acme")
	typ(m, "ac")
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), " Backups(acme)[")

	typ(m, ":backups zz")
	require.Contains(t, promptBox(m), "no such project, there is:")
}

func TestPrompt_HintsFitASmallWindow(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 40, Height: 16}, {Width: 24, Height: 10}} {
		m, _ := startApp(t, "shop")
		send(m, size)
		typ(m, ":")
		requireFits(t, m, size.Width, size.Height)
		if size.Width == 80 {
			require.Contains(t, promptBox(m), "quit", "every name is shown, on more lines")
		}
	}
}

func TestPrompt_BackspaceOnNothingClosesIt(t *testing.T) {
	m, _ := startApp(t, "shop")
	typ(m, ":a")
	press(m, tea.KeyBackspace)
	require.Equal(t, ':', m.promptKind)
	press(m, tea.KeyBackspace)
	require.Zero(t, m.promptKind)

	typ(m, ":")
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "Home")
	require.NotContains(t, footer(m), "unknown screen")
}

func TestPrompt_TheTableStaysWhileYouType(t *testing.T) {
	for _, width := range []int{80, 130, 160} {
		m, _ := startApp(t, "shop")
		send(m, tea.WindowSizeMsg{Width: width, Height: 30})
		typ(m, ":")
		table := func() int {
			return slices.IndexFunc(frameLines(m), func(l string) bool { return strings.Contains(l, "Home(shop)") })
		}
		at := table()
		require.Positive(t, at)
		for _, key := range []string{"r", "e", "s"} {
			typ(m, key)
			require.Equal(t, at, table(), "at %d columns after %q", width, m.input.Value())
		}
		requireFits(t, m, width, 30)
	}
	m, _ := startApp(t, "shop")
	typ(m, ":re")
	require.Regexp(t, `:resources +resources  restores`, promptBox(m), "beside the text when there is room")
}
