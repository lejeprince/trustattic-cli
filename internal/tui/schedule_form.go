package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// The steps of the schedule form, in order.
const (
	stepName = iota
	stepConnections
	stepRegions
	stepProviderRegions
	stepResourceTypes
	stepTags
	stepResourceIDs
	stepWholeProject
	stepFrequency
	stepBackupTypes
	stepRetentionDays
	stepRetentionAmount
)

func scheduleForm(api client.ClientWithResponsesInterface) *Form {
	return &Form{
		Noun:   "schedule",
		Create: action.Get("schedule.create"),
		Update: action.Get("schedule.update"),
		Steps:  scheduleSteps,
		Paused: func(r Row) bool { return r["status"] == string(client.DISABLED) },
		Resume: "schedule.resume",
		Check: func(ctx context.Context, project string, answers []string, answered int) string {
			fields, err := scheduleFields(answers)
			if err != nil {
				return err.Error()
			}
			switch {
			case answered >= stepConnections && answered <= stepResourceIDs:
				selector, err := fields.Selector()
				if err != nil {
					return err.Error()
				}
				count, err := action.CountResources(ctx, api, project, selector)
				if err != nil {
					return "Could not count the matching resources: " + err.Error()
				}
				if count == 1 {
					return "Matches 1 resource"
				}
				return fmt.Sprintf("Matches %d resources", count)
			case answered == stepFrequency:
				runs, err := action.NextRuns(action.CronOf(fields.Frequency), time.Now().UTC(), 3)
				if err != nil {
					return err.Error()
				}
				return "Next runs: " + action.FormatRuns(runs)
			}
			return ""
		},
		Submit: func(ctx context.Context, project string, r Row, answers []string) (string, error) {
			fields, err := scheduleFields(answers)
			if err != nil {
				return "", err
			}
			patch, err := fields.Patch()
			if err != nil {
				return "", err
			}
			if r == nil {
				_, err = action.CreateSchedule(ctx, api, project, patch)
				return "", err
			}
			id, err := rowID(r)
			if err != nil {
				return "", err
			}
			_, err = action.UpdateSchedule(ctx, api, project, id, patch)
			return "", err
		},
	}
}

// scheduleSteps are the questions of the form, filled in from the schedule when there is one.
func scheduleSteps(r Row) []Step {
	var backupTypes []string
	items, _ := lookup(r, "settings.backup.backup_type").([]any)
	for _, item := range items {
		pair, _ := item.(map[string]any)
		backupTypes = append(backupTypes, text(pair["resource_type"])+"="+text(pair["backup_type"]))
	}
	daysEmpty, amountEmpty := "keep them", "no cap"
	if r != nil {
		daysEmpty = "leave as it is; schedule update --file with null removes it"
		amountEmpty = daysEmpty
	}
	number := func(answer string) string {
		if _, err := strconv.Atoi(answer); answer != "" && err != nil {
			return "A whole number, or nothing"
		}
		return ""
	}

	return []Step{
		stepName:            {Prompt: "Name (empty: the API names it)", Initial: text(r["name"])},
		stepConnections:     {Prompt: "Connection ids, separated by commas (empty: any)", Initial: listAt(r, "selector.connection_ids")},
		stepRegions:         {Prompt: "Regions, such as europe-west (empty: any)", Initial: listAt(r, "selector.regions")},
		stepProviderRegions: {Prompt: "Provider regions, such as eu-west-1 (empty: any)", Initial: listAt(r, "selector.provider_regions")},
		stepResourceTypes:   {Prompt: "Resource types (empty: any)", Initial: listAt(r, "selector.resource_types")},
		stepTags:            {Prompt: "Tags as key or key:value; a resource needs all of them (empty: any)", Initial: listAt(r, "selector.tags")},
		stepResourceIDs:     {Prompt: "Resource ids, one by one (empty: any)", Initial: listAt(r, "selector.resource_ids")},
		stepWholeProject: {
			Prompt: "No resource is chosen, so every resource of the project is backed up, and each one added later. Type yes to confirm",
			Skip: func(answers []string) bool {
				return slices.ContainsFunc(answers[stepConnections:stepWholeProject], func(a string) bool { return a != "" })
			},
			Refuse: func(answer string) string {
				if answer != "yes" {
					return "Type yes to back up every resource, or press up to choose some"
				}
				return ""
			},
		},
		stepFrequency: {
			Prompt:  "Frequency in UTC: hourly, daily, weekly, monthly, or a cron expression",
			Initial: text(r["cron_expression"]),
			Refuse: func(answer string) string {
				if _, err := action.NextRuns(action.CronOf(answer), time.Now().UTC(), 1); err != nil {
					return "Not a preset or a cron expression"
				}
				return ""
			},
		},
		stepBackupTypes: {
			Prompt:  "Backup types as resource_type=backup_type, separated by spaces",
			Initial: strings.Join(backupTypes, " "),
			Refuse: func(answer string) string {
				if answer == "" && r == nil {
					return "A schedule needs at least one backup type"
				}
				if slices.ContainsFunc(strings.Fields(answer), func(pair string) bool { return !strings.Contains(pair, "=") }) {
					return "Write resource_type=backup_type, separated by spaces"
				}
				return ""
			},
		},
		stepRetentionDays:   {Prompt: "Retention days: delete backups older than this many days (empty: " + daysEmpty + ")", Initial: text(lookup(r, "settings.backup.retention.days")), Refuse: number},
		stepRetentionAmount: {Prompt: "Retention amount: keep at most this many of the newest backups (empty: " + amountEmpty + ")", Initial: text(lookup(r, "settings.backup.retention.amount")), Refuse: number},
	}
}

// listAt is a list of the row as it is typed, empty for an empty list.
func listAt(r Row, key string) string {
	if items, _ := lookup(r, key).([]any); len(items) == 0 {
		return ""
	}
	return text(lookup(r, key))
}

// scheduleFields are the fields the answers make; a list that was left empty is cleared.
func scheduleFields(answers []string) (action.ScheduleFields, error) {
	list := func(answer string) []string {
		out := []string{}
		for _, v := range strings.Split(answer, ",") {
			if v = strings.TrimSpace(v); v != "" {
				out = append(out, v)
			}
		}
		return out
	}
	fields := action.ScheduleFields{
		Name: answers[stepName], Frequency: answers[stepFrequency], WholeProject: answers[stepWholeProject] == "yes",
		ConnectionIDs: list(answers[stepConnections]), Regions: list(answers[stepRegions]), ProviderRegions: list(answers[stepProviderRegions]),
		ResourceTypes: list(answers[stepResourceTypes]), Tags: list(answers[stepTags]), ResourceIDs: list(answers[stepResourceIDs]),
	}
	if answers[stepBackupTypes] != "" {
		fields.BackupTypes = strings.Fields(answers[stepBackupTypes])
	}
	var err error
	if fields.RetentionDays, err = optionalInt(answers[stepRetentionDays]); err != nil {
		return fields, fmt.Errorf("retention days: %w", err)
	}
	if fields.RetentionAmount, err = optionalInt(answers[stepRetentionAmount]); err != nil {
		return fields, fmt.Errorf("retention amount: %w", err)
	}
	return fields, nil
}

// optionalInt is nil for an empty answer.
func optionalInt(answer string) (*int, error) {
	if answer == "" {
		return nil, nil
	}
	n, err := strconv.Atoi(answer)
	if err != nil {
		return nil, err
	}
	return &n, nil
}
