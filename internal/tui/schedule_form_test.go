package tui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/action"
)

const (
	schedulePath = "/project/shop/schedule"
	existingDoc  = `{"id":"` + schedID + `","name":"nightly","cron_expression":"0 2 * * *","status":"ENABLED","future_field":{"x":true},` +
		`"selector":{"connection_ids":["` + connID + `"],"regions":["europe-west"],"future_selector":1},` +
		`"settings":{"future_settings":true,"backup":{"backup_type":[{"resource_type":"disk","backup_type":"snapshot"}],"retention":{"days":30,"amount":7}}},` +
		`"next_run":"2026-12-27T02:00:00Z"}`
	// allTypes are the backup types a new schedule is sent with: the first of each resource type.
	allTypes = `[{"resource_type":"compute_instance","backup_type":"image"},{"resource_type":"database","backup_type":"db_snapshot"},{"resource_type":"disk","backup_type":"snapshot"}]`
)

func schedulesScreen(t *testing.T, setup func(*fake)) (*Model, *fake) {
	t.Helper()
	if setup == nil {
		setup = func(*fake) {}
	}
	m, platform := startAppWith(t, "shop", setup)
	goTo(m, "schedules")
	return m, platform
}

// newSchedule opens the form and answers its first page.
func newSchedule(t *testing.T, m *Model, mode string) {
	t.Helper()
	typ(m, "n")
	answer(m, "nightly")
	choose(t, m, mode)
}

func TestScheduleForm_SmartSelectPicksFromLists(t *testing.T) {
	m, platform := schedulesScreen(t, withRoute("POST /project/p/schedule", existingDoc))
	newSchedule(t, m, modeSmart)

	require.Contains(t, frame(m), "Pick at least one filter")
	for _, want := range []string{"Resource types", "Database  (1)", "Connections", "prod-aws · AWS"} {
		require.Contains(t, frame(m), want)
	}
	pick(t, m, "database")
	require.Contains(t, frame(m), "1 resource matches: orders-db", "the match is counted while picking")
	pick(t, m, connID)
	pick(t, m, "eu-west-1")
	require.Contains(t, frame(m), "env (any value)")
	pick(t, m, "env:prod", "team")

	require.Contains(t, title(m), "Frequency")
	choose(t, m, action.RepeatDaily)
	require.Contains(t, frame(m), "Every day at 02:00 UTC")
	answer(m, "03:30")
	require.Contains(t, frame(m), "Every day at 03:30 UTC")
	require.Len(t, regexp.MustCompile(`\d{4}-\d{2}-\d{2} 03:30`).FindAllString(frame(m), -1), 3, "the next three runs")
	answer(m, "30")
	require.Empty(t, platform.changes(), "nothing is sent before the last question")
	answer(m, "7")

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "POST", got[0].Method)
	require.Equal(t, schedulePath, got[0].Path)
	require.JSONEq(t, `{"name":"nightly","cron_expression":"30 3 * * *",
		"selector":{"connection_ids":["`+connID+`"],"regions":[],"provider_regions":["eu-west-1"],"resource_types":["database"],"tags":["env:prod","team"],"resource_ids":[]},
		"settings":{"backup":{"backup_type":`+allTypes+`,"retention":{"days":30,"amount":7}}}}`, got[0].Body)
	require.Nil(t, m.form)
	require.Contains(t, frame(m), "View schedule")
}

func TestScheduleForm_FiltersThatMatchNothingAreRefused(t *testing.T) {
	m, platform := schedulesScreen(t, nil)
	newSchedule(t, m, modeSmart)
	skip(m, 4)
	require.Contains(t, frame(m), "pick at least one filter", "the page does not go on with no filter")

	setRoute(platform, "/project/p/resource", list())
	pick(t, m, "disk")
	require.Contains(t, frame(m), "No resources match these filters")
	skip(m, 3)
	skip(m, 2)
	skip(m, 2)
	require.Contains(t, frame(m), "no resources match the filters")
	require.Empty(t, platform.changes())
}

func TestScheduleForm_SpecificResources(t *testing.T) {
	m, platform := schedulesScreen(t, nil)
	newSchedule(t, m, modeSpecific)
	require.Contains(t, frame(m), "orders-db · Database · prod-aws · eu-west-1")
	enter(m)
	require.Contains(t, frame(m), "pick at least one")
	pick(t, m, resID)
	choose(t, m, action.RepeatWeekly)
	require.Contains(t, frame(m), "Monday to Friday at 02:00 UTC")
	pick(t, m, "2", "3", "4", "5")
	require.Contains(t, frame(m), "Every Monday at 02:00 UTC")
	enter(m)
	answer(m, "")
	require.NotNil(t, m.form)
	enter(m)

	got := platform.changes()
	require.Len(t, got, 1)
	require.JSONEq(t, `{"name":"nightly","cron_expression":"0 2 * * 1",
		"selector":{"connection_ids":[],"regions":[],"provider_regions":[],"resource_types":[],"tags":[],"resource_ids":["`+resID+`"]},
		"settings":{"backup":{"backup_type":`+allTypes+`}}}`, got[0].Body, "no days keep every backup")
}

func TestScheduleForm_EveryFrequency(t *testing.T) {
	for _, c := range []struct {
		repeat string
		fill   func(t *testing.T, m *Model)
		cron   string
	}{
		{action.RepeatHourly, func(t *testing.T, m *Model) { choose(t, m, "6"); answer(m, "15") }, "15 */6 * * *"},
		{action.RepeatMonthly, func(t *testing.T, m *Model) { choose(t, m, "31"); answer(m, "23:00") }, "0 23 31 * *"},
		{customCron, func(t *testing.T, m *Model) {
			answer(m, "every day")
			require.Contains(t, frame(m), "not a cron expression")
			answer(m, "0 2 1 1 *")
		}, "0 2 1 1 *"},
	} {
		t.Run(c.repeat, func(t *testing.T) {
			m, platform := schedulesScreen(t, nil)
			newSchedule(t, m, modeProject)
			choose(t, m, c.repeat)
			c.fill(t, m)
			skip(m, 2)

			got := platform.changes()
			require.Len(t, got, 1)
			require.Contains(t, got[0].Body, `"cron_expression":"`+c.cron+`"`)
			require.Contains(t, got[0].Body, `"days":7`, "a new schedule keeps a week by default")
		})
	}
}

func TestScheduleForm_AWrongTimeIsRefused(t *testing.T) {
	m, _ := schedulesScreen(t, nil)
	newSchedule(t, m, modeProject)
	choose(t, m, action.RepeatDaily)
	answer(m, "25:00")
	require.Contains(t, title(m), "Time")
	require.Contains(t, frame(m), "HH:MM")
}

func TestScheduleForm_AnAmountNeedsDays(t *testing.T) {
	m, platform := schedulesScreen(t, nil)
	newSchedule(t, m, modeProject)
	choose(t, m, action.RepeatDaily)
	enter(m)
	answer(m, "")
	answer(m, "5")
	require.Contains(t, frame(m), "give the days too")
	require.Empty(t, platform.changes())
}

func TestScheduleForm_EditIsFilledInAndKeepsTheRest(t *testing.T) {
	m, platform := schedulesScreen(t, withRoute("/project/p/schedule", list(existingDoc)))
	typ(m, "e")
	require.Contains(t, title(m), "Edit schedule nightly")
	answer(m, "renamed")
	enter(m)
	require.Contains(t, title(m), "Filters", "it chooses by filters")
	require.Contains(t, frame(m), "1 resource matches")
	for m.form != nil && strings.Contains(title(m), "Filters") {
		enter(m)
	}
	require.Contains(t, title(m), "Frequency")
	skip(m, 2)
	require.Contains(t, frame(m), "30", "the days are filled in")
	enter(m)
	answer(m, "")

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "PUT", got[0].Method)
	require.Equal(t, schedulePath+"/"+schedID, got[0].Path)
	for _, want := range []string{`"name":"renamed"`, `"cron_expression":"0 2 * * *"`, `"regions":["europe-west"]`, `"days":30`, `"resource_type":"disk"`, `"resource_type":"database"`} {
		require.Contains(t, got[0].Body, want)
	}
	require.NotContains(t, got[0].Body, `"amount":7`, "the cap is removed")
}

func TestScheduleForm_APausedScheduleSaysResumeFirst(t *testing.T) {
	m, _ := schedulesScreen(t, withRoute("/project/p/schedule", list(strings.Replace(existingDoc, "ENABLED", "DISABLED", 1))))
	typ(m, "e")
	require.Nil(t, m.form)
	require.Contains(t, footer(m), "resume it first")
}

func TestBackupPairs_AnExportKeepsItsOwnTypes(t *testing.T) {
	api, _ := fullAPI(t)
	types, err := readTypes(t.Context(), api)
	require.NoError(t, err)
	one := `"backup":{"backup_type":[{"resource_type":"database","backup_type":"db_snapshot"}]}`
	pairs, err := backupPairs(types, row(t, `{"settings":{`+one+`,"transfer":{"database_dump":{"object_storage":{"bucket":"b"}}}}}`), transfer{bucket: "b"}, nil)
	require.NoError(t, err)
	require.Nil(t, pairs)
	pairs, err = backupPairs(types, row(t, `{"settings":{`+one+`}}`), transfer{}, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"database=db_snapshot", "compute_instance=image", "disk=snapshot"}, pairs)
}

func TestScheduleForm_StartsFromTheSelectedResources(t *testing.T) {
	second := "eeeeeeee-0000-0000-0000-000000000002"
	item := func(id, name string) string {
		return fmt.Sprintf(`{"id":%q,"name":%q,"resource_type":"database","status":"ACTIVE","connection_id":%q,"created_at":"2026-12-01T02:00:00Z"}`, id, name, connID)
	}
	m, platform := startAppWith(t, "shop", withRoute("/project/p/resource", list(item(resID, "a"), item(second, "b"))))
	goTo(m, "resources")
	require.Contains(t, keysOf(m), "<n> New schedule")
	typ(m, "j")
	typ(m, "n")
	answer(m, "only-b")
	enter(m)
	require.Contains(t, frame(m), "1 resource selected")
	enter(m)
	skip(m, 4)

	got := platform.changes()
	require.Len(t, got, 1)
	require.Contains(t, got[0].Body, `"resource_ids":["`+second+`"]`)
}

func TestScheduleForm_NeedsAConnection(t *testing.T) {
	m, _ := schedulesScreen(t, withRoute("/project/p/connection", list()))
	typ(m, "n")
	require.Nil(t, m.form)
	require.Contains(t, footer(m), "add a connection first")
}

func TestScheduleForm_ASubmitThatFailsKeepsTheAnswers(t *testing.T) {
	m, platform := schedulesScreen(t, func(f *fake) { f.failing["POST "+schedulePath] = 400 })
	newSchedule(t, m, modeProject)
	skip(m, 4)

	require.Len(t, platform.changes(), 1)
	require.Contains(t, title(m), "Retention", "the form stays on its last page")
	require.Contains(t, frame(m), "400")
	for range 3 {
		press(m, tea.KeyEscape)
	}
	require.Contains(t, frame(m), "nightly")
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
	newSchedule(t, m, modeProject)
	skip(m, 3)
	save := m.sendForm(m.form.answers())

	press(m, tea.KeyEscape)
	require.Contains(t, frame(m), "Saving", "the form stays open while the request is out")

	settle(m, save)
	require.Len(t, platform.changes(), 1)
	require.Nil(t, m.form)
	require.Contains(t, footer(m), "Done: created schedule")
}
