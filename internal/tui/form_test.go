package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/stretchr/testify/require"
)

// fill replaces the text of the question; a paste is one message, so it is faster than typing.
func fill(m *Model, s string) {
	send(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}, tea.PasteMsg{Content: s})
}

// answer fills in the question and goes on.
func answer(m *Model, s string) {
	fill(m, s)
	enter(m)
}

func enter(m *Model) { press(m, tea.KeyEnter) }

// skip accepts the questions as they are.
func skip(m *Model, questions int) {
	for range questions {
		enter(m)
	}
}

// point moves the cursor of the list to the value.
func point(t *testing.T, m *Model, value string) {
	t.Helper()
	require.NotNil(t, m.form, frame(m))
	list, ok := m.form.page.GetFocusedField().(interface{ Hovered() (string, bool) })
	require.True(t, ok, "the question has no list:\n%s", frame(m))
	for range 40 {
		if at, _ := list.Hovered(); at == value {
			return
		}
		press(m, tea.KeyDown)
	}
	t.Fatalf("no choice %q in\n%s", value, frame(m))
}

// choose picks the value of a list and goes on.
func choose(t *testing.T, m *Model, value string) {
	t.Helper()
	point(t, m, value)
	enter(m)
}

// pick picks the values of a list of several and goes on.
func pick(t *testing.T, m *Model, values ...string) {
	t.Helper()
	for _, v := range values {
		for range 40 {
			press(m, tea.KeyUp)
		}
		point(t, m, v)
		press(m, tea.KeySpace)
	}
	enter(m)
}

func TestForm_EveryMenuNamesTheKeysOfTheQuestion(t *testing.T) {
	m, _ := schedulesScreen(t, nil)
	typ(m, "n")
	require.Contains(t, keysOf(m), "<enter> Next")
	require.Contains(t, keysOf(m), "<esc> Cancel")
	answer(m, "nightly")
	require.Contains(t, keysOf(m), "<enter> Choose")
	enter(m)
	require.Contains(t, keysOf(m), "<space> Pick")
	require.Contains(t, keysOf(m), "<esc> Back")
	require.IsType(t, &huh.MultiSelect[string]{}, m.form.page.GetFocusedField())
}

func TestForm_EscInASearchedListEndsTheSearchOnly(t *testing.T) {
	m, _ := schedulesScreen(t, nil)
	typ(m, "n")
	answer(m, "nightly")
	enter(m)
	typ(m, "/")
	send(m, tea.PasteMsg{Content: "disk"})

	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Filters", "the page is still there")
	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Name")
	require.Contains(t, frame(m), "nightly", "the answer is still there")
	press(m, tea.KeyEscape)
	require.Nil(t, m.form)
}

func TestForm_ALoadThatFailsSaysSo(t *testing.T) {
	m, _ := schedulesScreen(t, func(f *fake) { f.failing["GET /external-types"] = 500 })
	typ(m, "n")
	require.Nil(t, m.form)
	require.Contains(t, footer(m), "read the types")
}

func TestForm_ALateLoadDoesNotOpenAClosedForm(t *testing.T) {
	m, _ := schedulesScreen(t, nil)
	_, load := m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	require.Contains(t, frame(m), "Loading")
	press(m, tea.KeyEscape)
	settle(m, load)
	require.Nil(t, m.form)
}

func TestForm_ALongListShowsWhatIsPickedFirst(t *testing.T) {
	m, _ := startApp(t, "shop")
	var choices []Choice
	for _, v := range strings.Split("abcdefghijklmnopqrst", "") {
		choices = append(choices, Choice{"item " + v, v})
	}
	settle(m, m.startForm(&formState{title: "Pick", filter: true}, func(context.Context) ([]Step, error) {
		return []Step{{Title: "Pick", Fields: []Field{{Key: "x", Prompt: "Items", Many: true, Choices: choices, Initial: []string{"s"}}}}}, nil
	}))
	require.Contains(t, frame(m), "> [•] item s")
	require.Equal(t, []string{"s"}, m.form.answers()["x"])
}
