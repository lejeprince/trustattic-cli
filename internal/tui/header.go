package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

const (
	// infoWidth is the width of the left column of the header.
	infoWidth = 34
	// headerRows is the lines of the full header, and the keys and numbers of a column.
	headerRows = 6
)

// menuKey is one key of the menu: the key as typed and what it does.
type menuKey struct{ key, label string }

// menu is the keys that work on the row and the screen on show; an action the person may not use or that does not fit the row is left out.
func (m *Model) menu() []menuKey {
	s := &m.screen
	if m.pending != nil || m.form != nil {
		return []menuKey{{"esc", "Cancel"}}
	}
	if m.mode == modeText {
		keys := []menuKey{{"esc", "Back"}, {"up/down", "Scroll"}}
		if m.copy != "" {
			keys = append(keys, menuKey{"c", "Copy"})
		}
		return keys
	}

	rows := m.visible()
	keys := []menuKey{{"enter", cmp.Or(s.view.OpenLabel, "Details")}}
	if s.panel {
		keys = []menuKey{{"esc", "Back"}, {"tab", "Next"}}
		if s.focus > 0 {
			keys = append(keys, menuKey{"enter", "Follow"})
		}
	}
	for _, ra := range s.view.Actions {
		if row, hasRow := m.rowFor(ra); hasRow && (!ra.Changes || !cli.ReadOnly()) && m.offered(ra) && ra.why(row) == "" {
			keys = append(keys, menuKey{ra.Key, strings.ToUpper(ra.Label[:1]) + ra.Label[1:]})
		}
	}
	if m.connectionOf() != "" {
		keys = append(keys, menuKey{"o", "Connection"})
	}
	if form := s.view.Form; form != nil && !cli.ReadOnly() && m.permitted(form.Create) {
		keys = append(keys, menuKey{"n", "New"})
	}
	if !cli.ReadOnly() && s.cursor < len(rows) {
		form, edit := s.view.Form, s.view.Edit
		if (form != nil && form.Update.ID != "" && m.permitted(form.Update)) || (edit != nil && m.permitted(edit.Action)) {
			keys = append(keys, menuKey{"e", "Edit"})
		}
	}
	if s.view.Use && s.cursor < len(rows) {
		keys = append(keys, menuKey{"u", "Use"})
	}
	if s.panel {
		return append(keys, menuKey{"y", "YAML"}, menuKey{"?", "Help"})
	}
	if slices.ContainsFunc(s.view.Actions, func(ra RowAction) bool { return !ra.Create }) {
		keys = append(keys, menuKey{"space", "Select"})
	}
	if s.view.OpenLabel != "" {
		keys = append(keys, menuKey{"d", "Details"})
	}
	return append(keys, menuKey{"y", "YAML"}, menuKey{"/", "Filter"}, menuKey{":", "Go to"}, menuKey{"s", "Sort"}, menuKey{"?", "Help"})
}

// headerLines is the header, n lines: the info on the left, the project numbers in the middle and the keys on the right.
func (m *Model) headerLines(n int) []string {
	api := bold.Render("...")
	if m.screen.err != nil {
		api = lipgloss.NewStyle().Foreground(statusRed).Render("failing")
	} else if m.screen.loaded {
		api = lipgloss.NewStyle().Foreground(statusGreen).Render("ok")
	}
	project := "Project: " + cmp.Or(clean(m.project), "none")
	if cli.ReadOnly() {
		project += " " + lipgloss.NewStyle().Foreground(statusRed).Bold(true).Render("READ-ONLY")
	}
	if n == 1 {
		return []string{" " + project + "  Account: " + clean(m.account) + "  API: " + api}
	}
	info := []string{
		project,
		"Account: " + clean(m.account),
		"Access:  " + cmp.Or(clean(m.permissions), "-"),
		"API:     " + api,
		"Version: " + clean(cmp.Or(m.version, "dev")),
	}

	// The numbers come in columns of six, then the keys; the keys that do not fit are dropped by whole columns.
	var numbers []string
	for i, slug := range m.numbers {
		if slug != "" {
			entry := fmt.Sprintf("<%d> %s", i+1, clean(slug))
			if slug == m.project {
				entry = bold.Render(entry)
			}
			numbers = append(numbers, entry)
		}
	}
	lines := make([]string, headerRows)
	for i := range lines {
		lines[i] = " " + fit(at(info, i), infoWidth) + "  "
	}
	for col := 0; col*headerRows < len(numbers); col++ {
		part := numbers[col*headerRows : min((col+1)*headerRows, len(numbers))]
		width := 0
		for _, entry := range part {
			width = max(width, ansi.StringWidth(entry))
		}
		for i := range lines {
			lines[i] += fit(at(part, i), min(width, 20)) + "  "
		}
	}
	keys := m.menu()
	for col := 0; col*headerRows < len(keys); col++ {
		part := keys[col*headerRows : min((col+1)*headerRows, len(keys))]
		cells := make([]string, len(part))
		shown := make([]string, len(part))
		keyWidth, width := 0, 0
		for i, k := range part {
			shown[i] = "<" + strings.ReplaceAll(k.key, "+", "-") + ">"
			keyWidth = max(keyWidth, len(shown[i]))
		}
		for i, k := range part {
			cells[i] = fit(shown[i], keyWidth) + " " + k.label
			width = max(width, ansi.StringWidth(cells[i]))
		}
		if ansi.StringWidth(lines[0])+width > m.width {
			break
		}
		for i := range lines {
			lines[i] += fit(at(cells, i), width) + "  "
		}
	}
	return lines
}
