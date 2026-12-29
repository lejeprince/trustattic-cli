package action

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The ways a schedule repeats that need no cron expression.
const (
	RepeatHourly  = "hourly"
	RepeatDaily   = "daily"
	RepeatWeekly  = "weekly"
	RepeatMonthly = "monthly"
)

// Intervals are the hours an hourly schedule can wait between runs: they divide a day.
var Intervals = []int{1, 2, 3, 4, 6, 8, 12}

// Frequency is a cron expression in the words a person uses. All times are UTC.
type Frequency struct {
	Repeat string
	// Every is the hours between the runs of an hourly schedule.
	Every        int
	Hour, Minute int
	// Weekdays are the days of a weekly schedule, 0 for Sunday.
	Weekdays []int
	// Day is the day of the month of a monthly schedule.
	Day int
}

// Cron is the cron expression of the frequency.
func (f Frequency) Cron() string {
	switch f.Repeat {
	case RepeatHourly:
		if f.Every > 1 {
			return fmt.Sprintf("%d */%d * * *", f.Minute, f.Every)
		}
		return fmt.Sprintf("%d * * * *", f.Minute)
	case RepeatWeekly:
		days := make([]string, len(f.Weekdays))
		for i, day := range f.Weekdays {
			days[i] = strconv.Itoa(day)
		}
		return fmt.Sprintf("%d %d * * %s", f.Minute, f.Hour, strings.Join(days, ","))
	case RepeatMonthly:
		return fmt.Sprintf("%d %d %d * *", f.Minute, f.Hour, f.Day)
	}
	return fmt.Sprintf("%d %d * * *", f.Minute, f.Hour)
}

// cronNumbers are the numbers of a cron field written as numbers, ranges and commas; false for anything else.
func cronNumbers(field string, low, high int) ([]int, bool) {
	var out []int
	for _, part := range strings.Split(field, ",") {
		first, last, isRange := strings.Cut(part, "-")
		if !isRange {
			last = first
		}
		from, err := strconv.Atoi(first)
		to, err2 := strconv.Atoi(last)
		if err != nil || err2 != nil || from < low || to > high || from > to {
			return nil, false
		}
		for n := from; n <= to; n++ {
			out = append(out, n)
		}
	}
	return slices.Compact(slices.Sorted(slices.Values(out))), true
}

// ParseFrequency reads a cron expression a Frequency can say; false for any other expression.
func ParseFrequency(expression string) (Frequency, bool) {
	fields := strings.Fields(expression)
	if len(fields) != 5 || fields[3] != "*" {
		return Frequency{}, false
	}
	minutes, ok := cronNumbers(fields[0], 0, 59)
	if !ok || len(minutes) != 1 {
		return Frequency{}, false
	}
	f := Frequency{Minute: minutes[0]}
	everyDay := fields[2] == "*" && fields[4] == "*"

	hours, plain := cronNumbers(fields[1], 0, 23)
	switch {
	case fields[1] == "*":
		f.Every = 1
	case strings.HasPrefix(fields[1], "*/"):
		f.Every, _ = strconv.Atoi(fields[1][2:])
	case plain && len(hours) > 1 && hours[0] == 0:
		// 0,6,12,18 is every 6 hours too.
		f.Every = hours[1]
		for i, hour := range hours {
			if hour != i*f.Every || len(hours)*f.Every != 24 {
				return Frequency{}, false
			}
		}
	}
	if f.Every != 0 {
		f.Repeat = RepeatHourly
		return f, everyDay && slices.Contains(Intervals, f.Every)
	}
	if !plain || len(hours) != 1 {
		return Frequency{}, false
	}
	f.Hour = hours[0]

	switch {
	case everyDay:
		f.Repeat = RepeatDaily
		return f, true
	case fields[2] == "*":
		f.Repeat = RepeatWeekly
		f.Weekdays, ok = cronNumbers(fields[4], 0, 6)
		return f, ok
	case fields[4] == "*":
		days, ok := cronNumbers(fields[2], 1, 31)
		if !ok || len(days) != 1 {
			return Frequency{}, false
		}
		f.Repeat, f.Day = RepeatMonthly, days[0]
		return f, true
	}
	return Frequency{}, false
}

// String is the frequency as a sentence, such as "Every day at 02:00 UTC".
func (f Frequency) String() string {
	at := fmt.Sprintf(" at %02d:%02d UTC", f.Hour, f.Minute)
	switch f.Repeat {
	case RepeatHourly:
		out := "Every hour"
		if f.Every > 1 {
			out = fmt.Sprintf("Every %d hours", f.Every)
		}
		if f.Minute > 0 {
			out += fmt.Sprintf(" at minute %d", f.Minute)
		}
		return out
	case RepeatWeekly:
		switch {
		case len(f.Weekdays) == 7:
			return "Every day" + at
		case slices.Equal(f.Weekdays, []int{1, 2, 3, 4, 5}):
			return "Monday to Friday" + at
		}
		names := make([]string, len(f.Weekdays))
		for i, day := range f.Weekdays {
			names[i] = time.Weekday(day).String()
			if len(f.Weekdays) > 1 {
				names[i] = names[i][:3]
			}
		}
		return "Every " + strings.Join(names, ", ") + at
	case RepeatMonthly:
		return fmt.Sprintf("Every month on day %d", f.Day) + at
	}
	return "Every day" + at
}

// DescribeCron is the cron expression as a sentence, or as it is when it says something a Frequency cannot.
func DescribeCron(expression string) string {
	if f, ok := ParseFrequency(expression); ok {
		return f.String()
	}
	return expression
}
