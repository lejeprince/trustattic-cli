package tui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

func TestActivity_FiltersByDate(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "activity")
	typ(m, "f")
	skip(m, 2)
	answer(m, "yesterday")
	require.Contains(t, frame(m), "2026-12-31", "the refusal shows how to write it")
	answer(m, "2026-12-01")
	answer(m, "2026-12-24")

	require.Nil(t, m.form)
	require.Contains(t, title(m), "From=2026-12-01")
	require.Contains(t, title(m), "To=2026-12-24")
	query, _ := platform.query("/activity-log")
	from, err := time.Parse(time.RFC3339, query.Get("occurredFrom"))
	require.NoError(t, err)
	require.True(t, from.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)))
	to, err := time.Parse(time.RFC3339Nano, query.Get("occurredTo"))
	require.NoError(t, err)
	require.Equal(t, 24, to.In(time.Local).Day(), "the last day is included")
	require.Equal(t, 23, to.In(time.Local).Hour())
	require.False(t, query.Has("from"), "the API does not know the names of the app")

	typ(m, "f")
	skip(m, 2)
	require.Contains(t, frame(m), "2026-12-01", "the form is filled in with what is on")
}

func TestActivity_DatesInTheWrongOrderAreRefused(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "activity")
	typ(m, "f")
	skip(m, 2)
	answer(m, "2026-12-24")
	answer(m, "2026-12-01")
	require.NotNil(t, m.form)
	require.Contains(t, frame(m), "before")
}

func TestActivity_TypedDates(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "activity")
	filterBy(m, "from=2026-12-24 14:30")
	query, _ := platform.query("/activity-log")
	from, err := time.Parse(time.RFC3339, query.Get("occurredFrom"))
	require.NoError(t, err)
	require.True(t, from.Equal(time.Date(2026, 12, 24, 14, 30, 0, 0, time.Local)))

	before := len(platform.requests())
	filterBy(m, "to=soon")
	for _, r := range platform.requests()[before:] {
		require.NotEqual(t, "/activity-log", r.Path, "a date that cannot be read is not sent")
	}
	require.Contains(t, frame(m), "2026-12-31")

	press(m, tea.KeyEscape)
}
