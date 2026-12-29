package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// openPrompt opens `:` or `/`; Tab completes screen names and projects, or the API filters of the screen.
func (m *Model) openPrompt(kind rune) tea.Cmd {
	var suggestions []string
	if kind == ':' {
		for _, v := range m.views {
			suggestions = append(suggestions, v.Name)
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
	case "enter":
		kind, value := m.promptKind, strings.TrimSpace(m.input.Value())
		m.closePrompt()
		if kind == ':' {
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
	name, slug, _ := strings.Cut(value, " ")
	slug = strings.TrimSpace(slug)
	if name == "q" || name == "quit" {
		return tea.Quit
	}
	i := slices.IndexFunc(m.views, func(v View) bool { return v.Name == name || (v.Short != "" && v.Short == name) })
	if i < 0 {
		known := make([]string, len(m.views))
		for i, v := range m.views {
			known[i] = v.Name
		}
		m.message = fmt.Sprintf("unknown screen %q; screens: %s", clean(name), strings.Join(known, ", "))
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
