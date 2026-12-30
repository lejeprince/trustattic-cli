package tui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/trustattic/trustattic-cli/internal/client"
)

// databaseSnapshot is the backup type a dump is exported from, and relationalDatabase the resources whose snapshots can be exported.
const (
	databaseSnapshot   = "DATABASE_SNAPSHOT"
	relationalDatabase = "RELATIONAL_DATABASE"
)

// transfer is where a schedule sends its backups besides keeping them.
type transfer struct{ region, vault, bucket string }

// transferOf is the transfer a schedule has.
func transferOf(r Row) transfer {
	t := asMap(asMap(r["settings"])["transfer"])
	return transfer{text(t["region"]), text(t["vault"]), text(asMap(asMap(t["database_dump"])["object_storage"])["bucket"])}
}

// canCopy tells whether the provider copies the backup type to another region; an empty kind is any provider, and an empty resourceType any resource.
func canCopy(types client.ExternalTypes, kind, resourceType, backupType string) bool {
	return types.CopyableBackupType != nil && slices.ContainsFunc(*types.CopyableBackupType, func(one client.RestorableBackupTypeMap) bool {
		return (kind == "" || strings.EqualFold(one.ProviderKind, kind)) && (resourceType == "" || one.ResourceType == resourceType) && slices.Contains(one.BackupType, backupType)
	})
}

// copySources are the connections a schedule backs up: those its filters name, else all of the project.
func copySources(connections []Row, a Answers) []Row {
	named := a["connection_ids"]
	if len(named) == 0 {
		return connections
	}
	return slices.DeleteFunc(slices.Clone(connections), func(c Row) bool { return !slices.Contains(named, text(c["id"])) })
}

// copyFields are the questions about copies; none when nothing of the project can be copied or exported.
func copyFields(r Row, c *catalog) []Field {
	saved := transferOf(r)
	copies := map[string]bool{}
	if c.types.CopyableBackupType != nil {
		for _, one := range *c.types.CopyableBackupType {
			for _, connection := range c.items["connections"] {
				if strings.EqualFold(one.ProviderKind, text(connection["provider_kind"])) {
					copies[strings.ToLower(one.ProviderKind)] = true
				}
			}
		}
	}
	names := map[string]bool{}
	for _, region := range c.types.Regions {
		for _, alias := range region.Aliases {
			if copies[strings.ToLower(alias.ProviderKind)] {
				for _, name := range alias.Alias {
					names[name] = true
				}
			}
		}
	}
	if saved.region != "" {
		names[saved.region] = true
	}

	var fields []Field
	if len(names) > 0 {
		choices := []Choice{{"No copy", ""}}
		for _, name := range slices.Sorted(maps.Keys(names)) {
			choices = append(choices, Choice{name, name})
		}
		fields = append(fields, Field{Key: "copy_region", Prompt: "Copy each backup to another region", Help: "Type / to find a region", Choices: choices, Initial: []string{saved.region}})
	}
	exports := slices.ContainsFunc(c.types.BackupType, func(one client.BackupTypeMap) bool {
		return one.ResourceType == relationalDatabase && slices.Contains(one.BackupType, databaseSnapshot)
	})
	if exports || saved.bucket != "" {
		fields = append(fields, Field{Key: "export_bucket", Prompt: "Export database dumps to this bucket (optional)", Help: "For relational databases on AWS. The schedule then backs up only databases", Initial: []string{saved.bucket}})
	}
	return fields
}

// copiesAbout says what a schedule that copies or exports backs up.
func copiesAbout(api client.ClientWithResponsesInterface, a Answers) (string, func(context.Context, string) About) {
	to := transfer{region: a.one("copy_region"), bucket: a.one("export_bucket")}
	return strings.Join([]string{pageCopies, to.region, to.bucket}, "\n"), func(ctx context.Context, project string) About {
		cost := faint.Render("Copies and exports cost money in your cloud account.")
		if to == (transfer{}) {
			return About{Text: "Both are optional\n" + cost}
		}
		c, err := loadCatalog(ctx, api, project, "connections")
		if err != nil {
			return About{Text: "Could not read what can be copied: " + clean(err.Error())}
		}
		pairs, err := backupPairs(c.types, nil, to, copySources(c.items["connections"], a))
		if err != nil {
			return About{Text: statusColour("ATTENTION").Render(clean(err.Error()))}
		}
		for i, pair := range pairs {
			resourceType, _, _ := strings.Cut(pair, "=")
			pairs[i] = typeLabel(resourceType)
		}
		return About{Text: "Only these can be sent, and the schedule backs up nothing else: " + bold.Render(strings.Join(pairs, ", ")) + "\n" + cost}
	}
}

// backupPairs are the backup types a schedule is sent with, as the web form does it: those it has, and the first type of every other resource type. A schedule that copies or exports takes only the types that can be sent. Nil leaves them as they are.
func backupPairs(types client.ExternalTypes, r Row, to transfer, sources []Row) ([]string, error) {
	items, _ := asMap(asMap(r["settings"])["backup"])["backup_type"].([]any)
	had := transferOf(r)
	if len(items) > 0 && had != (transfer{}) && had.region == to.region && had.bucket == to.bucket {
		return nil, nil
	}
	sends := func(resourceType, backupType string) bool {
		if to.bucket != "" && backupType != databaseSnapshot {
			return false
		}
		// The platform asks every connection of the schedule whether it can copy every backup type.
		return to.region == "" || canCopy(types, "", resourceType, backupType) && !slices.ContainsFunc(sources, func(c Row) bool {
			return !canCopy(types, text(c["provider_kind"]), "", backupType)
		})
	}

	has := map[string]bool{}
	var saved, out []string
	for _, item := range items {
		one := asMap(item)
		resourceType, backupType := text(one["resource_type"]), text(one["backup_type"])
		saved = append(saved, resourceType+"="+backupType)
		if sends(resourceType, backupType) {
			has[resourceType] = true
			out = append(out, resourceType+"="+backupType)
		}
	}
	// A schedule that already sent its backups keeps its own choice of types.
	if len(out) == 0 || had == (transfer{}) || to == (transfer{}) {
		for _, one := range types.BackupType {
			i := slices.IndexFunc(one.BackupType, func(backupType string) bool {
				return sends(one.ResourceType, backupType) && (to.bucket == "" || one.ResourceType == relationalDatabase)
			})
			if !has[one.ResourceType] && i >= 0 {
				out = append(out, one.ResourceType+"="+one.BackupType[i])
			}
		}
	}
	if len(out) == 0 && to != (transfer{}) {
		return nil, cannotSend(types, to, sources)
	}
	if slices.Equal(out, saved) {
		return nil, nil
	}
	return out, nil
}

// cannotSend names the connections that stop a copy.
func cannotSend(types client.ExternalTypes, to transfer, sources []Row) error {
	var names []string
	for _, c := range sources {
		copies := types.CopyableBackupType != nil && slices.ContainsFunc(*types.CopyableBackupType, func(one client.RestorableBackupTypeMap) bool {
			return strings.EqualFold(one.ProviderKind, text(c["provider_kind"])) && (to.bucket == "" || slices.Contains(one.BackupType, databaseSnapshot))
		})
		if !copies {
			names = append(names, rowName(c))
		}
	}
	if to.region == "" || len(names) == 0 {
		return errors.New("none of these backups can be sent there")
	}
	return fmt.Errorf("these connections cannot copy such backups to another region: %s. Choose other connections with Smart Select", strings.Join(names, ", "))
}
