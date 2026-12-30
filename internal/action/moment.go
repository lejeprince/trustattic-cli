package action

import (
	"fmt"
	"time"

	"github.com/trustattic/trustattic-cli/internal/cli"
)

// ParseMoment reads a date, a date with a time, or RFC 3339, in local time; end takes the last moment of what was given, so a day includes itself.
func ParseMoment(s string, end bool) (time.Time, error) {
	if at, err := time.Parse(time.RFC3339, s); err == nil {
		return at, nil
	}
	if at, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local); err == nil {
		if end {
			at = at.Add(time.Minute - time.Nanosecond)
		}
		return at, nil
	}
	at, err := time.ParseInLocation(time.DateOnly, s, time.Local)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: %q is not a date such as 2026-12-31 or 2026-12-31 14:30", cli.ErrUsage, s)
	}
	if end {
		at = at.AddDate(0, 0, 1).Add(-time.Nanosecond)
	}
	return at, nil
}
