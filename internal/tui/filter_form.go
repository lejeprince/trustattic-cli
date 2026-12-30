package tui

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// Pick is one list of the filter form: the API filter it fills, and what it offers.
type Pick struct {
	// Key is the API filter, and Title its name.
	Key, Title string
	// From is the list of the catalog it offers; Statuses are offered instead when they are set.
	From     string
	Statuses []string
	// Single is set where the API takes one value.
	Single bool
	// Date is set for a date the person types.
	Date bool
}

// openFilter opens the filter form of the screen, with the filters that are on.
func (m *Model) openFilter() tea.Cmd {
	view, project, api := m.screen.view, m.project, m.api
	on := map[string][]string{}
	for key, value := range m.screen.filters {
		on[key] = strings.Split(value, ",")
	}
	return m.startForm(&formState{title: "Filter " + strings.ToLower(view.Title), filter: true}, func(ctx context.Context) ([]Step, error) {
		return filterSteps(ctx, api, project, view, on)
	})
}

func filterSteps(ctx context.Context, api client.ClientWithResponsesInterface, project string, view View, on map[string][]string) ([]Step, error) {
	var kinds []string
	for _, p := range view.Picks {
		switch p.From {
		case "connections", "schedules", "resources", "members":
			kinds = append(kinds, p.From)
		case "regions", "tags", "resource_types":
			kinds = append(kinds, "resources")
		}
	}
	if slices.Contains(kinds, "resources") {
		kinds = append(kinds, "connections")
	}
	c, err := loadCatalog(ctx, api, project, slices.Compact(slices.Sorted(slices.Values(kinds)))...)
	if err != nil {
		return nil, err
	}

	step := Step{Title: "Filters", Refuse: wrongOrder}
	for _, p := range view.Picks {
		if p.Date {
			step.Fields = append(step.Fields, Field{Key: p.Key, Prompt: p.Title, Help: dateHelp, Initial: on[p.Key], Refuse: func(answer string) string {
				if _, err := action.ParseMoment(answer, false); err != nil {
					return err.Error()
				}
				return ""
			}})
			continue
		}
		choices := c.choices(p.From)
		if p.Statuses != nil {
			choices = nil
			for _, s := range p.Statuses {
				choices = append(choices, Choice{statusWord(view.Name, s), s})
			}
		}
		choices = with(choices, on[p.Key], "")
		if len(choices) == 0 {
			continue
		}
		field := Field{Key: p.Key, Prompt: p.Title, Choices: choices, Initial: on[p.Key], Many: !p.Single}
		if p.Single {
			field.Choices = append([]Choice{{"Any", ""}}, choices...)
		} else if p.Key == "tags" {
			field.Help = "A resource must have every tag you pick"
		}
		step.Fields = append(step.Fields, field)
	}
	return []Step{step}, nil
}

const dateHelp = "Such as 2026-12-31 or 2026-12-31 14:30, in your time; empty for any"

// wrongOrder is why the dates of a filter match nothing.
func wrongOrder(a Answers) string {
	from, noFrom := action.ParseMoment(a.one("from"), false)
	to, noTo := action.ParseMoment(a.one("to"), true)
	if noFrom == nil && noTo == nil && to.Before(from) {
		return "the end is before the start"
	}
	return ""
}

// applyFilters narrows the table to what was picked.
func (m *Model) applyFilters(steps []Step, a Answers) tea.Cmd {
	s := &m.screen
	s.filters, s.named = map[string]string{}, map[string]string{}
	for _, field := range steps[0].Fields {
		if picked := a[field.Key]; len(picked) > 0 {
			s.filters[field.Key] = strings.Join(picked, ",")
			s.named[field.Key] = field.Prompt + "=" + strings.Join(labelsOf(field.Choices, picked), "|")
		}
	}
	return m.reload()
}
