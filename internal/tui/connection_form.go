package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

const (
	keyless    = "keyless"
	accessKeys = "keys"
	// rolePage is the title of the page that asks for the role of a keyless connection.
	rolePage = "Role"
)

func connectionForm(api client.ClientWithResponsesInterface) *Form {
	return &Form{
		Noun:   "connection",
		View:   "connections",
		Create: action.Get("connection.create"),
		Update: action.Get("connection.update"),
		Load: func(ctx context.Context, _ string, r Row, _ []Row) ([]Step, error) {
			var providers []Choice
			if r == nil {
				c, err := loadCatalog(ctx, api, "")
				if err != nil {
					return nil, err
				}
				// Only the providers the CLI has credentials for.
				providers = slices.DeleteFunc(c.choices("providers"), func(c Choice) bool { return len(action.CredentialsFor(c.Value, false)) == 0 })
				if len(providers) == 0 {
					return nil, errors.New("the platform offers no provider this version can connect: update trustattic")
				}
			}
			return connectionSteps(r, providers), nil
		},
		About: func(a Answers, title string) (string, func(context.Context, string) About) {
			if title != rolePage {
				return title, nil
			}
			return title, func(ctx context.Context, project string) About { return keylessAbout(ctx, api, project) }
		},
		Submit: func(ctx context.Context, project string, r Row, a Answers) (Result, error) {
			return saveConnection(ctx, api, project, r, a)
		},
	}
}

// keylessAbout is how to create the role of a keyless connection, with the link that opens AWS.
func keylessAbout(ctx context.Context, api client.ClientWithResponsesInterface, project string) About {
	setup, err := action.KeylessSetup(ctx, api, project, "aws")
	if apiErr, ok := errors.AsType[*cli.APIError](err); ok && apiErr.StatusCode == http.StatusBadRequest {
		return About{Text: "The platform has no keyless setup: press esc and choose access keys"}
	}
	if err != nil {
		return About{Text: "Could not read the keyless setup: " + clean(err.Error())}
	}
	return About{Link: setup.LaunchUrl, Text: strings.Join([]string{
		bold.Render("1. Create the role in your AWS account"),
		"   " + hyperlink("Open AWS and create the role", setup.LaunchUrl) + "   ctrl+o opens the link, ctrl+y copies it",
		"   Or select the whole link and open it on any computer:",
		bare + clean(setup.LaunchUrl),
		bold.Render("2. Copy the role ARN") + " from the Outputs tab of the stack once it is created",
		"",
		"   The role lets Trustattic list instances, databases and their backups, create images and snapshots, and restore from them. No keys are stored.",
		"   " + faint.Render("By hand instead: create a stack from ") + hyperlink("the CloudFormation template", setup.TemplateUrl) + faint.Render(", with a role name that starts with TrustatticAccess, and"),
		"   " + faint.Render("External ID      ") + clean(setup.ExternalId),
		"   " + faint.Render("Broker role ARN  ") + clean(setup.BrokerRoleArn),
	}, "\n")}
}

// connectionSteps are the pages of the form, filled in from the connection when there is one.
func connectionSteps(r Row, providers []Choice) []Step {
	kind := func(a Answers) string {
		if r != nil {
			return text(r["provider_kind"])
		}
		return a.one("provider")
	}
	keeps := func(a Answers) bool { return r != nil && a.one("change") != "yes" }

	first := Step{Title: "Provider", Fields: []Field{
		{Key: "provider", Prompt: "Provider", Choices: providers},
		{Key: "name", Prompt: "Name", Help: "What the connection is called in Trustattic", Required: true},
	}}
	if r != nil {
		first = Step{Title: "Name", Fields: []Field{
			{Key: "name", Prompt: "Name", Required: true, Initial: []string{text(r["name"])}},
			{Key: "change", Prompt: "Credentials", Choices: []Choice{{"Keep the ones it has", "no"}, {"Give new ones", "yes"}}},
		}}
	}
	steps := []Step{first, {
		Title: "Access",
		Skip:  func(a Answers) bool { return kind(a) != "aws" || keeps(a) },
		Fields: []Field{{Key: "method", Prompt: "Access method", Choices: []Choice{
			{"Keyless (recommended): Trustattic assumes a role you create, no keys are stored", keyless},
			{"Access keys: a key pair of an IAM user, stored encrypted", accessKeys},
		}}},
	}}

	// One page for each way to sign in: its credentials.
	page := func(title, provider string, byRole bool) Step {
		step := Step{Title: title, Skip: func(a Answers) bool {
			return kind(a) != provider || keeps(a) || (provider == "aws" && byRole != (a.one("method") == keyless))
		}}
		for _, c := range action.CredentialsFor(provider, byRole) {
			field := Field{Key: c.Key, Prompt: c.Label, Required: true, Secret: c.Secret && !c.File}
			switch {
			case c.File:
				field.Prompt = "Path of the " + c.Label
				field.Help = "The key file of a service account, such as ~/Downloads/key.json"
				field.Refuse = func(answer string) string {
					if _, err := os.Stat(homePath(answer)); err != nil {
						// The answer is not repeated: it can be the key itself, pasted by mistake.
						return "there is no file at this path"
					}
					return ""
				}
			case c.Key == "role_arn":
				field.Help = "Such as arn:aws:iam::123456789012:role/TrustatticAccess"
				field.Refuse = func(answer string) string {
					if !strings.HasPrefix(answer, "arn:") || !strings.Contains(answer, ":role/") {
						return "a role ARN looks like arn:aws:iam::123456789012:role/TrustatticAccess"
					}
					return ""
				}
			}
			step.Fields = append(step.Fields, field)
		}
		return step
	}
	return append(steps, page(rolePage, "aws", true), page("Access keys", "aws", false), page("Service account", "gcp", false), page("App registration", "azure", false))
}

// homePath is the path with a leading ~ as the home directory, since no shell reads it.
func homePath(path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return path
}

func saveConnection(ctx context.Context, api client.ClientWithResponsesInterface, project string, r Row, a Answers) (Result, error) {
	name, provider := a.one("name"), a.one("provider")
	var data *client.AccessData
	if r == nil || a.one("change") == "yes" {
		if r != nil {
			provider = text(r["provider_kind"])
		}
		values := map[string]string{}
		for _, c := range action.Credentials {
			value := a.one(c.Key)
			if value != "" && c.File {
				content, err := os.ReadFile(homePath(value))
				if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
					err = pathErr.Err
				}
				if err != nil {
					return Result{}, fmt.Errorf("read %s: %w", strings.ToLower(c.Label), err)
				}
				value = string(content)
			}
			if value != "" {
				values[c.Key] = value
			}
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
	if err := json.Unmarshal(saved, &connection); err != nil || connection.ID == uuid.Nil {
		return Result{Note: "The answer of the platform is not readable, so the connection was not checked"}, nil
	}
	// The page of the connection shows its state and its last check in words.
	result := Result{ID: connection.ID.String(), Open: data != nil}
	if connection.Status == "STATUS_PENDING" {
		result.Note = "Its access is being verified"
	}
	// As the web form does, a keyless connection is checked right after saving, to show whether the role works.
	if a.one("role_arn") != "" {
		result.Note = ""
		if _, err := action.CheckConnection(ctx, api, project, connection.ID); err != nil {
			result.Note = "The check did not run: " + err.Error()
		}
	}
	return result, nil
}
