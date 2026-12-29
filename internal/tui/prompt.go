package tui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// openPrompt opens `:` or `/`; Tab completes screen names and projects, or the API filters of the screen.
func (m *Model) openPrompt(kind rune) tea.Cmd {
	var suggestions []string
	if kind == ':' {
		suggestions = m.screenNames()
		for _, v := range m.views {
			if v.Short != "" {
				suggestions = append(suggestions, v.Short)
			}
			for _, p := range m.projects {
				if !v.Global && clean(p.Slug) == p.Slug {
					suggestions = append(suggestions, v.Name+" "+p.Slug)
				}
			}
		}
	} else {
		for _, key := range slices.Sorted(maps.Keys(m.screen.view.ByName)) {
			suggestions = append(suggestions, key+"=")
			for _, r := range m.keep(m.screen.view.ByName[key].Kind).rows {
				if name := rowName(r); name == clean(name) {
					suggestions = append(suggestions, key+"="+name)
				}
			}
		}
		for _, key := range m.screen.view.Filters {
			suggestions = append(suggestions, key+"=")
		}
	}
	m.promptKind = kind
	m.input.Prompt = string(kind)
	m.input.SetValue("")
	m.input.ShowSuggestions = true
	m.input.SetSuggestions(suggestions)
	return m.input.Focus()
}

// screenNames are the names `:` offers: the screens that need no row to open, and quit.
func (m *Model) screenNames() []string {
	var names []string
	for _, v := range m.views {
		if v.Parent == "" {
			names = append(names, v.Name)
		}
	}
	return append(names, "quit")
}

// opens tells whether the text after `:` names a screen, with a known project or none.
func (m *Model) opens(value string) bool {
	name, slug, _ := strings.Cut(value, " ")
	slug = strings.TrimSpace(slug)
	known := name == "q" || name == "quit" || slices.ContainsFunc(m.views, func(v View) bool { return v.Name == name || (v.Short != "" && v.Short == name) })
	return known && (slug == "" || slices.ContainsFunc(m.projects, func(p project) bool { return p.Slug == slug }))
}

// hints are what can follow in the `:` prompt: the screens that start with what is typed, or the projects after a screen. unknown is set when nothing fits, and then the hints are all there is.
func (m *Model) hints() (names []string, unknown string) {
	typed := strings.TrimLeft(m.input.Value(), " ")
	name, slug, project := strings.Cut(typed, " ")
	all, unknown := m.screenNames(), "no such screen, there is:"
	if project {
		if i := m.viewIndex(name); i >= 0 && m.views[i].Global {
			return nil, ""
		}
		all, typed, unknown = nil, strings.TrimSpace(slug), "no such project, there is:"
		for _, p := range m.projects {
			all = append(all, clean(p.Slug))
		}
	}
	for _, one := range all {
		if strings.HasPrefix(one, typed) {
			names = append(names, one)
		}
	}
	if len(names) > 0 || m.opens(typed) {
		return names, ""
	}
	return all, unknown
}

// promptLines are the prompt and, for `:`, the hints: next to it when the window has room for all names, else under it.
func (m *Model) promptLines() []string {
	if m.promptKind != ':' {
		return []string{m.input.View()}
	}
	names, unknown := m.hints()
	// The one Enter opens stands out.
	next := ""
	if value := strings.TrimSpace(m.input.Value()); value != "" && unknown == "" {
		next = cmp.Or(m.input.CurrentSuggestion(), value)
		if _, slug, ok := strings.Cut(next, " "); ok {
			next = slug
		}
	}
	yellow, style := lipgloss.NewStyle().Foreground(statusYellow), faint
	if unknown != "" {
		style = yellow
	}
	parts := make([]string, len(names))
	for i, name := range names {
		if parts[i] = style.Render(name); name == next {
			parts[i] = bold.Render(name)
		}
	}
	hint, inner := strings.Join(parts, "  "), max(1, m.width-2)
	warning := ""
	if unknown != "" {
		warning = yellow.Render(unknown) + "  "
	}

	// The place of the hints depends on the whole list, not on what is typed, so the table under the prompt stays where it is.
	all := strings.Join(m.screenNames(), "  ")
	typing := max(20, 3+max(ansi.StringWidth(m.input.Value()), ansi.StringWidth(m.input.CurrentSuggestion())))
	if room := inner - typing; ansi.StringWidth(all) <= inner-20 {
		if ansi.StringWidth(warning+hint) <= room {
			hint = warning + hint
		}
		return []string{fit(ansi.Truncate(m.input.View(), typing-1, ""), typing) + ansi.Truncate(hint, max(0, room), "…")}
	}
	lines := []string{m.input.View()}
	if m.height < 16 {
		return lines
	}
	wrap := func(text string) []string { return strings.Split(ansi.Wordwrap(text, max(1, inner-1), ""), "\n") }
	below := wrap(warning + hint)
	for i := range min(3, max(len(wrap(all)), len(below))) {
		lines = append(lines, " "+strings.TrimSpace(at(below, i)))
	}
	return lines
}

// closePrompt closes the prompt and turns its completion off, so the forms are not completed.
func (m *Model) closePrompt() {
	m.promptKind = 0
	m.input.SetSuggestions(nil)
	m.input.ShowSuggestions = false
	m.input.Blur()
}

func (m *Model) onPromptKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.closePrompt()
		return nil
	case "backspace":
		if m.input.Value() == "" {
			m.closePrompt()
			return nil
		}
	case "enter":
		kind, value, next := m.promptKind, strings.TrimSpace(m.input.Value()), m.input.CurrentSuggestion()
		m.closePrompt()
		if kind == ':' {
			// What the prompt completed is on the screen, so Enter means it.
			if value != "" && next != "" && !m.opens(value) {
				value = next
			}
			return m.goTo(value)
		}
		return m.filter(value)
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return cmd
}

// goTo opens the screen `:` was given, in the project it names after the screen.
func (m *Model) goTo(value string) tea.Cmd {
	if value == "" {
		return nil
	}
	name, slug, _ := strings.Cut(value, " ")
	slug = strings.TrimSpace(slug)
	if name == "q" || name == "quit" {
		return tea.Quit
	}
	i := slices.IndexFunc(m.views, func(v View) bool { return v.Name == name || (v.Short != "" && v.Short == name) })
	if i < 0 {
		m.message = fmt.Sprintf("unknown screen %q; screens: %s", clean(name), strings.Join(m.screenNames(), ", "))
		return nil
	}
	view := m.views[i]

	switch {
	case slug != "" && view.Global:
		m.message = view.Name + " belong to no project"
		return nil
	case slug != "" && len(m.projects) == 0:
		m.message = "the projects are not loaded yet, try again"
		return nil
	case slug != "" && !slices.ContainsFunc(m.projects, func(p project) bool { return p.Slug == slug }):
		m.message = fmt.Sprintf("unknown project %q", clean(slug))
		return nil
	case slug != "" && slug != m.project:
		m.back = append(m.back, entry{m.screen, m.project})
		m.screen, m.next = screen{view: view, sortCol: -1}, nil
		m.gen++
		return tea.Batch(m.switchProject(slug), m.fetch(false))
	case view.Name == m.screen.view.Name && len(m.screen.scope) == 0:
		return nil
	}
	m.back, m.next = append(m.back, entry{m.screen, m.project}), nil
	m.screen = screen{view: view, sortCol: -1}
	m.gen++
	return m.fetch(false)
}

// filter applies what `/` was given: text for the loaded rows, key=value for the API, nothing to clear both.
func (m *Model) filter(value string) tea.Cmd {
	s := &m.screen
	key, val, isAPI := strings.Cut(value, "=")
	if !isAPI {
		hadAPI := len(s.filters) > 0
		s.text = value
		if value == "" {
			s.filters = nil
		}
		if value == "" && hadAPI {
			return m.reload()
		}
		return nil
	}

	key, val = strings.TrimSpace(key), strings.TrimSpace(val)
	by, byName := s.view.ByName[key]
	if known := slices.Concat(slices.Sorted(maps.Keys(s.view.ByName)), s.view.Filters); !slices.Contains(known, key) {
		if len(known) == 0 {
			m.message = fmt.Sprintf("unknown filter %q: this screen has no API filters", key)
		} else {
			m.message = fmt.Sprintf("unknown filter %q; filters: %s", key, strings.Join(known, ", "))
		}
		return nil
	}
	apiKey, typed := key, ""
	if byName {
		apiKey, typed = by.Key, key+"="+val
		if val != "" {
			ids := m.idsNamed(by.Kind, val)
			if m.keep(by.Kind).byID == nil {
				m.message = "the " + by.Kind + " are not loaded yet, try again"
				return nil
			}
			if len(ids) == 0 {
				m.message = fmt.Sprintf("unknown %s %q", key, clean(val))
				return nil
			}
			val = strings.Join(ids, ",")
		}
	}
	if s.filters == nil {
		s.filters, s.named = map[string]string{}, map[string]string{}
	}
	delete(s.named, apiKey)
	if val == "" {
		delete(s.filters, apiKey)
	} else {
		s.filters[apiKey] = val
		if byName {
			s.named[apiKey] = typed
		}
	}
	return m.reload()
}
