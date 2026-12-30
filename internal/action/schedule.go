package action

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	jsonpatch "github.com/evanphx/json-patch/v5"
	"github.com/google/uuid"
	"github.com/robfig/cron/v3"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// ErrSchedulePaused is returned when a paused schedule is edited: it must be resumed first, and it never is by itself.
var ErrSchedulePaused = errors.New("the schedule is paused")

// presets are the frequencies in UTC that a cron expression need not be written for.
var presets = map[string]string{
	"hourly":  "0 * * * *",
	"daily":   "0 0 * * *",
	"weekly":  "0 0 * * 0",
	"monthly": "0 0 1 * *",
}

// ScheduleFields are the fields of a schedule that the flags and the form know. A field left empty is not in the patch, so the schedule keeps its value.
type ScheduleFields struct {
	Name string
	// Frequency is a preset or a cron expression in UTC.
	Frequency string
	// The selector lists: nil leaves the list as it is, an empty list clears it.
	ConnectionIDs, Regions, ProviderRegions, ResourceTypes, Tags, ResourceIDs []string
	// WholeProject clears every list: the selector then matches every resource of the project.
	WholeProject bool
	// BackupTypes are `resource_type=backup_type`; nil leaves them as they are.
	BackupTypes                    []string
	RetentionDays, RetentionAmount *int
	// KeepForever removes the retention, and NoAmount its cap: the edit of a schedule that has them.
	KeepForever, NoAmount bool
	// CopyRegion is the provider region each backup is copied to, and ExportBucket the bucket that receives database dumps; nil leaves them as they are, empty removes them.
	CopyRegion, ExportBucket *string
}

// CronOf is the cron expression of a preset; anything else is returned as it is.
func CronOf(frequency string) string { return cmp.Or(presets[frequency], frequency) }

// NextRuns returns the next n runs of a cron expression in UTC, read as the platform reads it: a five field expression runs at second 0.
func NextRuns(expression string, from time.Time, n int) ([]time.Time, error) {
	if strings.Count(expression, " ") == 4 {
		expression = "0 " + expression
	}
	parser := cron.NewParser(cron.Second | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)
	schedule, err := parser.Parse(expression)
	if err != nil {
		return nil, fmt.Errorf("%w: cron expression: %w", cli.ErrUsage, err)
	}
	runs := make([]time.Time, n)
	for i := range runs {
		from = schedule.Next(from)
		runs[i] = from
	}
	return runs, nil
}

// FormatRuns is the runs on one line, in UTC.
func FormatRuns(runs []time.Time) string {
	times := make([]string, len(runs))
	for i, run := range runs {
		times[i] = run.UTC().Format("2006-01-02 15:04 MST")
	}
	return strings.Join(times, ", ")
}

// given is a list of the selector; nil, so left alone, when it was not given.
func given(values []string) *[]string {
	if values == nil {
		return nil
	}
	return &values
}

// uuids parses a list of ids; it is nil, so left alone, when the list was not given.
func uuids(what string, values []string) (*[]uuid.UUID, error) {
	if values == nil {
		return nil, nil
	}
	out := make([]uuid.UUID, len(values))
	for i, v := range values {
		var err error
		if out[i], err = uuid.Parse(v); err != nil {
			return nil, fmt.Errorf("%w: %s %q: %w", cli.ErrUsage, what, v, err)
		}
	}
	return &out, nil
}

// ChoosesResources tells whether any selector list has a value; the whole project is not a choice.
func (f ScheduleFields) ChoosesResources() bool {
	return slices.ContainsFunc([][]string{f.ConnectionIDs, f.Regions, f.ProviderRegions, f.ResourceTypes, f.Tags, f.ResourceIDs}, func(l []string) bool { return len(l) > 0 })
}

// Selector is the selector the fields describe: the lists that were given, or every list empty for the whole project.
func (f ScheduleFields) Selector() (client.ScheduleSelector, error) {
	if f.WholeProject {
		f.ConnectionIDs, f.Regions, f.ProviderRegions, f.ResourceTypes, f.Tags, f.ResourceIDs = []string{}, []string{}, []string{}, []string{}, []string{}, []string{}
	}
	selector := client.ScheduleSelector{
		Regions: given(f.Regions), ProviderRegions: given(f.ProviderRegions), ResourceTypes: given(f.ResourceTypes), Tags: given(f.Tags),
	}
	var err error
	if selector.ConnectionIds, err = uuids("connection id", f.ConnectionIDs); err != nil {
		return selector, err
	}
	if selector.ResourceIds, err = uuids("resource id", f.ResourceIDs); err != nil {
		return selector, err
	}
	return selector, nil
}

// Patch is a JSON merge patch of the fields that were given. Applied to the schedule the API returned, it keeps every field the CLI does not know.
func (f ScheduleFields) Patch() ([]byte, error) {
	selector, err := f.Selector()
	if err != nil {
		return nil, err
	}
	patch := map[string]any{}
	if f.Name != "" {
		patch["name"] = f.Name
	}
	if f.Frequency != "" {
		patch["cron_expression"] = CronOf(f.Frequency)
	}
	if given, err := json.Marshal(selector); err != nil {
		return nil, fmt.Errorf("encode selector: %w", err)
	} else if string(given) != "{}" {
		patch["selector"] = json.RawMessage(given)
	}

	backup := map[string]any{}
	if f.BackupTypes != nil {
		items := make([]client.BackupTypeItem, len(f.BackupTypes))
		for i, pair := range f.BackupTypes {
			resourceType, backupType, ok := strings.Cut(pair, "=")
			if !ok {
				return nil, fmt.Errorf("%w: backup type %q is not resource_type=backup_type", cli.ErrUsage, pair)
			}
			items[i] = client.BackupTypeItem{ResourceType: resourceType, BackupType: backupType}
		}
		backup["backup_type"] = items
	}
	retention := map[string]any{}
	if f.RetentionDays != nil {
		retention["days"] = *f.RetentionDays
	}
	if f.RetentionAmount != nil {
		retention["amount"] = *f.RetentionAmount
	}
	if f.NoAmount {
		retention["amount"] = nil
	}
	if f.KeepForever {
		backup["retention"] = nil
	} else if len(retention) > 0 {
		backup["retention"] = retention
	}
	transfer := map[string]any{}
	if f.CopyRegion != nil && *f.CopyRegion != "" {
		transfer["region"] = *f.CopyRegion
	} else if f.CopyRegion != nil {
		// A vault needs a region.
		transfer["region"], transfer["vault"] = nil, nil
	}
	if f.ExportBucket != nil && *f.ExportBucket != "" {
		transfer["database_dump"] = map[string]any{"object_storage": map[string]any{"bucket": *f.ExportBucket}}
	} else if f.ExportBucket != nil {
		transfer["database_dump"] = nil
	}
	settings := map[string]any{}
	if len(backup) > 0 {
		settings["backup"] = backup
	}
	if len(transfer) > 0 {
		settings["transfer"] = transfer
	}
	if len(settings) > 0 {
		patch["settings"] = settings
	}

	body, err := json.Marshal(patch)
	if err != nil {
		return nil, fmt.Errorf("encode schedule: %w", err)
	}
	return body, nil
}

// filter is the list as a query parameter: nil when it is empty, because the API refuses a parameter without a value.
func filter[T any](list *[]T) *[]T {
	if list == nil || len(*list) == 0 {
		return nil
	}
	return list
}

// CountResources is how many resources the selector matches. The API cannot filter resources by id, so with resource ids the matches are listed and the chosen ones counted.
func CountResources(ctx context.Context, api client.ClientWithResponsesInterface, slug string, selector client.ScheduleSelector) (int, error) {
	params := client.ResourceGetParams{
		ConnectionId: filter(selector.ConnectionIds), Region: filter(selector.Regions), ProviderRegion: filter(selector.ProviderRegions),
		ResourceType: filter(selector.ResourceTypes), Tags: filter(selector.Tags),
	}
	var list listBody
	if selector.ResourceIds == nil || len(*selector.ResourceIds) == 0 {
		page, one := 1, 1
		body, status, err := ResourceFetch(api, slug, params)(ctx, &client.Pagination{Page: &page, PerPage: &one})
		if err != nil {
			return 0, fmt.Errorf("count resources: %w", err)
		}
		if err := cli.CheckStatus(status, body); err != nil {
			return 0, fmt.Errorf("count resources: %w", err)
		}
		if err := json.Unmarshal(body, &list); err != nil {
			return 0, fmt.Errorf("count resources: parse: %w", err)
		}
		return list.Meta.Total, nil
	}

	body, err := ListAll(ctx, ResourceFetch(api, slug, params))
	if err != nil {
		return 0, fmt.Errorf("count resources: %w", err)
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return 0, fmt.Errorf("count resources: parse: %w", err)
	}
	var count int
	for _, item := range list.Data {
		var found struct {
			ID uuid.UUID `json:"id"`
		}
		if err := json.Unmarshal(item, &found); err != nil {
			return 0, fmt.Errorf("count resources: parse item: %w", err)
		}
		if slices.Contains(*selector.ResourceIds, found.ID) {
			count++
		}
	}
	return count, nil
}

// CreateSchedule creates the schedule from the body as it is and returns the schedule the API made.
func CreateSchedule(ctx context.Context, api client.ClientWithResponsesInterface, slug string, body []byte) ([]byte, error) {
	resp, err := api.SchedulePostWithBodyWithResponse(ctx, slug, &client.SchedulePostParams{}, "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, failed("create schedule", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("create schedule: %w", err)
	}
	return resp.Body, nil
}

// UpdateSchedule applies the merge patch to the schedule as the API returns it now, and sends the result back, so fields the CLI does not know stay. A paused schedule is refused.
func UpdateSchedule(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID, patch []byte) ([]byte, error) {
	schedule, err := readEditable(ctx, api, slug, id)
	if err != nil {
		return nil, err
	}
	current, err := json.Marshal(schedule)
	if err != nil {
		return nil, fmt.Errorf("encode schedule: %w", err)
	}
	body, err := jsonpatch.MergePatch(current, patch)
	if err != nil {
		return nil, fmt.Errorf("%w: apply the changes to the schedule: %w", cli.ErrUsage, err)
	}
	return putSchedule(ctx, api, slug, id, body)
}
