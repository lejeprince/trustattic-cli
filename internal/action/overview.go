package action

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

const (
	// recentFailures is how far back a failed backup counts.
	recentFailures = 24 * time.Hour
	// overviewPage is how many failed backups and notifications are counted; a full page reads "100 or more".
	overviewPage = 100
)

// OverviewRow is one line of the project overview: the area, whether it needs a look, and what is in it.
type OverviewRow struct {
	Area    string `json:"area"`
	State   string `json:"state"`
	Summary string `json:"summary"`
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// newest reads the first overviewPage items of a list, newest first when the API orders them.
func newest(ctx context.Context, fetch Fetch, order string) ([]json.RawMessage, error) {
	page, perPage, direction := 1, overviewPage, "DESC"
	pg := &client.Pagination{Page: &page, PerPage: &perPage}
	if order != "" {
		pg.OrderField, pg.OrderDirection = &order, &direction
	}
	body, status, err := fetch(ctx, pg)
	if err != nil {
		return nil, err
	}
	if err := cli.CheckStatus(status, body); err != nil {
		return nil, err
	}
	var list listBody
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("parse list: %w", err)
	}
	return list.Data, nil
}

// counted is a count of the newest items, as a phrase: a full page may hide more.
func counted(n int, noun string) string {
	if n >= overviewPage {
		return fmt.Sprintf("%d or more %ss", overviewPage, noun)
	}
	return plural(n, noun)
}

// Overview sums up whether the project is protected from the connections, schedules, failed backups and notifications it already has. now is when the day of failures ends.
func Overview(ctx context.Context, api client.ClientWithResponsesInterface, slug string, now time.Time) ([]OverviewRow, error) {
	body, err := ListAll(ctx, ConnectionFetch(api, slug, client.ConnectionGetParams{}))
	if err != nil {
		return nil, fmt.Errorf("overview: connections: %w", err)
	}
	var connections struct{ Data []struct{ ID, Status string } }
	if err := json.Unmarshal(body, &connections); err != nil {
		return nil, fmt.Errorf("overview: parse connections: %w", err)
	}
	var failing, pending int
	for _, c := range connections.Data {
		switch c.Status {
		case string(client.STATUSFAILED), string(client.STATUSDEGRADED):
			failing++
		case string(client.STATUSPENDING):
			pending++
		}
	}
	connectionRow := OverviewRow{Area: "connections", State: "OK", Summary: "no connection"}
	if total := len(connections.Data); total > 0 {
		connectionRow.Summary = fmt.Sprintf("%s: %d OK, %d failed", plural(total, "connection"), total-failing-pending, failing)
		if pending > 0 {
			connectionRow.Summary += fmt.Sprintf(", %d pending", pending)
		}
	}
	if len(connections.Data) == 0 || failing > 0 {
		connectionRow.State = "ATTENTION"
	}

	exists := make(map[string]bool, len(connections.Data))
	for _, c := range connections.Data {
		exists[c.ID] = true
	}

	// ScheduleFetch would read the connections again, and hide a failed read.
	body, err = ListAll(ctx, func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		resp, err := api.ScheduleGetWithResponse(ctx, slug, &client.ScheduleGetParams{Pagination: pg})
		if err != nil {
			return nil, 0, err
		}
		return resp.Body, resp.StatusCode(), nil
	})
	if err != nil {
		return nil, fmt.Errorf("overview: schedules: %w", err)
	}
	var schedules struct {
		Data []struct {
			Status   string
			Selector struct {
				ConnectionIDs []string `json:"connection_ids"`
			}
		}
	}
	if err := json.Unmarshal(body, &schedules); err != nil {
		return nil, fmt.Errorf("overview: parse schedules: %w", err)
	}
	var enabled, paused, broken int
	for _, s := range schedules.Data {
		switch s.Status {
		case string(client.ENABLED):
			enabled++
		case string(client.DISABLED):
			paused++
		}
		if s.Status == string(client.ENABLED) && slices.ContainsFunc(s.Selector.ConnectionIDs, func(id string) bool { return !exists[id] }) {
			broken++
		}
	}
	scheduleRow := OverviewRow{Area: "schedules", State: "OK", Summary: "no schedule"}
	if total := len(schedules.Data); total > 0 {
		scheduleRow.Summary = fmt.Sprintf("%s: %d enabled, %d paused", plural(total, "schedule"), enabled, paused)
		if broken > 0 {
			scheduleRow.Summary += fmt.Sprintf(", %d with a deleted connection", broken)
		}
	}
	if enabled == 0 || broken > 0 {
		scheduleRow.State = "ATTENTION"
	}

	failed := "FAILED"
	items, err := newest(ctx, BackupFetch(api, slug, client.BackupGetParams{Status: &failed}), "created_at")
	if err != nil {
		return nil, fmt.Errorf("overview: failed backups: %w", err)
	}
	var recent int
	for _, item := range items {
		var backup struct {
			CreatedAt time.Time `json:"created_at"`
		}
		if err := json.Unmarshal(item, &backup); err != nil {
			return nil, fmt.Errorf("overview: parse backup: %w", err)
		}
		if backup.CreatedAt.After(now.Add(-recentFailures)) {
			recent++
		}
	}
	failureRow := OverviewRow{Area: "failures", State: "OK", Summary: "none in the last 24 hours"}
	if recent > 0 {
		failureRow.State, failureRow.Summary = "ATTENTION", counted(recent, "failed backup")+" in the last 24 hours"
	}

	items, err = newest(ctx, NotificationFetch(api, slug), "")
	if err != nil {
		return nil, fmt.Errorf("overview: notifications: %w", err)
	}
	var open int
	for _, item := range items {
		var notification struct{ Status string }
		if err := json.Unmarshal(item, &notification); err != nil {
			return nil, fmt.Errorf("overview: parse notification: %w", err)
		}
		if notification.Status == "open" {
			open++
		}
	}
	notificationRow := OverviewRow{Area: "notifications", State: "OK", Summary: "no open notification"}
	switch {
	case len(items) >= overviewPage:
		notificationRow.State, notificationRow.Summary = "ATTENTION", fmt.Sprintf("%d or more open notifications", open)
	case open > 0:
		notificationRow.State, notificationRow.Summary = "ATTENTION", plural(open, "open notification")
	}

	protection := OverviewRow{Area: "protection", State: "PROTECTED", Summary: "a connection works, a schedule runs and no backup failed in the last 24 hours"}
	var problems []string
	for _, row := range []OverviewRow{connectionRow, scheduleRow, failureRow} {
		if row.State != "OK" {
			problems = append(problems, row.Summary)
		}
	}
	if len(problems) > 0 {
		protection.State, protection.Summary = "AT RISK", strings.Join(problems, "; ")
	}
	return []OverviewRow{protection, connectionRow, scheduleRow, failureRow, notificationRow}, nil
}
