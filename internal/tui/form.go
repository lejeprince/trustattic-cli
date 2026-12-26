package tui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

// Step is one question of a form.
type Step struct {
	Key, Label string
	// Secret answers are typed hidden.
	Secret bool
	// Choices are the answers allowed; an empty answer takes Default, else the first.
	Choices []string
	// Default is filled in for free text, and is the answer to an empty choice.
	Default string
	// Note is shown above the question.
	Note func(answers map[string]string) string
	// Skip tells that the answers so far make the question needless.
	Skip func(answers map[string]string) bool
}

// Form is the questions of one action and what to do with the answers. Sending the last answer is the confirmation.
type Form struct {
	// Label and Noun name what the form does, as a RowAction does.
	Label, Noun string
	Steps       []Step
	// Submit sends the answers. The text it returns is shown as the report; empty shows a short message.
	Submit func(ctx context.Context, answers map[string]string) (string, error)
}

// FormAction is a key that opens a form.
type FormAction struct {
	Key, Label string
	Action     action.Action
	// OnRow is set when the form is about the row under the cursor, and not about a new one.
	OnRow bool
	// Start builds the form in the project; row is nil for a new one.
	Start func(ctx context.Context, project string, row Row) (Form, error)
}

// formMsg is a form that is ready to be asked, or why it could not start.
type formMsg struct {
	form Form
	err  error
}

// asking is a form that waits for the answer to its current step.
type asking struct {
	Form
	step    int
	answers map[string]string
}

// onFormActionKey handles a key that a form of the screen is on; ok is false when none is.
func (m *Model) onFormActionKey(key string) (cmd tea.Cmd, ok bool) {
	for _, fa := range m.screen.view.Forms {
		if fa.Key != key {
			continue
		}
		rows := m.visible()
		switch {
		case fa.OnRow && m.screen.cursor >= len(rows):
		case cli.ReadOnly():
			m.message = "read-only mode: nothing can be changed"
		case !m.offered(fa.Action):
			m.message = "needs permission " + fa.Action.Permission
		case m.project == "":
			m.message = errNoProject.Error()
		default:
			var row Row
			if fa.OnRow {
				row = rows[m.screen.cursor]
			}
			project := m.project
			m.message = "Opening the form…"
			return func() tea.Msg {
				form, err := fa.Start(context.Background(), project, row)
				return formMsg{form: form, err: err}
			}, true
		}
		return nil, true
	}
	return nil, false
}

// askNext moves to the next question the answers so far call for, and sends the form when none is left.
func (m *Model) askNext() tea.Cmd {
	f := m.form
	for f.step < len(f.Steps) && f.Steps[f.step].Skip != nil && f.Steps[f.step].Skip(f.answers) {
		f.step++
	}
	if f.step == len(f.Steps) {
		m.form = nil
		m.input.Blur()
		m.input.SetValue("")
		m.input.EchoMode = textinput.EchoNormal
		return func() tea.Msg {
			report, err := f.Submit(context.Background(), f.answers)
			return actionMsg{act: RowAction{Label: f.Label, Noun: f.Noun}, report: report, err: err}
		}
	}

	s := f.Steps[f.step]
	m.input.Prompt = s.Label + ": "
	if len(s.Choices) > 0 {
		m.input.Prompt = fmt.Sprintf("%s [%s]: ", s.Label, strings.Join(s.Choices, "/"))
	}
	m.input.EchoMode = textinput.EchoNormal
	if s.Secret {
		m.input.EchoMode = textinput.EchoPassword
	}
	m.input.SetValue("")
	if len(s.Choices) == 0 {
		m.input.SetValue(s.Default)
	}
	return m.input.Focus()
}

// onFormKey handles a key while a form waits for an answer.
func (m *Model) onFormKey(msg tea.KeyPressMsg) tea.Cmd {
	f := m.form
	switch msg.String() {
	case "esc":
		m.form = nil
		m.input.Blur()
		m.input.SetValue("")
		m.input.EchoMode = textinput.EchoNormal
		return nil
	case "enter":
		s := f.Steps[f.step]
		answer := strings.TrimSpace(m.input.Value())
		if answer == "" && len(s.Choices) > 0 {
			answer = cmp.Or(s.Default, s.Choices[0])
		}
		switch {
		case answer == "":
			m.message = s.Label + " is required"
			return nil
		case len(s.Choices) > 0 && !slices.Contains(s.Choices, answer):
			m.message = fmt.Sprintf("%s: choose one of %s", s.Label, strings.Join(s.Choices, ", "))
			return nil
		}
		f.answers[s.Key] = answer
		f.step++
		return m.askNext()
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return cmd
}

// formText is what the form shows in place of the footer: the note of the step, the last refusal and the question.
func (m *Model) formText() string {
	f := m.form
	var lines []string
	if note := f.Steps[f.step].Note; note != nil {
		lines = append(lines, note(f.answers))
	}
	if m.message != "" {
		lines = append(lines, m.message)
	}
	return strings.Join(append(lines, m.input.View()), "\n")
}
