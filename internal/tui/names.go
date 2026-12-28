package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/client"
)

const (
	// listLife is how long a kept list is trusted before it is read again.
	listLife = time.Minute
	// unknownLife is how soon a list that lacks an id a row names is read again.
	unknownLife = 15 * time.Second
)

// Join is a name a screen shows: the kept list it comes from and the field of the row that holds the id; Key is empty when the screen only counts the list.
type Join struct{ Kind, Key string }

// kept is one list of the open project, read to join names on the screens.
type kept struct {
	rows    []Row
	byID    map[string]Row
	asked   time.Time
	reading bool
}

// namesMsg is the end of the read of a kept list.
type namesMsg struct {
	project, kind string
	rows          []Row
	err           error
	started       time.Time
}

// listFetch is the request for the kept list of the kind.
func (m *Model) listFetch(kind string) action.Fetch {
	switch kind {
	case "connections":
		return action.ConnectionFetch(m.api, m.project, client.ConnectionGetParams{})
	case "schedules":
		return action.ScheduleFetch(m.api, m.project, client.ScheduleGetParams{})
	case "resources":
		return action.ResourceFetch(m.api, m.project, client.ResourceGetParams{})
	}
	return action.MemberFetch(m.api, m.project)
}

// listID is the id of an item of the kept list.
func listID(kind string, r Row) string {
	if kind == "members" {
		return text(lookup(r, "account.id"))
	}
	return text(r["id"])
}

// keep is the kept list of the kind, made when there is none.
func (m *Model) keep(kind string) *kept {
	if m.kept == nil {
		m.kept = map[string]*kept{}
	}
	if m.kept[kind] == nil {
		m.kept[kind] = &kept{}
	}
	return m.kept[kind]
}

// noteUnknown stamps the ids the rows on screen name and no kept list has, so a later read can tell a new id from a deleted one.
func (m *Model) noteUnknown() {
	for _, j := range m.screen.view.Joins {
		if j.Key == "" {
			continue
		}
		for _, r := range m.screen.rows {
			id, key := text(lookup(r, j.Key)), j.Kind+"/"+text(lookup(r, j.Key))
			if _, found := m.keep(j.Kind).byID[id]; id == "" || found || m.gone[key] {
				continue
			}
			if m.unknown == nil {
				m.unknown = map[string]time.Time{}
			}
			if _, noted := m.unknown[key]; !noted {
				m.unknown[key] = time.Now()
			}
		}
	}
}

// readLists reads the kept lists the screen needs and that are due: never read, a minute old, or older than 15 seconds while a row names an id they lack.
func (m *Model) readLists() tea.Cmd {
	var cmds []tea.Cmd
	joins := m.screen.view.Joins
	if m.screen.panel {
		joins = slices.Concat(joins, panelJoins)
	}
	for _, j := range joins {
		k := m.keep(j.Kind)
		age := time.Since(k.asked)
		unknown := age >= unknownLife && m.hasUnknown(j.Kind)
		if k.reading || (!k.asked.IsZero() && age < listLife && !unknown) {
			continue
		}
		k.reading, k.asked = true, time.Now()
		cmds = append(cmds, m.readList(j.Kind))
	}
	return tea.Batch(cmds...)
}

// hasUnknown tells whether a row names an id of the kind that no read has settled.
func (m *Model) hasUnknown(kind string) bool {
	for key := range m.unknown {
		if strings.HasPrefix(key, kind+"/") {
			return true
		}
	}
	return false
}

// readList reads the kept list of the kind.
func (m *Model) readList(kind string) tea.Cmd {
	fetch, project, started := m.listFetch(kind), m.project, time.Now()
	return func() tea.Msg {
		msg := namesMsg{project: project, kind: kind, started: started}
		body, err := action.ListAll(context.Background(), fetch)
		if err != nil {
			msg.err = fmt.Errorf("read %s: %w", kind, err)
			return msg
		}
		var list struct {
			Data []Row `json:"data"`
		}
		if err := json.Unmarshal(body, &list); err != nil {
			msg.err = fmt.Errorf("read %s: parse: %w", kind, err)
			return msg
		}
		msg.rows = list.Data
		return msg
	}
}

// onNames keeps the list that was read. An id stamped before the read began and still missing is deleted.
func (m *Model) onNames(msg namesMsg) {
	if msg.project != m.project {
		return
	}
	k := m.keep(msg.kind)
	k.reading = false
	if msg.err != nil {
		return
	}
	k.rows, k.byID = msg.rows, make(map[string]Row, len(msg.rows))
	for _, r := range msg.rows {
		k.byID[listID(msg.kind, r)] = r
	}
	for key, seen := range m.unknown {
		kind, id, _ := strings.Cut(key, "/")
		if kind != msg.kind {
			continue
		}
		if _, found := k.byID[id]; !found && msg.started.After(seen) {
			if m.gone == nil {
				m.gone = map[string]bool{}
			}
			m.gone[key] = true
		}
		if _, found := k.byID[id]; found || m.gone[key] {
			delete(m.unknown, key)
		}
	}
}

// forgetLists drops every kept list, when the project changes.
func (m *Model) forgetLists() { m.kept, m.unknown, m.gone = nil, nil, nil }

// staleLists makes every kept list due, after a change or Ctrl-R.
func (m *Model) staleLists() {
	for _, k := range m.kept {
		k.asked = time.Time{}
	}
}

// name is the name of the item of the kept list with the id: its short form while the list is not read or fails, and deleted when a list read after the id appeared lacks it.
func (m *Model) name(kind, id string) string {
	if id == "" {
		return ""
	}
	if k := m.kept[kind]; k != nil {
		if r, found := k.byID[id]; found {
			return cmp.Or(rowName(r), shortID(id))
		}
	}
	if m.gone[kind+"/"+id] {
		return "deleted"
	}
	return shortID(id)
}

// shortID is the first eight characters of an id.
func shortID(id string) string {
	r := []rune(clean(id))
	return string(r[:min(8, len(r))])
}

// idsNamed is the ids of the items of the kept list called name, ignoring case.
func (m *Model) idsNamed(kind, name string) []string {
	var ids []string
	if k := m.kept[kind]; k != nil {
		for _, r := range k.rows {
			if strings.EqualFold(rowName(r), name) {
				ids = append(ids, listID(kind, r))
			}
		}
	}
	return ids
}

// resourceCount is how many resources the connection has, from the kept list; empty until it is read.
func (m *Model) resourceCount(connectionID string) string {
	k := m.kept["resources"]
	if k == nil || k.byID == nil {
		return ""
	}
	count := 0
	for _, r := range k.rows {
		if text(r["connection_id"]) == connectionID {
			count++
		}
	}
	return strconv.Itoa(count)
}

// connectionOf is the id of the connection of the row under the cursor, when the connection is known; empty when the row has none or it is deleted.
func (m *Model) connectionOf() string {
	s, rows := &m.screen, m.visible()
	if s.view.Connection == nil || s.cursor >= len(rows) {
		return ""
	}
	id := s.view.Connection(m, rows[s.cursor])
	if k := m.kept["connections"]; k == nil || k.byID[id] == nil {
		return ""
	}
	return id
}

// seek puts the cursor on the row the screen was opened to show, loading more rows until it is there.
func (m *Model) seek() tea.Cmd {
	s := &m.screen
	if s.want == "" {
		return nil
	}
	if i := slices.IndexFunc(m.visible(), func(r Row) bool { return m.rowKey(r) == s.want }); i >= 0 {
		s.cursor, s.want = i, ""
		return nil
	}
	if s.fetching || len(s.rows) >= s.total || len(s.rows) >= maxRows {
		s.want = ""
		return nil
	}
	return m.fetch(true)
}
