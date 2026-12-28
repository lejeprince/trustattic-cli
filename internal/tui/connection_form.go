package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// The steps of the connection form before the credentials, which follow one by one as action.Credentials lists them.
const (
	connName = iota
	connProvider
	connChange
	connMethod
	connCredentials
)

// connectionKind is the provider of the connection: the row's when it is edited, else the answer.
func connectionKind(r Row, answers []string) string {
	if r != nil {
		return text(r["provider_kind"])
	}
	return answers[connProvider]
}

// changesCredentials tells whether the credentials are asked: always for a new connection, else when the person wants them changed.
func changesCredentials(r Row, answers []string) bool {
	return r == nil || answers[connChange] == "yes"
}

func connectionForm(api client.ClientWithResponsesInterface) *Form {
	return &Form{
		Noun:   "connection",
		Create: action.Get("connection.create"),
		Update: action.Get("connection.update"),
		Steps:  connectionSteps,
		Check: func(ctx context.Context, project string, answers []string, answered int) string {
			if answered != connMethod || answers[connMethod] != "keyless" {
				return ""
			}
			setup, err := action.KeylessSetup(ctx, api, project, "aws")
			if apiErr, ok := errors.AsType[*cli.APIError](err); ok && apiErr.StatusCode == http.StatusBadRequest {
				return "The platform has no keyless setup: press up and choose keys"
			}
			if err != nil {
				return "Could not read the keyless setup: " + err.Error()
			}
			return fmt.Sprintf("Create the role in your AWS account, then give its ARN.\n"+
				"  Open: %s\n"+
				"  Or use the template %s with\n"+
				"    External ID:     %s\n"+
				"    Broker role ARN: %s\n"+
				"  `trustattic connection keyless` prints these values.",
				clean(setup.LaunchUrl), clean(setup.TemplateUrl), clean(setup.ExternalId), clean(setup.BrokerRoleArn))
		},
		Submit: func(ctx context.Context, project string, r Row, answers []string) (Result, error) {
			name, provider := answers[connName], connectionKind(r, answers)
			var data *client.AccessData
			values := map[string]string{}
			if changesCredentials(r, answers) {
				for i, c := range action.Credentials {
					value := answers[connCredentials+i]
					if value == "" {
						continue
					}
					if c.File {
						content, err := os.ReadFile(value)
						if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
							err = pathErr.Err
						}
						if err != nil {
							return Result{}, fmt.Errorf("read %s: %w", strings.ToLower(c.Label), err)
						}
						value = string(content)
					}
					values[c.Key] = value
				}
				built, err := action.AccessData(provider, values)
				if err != nil {
					return Result{}, err
				}
				data = &built
			}

			var saved []byte
			var err error
			if r == nil {
				saved, err = action.CreateConnection(ctx, api, project, client.ConnectionPostJSONRequestBody{Name: &name, ProviderKind: &provider, AccessData: data})
			} else {
				var id uuid.UUID
				if id, err = rowID(r); err != nil {
					return Result{}, err
				}
				saved, err = action.UpdateConnection(ctx, api, project, id, client.ConnectionPutJSONRequestBody{Name: &name, AccessData: data})
			}
			if err != nil {
				return Result{}, err
			}

			var connection struct {
				ID     uuid.UUID
				Status string
			}
			unreadable := json.Unmarshal(saved, &connection)
			saves := Result{}
			if unreadable == nil && connection.ID != uuid.Nil {
				saves.ID = connection.ID.String()
			}
			// The web form checks a keyless connection right after saving, to show whether the role works.
			if values["role_arn"] == "" {
				if connection.Status == "STATUS_PENDING" {
					saves.Note = "Its access is being verified."
				}
				return saves, nil
			}
			if unreadable != nil {
				return Result{Report: "saved, but the connection is not readable: " + unreadable.Error()}, nil
			}
			body, err := action.CheckConnection(ctx, api, project, connection.ID)
			if err != nil {
				saves.Report = "saved, but the check did not run: " + err.Error()
				return saves, nil
			}
			var report Row
			if err := json.Unmarshal(body, &report); err != nil {
				saves.Report = "saved, but the check report is not readable: " + err.Error()
				return saves, nil
			}
			saves.Report = details(report)
			return saves, nil
		},
	}
}

// connectionSteps are the questions of the form, filled in from the connection when there is one.
func connectionSteps(r Row) []Step {
	needed := func(answer string) string {
		if answer == "" {
			return "An answer is needed"
		}
		return ""
	}
	oneOf := func(choices ...string) func(string) string {
		return func(answer string) string {
			if !slices.Contains(choices, answer) {
				return "Choose " + strings.Join(choices, ", ")
			}
			return ""
		}
	}

	steps := []Step{
		connName: {Prompt: "Name", Initial: text(r["name"]), Refuse: needed},
		connProvider: {
			Prompt: "Provider: aws, azure or gcp",
			Skip:   func([]string) bool { return r != nil },
			Refuse: func(answer string) string {
				if len(action.CredentialsFor(answer, false)) == 0 {
					return "Choose aws, azure or gcp"
				}
				return ""
			},
		},
		connChange: {
			Prompt:  "Change the credentials? yes or no",
			Initial: "no",
			Skip:    func([]string) bool { return r == nil },
			Refuse:  oneOf("yes", "no"),
		},
		connMethod: {
			Prompt: "AWS access: keyless or keys",
			Skip: func(answers []string) bool {
				return connectionKind(r, answers) != "aws" || !changesCredentials(r, answers)
			},
			Refuse: oneOf("keyless", "keys"),
		},
	}
	for _, c := range action.Credentials {
		prompt := c.Label
		if c.File {
			prompt = "Path of the " + c.Label
		}
		steps = append(steps, Step{
			Prompt: prompt,
			Secret: c.Secret && !c.File,
			Refuse: needed,
			Skip: func(answers []string) bool {
				return connectionKind(r, answers) != c.Kind || !changesCredentials(r, answers) ||
					(c.Kind == "aws" && c.Keyless != (answers[connMethod] == "keyless"))
			},
		})
	}
	return steps
}
