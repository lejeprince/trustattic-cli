package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// relatedMsg is the end of the read of the rows a page shows besides its item.
type relatedMsg struct {
	project, key string
	page         Page
	keyless      client.ConnectionKeylessSetup
	err          error
}

// hasPage tells whether the rows of the screen have a details page.
func (m *Model) hasPage() bool { return slices.Contains(pageViews, m.screen.view.Name) }

// pageRow is the row the details page shows: the one under the cursor.
func (m *Model) pageRow() (Row, bool) {
	rows := m.visible()
	if m.screen.cursor >= len(rows) {
		return nil, false
	}
	return rows[m.screen.cursor], true
}

// openPage shows the details page of the row under the cursor, over the table.
func (m *Model) openPage() tea.Cmd {
	s := &m.screen
	s.panel, s.focus, s.related = true, 0, nil
	m.viewport.GotoTop()
	return tea.Batch(m.readLists(), m.readRelated())
}

// openItem opens the details page of one item, the way Enter opens a table: Esc comes back.
func (m *Model) openItem(ref itemRef) tea.Cmd {
	m.next = nil
	m.back = append(m.back, entry{m.screen, m.project})
	next := screen{view: m.views[slices.IndexFunc(m.views, func(v View) bool { return v.Name == ref.view })], sortCol: -1, panel: true, one: &ref}
	m.gen++
	m.viewport.GotoTop()
	if ref.row != nil {
		next.rows, next.total, next.loaded, next.loadedAt = []Row{ref.row}, 1, true, time.Now()
		m.screen = next
		return tea.Batch(m.readLists(), m.readRelated())
	}
	m.screen = next
	return m.fetch(false)
}

// fetchOne reads the item of a screen that holds one item.
func (m *Model) fetchOne() tea.Cmd {
	ref, project, gen, api := *m.screen.one, m.project, m.gen, m.api
	return func() tea.Msg {
		row, err := readItem(context.Background(), api, project, ref)
		page := Page{Total: 1}
		if row != nil {
			page.Rows = []Row{row}
		}
		return pageMsg{gen: gen, page: page, err: err, at: time.Now()}
	}
}

// readItem finds the item in its list: the API has no request for one backup, so the list is searched, narrowed by the hint.
func readItem(ctx context.Context, api client.ClientWithResponsesInterface, project string, ref itemRef) (Row, error) {
	var fetch action.Fetch
	switch ref.view {
	case "connections":
		fetch = action.ConnectionFetch(api, project, client.ConnectionGetParams{})
	case "schedules":
		fetch = action.ScheduleFetch(api, project, client.ScheduleGetParams{})
	case "resources":
		fetch = action.ResourceFetch(api, project, client.ResourceGetParams{})
	case "backups":
		fetch = action.BackupFetch(api, project, client.BackupGetParams{}, withFilters(ref.hint))
	default:
		fetch = action.RestoreFetch(api, project, client.RestoreGetParams{}, withFilters(ref.hint))
	}
	list, err := action.ListAll(ctx, fetch)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", ref.view, err)
	}
	found, err := action.Find(list, ref.id)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", ref.view, err)
	}
	var row Row
	if err := json.Unmarshal(found, &row); err != nil {
		return nil, fmt.Errorf("read %s: parse: %w", ref.view, err)
	}
	return row, nil
}

// readRelated reads what the page of the row shows besides it, once for each row: the latest backups of a resource, the resources a schedule selects, the backup of a restore that has no source resource, the role a refused keyless connection needs.
func (m *Model) readRelated() tea.Cmd {
	s := &m.screen
	row, ok := m.pageRow()
	if !s.panel || !s.loaded || !ok {
		return nil
	}
	key := s.view.Name + "/" + text(row["id"])
	if s.related != nil && s.related.key == key {
		return nil
	}
	api, project := m.api, m.project
	var read func(ctx context.Context) (Page, error)
	switch id := text(row["id"]); s.view.Name {
	case "connections":
		if !roleRefused(text(asMap(row["status_details"])["error"])) {
			return nil
		}
		s.related = &related{key: key}
		return func() tea.Msg {
			setup, err := action.KeylessSetup(context.Background(), api, project, "aws")
			return relatedMsg{project: project, key: key, keyless: setup, err: err}
		}
	case "resources":
		filters := map[string]string{"resource_id": id}
		read = func(ctx context.Context) (Page, error) {
			q := Query{Page: 1, PerPage: 5, OrderField: "created_at", Desc: true, Filters: filters}
			return listPage(ctx, q, action.BackupFetch(api, project, client.BackupGetParams{}, withFilters(filters)))
		}
	case "schedules":
		selector := asMap(row["selector"])
		if len(texts(selector["resource_ids"])) > 0 {
			return nil
		}
		filters := scheduleFilters(selector)
		read = func(ctx context.Context) (Page, error) {
			return listPage(ctx, Query{Page: 1, PerPage: 10, Filters: filters}, action.ResourceFetch(api, project, client.ResourceGetParams{}, withFilters(filters)))
		}
	case "restores":
		if text(row["original_resource_id"]) != "" {
			return nil
		}
		backup := text(row["backup_id"])
		read = func(ctx context.Context) (Page, error) {
			item, err := readItem(ctx, api, project, itemRef{view: "backups", id: backup})
			if err != nil {
				return Page{}, err
			}
			return Page{Rows: []Row{item}, Total: 1}, nil
		}
	default:
		return nil
	}
	s.related = &related{key: key}
	return func() tea.Msg {
		page, err := read(context.Background())
		return relatedMsg{project: project, key: key, page: page, err: err}
	}
}

func (m *Model) onRelated(msg relatedMsg) {
	if rel := m.screen.related; msg.project == m.project && rel != nil && rel.key == msg.key {
		rel.rows, rel.total, rel.keyless, rel.err, rel.loaded = msg.page.Rows, msg.page.Total, msg.keyless, msg.err, true
	}
}

// stops are the links and values of the page, in the order Tab visits them.
func (m *Model) stops() []*stop {
	var stops []*stop
	if row, ok := m.pageRow(); ok {
		for _, line := range m.pageOf(row) {
			if line.stop != nil {
				stops = append(stops, line.stop)
			}
		}
	}
	return stops
}

// pageLink is the web link of the page on show, if it has one.
func (m *Model) pageLink() string {
	for _, st := range m.stops() {
		if st.link != "" {
			return st.link
		}
	}
	return ""
}

// renderPage is the page of the row under the cursor as lines of at most width, and the line where each stop starts.
func (m *Model) renderPage(width int) (lines []string, at []int) {
	row, ok := m.pageRow()
	if !ok {
		return nil, nil
	}
	p := m.pageOf(row)
	labels := 0
	for _, l := range p {
		if !l.title {
			labels = max(labels, ansi.StringWidth(clean(l.label)))
		}
	}
	labels = min(labels, 20)
	for _, l := range p {
		if l.title {
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, " "+bold.Render(clean(l.label)))
			continue
		}
		indent := 2 + labels + 2
		parts := strings.Split(ansi.Wrap(clean(l.value), max(1, width-indent), ""), "\n")
		focused := l.stop != nil && len(at)+1 == m.screen.focus
		if l.stop != nil {
			at = append(at, len(lines))
		}
		opens := l.stop != nil && l.stop.copy == ""
		if opens {
			parts[len(parts)-1] += " ›"
		}
		for i, part := range parts {
			if opens && !focused && l.stop.link != "" {
				part = hyperlink(part, l.stop.link)
			} else if opens && !focused {
				part = lipgloss.NewStyle().Foreground(linkColour).Render(part)
			}
			line := strings.Repeat(" ", indent) + part
			if i == 0 {
				line = map[bool]string{true: "> ", false: "  "}[focused] + fit(clean(l.label), labels) + "  " + part
			}
			if focused {
				line = reverse.Render(fit(line, width))
			}
			lines = append(lines, line)
		}
		if l.stop != nil && l.stop.link != "" {
			lines = append(lines, linkLines(l.stop.link, m.width)...)
		}
	}
	return lines, at
}

// follow does what Enter does on the stop Tab stopped on.
func (m *Model) follow() tea.Cmd {
	s, stops := &m.screen, m.stops()
	if s.focus < 1 || s.focus > len(stops) {
		return nil
	}
	row, _ := m.pageRow()
	switch st := stops[s.focus-1]; {
	case st.table != nil:
		target := *st.table
		target.Name = cmp.Or(target.Name, rowName(row))
		return m.open(target)
	case st.item != nil:
		return m.openItem(*st.item)
	case st.link != "":
		return m.openLink(st.link)
	default:
		m.message = "copied to the clipboard"
		return tea.SetClipboard(st.copy)
	}
}

// onPanelKey handles the keys of the page that are not those of the row; ok is false for the rest.
func (m *Model) onPanelKey(msg tea.KeyPressMsg) (cmd tea.Cmd, ok bool) {
	s, key := &m.screen, msg.String()
	switch key {
	case "ctrl+o", "ctrl+y":
		link := m.pageLink()
		if link == "" {
			return nil, false
		}
		if key == "ctrl+o" {
			return m.openLink(link), true
		}
		return m.copyLink(link), true
	case "esc":
		if s.one != nil {
			return m.goBack(), true
		}
		s.panel = false
		return nil, true
	case "tab", "shift+tab":
		stops := len(m.stops())
		s.focus = min(s.focus, stops)
		switch {
		case stops == 0:
			return nil, true
		case key == "tab":
			s.focus = s.focus%stops + 1
		case s.focus <= 1:
			s.focus = stops
		default:
			s.focus--
		}
		_, at := m.renderPage(max(1, m.width-2))
		m.viewport.EnsureVisible(at[s.focus-1], 0, 0)
		return nil, true
	case "enter":
		return m.follow(), true
	case "down", "j":
		m.moveInPage(1)
		return nil, true
	case "up", "k":
		m.moveInPage(-1)
		return nil, true
	case "pgup", "pgdown":
		m.viewport, _ = m.viewport.Update(msg)
		return nil, true
	case "home", "g":
		m.viewport.GotoTop()
		return nil, true
	case "end", "G":
		m.viewport.GotoBottom()
		return nil, true
	case "d", "f", "s", "S", "space", " ", "/":
		return nil, true
	}
	return nil, false
}

// pageTitle is the title of the frame of a details page.
func (m *Model) pageTitle() string {
	s := &m.screen
	name := s.view.Title
	if row, ok := m.pageRow(); ok {
		name += "/" + cmp.Or(rowName(row), shortID(text(row["id"])))
	}
	return " " + bold.Render("Details("+clean(name)+")") + " "
}

// pageBody is what the frame holds while a details page is on show: the page, or why there is none.
func (m *Model) pageBody() []string {
	s := &m.screen
	switch {
	case s.loaded:
		lines := strings.Split(m.viewport.View(), "\n")
		for i := range lines {
			lines[i] = strings.TrimRight(lines[i], " ")
		}
		for _, line := range m.textDialog() {
			lines = append(lines, " "+line)
		}
		return lines
	case s.err != nil:
		return []string{" Failed: " + clean(s.err.Error())}
	}
	return []string{" Loading…"}
}
