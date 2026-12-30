package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// itemRef names one item of a screen: the view, its id, and the API filters that narrow the search for it in a list.
type itemRef struct {
	view, id string
	hint     map[string]string
	// row is the item when it is already known.
	row Row
}

// related is the rows a details page shows besides its item, such as the latest backups of a resource.
type related struct {
	key    string
	rows   []Row
	total  int
	err    error
	loaded bool
	// keyless is the role a connection needs, read for one whose role cannot be assumed.
	keyless client.ConnectionKeylessSetup
}

// stop is what Tab can stop on and Enter acts on: a value to copy, a web link, a table to open, or an item to open.
type stop struct {
	copy  string
	link  string
	table *Target
	item  *itemRef
}

// pageLine is one line of a details page: a section title, or a label with its value.
type pageLine struct {
	label, value string
	title        bool
	stop         *stop
}

// page is the lines of a details page.
type page []pageLine

func (p *page) section(title string) { *p = append(*p, pageLine{label: title, title: true}) }

// add is a line, left out when the value is empty.
func (p *page) add(label, value string, s *stop) {
	if value != "" {
		*p = append(*p, pageLine{label: label, value: value, stop: s})
	}
}

// pageViews are the screens whose rows have a details page; the other screens show their fields.
var pageViews = []string{"connections", "resources", "schedules", "runs", "backups", "restores"}

// panelJoins are the kept lists a details page needs besides those of its table.
var panelJoins = []Join{{Kind: "connections"}, {Kind: "resources"}, {Kind: "schedules"}}

// local is a time in local time with seconds and the zone; empty when v is no time.
func local(v any) string {
	at, err := time.Parse(time.RFC3339, text(v))
	if err != nil {
		return ""
	}
	return at.Local().Format("2006-01-02 15:04:05 MST")
}

// when is local, or a dash when there is no time.
func when(v any) string { return cmp.Or(local(v), "—") }

// typeLabel is a resource or backup type in words: COMPUTE_INSTANCE is Compute Instance.
func typeLabel(s string) string {
	if strings.EqualFold(s, "KEY_VALUE_STORE") {
		return "Key-Value Store"
	}
	words := strings.Fields(strings.ReplaceAll(strings.ToLower(clean(s)), "_", " "))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// providerLabel is the provider as the web writes it.
func providerLabel(kind any) string {
	switch k := strings.ToLower(text(kind)); k {
	case "aws":
		return "AWS"
	case "gcp":
		return "GCP"
	case "azure":
		return "Azure"
	default:
		return k
	}
}

// statusWord is a status in words, as the web labels it: STATUS_OK of a connection is Active, a finished restore is AVAILABLE.
func statusWord(view, status string) string {
	status = strings.TrimPrefix(status, "STATUS_")
	switch {
	case view == "home":
		return map[string]string{"OK": "OK", "ATTENTION": "Look here"}[status]
	case view == "connections" && status == "OK", view == "schedules" && status == "ENABLED":
		return "Active"
	case view == "schedules" && status == "DISABLED":
		return "Paused"
	case view == "restores" && status == "AVAILABLE":
		return "Completed"
	}
	return typeLabel(status)
}

// ref is an item the page names, and where to go for it: its name as a link, its short id while the lists have not settled it, or plain text saying it is deleted.
func (m *Model) ref(kind, id string) (string, *stop) {
	if id == "" {
		return "", nil
	}
	k := m.kept[kind]
	if k == nil || k.byID == nil {
		return shortID(id), &stop{item: &itemRef{view: kind, id: id}}
	}
	row, found := k.byID[id]
	if key := kind + "/" + id; !found && m.gone[key] {
		return "Deleted " + strings.TrimSuffix(kind, "s"), nil
	} else if !found {
		if _, noted := m.unknown[key]; !noted {
			if m.unknown == nil {
				m.unknown = map[string]time.Time{}
			}
			m.unknown[key] = time.Now()
		}
		return shortID(id), &stop{item: &itemRef{view: kind, id: id}}
	}
	return cmp.Or(rowName(row), shortID(id)), &stop{item: &itemRef{view: kind, id: id, row: row}}
}

// tableLink is a stop that opens a screen with one API filter.
func tableLink(screen, key, value string) *stop {
	return &stop{table: &Target{Screen: screen, Scope: map[string]string{key: value}}}
}

// pageOf is the details page of a row of the screen on show, with the screens the row opens at its end; nil when the screen has none.
func (m *Model) pageOf(r Row) page {
	p := m.itemPage(r)
	if links := m.screen.view.Links; len(links) > 0 && p != nil {
		p.section("Open")
		for _, link := range links {
			target := link.target(r)
			p.add("<"+link.Key+">", "View "+strings.ToLower(link.Label), &stop{table: &target})
		}
	}
	return p
}

func (m *Model) itemPage(r Row) page {
	switch m.screen.view.Name {
	case "connections":
		return m.connectionPage(r)
	case "resources":
		return m.resourcePage(r)
	case "schedules":
		return m.schedulePage(r)
	case "runs":
		return m.runPage(r)
	case "backups":
		return m.backupPage(r)
	case "restores":
		return m.restorePage(r)
	}
	return nil
}

func (m *Model) connectionPage(r Row) page {
	var p page
	status := text(r["status"])
	p.section("General")
	p.add("Provider", providerLabel(r["provider_kind"]), nil)
	p.add("Status", statusWord("connections", status), nil)
	resources, link := m.resourceCountLink(text(r["id"]))
	p.add("Resources", resources, link)
	report := asMap(r["status_details"])
	switch {
	case status == "STATUS_PENDING":
		p.section("Last Check")
		p.add("", "Connection is saved. Its access is being verified, and the status updates shortly", nil)
	case len(report) > 0:
		p.section("Last Check")
		summary, lines := checkSummary(text(r["name"]), report)
		p.add("", summary, nil)
		for _, line := range lines {
			p.add("", line, nil)
		}
	}
	if roleRefused(text(report["error"])) {
		p = append(p, m.roleFix()...)
	}
	if access := accessLines(report); len(access) > 0 {
		p.section("Access")
		p = append(p, access...)
	}
	return p
}

// roleFix is what to do in AWS when the role of a keyless connection cannot be assumed.
func (m *Model) roleFix() page {
	var p page
	p.section("How to fix")
	rel := m.screen.related
	switch {
	case rel == nil || !rel.loaded:
		p.add("", "Loading...", nil)
	case rel.err != nil:
		p.add("", "Could not read the keyless setup: "+rel.err.Error(), nil)
	default:
		p.add("", "In AWS, edit the trust policy of the role: it must trust this broker role and require this External ID. Then press c here to check again", nil)
		p.add("Broker role ARN", rel.keyless.BrokerRoleArn, &stop{copy: rel.keyless.BrokerRoleArn})
		p.add("External ID", rel.keyless.ExternalId, &stop{copy: rel.keyless.ExternalId})
		p.add("Role is gone", "Create it again in AWS, or select the whole link and open it on any computer:", &stop{link: rel.keyless.LaunchUrl})
		p.add("", "If the new role has another ARN, press e and give it as the new credentials", nil)
	}
	return p
}

func (m *Model) resourcePage(r Row) page {
	var p page
	id := text(r["id"])
	p.section("General")
	p.add("Provider ID", text(r["provider_resource_id"]), &stop{copy: text(r["provider_resource_id"])})
	p.add("Type", typeLabel(text(r["resource_type"])), nil)
	if text(r["status"]) == "MISSING" {
		p.add("Status", "Missing", nil)
	} else {
		p.add("Status", statusWord("resources", cmp.Or(text(r["resource_state"]), text(r["status"]))), nil)
	}
	p.add("Provider", providerLabel(r["provider_kind"]), nil)
	connection, link := m.ref("connections", text(r["connection_id"]))
	p.add("Connection", connection, link)
	p.add("Region", text(r["region"]), nil)
	p.add("Provider Region", text(r["provider_region"]), nil)
	p.add("Zones", strings.Join(texts(r["provider_zones"]), ", "), nil)
	p.add("Created at", local(r["created_at"]), nil)
	p.add("Last seen", local(r["last_seen_at"]), nil)
	p.add("Missing since", local(r["missing_since"]), nil)

	if details := resourceDetails(asMap(r["resource_details"])); len(details) > 0 {
		p.section("Details")
		p = append(p, details...)
	}
	p.section("Tags")
	tags, _ := r["tags"].([]any)
	for _, t := range tags {
		tag := asMap(t)
		p.add(text(tag["key"]), cmp.Or(strings.Join(texts(tag["value"]), ", "), "—"), nil)
	}
	if len(tags) == 0 {
		p.add("", "—", nil)
	}

	p.section("Backups")
	rel := m.screen.related
	switch {
	case rel == nil || !rel.loaded:
		p.add("", "Loading…", nil)
	case rel.err != nil:
		p.add("", "Failed to load backups", nil)
	case len(rel.rows) == 0:
		p.add("", "No backups here yet", nil)
	default:
		for _, b := range rel.rows {
			schedule, _ := m.ref("schedules", text(b["schedule_id"]))
			seen := ""
			if at := local(b["last_seen_at"]); at != "" {
				seen = "Last seen " + at
			}
			parts := slices.DeleteFunc([]string{local(b["created_at"]), schedule, seen, statusWord("backups", text(b["status"]))}, func(s string) bool { return s == "" })
			item := &itemRef{view: "backups", id: text(b["id"]), hint: map[string]string{"resource_id": id}, row: b}
			p.add(typeLabel(text(b["backup_type"])), strings.Join(parts, " · "), &stop{item: item})
		}
		if more := rel.total - len(rel.rows); more > 0 {
			p.add("", "+"+strconv.Itoa(more)+" more", tableLink("backups", "resource_id", id))
		}
	}
	return p
}

// resourceDetails are the rows of the details of a database, a compute instance, a disk or a bucket.
func resourceDetails(d map[string]any) page {
	var p page
	if text(d["engine"]) != "" {
		endpoint := text(d["endpoint"])
		if port, _ := d["port"].(float64); port > 0 && endpoint != "" {
			endpoint += ":" + strconv.Itoa(int(port))
		}
		capacity := asMap(d["capacity"])
		size := []string{text(capacity["class"])}
		if gb, _ := capacity["storage_gb"].(float64); gb > 0 {
			size = append(size, strconv.Itoa(int(gb))+" GB")
		}
		if nodes, _ := capacity["node_count"].(float64); nodes > 1 {
			size = append(size, strconv.Itoa(int(nodes))+" nodes")
		}
		size = slices.DeleteFunc(size, func(s string) bool { return s == "" })
		p.add("Engine", text(d["engine"]), nil)
		p.add("Version", text(d["engine_version"]), nil)
		p.add("Endpoint", endpoint, nil)
		p.add("Capacity", typeLabel(text(capacity["mode"])), nil)
		p.add("Size", strings.Join(size, " · "), nil)
		if relational := asMap(d["relational"]); len(relational) > 0 {
			highAvailability := "No"
			if relational["high_availability"] == true {
				highAvailability = "Yes"
			}
			p.add("High Availability", highAvailability, nil)
			p.add("Role", typeLabel(text(relational["cluster_role"])), nil)
		}
	}
	p.add("Instance Type", text(d["instance_type"]), nil)
	p.add("Architecture", text(d["architecture"]), nil)
	p.add("Instance State", text(d["instance_state"]), nil)
	if _, disk := d["volume_type"]; disk {
		// The API sends 0 for what does not apply to the disk.
		amount := func(key, unit string) string {
			if n, _ := d[key].(float64); n > 0 {
				return strconv.Itoa(int(n)) + unit
			}
			return ""
		}
		p.add("Size", amount("size_gb", " GB"), nil)
		p.add("Volume Type", text(d["volume_type"]), nil)
		p.add("IOPS", amount("iops", ""), nil)
		p.add("Throughput", amount("throughput_mibps", " MiB/s"), nil)
		p.add("Encrypted", either(d["encrypted"], "Yes", "No"), nil)
		p.add("KMS Key", text(d["kms_key_id"]), &stop{copy: text(d["kms_key_id"])})
		p.add("Attached to", cmp.Or(strings.Join(texts(d["attached_to"]), ", "), "Nothing"), nil)
	}
	if _, bucket := d["versioning"]; bucket {
		p.add("Versioning", either(d["versioning"], "On", "Off"), nil)
		p.add("Public Access", either(d["public_access"], "Not blocked", "Blocked or not known"), nil)
	}
	return p
}

// either is yes when v is true, else no.
func either(v any, yes, no string) string {
	if v == true {
		return yes
	}
	return no
}

func (m *Model) schedulePage(r Row) page {
	var p page
	id := text(r["id"])
	missing := texts(r["missing_connection_ids"])
	if len(missing) == 1 {
		p.section("1 selected connection no longer exists")
	} else if len(missing) > 1 {
		p.section(strconv.Itoa(len(missing)) + " selected connections no longer exist")
	}
	if len(missing) > 0 {
		p.add("", "Resources of deleted connections are not backed up. Remove them from the filters or pick new ones", nil)
	}
	p.section("General")
	p.add("ID", id, &stop{copy: id})
	p.add("Status", statusWord("schedules", text(r["status"])), nil)
	cron := text(r["cron_expression"])
	p.add("Frequency", action.DescribeCron(cron), nil)
	p.add("Cron", cron, nil)
	next := "—"
	if r["status"] == "ENABLED" {
		next = when(r["next_run"])
	}
	p.add("Next Run", next, nil)
	p.add("Last Run", when(r["last_run"]), nil)

	selector := asMap(r["selector"])
	p.section("Resources")
	if fixed := texts(selector["resource_ids"]); len(fixed) > 0 {
		p.add("Selection Mode", "Specific resources", nil)
		p.add("Resources", plural(len(fixed), "resource")+" selected", nil)
		for _, rid := range fixed {
			name, link := m.ref("resources", rid)
			if link == nil {
				name += " " + rid
			}
			p.add("", name, link)
		}
	} else {
		p.add("Selection Mode", "Smart Select", nil)
		p.add("Tags", strings.Join(texts(selector["tags"]), ", "), nil)
		p.add("Regions", strings.Join(texts(selector["regions"]), ", "), nil)
		p.add("Provider Region", strings.Join(texts(selector["provider_regions"]), ", "), nil)
		types := texts(selector["resource_types"])
		for i, t := range types {
			types[i] = typeLabel(t)
		}
		p.add("Resource Type", strings.Join(types, ", "), nil)
		for i, cid := range texts(selector["connection_ids"]) {
			name, link := m.ref("connections", cid)
			if slices.Contains(missing, cid) {
				name, link = "Deleted connection", nil
			}
			label := ""
			if i == 0 {
				label = "Connections"
			}
			p.add(label, name, link)
		}
		rel := m.screen.related
		switch {
		case rel == nil || !rel.loaded:
			p.add("", "Loading…", nil)
		case rel.err != nil:
			p.add("", "Failed to load resources", nil)
		case len(rel.rows) == 0:
			p.add("", "No resources match these filters", nil)
		default:
			for _, res := range rel.rows {
				detail := slices.DeleteFunc([]string{typeLabel(text(res["resource_type"])), m.name("connections", text(res["connection_id"])), cmp.Or(text(res["provider_region"]), text(res["region"]))}, func(s string) bool { return s == "" })
				p.add("", text(res["name"])+"  "+strings.Join(detail, " · "), &stop{item: &itemRef{view: "resources", id: text(res["id"]), row: res}})
			}
			if rel.total > len(rel.rows) {
				p.add("", "+"+strconv.Itoa(rel.total-len(rel.rows))+" more", nil)
			}
		}
	}

	p.section("Retention")
	retention := asMap(asMap(asMap(r["settings"])["backup"])["retention"])
	if len(retention) == 0 {
		p.add("", "Your backups will not be deleted automatically", nil)
	}
	p.add("Days", text(retention["days"]), nil)
	p.add("Amount", text(retention["amount"]), nil)

	if to := transferOf(r); to != (transfer{}) {
		p.section("Copies")
		p.add("Copied to region", to.region, nil)
		p.add("Vault", to.vault, &stop{copy: to.vault})
		p.add("Database dumps to", to.bucket, nil)
	}
	return p
}

// scheduleFilters are the API filters of the active resources a smart selection matches.
func scheduleFilters(selector map[string]any) map[string]string {
	filters := map[string]string{"status": "ACTIVE"}
	for key, field := range map[string]string{"connection_id": "connection_ids", "region": "regions", "provider_region": "provider_regions", "resource_type": "resource_types", "tags": "tags"} {
		if values := texts(selector[field]); len(values) > 0 {
			filters[key] = strings.Join(values, ",")
		}
	}
	return filters
}

func (m *Model) runPage(r Row) page {
	var p page
	p.section("General")
	p.add("Run at", when(r["run_at"]), nil)
	p.add("Status", statusWord("runs", text(r["status"])), nil)
	schedule, link := m.ref("schedules", text(r["schedule_id"]))
	p.add("Schedule", schedule, link)
	p.add("Run ID", text(r["run_id"]), &stop{copy: text(r["run_id"])})
	details := asMap(r["status_details"])
	if skipped, _ := details["skipped"].([]any); len(skipped) > 0 {
		p.section(plural(len(skipped), "resource") + " skipped")
		for _, s := range skipped {
			one := asMap(s)
			name, link := m.ref("resources", text(one["resource_id"]))
			connection := cmp.Or(text(one["connection_name"]), m.name("connections", text(one["connection_id"])))
			p.add(strings.TrimSpace(typeLabel(text(one["resource_type"]))+" "+connection), name, link)
			reason := text(one["code"])
			switch reason {
			case "MISSING_FROM_CLOUD":
				reason = "No longer exists in the cloud"
			case "CONNECTION_UNHEALTHY":
				reason = "Connection is unhealthy"
			case "BACKUP_DENIED":
				reason = "No permission to back up as " + typeLabel(text(one["backup_type"]))
			}
			p.add("", reason, nil)
			if permissions := texts(one["missing_permissions"]); len(permissions) > 0 {
				p.add("", "missing "+strings.Join(permissions, ", "), nil)
			}
		}
	}
	p.add("Message", text(details["message"]), nil)
	return p
}

// failureTitle is why a backup or restore failed, in words.
func failureTitle(code, unknown string) string {
	switch code {
	case "INVALID_REGION":
		return "Invalid region"
	case "PROVIDER_UNAVAILABLE":
		return "Provider unavailable"
	case "PROVIDER_ERROR":
		return "Provider error"
	case "INTERNAL":
		return "Internal error"
	case "RESTORE_TIMEOUT":
		return "Restore timed out"
	case "UNKNOWN":
		return unknown
	}
	return code
}

// backupIDLabel is what the id the cloud gave a backup is called.
func backupIDLabel(backupType string) string {
	switch t := strings.ToUpper(backupType); {
	case strings.HasSuffix(t, "_IMAGE"):
		return "Image ID"
	case strings.HasSuffix(t, "SNAPSHOT"):
		return "Snapshot ID"
	}
	return "Provider ID"
}

// lockWords is what the lock of a vault allows; empty when it is not locked.
func lockWords(lock map[string]any) string {
	if lock["locked"] != true {
		return ""
	}
	least, most := text(lock["min_retention_days"]), text(lock["max_retention_days"])
	switch {
	case least != "" && most != "":
		return "vault locked, keeps backups " + least + " to " + most + " days"
	case least != "":
		return "vault locked, keeps backups at least " + least + " days"
	case most != "":
		return "vault locked, keeps backups at most " + most + " days"
	}
	return "vault locked"
}

func (m *Model) backupPage(r Row) page {
	var p page
	id, status := text(r["id"]), text(r["status"])
	if details := asMap(r["status_details"]); len(details) > 0 {
		p.section("Failure")
		p.add(failureTitle(text(details["code"]), "The backup failed"), text(details["message"]), nil)
	}
	p.section("General")
	p.add("Status", statusWord("backups", status), nil)
	p.add("ID", id, &stop{copy: id})
	idLabel := backupIDLabel(text(r["backup_type"]))
	switch providerBackup := text(r["provider_backup_id"]); {
	case providerBackup != "":
		p.add(idLabel, providerBackup, &stop{copy: providerBackup})
	case status == "QUEUED" || status == "PENDING":
		p.add(idLabel, "Not created in the cloud yet", nil)
	default:
		p.add(idLabel, "Not available", nil)
	}
	p.add("Backup Type", typeLabel(text(r["backup_type"])), nil)
	origin := "Found in the cloud"
	if r["created_internally"] == true {
		origin = "Created by Trustattic"
	}
	p.add("Origin", origin, nil)
	p.add("Created at", when(r["created_at"]), nil)
	p.add("Updated at", when(r["updated_at"]), nil)
	p.add("Last seen", when(r["last_seen_at"]), nil)

	p.section("Source")
	resource, link := m.ref("resources", text(r["resource_id"]))
	if text(r["resource_id"]) == "" && text(r["provider_resource_id"]) == "" {
		resource = "Unknown"
	}
	p.add("Resource", resource, link)
	p.add("Provider ID", text(r["provider_resource_id"]), &stop{copy: text(r["provider_resource_id"])})
	if k := m.kept["resources"]; k != nil {
		p.add("Resource Type", typeLabel(text(k.byID[text(r["resource_id"])]["resource_type"])), nil)
	}
	p.add("Provider", providerLabel(r["provider_kind"]), nil)
	p.add("Region", text(r["provider_region"]), nil)
	connection, link := m.ref("connections", text(r["connection_id"]))
	p.add("Connection", connection, link)
	if source := text(r["source_backup_id"]); source != "" {
		p.add("Copied from", source, &stop{item: &itemRef{view: "backups", id: source}})
	}
	if copies, _ := r["copies"].([]any); len(copies) > 0 {
		p.section("Copies in other regions")
		for _, c := range copies {
			one := asMap(c)
			parts := slices.DeleteFunc([]string{statusWord("backups", text(one["status"])), text(one["reason"]), lockWords(asMap(one["lock"]))}, func(s string) bool { return s == "" })
			p.add(text(one["destination_region"]), strings.Join(parts, " · "), nil)
		}
	}

	if text(r["schedule_id"]) != "" || text(r["run_id"]) != "" {
		p.section("Schedule")
		schedule, link := m.ref("schedules", text(r["schedule_id"]))
		p.add("Schedule", schedule, link)
		if run := text(r["run_id"]); run != "" {
			p.add("Run ID", run, tableLink("backups", "run_id", run))
		}
	}
	if r["held"] == true {
		p.section("Hold")
		p.add("", "Retention keeps this backup until it is released", nil)
		p.add("Held since", when(r["held_at"]), nil)
		p.add("Reason", cmp.Or(text(r["hold_reason"]), "None given"), nil)
	}
	p.section("Restore")
	p.add("", cmp.Or(action.NotRestorable(r), "This backup can be restored"), nil)
	return p
}

func (m *Model) restorePage(r Row) page {
	var p page
	if details := asMap(r["status_details"]); len(details) > 0 {
		p.section("Failure")
		p.add(failureTitle(text(details["code"]), "The restore failed"), text(details["message"]), nil)
	}
	p.section("General")
	p.add("Status", statusWord("restores", text(r["status"])), nil)
	p.add("ID", text(r["id"]), &stop{copy: text(r["id"])})
	p.add("Started at", when(r["created_at"]), nil)
	p.add("Updated at", when(r["updated_at"]), nil)
	p.add("Completed at", when(r["completed_at"]), nil)

	original := text(r["original_resource_id"])
	p.section("Source")
	resource, link := m.ref("resources", original)
	if original == "" && text(r["provider_resource_id"]) == "" {
		resource = "Unknown"
	}
	p.add("Resource", resource, link)
	p.add("Provider ID", text(r["provider_resource_id"]), &stop{copy: text(r["provider_resource_id"])})
	if k := m.kept["resources"]; k != nil {
		p.add("Resource Type", typeLabel(text(k.byID[original]["resource_type"])), nil)
	}
	p.add("Provider", providerLabel(r["provider_kind"]), nil)
	p.add("Region", text(r["provider_region"]), nil)
	connection, link := m.ref("connections", m.restoreConnection(r))
	p.add("Connection", connection, link)

	p.section("Backup")
	item := &itemRef{view: "backups", id: text(r["backup_id"])}
	if original != "" {
		item.hint = map[string]string{"resource_id": original}
	}
	if rel := m.screen.related; rel != nil && len(rel.rows) == 1 {
		item.row = rel.rows[0]
	}
	p.add("Backup", item.id, &stop{item: item})
	p.add("Provider backup ID", text(r["provider_backup_id"]), &stop{copy: text(r["provider_backup_id"])})

	p.section("Restored Resource")
	if restored := text(r["restored_resource_id"]); restored == "" {
		p.add("", "Not available yet", nil)
	} else {
		name, link := m.ref("resources", restored)
		p.add("Resource", name, link)
		p.add("ID", restored, &stop{copy: restored})
	}
	return p
}

// restoreConnection is the id of the connection a restore came from: that of its source resource, else that of its backup.
func (m *Model) restoreConnection(r Row) string {
	if k := m.kept["resources"]; k != nil {
		if id := text(k.byID[text(r["original_resource_id"])]["connection_id"]); id != "" {
			return id
		}
	}
	if rel := m.screen.related; rel != nil && len(rel.rows) == 1 {
		return text(rel.rows[0]["connection_id"])
	}
	return ""
}

// roleRefused tells whether the error of a check says that AWS did not let Trustattic assume the role.
func roleRefused(failure string) bool {
	lower := strings.ToLower(failure)
	return strings.Contains(failure, "sts:AssumeRole") && (strings.Contains(lower, "accessdenied") || strings.Contains(lower, "not authorized"))
}

// checkSummary is the one-line result of a check report, and the lines that explain it.
func checkSummary(name string, report map[string]any) (string, []string) {
	issues := checkIssues(report)
	var summary string
	switch checkOutcome(report, issues) {
	case "rejected":
		summary = name + " credentials were rejected"
	case "limited":
		if n := len(missingPermissions(report, issues)); n == 1 {
			summary = name + " is missing 1 permission. Backups that need it are skipped"
		} else {
			summary = fmt.Sprintf("%s is missing %d permissions. Backups that need them are skipped", name, n)
		}
	case "incomplete":
		summary = name + " works, but its permissions couldn't be checked. Backups continue"
	case "healthy":
		summary = name + " connection is healthy"
	default:
		summary = name + " credentials are valid. This provider doesn't report permissions"
	}

	var lines []string
	if failure := text(report["error"]); failure != "" {
		if roleRefused(failure) {
			lines = append(lines, "Trustattic can't assume the role. The role must trust the Trustattic broker role and require this project's ID as the External ID")
		}
		lines = append(lines, failure)
	}
	if regions := asMap(report["regions"]); text(regions["status"]) == "NOK" && len(texts(regions["missing"])) > 0 {
		lines = append(lines, "Listing regions failed, missing "+strings.Join(texts(regions["missing"]), ", "))
	}
	for _, issue := range issues {
		line := typeLabel(issue.resourceType) + ": "
		switch issue.capability {
		case "read":
			line += "read resources"
		case "scan_backups":
			line += "scan backups"
		case "backup":
			line += "back up as " + typeLabel(issue.backupType)
		case "restore":
			line += "restore from " + typeLabel(issue.backupType)
		}
		switch {
		case len(issue.missing) > 0:
			line += " (missing " + strings.Join(issue.missing, ", ") + ")"
		case issue.message != "":
			line += " (" + issue.message + ")"
		}
		lines = append(lines, line)
	}
	return summary, lines
}
