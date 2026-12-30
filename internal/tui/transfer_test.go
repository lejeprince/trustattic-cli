package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

const (
	copyTypes = `{"providers":[{"kind":"aws","features":[]},{"kind":"gcp","features":[]}],"resource_state":[],"backup_status":[],"restorable_backup_type":[],
		"resource_type":["DISK","KEY_VALUE_STORE","RELATIONAL_DATABASE"],
		"backup_type":[{"resource_type":"DISK","backup_type":["DISK_SNAPSHOT"]},{"resource_type":"KEY_VALUE_STORE","backup_type":["DATABASE_SNAPSHOT"]},{"resource_type":"RELATIONAL_DATABASE","backup_type":["DATABASE_DUMP","DATABASE_SNAPSHOT"]}],
		"copyable_backup_type":[{"provider_kind":"aws","resource_type":"DISK","backup_type":["DISK_SNAPSHOT"]},{"provider_kind":"aws","resource_type":"RELATIONAL_DATABASE","backup_type":["DATABASE_SNAPSHOT"]}],
		"regions":[{"name":"europe-central","aliases":[{"provider_kind":"aws","alias":["eu-central-1","eu-central-2"]},{"provider_kind":"gcp","alias":["europe-west3"]}]}]}`
	diskPair     = `{"resource_type":"DISK","backup_type":"DISK_SNAPSHOT"}`
	databasePair = `{"resource_type":"RELATIONAL_DATABASE","backup_type":"DATABASE_SNAPSHOT"}`
)

func copyApp(t *testing.T, setup ...func(*fake)) (*Model, *fake) {
	t.Helper()
	return schedulesScreen(t, func(f *fake) {
		f.routes["/external-types"] = copyTypes
		for _, s := range setup {
			s(f)
		}
	})
}

// toCopies answers a new schedule up to its last page.
func toCopies(t *testing.T, m *Model) {
	t.Helper()
	newSchedule(t, m, modeProject)
	skip(m, 4)
	require.Contains(t, title(m), "Copies")
}

func TestScheduleForm_CopiesToAnotherRegion(t *testing.T) {
	m, platform := copyApp(t)
	toCopies(t, m)
	require.Contains(t, frame(m), "eu-central-1")
	require.NotContains(t, frame(m), "europe-west3", "no connection of the project copies there")
	point(t, m, "eu-central-2")
	require.Contains(t, frame(m), "Disk, Relational Database", "the page says what the schedule still backs up")
	enter(m)
	enter(m)

	got := platform.changes()
	require.Len(t, got, 1)
	require.Contains(t, got[0].Body, `"transfer":{"region":"eu-central-2"}`)
	require.Contains(t, got[0].Body, `"backup_type":[`+pairJSON(diskPair)+`,`+pairJSON(databasePair)+`]`, "only types that can be copied")
}

// pairJSON is the pair in the order the client writes its fields.
func pairJSON(pair string) string {
	pair = strings.Trim(pair, "{}")
	resource, backup, _ := strings.Cut(pair, ",")
	return "{" + backup + "," + resource + "}"
}

func TestScheduleForm_ExportsDatabaseDumps(t *testing.T) {
	m, platform := copyApp(t)
	toCopies(t, m)
	enter(m)
	answer(m, "dumps")

	got := platform.changes()
	require.Len(t, got, 1)
	require.Contains(t, got[0].Body, `"transfer":{"database_dump":{"object_storage":{"bucket":"dumps"}}}`)
	require.Contains(t, got[0].Body, `"backup_type":[`+pairJSON(databasePair)+`]`, "an export takes only database snapshots")
}

func TestScheduleForm_NoCopyIsTheDefault(t *testing.T) {
	m, platform := copyApp(t)
	toCopies(t, m)
	skip(m, 2)
	got := platform.changes()
	require.Len(t, got, 1)
	require.NotContains(t, got[0].Body, "transfer")
	require.Contains(t, got[0].Body, "KEY_VALUE_STORE")
}

func TestScheduleForm_AConnectionThatCannotCopyIsNamed(t *testing.T) {
	m, platform := copyApp(t, withRoute("/project/p/connection", list(
		fmt.Sprintf(`{"id":%q,"name":"prod-aws","provider_kind":"aws","status":"STATUS_OK"}`, connID),
		fmt.Sprintf(`{"id":%q,"name":"dev-gcp","provider_kind":"gcp","status":"STATUS_OK"}`, goneID))))
	toCopies(t, m)
	choose(t, m, "eu-central-1")
	enter(m)
	require.Empty(t, platform.changes())
	require.Contains(t, frame(m), "dev-gcp")

	require.Contains(t, title(m), "Copies", "the form stays open to change the answer")
}

func TestScheduleForm_EditChangesAndRemovesACopy(t *testing.T) {
	copied := strings.Replace(existingDoc, `"settings":{`, `"settings":{"transfer":{"region":"eu-central-1","vault":"my-vault"},`, 1)
	copied = strings.Replace(copied, `{"resource_type":"disk","backup_type":"snapshot"}`, diskPair, 1)
	edit := func(t *testing.T) (*Model, *fake) {
		m, platform := copyApp(t, withRoute("/project/p/schedule", list(copied)))
		typ(m, "e")
		for range 20 {
			if strings.Contains(title(m), "Copies") {
				return m, platform
			}
			enter(m)
		}
		t.Fatalf("no page of copies:\n%s", frame(m))
		return nil, nil
	}

	m, platform := edit(t)
	skip(m, 2)
	body := platform.changes()[0].Body
	require.Contains(t, body, `"vault":"my-vault"`, "an edit of something else keeps the copy")
	require.Contains(t, body, `"region":"eu-central-1"`)
	require.NotContains(t, body, "RELATIONAL_DATABASE", "and the types it had")

	m, platform = edit(t)
	press(m, tea.KeyUp)
	skip(m, 2)
	body = platform.changes()[0].Body
	require.NotContains(t, body, "eu-central-1")
	require.NotContains(t, body, "my-vault", "a vault needs a region")
	require.Contains(t, body, "RELATIONAL_DATABASE", "without a copy every type is backed up again")
}

func TestScheduleForm_NoCopiesPageWhenNothingCanBeCopied(t *testing.T) {
	m, platform := schedulesScreen(t, nil)
	newSchedule(t, m, modeProject)
	require.NotContains(t, title(m), "of 5")
	skip(m, 4)
	require.Len(t, platform.changes(), 1)
}

func TestPanel_ScheduleCopies(t *testing.T) {
	m, _ := panelApp(t, "schedules")
	require.NotContains(t, frame(m), "Copies")

	doc := schedule(fmt.Sprintf(`{"connection_ids":[%q]}`, connID), `"transfer":{"region":"eu-central-1","vault":"my-vault","database_dump":{"object_storage":{"bucket":"dumps"}}}`)
	m, _ = panelApp(t, "schedules", withRoute("/project/p/schedule", list(doc)))
	require.Contains(t, frame(m), "Copies")
	require.Regexp(t, `Copied to region\s+eu-central-1`, frame(m))
	require.Regexp(t, `Vault\s+my-vault`, frame(m))
	require.Regexp(t, `Database dumps to\s+dumps`, frame(m))
}

func TestPanel_BackupCopies(t *testing.T) {
	backup := func(extra string) string {
		return strings.Replace(backupOf(backupID, resID), "{", "{"+extra+",", 1)
	}
	m, _ := panelApp(t, "backups")
	require.NotContains(t, frame(m), "Copies in other regions")

	m, _ = panelApp(t, "backups", withRoute("/project/p/backup", list(backup(`"copies":[
		{"destination_region":"eu-central-1","status":"AVAILABLE","lock":{"locked":true,"min_retention_days":7,"max_retention_days":35}},
		{"destination_region":"eu-west-3","status":"SKIPPED","reason":"the key is not shared"},
		{"destination_region":"eu-west-2","status":"RUNNING","lock":{"locked":false}},
		{"destination_region":"eu-north-1","status":"AVAILABLE","lock":{"locked":true,"min_retention_days":7}}]`))))
	page := frame(m)
	require.Contains(t, page, "Copies in other regions")
	require.Regexp(t, `eu-central-1\s+Available · vault locked, keeps backups 7 to 35 days`, page)
	require.Regexp(t, `eu-west-3\s+Skipped · the key is not shared`, page)
	require.Regexp(t, `eu-west-2\s+Running\s`, page)
	require.Regexp(t, `eu-north-1\s+Available · vault locked, keeps backups at least 7 days`, page)
}

func TestPanel_ACopyLinksToItsSource(t *testing.T) {
	m, _ := panelApp(t, "backups", withRoute("/project/p/backup", list(
		strings.Replace(backupOf(backupID, resID), "{", `{"source_backup_id":"`+otherBackupID+`",`, 1), backupOf(otherBackupID, resID))))
	require.Contains(t, frame(m), "Copied from")
	tabTo(t, m, "Copied from")
	press(m, tea.KeyEnter)
	require.NotNil(t, m.screen.one)
	require.Regexp(t, `ID\s+`+otherBackupID, frame(m))
}

func resourceWith(extra string) string {
	return fmt.Sprintf(`{"id":%q,"name":"x","resource_type":"DISK","status":"ACTIVE","connection_id":%q,"created_at":"2026-12-01T02:00:00Z",%s}`, resID, connID, extra)
}

func TestPanel_ResourceZonesDiskAndBucket(t *testing.T) {
	m, _ := panelApp(t, "resources", withRoute("/project/p/resource", list(resourceWith(`"provider_zones":["eu-west-1a","eu-west-1b"],
		"resource_details":{"size_gb":100,"volume_type":"gp3","iops":3000,"throughput_mibps":125,"encrypted":true,"kms_key_id":"key-1","attached_to":["i-1","i-2"]}`))))
	page := frame(m)
	for _, want := range []string{`Zones\s+eu-west-1a, eu-west-1b`, `Size\s+100 GB`, `Volume Type\s+gp3`, `IOPS\s+3000`, `Throughput\s+125 MiB/s`, `Encrypted\s+Yes`, `KMS Key\s+key-1`, `Attached to\s+i-1, i-2`} {
		require.Regexp(t, want, page)
	}

	m, _ = panelApp(t, "resources", withRoute("/project/p/resource", list(resourceWith(`"resource_details":{"size_gb":8,"volume_type":"pd-ssd","iops":0,"throughput_mibps":0,"encrypted":false,"kms_key_id":"","attached_to":[]}`))))
	page = frame(m)
	require.Regexp(t, `Encrypted\s+No`, page)
	require.Regexp(t, `Attached to\s+Nothing`, page)
	for _, no := range []string{"IOPS", "Throughput", "KMS Key", "Zones"} {
		require.NotContains(t, page, no)
	}

	m, _ = panelApp(t, "resources", withRoute("/project/p/resource", list(resourceWith(`"resource_details":{"versioning":true,"public_access":false}`))))
	page = frame(m)
	require.Regexp(t, `Versioning\s+On`, page)
	require.Regexp(t, `Public Access\s+Blocked or not known`, page)
	require.NotContains(t, page, "Encrypted")

	m, _ = panelApp(t, "resources", withRoute("/project/p/resource", list(resourceWith(`"resource_details":{"versioning":false,"public_access":true}`))))
	require.Regexp(t, `Versioning\s+Off`, frame(m))
	require.Regexp(t, `Public Access\s+Not blocked`, frame(m))
}
