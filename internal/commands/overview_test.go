package commands_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/tui"
)

type overviewRow struct{ Area, State, Summary string }

func overviewOf(t *testing.T, args ...string) map[string]overviewRow {
	t.Helper()
	out, err := execute(t, append([]string{"overview", "--project", "acme", "-o", "json"}, args...)...)
	require.NoError(t, err)
	var got struct{ Data []overviewRow }
	require.NoError(t, json.Unmarshal([]byte(out), &got), out)
	rows := map[string]overviewRow{}
	for _, r := range got.Data {
		rows[r.Area] = r
	}
	return rows
}

func connection(id, status string) string {
	return fmt.Sprintf(`{"id":%q,"name":"c","provider_kind":"aws","status":%q}`, id, status)
}

func schedule(id, status string, connections ...string) string {
	ids := ""
	for i, c := range connections {
		if i > 0 {
			ids += ","
		}
		ids += fmt.Sprintf("%q", c)
	}
	return fmt.Sprintf(`{"id":%q,"name":"nightly","status":%q,"selector":{"connection_ids":[%s]}}`, id, status, ids)
}

func failedBackup(age time.Duration) string {
	return fmt.Sprintf(`{"id":%q,"status":"FAILED","created_at":%q}`, id1, time.Now().Add(-age).UTC().Format(time.RFC3339))
}

func notice(status string) string {
	return fmt.Sprintf(`{"id":%q,"kind":"backup_failed","status":%q}`, id1, status)
}

func TestOverview_SumsUpTheProjectFromExistingReads(t *testing.T) {
	calls := platform(t, map[string]string{
		"/project/acme/connection":   envelope(connection(id1, "STATUS_OK")),
		"/project/acme/schedule":     envelope(schedule(id2, "ENABLED", id1)),
		"/project/acme/backup":       envelope(),
		"/project/acme/notification": envelope(),
	})

	rows := overviewOf(t)

	require.Equal(t, "PROTECTED", rows["protection"].State)
	require.Equal(t, "OK", rows["connections"].State)
	require.Equal(t, "1 connection: 1 OK, 0 failed", rows["connections"].Summary)
	require.Equal(t, "1 schedule: 1 enabled, 0 paused", rows["schedules"].Summary)
	require.Equal(t, "none in the last 24 hours", rows["failures"].Summary)
	require.Equal(t, "no open notification", rows["notifications"].Summary)
	var read []string
	for _, c := range *calls {
		read = append(read, c.Path)
		require.NotEmpty(t, c.Token, "every read is signed in")
	}
	require.Contains(t, read, "/project/acme/connection")
	require.Contains(t, read, "/project/acme/schedule")
	require.Contains(t, read, "/project/acme/backup")
	require.Contains(t, read, "/project/acme/notification")
}

func TestOverview_NothingSetUpIsAtRisk(t *testing.T) {
	platform(t, map[string]string{
		"/project/acme/connection":   envelope(),
		"/project/acme/schedule":     envelope(),
		"/project/acme/backup":       envelope(),
		"/project/acme/notification": envelope(),
	})

	rows := overviewOf(t)

	require.Equal(t, "AT RISK", rows["protection"].State)
	require.Contains(t, rows["protection"].Summary, "no connection")
	require.Contains(t, rows["protection"].Summary, "no schedule")
}

func TestOverview_RecentFailuresNoneOneTwo(t *testing.T) {
	for name, c := range map[string]struct {
		backups []string
		said    string
	}{
		"none": {nil, "none in the last 24 hours"},
		"one":  {[]string{failedBackup(time.Hour)}, "1 failed backup in the last 24 hours"},
		"two":  {[]string{failedBackup(time.Hour), failedBackup(2 * time.Hour)}, "2 failed backups in the last 24 hours"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := platform(t, map[string]string{
				"/project/acme/connection":   envelope(connection(id1, "STATUS_OK")),
				"/project/acme/schedule":     envelope(schedule(id2, "ENABLED", id1)),
				"/project/acme/backup":       envelope(c.backups...),
				"/project/acme/notification": envelope(),
			})

			rows := overviewOf(t)

			require.Equal(t, c.said, rows["failures"].Summary)
			var asked bool
			for _, call := range *calls {
				asked = asked || (call.Path == "/project/acme/backup" && call.Query.Get("status") == "FAILED")
			}
			require.True(t, asked, "only failed backups are asked for")
		})
	}
}

func TestOverview_CommandAndHomeSayTheSame(t *testing.T) {
	platform(t, map[string]string{
		"/project/acme/connection":   envelope(connection(id1, "STATUS_FAILED")),
		"/project/acme/schedule":     envelope(schedule(id2, "ENABLED", id1, id3)),
		"/project/acme/backup":       envelope(failedBackup(time.Hour)),
		"/project/acme/notification": envelope(item(id1)),
	})
	api, err := cli.NewAPIClient(cli.Config{})
	require.NoError(t, err)
	var view tui.View
	for _, v := range tui.Views(api) {
		if v.Name == "home" {
			view = v
		}
	}
	require.NotEmpty(t, view.Name, "no home screen")

	page, err := view.Fetch(context.Background(), tui.Query{Project: "acme", Page: 1, PerPage: 100})

	require.NoError(t, err)
	fromCommand := overviewOf(t)
	require.Contains(t, page.Note, fromCommand["protection"].Summary)
	section := map[string]string{"connections": "connections", "schedules": "schedules", "backups": "failures", "notifications": "notifications"}
	for _, r := range page.Rows {
		if row, ok := fromCommand[section[r["area"].(string)]]; ok {
			require.Equal(t, row.State, r["state"])
			require.Contains(t, r["summary"], row.Summary)
			delete(section, r["area"].(string))
		}
	}
	require.Empty(t, section, "a section is not on the home screen")
}

func TestOverview_OpenNotificationsNoneOneTwoAndAFullPage(t *testing.T) {
	page := func(open, resolved int) []string {
		var items []string
		for range open {
			items = append(items, notice("open"))
		}
		for range resolved {
			items = append(items, notice("resolved"))
		}
		return items
	}
	for name, c := range map[string]struct {
		notifications []string
		state, said   string
	}{
		"none":                      {nil, "OK", "no open notification"},
		"only a resolved one":       {page(0, 1), "OK", "no open notification"},
		"one open and one resolved": {page(1, 1), "ATTENTION", "1 open notification"},
		"two open":                  {page(2, 0), "ATTENTION", "2 open notifications"},
		"a full page with 40 open":  {page(40, 60), "ATTENTION", "40 or more open notifications"},
		"a full page all resolved":  {page(0, 100), "ATTENTION", "0 or more open notifications"},
	} {
		t.Run(name, func(t *testing.T) {
			platform(t, map[string]string{
				"/project/acme/connection":   envelope(connection(id1, "STATUS_OK")),
				"/project/acme/schedule":     envelope(schedule(id2, "ENABLED", id1)),
				"/project/acme/backup":       envelope(),
				"/project/acme/notification": envelope(c.notifications...),
			})

			row := overviewOf(t)["notifications"]

			require.Equal(t, c.state, row.State)
			require.Equal(t, c.said, row.Summary)
		})
	}
}

func TestOverview_APausedScheduleWithADeletedConnectionIsNotARisk(t *testing.T) {
	platform(t, map[string]string{
		"/project/acme/connection":   envelope(connection(id1, "STATUS_OK")),
		"/project/acme/schedule":     envelope(schedule(id2, "ENABLED", id1), schedule(id3, "DISABLED", id4)),
		"/project/acme/backup":       envelope(),
		"/project/acme/notification": envelope(),
	})

	rows := overviewOf(t)

	require.Equal(t, "OK", rows["schedules"].State)
	require.Equal(t, "2 schedules: 1 enabled, 1 paused", rows["schedules"].Summary)
	require.Equal(t, "PROTECTED", rows["protection"].State)
}

func TestOverview_AFailedReadIsAnErrorAndNeverProtected(t *testing.T) {
	routes := map[string]string{
		"/project/acme/connection":   envelope(connection(id1, "STATUS_OK")),
		"/project/acme/schedule":     envelope(schedule(id2, "ENABLED", id1)),
		"/project/acme/backup":       envelope(),
		"/project/acme/notification": envelope(),
	}
	for _, read := range []string{"connection", "schedule", "backup", "notification"} {
		t.Run(read, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/"+read) {
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = io.WriteString(w, `{"message":"boom"}`)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, routes[r.URL.Path])
			}))
			t.Cleanup(srv.Close)
			isolate(t, srv.URL)

			out, err := execute(t, "overview", "--project", "acme", "-o", "json")

			require.Error(t, err)
			require.NotContains(t, out, "PROTECTED")
		})
	}
}

func TestOverview_ReadsTheConnectionsOnce(t *testing.T) {
	calls := platform(t, map[string]string{
		"/project/acme/connection":   envelope(connection(id1, "STATUS_OK")),
		"/project/acme/schedule":     envelope(schedule(id2, "ENABLED", id1)),
		"/project/acme/backup":       envelope(),
		"/project/acme/notification": envelope(),
	})

	overviewOf(t)

	var reads int
	for _, c := range *calls {
		if c.Path == "/project/acme/connection" {
			reads++
		}
	}
	require.Equal(t, 1, reads, "a second read could fail unseen")
}
