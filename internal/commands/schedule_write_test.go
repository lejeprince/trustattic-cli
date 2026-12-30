package commands_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/trustattic/trustattic-cli/internal/cli"
)

const (
	emptySelector = `{"connection_ids":[],"provider_regions":[],"regions":[],"resource_ids":[],"resource_types":[],"tags":[]}`
	createdDoc    = `{"id":"` + id1 + `","name":"nightly","cron_expression":"0 0 * * *","status":"ENABLED","selector":{},"settings":{}}`
)

var createRoute = map[string]answer{"POST /project/acme/schedule": {201, createdDoc}}

func TestScheduleCreate_FlagsMakeTheBody(t *testing.T) {
	calls := writable(t, createRoute)

	out, err := execute(t, "schedule", "create", "--project", "acme", "--yes", "-o", "json",
		"--name", "nightly", "--preset", "daily", "--connection", id2, "--region", "europe-west", "--region", "europe-north",
		"--provider-region", "eu-west-1", "--resource-type", "database", "--tag", "env:prod", "--resource-id", id3,
		"--backup-type", "database=db_snapshot", "--backup-type", "disk=snapshot", "--retention-days", "30", "--retention-amount", "7")

	require.NoError(t, err)
	got := changes(*calls)
	require.Len(t, got, 1)
	require.JSONEq(t, `{"name":"nightly","cron_expression":"0 0 * * *",
		"selector":{"connection_ids":["`+id2+`"],"regions":["europe-west","europe-north"],"provider_regions":["eu-west-1"],"resource_types":["database"],"tags":["env:prod"],"resource_ids":["`+id3+`"]},
		"settings":{"backup":{"backup_type":[{"resource_type":"database","backup_type":"db_snapshot"},{"resource_type":"disk","backup_type":"snapshot"}],"retention":{"days":30,"amount":7}}}}`, got[0].Body)
	require.Contains(t, out, id1, "the schedule the API made is printed, so a script can read its id")
}

func TestScheduleCreate_CronAndPreset(t *testing.T) {
	calls := writable(t, createRoute)
	_, err := execute(t, "schedule", "create", "--project", "acme", "--yes", "--cron", "15 3 * * 1", "--tag", "a")
	require.NoError(t, err)
	require.Contains(t, changes(*calls)[0].Body, `"cron_expression":"15 3 * * 1"`)

	for name, args := range map[string][]string{
		"both":                         {"--cron", "0 1 * * *", "--preset", "daily"},
		"a preset that does not exist": {"--preset", "yearly"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := writable(t, createRoute)
			_, err := execute(t, append([]string{"schedule", "create", "--project", "acme", "--yes", "--tag", "a"}, args...)...)
			require.Equal(t, 2, cli.ExitCode(err))
			require.Empty(t, *calls)
		})
	}
}

func TestScheduleCreate_WholeProjectIsExplicitAndConfirmed(t *testing.T) {
	base := []string{"schedule", "create", "--project", "acme", "--preset", "daily", "--backup-type", "disk=snapshot"}

	t.Run("no selector at all is a usage error, nothing is sent", func(t *testing.T) {
		calls := writable(t, createRoute)
		_, err := execute(t, append(base, "--yes")...)
		require.Equal(t, 2, cli.ExitCode(err))
		require.Contains(t, err.Error(), "--all-resources")
		require.Empty(t, *calls)
	})
	t.Run("--all-resources sends every list, empty", func(t *testing.T) {
		calls := writable(t, createRoute)
		_, err := execute(t, append(base, "--all-resources", "--yes")...)
		require.NoError(t, err)
		require.JSONEq(t, `{"cron_expression":"0 0 * * *","selector":`+emptySelector+`,"settings":{"backup":{"backup_type":[{"resource_type":"disk","backup_type":"snapshot"}]}}}`, changes(*calls)[0].Body)
	})
	t.Run("it asks, and says the whole project is backed up", func(t *testing.T) {
		calls := writable(t, createRoute)
		_, errOut, err := run(t, context.Background(), strings.NewReader("n\n"), append(base, "--all-resources")...)
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, *calls)
		require.Contains(t, errOut, "every resource of the project")

		calls = writable(t, createRoute)
		_, _, err = run(t, context.Background(), strings.NewReader("y\n"), append(base, "--all-resources")...)
		require.NoError(t, err)
		require.Len(t, changes(*calls), 1)
	})
	t.Run("--all-resources with a selector flag is a usage error", func(t *testing.T) {
		calls := writable(t, createRoute)
		_, err := execute(t, append(base, "--all-resources", "--tag", "a", "--yes")...)
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, *calls)
	})
}

func TestScheduleCreate_ConfirmationShowsTheNextRuns(t *testing.T) {
	args := []string{"schedule", "create", "--project", "acme", "--cron", "0 2 * * *", "--tag", "a"}

	calls := writable(t, createRoute)
	_, errOut, err := run(t, context.Background(), strings.NewReader("y\n"), args...)
	require.NoError(t, err)
	require.Len(t, changes(*calls), 1)
	require.Contains(t, errOut, "Next runs")
	require.Equal(t, 3, strings.Count(errOut, "02:00"), "the next three runs")

	calls = writable(t, createRoute)
	_, _, err = run(t, context.Background(), noTerminal(t), args...)
	require.Equal(t, 2, cli.ExitCode(err))
	require.Contains(t, err.Error(), "--yes")
	require.Empty(t, *calls)

	calls = writable(t, createRoute)
	_, _, err = run(t, context.Background(), strings.NewReader("y\n"), "schedule", "create", "--project", "acme", "--cron", "every day", "--tag", "a")
	require.Equal(t, 2, cli.ExitCode(err), "a cron that cannot be read has no next runs")
	require.Empty(t, *calls)
}

func TestScheduleCreate_File(t *testing.T) {
	body := `{"cron_expression":"0 1 * * *","selector":{"tags":["a"],"future":1},"settings":{"backup":{"backup_type":[{"resource_type":"disk","backup_type":"snapshot"}]}}}`
	dir := t.TempDir()
	jsonFile := filepath.Join(dir, "s.json")
	require.NoError(t, os.WriteFile(jsonFile, []byte(body), 0o600))
	yamlFile := filepath.Join(dir, "s.yaml")
	require.NoError(t, os.WriteFile(yamlFile, []byte("cron_expression: 0 1 * * *\nselector:\n  tags: [a]\n  future: 1\nsettings:\n  backup:\n    backup_type:\n      - {resource_type: disk, backup_type: snapshot}\n"), 0o600))

	for name, file := range map[string]string{"JSON": jsonFile, "YAML": yamlFile} {
		t.Run(name, func(t *testing.T) {
			calls := writable(t, createRoute)
			_, err := execute(t, "schedule", "create", "--project", "acme", "--yes", "--file", file)
			require.NoError(t, err)
			require.JSONEq(t, body, changes(*calls)[0].Body)
		})
	}
	t.Run("standard input", func(t *testing.T) {
		calls := writable(t, createRoute)
		_, _, err := run(t, context.Background(), strings.NewReader(body), "schedule", "create", "--project", "acme", "--yes", "--file", "-")
		require.NoError(t, err)
		require.JSONEq(t, body, changes(*calls)[0].Body)
	})
	t.Run("a file and flags together are a usage error", func(t *testing.T) {
		calls := writable(t, createRoute)
		_, err := execute(t, "schedule", "create", "--project", "acme", "--yes", "--file", jsonFile, "--name", "x")
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, *calls)
	})
	t.Run("a file that is not there", func(t *testing.T) {
		calls := writable(t, createRoute)
		_, err := execute(t, "schedule", "create", "--project", "acme", "--yes", "--file", filepath.Join(dir, "none.json"))
		require.Error(t, err)
		require.Empty(t, *calls)
	})
}

func updateRoutes(doc string) map[string]answer {
	return map[string]answer{
		"GET /project/acme/schedule":        {200, envelope(doc)},
		"GET /project/acme/connection":      {200, envelope()},
		"PUT /project/acme/schedule/" + id1: {202, doc},
	}
}

func TestScheduleUpdate_FlagsKeepWhatTheCLIDoesNotKnow(t *testing.T) {
	calls := writable(t, updateRoutes(scheduleDoc))

	_, err := execute(t, "schedule", "update", id1, "--project", "acme", "--yes", "--name", "weekly", "--preset", "weekly", "--region", "europe-west")

	require.NoError(t, err)
	got := changes(*calls)
	require.Len(t, got, 1)
	require.JSONEq(t, `{"id":"`+id1+`","name":"weekly","cron_expression":"0 0 * * 0","status":"ENABLED",
		"selector":{"connection_ids":["`+id2+`"],"regions":["europe-west"]},"settings":{"future":{"a":[1,2]}},
		"next_run":"2026-12-27T02:00:00Z","future_field":{"x":true}}`, got[0].Body, "the schedule is sent back as the API gave it, with only the given fields changed")
}

func TestScheduleUpdate_NeedsConfirmation(t *testing.T) {
	args := []string{"schedule", "update", id1, "--project", "acme", "--name", "x"}

	calls := writable(t, updateRoutes(scheduleDoc))
	_, _, err := run(t, context.Background(), noTerminal(t), args...)
	require.Equal(t, 2, cli.ExitCode(err))
	require.Empty(t, changes(*calls))

	calls = writable(t, updateRoutes(scheduleDoc))
	_, _, err = run(t, context.Background(), strings.NewReader("y\n"), args...)
	require.NoError(t, err)
	require.Len(t, changes(*calls), 1)
}

func TestScheduleUpdate_PausedScheduleIsNotEdited(t *testing.T) {
	paused := strings.Replace(scheduleDoc, `"ENABLED"`, `"DISABLED"`, 1)
	calls := writable(t, updateRoutes(paused))

	_, err := execute(t, "schedule", "update", id1, "--project", "acme", "--yes", "--name", "x")

	require.Error(t, err)
	require.Contains(t, err.Error(), "paused")
	require.Contains(t, err.Error(), "trustattic schedule resume "+id1, "the refusal says what to do first")
	require.Empty(t, changes(*calls), "it is not resumed behind the person's back")
}

func TestScheduleUpdate_FileIsAMergePatch(t *testing.T) {
	file := filepath.Join(t.TempDir(), "patch.yaml")
	require.NoError(t, os.WriteFile(file, []byte("name: renamed\nfuture_field: null\n"), 0o600))
	calls := writable(t, updateRoutes(scheduleDoc))

	_, err := execute(t, "schedule", "update", id1, "--project", "acme", "--yes", "--file", file)

	require.NoError(t, err)
	body := changes(*calls)[0].Body
	require.Contains(t, body, `"name":"renamed"`)
	require.NotContains(t, body, "future_field", "null removes a field")
	require.Contains(t, body, `"future":{"a":[1,2]}`, "what the file leaves out stays")
}

func TestScheduleWrites_ReadOnlyStopsBeforeAnyRequest(t *testing.T) {
	t.Setenv("TRUSTATTIC_READONLY", "1")
	calls := writable(t, map[string]answer{})

	for _, args := range [][]string{
		{"schedule", "create", "--project", "acme", "--yes", "--tag", "a"},
		{"schedule", "update", id1, "--project", "acme", "--yes", "--name", "x"},
	} {
		_, err := execute(t, args...)
		require.Equal(t, 2, cli.ExitCode(err), args)
		require.Contains(t, err.Error(), "read-only")
	}
	require.Empty(t, *calls)
}

func TestScheduleUpdate_NothingToChangeIsAUsageError(t *testing.T) {
	calls := writable(t, updateRoutes(scheduleDoc))

	_, err := execute(t, "schedule", "update", id1, "--project", "acme", "--yes")

	require.Equal(t, 2, cli.ExitCode(err))
	require.Contains(t, err.Error(), "nothing to change")
	require.Empty(t, *calls)
}

func TestScheduleCreate_CopyAndExport(t *testing.T) {
	calls := writable(t, createRoute)
	_, err := execute(t, "schedule", "create", "--project", "acme", "--yes", "--tag", "a", "--copy-region", "eu-central-1", "--export-bucket", "dumps")
	require.NoError(t, err)
	require.JSONEq(t, `{"selector":{"tags":["a"]},"settings":{"transfer":{"region":"eu-central-1","database_dump":{"object_storage":{"bucket":"dumps"}}}}}`, changes(*calls)[0].Body)

	calls = writable(t, createRoute)
	_, err = execute(t, "schedule", "create", "--project", "acme", "--yes", "--tag", "a", "--copy-region", "", "--export-bucket", "")
	require.NoError(t, err)
	require.JSONEq(t, `{"selector":{"tags":["a"]}}`, changes(*calls)[0].Body, "a new schedule has nothing to remove")
}

func TestScheduleCreate_ConfirmationNamesTheCopy(t *testing.T) {
	writable(t, createRoute)
	_, errOut, err := run(t, context.Background(), strings.NewReader("y\n"), "schedule", "create", "--project", "acme", "--tag", "a", "--copy-region", "eu-central-1", "--export-bucket", "dumps")
	require.NoError(t, err)
	require.Contains(t, errOut, "copied to eu-central-1")
	require.Contains(t, errOut, "exported to the bucket dumps")
	require.Contains(t, errOut, "costs money")
}

func TestScheduleUpdate_CopyAndExportAreRemovedByAnEmptyValue(t *testing.T) {
	doc := strings.Replace(scheduleDoc, `"settings":{`, `"settings":{"transfer":{"region":"eu-central-1","vault":"v","database_dump":{"object_storage":{"bucket":"dumps"}}},`, 1)
	require.NotEqual(t, scheduleDoc, doc)

	calls := writable(t, updateRoutes(doc))
	_, err := execute(t, "schedule", "update", id1, "--project", "acme", "--yes", "--copy-region", "")
	require.NoError(t, err)
	body := changes(*calls)[0].Body
	require.Contains(t, body, `"transfer":{"database_dump":{"object_storage":{"bucket":"dumps"}}}`, "the vault goes with the region it needs, the export stays")

	calls = writable(t, updateRoutes(doc))
	_, err = execute(t, "schedule", "update", id1, "--project", "acme", "--yes", "--export-bucket", "", "--copy-region", "eu-west-3")
	require.NoError(t, err)
	body = changes(*calls)[0].Body
	require.Contains(t, body, `"region":"eu-west-3"`)
	require.Contains(t, body, `"vault":"v"`)
	require.NotContains(t, body, "database_dump")
}

func TestScheduleWrites_CopyFlagsDoNotGoWithAFile(t *testing.T) {
	calls := writable(t, createRoute)
	_, err := execute(t, "schedule", "create", "--project", "acme", "--yes", "--file", "x.json", "--copy-region", "eu-central-1")
	require.Equal(t, 2, cli.ExitCode(err))
	require.Contains(t, err.Error(), "--copy-region")
	require.Empty(t, *calls)
}
