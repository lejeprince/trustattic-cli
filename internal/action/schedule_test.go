package action_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/client"
)

const (
	resourceA = "aaaaaaaa-0000-0000-0000-000000000001"
	resourceB = "aaaaaaaa-0000-0000-0000-000000000002"
	resourceC = "aaaaaaaa-0000-0000-0000-000000000003"
)

func ptr[T any](v T) *T { return &v }

func TestScheduleFields_WholeProjectSendsEmptyLists(t *testing.T) {
	fields := action.ScheduleFields{Frequency: "daily", WholeProject: true}

	patch, err := fields.Patch()

	require.NoError(t, err)
	require.JSONEq(t, `{"cron_expression":"0 0 * * *","selector":{"connection_ids":[],"provider_regions":[],"regions":[],"resource_ids":[],"resource_types":[],"tags":[]}}`, string(patch),
		"the API rejects a selector with nothing set, so every list is sent, empty")
}

func TestScheduleFields_PatchHasOnlyGivenFields(t *testing.T) {
	t.Run("nothing given is an empty patch", func(t *testing.T) {
		patch, err := action.ScheduleFields{}.Patch()
		require.NoError(t, err)
		require.JSONEq(t, `{}`, string(patch))
	})
	t.Run("a list that is given replaces that list only", func(t *testing.T) {
		patch, err := action.ScheduleFields{Regions: []string{"europe-west"}, Tags: []string{"env:prod", "team"}}.Patch()
		require.NoError(t, err)
		require.JSONEq(t, `{"selector":{"regions":["europe-west"],"tags":["env:prod","team"]}}`, string(patch))
	})
	t.Run("an empty list clears the list", func(t *testing.T) {
		patch, err := action.ScheduleFields{Regions: []string{}}.Patch()
		require.NoError(t, err)
		require.JSONEq(t, `{"selector":{"regions":[]}}`, string(patch))
	})
	t.Run("name, frequency, backup types and retention", func(t *testing.T) {
		patch, err := action.ScheduleFields{
			Name: "nightly", Frequency: "0 2 * * *",
			BackupTypes:   []string{"database=db_snapshot", "disk=snapshot"},
			RetentionDays: ptr(30), RetentionAmount: ptr(7),
		}.Patch()
		require.NoError(t, err)
		require.JSONEq(t, `{"name":"nightly","cron_expression":"0 2 * * *","settings":{"backup":{
			"backup_type":[{"resource_type":"database","backup_type":"db_snapshot"},{"resource_type":"disk","backup_type":"snapshot"}],
			"retention":{"days":30,"amount":7}}}}`, string(patch))
	})
	t.Run("a retention of days only has no amount", func(t *testing.T) {
		patch, err := action.ScheduleFields{RetentionDays: ptr(30)}.Patch()
		require.NoError(t, err)
		require.JSONEq(t, `{"settings":{"backup":{"retention":{"days":30}}}}`, string(patch))
	})
	t.Run("a connection id that is not a UUID is refused", func(t *testing.T) {
		_, err := action.ScheduleFields{ConnectionIDs: []string{"prod"}}.Patch()
		require.ErrorContains(t, err, "connection")
	})
	t.Run("a backup type that is not resource_type=backup_type is refused", func(t *testing.T) {
		_, err := action.ScheduleFields{BackupTypes: []string{"snapshot"}}.Patch()
		require.ErrorContains(t, err, "resource_type=backup_type")
	})
}

func TestCronOf(t *testing.T) {
	for in, want := range map[string]string{
		"hourly":      "0 * * * *",
		"daily":       "0 0 * * *",
		"weekly":      "0 0 * * 0",
		"monthly":     "0 0 1 * *",
		"15 3 * * 1":  "15 3 * * 1",
		"@every 10m":  "@every 10m",
		"":            "",
		"Daily":       "Daily",
		"daily extra": "daily extra",
	} {
		require.Equal(t, want, action.CronOf(in), in)
	}
}

func TestNextRuns(t *testing.T) {
	from := time.Date(2026, 12, 26, 10, 30, 0, 0, time.UTC)

	t.Run("none: an expression that is not a cron", func(t *testing.T) {
		_, err := action.NextRuns("every day", from, 3)
		require.Error(t, err)
	})
	t.Run("one", func(t *testing.T) {
		runs, err := action.NextRuns("0 2 * * *", from, 1)
		require.NoError(t, err)
		require.Equal(t, []time.Time{time.Date(2026, 12, 27, 2, 0, 0, 0, time.UTC)}, runs)
	})
	t.Run("three, from a five field cron as the platform reads it", func(t *testing.T) {
		runs, err := action.NextRuns("0 */12 * * *", from, 3)
		require.NoError(t, err)
		require.Equal(t, []time.Time{
			time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC),
			time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC),
			time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC),
		}, runs)
	})
	t.Run("a preset name is not a cron", func(t *testing.T) {
		_, err := action.NextRuns("daily", from, 3)
		require.Error(t, err)
	})
}

// resourcesAPI answers ResourceGet with the matching resources and records the queries.
func resourcesAPI(t *testing.T, ids ...string) (client.ClientWithResponsesInterface, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.RawQuery)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/project/acme/resource" {
			http.NotFound(w, r)
			return
		}
		items := make([]string, len(ids))
		for i, id := range ids {
			items[i] = `{"id":"` + id + `"}`
		}
		// A page of one carries one item and the total of all, as the API does.
		shown := items
		if r.URL.Query().Get("per_page") == "1" && len(items) > 1 {
			shown = items[:1]
		}
		_, _ = io.WriteString(w, `{"data":[`+strings.Join(shown, ",")+`],"meta":{"total":`+fmt.Sprint(len(items))+`}}`)
	}))
	t.Cleanup(srv.Close)
	api, err := client.NewClientWithResponses(srv.URL)
	require.NoError(t, err)
	return api, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(queries)
	}
}

func TestCountResources(t *testing.T) {
	ctx := context.Background()

	t.Run("none: no resource matches", func(t *testing.T) {
		api, _ := resourcesAPI(t)
		n, err := action.CountResources(ctx, api, "acme", client.ScheduleSelector{})
		require.NoError(t, err)
		require.Zero(t, n)
	})
	t.Run("the filters of the selector go to the API, and the total is the count", func(t *testing.T) {
		api, queries := resourcesAPI(t, resourceA, resourceB, resourceC)
		selector, err := action.ScheduleFields{
			ConnectionIDs: []string{liveConnection}, Regions: []string{"europe-west"}, ProviderRegions: []string{"eu-west-1"},
			ResourceTypes: []string{"database"}, Tags: []string{"env:prod"},
		}.Selector()
		require.NoError(t, err)

		n, err := action.CountResources(ctx, api, "acme", selector)

		require.NoError(t, err)
		require.Equal(t, 3, n)
		got := queries()[0]
		for _, want := range []string{"connection_id=" + liveConnection, "region=europe-west", "provider_region=eu-west-1", "resource_type=database", "tags=env%3Aprod"} {
			require.Contains(t, got, want)
		}
	})
	t.Run("a list without values is not sent: the API refuses an empty parameter", func(t *testing.T) {
		api, queries := resourcesAPI(t, resourceA)
		selector := client.ScheduleSelector{
			ConnectionIds: &[]uuid.UUID{}, Regions: &[]string{}, ProviderRegions: &[]string{}, ResourceTypes: &[]string{"database"}, Tags: &[]string{},
		}

		_, err := action.CountResources(ctx, api, "acme", selector)

		require.NoError(t, err)
		require.Equal(t, "page=1&per_page=1&resource_type=database", queries()[0])
	})
	t.Run("resource ids: only the chosen ones that also match are counted", func(t *testing.T) {
		for name, tc := range map[string]struct {
			chosen []string
			want   int
		}{
			"none of them match": {[]string{"aaaaaaaa-0000-0000-0000-00000000000f"}, 0},
			"one matches":        {[]string{resourceA, "aaaaaaaa-0000-0000-0000-00000000000f"}, 1},
			"two match":          {[]string{resourceA, resourceC}, 2},
		} {
			t.Run(name, func(t *testing.T) {
				api, _ := resourcesAPI(t, resourceA, resourceB, resourceC)
				selector, err := action.ScheduleFields{ResourceIDs: tc.chosen}.Selector()
				require.NoError(t, err)

				n, err := action.CountResources(ctx, api, "acme", selector)

				require.NoError(t, err)
				require.Equal(t, tc.want, n)
			})
		}
	})
}

// scheduleServer serves one schedule in the list and records the writes.
func scheduleServer(t *testing.T, doc string) (client.ClientWithResponsesInterface, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var writes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/project/acme/schedule":
			_, _ = io.WriteString(w, `{"data":[`+doc+`],"meta":{"total":1}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/project/acme/connection":
			_, _ = io.WriteString(w, `{"data":[],"meta":{"total":0}}`)
		case r.Method == http.MethodPut || r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			writes = append(writes, r.Method+" "+r.URL.Path+" "+string(body))
			mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	api, err := client.NewClientWithResponses(srv.URL)
	require.NoError(t, err)
	return api, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(writes)
	}
}

const (
	scheduleID = "55555555-5555-5555-5555-555555555555"
	// future fields sit at the top, in the selector, in the settings and in the retention.
	enabledDoc = `{"id":"` + scheduleID + `","name":"nightly","cron_expression":"0 2 * * *","status":"ENABLED","future_top":{"x":1},` +
		`"selector":{"regions":["europe-west"],"tags":["env:prod"],"future_selector":true},` +
		`"settings":{"future_settings":[1,2],"backup":{"backup_type":[{"resource_type":"disk","backup_type":"snapshot"}],"retention":{"days":30,"amount":9,"future_retention":"y"}}},` +
		`"next_run":"2026-12-27T02:00:00Z","missing_connection_ids":[]}`
)

func TestUpdateSchedule_KeepsUnknownFields(t *testing.T) {
	api, writes := scheduleServer(t, enabledDoc)
	patch, err := action.ScheduleFields{Name: "weekly", Regions: []string{"europe-north"}, RetentionDays: ptr(60)}.Patch()
	require.NoError(t, err)

	_, err = action.UpdateSchedule(context.Background(), api, "acme", uuid.MustParse(scheduleID), patch)

	require.NoError(t, err)
	got := writes()
	require.Len(t, got, 1)
	body, ok := strings.CutPrefix(got[0], "PUT /project/acme/schedule/"+scheduleID+" ")
	require.True(t, ok, got[0])
	require.JSONEq(t, `{"id":"`+scheduleID+`","name":"weekly","cron_expression":"0 2 * * *","status":"ENABLED","future_top":{"x":1},
		"selector":{"regions":["europe-north"],"tags":["env:prod"],"future_selector":true},
		"settings":{"future_settings":[1,2],"backup":{"backup_type":[{"resource_type":"disk","backup_type":"snapshot"}],"retention":{"days":60,"amount":9,"future_retention":"y"}}},
		"next_run":"2026-12-27T02:00:00Z"}`, body, "only the given fields change; the rest, even what the CLI does not know, is sent back")
}

func TestUpdateSchedule_NullRemovesAField(t *testing.T) {
	api, writes := scheduleServer(t, enabledDoc)

	_, err := action.UpdateSchedule(context.Background(), api, "acme", uuid.MustParse(scheduleID), []byte(`{"settings":{"backup":{"retention":null}}}`))

	require.NoError(t, err)
	require.NotContains(t, writes()[0], "retention")
	require.Contains(t, writes()[0], "future_settings")
}

func TestUpdateSchedule_RefusesPausedSchedule(t *testing.T) {
	paused := strings.Replace(enabledDoc, `"ENABLED"`, `"DISABLED"`, 1)
	api, writes := scheduleServer(t, paused)

	_, err := action.UpdateSchedule(context.Background(), api, "acme", uuid.MustParse(scheduleID), []byte(`{"name":"x"}`))

	require.ErrorIs(t, err, action.ErrSchedulePaused)
	require.Empty(t, writes(), "nothing is sent, and the schedule is not resumed")
}

func TestUpdateSchedule_UnknownSchedule(t *testing.T) {
	api, writes := scheduleServer(t, enabledDoc)

	_, err := action.UpdateSchedule(context.Background(), api, "acme", uuid.MustParse("55555555-5555-5555-5555-55555555555f"), []byte(`{}`))

	require.ErrorIs(t, err, action.ErrNotFound)
	require.Empty(t, writes())
}

func TestCreateSchedule_PostsTheBodyAsGiven(t *testing.T) {
	api, writes := scheduleServer(t, enabledDoc)
	body := `{"cron_expression":"0 * * * *","future":1,"selector":{"tags":["a"]},"settings":{}}`

	out, err := action.CreateSchedule(context.Background(), api, "acme", []byte(body))

	require.NoError(t, err)
	require.JSONEq(t, body, string(out))
	require.Equal(t, []string{"POST /project/acme/schedule " + body}, writes())
}
