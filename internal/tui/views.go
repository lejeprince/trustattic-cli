package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

var (
	errNoProject  = errors.New("no project is open: open one on :projects")
	errNoSchedule = errors.New("runs belong to a schedule: open one on :schedules, or filter with /schedule_id=<id>")
	errNoBackup   = errors.New("copies belong to a backup: filter with /backup_id=<id>")
)

// rowID is the id of a row as a UUID.
func rowID(r Row) (uuid.UUID, error) {
	id, err := uuid.Parse(text(r["id"]))
	if err != nil {
		return uuid.Nil, fmt.Errorf("row id: %w", err)
	}
	return id, nil
}

// accountRowID is the id of the account of a row of the members or the accounts screen.
func accountRowID(r Row) (uuid.UUID, error) {
	id, err := uuid.Parse(text(lookup(r, "account.id")))
	if err != nil {
		return uuid.Nil, fmt.Errorf("account id: %w", err)
	}
	return id, nil
}

// joined is the cell of a column that prints the name of the item of the kept list the field of the row names.
func joined(kind, key string) func(*Model, Row) string {
	return func(m *Model, r Row) string { return m.name(kind, text(lookup(r, key))) }
}

// resourceCell is the name of the resource the field names, or the last part of the cloud id of a row that has none.
func resourceCell(key string) func(*Model, Row) string {
	return func(m *Model, r Row) string {
		if id := text(r[key]); id != "" {
			return m.name("resources", id)
		}
		return fieldCell(r, Column{Key: "provider_resource_id", ProviderID: true})
	}
}

// Views is every screen of the app, in the order of the design.
func Views(api client.ClientWithResponsesInterface) []View {
	return []View{
		ProjectsView(api), overviewView(api), connectionsView(api), resourcesView(api), schedulesView(api), runsView(api), backupsView(api),
		restoresView(api), copiesView(api), notificationsView(api), activityView(api), membersView(api), accountsView(api), tokensView(api),
	}
}

// NewApp builds the app on the overview of the project, or on the projects when none is set.
func NewApp(api client.ClientWithResponsesInterface, project, version string) *Model {
	views := Views(api)
	first := "projects"
	if project != "" {
		first = "overview"
	}
	i := slices.IndexFunc(views, func(v View) bool { return v.Name == first })
	m := New(api, project, slices.Concat(views[i:], views[:i])...)
	m.version = version
	return m
}

// withFilters adds the `/key=value` filters to a request, as the API's own query; values separated by commas are repeated, which the API takes as any of them.
func withFilters(filters map[string]string) client.RequestEditorFn {
	return func(_ context.Context, req *http.Request) error {
		query := req.URL.Query()
		for k, v := range filters {
			query.Del(k)
			for _, one := range strings.Split(v, ",") {
				query.Add(k, one)
			}
		}
		req.URL.RawQuery = query.Encode()
		return nil
	}
}

// listPage reads the page q names through the action's fetch.
func listPage(ctx context.Context, q Query, fetch action.Fetch) (Page, error) {
	pg := &client.Pagination{Page: &q.Page, PerPage: &q.PerPage}
	if q.OrderField != "" {
		direction := "ASC"
		if q.Desc {
			direction = "DESC"
		}
		pg.OrderField, pg.OrderDirection = &q.OrderField, &direction
	}

	body, status, err := fetch(ctx, pg)
	if err != nil {
		return Page{}, fmt.Errorf("list: %w", err)
	}
	if err := cli.CheckStatus(status, body); err != nil {
		return Page{}, fmt.Errorf("list: %w", err)
	}
	var list struct {
		Data []Row       `json:"data"`
		Meta client.Meta `json:"meta"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return Page{}, fmt.Errorf("parse list: %w", err)
	}
	return Page{Rows: list.Data, Total: list.Meta.Total}, nil
}

// inProject is the Fetch of a screen that needs a project.
func inProject(fetch func(ctx context.Context, q Query) (Page, error)) func(ctx context.Context, q Query) (Page, error) {
	return func(ctx context.Context, q Query) (Page, error) {
		if q.Project == "" {
			return Page{}, errNoProject
		}
		return fetch(ctx, q)
	}
}

// ProjectsView lists the projects the account can see. Enter opens one on its overview.
func ProjectsView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:      "projects",
		Short:     "proj",
		Global:    true,
		Use:       true,
		OpenLabel: "Overview",
		Title:     "Projects",
		Action:    "project.list",
		Columns: []Column{
			{Title: "NAME", Key: "name"},
			{Title: "SLUG", Key: "slug"},
			{Title: "ACTIVE", Key: "active"},
		},
		Actions: []RowAction{
			{Key: "n", Label: "new", Noun: "project", Action: action.Get("project.create"), Changes: true, Create: true,
				Form: []Field{{Prompt: "Name: ", Required: true}, {Prompt: "Logo URL (optional): "}},
				Run: func(ctx context.Context, _ string, _ Row, fields []string) (string, error) {
					_, err := action.CreateProject(ctx, api, client.ProjectInput{Name: &fields[0], LogoUrl: action.Optional(fields[1])})
					return "", err
				}},
			{Key: "e", Label: "edit", Noun: "project", Action: action.Get("project.update"), Changes: true,
				Form: []Field{
					{Prompt: "Name: ", Required: true, Initial: func(r Row) string { return text(r["name"]) }},
					{Prompt: "Logo URL (optional): ", Initial: func(r Row) string { return text(r["logo_url"]) }},
				},
				Run: func(ctx context.Context, _ string, r Row, fields []string) (string, error) {
					_, err := action.UpdateProject(ctx, api, text(r["slug"]), client.ProjectInput{Name: &fields[0], LogoUrl: action.Optional(fields[1])})
					return "", err
				}},
		},
		Fetch: func(ctx context.Context, q Query) (Page, error) {
			return listPage(ctx, q, action.ProjectFetch(api, withFilters(q.Filters)))
		},
		Open: func(r Row) Target { return Target{Screen: "overview", Project: text(r["slug"])} },
	}
}

// overviewView sums up whether the open project is protected. Enter opens the screen of a row.
func overviewView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:      "overview",
		OpenLabel: "Open",
		Title:     "Overview",
		Action:    "overview.show",
		ID:        "area",
		Columns: []Column{
			{Title: "AREA", Key: "area", NoSort: true},
			{Title: "STATE", Key: "state", Status: true, NoSort: true},
			{Title: "SUMMARY", Key: "summary", NoSort: true, Wide: true},
		},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			rows, err := action.Overview(ctx, api, q.Project, time.Now())
			if err != nil {
				return Page{}, err
			}
			page := Page{Total: len(rows)}
			for _, r := range rows {
				page.Rows = append(page.Rows, Row{"area": r.Area, "state": r.State, "summary": r.Summary})
			}
			return page, nil
		}),
		Open: func(r Row) Target {
			switch text(r["area"]) {
			case "connections", "schedules", "notifications":
				return Target{Screen: text(r["area"])}
			case "failures":
				return Target{Screen: "backups", Scope: map[string]string{"status": "FAILED"}}
			}
			return Target{}
		},
	}
}

func connectionsView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:      "connections",
		Short:     "conn",
		OpenLabel: "Resources",
		Title:     "Connections",
		Action:    "connection.list",
		Columns: []Column{
			{Title: "NAME", Key: "name"},
			{Title: "PROVIDER", Key: "provider_kind", NoSort: true},
			{Title: "STATUS", Key: "status", Status: true},
			{Title: "RESOURCES", NoSort: true, Cell: func(m *Model, r Row) string { return m.resourceCount(text(r["id"])) }},
			{Title: "ISSUES", NoSort: true, Wide: true, Cell: func(_ *Model, r Row) string { return connectionIssues(r) }},
		},
		Joins: []Join{{Kind: "resources"}},
		Form:  connectionForm(api),
		Actions: []RowAction{
			{Key: "c", Label: "check", Noun: "connection", Action: action.Get("connection.check"), Page: true,
				Run: func(ctx context.Context, project string, r Row, _ []string) (string, error) {
					id, err := rowID(r)
					if err != nil {
						return "", err
					}
					body, err := action.CheckConnection(ctx, api, project, id)
					if err != nil {
						return "", err
					}
					var report Row
					if err := json.Unmarshal(body, &report); err != nil {
						return "", fmt.Errorf("parse report: %w", err)
					}
					return details(report), nil
				}},
			{Key: "ctrl+d", Label: "delete", Noun: "connection", Action: action.Get("connection.delete"), Changes: true,
				Run: func(ctx context.Context, project string, r Row, _ []string) (string, error) {
					id, err := rowID(r)
					if err != nil {
						return "", err
					}
					return "", action.DeleteConnection(ctx, api, project, id)
				}},
		},
		Filters: []string{"provider_kind", "status"},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			// The table prints FAILED for STATUS_FAILED, so the filter takes both.
			if status := q.Filters["status"]; status != "" {
				q.Filters = maps.Clone(q.Filters)
				q.Filters["status"] = "STATUS_" + strings.TrimPrefix(status, "STATUS_")
			}
			return listPage(ctx, q, action.ConnectionFetch(api, q.Project, client.ConnectionGetParams{}, withFilters(q.Filters)))
		}),
		Open: func(r Row) Target {
			return Target{Screen: "resources", Scope: map[string]string{"connection_id": text(r["id"])}}
		},
	}
}

func resourcesView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:      "resources",
		Short:     "res",
		OpenLabel: "Backups",
		Title:     "Resources",
		Action:    "resource.list",
		Columns: []Column{
			{Title: "NAME", Key: "name"},
			{Title: "TYPE", Key: "resource_type", NoSort: true},
			{Title: "CONNECTION", Key: "connection_id", NoSort: true, Cell: joined("connections", "connection_id")},
			{Title: "STATUS", Key: "status", Status: true},
			{Title: "REGION", Key: "provider_region"},
			{Title: "PROVIDER", Key: "provider_kind", Extra: true},
			{Title: "CREATED", Key: "created_at", Extra: true},
		},
		Joins:      []Join{{Kind: "connections", Key: "connection_id"}, {Kind: "schedules"}},
		ByName:     map[string]Join{"connection": {"connections", "connection_id"}, "schedule": {"schedules", "has_backup_by_schedule_id"}},
		Connection: func(_ *Model, r Row) string { return text(r["connection_id"]) },
		Filters:    []string{"provider_kind", "connection_id", "resource_type", "region", "provider_region", "tags", "has_backup_by_schedule_id", "status"},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			return listPage(ctx, q, action.ResourceFetch(api, q.Project, client.ResourceGetParams{}, withFilters(q.Filters)))
		}),
		Open: func(r Row) Target {
			return Target{Screen: "backups", Scope: map[string]string{"resource_id": text(r["id"])}}
		},
	}
}

func schedulesView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:      "schedules",
		Short:     "sched",
		OpenLabel: "Runs",
		Title:     "Schedules",
		Action:    "schedule.list",
		Columns: []Column{
			{Title: "NAME", Key: "name"},
			{Title: "CRON", Key: "cron_expression"},
			{Title: "STATUS", Key: "status", Status: true},
			{Title: "NEXT RUN", Key: "next_run", Cell: func(_ *Model, r Row) string {
				if r["status"] != "ENABLED" {
					return "-"
				}
				return fieldCell(r, Column{Key: "next_run"})
			}},
			{Title: "LAST RUN", Key: "last_run"},
			{Title: "ISSUES", NoSort: true, Wide: true, Cell: func(_ *Model, r Row) string { return scheduleIssues(r) }},
		},
		Actions: []RowAction{
			{Key: "r", Label: "run", Noun: "schedule", Action: action.Get("schedule.run"), Changes: true, Then: "View history",
				Run: func(ctx context.Context, project string, r Row, _ []string) (string, error) {
					id, err := rowID(r)
					if err != nil {
						return "", err
					}
					return "", action.RunSchedule(ctx, api, project, id)
				}},
			{Key: "p", Label: "pause", Noun: "schedule", Action: action.Get("schedule.pause"), Changes: true,
				Unavailable: func(r Row) string {
					if r["status"] != "ENABLED" {
						return "The schedule is not enabled"
					}
					return ""
				},
				Run: func(ctx context.Context, project string, r Row, _ []string) (string, error) {
					id, err := rowID(r)
					if err != nil {
						return "", err
					}
					return "", action.SetScheduleStatus(ctx, api, project, id, client.DISABLED)
				}},
			{Key: "p", Label: "resume", Noun: "schedule", Action: action.Get("schedule.resume"), Changes: true,
				Unavailable: func(r Row) string {
					if r["status"] != "DISABLED" {
						return "The schedule is not paused"
					}
					return ""
				},
				Run: func(ctx context.Context, project string, r Row, _ []string) (string, error) {
					id, err := rowID(r)
					if err != nil {
						return "", err
					}
					return "", action.SetScheduleStatus(ctx, api, project, id, client.ENABLED)
				}},
			{Key: "ctrl+d", Label: "delete", Noun: "schedule", Action: action.Get("schedule.delete"), Changes: true, Instead: "schedule.pause",
				Run: func(ctx context.Context, project string, r Row, _ []string) (string, error) {
					id, err := rowID(r)
					if err != nil {
						return "", err
					}
					return "", action.DeleteSchedule(ctx, api, project, id)
				}},
		},
		Form: scheduleForm(api),
		Edit: &YAMLEdit{
			Noun:   "schedule",
			Action: action.Get("schedule.update"),
			Read: func(ctx context.Context, project string, r Row) ([]byte, error) {
				id, err := rowID(r)
				if err != nil {
					return nil, err
				}
				return action.ReadScheduleForEdit(ctx, api, project, id)
			},
			Send: func(ctx context.Context, project string, r Row, original, edited []byte) error {
				id, err := rowID(r)
				if err != nil {
					return err
				}
				return action.SendScheduleEdit(ctx, api, project, id, original, edited)
			},
		},
		Filters: []string{"status"},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			return listPage(ctx, q, action.ScheduleFetch(api, q.Project, client.ScheduleGetParams{}, withFilters(q.Filters)))
		}),
		Open: func(r Row) Target {
			return Target{Screen: "runs", Scope: map[string]string{"schedule_id": text(r["id"])}}
		},
	}
}

func runsView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:      "runs",
		Parent:    "schedules",
		OpenLabel: "Backups",
		Title:     "Runs",
		Action:    "schedule.history",
		Columns: []Column{
			{Title: "RUN AT", Key: "run_at"},
			{Title: "STATUS", Key: "status", Status: true},
			{Title: "DETAILS", NoSort: true, Wide: true, Cell: func(_ *Model, r Row) string { return runDetails(r) }},
			{Title: "RUN", Key: "run_id", Extra: true},
		},
		Order:   "run_at",
		Filters: []string{"schedule_id"},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			id, err := uuid.Parse(q.Filters["schedule_id"])
			if err != nil {
				return Page{}, errNoSchedule
			}
			filters := maps.Clone(q.Filters)
			delete(filters, "schedule_id")
			return listPage(ctx, q, action.HistoryFetch(api, q.Project, id, withFilters(filters)))
		}),
		Open: func(r Row) Target {
			return Target{Screen: "backups", Scope: map[string]string{"run_id": text(r["run_id"])}}
		},
	}
}

func backupsView(api client.ClientWithResponsesInterface) View {
	// runs maps a project and a short run id to its lookup, so a refresh does not list the backups again; a run with no backup yet is looked up again after a minute.
	var runs sync.Map
	return View{
		Name:      "backups",
		Short:     "bk",
		OpenLabel: "Restores",
		Title:     "Backups",
		Action:    "backup.list",
		Columns: []Column{
			{Title: "RESOURCE", Key: "provider_resource_id", NoSort: true, Cell: resourceCell("resource_id")},
			{Title: "TYPE", Key: "backup_type"},
			{Title: "CONNECTION", Key: "connection_id", NoSort: true, Cell: joined("connections", "connection_id")},
			{Title: "STATUS", Key: "status", Status: true},
			{Title: "CREATED", Key: "created_at"},
			{Title: "SCHEDULE", Key: "schedule_id", NoSort: true, Extra: true, Cell: joined("schedules", "schedule_id")},
			{Title: "RESTORABLE", Key: "restorable", Extra: true},
			{Title: "REGION", Key: "provider_region", Extra: true},
			{Title: "LAST SEEN", Key: "last_seen_at", Extra: true},
		},
		Order:      "created_at",
		Joins:      []Join{{Kind: "resources", Key: "resource_id"}, {Kind: "connections", Key: "connection_id"}, {Kind: "schedules", Key: "schedule_id"}},
		ByName:     map[string]Join{"connection": {"connections", "connection_id"}, "schedule": {"schedules", "schedule_id"}, "resource": {"resources", "resource_id"}},
		Connection: func(_ *Model, r Row) string { return text(r["connection_id"]) },
		Actions: []RowAction{
			{Key: "r", Label: "restore", Noun: "backup", Action: action.Get("backup.restore"), Changes: true, Advanced: true, Then: "View restores",
				Unavailable: func(r Row) string { return action.NotRestorable(r) },
				Run: func(ctx context.Context, project string, r Row, fields []string) (string, error) {
					body, err := action.RestoreBody(fields)
					if err != nil {
						return "", err
					}
					id, err := rowID(r)
					if err != nil {
						return "", err
					}
					_, err = action.RestoreBackup(ctx, api, project, id, body)
					return "", err
				}},
			{Key: "c", Label: "copy", Noun: "backup", Action: action.Get("backup.copy"), Changes: true,
				Form: []Field{{Prompt: "Bucket that receives the copy: ", Required: true}},
				Run: func(ctx context.Context, project string, r Row, fields []string) (string, error) {
					id, err := rowID(r)
					if err != nil {
						return "", err
					}
					_, err = action.CopyBackup(ctx, api, project, id, fields[0])
					return "", err
				}},
		},
		Filters: []string{"schedule_id", "resource_id", "connection_id", "run_id", "backup_type", "status"},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			if run := q.Filters["run_id"]; run != "" && uuid.Validate(run) != nil {
				lookup, _ := runs.Load(q.Project + "/" + run)
				known, _ := lookup.(runLookup)
				if known.id == "" {
					if time.Now().Before(known.retryAt) {
						return Page{}, nil
					}
					found, err := fullRunID(ctx, api, q.Project, run)
					if err != nil {
						return Page{}, err
					}
					known = runLookup{id: found, retryAt: time.Now().Add(time.Minute)}
					runs.Store(q.Project+"/"+run, known)
					if found == "" {
						return Page{}, nil
					}
				}
				q.Filters = maps.Clone(q.Filters)
				q.Filters["run_id"] = known.id
			}
			return listPage(ctx, q, action.BackupFetch(api, q.Project, client.BackupGetParams{}, withFilters(q.Filters)))
		}),
		Open: func(r Row) Target {
			return Target{Screen: "restores", Scope: map[string]string{"backup_id": text(r["id"])}}
		},
	}
}

type runLookup struct {
	id      string
	retryAt time.Time
}

// fullRunID is the UUID of the run a schedule's history names by its short form (leading and trailing 0 and - cut); empty when no backup has it.
func fullRunID(ctx context.Context, api client.ClientWithResponsesInterface, project, short string) (string, error) {
	all, err := action.ListAll(ctx, action.BackupFetch(api, project, client.BackupGetParams{}))
	if err != nil {
		return "", fmt.Errorf("find run %s: %w", short, err)
	}
	var backups struct {
		Data []struct {
			RunID string `json:"run_id"`
		}
	}
	if err := json.Unmarshal(all, &backups); err != nil {
		return "", fmt.Errorf("parse backups: %w", err)
	}
	for _, b := range backups.Data {
		if b.RunID != "" && strings.Trim(strings.ToLower(b.RunID), "0-") == strings.Trim(strings.ToLower(short), "0-") {
			return b.RunID, nil
		}
	}
	return "", nil
}

func restoresView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:   "restores",
		Short:  "rs",
		Title:  "Restores",
		Action: "restore.list",
		Columns: []Column{
			{Title: "SOURCE", Key: "provider_resource_id", NoSort: true, Cell: resourceCell("original_resource_id")},
			{Title: "STATUS", Key: "status", Status: true},
			{Title: "RESTORED AS", Key: "restored_resource_id", NoSort: true, Cell: joined("resources", "restored_resource_id")},
			{Title: "STARTED", Key: "created_at"},
			{Title: "COMPLETED", Key: "completed_at"},
			{Title: "REGION", Key: "provider_region", Extra: true},
		},
		Order:  "created_at",
		Joins:  []Join{{Kind: "resources", Key: "original_resource_id"}, {Kind: "resources", Key: "restored_resource_id"}, {Kind: "connections"}},
		ByName: map[string]Join{"resource": {"resources", "original_resource_id"}},
		Connection: func(m *Model, r Row) string {
			if k := m.kept["resources"]; k != nil {
				return text(k.byID[text(r["original_resource_id"])]["connection_id"])
			}
			return ""
		},
		Filters: []string{"backup_id", "restored_resource_id", "original_resource_id", "status"},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			return listPage(ctx, q, action.RestoreFetch(api, q.Project, client.RestoreGetParams{}, withFilters(q.Filters)))
		}),
	}
}

// copiesView lists the copies of the backup in the backup_id filter.
func copiesView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:   "copies",
		Parent: "backups",
		Title:  "Copies",
		Action: "copy.list",
		// The API lists the copies of a backup newest first and takes no order.
		Columns: []Column{
			{Title: "BUCKET", Key: "bucket", NoSort: true},
			{Title: "STATUS", Key: "status", Status: true, NoSort: true},
			{Title: "RESTORABLE", Key: "restorable", NoSort: true},
			{Title: "LOCATION", Key: "location", NoSort: true},
		},
		Filters: []string{"backup_id"},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			id, err := uuid.Parse(q.Filters["backup_id"])
			if err != nil {
				return Page{}, errNoBackup
			}
			return listPage(ctx, q, action.CopyFetch(api, q.Project, id))
		}),
	}
}

// notificationsView lists the problems of the open project. Enter opens the screen of what a notification is about.
func notificationsView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:      "notifications",
		OpenLabel: "Open",
		Title:     "Notifications",
		Action:    "notification.list",
		Columns: []Column{
			{Title: "WHEN", Key: "created_at"},
			{Title: "SEVERITY", Key: "severity"},
			{Title: "KIND", Key: "kind"},
			{Title: "STATUS", Key: "status", NoSort: true},
			{Title: "SUBJECT", Key: "subject_type", NoSort: true},
			{Title: "MESSAGE", Key: "message", NoSort: true},
		},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			return listPage(ctx, q, action.NotificationFetch(api, q.Project))
		}),
		// The lists have no filter by id, so the subject's screen is not narrowed to it; a subject with no screen shows the details.
		Open: func(r Row) Target {
			switch text(r["subject_type"]) {
			case "resource":
				return Target{Screen: "resources"}
			case "connection":
				return Target{Screen: "connections"}
			case "schedule":
				return Target{Screen: "schedules"}
			}
			return Target{}
		},
	}
}

// activityView shows the activity of the open project, as the web UI does.
func activityView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:   "activity",
		Short:  "act",
		Title:  "Activity",
		Action: "activity.list",
		// The API documents no order fields for the activity log, so no column sorts.
		Columns: []Column{
			{Title: "WHEN", Key: "occurred_at", NoSort: true},
			{Title: "ACCOUNT", Key: "account_id", NoSort: true, Cell: func(m *Model, r Row) string {
				return cmp.Or(m.name("members", text(r["account_id"])), "System")
			}},
			{Title: "ACTION", Key: "action", NoSort: true},
			{Title: "SUBJECT", Key: "subject", NoSort: true},
			{Title: "ERROR", Key: "error", NoSort: true},
			{Title: "KIND", Key: "kind", NoSort: true, Extra: true},
		},
		Joins:   []Join{{Kind: "members", Key: "account_id"}},
		Filters: []string{"account_id", "token_id", "action", "kind"},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			resp, err := api.ProjectSlugGetWithResponse(ctx, q.Project, &client.ProjectSlugGetParams{})
			if err != nil {
				return Page{}, fmt.Errorf("read project: %w", err)
			}
			if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
				return Page{}, fmt.Errorf("read project: %w", err)
			}
			if resp.JSON200 == nil {
				return Page{}, errors.New("read project: the answer is not JSON")
			}
			filters := maps.Clone(q.Filters)
			if filters == nil {
				filters = map[string]string{}
			}
			filters["project_id"] = resp.JSON200.Id.String()
			return listPage(ctx, q, action.ActivityFetch(api, client.ActivityLogGetParams{}, withFilters(filters)))
		}),
	}
}

func membersView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:   "members",
		Title:  "Members",
		Action: "member.list",
		ID:     "account.id",
		Columns: []Column{
			{Title: "NAME", Key: "account.name", NoSort: true},
			{Title: "EMAIL", Key: "account.email", NoSort: true},
			{Title: "TYPE", Key: "account.type", NoSort: true},
			{Title: "STATUS", Key: "account.status", Status: true, NoSort: true},
		},
		Actions: []RowAction{
			{Key: "i", Label: "invite", Noun: "member", Action: action.Get("member.invite"), Changes: true, Create: true,
				Form: []Field{
					{Prompt: "Email: ", Required: true},
					{Prompt: "Permissions, separated by commas, such as project/view,project/manage: ", Required: true},
				},
				Run: func(ctx context.Context, project string, _ Row, fields []string) (string, error) {
					permissions := strings.FieldsFunc(fields[1], func(r rune) bool { return r == ',' || r == ' ' })
					if len(permissions) == 0 {
						return "", fmt.Errorf("%w: give at least one permission", cli.ErrUsage)
					}
					_, err := action.InviteMember(ctx, api, project, fields[0], permissions)
					return "", err
				}},
			{Key: "e", Label: "edit", Noun: "permissions", Action: action.Get("member.set"), Changes: true,
				Form: []Field{{Prompt: "Permissions, separated by commas: ", Required: true, Initial: func(r Row) string {
					var names []string
					scopes, _ := r["permissions_scope"].([]any)
					for _, scope := range scopes {
						granted, _ := scope.(map[string]any)["permissions"].([]any)
						for _, permission := range granted {
							names = append(names, text(permission))
						}
					}
					return strings.Join(names, ",")
				}}},
				Run: func(ctx context.Context, project string, r Row, fields []string) (string, error) {
					id, err := accountRowID(r)
					if err != nil {
						return "", err
					}
					permissions := strings.FieldsFunc(fields[0], func(r rune) bool { return r == ',' || r == ' ' })
					if len(permissions) == 0 {
						return "", fmt.Errorf("%w: give at least one permission; remove takes the access away", cli.ErrUsage)
					}
					_, err = action.SetMemberPermissions(ctx, api, project, id, permissions)
					return "", err
				}},
			{Key: "ctrl+d", Label: "remove", Noun: "member", Action: action.Get("member.remove"), Changes: true,
				Run: func(ctx context.Context, project string, r Row, _ []string) (string, error) {
					id, err := accountRowID(r)
					if err != nil {
						return "", err
					}
					return "", action.RemoveMember(ctx, api, project, id)
				}},
			{Key: "l", Label: "leave", Noun: "project", Action: action.Get("member.leave"), Changes: true, Create: true,
				Run: func(ctx context.Context, project string, _ Row, _ []string) (string, error) {
					own, err := action.OwnAccount(ctx, api)
					if err != nil {
						return "", err
					}
					return "", action.RemoveMember(ctx, api, project, own.Account.Id)
				}},
		},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			return listPage(ctx, q, action.MemberFetch(api, q.Project, withFilters(q.Filters)))
		}),
	}
}

func accountsView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:      "accounts",
		Short:     "acc",
		Global:    true,
		OpenLabel: "Tokens",
		Title:     "Accounts",
		Action:    "account.list",
		ID:        "account.id",
		Columns: []Column{
			{Title: "NAME", Key: "account.name", NoSort: true},
			{Title: "EMAIL", Key: "account.email", NoSort: true},
			{Title: "TYPE", Key: "account.type", NoSort: true},
			{Title: "STATUS", Key: "account.status", Status: true, NoSort: true},
		},
		Actions: []RowAction{
			{Key: "n", Label: "new", Noun: "service account", Action: action.Get("account.create"), Changes: true, Create: true,
				Form: []Field{
					{Prompt: "Name: ", Required: true},
					{Prompt: "What it may do, as slug=permission,permission separated by spaces: ", Required: true},
				},
				Run: func(ctx context.Context, _ string, _ Row, fields []string) (string, error) {
					input, err := action.AccountInput(ctx, api, fields[0], "", strings.Fields(fields[1]))
					if err != nil {
						return "", err
					}
					_, err = action.CreateAccount(ctx, api, input)
					return "", err
				}},
			{Key: "e", Label: "edit", Noun: "account", Action: action.Get("account.update"), Changes: true,
				Form: []Field{
					{Prompt: "Name: ", Required: true, Initial: func(r Row) string { return text(lookup(r, "account.name")) }},
					{Prompt: "Email (optional): ", Initial: func(r Row) string { return text(lookup(r, "account.email")) }},
					{Prompt: "What a service account may do, as slug=permission,permission separated by spaces; empty keeps it: "},
				},
				Run: func(ctx context.Context, _ string, r Row, fields []string) (string, error) {
					id, err := accountRowID(r)
					if err != nil {
						return "", err
					}
					input, err := action.AccountInput(ctx, api, fields[0], fields[1], strings.Fields(fields[2]))
					if err != nil {
						return "", err
					}
					_, err = action.UpdateAccount(ctx, api, id, input)
					return "", err
				}},
		},
		Filters: []string{"type"},
		Fetch: func(ctx context.Context, q Query) (Page, error) {
			return listPage(ctx, q, action.AccountFetch(api, client.AccountGetParams{}, withFilters(q.Filters)))
		},
		Open: func(r Row) Target {
			return Target{Screen: "tokens", Scope: map[string]string{"account_id": text(lookup(r, "account.id"))}}
		},
	}
}

// tokensView lists the tokens of an account: the one in the account_id filter, else your own.
func tokensView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:   "tokens",
		Short:  "tok",
		Global: true,
		Title:  "Tokens",
		Action: "token.list",
		Columns: []Column{
			{Title: "NAME", Key: "name"},
			{Title: "CREATED", Key: "created_at"},
			{Title: "EXPIRES", Key: "expire_at", NoSort: true},
			{Title: "REVOKED", Key: "revoked_at"},
		},
		Actions: []RowAction{
			{Key: "n", Label: "new", Noun: "token", Action: action.Get("token.create"), Changes: true, Create: true, Copy: true,
				Form: []Field{
					{Prompt: "Name (optional): "},
					{Prompt: "Expires, such as 2027-01-31 or 2027-01-31T12:00:00Z: ", Required: true},
				},
				Run: func(ctx context.Context, _ string, r Row, fields []string) (string, error) {
					expiry, err := action.ParseExpiry(fields[1])
					if err != nil {
						return "", err
					}
					id, err := action.TokenAccountID(ctx, api, text(r["account_id"]))
					if err != nil {
						return "", err
					}
					body, err := action.CreateToken(ctx, api, id, action.Optional(fields[0]), expiry)
					if err != nil {
						return "", err
					}
					var created struct {
						Key string `json:"masked_key"`
					}
					if err := json.Unmarshal(body, &created); err != nil || created.Key == "" {
						return "", errors.New("the token was created, but the answer has no key: it cannot be shown again")
					}
					return created.Key, nil
				}},
			{Key: "ctrl+d", Label: "revoke", Noun: "token", Action: action.Get("token.revoke"), Changes: true,
				Run: func(ctx context.Context, _ string, r Row, _ []string) (string, error) {
					tokenID, err := rowID(r)
					if err != nil {
						return "", err
					}
					accountID, err := uuid.Parse(text(r["account_id"]))
					if err != nil {
						return "", fmt.Errorf("account id: %w", err)
					}
					return "", action.RevokeToken(ctx, api, accountID, tokenID)
				}},
		},
		Filters: []string{"account_id"},
		Fetch: func(ctx context.Context, q Query) (Page, error) {
			id, err := action.TokenAccountID(ctx, api, q.Filters["account_id"])
			if err != nil {
				return Page{}, err
			}
			filters := maps.Clone(q.Filters)
			delete(filters, "account_id")
			return listPage(ctx, q, action.TokenFetch(api, id, withFilters(filters)))
		},
	}
}
