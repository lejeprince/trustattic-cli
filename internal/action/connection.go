package action

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// Credential is one value a connection to a provider needs, as the web form asks it.
type Credential struct {
	Key, Label string
	// Kind is the provider; Keyless marks the role of a keyless AWS connection, which replaces the access keys.
	Kind    string
	Keyless bool
	// Secret values are never shown, and the commands read them from a file, never from a flag.
	Secret bool
	// File values are asked as the path of a file whose content is the value.
	File bool
}

// Credentials is every credential of every provider the CLI can connect.
var Credentials = []Credential{
	{Key: "role_arn", Label: "Role ARN", Kind: "aws", Keyless: true},
	{Key: "access_key_id", Label: "Access key ID", Kind: "aws"},
	{Key: "secret_access_key", Label: "Secret access key", Kind: "aws", Secret: true},
	{Key: "json_key", Label: "JSON key file", Kind: "gcp", Secret: true, File: true},
	{Key: "tenant_id", Label: "Tenant ID", Kind: "azure"},
	{Key: "client_id", Label: "Client ID", Kind: "azure"},
	{Key: "client_secret", Label: "Client secret", Kind: "azure", Secret: true},
	{Key: "subscription_id", Label: "Subscription ID", Kind: "azure"},
}

// CredentialsFor returns what a connection to the provider needs; keyless picks the role of AWS instead of its access keys. It is empty for a provider the CLI has no form for.
func CredentialsFor(kind string, keyless bool) []Credential {
	return slices.DeleteFunc(slices.Clone(Credentials), func(c Credential) bool { return c.Kind != kind || c.Keyless != keyless })
}

// AccessData builds the access data of a connection from its credentials by key. Only required values are checked, and no error holds a value.
func AccessData(kind string, values map[string]string) (client.AccessData, error) {
	var data client.AccessData
	keyless := kind == "aws" && values["role_arn"] != ""
	needed := CredentialsFor(kind, keyless)
	if len(needed) == 0 {
		return data, fmt.Errorf("%w: the CLI has no credentials for provider %q", cli.ErrUsage, kind)
	}
	for _, c := range needed {
		if values[c.Key] == "" {
			return data, fmt.Errorf("%w: %s is required", cli.ErrUsage, c.Label)
		}
	}

	var err error
	switch {
	case keyless && (values["access_key_id"] != "" || values["secret_access_key"] != ""):
		return data, fmt.Errorf("%w: give a role ARN or access keys, not both", cli.ErrUsage)
	case keyless:
		method, role := client.Federated, values["role_arn"]
		err = data.FromAccessData0(client.AccessData0{AuthMethod: &method, RoleArn: &role})
	case kind == "aws":
		id, secret := values["access_key_id"], values["secret_access_key"]
		err = data.FromAccessData0(client.AccessData0{AccessKeyId: &id, SecretAccessKey: &secret})
	case kind == "gcp":
		// The provider reads the key file's own fields, as the web form sends them.
		var key map[string]json.RawMessage
		if json.Unmarshal([]byte(values["json_key"]), &key) != nil {
			return data, fmt.Errorf("%w: the JSON key file is not a JSON object", cli.ErrUsage)
		}
		err = data.UnmarshalJSON([]byte(values["json_key"]))
	default:
		err = data.FromAccessData2(client.AccessData2{
			TenantId:       values["tenant_id"],
			ClientId:       values["client_id"],
			ClientSecret:   values["client_secret"],
			SubscriptionId: values["subscription_id"],
		})
	}
	if err != nil {
		return data, fmt.Errorf("encode access data: %w", err)
	}
	return data, nil
}

// Providers returns the provider kinds the API offers that the CLI can ask credentials for, sorted.
func Providers(ctx context.Context, api client.ClientWithResponsesInterface) ([]string, error) {
	resp, err := api.CommonExternalTypesWithResponse(ctx)
	if err != nil {
		return nil, failed("list providers", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("list providers: %w", err)
	}
	if resp.JSON200 == nil {
		return nil, errors.New("list providers: the answer is not JSON")
	}

	var kinds []string
	for _, p := range resp.JSON200.Providers {
		if len(CredentialsFor(p.Kind, false)) > 0 {
			kinds = append(kinds, p.Kind)
		}
	}
	slices.Sort(kinds)
	return kinds, nil
}
