package tui

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

const (
	newID   = "12121212-1212-1212-1212-121212121212"
	secret  = "s3cr3t-value"
	roleARN = "arn:aws:iam::123456789012:role/TrustatticAccess"
)

const (
	keylessBody = `{"external_id":"ext-77","broker_role_arn":"arn:aws:iam::284984956891:role/TrustatticBroker","template_url":"https://t.example/customer-access.yaml","launch_url":"https://console.example/launch?stack=1"}`
	savedBody   = `{"id":"` + newID + `","name":"prod","provider_kind":"aws","status":"STATUS_PENDING"}`
	reportBody  = `{"regions":{"status":"OK","message":"eu-west-1 reachable"}}`
)

// forms makes the fake platform answer what the connection form asks and saves.
func forms(f *fake) {
	f.routes["/project/p/connection/keyless"] = keylessBody
	f.routes["POST /project/p/connection"] = savedBody
	f.routes["PUT /project/p/connection/"+connID] = savedBody
	f.routes["/project/p/connection/"+newID+"/check"] = reportBody
}

func enter(m *Model) { press(m, tea.KeyEnter) }

func TestForm_NewKeylessConnectionWaitsForTheRoleThenChecksIt(t *testing.T) {
	m, platform := connectionsApp(t, forms)
	require.Contains(t, keysOf(m), "<n> New")

	typ(m, "n")
	require.Contains(t, frame(m), "New connection")
	require.Contains(t, frame(m), "Name")
	answer(m, "prod")
	require.Contains(t, frame(m), "Provider")
	answer(m, "aws")
	require.Contains(t, frame(m), "AWS access")
	answer(m, "keyless")

	for _, want := range []string{"ext-77", "arn:aws:iam::284984956891:role/TrustatticBroker", "https://console.example/launch?stack=1", "https://t.example/customer-access.yaml", "Role ARN"} {
		require.Contains(t, frame(m), want)
	}
	require.Empty(t, platform.changes(), "nothing is saved while the role is not given")
	answer(m, roleARN)

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "POST", got[0].Method)
	require.Equal(t, "/project/shop/connection", got[0].Path)
	require.JSONEq(t, `{"name":"prod","provider_kind":"aws","access_data":{"auth_method":"federated","role_arn":"`+roleARN+`"}}`, got[0].Body)
	require.True(t, platform.has("/project/shop/connection/"+newID+"/check", "", ""), "a keyless connection is checked after saving")
	require.Contains(t, frame(m), "eu-west-1 reachable", "the report is shown")
	require.NotContains(t, frame(m), "Role ARN", "the form is closed")
}

func TestForm_NewConnectionWithAccessKeys(t *testing.T) {
	m, platform := connectionsApp(t, forms)

	typ(m, "n")
	answer(m, "prod")
	answer(m, "aws")
	answer(m, "keys")
	answer(m, "AKIA")
	require.Contains(t, frame(m), "Secret access key")
	typ(m, secret)
	require.NotContains(t, frame(m), secret, "a secret is typed hidden")
	require.NotContains(t, frame(m), "ext-77", "the keyless values belong to the keyless method")
	enter(m)

	got := platform.changes()
	require.Len(t, got, 1)
	require.JSONEq(t, `{"name":"prod","provider_kind":"aws","access_data":{"access_key_id":"AKIA","secret_access_key":"`+secret+`"}}`, got[0].Body)
	require.NotContains(t, frame(m), secret)
	require.Contains(t, footer(m), "Done: created connection")
	require.False(t, platform.has("/project/shop/connection/"+newID+"/check", "", ""), "access keys are not checked by the form, as in the web UI")
}

func TestForm_NewGcpConnectionTakesTheKeyFileAsItIs(t *testing.T) {
	key := `{"type":"service_account","project_id":"p","private_key":"` + secret + `"}`
	path := filepath.Join(t.TempDir(), "key.json")
	require.NoError(t, os.WriteFile(path, []byte(key), 0o600))
	m, platform := connectionsApp(t, forms)

	typ(m, "n")
	answer(m, "prod-gcp")
	answer(m, "gcp")
	require.Contains(t, frame(m), "JSON key file")
	answer(m, path)

	got := platform.changes()
	require.Len(t, got, 1)
	require.JSONEq(t, `{"name":"prod-gcp","provider_kind":"gcp","access_data":`+key+`}`, got[0].Body)
	require.NotContains(t, frame(m), secret)
}

func TestForm_NewGcpConnectionWithAMissingFileSendsNothing(t *testing.T) {
	m, platform := connectionsApp(t, forms)

	typ(m, "n")
	answer(m, "prod-gcp")
	answer(m, "gcp")
	answer(m, "/does/not/exist.json")

	require.Empty(t, platform.changes())
	require.Contains(t, frame(m), "no such file or directory")
}

func TestForm_NewGcpConnectionWithTheKeyPastedAsThePathDoesNotShowIt(t *testing.T) {
	m, platform := connectionsApp(t, forms)

	typ(m, "n")
	answer(m, "prod-gcp")
	answer(m, "gcp")
	answer(m, `{"type":"service_account","private_key":"`+secret+`"}`)

	require.Empty(t, platform.changes())
	refusal := regexp.MustCompile(`Error: .*`).FindString(frame(m))
	require.Contains(t, refusal, "read json key file")
	require.NotContains(t, refusal, secret)
}

func TestForm_NewAzureConnection(t *testing.T) {
	m, platform := connectionsApp(t, forms)

	typ(m, "n")
	answer(m, "prod-az")
	answer(m, "azure")
	answer(m, "tenant-1")
	answer(m, "client-1")
	typ(m, secret)
	require.NotContains(t, frame(m), secret)
	enter(m)
	answer(m, "sub-1")

	got := platform.changes()
	require.Len(t, got, 1)
	require.JSONEq(t, `{"name":"prod-az","provider_kind":"azure","access_data":{"tenant_id":"tenant-1","client_id":"client-1","client_secret":"`+secret+`","subscription_id":"sub-1"}}`, got[0].Body)
}

func TestForm_WithoutKeylessSetupTheKeylessChoiceSaysSo(t *testing.T) {
	m, platform := connectionsApp(t, func(f *fake) {
		forms(f)
		f.failing["GET /project/shop/connection/keyless"] = 400
	})

	typ(m, "n")
	answer(m, "prod")
	answer(m, "aws")
	answer(m, "keyless")

	require.Contains(t, frame(m), "no keyless setup")
	require.NotContains(t, frame(m), "ext-77")
	require.Empty(t, platform.changes())
}

func TestForm_AKeylessSetupThatFailsIsShown(t *testing.T) {
	m, _ := connectionsApp(t, func(f *fake) {
		forms(f)
		f.failing["GET /project/shop/connection/keyless"] = 500
	})

	typ(m, "n")
	answer(m, "prod")
	answer(m, "aws")
	answer(m, "keyless")

	require.Contains(t, frame(m), "keyless setup")
	require.Contains(t, frame(m), "500")
}

func TestForm_AMethodOutsideTheChoicesIsRefused(t *testing.T) {
	m, platform := connectionsApp(t, forms)

	typ(m, "n")
	answer(m, "prod")
	answer(m, "aws")
	answer(m, "password")

	require.Contains(t, frame(m), "keyless, keys")
	require.Contains(t, frame(m), "AWS access", "the question is asked again")
	require.Empty(t, platform.changes())
}

func TestForm_AnAnswerOutsideTheChoicesIsRefused(t *testing.T) {
	m, platform := connectionsApp(t, forms)

	typ(m, "n")
	answer(m, "prod")
	answer(m, "oracle")

	require.Contains(t, frame(m), "Provider", "the question is asked again")
	require.Contains(t, frame(m), "aws, azure or gcp")
	require.Empty(t, platform.changes())
}

func TestForm_NameIsRequired(t *testing.T) {
	m, platform := connectionsApp(t, forms)

	typ(m, "n")
	enter(m)

	require.Contains(t, frame(m), "needed")
	require.Contains(t, frame(m), "Name")
	require.Empty(t, platform.changes())
}

func TestForm_OpensOnAnEmptyList(t *testing.T) {
	m, _ := connectionsApp(t, func(f *fake) {
		forms(f)
		f.routes["/project/p/connection"] = list()
	})
	require.Contains(t, frame(m), "No connections here yet. Press n to add one.")

	typ(m, "n")

	require.Contains(t, frame(m), "New connection")
}

func TestForm_EditKeepsTheCredentialsUnlessAsked(t *testing.T) {
	m, platform := connectionsApp(t, forms)
	require.Contains(t, keysOf(m), "<e> Edit")

	typ(m, "e")
	require.Contains(t, frame(m), "prod-aws", "the name is filled in")
	backspaces(m, len("prod-aws"))
	answer(m, "renamed")
	require.Contains(t, frame(m), "Change the credentials")
	enter(m)

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "PUT", got[0].Method)
	require.Equal(t, "/project/shop/connection/"+connID, got[0].Path)
	require.JSONEq(t, `{"name":"renamed"}`, got[0].Body)
}

func TestForm_EditCanChangeTheCredentials(t *testing.T) {
	m, platform := connectionsApp(t, forms)

	typ(m, "e")
	enter(m)
	backspaces(m, len("no"))
	answer(m, "yes")
	require.Contains(t, frame(m), "AWS access")
	answer(m, "keys")
	answer(m, "AKIA2")
	answer(m, secret)

	got := platform.changes()
	require.Len(t, got, 1)
	require.JSONEq(t, `{"name":"prod-aws","access_data":{"access_key_id":"AKIA2","secret_access_key":"`+secret+`"}}`, got[0].Body)
	require.NotContains(t, frame(m), secret)
}

func TestForm_EscCancelsAndRestoresTheInput(t *testing.T) {
	m, platform := connectionsApp(t, forms)

	typ(m, "n")
	answer(m, "prod")
	answer(m, "aws")
	answer(m, "keys")
	answer(m, "AKIA")
	typ(m, secret)
	press(m, tea.KeyEscape)

	require.Empty(t, platform.changes())
	require.NotContains(t, frame(m), "Secret access key")
	typ(m, ":abc")
	require.Contains(t, frame(m), ":abc", "the next prompt shows what is typed")
}

func TestForm_RefusedInReadOnlyMode(t *testing.T) {
	t.Setenv("TRUSTATTIC_READONLY", "1")
	m, platform := connectionsApp(t, forms)
	require.NotContains(t, keysOf(m), "<n> New")

	typ(m, "n")

	require.Contains(t, frame(m), "read-only")
	require.NotContains(t, frame(m), "New connection")
	require.Empty(t, platform.changes())
}

func TestForm_NeedsThePermission(t *testing.T) {
	viewOnly := list(`{"account":{"id":"` + meID + `","name":"Jane","email":"jane@example.com","type":"USER","status":"ACTIVE","created_at":"2026-12-01T00:00:00Z"},"permissions_scope":[{"project_id":"` + shopID.String() + `","permissions":["project/view"]}]}`)
	m, platform := connectionsApp(t, func(f *fake) {
		forms(f)
		f.routes["/account"] = viewOnly
	})
	require.NotContains(t, keysOf(m), "<n> New")
	require.NotContains(t, keysOf(m), "<e> Edit")

	typ(m, "n")

	require.Contains(t, frame(m), "needs permission connection/manage")
	require.NotContains(t, frame(m), "New connection")
	require.Empty(t, platform.changes())
}

func TestForm_AFailureShowsTheErrorAndNoSecret(t *testing.T) {
	m, platform := connectionsApp(t, func(f *fake) {
		forms(f)
		f.failing["POST /project/shop/connection"] = 400
	})

	typ(m, "n")
	answer(m, "prod")
	answer(m, "aws")
	answer(m, "keys")
	answer(m, "AKIA")
	answer(m, secret)

	require.Len(t, platform.changes(), 1, "a write is never repeated")
	require.Contains(t, frame(m), "400")
	require.NotContains(t, frame(m), secret)
}

func TestForm_TheScreenDoesNotRefreshUnderTheForm(t *testing.T) {
	m, platform := connectionsApp(t, forms)
	typ(m, "n")
	before := len(platform.requests())
	m.screen.lastAttempt = time.Time{}

	send(m, tickMsg{})

	require.Len(t, platform.requests(), before, "the screen does not refresh under a form")
}

func TestForm_FitsASmallScreen(t *testing.T) {
	m, _ := connectionsApp(t, forms)
	send(m, tea.WindowSizeMsg{Width: 80, Height: 20})

	typ(m, "n")
	requireFits(t, m, 80, 20)
	answer(m, "prod")
	answer(m, "aws")
	answer(m, "keyless")
	require.Contains(t, frame(m), "Role ARN")
	requireFits(t, m, 80, 20)
}

func TestForm_AKeylessCheckThatFailsAfterSavingClosesTheFormAndSaysSo(t *testing.T) {
	m, platform := connectionsApp(t, func(f *fake) {
		forms(f)
		f.failing["GET /project/shop/connection/"+newID+"/check"] = 500
	})

	typ(m, "n")
	answer(m, "prod")
	answer(m, "aws")
	answer(m, "keyless")
	answer(m, roleARN)

	require.NotContains(t, frame(m), "New connection", "the connection is saved, so the form is closed")
	require.Contains(t, frame(m), "saved, but the check did not run")
	enter(m)
	require.Len(t, platform.changes(), 1, "a second enter does not save the connection again")
}

// connectionsApp opens the app on the connections screen of the project shop.
func connectionsApp(t *testing.T, setup func(*fake)) (*Model, *fake) {
	t.Helper()
	m, platform := startAppWith(t, "shop", setup)
	goTo(m, "connections")
	return m, platform
}
