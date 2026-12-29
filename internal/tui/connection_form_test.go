package tui

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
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
	keylessBody = `{"external_id":"ext-77","broker_role_arn":"arn:aws:iam::111122223333:role/TrustatticBroker","template_url":"https://t.example/customer-access.yaml","launch_url":"https://console.example/launch?stack=1"}`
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

// newConnection opens the form and answers its first page.
func newConnection(t *testing.T, m *Model, provider, name string) {
	t.Helper()
	typ(m, "n")
	choose(t, m, provider)
	answer(m, name)
}

func TestForm_NewKeylessConnectionWaitsForTheRoleThenChecksIt(t *testing.T) {
	m, platform := connectionsApp(t, withNewConnection)
	require.Contains(t, keysOf(m), "<n> New")

	typ(m, "n")
	require.Contains(t, frame(m), "New connection")
	for _, want := range []string{"AWS", "Azure", "GCP", "Name"} {
		require.Contains(t, frame(m), want)
	}
	require.NotContains(t, frame(m), "oracle", "only providers the CLI has credentials for")
	press(m, tea.KeyEscape)

	newConnection(t, m, "aws", "prod")
	require.Contains(t, frame(m), "Keyless (recommended)")
	require.Contains(t, frame(m), "Access keys")
	choose(t, m, keyless)

	for _, want := range []string{"ext-77", "arn:aws:iam::111122223333:role/TrustatticBroker", "Open AWS and create the role", "Role ARN"} {
		require.Contains(t, frame(m), want)
	}
	raw := m.View().Content
	require.Contains(t, raw, "\x1b]8;", "the link can be clicked")
	require.Contains(t, raw, "https://console.example/launch?stack=1")
	require.Contains(t, raw, "https://t.example/customer-access.yaml")

	answer(m, "not-an-arn")
	require.Contains(t, frame(m), "a role ARN looks like")
	require.Empty(t, platform.changes(), "nothing is saved while the role is not given")
	answer(m, roleARN)

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "POST", got[0].Method)
	require.Equal(t, "/project/shop/connection", got[0].Path)
	require.JSONEq(t, `{"name":"prod","provider_kind":"aws","access_data":{"auth_method":"federated","role_arn":"`+roleARN+`"}}`, got[0].Body)
	require.True(t, platform.has("/project/shop/connection/"+newID+"/check", "", ""), "a keyless connection is checked after saving")
	require.Nil(t, m.form)
	require.Contains(t, title(m), "Connections/prod", "the page of the connection opens")
	require.NotContains(t, frame(m), "{", "no JSON")
}

func TestForm_TheKeylessLinkOpensInTheBrowserAndIsCopied(t *testing.T) {
	var opened string
	defer func(before func(string) error) { openURL = before }(openURL)
	openURL = func(link string) error { opened = link; return nil }
	m, _ := connectionsApp(t, forms)
	newConnection(t, m, "aws", "prod")
	choose(t, m, keyless)
	require.Contains(t, keysOf(m), "<ctrl-o> Open the link")

	send(m, tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	require.Equal(t, "https://console.example/launch?stack=1", opened)

	send(m, tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	require.Contains(t, footer(m), "copied")

	openURL = func(string) error { return errors.New("no browser") }
	send(m, tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	require.Contains(t, frame(m), "ctrl+y copies it")
	require.NotNil(t, m.form)
}

func TestOpenInBrowser_OnlyHTTPS(t *testing.T) {
	for _, link := range []string{"", "file:///etc/passwd", "http://example.com", "-a Calculator"} {
		require.Error(t, openInBrowser(link), link)
	}
}

func TestForm_NewConnectionWithAccessKeys(t *testing.T) {
	m, platform := connectionsApp(t, forms)
	newConnection(t, m, "aws", "prod")
	choose(t, m, accessKeys)
	answer(m, "AKIA")
	require.Contains(t, frame(m), "Secret access key")
	fill(m, secret)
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

func TestForm_ChangingTheMethodSendsOnlyTheLastOne(t *testing.T) {
	m, platform := connectionsApp(t, forms)
	newConnection(t, m, "aws", "prod")
	choose(t, m, accessKeys)
	answer(m, "AKIA")
	press(m, tea.KeyEscape)
	press(m, tea.KeyUp)
	choose(t, m, keyless)
	answer(m, roleARN)

	got := platform.changes()
	require.Len(t, got, 1)
	require.NotContains(t, got[0].Body, "AKIA")
	require.Contains(t, got[0].Body, roleARN)
}

func TestForm_NewGcpConnectionTakesTheKeyFileAsItIs(t *testing.T) {
	key := `{"type":"service_account","project_id":"p","private_key":"` + secret + `"}`
	m, platform := connectionsApp(t, forms)
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(home, "key.json"), []byte(key), 0o600))

	newConnection(t, m, "gcp", "prod-gcp")
	require.Contains(t, frame(m), "key file")
	answer(m, "~/key.json")

	got := platform.changes()
	require.Len(t, got, 1)
	require.JSONEq(t, `{"name":"prod-gcp","provider_kind":"gcp","access_data":`+key+`}`, got[0].Body)
	require.NotContains(t, frame(m), secret)
}

func TestForm_NewGcpConnectionWithAMissingFileSendsNothing(t *testing.T) {
	m, platform := connectionsApp(t, forms)
	newConnection(t, m, "gcp", "prod-gcp")
	answer(m, "/does/not/exist.json")

	require.Empty(t, platform.changes())
	require.Contains(t, frame(m), "there is no file at this path")
}

func TestForm_AGcpKeyPastedAsThePathIsNotInTheRefusal(t *testing.T) {
	m, platform := connectionsApp(t, forms)
	newConnection(t, m, "gcp", "prod-gcp")
	answer(m, `{"type":"service_account","private_key":"`+secret+`"}`)

	require.Empty(t, platform.changes())
	refusal := regexp.MustCompile(`Error: .*`).FindString(frame(m))
	require.Contains(t, refusal, "there is no file")
	require.NotContains(t, refusal, secret)
}

func TestForm_NewAzureConnection(t *testing.T) {
	m, platform := connectionsApp(t, forms)
	newConnection(t, m, "azure", "prod-az")
	answer(m, "tenant-1")
	answer(m, "client-1")
	fill(m, secret)
	require.NotContains(t, frame(m), secret)
	enter(m)
	answer(m, "sub-1")

	got := platform.changes()
	require.Len(t, got, 1)
	require.JSONEq(t, `{"name":"prod-az","provider_kind":"azure","access_data":{"tenant_id":"tenant-1","client_id":"client-1","client_secret":"`+secret+`","subscription_id":"sub-1"}}`, got[0].Body)
}

func TestForm_WithoutKeylessSetupTheRolePageSaysSo(t *testing.T) {
	for status, want := range map[int]string{400: "no keyless setup", 500: "500"} {
		m, platform := connectionsApp(t, func(f *fake) {
			forms(f)
			f.failing["GET /project/shop/connection/keyless"] = status
		})
		newConnection(t, m, "aws", "prod")
		choose(t, m, keyless)

		require.Contains(t, frame(m), want)
		require.NotContains(t, frame(m), "ext-77")
		require.Empty(t, platform.changes())
	}
}

func TestForm_NameIsRequired(t *testing.T) {
	m, platform := connectionsApp(t, forms)
	typ(m, "n")
	skip(m, 2)

	require.Contains(t, frame(m), "Name is needed")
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
	answer(m, "renamed")
	require.Contains(t, frame(m), "Keep the ones it has")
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
	choose(t, m, "yes")
	choose(t, m, accessKeys)
	answer(m, "AKIA2")
	answer(m, secret)

	got := platform.changes()
	require.Len(t, got, 1)
	require.JSONEq(t, `{"name":"prod-aws","access_data":{"access_key_id":"AKIA2","secret_access_key":"`+secret+`"}}`, got[0].Body)
	require.NotContains(t, frame(m), secret)
}

func TestForm_EscLeavesAndRestoresTheInput(t *testing.T) {
	m, platform := connectionsApp(t, forms)
	newConnection(t, m, "aws", "prod")
	choose(t, m, accessKeys)
	answer(m, "AKIA")
	fill(m, secret)
	for range 3 {
		press(m, tea.KeyEscape)
	}

	require.Nil(t, m.form)
	require.Empty(t, platform.changes())
	typ(m, ":abc")
	require.Contains(t, frame(m), ":abc", "the next prompt shows what is typed")
}

func TestForm_RefusedInReadOnlyMode(t *testing.T) {
	t.Setenv("TRUSTATTIC_READONLY", "1")
	m, platform := connectionsApp(t, forms)
	require.Contains(t, keysOf(m), "<n> New (read-only)")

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

	newConnection(t, m, "aws", "prod")
	choose(t, m, accessKeys)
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
	press(m, tea.KeyEscape)
	newConnection(t, m, "aws", "prod")
	choose(t, m, keyless)
	require.Contains(t, frame(m), "Role ARN")
	requireFits(t, m, 80, 20)
}

func TestForm_AKeylessCheckThatFailsAfterSavingClosesTheFormAndSaysSo(t *testing.T) {
	m, platform := connectionsApp(t, func(f *fake) {
		forms(f)
		f.failing["GET /project/shop/connection/"+newID+"/check"] = 500
	})

	newConnection(t, m, "aws", "prod")
	choose(t, m, keyless)
	answer(m, roleARN)

	require.NotContains(t, frame(m), "New connection", "the connection is saved, so the form is closed")
	require.Contains(t, frame(m), "The check did not run")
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

// withRefusedRole makes the last check of the connection say that AWS refused the role.
func withRefusedRole(f *fake) {
	forms(f)
	f.routes["/project/shop/connection/keyless"] = keylessBody
	f.routes["/project/p/connection"] = list(`{"id":"` + connID + `","name":"prod-aws","provider_kind":"aws","status":"STATUS_FAILED","status_details":{"error":"operation error STS: AssumeRole, StatusCode: 403, api error AccessDenied: not authorized to perform: sts:AssumeRole"}}`)
}

func TestConnectionPage_ARefusedRoleSaysHowToFixIt(t *testing.T) {
	var opened string
	old := openURL
	openURL = func(link string) error { opened = link; return nil }
	t.Cleanup(func() { openURL = old })
	m, platform := connectionsApp(t, withRefusedRole)

	typ(m, "d")

	for _, want := range []string{"How to fix", "arn:aws:iam::111122223333:role/TrustatticBroker", "ext-77", "Create it again in AWS"} {
		require.Contains(t, frame(m), want)
	}
	require.Contains(t, m.View().Content, "\x1b]8;", "the link can be clicked")
	require.Contains(t, keysOf(m), "<ctrl-o> Open the link")
	send(m, tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	require.Equal(t, "https://console.example/launch?stack=1", opened)
	send(m, tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	require.Contains(t, footer(m), "copied")
	require.Empty(t, platform.changes())
}

func TestConnectionPage_AnotherFailureShowsNoRoleFix(t *testing.T) {
	m, platform := connectionsApp(t, withRejectedConnection)

	typ(m, "d")

	require.NotContains(t, frame(m), "How to fix")
	require.False(t, slices.ContainsFunc(platform.requests(), func(r request) bool { return strings.HasSuffix(r.Path, "/keyless") }))
}

func TestConnectionPage_SaysWhenTheRoleSetupCannotBeRead(t *testing.T) {
	m, _ := connectionsApp(t, func(f *fake) {
		withRefusedRole(f)
		delete(f.routes, "/project/p/connection/keyless")
		delete(f.routes, "/project/shop/connection/keyless")
	})

	typ(m, "d")

	require.Contains(t, frame(m), "Could not read the keyless setup")
}

// longLink is a link that does not fit one line.
var longLink = "https://console.example/launch?" + strings.Repeat("param_Name=some%20value&", 14) + "end=1"

func withLongLink(f *fake) {
	withRefusedRole(f)
	body := strings.Replace(keylessBody, "https://console.example/launch?stack=1", longLink, 1)
	f.routes["/project/p/connection/keyless"] = body
	f.routes["/project/shop/connection/keyless"] = body
}

// selected is what a selection of the lines that hold the link gives, without its line breaks.
func selected(m *Model) string {
	lines := frameLines(m)
	first := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "https://console.example/launch?") })
	if first < 0 {
		return ""
	}
	var out string
	for _, line := range lines[first:] {
		// A line that stops before the edge could be copied with spaces after it.
		if !strings.HasSuffix(line, "end=1") && len(line) != m.width {
			return "a short line: " + line
		}
		out += line
		if strings.HasSuffix(line, "end=1") {
			break
		}
	}
	return out
}

func TestKeylessLink_CanBeSelectedWhole(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 160, Height: 40}, {Width: 80, Height: 24}} {
		m, _ := connectionsApp(t, withLongLink)
		send(m, size)
		newConnection(t, m, "aws", "prod")
		choose(t, m, keyless)
		require.Equal(t, longLink, selected(m), "the form at %d columns", size.Width)
		require.Contains(t, frame(m), "2. Copy the role ARN")
		require.Contains(t, frame(m), "Such as arn:aws:iam", "the question stays in sight")
		requireFits(t, m, size.Width, size.Height)
	}

	m, _ := connectionsApp(t, withLongLink)
	send(m, tea.WindowSizeMsg{Width: 160, Height: 40})
	typ(m, "d")
	require.Equal(t, longLink, selected(m), "the page of a refused connection")
}

func TestKeylessLink_IsNeverShownInPart(t *testing.T) {
	m, _ := connectionsApp(t, withLongLink)
	send(m, tea.WindowSizeMsg{Width: 60, Height: 16})
	newConnection(t, m, "aws", "prod")
	choose(t, m, keyless)

	require.NotContains(t, frame(m), "https://console.example")
	require.Contains(t, frame(m), "make the window taller")
}
