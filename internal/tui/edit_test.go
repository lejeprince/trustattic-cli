package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

// editing opens the schedule screen on one schedule, with the editor set and its temporary files in a folder of the test.
func editing(t *testing.T, doc string) (*Model, *fake, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("EDITOR", "true")
	m, platform := schedulesScreen(t, withRoute("/project/p/schedule", list(doc)))
	return m, platform, dir
}

// editorFile is the file the editor was opened on; empty when there is none.
func editorFile(t *testing.T, dir string) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "trustattic-schedule-*.yaml"))
	require.NoError(t, err)
	if len(files) == 0 {
		return ""
	}
	require.Len(t, files, 1)
	return files[0]
}

// saveAs is the person saving the editor with the text, and closing it.
func saveAs(t *testing.T, m *Model, dir string, change func(text string) string) {
	t.Helper()
	path := editorFile(t, dir)
	require.NotEmpty(t, path, "the editor was opened on a file")
	text, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte(change(string(text))), 0o600))
	send(m, editorDoneMsg{})
}

func TestYAMLEdit_OpensTheEditorOnTheScheduleAsYAML(t *testing.T) {
	m, _, dir := editing(t, existingDoc)
	require.Contains(t, keysOf(m), "<e> Edit")

	typ(m, "E")

	path := editorFile(t, dir)
	require.NotEmpty(t, path)
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	text, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(text), "name: nightly")
	require.Contains(t, string(text), "future_field:")
	require.Contains(t, string(text), "future_selector: 1")
	require.NotContains(t, string(text), "missing_connection_ids", "what the CLI adds is not part of the schedule")
}

func TestYAMLEdit_ShowsTheDifferenceAndSendsTheWholeScheduleOnYes(t *testing.T) {
	m, platform, dir := editing(t, existingDoc)
	typ(m, "E")

	saveAs(t, m, dir, func(text string) string { return strings.Replace(text, "name: nightly", "name: nightly-v2", 1) })

	require.Regexp(t, `(?m)^│-name: nightly\s*│$`, frame(m))
	require.Regexp(t, `(?m)^│\+name: nightly-v2\s*│$`, frame(m))
	require.Contains(t, footer(m), "nightly")
	require.Empty(t, platform.changes(), "nothing is sent before the answer")
	require.Empty(t, editorFile(t, dir), "the temporary file is gone")

	typ(m, "y")

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "PUT", got[0].Method)
	require.Equal(t, schedulePath+"/"+schedID, got[0].Path)
	require.JSONEq(t, strings.Replace(existingDoc, `"name":"nightly"`, `"name":"nightly-v2"`, 1), got[0].Body)
	require.Contains(t, footer(m), "Done")
	require.Contains(t, title(m), "Schedules", "the diff is closed")
}

func TestYAMLEdit_AnswerNoSendsNothing(t *testing.T) {
	m, platform, dir := editing(t, existingDoc)
	typ(m, "E")
	saveAs(t, m, dir, func(text string) string { return strings.Replace(text, "name: nightly", "name: other", 1) })

	typ(m, "n")

	require.Empty(t, platform.changes())
	require.Contains(t, title(m), "Schedules")
}

func TestYAMLEdit_EmptyListsAndUnknownFieldsSurvive(t *testing.T) {
	doc := `{"id":"` + schedID + `","name":"nightly","cron_expression":"0 2 * * *","status":"ENABLED","future_field":null,` +
		`"selector":` + `{"connection_ids":[],"provider_regions":[],"regions":[],"resource_ids":[],"resource_types":[],"tags":[]}` + `,"settings":{"backup":{"retention":{"days":30}},"future":[1,2.5,{"a":[]}]},"next_run":"2026-12-27T02:00:00Z"}`
	m, platform, dir := editing(t, doc)
	typ(m, "E")

	saveAs(t, m, dir, func(text string) string {
		require.Contains(t, text, "tags: []")
		return strings.Replace(text, "name: nightly", "name: renamed", 1)
	})
	typ(m, "y")

	got := platform.changes()
	require.Len(t, got, 1)
	require.JSONEq(t, strings.Replace(doc, `"name":"nightly"`, `"name":"renamed"`, 1), got[0].Body)
}

func TestYAMLEdit_NothingChangedSendsNothing(t *testing.T) {
	m, platform, dir := editing(t, existingDoc)
	typ(m, "E")

	saveAs(t, m, dir, func(text string) string { return text })

	require.Contains(t, footer(m), "no changes")
	require.Empty(t, platform.changes())
	require.Empty(t, editorFile(t, dir))
}

func TestYAMLEdit_AScheduleChangedMeanwhileSendsNothing(t *testing.T) {
	m, platform, dir := editing(t, existingDoc)
	typ(m, "E")
	saveAs(t, m, dir, func(text string) string { return strings.Replace(text, "name: nightly", "name: mine", 1) })
	platform.mu.Lock()
	platform.routes["/project/p/schedule"] = list(strings.Replace(existingDoc, `"name":"nightly"`, `"name":"theirs"`, 1))
	platform.mu.Unlock()

	typ(m, "y")

	require.Empty(t, platform.changes())
	require.Contains(t, footer(m), "changed")
	require.Contains(t, footer(m), "nothing was sent")

	typ(m, "E")
	text, err := os.ReadFile(editorFile(t, dir))
	require.NoError(t, err)
	require.Contains(t, string(text), "name: theirs", "opening it again starts from the new version")
}

func TestYAMLEdit_ARunMeanwhileIsNotAChange(t *testing.T) {
	m, platform, dir := editing(t, existingDoc)
	typ(m, "E")
	saveAs(t, m, dir, func(text string) string { return strings.Replace(text, "name: nightly", "name: mine", 1) })
	platform.mu.Lock()
	platform.routes["/project/p/schedule"] = list(strings.Replace(existingDoc, `"next_run":"2026-12-27T02:00:00Z"`, `"next_run":"2026-12-28T02:00:00Z","last_run":"2026-12-27T02:00:00Z"`, 1))
	platform.mu.Unlock()

	typ(m, "y")

	require.Len(t, platform.changes(), 1, "the schedule ran, nobody else edited it")
}

func TestYAMLEdit_APausedScheduleIsNotEditable(t *testing.T) {
	m, platform, dir := editing(t, strings.Replace(existingDoc, `"ENABLED"`, `"DISABLED"`, 1))

	typ(m, "E")

	require.Contains(t, footer(m), "paused")
	require.Contains(t, footer(m), "resume")
	require.Empty(t, editorFile(t, dir))
	require.Empty(t, platform.changes())
}

func TestYAMLEdit_InvalidYAMLSendsNothing(t *testing.T) {
	m, platform, dir := editing(t, existingDoc)
	typ(m, "E")

	saveAs(t, m, dir, func(string) string { return "name: [unclosed" })

	require.Contains(t, footer(m), "not valid YAML")
	require.Empty(t, platform.changes())
	require.Empty(t, editorFile(t, dir))
}

func TestYAMLEdit_NeedsAnEditor(t *testing.T) {
	m, platform, dir := editing(t, existingDoc)
	t.Setenv("EDITOR", "")

	typ(m, "E")

	require.Contains(t, footer(m), "$EDITOR")
	require.Empty(t, editorFile(t, dir))
	require.Empty(t, platform.changes())
}

func TestYAMLEdit_AnEditorOfOnlyBlanksIsNoEditor(t *testing.T) {
	m, platform, dir := editing(t, existingDoc)
	t.Setenv("EDITOR", "  ")

	typ(m, "E")

	require.Contains(t, footer(m), "$EDITOR")
	require.Empty(t, editorFile(t, dir))
	require.Empty(t, platform.changes())
}

func TestYAMLEdit_ReadOnlyAndPermission(t *testing.T) {
	t.Run("read-only", func(t *testing.T) {
		t.Setenv("TRUSTATTIC_READONLY", "1")
		m, platform, dir := editing(t, existingDoc)

		typ(m, "E")

		require.Contains(t, footer(m), "read-only")
		require.Empty(t, editorFile(t, dir))
		require.Empty(t, platform.changes())
	})
	t.Run("without schedule/manage", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("TMPDIR", dir)
		t.Setenv("EDITOR", "true")
		m, _ := schedulesScreen(t, func(f *fake) {
			f.routes["/account"] = list(strings.Replace(accountRow(meID, "Jane", "jane@example.com"), `,"schedule/manage"`, "", 1))
		})

		typ(m, "E")

		require.Contains(t, footer(m), "schedule/manage")
		require.Empty(t, editorFile(t, dir))
	})
}

func TestYAMLEdit_TheSentScheduleIsTheEditedOne(t *testing.T) {
	m, platform, dir := editing(t, existingDoc)
	typ(m, "E")
	saveAs(t, m, dir, func(text string) string { return strings.Replace(text, "days: 30", "days: 14", 1) })
	typ(m, "y")

	var sent map[string]any
	require.NoError(t, json.Unmarshal([]byte(platform.changes()[0].Body), &sent))
	retention := sent["settings"].(map[string]any)["backup"].(map[string]any)["retention"].(map[string]any)
	require.EqualValues(t, 14, retention["days"])
	require.EqualValues(t, 7, retention["amount"])
}

func TestYAMLEdit_ADateTypedWithoutQuotesStaysText(t *testing.T) {
	m, platform, dir := editing(t, existingDoc)
	typ(m, "E")
	saveAs(t, m, dir, func(text string) string { return strings.Replace(text, "name: nightly", "name: 2026-12-27", 1) })

	typ(m, "y")

	require.Contains(t, platform.changes()[0].Body, `"name":"2026-12-27"`)
}

func TestYAMLEdit_EveryLineOfALongDiffIsShownWhileTheQuestionIsAsked(t *testing.T) {
	m, _, dir := editing(t, existingDoc)
	typ(m, "E")
	saveAs(t, m, dir, func(text string) string {
		for i := range 60 {
			text += fmt.Sprintf("note_%02d: x\n", i)
		}
		return text
	})

	shown := map[string]bool{}
	for range 10 {
		for _, line := range strings.Split(frame(m), "\n") {
			shown[strings.Trim(line, "│ ")] = true
		}
		press(m, tea.KeyPgDown)
	}

	for i := range 60 {
		require.True(t, shown[fmt.Sprintf("+note_%02d: x", i)], "line %d of the diff was never shown", i)
	}
}

func TestYAMLEdit_AnAliasIsRefusedAndSendsNothing(t *testing.T) {
	for name, doc := range map[string]string{
		"a cycle":  "name: &a [*a]\n",
		"an alias": "name: &a nightly\nother: *a\n",
	} {
		t.Run(name, func(t *testing.T) {
			m, platform, dir := editing(t, existingDoc)
			typ(m, "E")

			saveAs(t, m, dir, func(string) string { return doc })

			require.Contains(t, footer(m), "aliases are not supported")
			require.Empty(t, platform.changes())
			require.Empty(t, editorFile(t, dir))
		})
	}
}
