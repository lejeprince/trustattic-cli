package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

// layout is how many lines each part of the screen gets; body is the lines inside the table's frame.
type layout struct{ header, prompt, tabs, body int }

// layout gives the header six lines, or one on a small terminal; the frame, the breadcrumbs and the message line are always there.
func (m *Model) layout() layout {
	l := layout{header: 6}
	// A link in full needs the lines of the header on a common terminal.
	long := m.form != nil && m.form.about.Link != "" && m.height < 30
	if m.compact || long || m.width < 80 || m.height < 20 {
		l.header = 1
	}
	if m.promptKind != 0 {
		l.prompt = 3
	}
	if m.tabs() != nil && m.height >= 12 {
		l.tabs = 1
	}
	l.body = max(1, m.height-l.header-l.prompt-l.tabs-4)
	return l
}

// fit cuts s to w columns and pads it with spaces to exactly w.
func fit(s string, w int) string {
	s = ansi.Truncate(s, w, "…")
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}

// at is the i-th of lines, or an empty line past the end.
func at(lines []string, i int) string {
	if i < len(lines) {
		return lines[i]
	}
	return ""
}

// boxed draws lines in a frame of width by height lines, with the title in the middle of the top line.
func boxed(title string, lines []string, width, height int) []string {
	inner := max(0, width-2)
	title = ansi.Truncate(title, max(0, inner-2), "…")
	left := (inner - ansi.StringWidth(title)) / 2
	out := []string{"┌" + strings.Repeat("─", left) + title + strings.Repeat("─", inner-left-ansi.StringWidth(title)) + "┐"}
	for i := range max(0, height-2) {
		if line, ok := strings.CutPrefix(at(lines, i), bare); ok {
			out = append(out, strings.TrimRight(line, " "))
			continue
		}
		out = append(out, "│"+fit(at(lines, i), inner)+"│")
	}
	return append(out, "└"+strings.Repeat("─", inner)+"┘")
}

// over draws box in the middle of table; a box taller than the table keeps its top line and its last lines, where the input is.
func over(table, box []string, width int) []string {
	if len(box) > len(table) {
		box = slices.Concat(box[:1], box[len(box)-len(table)+1:])
	}
	out := slices.Clone(table)
	top := (len(table) - len(box)) / 2
	for i, line := range box {
		left := max(0, (width-ansi.StringWidth(line))/2)
		out[top+i] = ansi.Cut(out[top+i], 0, left) + ansi.ResetStyle + line + ansi.Cut(out[top+i], left+ansi.StringWidth(line), width)
	}
	return out
}

// dialog is the open question in a frame, or nil when none is open.
func (m *Model) dialog() []string {
	var text string
	switch {
	case m.pending != nil:
		text = m.pendingText()
	default:
		return nil
	}
	width := max(1, m.width-4)
	lines := strings.Split(ansi.Wrap(text, max(1, width-2), ""), "\n")
	return boxed("", lines, width, len(lines)+2)
}

// textDialog is the dialog that takes the lines under the text on show; none over a table.
func (m *Model) textDialog() []string {
	if m.mode != modeText && !m.screen.panel {
		return nil
	}
	return m.dialog()
}

// tableTitle is `Kind(project/row)[count]</filter>`, or the title of the text on show.
func (m *Model) tableTitle() string {
	s := &m.screen
	if m.form != nil {
		return m.formTitle()
	}
	if m.mode == modeText {
		return " " + bold.Render(clean(m.textTitle)) + " "
	}
	if s.panel {
		return m.pageTitle()
	}
	var scope []string
	if !s.view.Global && m.project != "" {
		scope = append(scope, clean(m.project))
	}
	if s.from != "" {
		scope = append(scope, clean(s.from))
	}
	title := s.view.Title
	if len(scope) > 0 {
		title += "(" + strings.Join(scope, "/") + ")"
	}
	if s.loaded {
		count := strconv.Itoa(len(m.visible()))
		if s.total > len(s.rows) {
			count += "/" + strconv.Itoa(s.total)
		}
		title += "[" + count + "]"
	}
	filters := pairs(s.filters, s.named)
	if s.from == "" {
		filters = slices.Concat(pairs(s.scope, nil), filters)
	}
	if s.text != "" {
		filters = append(filters, s.text)
	}
	if len(filters) > 0 {
		title += "</" + clean(strings.Join(filters, ",")) + ">"
	}
	if picked := len(m.selectedRows()); picked > 0 {
		title += " " + strconv.Itoa(picked) + " selected"
	}
	return " " + bold.Render(title) + " "
}

// crumbs are the screens Esc goes back through, and the one on show in reverse video.
func (m *Model) crumbs() string {
	var parts []string
	for _, e := range m.back {
		parts = append(parts, m.crumbsOf(e.screen)...)
	}
	parts = append(parts, m.crumbsOf(m.screen)...)
	// The screen on show stays in sight: a long way back is cut at its start.
	for len(parts) > 1 && ansi.StringWidth(strings.Join(parts, " "))+3 > m.width {
		parts = parts[1:]
		parts[0] = "…"
		if len(parts) > 1 {
			continue
		}
		parts = m.crumbsOf(m.screen)
		break
	}
	parts[len(parts)-1] = reverse.Render(parts[len(parts)-1])
	return " " + strings.Join(parts, " ")
}

// noteLines is the line over the table, wrapped, and an empty line under it.
func (m *Model) noteLines() []string {
	if m.screen.note == "" || m.width < 10 {
		return nil
	}
	lines := strings.Split(ansi.Wrap(m.screen.note, m.width-4, ""), "\n")
	for i := range lines {
		lines[i] = " " + lines[i]
	}
	return append(lines, "")
}

// messageLine is the message of the last key, else what is wrong with the data on show.
func (m *Model) messageLine() string {
	s := &m.screen
	switch {
	case m.message != "":
		return " " + clean(m.message)
	case m.next != nil && m.mode == modeList && m.pending == nil && m.form == nil && m.promptKind == 0:
		// The key is not shown while text, a question, a form or the prompt has the keys.
		// The message is cut before the key is.
		key := "   <v> " + clean(m.next.label)
		return " " + ansi.Truncate(clean(m.next.message), max(0, m.width-1-ansi.StringWidth(key)), "…") + key
	case s.loaded && s.err != nil:
		return " showing data from " + time.Since(s.loadedAt).Round(time.Second).String() + " ago, refresh failed: " + clean(s.err.Error())
	case len(s.rows) >= maxRows && s.total > maxRows:
		return " showing the first " + strconv.Itoa(maxRows) + " rows"
	}
	return ""
}

// canAdd tells whether n adds an item on this screen now.
func (m *Model) canAdd() bool { return !cli.ReadOnly() && m.mayAdd() }

// mayAdd tells whether n adds an item on this screen and the person has the permission.
func (m *Model) mayAdd() bool {
	v := m.screen.view
	if v.Form != nil {
		return m.permitted(v.Form.Create)
	}
	return slices.ContainsFunc(v.Actions, func(ra RowAction) bool {
		return ra.Key == "n" && ra.Create && m.offered(ra)
	})
}

// bodyLines are the lines inside the table's frame.
func (m *Model) bodyLines(l layout) []string {
	s := &m.screen
	if m.form != nil {
		return m.formLines()
	}
	if m.mode == modeText {
		lines := strings.Split(m.viewport.View(), "\n")
		for _, line := range m.textDialog() {
			lines = append(lines, " "+line)
		}
		return lines
	}
	if s.panel {
		return m.pageBody()
	}
	rows := m.visible()
	inner := max(1, m.width-2)
	switch {
	case !s.loaded && s.err != nil:
		return strings.Split(ansi.Wrap(" Failed: "+clean(s.err.Error())+"\n Retrying every "+m.interval().String()+".", inner, ""), "\n")
	case !s.loaded:
		return []string{" Loading…"}
	case len(rows) == 0 && s.text == "" && len(s.filters) == 0 && m.canAdd() && (s.view.Form == nil || !s.view.Form.Seeded):
		return []string{fmt.Sprintf(" No %s here yet. Press n to add one.", strings.ToLower(clean(s.view.Title)))}
	case len(rows) == 0:
		return []string{" No rows."}
	}
	note := m.noteLines()
	return slices.Concat(note, m.tableLines(rows, l.body-len(note), inner))
}

// frame is the whole screen: header, prompt, framed table, breadcrumbs and message, height lines of at most width.
func (m *Model) frame() string {
	if m.width == 0 || m.height == 0 {
		return ""
	}
	l := m.layout()
	lines := m.headerLines(l.header)
	if l.prompt > 0 {
		lines = append(lines, boxed("", []string{m.input.View()}, m.width, l.prompt)...)
	}
	if l.tabs > 0 {
		lines = append(lines, m.tabLine())
	}
	table := boxed(m.tableTitle(), m.bodyLines(l), m.width, l.body+2)
	if box := m.dialog(); box != nil && m.mode != modeText && !m.screen.panel {
		table = over(table, box, m.width)
	}
	lines = append(slices.Concat(lines, table), m.crumbs(), m.messageLine())
	lines = lines[:min(len(lines), m.height)]
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, m.width, "…")
	}
	return strings.Join(lines, "\n")
}

// crumbsOf is the crumbs of one screen: its view, and the item when its page is on show.
func (m *Model) crumbsOf(s screen) []string {
	crumbs := []string{"<" + clean(s.view.Name) + ">"}
	if rows := m.visibleIn(&s); s.panel && s.cursor < len(rows) {
		item := cmp.Or(rowName(rows[s.cursor]), shortID(text(rows[s.cursor]["id"])))
		if s.one != nil {
			return []string{"<" + clean(s.view.Name) + " " + item + ">"}
		}
		crumbs = append(crumbs, "<"+item+">")
	}
	return crumbs
}
