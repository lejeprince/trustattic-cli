package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

// Step is one question of a form.
type Step struct {
	Prompt  string
	Initial string
	// Secret answers are typed hidden.
	Secret bool
	// Skip is set when the step does not apply to the answers so far; a skipped step has an empty answer.
	Skip func(answers []string) bool
	// Refuse is why the answer is not taken; empty when it is.
	Refuse func(answer string) string
}

// Form is a step-by-step form of a screen: n opens it empty, e opens it on the row under the cursor.
type Form struct {
	// Noun is what the form makes, as the title says it.
	Noun string
	// Update is empty when the screen edits a row another way (View.Edit).
	Create, Update action.Action
	Steps          func(r Row) []Step
	// Check is the line under the form after step `answered` was answered; it may ask the API. Empty shows nothing.
	Check func(ctx context.Context, project string, answers []string, answered int) string
	// Submit sends the answers: a new item when r is nil, else the change of r.
	Submit func(ctx context.Context, project string, r Row, answers []string) (Result, error)
}

// Result is what a submit tells the app besides that it worked.
type Result struct {
	// Report is shown once the form is closed.
	Report string
	// ID is the item that was saved; when it is set the message offers v to open its page.
	ID string
	// Note is added to the message.
	Note string
}

// formState is a form that is open.
type formState struct {
	*Form
	row     Row
	steps   []Step
	answers []string
	at      int
	// line is the answer of Check; gen drops the answers of a check that a later key made out of date.
	line    string
	gen     int
	err     string
	sending bool
}

// checkMsg is the line a check came back with.
type checkMsg struct {
	gen  int
	line string
}

// submitMsg is the end of a submit.
type submitMsg struct {
	result Result
	err    error
}

// onOpenKey handles n and e on a screen that has a form; ok is false when the key is neither.
func (m *Model) onOpenKey(key string) (cmd tea.Cmd, ok bool) {
	form, s := m.screen.view.Form, &m.screen
	if form == nil || (key != "n" && key != "e") {
		return nil, false
	}
	rows := m.visible()
	act, row := form.Create, Row(nil)
	if key == "e" {
		if s.cursor >= len(rows) {
			return nil, true
		}
		act, row = form.Update, rows[s.cursor]
	}

	switch {
	case cli.ReadOnly():
		m.message = "read-only mode: nothing can be changed"
	case !m.permitted(act):
		m.message = "needs permission " + act.Permission
	default:
		return m.openForm(row), true
	}
	return nil, true
}

// openForm opens the form of the screen on the row, or empty when the row is nil.
func (m *Model) openForm(r Row) tea.Cmd {
	f := m.screen.view.Form
	m.form = &formState{Form: f, row: r, steps: f.Steps(r)}
	m.form.answers = make([]string, len(m.form.steps))
	for i, step := range m.form.steps {
		m.form.answers[i] = step.Initial
	}
	return m.showStep()
}

// showStep puts the question of the current step in the input.
func (m *Model) showStep() tea.Cmd {
	f := m.form
	m.input.Prompt = "> "
	m.input.EchoMode = textinput.EchoNormal
	if f.steps[f.at].Secret {
		m.input.EchoMode = textinput.EchoPassword
	}
	m.input.SetValue(f.answers[f.at])
	m.input.CursorEnd()
	return m.input.Focus()
}

func (m *Model) closeForm() {
	m.form = nil
	m.input.Blur()
	m.input.SetValue("")
	m.input.EchoMode = textinput.EchoNormal
}

func (m *Model) onFormKey(msg tea.KeyPressMsg) tea.Cmd {
	f := m.form
	if f.sending {
		return nil
	}
	f.err = ""
	switch msg.String() {
	case "esc":
		m.closeForm()
		return nil
	case "up":
		for i := f.at - 1; i >= 0; i-- {
			if f.steps[i].Skip == nil || !f.steps[i].Skip(f.answers) {
				f.answers[f.at] = strings.TrimSpace(m.input.Value())
				f.at, f.line = i, ""
				f.gen++
				return m.showStep()
			}
		}
		return nil
	case "enter":
		answer := strings.TrimSpace(m.input.Value())
		if refuse := f.steps[f.at].Refuse; refuse != nil {
			if why := refuse(answer); why != "" {
				f.err = why
				return nil
			}
		}
		f.answers[f.at] = answer
		return m.nextStep()
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return cmd
}

// nextStep moves to the next step that applies, and sends the form after the last.
func (m *Model) nextStep() tea.Cmd {
	f := m.form
	answered := f.at
	f.gen++
	gen, project, answers := f.gen, m.project, slices.Clone(f.answers)
	check := func() tea.Msg { return checkMsg{gen, f.Check(context.Background(), project, answers, answered)} }

	for i := f.at + 1; i < len(f.steps); i++ {
		if f.steps[i].Skip != nil && f.steps[i].Skip(f.answers) {
			f.answers[i] = ""
			continue
		}
		f.at = i
		return tea.Batch(m.showStep(), check)
	}
	f.sending = true
	row := f.row
	return func() tea.Msg {
		result, err := f.Submit(context.Background(), project, row, answers)
		return submitMsg{result, err}
	}
}

func (m *Model) onCheck(msg checkMsg) {
	if m.form != nil && msg.gen == m.form.gen {
		m.form.line = msg.line
	}
}

func (m *Model) onSubmit(msg submitMsg) {
	f := m.form
	f.sending = false
	if msg.err != nil {
		f.err = msg.err.Error()
		return
	}
	done := "updated"
	if f.row == nil {
		done = "created"
	}
	m.message = fmt.Sprintf("Done: %s %s", done, f.Noun)
	if msg.result.Note != "" {
		m.message += ". " + msg.result.Note
	}
	m.screen.lastAttempt = time.Time{}
	m.closeForm()
	if id, view := msg.result.ID, m.screen.view.Name; id != "" {
		m.offer(m.message, "View "+f.Noun, func(m *Model) tea.Cmd { return m.openItem(itemRef{view: view, id: id}) })
	}
	if msg.result.Report != "" {
		m.showText(done+" "+f.Noun, msg.result.Report)
	}
}

// formText is the question of the open form, the answers' check and the keys.
func (m *Model) formText() string {
	f := m.form
	title := "New " + f.Noun
	if f.row != nil {
		title = "Edit " + f.Noun
	}
	lines := []string{
		bold.Render(fmt.Sprintf("%s (%d of %d)", title, f.at+1, len(f.steps))) + "  " + faint.Render("enter: next  up: back  esc: cancel"),
		f.steps[f.at].Prompt,
		m.input.View(),
	}
	if f.line != "" {
		lines = append(lines, f.line)
	}
	if f.err != "" {
		lines = append(lines, "Error: "+f.err)
	}
	return strings.Join(lines, "\n")
}
