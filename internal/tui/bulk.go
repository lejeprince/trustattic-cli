package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

// bulkRow is a selected row and the action that works on it; act is nil, and why says it, when none fits.
type bulkRow struct {
	row Row
	act *RowAction
	why string
}

// bulkMsg is the end of an action on several rows: the error of each, in order.
type bulkMsg struct {
	project string
	act     RowAction
	rows    []Row
	errs    []error
	// reports are what each row's action returned, such as the report of a check.
	reports []string
}

// rowKey is what tells a row from the others when the list is loaded again.
func (m *Model) rowKey(r Row) string { return text(lookup(r, cmp.Or(m.screen.view.ID, "id"))) }

// selectedRows is the rows Space selected that the filter lets through, in the order of the table.
func (m *Model) selectedRows() []Row {
	return slices.DeleteFunc(slices.Clone(m.visible()), func(r Row) bool { return !m.screen.selected[m.rowKey(r)] })
}

// clearPending drops the question that was waiting, and the text it was about.
func (m *Model) clearPending() {
	if m.pending != nil && m.pending.closeText {
		m.mode = modeList
	}
	m.pending = nil
	m.input.Blur()
}

// cleanLines drops control characters of each line, and keeps the lines.
func cleanLines(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = clean(lines[i])
	}
	return strings.Join(lines, "\n")
}

// onBulkKey handles a key of an action of the screen while rows are selected: it asks to type their number; ok is false when no action has the key.
func (m *Model) onBulkKey(key string, rows []Row) (cmd tea.Cmd, ok bool) {
	var actions []RowAction
	for _, ra := range m.screen.view.Actions {
		if ra.Key == key && !ra.Create {
			actions = append(actions, ra)
		}
	}
	if len(actions) == 0 {
		return nil, false
	}

	switch {
	case slices.ContainsFunc(actions, func(ra RowAction) bool { return len(ra.Form) > 0 }):
		m.message = fmt.Sprintf("%s works on one row: press esc to clear the selection", actions[0].Label)
	case actions[0].Changes && cli.ReadOnly():
		m.message = "read-only mode: nothing can be changed"
	case !m.offered(actions[0]):
		m.message = "needs permission " + actions[0].Action.Permission
	default:
		return m.askBulk(actions, rows), true
	}
	return nil, true
}

// askBulk gives each row the first action of the key that fits it. Rows that need different actions are refused: a pause and a resume are not one action.
func (m *Model) askBulk(actions []RowAction, rows []Row) tea.Cmd {
	bulk := make([]bulkRow, len(rows))
	used := map[string]int{}
	for i, row := range rows {
		bulk[i] = bulkRow{row: row, why: actions[0].why(row)}
		if j := slices.IndexFunc(actions, func(ra RowAction) bool { return ra.why(row) == "" }); j >= 0 {
			bulk[i].act, bulk[i].why = &actions[j], ""
			used[actions[j].Label]++
		}
	}
	switch {
	case len(used) == 0:
		m.message = bulk[0].why
		return nil
	case len(used) > 1:
		var counts []string
		for _, ra := range actions {
			if used[ra.Label] > 0 {
				counts = append(counts, fmt.Sprintf("%s %d", ra.Label, used[ra.Label]))
			}
		}
		m.message = fmt.Sprintf("the rows need different actions (%s): select rows that are alike", strings.Join(counts, ", "))
		return nil
	}

	first := bulk[slices.IndexFunc(bulk, func(b bulkRow) bool { return b.act != nil })].act
	p := &pending{act: *first, stage: stageCount, bulk: bulk}
	if m.service {
		p.note = first.Action.ServiceWarning
	}
	m.input.Prompt = fmt.Sprintf("Type %d to confirm: ", len(bulk))
	m.input.SetValue("")
	m.pending = p
	return m.input.Focus()
}

// runBulk sends the action for every row, four at a time; an error of one row does not stop the others.
func (m *Model) runBulk(p *pending) tea.Cmd {
	m.clearPending()
	m.screen.selected = nil
	project := m.project
	return func() tea.Msg {
		rows := make([]Row, len(p.bulk))
		for i, b := range p.bulk {
			rows[i] = b.row
		}
		reports := make([]string, len(p.bulk))
		errs := action.Bulk(context.Background(), len(p.bulk), func(ctx context.Context, i int) error {
			b := p.bulk[i]
			if b.act == nil {
				return errors.New("not run: " + b.why)
			}
			var err error
			reports[i], err = b.act.Run(ctx, project, b.row, nil)
			return err
		})
		return bulkMsg{project: project, act: p.act, rows: rows, errs: errs, reports: reports}
	}
}

// onBulk shows what worked and what failed.
func (m *Model) onBulk(msg bulkMsg) {
	m.screen.lastAttempt = time.Time{}
	if msg.project != m.project {
		failed := 0
		for _, err := range msg.errs {
			if err != nil {
				failed++
			}
		}
		m.message = fmt.Sprintf("In project %s: %s %ss: %d done, %d failed", clean(msg.project), msg.act.Label, msg.act.Noun, len(msg.errs)-failed, failed)
		return
	}
	var done, failed []string
	for i, row := range msg.rows {
		name := cmp.Or(rowName(row), text(row["id"]))
		if msg.errs[i] != nil {
			failed = append(failed, name+": "+clean(msg.errs[i].Error()))
		} else {
			done = append(done, name+strings.TrimRight("\n"+strings.ReplaceAll(msg.reports[i], "\n", "\n    "), " \n"))
		}
	}
	report := fmt.Sprintf("Done (%d)\n  %s\nFailed (%d)\n  %s", len(done), strings.Join(done, "\n  "), len(failed), strings.Join(failed, "\n  "))
	m.showText(fmt.Sprintf("%s %ss: %d done, %d failed", strings.ToUpper(msg.act.Label[:1])+msg.act.Label[1:], msg.act.Noun, len(done), len(failed)), report)
}
