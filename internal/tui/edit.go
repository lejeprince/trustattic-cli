package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/aymanbagabas/go-udiff"
	jsonpatch "github.com/evanphx/json-patch/v5"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

// YAMLEdit is how a screen edits the row under the cursor as a YAML document in $EDITOR: E opens it, the difference is shown and asked about, and what was read is read again before it is sent.
type YAMLEdit struct {
	// Noun is what the row is, as the question says it.
	Noun   string
	Action action.Action
	// Read returns the whole row as the API gives it now, as JSON.
	Read func(ctx context.Context, project string, r Row) ([]byte, error)
	// Send replaces the row with edited, unless it is no longer original.
	Send func(ctx context.Context, project string, r Row, original, edited []byte) error
}

// editState is the document that is open in the editor.
type editState struct {
	edit *YAMLEdit
	row  Row
	path string
	// original is the JSON that was read; text is the YAML the editor was given.
	original []byte
	text     string
}

// editReadMsg is the row, read for the editor.
type editReadMsg struct {
	project  string
	edit     *YAMLEdit
	row      Row
	original []byte
	err      error
}

// editorDoneMsg is the end of the editor.
type editorDoneMsg struct{ err error }

// onEditKey handles E on a screen that edits as YAML; ok is false when the key is not for it.
func (m *Model) onEditKey(key string) (cmd tea.Cmd, ok bool) {
	edit, s := m.screen.view.Edit, &m.screen
	if edit == nil || key != "E" {
		return nil, false
	}
	rows := m.visible()
	switch {
	case s.cursor >= len(rows):
	case cli.ReadOnly():
		m.message = "read-only mode: nothing can be changed"
	case !m.permitted(edit.Action):
		m.message = "needs permission " + edit.Action.Permission
	case len(strings.Fields(os.Getenv("EDITOR"))) == 0:
		m.message = "set $EDITOR to edit a " + edit.Noun
	default:
		project, row := m.project, rows[s.cursor]
		return func() tea.Msg {
			original, err := edit.Read(context.Background(), project, row)
			return editReadMsg{project: project, edit: edit, row: row, original: original, err: err}
		}, true
	}
	return nil, true
}

// onEditRead writes the row to a private file and opens the editor on it.
func (m *Model) onEditRead(msg editReadMsg) tea.Cmd {
	if msg.project != m.project {
		m.message = "In project " + clean(msg.project) + ": the " + msg.edit.Noun + " was not opened, the project changed"
		return nil
	}
	if errors.Is(msg.err, action.ErrSchedulePaused) {
		m.message = "A paused " + msg.edit.Noun + " cannot be edited: resume it first"
		return nil
	}
	if msg.err != nil {
		m.message = msg.err.Error()
		return nil
	}
	doc, err := action.JSONToYAML(msg.original)
	if err != nil {
		m.message = err.Error()
		return nil
	}
	file, err := os.CreateTemp("", "trustattic-"+msg.edit.Noun+"-*.yaml")
	if err != nil {
		m.message = "could not open the editor: " + err.Error()
		return nil
	}
	_, err = file.Write(doc)
	if closed := file.Close(); err == nil {
		err = closed
	}
	if err != nil {
		_ = os.Remove(file.Name())
		m.message = "could not open the editor: " + err.Error()
		return nil
	}

	words := strings.Fields(os.Getenv("EDITOR"))
	m.editing = &editState{edit: msg.edit, row: msg.row, path: file.Name(), original: msg.original, text: string(doc)}
	return tea.ExecProcess(exec.Command(words[0], append(words[1:], file.Name())...), func(err error) tea.Msg { return editorDoneMsg{err} })
}

// onEditorDone reads what the person saved and asks about sending it.
func (m *Model) onEditorDone(msg editorDoneMsg) {
	e := m.editing
	if e == nil {
		return
	}
	m.editing = nil
	saved, err := os.ReadFile(e.path)
	if removed := os.Remove(e.path); err == nil {
		err = removed
	}
	if msg.err != nil {
		m.message = "the editor failed, nothing was sent: " + msg.err.Error()
		return
	}
	if err != nil {
		m.message = "could not read what was saved, nothing was sent: " + err.Error()
		return
	}
	edited, err := action.YAMLToJSON(saved)
	if err != nil {
		m.message = fmt.Sprintf("not valid YAML, nothing was sent: %v", err)
		return
	}
	if jsonpatch.Equal(edited, e.original) {
		m.message = "no changes"
		return
	}

	m.showText("Changes to the "+e.edit.Noun, cleanLines(udiff.Unified("before", "after", e.text, string(saved))))
	m.pending = &pending{
		row:       e.row,
		closeText: true,
		act: RowAction{
			Key: "E", Label: "save", Noun: e.edit.Noun, Action: e.edit.Action, Changes: true,
			Run: func(ctx context.Context, project string, r Row, _ []string) (string, error) {
				return "", e.edit.Send(ctx, project, r, e.original, edited)
			},
		},
	}
}
