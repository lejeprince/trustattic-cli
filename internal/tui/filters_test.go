package tui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

func filterBy(m *Model, text string) {
	typ(m, "/"+text)
	press(m, tea.KeyEnter)
}

func twoConnections() func(*fake) {
	return withRoute("/project/p/connection", list(
		fmt.Sprintf(`{"id":%q,"name":"prod-aws","provider_kind":"aws","status":"STATUS_OK"}`, connID),
		fmt.Sprintf(`{"id":%q,"name":"Prod-AWS","provider_kind":"aws","status":"STATUS_OK"}`, goneID),
		`{"id":"11111111-1111-1111-1111-111111111111","name":"dev-gcp","provider_kind":"gcp","status":"STATUS_OK"}`,
	))
}

func TestFilter_ByName(t *testing.T) {
	m, f := startApp(t, "shop")
	goTo(m, "backups")
	filterBy(m, "connection=PROD-aws")
	require.True(t, f.has("/project/shop/backup", "connection_id", connID), "%v", f.requests())
	require.Contains(t, title(m), "connection=PROD-aws", "the title says what was typed")
	require.NotContains(t, title(m), connID)

	goTo(m, "resources")
	filterBy(m, "schedule=nightly")
	require.True(t, f.has("/project/shop/resource", "has_backup_by_schedule_id", schedID))

	goTo(m, "restores")
	filterBy(m, "resource=orders-db")
	require.True(t, f.has("/project/shop/restore", "original_resource_id", resID))

	filterBy(m, "resource=")
	require.NotContains(t, title(m), "resource=", "an empty value clears it")
}

func TestFilter_UnknownNameChangesNothing(t *testing.T) {
	m, f := startApp(t, "shop")
	goTo(m, "backups")
	before := len(f.requests())
	filterBy(m, "connection=nope")
	require.Contains(t, footer(m), `unknown connection "nope"`)
	require.NotContains(t, title(m), "connection=")
	for _, r := range f.requests()[before:] {
		require.False(t, r.Query.Has("connection_id"), "no request was made with it")
	}

	goTo(m, "restores")
	filterBy(m, "connection=prod-aws")
	require.Contains(t, footer(m), "unknown filter", "restores cannot be filtered by connection")
}

func TestFilter_SeveralItemsOneName(t *testing.T) {
	m, f := startAppWith(t, "shop", twoConnections())
	goTo(m, "backups")
	filterBy(m, "connection=prod-aws")
	query, _ := f.query("/project/shop/backup")
	require.ElementsMatch(t, []string{connID, goneID}, query["connection_id"], "all the items with that name")

	filterBy(m, "connection=dev-gcp")
	query, _ = f.query("/project/shop/backup")
	require.Equal(t, []string{"11111111-1111-1111-1111-111111111111"}, query["connection_id"], "one")
}

func TestFilter_IDFiltersStillWork(t *testing.T) {
	m, f := startApp(t, "shop")
	goTo(m, "backups")
	filterBy(m, "connection_id="+connID)
	require.True(t, f.has("/project/shop/backup", "connection_id", connID))

	filterBy(m, "connection_id="+connID+","+goneID)
	query, _ := f.query("/project/shop/backup")
	require.ElementsMatch(t, []string{connID, goneID}, query["connection_id"], "ids separated by commas are repeated")
}

func TestFilter_NamesCompleteWithTab(t *testing.T) {
	m, _ := startAppWith(t, "shop", twoConnections())
	goTo(m, "backups")
	typ(m, "/connection=de")
	press(m, tea.KeyTab)
	require.Equal(t, "connection=dev-gcp", m.input.Value())
	press(m, tea.KeyEscape)

	typ(m, "/sched")
	press(m, tea.KeyTab)
	require.Contains(t, m.input.Value(), "schedule=", "the key completes too")
	press(m, tea.KeyEscape)
}

func TestFilter_ScheduleNameOnTheResourcesScreenAlone(t *testing.T) {
	m, f := startApp(t, "shop")
	goTo(m, "resources")
	filterBy(m, "schedule=nightly")
	require.True(t, f.has("/project/shop/resource", "has_backup_by_schedule_id", schedID), "%v", f.requests())
}
