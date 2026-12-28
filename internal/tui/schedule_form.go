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
		Steps:  scheduleSteps,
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
		Submit: func(ctx context.Context, project string, _ Row, answers []string) (Result, error) {
			fields, err := scheduleFields(answers)
			if err != nil {
				return Result{}, err
			}
			patch, err := fields.Patch()
			if err != nil {
				return Result{}, err
			}
			_, err = action.CreateSchedule(ctx, api, project, patch)
			return Result{}, err
		},
	}
}

// scheduleSteps are the questions of the form.
func scheduleSteps(Row) []Step {
	number := func(answer string) string {
		if _, err := strconv.Atoi(answer); answer != "" && err != nil {
			return "A whole number, or nothing"
		}
		return ""
	}

	return []Step{
		stepName:            {Prompt: "Name (empty: the API names it)"},
		stepConnections:     {Prompt: "Connection ids, separated by commas (empty: any)"},
		stepRegions:         {Prompt: "Regions, such as europe-west (empty: any)"},
		stepProviderRegions: {Prompt: "Provider regions, such as eu-west-1 (empty: any)"},
		stepResourceTypes:   {Prompt: "Resource types (empty: any)"},
		stepTags:            {Prompt: "Tags as key or key:value; a resource needs all of them (empty: any)"},
		stepResourceIDs:     {Prompt: "Resource ids, one by one (empty: any)"},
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
			Prompt: "Frequency in UTC: hourly, daily, weekly, monthly, or a cron expression",
			Refuse: func(answer string) string {
				if _, err := action.NextRuns(action.CronOf(answer), time.Now().UTC(), 1); err != nil {
					return "Not a preset or a cron expression"
				}
				return ""
			},
		},
		stepBackupTypes: {
			Prompt: "Backup types as resource_type=backup_type, separated by spaces",
			Refuse: func(answer string) string {
				if answer == "" {
					return "A schedule needs at least one backup type"
				}
				if slices.ContainsFunc(strings.Fields(answer), func(pair string) bool { return !strings.Contains(pair, "=") }) {
					return "Write resource_type=backup_type, separated by spaces"
				}
				return ""
			},
		},
		stepRetentionDays:   {Prompt: "Retention days: delete backups older than this many days (empty: keep them)", Refuse: number},
		stepRetentionAmount: {Prompt: "Retention amount: keep at most this many of the newest backups (empty: no cap)", Refuse: number},
	}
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
