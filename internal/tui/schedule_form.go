package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// The ways a schedule chooses its resources.
const (
	modeSmart    = "smart"
	modeSpecific = "specific"
	modeProject  = "project"
	// customCron is the repeat of an expression typed by the person.
	customCron = "custom"
)

// The titles of the pages the text above the questions depends on.
const (
	pageFilters   = "Filters"
	pageResources = "Resources"
	pageTime      = "Time"
	pageRetention = "Retention"
)

func scheduleForm(api client.ClientWithResponsesInterface) *Form {
	return &Form{
		Noun:   "schedule",
		View:   "schedules",
		Create: action.Get("schedule.create"),
		Update: action.Get("schedule.update"),
		Load: func(ctx context.Context, project string, r Row, seeds []Row) ([]Step, error) {
			if r != nil && r["status"] == "DISABLED" {
				return nil, errors.New("a paused schedule cannot be edited: resume it first")
			}
			c, err := loadCatalog(ctx, api, project, "connections", "resources")
			if err != nil {
				return nil, err
			}
			if len(c.items["connections"]) == 0 {
				return nil, errors.New("a schedule backs up resources of a connection: add a connection first")
			}
			return scheduleSteps(r, seeds, c), nil
		},
		About: func(a Answers, title string) (string, func(context.Context, string) About) {
			return scheduleAbout(api, a, title)
		},
		Submit: func(ctx context.Context, project string, r Row, a Answers) (Result, error) {
			return saveSchedule(ctx, api, project, r, a)
		},
	}
}

// resourceSchedule is the schedule form of the resources screen: it starts from the chosen resources.
func resourceSchedule(api client.ClientWithResponsesInterface) *Form {
	form := scheduleForm(api)
	form.Seeded, form.Update = true, action.Action{}
	return form
}

// numberChoices are the numbers as options of a pick list.
func numberChoices(numbers []int, label func(n int) string) []Choice {
	out := make([]Choice, len(numbers))
	for i, n := range numbers {
		out[i] = Choice{label(n), strconv.Itoa(n)}
	}
	return out
}

// clock reads HH:MM.
func clock(answer string) (hour, minute int, err error) {
	at, err := time.Parse("15:04", answer)
	return at.Hour(), at.Minute(), err
}

// scheduleSteps are the pages of the form, filled in from the schedule, or with the resources it starts from.
func scheduleSteps(r Row, seeds []Row, c *catalog) []Step {
	selector := asMap(r["selector"])
	picked := func(key string) []string { return texts(selector[key]) }
	mode, chosen := modeSmart, picked("resource_ids")
	for _, seed := range seeds {
		chosen = append(chosen, text(seed["id"]))
	}
	smart := slices.ContainsFunc([]string{"connection_ids", "resource_types", "provider_regions", "regions", "tags"}, func(k string) bool { return len(picked(k)) > 0 })
	switch {
	case len(chosen) > 0:
		mode = modeSpecific
	case r != nil && !smart:
		mode = modeProject
	}

	frequency, known := action.ParseFrequency(cmp.Or(text(r["cron_expression"]), "0 2 * * *"))
	repeat, custom := frequency.Repeat, ""
	if !known {
		repeat, custom = customCron, text(r["cron_expression"])
		frequency = action.Frequency{Hour: 2}
	}
	weekdays := frequency.Weekdays
	if len(weekdays) == 0 {
		weekdays = []int{1, 2, 3, 4, 5}
	}
	days := make([]string, len(weekdays))
	for i, d := range weekdays {
		days[i] = strconv.Itoa(d)
	}
	at := fmt.Sprintf("%02d:%02d", frequency.Hour, frequency.Minute)
	monthDays := make([]int, 31)
	for i := range monthDays {
		monthDays[i] = i + 1
	}

	retention := asMap(asMap(asMap(r["settings"])["backup"])["retention"])
	keepDays, keepAmount := text(retention["days"]), text(retention["amount"])
	if r == nil {
		keepDays = "7"
	}

	is := func(key string, values ...string) func(Answers) bool {
		return func(a Answers) bool { return !slices.Contains(values, a.one(key)) }
	}
	timeField := func(key string) Field {
		return Field{Key: key, Prompt: "Time (UTC)", Help: "Such as 02:00", Required: true, Initial: []string{at}, Refuse: func(answer string) string {
			if _, _, err := clock(answer); err != nil {
				return "write the time as HH:MM, from 00:00 to 23:59"
			}
			return ""
		}}
	}
	number := func(answer string) string {
		if n, err := strconv.Atoi(answer); err != nil || n < 1 {
			return "a whole number from 1, or nothing"
		}
		return ""
	}

	filters := Step{Title: pageFilters, Skip: is("mode", modeSmart), Refuse: func(a Answers) string {
		if !smartFields(a).ChoosesResources() {
			return "pick at least one filter, or press esc and choose every resource"
		}
		return ""
	}}
	for _, f := range []Field{
		{Key: "resource_types", Prompt: "Resource types", Choices: c.choices("resource_types")},
		{Key: "connection_ids", Prompt: "Connections", Choices: c.choices("connections")},
		{Key: "provider_regions", Prompt: "Regions", Choices: c.choices("regions")},
		{Key: "tags", Prompt: "Tags", Help: "A resource must have every tag you pick", Choices: c.choices("tags")},
		// The form does not offer the platform's own region names, but keeps those a schedule has.
		{Key: "regions", Prompt: "Region groups"},
	} {
		gone := ""
		if f.Key == "connection_ids" {
			gone = "Deleted connection"
		}
		f.Many, f.Initial = true, picked(f.Key)
		if f.Choices = with(f.Choices, f.Initial, gone); len(f.Choices) > 0 {
			filters.Fields = append(filters.Fields, f)
		}
	}
	modes := []Choice{
		{"Smart Select: every resource that matches filters, also those added later", modeSmart},
		{"Specific resources: only the ones you pick", modeSpecific},
		{"Every resource of the project, also those added later", modeProject},
	}
	resources := with(c.choices("resources"), chosen, "Deleted resource")
	if len(resources) == 0 {
		modes = slices.Delete(modes, 1, 2)
	}

	return []Step{
		{Title: "Name", Fields: []Field{
			{Key: "name", Prompt: "Name", Required: true, Initial: []string{text(r["name"])}},
			{Key: "mode", Prompt: "What to back up", Choices: modes, Initial: []string{mode}},
		}},
		filters,
		{Title: pageResources, Skip: is("mode", modeSpecific), Fields: []Field{
			{Key: "resource_ids", Prompt: "Resources", Help: "Type / to find by name, type, connection or region", Many: true, Required: true, Choices: resources, Initial: chosen},
		}},
		{Title: "Frequency", Fields: []Field{{Key: "repeat", Prompt: "Repeat", Initial: []string{repeat}, Choices: []Choice{
			{"Hourly", action.RepeatHourly}, {"Daily", action.RepeatDaily}, {"Weekly", action.RepeatWeekly}, {"Monthly", action.RepeatMonthly}, {"Cron expression", customCron},
		}}}},
		{Title: pageTime, Skip: is("repeat", action.RepeatHourly), Fields: []Field{
			{Key: "every", Prompt: "Every", Initial: []string{strconv.Itoa(max(frequency.Every, 1))}, Choices: numberChoices(action.Intervals, func(n int) string { return plural(n, "hour") })},
			{Key: "minute", Prompt: "At minute", Help: "From 0 to 59", Required: true, Initial: []string{strconv.Itoa(frequency.Minute)}, Refuse: func(answer string) string {
				if n, err := strconv.Atoi(answer); err != nil || n < 0 || n > 59 {
					return "a minute from 0 to 59"
				}
				return ""
			}},
		}},
		{Title: pageTime, Skip: is("repeat", action.RepeatDaily), Fields: []Field{timeField("daily_at")}},
		{Title: pageTime, Skip: is("repeat", action.RepeatWeekly), Fields: []Field{
			{Key: "weekdays", Prompt: "Days", Many: true, Required: true, Initial: days, Choices: numberChoices([]int{1, 2, 3, 4, 5, 6, 0}, func(n int) string { return time.Weekday(n).String() })},
			timeField("weekly_at"),
		}},
		{Title: pageTime, Skip: is("repeat", action.RepeatMonthly), Fields: []Field{
			{Key: "day", Prompt: "Day of the month", Help: "A month without this day is skipped", Initial: []string{strconv.Itoa(max(frequency.Day, 1))}, Choices: numberChoices(monthDays, strconv.Itoa)},
			timeField("monthly_at"),
		}},
		{Title: pageTime, Skip: is("repeat", customCron), Fields: []Field{
			{Key: "cron", Prompt: "Cron expression (UTC)", Help: "Minute, hour, day of month, month, day of week, such as 0 2 * * 1-5", Required: true, Initial: []string{custom}, Refuse: func(answer string) string {
				if _, err := action.NextRuns(answer, time.Now().UTC(), 1); err != nil {
					return "not a cron expression: it has five fields, such as 0 2 * * 1-5"
				}
				return ""
			}},
		}},
		{Title: pageRetention, Refuse: func(a Answers) string {
			if a.one("amount") != "" && a.one("days") == "" {
				return "give the days too: a number of backups alone is not a retention"
			}
			return ""
		}, Fields: []Field{
			{Key: "days", Prompt: "Delete backups after this many days", Help: "Empty keeps every backup until you delete it yourself", Initial: []string{keepDays}, Refuse: number},
			{Key: "amount", Prompt: "Keep at most this many backups (optional)", Help: "Older ones are deleted first", Initial: []string{keepAmount}, Refuse: number},
		}},
	}
}

// smartFields are the filters of a smart selection.
func smartFields(a Answers) action.ScheduleFields {
	return action.ScheduleFields{
		ConnectionIDs: a["connection_ids"], ResourceTypes: a["resource_types"], ProviderRegions: a["provider_regions"], Regions: a["regions"], Tags: a["tags"],
	}
}

// scheduleCron is the cron expression the answers make; empty while an answer is missing or wrong.
func scheduleCron(a Answers) string {
	f := action.Frequency{Repeat: a.one("repeat")}
	if f.Repeat == customCron {
		return a.one("cron")
	}
	var err error
	if f.Repeat == action.RepeatHourly {
		f.Every, _ = strconv.Atoi(a.one("every"))
		f.Minute, err = strconv.Atoi(a.one("minute"))
	} else {
		f.Hour, f.Minute, err = clock(a.one(f.Repeat + "_at"))
	}
	for _, day := range a["weekdays"] {
		n, _ := strconv.Atoi(day)
		f.Weekdays = append(f.Weekdays, n)
	}
	slices.Sort(f.Weekdays)
	f.Day, _ = strconv.Atoi(a.one("day"))
	if err != nil || (f.Repeat == action.RepeatWeekly && len(f.Weekdays) == 0) {
		return ""
	}
	return f.Cron()
}

// scheduleAbout is what the filters match now, or when the schedule runs next.
func scheduleAbout(api client.ClientWithResponsesInterface, a Answers, title string) (string, func(context.Context, string) About) {
	switch title {
	case pageFilters:
		fields := smartFields(a)
		selector := map[string]any{}
		for key, values := range map[string][]string{
			"connection_ids": fields.ConnectionIDs, "resource_types": fields.ResourceTypes, "provider_regions": fields.ProviderRegions, "regions": fields.Regions, "tags": fields.Tags,
		} {
			list := make([]any, len(values))
			for i, v := range values {
				list[i] = v
			}
			selector[key] = list
		}
		filters := scheduleFilters(selector)
		return title + strings.Join(pairs(filters, nil), "&"), func(ctx context.Context, project string) About {
			hint := faint.Render("Different filters must all match; values of one filter are alternatives.")
			if !fields.ChoosesResources() {
				return About{Text: "Pick at least one filter\n" + hint}
			}
			page, err := listPage(ctx, Query{Page: 1, PerPage: 3}, action.ResourceFetch(api, project, client.ResourceGetParams{}, withFilters(filters)))
			if err != nil {
				return About{Text: "Could not count the matching resources: " + clean(err.Error())}
			}
			return About{Text: matches(page) + "\n" + hint}
		}
	case pageResources:
		n := len(a["resource_ids"])
		return title + strconv.Itoa(n), func(context.Context, string) About {
			return About{Text: bold.Render(plural(n, "resource") + " selected")}
		}
	case pageTime, pageRetention:
		cron := scheduleCron(a)
		return title + cron, func(context.Context, string) About {
			runs, err := action.NextRuns(cron, time.Now().UTC(), 3)
			if err != nil {
				return About{}
			}
			return About{Text: bold.Render(clean(action.DescribeCron(cron))) + faint.Render("  "+clean(cron)) + "\nNext runs: " + action.FormatRuns(runs)}
		}
	}
	return title, nil
}

// matches is how many resources the filters match, with the first of them.
func matches(page Page) string {
	switch page.Total {
	case 0:
		return statusColour("ATTENTION").Render("No resources match these filters")
	case 1:
		return bold.Render("1 resource matches") + ": " + rowName(page.Rows[0])
	}
	var names []string
	for _, r := range page.Rows[:min(3, len(page.Rows))] {
		names = append(names, rowName(r))
	}
	out := bold.Render(strconv.Itoa(page.Total)+" resources match") + ": " + strings.Join(names, ", ")
	if more := page.Total - len(names); more > 0 {
		out += fmt.Sprintf(" +%d more", more)
	}
	return out
}

// backupPairs are the backup types a schedule is sent with, as the web form does it: those it has, and the first type of every other resource type.
func backupPairs(types client.ExternalTypes, r Row) []string {
	backup := asMap(asMap(r["settings"])["backup"])
	saved, _ := backup["backup_type"].([]any)
	// A schedule that exports its snapshots takes no other backup type.
	if transfer := asMap(asMap(r["settings"])["transfer"]); len(transfer) > 0 && len(saved) > 0 {
		return nil
	}
	has := map[string]bool{}
	var out []string
	for _, item := range saved {
		one := asMap(item)
		has[text(one["resource_type"])] = true
		out = append(out, text(one["resource_type"])+"="+text(one["backup_type"]))
	}
	for _, one := range types.BackupType {
		if !has[one.ResourceType] && len(one.BackupType) > 0 {
			out = append(out, one.ResourceType+"="+one.BackupType[0])
		}
	}
	if len(out) == len(saved) {
		return nil
	}
	return out
}

func saveSchedule(ctx context.Context, api client.ClientWithResponsesInterface, project string, r Row, a Answers) (Result, error) {
	types, err := readTypes(ctx, api)
	if err != nil {
		return Result{}, err
	}
	fields := action.ScheduleFields{WholeProject: a.one("mode") == modeProject}
	switch a.one("mode") {
	case modeSmart:
		fields = smartFields(a)
	case modeSpecific:
		fields.ResourceIDs = a["resource_ids"]
	}
	// Every list is sent, so an edit clears those the person left empty.
	for _, list := range []*[]string{&fields.ConnectionIDs, &fields.Regions, &fields.ProviderRegions, &fields.ResourceTypes, &fields.Tags, &fields.ResourceIDs} {
		if *list == nil {
			*list = []string{}
		}
	}
	if a.one("mode") == modeSmart {
		selector, err := fields.Selector()
		if err != nil {
			return Result{}, err
		}
		count, err := action.CountResources(ctx, api, project, selector)
		if err != nil {
			return Result{}, err
		}
		if count == 0 {
			return Result{}, errors.New("no resources match the filters: press esc to change them")
		}
	}
	fields.Name, fields.Frequency = a.one("name"), scheduleCron(a)
	fields.BackupTypes = backupPairs(types, r)
	if fields.RetentionDays, err = optionalInt(a.one("days")); err != nil {
		return Result{}, fmt.Errorf("retention days: %w", err)
	}
	if fields.RetentionAmount, err = optionalInt(a.one("amount")); err != nil {
		return Result{}, fmt.Errorf("retention amount: %w", err)
	}
	if r != nil {
		fields.KeepForever = fields.RetentionDays == nil
		fields.NoAmount = fields.RetentionAmount == nil
	}
	patch, err := fields.Patch()
	if err != nil {
		return Result{}, err
	}

	if r != nil {
		id, err := rowID(r)
		if err != nil {
			return Result{}, err
		}
		_, err = action.UpdateSchedule(ctx, api, project, id, patch)
		return Result{ID: id.String()}, err
	}
	body, err := action.CreateSchedule(ctx, api, project, patch)
	if err != nil {
		return Result{}, err
	}
	var saved struct{ ID string }
	if err := json.Unmarshal(body, &saved); err != nil {
		return Result{Note: "The answer of the platform is not readable"}, nil
	}
	return Result{ID: saved.ID}, nil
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
