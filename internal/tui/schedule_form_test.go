package tui

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

const (
	schedulePath = "/project/shop/schedule"
	emptyLists   = `{"connection_ids":[],"provider_regions":[],"regions":[],"resource_ids":[],"resource_types":[],"tags":[]}`
	existingDoc  = `{"id":"` + schedID + `","name":"nightly","cron_expression":"0 2 * * *","status":"ENABLED","future_field":{"x":true},` +
		`"selector":{"connection_ids":["` + connID + `"],"regions":["europe-west"],"future_selector":1},` +
		`"settings":{"future_settings":true,"backup":{"backup_type":[{"resource_type":"disk","backup_type":"snapshot"}],"retention":{"days":30,"amount":7}}},` +
		`"next_run":"2026-12-27T02:00:00Z"}`
)

// answer types the text at the step of the form and presses Enter.
func answer(m *Model, s string) {
	typ(m, s)
	press(m, tea.KeyEnter)
}

// skip accepts the steps as they are.
func skip(m *Model, steps int) {
	for range steps {
		press(m, tea.KeyEnter)
	}
}

func schedulesScreen(t *testing.T, setup func(*fake)) (*Model, *fake) {
	t.Helper()
	if setup == nil {
		setup = func(*fake) {}
	}
	m, platform := startAppWith(t, "shop", setup)
	goTo(m, "schedules")
	return m, platform
}

func TestScheduleForm_CreateWalksThroughTheFieldsAndPosts(t *testing.T) {
	m, platform := schedulesScreen(t, withRoute("/project/p/resource", `{"data":[],"meta":{"total":42}}`))
	require.Contains(t, keysOf(m), "<n> New")

	typ(m, "n")
	require.Contains(t, frame(m), "New schedule")
	require.Contains(t, frame(m), "Name")
	answer(m, "nightly")
	require.Contains(t, frame(m), "Connection")
	answer(m, connID)
	require.Contains(t, frame(m), "Matches 42 resources")
	require.Contains(t, frame(m), "Regions")
	answer(m, "europe-west, europe-north")
	require.Contains(t, frame(m), "Provider regions")
	answer(m, "eu-west-1")
	require.Contains(t, frame(m), "Resource types")
	answer(m, "database")
	require.Contains(t, frame(m), "Tags")
	answer(m, "env:prod")
	require.Contains(t, frame(m), "Resource ids")
	answer(m, resID)
	require.Contains(t, frame(m), "Frequency")
	require.Contains(t, frame(m), "hourly")
	require.Empty(t, platform.changes(), "nothing is sent before the last step")

	answer(m, "0 3 * * *")
	require.Len(t, regexp.MustCompile(`\d{4}-\d{2}-\d{2} 03:00`).FindAllString(frame(m), -1), 3, "the next three runs")
	require.Contains(t, frame(m), "Backup types")
	answer(m, "database=db_snapshot disk=snapshot")
	require.Contains(t, frame(m), "Retention days")
	answer(m, "30")
	require.Contains(t, frame(m), "Retention amount")
	require.Empty(t, platform.changes())
	answer(m, "7")

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "POST", got[0].Method)
	require.Equal(t, schedulePath, got[0].Path)
	require.JSONEq(t, `{"name":"nightly","cron_expression":"0 3 * * *",
		"selector":{"connection_ids":["`+connID+`"],"regions":["europe-west","europe-north"],"provider_regions":["eu-west-1"],"resource_types":["database"],"tags":["env:prod"],"resource_ids":["`+resID+`"]},
		"settings":{"backup":{"backup_type":[{"resource_type":"database","backup_type":"db_snapshot"},{"resource_type":"disk","backup_type":"snapshot"}],"retention":{"days":30,"amount":7}}}}`, got[0].Body)
	require.NotContains(t, frame(m), "New schedule", "the form is closed")
	require.True(t, platform.has("/project/shop/resource", "resource_type", "database"), "the count asked for the chosen type")
}

func TestScheduleForm_PresetsAreFrequencies(t *testing.T) {
	m, platform := schedulesScreen(t, nil)
	typ(m, "n")
	answer(m, "x")
	skip(m, 4)
	answer(m, "t")
	skip(m, 1)
	answer(m, "weekly")
	require.Len(t, regexp.MustCompile(`\d{4}-\d{2}-\d{2} 00:00`).FindAllString(frame(m), -1), 3)
	answer(m, "disk=snapshot")
	skip(m, 2)

	got := platform.changes()
	require.Len(t, got, 1)
	require.Contains(t, got[0].Body, `"cron_expression":"0 0 * * 0"`)
}

func TestScheduleForm_WholeProjectIsExplicitAndConfirmed(t *testing.T) {
	fill := func(m *Model) {
		typ(m, "n")
		answer(m, "all")
		skip(m, 6)
	}

	t.Run("an empty selector asks, and anything but yes stays", func(t *testing.T) {
		m, platform := schedulesScreen(t, nil)
		fill(m)
		require.Contains(t, frame(m), "every resource of the project")

		press(m, tea.KeyEnter)
		answer(m, "no")
		require.Contains(t, frame(m), "every resource of the project", "the form did not move on")
		require.Empty(t, platform.changes())

		press(m, tea.KeyEscape)
		require.NotContains(t, frame(m), "New schedule")
		require.Empty(t, platform.changes())
	})
	t.Run("yes goes on, and every list is sent, empty", func(t *testing.T) {
		m, platform := schedulesScreen(t, nil)
		fill(m)
		answer(m, "yes")
		require.Contains(t, frame(m), "Frequency")
		answer(m, "daily")
		answer(m, "disk=snapshot")
		skip(m, 2)

		got := platform.changes()
		require.Len(t, got, 1)
		require.JSONEq(t, `{"name":"all","cron_expression":"0 0 * * *","selector":`+emptyLists+`,"settings":{"backup":{"backup_type":[{"resource_type":"disk","backup_type":"snapshot"}]}}}`, got[0].Body)
	})
	t.Run("a chosen selector does not ask", func(t *testing.T) {
		m, _ := schedulesScreen(t, nil)
		typ(m, "n")
		skip(m, 1)
		answer(m, connID)
		skip(m, 5)
		require.NotContains(t, frame(m), "every resource")
		require.Contains(t, frame(m), "Frequency")
	})
}

func TestScheduleForm_EscCancelsAndUpGoesBack(t *testing.T) {
	m, platform := schedulesScreen(t, nil)
	typ(m, "n")
	answer(m, "keep-me")
	require.Contains(t, frame(m), "Connection")

	press(m, tea.KeyUp)
	require.Contains(t, frame(m), "Name")
	require.Contains(t, frame(m), "keep-me", "the answer is still there")

	press(m, tea.KeyEscape)
	require.NotContains(t, frame(m), "New schedule")
	require.Empty(t, platform.changes())
}

func TestScheduleForm_ASubmitThatFailsKeepsTheAnswers(t *testing.T) {
	m, platform := schedulesScreen(t, func(f *fake) { f.failing["POST "+schedulePath] = 400 })
	typ(m, "n")
	answer(m, "x")
	answer(m, connID)
	skip(m, 5)
	answer(m, "daily")
	answer(m, "disk=snapshot")
	skip(m, 2)

	require.Len(t, platform.changes(), 1)
	require.Contains(t, frame(m), "Retention amount", "the form stays on its last step")
	require.Contains(t, frame(m), "400")
}

func TestScheduleForm_ReadOnlyAndPermission(t *testing.T) {
	t.Run("read-only mode refuses before any form opens", func(t *testing.T) {
		t.Setenv("TRUSTATTIC_READONLY", "1")
		m, platform := schedulesScreen(t, nil)
		typ(m, "n")
		require.Contains(t, footer(m), "read-only")
		typ(m, "e")
		require.Contains(t, footer(m), "read-only")
		require.NotContains(t, frame(m), "New schedule")
		require.NotContains(t, frame(m), "Edit schedule")
		require.Empty(t, platform.changes())
	})
	t.Run("without schedule/manage the keys are not offered", func(t *testing.T) {
		m, _ := schedulesScreen(t, withRoute("/account", list(strings.Replace(accountRow(meID, "Jane", "jane@example.com"), `,"schedule/manage"`, "", 1))))
		require.NotContains(t, keysOf(m), "<n> New")
		typ(m, "n")
		require.Contains(t, footer(m), "schedule/manage")
	})
}

func TestScheduleForm_EscWhileSendingDoesNotLoseTheAnswer(t *testing.T) {
	m, platform := schedulesScreen(t, nil)
	typ(m, "n")
	answer(m, "x")
	answer(m, connID)
	skip(m, 5)
	answer(m, "daily")
	answer(m, "disk=snapshot")
	skip(m, 1)
	typ(m, "7")
	_, send := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	press(m, tea.KeyEscape)
	require.Contains(t, frame(m), "Retention amount", "the form stays open while the request is out")

	settle(m, send)
	require.Len(t, platform.changes(), 1)
	require.NotContains(t, frame(m), "Retention amount")
	require.Contains(t, footer(m), "Done: created schedule")
}

func TestScheduleForm_APastedIdFillsTheStep(t *testing.T) {
	m, platform := schedulesScreen(t, nil)
	typ(m, "n")
	answer(m, "nightly")
	send(m, tea.PasteMsg{Content: connID})
	require.Contains(t, frame(m), connID, "the pasted id is in the input")
	press(m, tea.KeyEnter)
	skip(m, 5)
	answer(m, "daily")
	answer(m, "disk=snapshot")
	skip(m, 2)

	got := platform.changes()
	require.Len(t, got, 1)
	require.Contains(t, got[0].Body, `"connection_ids":["`+connID+`"]`)
}
