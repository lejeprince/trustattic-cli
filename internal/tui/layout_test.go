package tui

import (
	"context"
	"fmt"
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

// startSized is startApp on a screen of the given size.
func startSized(t *testing.T, project string, w, h int) (*Model, *fake) {
	t.Helper()
	m, platform := startApp(t, project)
	send(m, tea.WindowSizeMsg{Width: w, Height: h})
	return m, platform
}

func ctrlE(m *Model) { send(m, tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl}) }

func TestScreen_LooksLikeK9s(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "connections")

	h := header(m)
	for _, want := range []string{"Project: shop", "Account: jane@example.com", "Access:", "API:     ok", "Version: test", "<1> acme", "<2> shop", "<enter>", "Resources", "<c>", "Check"} {
		require.Contains(t, h, want)
	}
	require.Len(t, strings.Split(h, "\n"), 6, "the header")
	require.Contains(t, title(m), " Connections(shop)[1] ")
	require.Contains(t, footer(m), "<connections>")

	typ(m, "R")
	require.Contains(t, title(m), " Resources(shop/prod-aws)[1] ")
	require.Contains(t, footer(m), "<home> <connections> <resources>")
}

func TestScreen_ReadOnlyIsNextToTheProject(t *testing.T) {
	t.Setenv("TRUSTATTIC_READONLY", "1")
	m, _ := startApp(t, "shop")

	require.Contains(t, strings.Split(header(m), "\n")[0], "Project: shop READ-ONLY")
}

func TestTitle(t *testing.T) {
	f := newFakeView(250, rowNames)
	m := start(t, 120, 30, f.View)
	require.Contains(t, title(m), "Things(shop)[100/250]")

	m = start(t, 120, 30, newFakeView(3, rowNames).View)
	typ(m, "/ord")
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "Things(shop)[0]</ord>")

	typ(m, "/status=FAILED")
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "</status=FAILED,ord>")

	global := newFakeView(2, rowNames)
	global.Global = true
	m = start(t, 120, 30, global.View)
	require.Contains(t, title(m), " Things[2] ")
}

func TestRows_ColourFollowsTheState(t *testing.T) {
	statuses := []string{"AVAILABLE", "FAILED", "STATUS_DEGRADED", "MISSING", "QUEUED", "IN_PROGRESS", "STATUS_PENDING", "DISABLED", "INACTIVE", "COMPLETED", "WEIRD_NEW"}
	f := newFakeView(len(statuses), func(i int) string { return statuses[i] })
	f.Columns = []Column{{Title: "NAME", Key: "name"}, {Title: "STATUS", Key: "name", Status: true}}
	m := start(t, 120, 30, f.View)
	press(m, tea.KeyDown)
	press(m, tea.KeyDown)
	press(m, tea.KeyDown)
	press(m, tea.KeyDown)
	press(m, tea.KeyDown)
	press(m, tea.KeyDown)
	press(m, tea.KeyDown)
	press(m, tea.KeyDown)
	press(m, tea.KeyDown)
	press(m, tea.KeyDown)
	// The cursor is on the last row, so every other row shows its own colour.
	fg := func(c color.Color) string {
		prefix, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(c).Render("x"), "x")
		return prefix
	}

	raw := strings.Split(m.View().Content, "\n")
	want := map[string]string{
		"FAILED": fg(statusRed), "STATUS_DEGRADED": fg(statusRed), "MISSING": fg(statusRed),
		"QUEUED": fg(statusYellow), "IN_PROGRESS": fg(statusYellow), "STATUS_PENDING": fg(statusYellow),
		"DISABLED": fg(statusGrey), "INACTIVE": fg(statusGrey),
		"AVAILABLE": "", "COMPLETED": "",
	}
	for status, prefix := range want {
		i := slices.IndexFunc(raw, func(l string) bool {
			return strings.Contains(ansi.Strip(l), status+" ") && strings.HasPrefix(ansi.Strip(l), "│ ")
		})
		require.GreaterOrEqual(t, i, 0, status)
		word := strings.TrimPrefix(status, "STATUS_")
		require.Contains(t, ansi.Strip(raw[i]), word, "the word is printed")
		if prefix == "" {
			require.NotContains(t, raw[i], "\x1b[3", status+" has no colour")
			continue
		}
		require.Contains(t, raw[i], prefix, status)
		// The whole row has the colour, not only the status word.
		require.Less(t, strings.Index(raw[i], prefix), strings.Index(raw[i], status[:3]), status)
	}
}

func TestRows_SelectedIsABar(t *testing.T) {
	m := start(t, 100, 30, newFakeView(3, rowNames).View)
	press(m, tea.KeyDown)

	raw := strings.Split(m.View().Content, "\n")
	i := slices.IndexFunc(raw, func(l string) bool { return strings.HasPrefix(ansi.Strip(l), "│>") })
	require.GreaterOrEqual(t, i, 0)
	require.Contains(t, ansi.Strip(raw[i]), "thing-001")
	require.Contains(t, raw[i], "\x1b[7m", "reverse video")
	require.Equal(t, ansi.StringWidth(raw[i-1]), ansi.StringWidth(raw[i]), "as wide as the frame")
	require.Equal(t, 1, strings.Count(frame(m), "│>"))
}

func TestTimes_AreLocal(t *testing.T) {
	f := newFakeView(1, rowNames)
	f.Columns = []Column{{Title: "NAME", Key: "name"}, {Title: "CREATED", Key: "created_at"}}
	f.Fetch = func(ctx context.Context, q Query) (Page, error) {
		return Page{Total: 1, Rows: []Row{{"id": "1", "name": "thing", "created_at": "2026-12-27T01:00:00.123Z"}}}, nil
	}
	m := start(t, 120, 30, f.View)

	require.Contains(t, frame(m), "2026-12-27 03:00 ")
	require.NotContains(t, frame(m), "03:00:00")

	typ(m, "d")
	require.Contains(t, frame(m), "Created at  2026-12-27 03:00:00 TST")
	press(m, tea.KeyEscape)

	typ(m, "y")
	require.Contains(t, frame(m), "2026-12-27T01:00:00.123Z")
}

func TestFrames_FitEverySize(t *testing.T) {
	long := strings.Repeat("very-long-project-name-", 4)
	for _, size := range [][2]int{{80, 24}, {120, 40}, {160, 50}, {79, 24}, {80, 19}, {20, 6}} {
		w, h := size[0], size[1]
		for name, setup := range map[string]func(m *Model){
			"table":   func(m *Model) {},
			"prompt":  func(m *Model) { typ(m, ":") },
			"filter":  func(m *Model) { typ(m, "/status=") },
			"numbers": func(m *Model) { m.numbers = []string{long, long, long, long, long, long, long, long, long} },
			"details": func(m *Model) { typ(m, "d") },
			"help":    func(m *Model) { typ(m, "?") },
			"ask":     func(m *Model) { goTo(m, "schedules"); typ(m, "r") },
			"form":    func(m *Model) { goTo(m, "connections"); typ(m, "n") },
			"compact": func(m *Model) { ctrlE(m) },
		} {
			t.Run(fmt.Sprintf("%dx%d %s", w, h, name), func(t *testing.T) {
				m, _ := startSized(t, "shop", w, h)
				setup(m)
				requireFits(t, m, w, h)
			})
		}
	}
}

func TestCursor_StaysOnScreen(t *testing.T) {
	m := start(t, 80, 24, newFakeView(200, rowNames).View)
	for range 30 {
		press(m, tea.KeyDown)
	}
	require.Contains(t, frame(m), "thing-030")
	require.Contains(t, frame(m), "│>")

	typ(m, ":")
	require.Contains(t, frame(m), "thing-030", "the prompt takes lines from the table, not the cursor")
	press(m, tea.KeyEscape)

	ctrlE(m)
	require.Contains(t, frame(m), "thing-030")
	for range 40 {
		press(m, tea.KeyDown)
	}
	require.Contains(t, frame(m), "thing-070")
	press(m, tea.KeyPgUp)
	require.Contains(t, frame(m), "│>")
}

func TestDialog_InputStaysVisible(t *testing.T) {
	m, _ := startApp(t, "shop")
	send(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	goTo(m, "connections")
	newConnection(t, m, "aws", "prod")
	choose(t, m, keyless)
	require.Contains(t, frame(m), "Role ARN")
	require.Contains(t, frame(m), "> ", "the input is on screen")
	lines := frameLines(m)
	box := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "Role ARN") })
	require.Greater(t, box, 0)
	requireFits(t, m, 80, 24)
}

func TestMessage_RefreshFailed(t *testing.T) {
	f := newFakeView(3, rowNames)
	m := start(t, 120, 30, f.View)
	f.failing.Store(true)
	m.screen.lastAttempt = m.screen.lastAttempt.Add(-time.Minute)
	send(m, tickMsg{})

	last := frameLines(m)[len(frameLines(m))-1]
	require.Contains(t, last, "refresh failed")
	require.Contains(t, last, "ago")
	require.Contains(t, frame(m), "thing-000", "the old rows stay")
	require.Contains(t, header(m), "API:     failing")
}

func TestMenu_LeavesOutWhatDoesNotFitTheRow(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "schedules")
	require.Contains(t, header(m), "Pause")
	require.NotContains(t, header(m), "Resume")

	m.screen.rows[0]["status"] = "DISABLED"
	require.Contains(t, header(m), "Resume")
	require.NotContains(t, header(m), "Pause")

	m.granted = nil
	require.NotContains(t, header(m), "Resume")
	require.NotContains(t, header(m), "Pause")
}

func TestControlCharactersAreRemovedFromNumbersAndTitle(t *testing.T) {
	m, _ := startApp(t, "shop")
	m.numbers = []string{"sh\x1b[2Jop", "ac\x07me"}
	m.project = "sh\x1b[2Jop"
	m.screen.from = "na\x1b[2Jme"

	require.NotContains(t, m.View().Content, "\x1b[2J")
	require.NotContains(t, m.View().Content, "\x07")
}

func TestHeader_ShowsTheNameOfTheProduct(t *testing.T) {
	m, _ := startApp(t, "shop")
	require.Contains(t, header(m), logo[0])
	requireFits(t, m, 160, 30)

	for _, size := range []tea.WindowSizeMsg{{Width: 90, Height: 24}, {Width: 78, Height: 18}} {
		send(m, size)
		require.NotContains(t, header(m), logo[0])
		require.Contains(t, header(m), "TRUSTATTIC", "at %d columns", size.Width)
		require.Contains(t, header(m), "Project: shop")
		requireFits(t, m, size.Width, size.Height)
	}
	send(m, tea.WindowSizeMsg{Width: 40, Height: 18})
	require.NotContains(t, header(m), "TRUSTATTIC", "the project comes first where there is room for one")
}
