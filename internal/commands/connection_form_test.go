package commands_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

const (
	secret  = "s3cr3t-value"
	created = `{"id":"` + id2 + `","name":"prod","provider_kind":"aws","status":"STATUS_PENDING"}`
)

func secretFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestConnectionCreate_AccessKeys(t *testing.T) {
	routes := map[string]answer{"POST /project/acme/connection": {201, created}}
	args := []string{"connection", "create", "--project", "acme", "--provider-kind", "aws", "--name", "prod", "--access-key-id", "AKIA"}
	want := `{"name":"prod","provider_kind":"aws","access_data":{"access_key_id":"AKIA","secret_access_key":"` + secret + `"}}`

	t.Run("the secret comes from standard input", func(t *testing.T) {
		calls := writable(t, routes)
		out, errOut, err := run(t, context.Background(), strings.NewReader(secret+"\n"), append(args, "--secret-access-key-file", "-", "--yes", "-o", "json")...)
		require.NoError(t, err)
		got := changes(*calls)
		require.Len(t, got, 1)
		require.JSONEq(t, want, got[0].Body, "the newline of the input is not part of the secret")
		require.Contains(t, out, "STATUS_PENDING")
		require.NotContains(t, out+errOut, secret)
	})
	t.Run("the secret comes from a file", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), append(args, "--secret-access-key-file", secretFile(t, secret+"\n"), "--yes")...)
		require.NoError(t, err)
		require.JSONEq(t, want, changes(*calls)[0].Body)
	})
	t.Run("an answer at the terminal confirms", func(t *testing.T) {
		calls := writable(t, routes)
		_, errOut, err := run(t, context.Background(), strings.NewReader("y\n"), append(args, "--secret-access-key-file", secretFile(t, secret))...)
		require.NoError(t, err)
		require.Len(t, changes(*calls), 1)
		require.Contains(t, errOut, "prod")
		require.NotContains(t, errOut, secret)
	})
	t.Run("a script without --yes exits 2 and sends nothing", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), append(args, "--secret-access-key-file", secretFile(t, secret))...)
		require.Equal(t, 2, cli.ExitCode(err))
		require.Contains(t, err.Error(), "--yes")
		require.Empty(t, *calls)
	})
	t.Run("a secret nobody gave is a usage error", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), append(args, "--yes")...)
		require.Equal(t, 2, cli.ExitCode(err))
		require.Contains(t, err.Error(), "Secret access key")
		require.Empty(t, *calls)
	})
	t.Run("a failure shows no secret", func(t *testing.T) {
		writable(t, map[string]answer{"POST /project/acme/connection": {400, `{"code":"bad_request","message":"access data is invalid"}`}})
		out, errOut, err := run(t, context.Background(), strings.NewReader(secret), append(args, "--secret-access-key-file", "-", "--yes")...)
		require.Error(t, err)
		require.Contains(t, err.Error(), "access data is invalid")
		require.NotContains(t, out+errOut+err.Error(), secret)
	})
	t.Run("read-only mode stops it before anything is read or sent", func(t *testing.T) {
		t.Setenv("TRUSTATTIC_READONLY", "") // the flag sets it for the process; the test puts it back
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), append(args, "--secret-access-key-file", "/does/not/exist", "--yes", "--readonly")...)
		require.ErrorIs(t, err, cli.ErrReadOnly)
		require.Empty(t, *calls)
	})
}

func TestConnectionCreate_OtherProviders(t *testing.T) {
	routes := map[string]answer{"POST /project/acme/connection": {201, created}}
	base := []string{"connection", "create", "--project", "acme", "--name", "prod", "--yes"}
	keyFile := `{"type":"service_account","project_id":"p","private_key":"` + secret + `"}`

	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"keyless aws": {
			[]string{"--provider-kind", "aws", "--role-arn", "arn:aws:iam::123456789012:role/TrustatticAccess"},
			`{"name":"prod","provider_kind":"aws","access_data":{"auth_method":"federated","role_arn":"arn:aws:iam::123456789012:role/TrustatticAccess"}}`,
		},
		"gcp sends the key file as it is": {
			[]string{"--provider-kind", "gcp", "--json-key-file", secretFile(t, keyFile)},
			`{"name":"prod","provider_kind":"gcp","access_data":` + keyFile + `}`,
		},
		"azure": {
			[]string{"--provider-kind", "azure", "--tenant-id", "t", "--client-id", "c", "--subscription-id", "s", "--client-secret-file", secretFile(t, secret)},
			`{"name":"prod","provider_kind":"azure","access_data":{"tenant_id":"t","client_id":"c","client_secret":"` + secret + `","subscription_id":"s"}}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			calls := writable(t, routes)
			_, _, err := run(t, context.Background(), noTerminal(t), append(append([]string{}, base...), tc.args...)...)
			require.NoError(t, err)
			require.JSONEq(t, tc.want, changes(*calls)[0].Body)
		})
	}
}

func TestConnectionCreate_KeyPastedAsTheFileFlagIsNotInTheError(t *testing.T) {
	calls := writable(t, nil)
	_, _, err := run(t, context.Background(), noTerminal(t), "connection", "create", "--project", "acme", "--yes",
		"--provider-kind", "gcp", "--name", "prod", "--json-key-file", `{"type":"service_account","private_key":"`+secret+`"}`)
	require.Error(t, err)
	require.NotContains(t, err.Error(), secret)
	require.Empty(t, *calls)
}

func TestConnectionCreate_UsageErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"no provider":             {"--name", "prod", "--role-arn", "arn"},
		"no name":                 {"--provider-kind", "aws", "--role-arn", "arn"},
		"a provider with no form": {"--provider-kind", "oracle", "--name", "prod"},
		"role and keys":           {"--provider-kind", "aws", "--name", "prod", "--role-arn", "arn", "--access-key-id", "AKIA"},
		"azure without a field":   {"--provider-kind", "azure", "--name", "prod", "--tenant-id", "t"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := writable(t, nil)
			_, _, err := run(t, context.Background(), noTerminal(t), append([]string{"connection", "create", "--project", "acme", "--yes"}, args...)...)
			require.Equal(t, 2, cli.ExitCode(err), "%v", err)
			require.Empty(t, *calls)
		})
	}
}

func TestNoFlagTakesASecret(t *testing.T) {
	for _, path := range [][]string{{"connection", "create"}, {"connection", "update"}} {
		cmd, _, err := newRoot().Find(path)
		require.NoError(t, err)
		for _, c := range action.Credentials {
			flag := strings.ReplaceAll(c.Key, "_", "-")
			if c.Secret {
				require.Nil(t, cmd.Flags().Lookup(flag), "%v: --%s would take a secret as a flag", path, flag)
				require.NotNil(t, cmd.Flags().Lookup(flag+"-file"), "%v: --%s-file", path, flag)
			} else {
				require.NotNil(t, cmd.Flags().Lookup(flag), "%v: --%s", path, flag)
			}
		}
		require.Nil(t, cmd.Flags().Lookup("password"))
		require.Nil(t, cmd.Flags().Lookup("secret"))
	}
}

func TestConnectionUpdate(t *testing.T) {
	list := envelope(`{"id":"`+id1+`","name":"prod-aws","provider_kind":"aws","status":"STATUS_OK"}`, `{"id":"`+id3+`","name":"prod-az","provider_kind":"azure","status":"STATUS_OK"}`)
	routes := map[string]answer{
		"GET /project/acme/connection":        {200, list},
		"PUT /project/acme/connection/" + id1: {202, created},
		"PUT /project/acme/connection/" + id3: {202, created},
	}

	t.Run("a new name changes the name alone", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), "connection", "update", id1, "--project", "acme", "--name", "renamed", "--yes")
		require.NoError(t, err)
		got := changes(*calls)
		require.Len(t, got, 1)
		require.JSONEq(t, `{"name":"renamed"}`, got[0].Body)
	})
	t.Run("new keys of the provider of the connection", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), strings.NewReader(secret), "connection", "update", id1, "--project", "acme",
			"--access-key-id", "AKIA2", "--secret-access-key-file", "-", "--yes")
		require.NoError(t, err)
		require.JSONEq(t, `{"access_data":{"access_key_id":"AKIA2","secret_access_key":"`+secret+`"}}`, changes(*calls)[0].Body)
	})
	t.Run("an azure connection takes the azure fields", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), "connection", "update", id3, "--project", "acme", "--yes",
			"--tenant-id", "t", "--client-id", "c", "--subscription-id", "s", "--client-secret-file", secretFile(t, secret))
		require.NoError(t, err)
		require.JSONEq(t, `{"access_data":{"tenant_id":"t","client_id":"c","client_secret":"`+secret+`","subscription_id":"s"}}`, changes(*calls)[0].Body)
	})
	t.Run("the fields of another provider are refused", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), "connection", "update", id1, "--project", "acme", "--yes", "--tenant-id", "t")
		require.Equal(t, 2, cli.ExitCode(err))
		require.Contains(t, err.Error(), "azure")
		require.Empty(t, changes(*calls))
	})
	t.Run("nothing to change is a usage error", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), "connection", "update", id1, "--project", "acme", "--yes")
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, changes(*calls))
	})
	t.Run("without --yes a script exits 2", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), "connection", "update", id1, "--project", "acme", "--name", "renamed")
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, changes(*calls))
	})
	t.Run("a connection that does not exist", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), "connection", "update", id2, "--project", "acme", "--name", "x", "--yes")
		require.Error(t, err)
		require.Empty(t, changes(*calls))
	})
}

func TestConnectionKeyless_PrintsTheValues(t *testing.T) {
	setup := `{"external_id":"ext-1","broker_role_arn":"arn:aws:iam::1:role/Broker","template_url":"https://t.example/t.yaml","launch_url":"https://l.example/launch"}`
	calls := writable(t, map[string]answer{"GET /project/acme/connection/keyless": {200, setup}})

	out, err := execute(t, "connection", "keyless", "--project", "acme", "-o", "json")

	require.NoError(t, err)
	for _, want := range []string{"ext-1", "arn:aws:iam::1:role/Broker", "https://t.example/t.yaml", "https://l.example/launch"} {
		require.Contains(t, out, want)
	}
	require.Equal(t, "GET /project/acme/connection/keyless", (*calls)[0].Method+" "+(*calls)[0].Path)
}

func TestConnectionKeyless_ProviderDefaultsToAWS(t *testing.T) {
	calls := platform(t, map[string]string{"/project/acme/connection/keyless": `{"external_id":"e","broker_role_arn":"b","template_url":"t","launch_url":"l"}`})
	_, err := execute(t, "connection", "keyless", "--project", "acme")
	require.NoError(t, err)
	require.Equal(t, "aws", (*calls)[0].Query.Get("provider_kind"))

	_, err = execute(t, "connection", "keyless", "--project", "acme", "--provider-kind", "gcp")
	require.NoError(t, err)
	require.Equal(t, "gcp", (*calls)[1].Query.Get("provider_kind"))
}
