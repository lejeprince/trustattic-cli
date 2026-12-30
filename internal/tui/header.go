package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

const (
	// infoWidth is the width of the left column of the header.
	infoWidth = 34
	// headerRows is the lines of the full header, and the keys and numbers of a column.
	headerRows = 6
)

// brand is the name of the product where the logo does not fit.
const brand = "TRUSTATTIC"

// logo is the name at the right of the header.
var logo = []string{
	"╔╦╗╦═╗╦ ╦╔═╗╔╦╗╔═╗╔╦╗╔╦╗╦╔═╗",
	" ║ ╠╦╝║ ║╚═╗ ║ ╠═╣ ║  ║ ║║  ",
	" ╩ ╩╚═╚═╝╚═╝ ╩ ╩ ╩ ╩  ╩ ╩╚═╝",
}

// menuKey is one key of the menu: the key as typed and what it does.
type menuKey struct{ key, label string }

// menu is the keys that work on the row and the screen on show; an action the person may not use or that does not fit the row is left out.
// off is the keys read-only mode turns off, shown so that nobody looks for them.
func (m *Model) menu() (keys, off []menuKey) {
	s := &m.screen
	if m.form != nil {
		return m.form.keys(), nil
	}
	if m.pending != nil {
		return []menuKey{{"esc", "Cancel"}}, nil
	}
	if m.mode == modeText {
		keys = []menuKey{{"esc", "Back"}, {"up/down", "Scroll"}}
		if m.copy != "" {
			keys = append(keys, menuKey{"c", "Copy"})
		}
		return keys, nil
	}

	// change adds a key that changes something.
	change := func(key, label string) {
		if cli.ReadOnly() {
			off = append(off, menuKey{key, label + " (read-only)"})
			return
		}
		keys = append(keys, menuKey{key, label})
	}
	rows := m.visible()
	keys = []menuKey{{"enter", cmp.Or(s.view.OpenLabel, "Details")}, {"esc", "Back"}, {":", "Go to"}}
	if s.panel {
		keys = []menuKey{{"esc", "Back"}, {":", "Go to"}, {"up/down", "Links"}}
		if s.focus > 0 {
			keys = append(keys, menuKey{"enter", "Follow"})
		}
		if m.pageLink() != "" {
			keys = append(keys, menuKey{"ctrl+o", "Open the link"}, menuKey{"ctrl+y", "Copy the link"})
		}
	}
	if s.view.Name == "home" || (s.view.Form != nil && m.mayAdd()) {
		change("n", map[bool]string{true: "New schedule", false: "New"}[s.view.Name == "resources"])
	}
	if s.cursor < len(rows) {
		for _, link := range s.view.Links {
			keys = append(keys, menuKey{link.Key, link.Label})
		}
	}
	for _, ra := range s.view.Actions {
		if row, hasRow := m.rowFor(ra); hasRow && m.offered(ra) && ra.why(row) == "" {
			label := strings.ToUpper(ra.Label[:1]) + ra.Label[1:]
			if ra.Changes {
				change(ra.Key, label)
			} else {
				keys = append(keys, menuKey{ra.Key, label})
			}
		}
	}
	if m.connectionOf() != "" {
		keys = append(keys, menuKey{"o", "Connection"})
	}
	if s.cursor < len(rows) {
		if form := s.view.Form; form != nil && form.Update.ID != "" && m.permitted(form.Update) {
			change("e", "Edit")
		}
		if edit := s.view.Edit; edit != nil && m.permitted(edit.Action) {
			change("E", "Edit YAML")
		}
	}
	if s.view.Use && s.cursor < len(rows) {
		keys = append(keys, menuKey{"u", "Use"})
	}
	if s.panel {
		return append(keys, menuKey{"y", "YAML"}, menuKey{"?", "Help"}), off
	}
	if len(s.view.Picks) > 0 {
		keys = append(keys, menuKey{"f", "Filter"})
	}
	if slices.ContainsFunc(s.view.Actions, func(ra RowAction) bool { return !ra.Create }) {
		keys = append(keys, menuKey{"space", "Select"})
	}
	if s.view.OpenLabel != "" {
		keys = append(keys, menuKey{"d", "Details"})
	}
	return append(keys, menuKey{"y", "YAML"}, menuKey{"/", "Search"}, menuKey{"s", "Sort"}, menuKey{"?", "Help"}), off
}

// headerLines is the header, n lines: the info on the left, the project numbers in the middle and the keys on the right.
func (m *Model) headerLines(n int) []string {
	api := bold.Render("...")
	if m.screen.err != nil {
		api = lipgloss.NewStyle().Foreground(statusRed).Render("failing")
	} else if m.screen.loaded {
		api = lipgloss.NewStyle().Foreground(statusGreen).Render("ok")
	}
	version := clean(cmp.Or(m.version, "dev"))
	if m.newer != "" {
		version += lipgloss.NewStyle().Foreground(statusGreen).Render(" (" + clean(m.newer) + " available)")
	}
	project := "Project: " + cmp.Or(clean(m.project), "none")
	if cli.ReadOnly() {
		project += " " + lipgloss.NewStyle().Foreground(statusRed).Bold(true).Render("READ-ONLY")
	}
	if n == 1 {
		line := " " + project + "  Account: " + clean(m.account) + "  API: " + api
		if name := " " + brandStyle.Render(brand) + " "; ansi.StringWidth(name+line) <= m.width {
			line = name + line
		}
		return []string{line}
	}
	info := []string{
		project,
		"Account: " + clean(m.account),
		"Access:  " + accessWord(m.permissions, m.granted),
		"API:     " + api,
		"Version: " + version,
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
	on, off := m.menu()
	keys := slices.Concat(on, off)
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
			if col*headerRows+i >= len(on) {
				cells[i] = faint.Render(cells[i])
			}
			width = max(width, ansi.StringWidth(cells[i]))
		}
		if ansi.StringWidth(lines[0])+width > m.width {
			break
		}
		for i := range lines {
			lines[i] += fit(at(cells, i), width) + "  "
		}
	}

	free := m.width - ansi.StringWidth(lines[0]) - ansi.StringWidth(logo[0]) - 1
	if free < 0 {
		// The last line of the info is empty.
		last := headerRows - 1
		lines[last] = " " + fit(brandStyle.Render(brand), infoWidth) + ansi.Cut(lines[last], infoWidth+1, m.width+infoWidth)
		return lines
	}
	for i, part := range logo {
		lines[i] += strings.Repeat(" ", free) + brandStyle.Render(part)
	}
	return lines
}

// accessWord is what the person may do in the project, short enough for the header.
func accessWord(permissions string, granted []string) string {
	switch {
	case slices.Contains(granted, action.ProjectManage) && slices.Contains(granted, action.ConnectionManage) && slices.Contains(granted, action.ScheduleManage):
		return "full"
	case len(granted) == 1 && granted[0] == action.ProjectView:
		return "read only"
	}
	return cmp.Or(clean(permissions), "-")
}
