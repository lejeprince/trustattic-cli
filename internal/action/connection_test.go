package action_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

const secret = "s3cr3t-value"

func accessJSON(t *testing.T, kind string, values map[string]string) string {
	t.Helper()
	data, err := action.AccessData(kind, values)
	require.NoError(t, err)
	body, err := json.Marshal(data)
	require.NoError(t, err)
	return string(body)
}

func TestAccessData_ProvidersAsTheWebFormSendsThem(t *testing.T) {
	require.JSONEq(t, `{"auth_method":"federated","role_arn":"arn:aws:iam::123456789012:role/TrustatticAccess"}`,
		accessJSON(t, "aws", map[string]string{"role_arn": "arn:aws:iam::123456789012:role/TrustatticAccess"}))
	require.JSONEq(t, `{"access_key_id":"AKIA","secret_access_key":"`+secret+`"}`,
		accessJSON(t, "aws", map[string]string{"access_key_id": "AKIA", "secret_access_key": secret}))
	require.JSONEq(t, `{"tenant_id":"t","client_id":"c","client_secret":"`+secret+`","subscription_id":"s"}`,
		accessJSON(t, "azure", map[string]string{"tenant_id": "t", "client_id": "c", "client_secret": secret, "subscription_id": "s"}))

	key := `{"type":"service_account","project_id":"p","private_key":"` + secret + `"}`
	require.JSONEq(t, key, accessJSON(t, "gcp", map[string]string{"json_key": key}), "the key file is sent as it is, as the web UI does")
}

func TestAccessData_RequiredFieldsAreChecked(t *testing.T) {
	for name, tc := range map[string]struct {
		kind   string
		values map[string]string
		want   string
	}{
		"aws without anything":    {"aws", map[string]string{}, "Access key ID"},
		"aws without the secret":  {"aws", map[string]string{"access_key_id": "AKIA"}, "Secret access key"},
		"azure without a field":   {"azure", map[string]string{"tenant_id": "t", "client_id": "c", "client_secret": secret}, "Subscription ID"},
		"gcp without the key":     {"gcp", map[string]string{}, "JSON key"},
		"a provider with no form": {"oracle", map[string]string{"a": "b"}, "oracle"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := action.AccessData(tc.kind, tc.values)
			require.ErrorIs(t, err, cli.ErrUsage)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestAccessData_RoleAndKeysTogetherAreRefused(t *testing.T) {
	_, err := action.AccessData("aws", map[string]string{"role_arn": "arn", "access_key_id": "AKIA", "secret_access_key": secret})
	require.ErrorIs(t, err, cli.ErrUsage)
	require.NotContains(t, err.Error(), secret)
}

func TestAccessData_ABadJSONKeyNeverEchoesTheKey(t *testing.T) {
	for _, bad := range []string{"{" + secret, secret, `["` + secret + `"]`} {
		_, err := action.AccessData("gcp", map[string]string{"json_key": bad})
		require.ErrorIs(t, err, cli.ErrUsage)
		require.NotContains(t, err.Error(), secret)
		require.NotContains(t, err.Error(), "invalid character", "a JSON syntax error names a character of the key")
	}
}

func TestCredentials_TheTableHasWhatEachFormAsks(t *testing.T) {
	keys := func(kind string, keyless bool) []string {
		var out []string
		for _, c := range action.CredentialsFor(kind, keyless) {
			out = append(out, c.Key)
		}
		return out
	}
	require.Equal(t, []string{"role_arn"}, keys("aws", true))
	require.Equal(t, []string{"access_key_id", "secret_access_key"}, keys("aws", false))
	require.Equal(t, []string{"json_key"}, keys("gcp", false))
	require.Equal(t, []string{"tenant_id", "client_id", "client_secret", "subscription_id"}, keys("azure", false))
	require.Empty(t, keys("oracle", false))

	secrets := map[string]bool{}
	for _, c := range action.Credentials {
		require.NotEmpty(t, c.Label, c.Key)
		secrets[c.Key] = c.Secret
	}
	for _, key := range []string{"secret_access_key", "client_secret", "json_key"} {
		require.True(t, secrets[key], "%s is a secret", key)
	}
	for _, key := range []string{"role_arn", "access_key_id", "tenant_id", "client_id", "subscription_id"} {
		require.False(t, secrets[key], "%s is not a secret", key)
	}
}

// platformAPI serves one answer for every request and records the last one.
func platformAPI(t *testing.T, status int, body string) (*client.ClientWithResponses, *http.Request, *string) {
	t.Helper()
	var seen http.Request
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = *r
		b, _ := io.ReadAll(r.Body)
		sent = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	api, err := client.NewClientWithResponses(srv.URL)
	require.NoError(t, err)
	return api, &seen, &sent
}

func TestCreateConnection_PostsTheBodyAndReturnsTheConnection(t *testing.T) {
	api, seen, sent := platformAPI(t, http.StatusCreated, `{"id":"11111111-1111-1111-1111-111111111111","name":"prod","status":"STATUS_PENDING"}`)
	name, kind := "prod", "aws"
	var data client.AccessData
	require.NoError(t, data.UnmarshalJSON([]byte(`{"access_key_id":"AKIA","secret_access_key":"`+secret+`"}`)))

	got, err := action.CreateConnection(context.Background(), api, "acme", client.ConnectionPostJSONRequestBody{Name: &name, ProviderKind: &kind, AccessData: &data})

	require.NoError(t, err)
	require.Contains(t, string(got), "STATUS_PENDING")
	require.Equal(t, "POST /project/acme/connection", seen.Method+" "+seen.URL.Path)
	require.JSONEq(t, `{"name":"prod","provider_kind":"aws","access_data":{"access_key_id":"AKIA","secret_access_key":"`+secret+`"}}`, *sent)
}

func TestCreateConnection_AnErrorNamesNeitherTheBodyNorTheSecret(t *testing.T) {
	api, _, _ := platformAPI(t, http.StatusBadRequest, `{"code":"bad_request","message":"access data is invalid"}`)
	name := "prod"
	var data client.AccessData
	require.NoError(t, data.UnmarshalJSON([]byte(`{"secret_access_key":"`+secret+`"}`)))

	_, err := action.CreateConnection(context.Background(), api, "acme", client.ConnectionPostJSONRequestBody{Name: &name, AccessData: &data})

	require.ErrorContains(t, err, "access data is invalid")
	require.NotContains(t, err.Error(), secret)
	require.Equal(t, 1, cli.ExitCode(err))
}

func TestUpdateConnection_PutsOnlyWhatIsGiven(t *testing.T) {
	api, seen, sent := platformAPI(t, http.StatusAccepted, `{"id":"11111111-1111-1111-1111-111111111111","name":"new","status":"STATUS_PENDING"}`)
	id := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	name := "new"

	got, err := action.UpdateConnection(context.Background(), api, "acme", id, client.ConnectionPutJSONRequestBody{Name: &name})

	require.NoError(t, err)
	require.Contains(t, string(got), "new")
	require.Equal(t, "PUT /project/acme/connection/"+id.String(), seen.Method+" "+seen.URL.Path)
	require.JSONEq(t, `{"name":"new"}`, *sent)
}

func TestKeylessSetup_AsksForTheProvider(t *testing.T) {
	api, seen, _ := platformAPI(t, http.StatusOK, `{"external_id":"ext","broker_role_arn":"arn:broker","template_url":"https://t","launch_url":"https://l"}`)

	got, err := action.KeylessSetup(context.Background(), api, "acme", "aws")

	require.NoError(t, err)
	require.Equal(t, "ext", got.ExternalId)
	require.Equal(t, "https://l", got.LaunchUrl)
	require.Equal(t, "/project/acme/connection/keyless", seen.URL.Path)
	require.Equal(t, "aws", seen.URL.Query().Get("provider_kind"))
}

func TestKeylessSetup_NotOfferedIsAnAPIError(t *testing.T) {
	api, _, _ := platformAPI(t, http.StatusBadRequest, `{"code":"keyless_not_supported","message":"no keyless setup"}`)

	_, err := action.KeylessSetup(context.Background(), api, "acme", "gcp")

	apiErr, ok := errors.AsType[*cli.APIError](err)
	require.True(t, ok)
	require.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
}

func TestProviders_OnlyThoseTheCLIHasFieldsFor(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want []string
	}{
		"none":             {`{"providers":[]}`, nil},
		"one":              {`{"providers":[{"kind":"gcp","features":[]}]}`, []string{"gcp"}},
		"two, one unknown": {`{"providers":[{"kind":"aws","features":[]},{"kind":"oracle","features":[]}]}`, []string{"aws"}},
		"all, sorted":      {`{"providers":[{"kind":"azure","features":[]},{"kind":"gcp","features":[]},{"kind":"aws","features":[]}]}`, []string{"aws", "azure", "gcp"}},
	} {
		t.Run(name, func(t *testing.T) {
			api, seen, _ := platformAPI(t, http.StatusOK, tc.body)

			got, err := action.Providers(context.Background(), api)

			require.NoError(t, err)
			require.Equal(t, tc.want, got)
			require.Equal(t, "/external-types", seen.URL.Path)
		})
	}
}
