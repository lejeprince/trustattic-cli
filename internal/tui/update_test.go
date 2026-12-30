package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

func TestHeader_SaysThatANewVersionIsOut(t *testing.T) {
	m, _ := startApp(t, "shop")
	m.version = "1.2.0"
	send(m, tea.WindowSizeMsg{Width: 160, Height: 40})
	send(m, updateMsg(""))
	require.Regexp(t, `Version: 1\.2\.0\s`, frame(m))
	require.NotContains(t, frame(m), "available")

	send(m, updateMsg("1.10.0"))
	require.Contains(t, frame(m), "Version: 1.2.0 (1.10.0 available)", "it fits the header")
	for _, width := range []int{80, 120, 160} {
		send(m, tea.WindowSizeMsg{Width: width, Height: 40})
		require.Contains(t, footer(m), "trustattic 1.10.0 is available. Quit to see how to update", "not cut off at %d columns", width)
	}
}

func TestHeader_ANewVersionDoesNotReplaceAMessage(t *testing.T) {
	m, _ := startApp(t, "shop")
	m.message = "Done: created schedule"
	send(m, updateMsg("1.3.0"))
	require.Contains(t, footer(m), "Done: created schedule")
}
