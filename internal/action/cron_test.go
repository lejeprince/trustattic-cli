package action

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDescribeCron(t *testing.T) {
	for expression, want := range map[string]string{
		"0 2 * * *":         "Every day at 02:00 UTC",
		"30 23 * * *":       "Every day at 23:30 UTC",
		"0 * * * *":         "Every hour",
		"15 */6 * * *":      "Every 6 hours at minute 15",
		"0 0,6,12,18 * * *": "Every 6 hours",
		"0 2 * * 1-5":       "Monday to Friday at 02:00 UTC",
		"0 2 * * 0":         "Every Sunday at 02:00 UTC",
		"0 2 * * 6,0":       "Every Sun, Sat at 02:00 UTC",
		"0 2 1 * *":         "Every month on day 1 at 02:00 UTC",
		"0 0,5 * * *":       "0 0,5 * * *",
		"0 0,8,20 * * *":    "0 0,8,20 * * *",
		"*/5 * * * *":       "*/5 * * * *",
		"0 */5 * * *":       "0 */5 * * *",
		"0 2 1 1 *":         "0 2 1 1 *",
		"0 2 1 * 1":         "0 2 1 * 1",
		"0 2 1,15 * *":      "0 2 1,15 * *",
		"0 */6 * * 1":       "0 */6 * * 1",
		"0 2 * * 1#1":       "0 2 * * 1#1",
		"@daily":            "@daily",
		"0 0 2 * * *":       "0 0 2 * * *",
		"99 2 * * *":        "99 2 * * *",
		"":                  "",
	} {
		require.Equal(t, want, DescribeCron(expression), expression)
	}
}

func TestFrequency_CronIsReadBack(t *testing.T) {
	for _, f := range []Frequency{
		{Repeat: RepeatHourly, Every: 1, Minute: 5},
		{Repeat: RepeatHourly, Every: 8},
		{Repeat: RepeatDaily, Hour: 2, Minute: 30},
		{Repeat: RepeatWeekly, Hour: 2, Weekdays: []int{0, 3}},
		{Repeat: RepeatMonthly, Hour: 23, Day: 31},
	} {
		got, ok := ParseFrequency(f.Cron())
		require.True(t, ok, f.Cron())
		require.Equal(t, f, got)
	}
}
