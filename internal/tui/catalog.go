package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
	"golang.org/x/sync/errgroup"
)

// catalog is what the pick lists of the forms offer: the types of the platform and the items of the project.
type catalog struct {
	types client.ExternalTypes
	items map[string][]Row
}

// readRows reads every page of a list.
func readRows(ctx context.Context, fetch action.Fetch) ([]Row, error) {
	body, err := action.ListAll(ctx, fetch)
	if err != nil {
		return nil, err
	}
	var list struct {
		Data []Row `json:"data"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("parse list: %w", err)
	}
	return list.Data, nil
}

// readTypes reads the providers, regions and types the platform knows.
func readTypes(ctx context.Context, api client.ClientWithResponsesInterface) (client.ExternalTypes, error) {
	resp, err := api.CommonExternalTypesWithResponse(ctx)
	if err != nil {
		return client.ExternalTypes{}, fmt.Errorf("read the types: %w", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return client.ExternalTypes{}, fmt.Errorf("read the types: %w", err)
	}
	if resp.JSON200 == nil {
		return client.ExternalTypes{}, errors.New("read the types: the answer is not JSON")
	}
	return *resp.JSON200, nil
}

// loadCatalog reads the types and the lists of the kinds together.
func loadCatalog(ctx context.Context, api client.ClientWithResponsesInterface, project string, kinds ...string) (*catalog, error) {
	c := &catalog{items: map[string][]Row{}}
	lists := make([][]Row, len(kinds))
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		c.types, err = readTypes(ctx, api)
		return err
	})
	for i, kind := range kinds {
		g.Go(func() (err error) {
			if lists[i], err = readRows(ctx, listFetch(api, project, kind)); err != nil {
				return fmt.Errorf("read %s: %w", kind, err)
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	for i, kind := range kinds {
		c.items[kind] = lists[i]
	}
	return c, nil
}

// counted is the values of a field over the resources and how many have each.
func (c *catalog) counted(field string) map[string]int {
	count := map[string]int{}
	for _, r := range c.items["resources"] {
		if v := text(r[field]); v != "" {
			count[v]++
		}
	}
	return count
}

// withCount is the label with how many resources have it.
func withCount(label string, n int) string {
	if n == 0 {
		return label
	}
	return label + "  (" + strconv.Itoa(n) + ")"
}

// choices are the options of a pick list: providers, resource_types, backup_types, backup_statuses, regions, tags, or the items of a kept list by name.
func (c *catalog) choices(kind string) []Choice {
	var out []Choice
	switch kind {
	case "providers":
		for _, p := range c.types.Providers {
			out = append(out, Choice{providerLabel(p.Kind), p.Kind})
		}
	case "resource_types":
		// The types the project has come first.
		count := c.counted("resource_type")
		for _, t := range c.types.ResourceType {
			if _, found := count[t]; !found {
				count[t] = 0
			}
		}
		for _, t := range slices.SortedFunc(maps.Keys(count), func(a, b string) int {
			return cmp.Or(cmp.Compare(count[b], count[a]), strings.Compare(a, b))
		}) {
			out = append(out, Choice{withCount(typeLabel(t), count[t]), t})
		}
	case "backup_types":
		var types []string
		for _, one := range c.types.BackupType {
			types = append(types, one.BackupType...)
		}
		for _, t := range slices.Compact(slices.Sorted(slices.Values(types))) {
			out = append(out, Choice{typeLabel(t), t})
		}
	case "backup_statuses":
		for _, s := range c.types.BackupStatus {
			out = append(out, Choice{statusWord("backups", s), s})
		}
	case "held":
		return []Choice{{"Held", "true"}, {"Not held", "false"}}
	case "regions":
		count := c.counted("provider_region")
		for _, region := range slices.Sorted(maps.Keys(count)) {
			out = append(out, Choice{withCount(region, count[region]), region})
		}
	case "tags":
		count := map[string]int{}
		for _, r := range c.items["resources"] {
			tags, _ := r["tags"].([]any)
			for _, t := range tags {
				tag := asMap(t)
				key := text(tag["key"])
				count[key]++
				for _, value := range texts(tag["value"]) {
					if value != "" {
						count[key+":"+value]++
					}
				}
			}
		}
		for _, tag := range slices.Sorted(maps.Keys(count)) {
			label := tag
			if !strings.Contains(tag, ":") {
				label += " (any value)"
			}
			out = append(out, Choice{withCount(label, count[tag]), tag})
		}
	default:
		names := map[string]string{}
		for _, r := range c.items["connections"] {
			names[text(r["id"])] = rowName(r)
		}
		for _, r := range c.items[kind] {
			label := cmp.Or(rowName(r), shortID(listID(kind, r)))
			switch kind {
			case "connections":
				label += " · " + providerLabel(r["provider_kind"])
			case "resources":
				label += " · " + strings.Join(slices.DeleteFunc([]string{typeLabel(text(r["resource_type"])), names[text(r["connection_id"])], text(r["provider_region"])},
					func(s string) bool { return s == "" }), " · ")
			}
			out = append(out, Choice{label, listID(kind, r)})
		}
		slices.SortStableFunc(out, func(a, b Choice) int { return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)) })
	}
	return unique(out)
}

// with adds the values an item already has and the list lacks, such as a deleted connection.
func with(choices []Choice, values []string, gone string) []Choice {
	for _, v := range values {
		if !slices.ContainsFunc(choices, func(c Choice) bool { return c.Value == v }) {
			label := v
			if gone != "" {
				label = gone + " " + shortID(v)
			}
			choices = append(choices, Choice{label, v})
		}
	}
	return choices
}

// labelsOf are the labels of the picked values.
func labelsOf(choices []Choice, values []string) []string {
	labels := make([]string, len(values))
	for i, v := range values {
		labels[i] = v
		for _, c := range choices {
			if c.Value == v {
				labels[i], _, _ = strings.Cut(c.Label, "  (")
			}
		}
	}
	return labels
}

// permissionChoices are the permissions of the platform, in words.
func permissionChoices(ctx context.Context, api client.ClientWithResponsesInterface, held []string) ([]Choice, error) {
	resp, err := api.CommonPermissionsWithResponse(ctx)
	if err != nil {
		return nil, fmt.Errorf("list permissions: %w", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("list permissions: %w", err)
	}
	if resp.JSON200 == nil {
		return nil, errors.New("list permissions: the answer is not JSON")
	}
	words := map[string]string{
		action.ProjectView: "See everything in the project", action.ProjectManage: "Manage the project, its members and restores",
		action.ConnectionManage: "Manage connections", action.ScheduleManage: "Manage schedules",
	}
	var out []Choice
	for _, p := range resp.JSON200.Data {
		label := p
		if words[p] != "" {
			label = words[p] + "  (" + p + ")"
		}
		out = append(out, Choice{label, p})
	}
	return with(out, held, ""), nil
}
