package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// connectionForm asks what the web form asks; row is nil for a new connection.
func connectionForm(ctx context.Context, api client.ClientWithResponsesInterface, project string, row Row) (Form, error) {
	edit := row != nil

	// A 400 says the platform has no keyless setup, as in the web form; the connection then takes access keys.
	var setup *client.ConnectionKeylessSetup
	if !edit || text(row["provider_kind"]) == "aws" {
		got, err := action.KeylessSetup(ctx, api, project, "aws")
		switch apiErr, ok := errors.AsType[*cli.APIError](err); {
		case ok && apiErr.StatusCode == http.StatusBadRequest:
		case err != nil:
			return Form{}, err
		default:
			setup = &got
		}
	}

	kind := func(answers map[string]string) string {
		if edit {
			return text(row["provider_kind"])
		}
		return answers["provider_kind"]
	}
	changing := func(answers map[string]string) bool { return !edit || answers["credentials"] == "yes" }
	methods := []string{"keyless", "keys"}
	if edit {
		methods = []string{"keys", "keyless"}
	}

	var steps []Step
	if !edit {
		kinds, err := action.Providers(ctx, api)
		if err != nil {
			return Form{}, err
		}
		steps = append(steps, Step{Key: "provider_kind", Label: "Provider", Choices: kinds, Default: "aws"})
	}
	steps = append(steps, Step{Key: "name", Label: "Name", Default: text(row["name"])})
	if edit {
		steps = append(steps, Step{Key: "credentials", Label: "Change the credentials?", Choices: []string{"no", "yes"}})
	}
	steps = append(steps, Step{Key: "method", Label: "AWS access", Choices: methods, Skip: func(a map[string]string) bool {
		return setup == nil || kind(a) != "aws" || !changing(a)
	}})
	for _, c := range action.Credentials {
		step := Step{Key: c.Key, Label: c.Label, Secret: c.Secret && !c.File, Skip: func(a map[string]string) bool {
			return kind(a) != c.Kind || !changing(a) || (c.Kind == "aws" && c.Keyless != (setup != nil && a["method"] == "keyless"))
		}}
		if c.File {
			step.Label = "Path of the " + c.Label
		}
		if c.Keyless {
			step.Note = func(map[string]string) string {
				return fmt.Sprintf("Create the role in your AWS account, then give its ARN.\n"+
					"  Open: %s\n"+
					"  Or use the template %s with\n"+
					"    External ID:     %s\n"+
					"    Broker role ARN: %s\n"+
					"  `trustattic connection keyless` prints these values.",
					clean(setup.LaunchUrl), clean(setup.TemplateUrl), clean(setup.ExternalId), clean(setup.BrokerRoleArn))
			}
		}
		steps = append(steps, step)
	}

	label := "create"
	if edit {
		label = "update"
	}
	return Form{Label: label, Noun: "connection", Steps: steps, Submit: func(ctx context.Context, a map[string]string) (string, error) {
		name, provider := a["name"], kind(a)
		var data *client.AccessData
		if changing(a) {
			values := map[string]string{}
			for _, c := range action.Credentials {
				value, asked := a[c.Key]
				if !asked {
					continue
				}
				if c.File {
					content, err := os.ReadFile(value)
					if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
						err = pathErr.Err
					}
					if err != nil {
						return "", fmt.Errorf("read %s: %w", strings.ToLower(c.Label), err)
					}
					value = string(content)
				}
				values[c.Key] = value
			}
			built, err := action.AccessData(provider, values)
			if err != nil {
				return "", err
			}
			data = &built
		}

		var saved []byte
		if edit {
			id, err := rowID(row)
			if err != nil {
				return "", err
			}
			saved, err = action.UpdateConnection(ctx, api, project, id, client.ConnectionPutJSONRequestBody{Name: &name, AccessData: data})
			if err != nil {
				return "", err
			}
		} else {
			var err error
			saved, err = action.CreateConnection(ctx, api, project, client.ConnectionPostJSONRequestBody{Name: &name, ProviderKind: &provider, AccessData: data})
			if err != nil {
				return "", err
			}
		}

		// The web form checks a keyless connection right after saving, to show whether the role works.
		if a["role_arn"] == "" {
			return "", nil
		}
		var connection struct{ ID uuid.UUID }
		if err := json.Unmarshal(saved, &connection); err != nil {
			return "", fmt.Errorf("saved, but the connection is not readable: %w", err)
		}
		body, err := action.CheckConnection(ctx, api, project, connection.ID)
		if err != nil {
			return "", fmt.Errorf("saved, but the check did not run: %w", err)
		}
		var report Row
		if err := json.Unmarshal(body, &report); err != nil {
			return "", fmt.Errorf("parse report: %w", err)
		}
		return details(report, nil), nil
	}}, nil
}
