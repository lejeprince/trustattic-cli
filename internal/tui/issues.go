package tui

import (
	"maps"
	"slices"
	"strconv"
)

// checkIssue is one result of a connection check that is not OK.
type checkIssue struct {
	resourceType, capability, backupType string
	missing                              []string
	message                              string
}

// asMap is v as a JSON object; empty when it is not one.
func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// texts is v as a list of strings.
func texts(v any) []string {
	var out []string
	items, _ := v.([]any)
	for _, item := range items {
		out = append(out, text(item))
	}
	return out
}

// checkIssues are the results of the report that are NOK, per resource type in name order: read, scan backups, each backup type, each restore type. The delete capability is ignored, as on the web.
func checkIssues(report map[string]any) []checkIssue {
	var issues []checkIssue
	add := func(resourceType, capability, backupType string, result map[string]any) {
		if text(result["status"]) == "NOK" {
			issues = append(issues, checkIssue{resourceType, capability, backupType, texts(result["missing"]), text(result["message"])})
		}
	}
	types := asMap(report["resource_types"])
	for _, resourceType := range slices.Sorted(maps.Keys(types)) {
		capabilities := asMap(types[resourceType])
		add(resourceType, "read", "", asMap(capabilities["read"]))
		add(resourceType, "scan_backups", "", asMap(capabilities["scan_backups"]))
		for _, capability := range []string{"backup", "restore"} {
			results := asMap(capabilities[capability])
			for _, backupType := range slices.Sorted(maps.Keys(results)) {
				add(resourceType, capability, backupType, asMap(results[backupType]))
			}
		}
	}
	return issues
}

// missingPermissions are the permissions the report names, each once: the regions' when the regions failed, then every issue's.
func missingPermissions(report map[string]any, issues []checkIssue) []string {
	var names []string
	if text(asMap(report["regions"])["status"]) == "NOK" {
		names = texts(asMap(report["regions"])["missing"])
	}
	for _, issue := range issues {
		names = append(names, issue.missing...)
	}
	return slices.Compact(slices.Sorted(slices.Values(names)))
}

// checkOutcome is how a check report ended, by the rules of the web's getCheckOutcome: rejected, limited, incomplete, healthy or unverified.
func checkOutcome(report map[string]any, issues []checkIssue) string {
	switch {
	case text(asMap(report["regions"])["status"]) == "NOK":
		return "rejected"
	case len(issues) > 0:
		return "limited"
	case text(report["error"]) != "":
		return "incomplete"
	case len(asMap(report["resource_types"])) > 0:
		return "healthy"
	}
	return "unverified"
}

// connectionIssues is the short form of the check summary of a connection; empty when it is healthy or has no report.
func connectionIssues(r Row) string {
	if text(r["status"]) == "STATUS_PENDING" {
		return "being verified"
	}
	report := asMap(r["status_details"])
	if len(report) == 0 {
		return ""
	}
	issues := checkIssues(report)
	switch checkOutcome(report, issues) {
	case "rejected":
		return "credentials rejected"
	case "limited":
		return plural(len(missingPermissions(report, issues)), "permission") + " missing"
	case "incomplete", "unverified":
		return "permissions not checked"
	}
	return ""
}

// plural is the count and the noun, with an s unless the count is 1.
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

// scheduleIssues is the short form of what is wrong with a schedule: its deleted connections.
func scheduleIssues(r Row) string {
	if n := len(texts(r["missing_connection_ids"])); n > 0 {
		return plural(n, "deleted connection")
	}
	return ""
}

// runDetails is the message of a run, or how many resources it skipped, or that a failed run reported nothing.
func runDetails(r Row) string {
	details := asMap(r["status_details"])
	if skipped, _ := details["skipped"].([]any); len(skipped) > 0 {
		return plural(len(skipped), "resource") + " skipped"
	}
	if message := text(details["message"]); message != "" {
		return message
	}
	if text(r["status"]) == "FAILED" {
		return "No details were reported"
	}
	return ""
}
