package cli_test

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

// isolate moves the config dir to a temporary home and returns it, so a test never touches the real one.
func isolate(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	dir, err := os.UserConfigDir()
	require.NoError(t, err)
	return dir
}

func TestSaveConfig_ThenLoadConfig_RoundTrips(t *testing.T) {
	isolate(t)

	err := cli.SaveConfig(cli.Config{Token: "svc-abc", CurrentProject: "acme"})
	require.NoError(t, err)

	got, err := cli.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, "svc-abc", got.Token)
	require.Equal(t, "acme", got.CurrentProject)
}

func TestSaveConfig_LeavesNoTemporaryFile(t *testing.T) {
	dir := isolate(t)

	require.NoError(t, cli.SaveConfig(cli.Config{Token: "one"}))
	require.NoError(t, cli.SaveConfig(cli.Config{Token: "two"}))

	entries, err := os.ReadDir(filepath.Join(dir, "trustattic"))
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "config.yaml", entries[0].Name())
}

func TestSaveConfig_WritesWithOwnerOnlyPermissions(t *testing.T) {
	dir := isolate(t)

	require.NoError(t, cli.SaveConfig(cli.Config{Token: "svc-abc"}))

	info, err := os.Stat(filepath.Join(dir, "trustattic", "config.yaml"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func TestLoadConfig_MissingFile_ReturnsZeroValueNoError(t *testing.T) {
	isolate(t)

	got, err := cli.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, cli.Config{}, got)
}

func TestResolveToken_PrefersEnvVarOverConfig(t *testing.T) {
	t.Setenv("TRUSTATTIC_TOKEN", "env-token")

	got, err := cli.ResolveToken(cli.Config{Token: "config-token"})
	require.NoError(t, err)
	require.Equal(t, "env-token", got)
}

func TestResolveToken_FallsBackToConfig(t *testing.T) {
	t.Setenv("TRUSTATTIC_TOKEN", "")

	got, err := cli.ResolveToken(cli.Config{Token: "config-token"})
	require.NoError(t, err)
	require.Equal(t, "config-token", got)
}

func TestResolveToken_ErrorsWhenNeitherIsSet(t *testing.T) {
	t.Setenv("TRUSTATTIC_TOKEN", "")

	_, err := cli.ResolveToken(cli.Config{})
	require.ErrorIs(t, err, cli.ErrNotLoggedIn)
}

func TestResolveAPIURL_DefaultsWhenEnvUnset(t *testing.T) {
	t.Setenv("TRUSTATTIC_API_URL", "")
	require.Equal(t, cli.DefaultAPIURL, cli.ResolveAPIURL())
}

func TestResolveAPIURL_PrefersEnvVar(t *testing.T) {
	t.Setenv("TRUSTATTIC_API_URL", "http://localhost:8080")
	require.Equal(t, "http://localhost:8080", cli.ResolveAPIURL())
}

// TestSaveConfig_TightensPermissionsOnAnExistingLooserFile covers the fact
// that os.WriteFile's mode argument only applies when it *creates* the file:
// a config file that already exists as 0644 (however it got that way) kept
// those permissions across every later `trustattic login`, leaving the
// service-account token world-readable.
func TestSaveConfig_TightensPermissionsOnAnExistingLooserFile(t *testing.T) {
	dir := isolate(t)

	configDir := filepath.Join(dir, "trustattic")
	require.NoError(t, os.MkdirAll(configDir, 0o755))
	path := filepath.Join(configDir, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("token: stale\n"), 0o644))
	require.NoError(t, os.Chmod(path, 0o644))
	require.NoError(t, os.Chmod(configDir, 0o755))

	require.NoError(t, cli.SaveConfig(cli.Config{Token: "svc-abc"}))

	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	dirInfo, err := os.Stat(configDir)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())
}

// TestDefaultAPIURL_IncludesTheSpecsBasePath guards the base-path prefix:
// oapi-codegen's client doesn't embed the spec's `servers:` block, so a base
// URL without /api/v2 would 404 against every real endpoint.
func TestDefaultAPIURL_IncludesTheSpecsBasePath(t *testing.T) {
	require.Equal(t, "https://api.trustattic.com/api/v2", cli.DefaultAPIURL)
}

func TestUpdateConfig_ConcurrentChangesAllSurvive(t *testing.T) {
	isolate(t)
	require.NoError(t, cli.SaveConfig(cli.Config{Token: "secret"}))

	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			require.NoError(t, cli.UpdateConfig(func(c *cli.Config) {
				if c.NumberedProjects == nil {
					c.NumberedProjects = map[string][]string{}
				}
				c.NumberedProjects[fmt.Sprint(i)] = []string{"shop", "", "dev"}
			}))
		})
	}
	wg.Wait()

	cfg, err := cli.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, "secret", cfg.Token)
	require.Len(t, cfg.NumberedProjects, 20)
	require.Equal(t, []string{"shop", "", "dev"}, cfg.NumberedProjects["7"])
}

func TestConfig_NumberedProjectsRoundTrip(t *testing.T) {
	isolate(t)
	want := map[string][]string{"acct-1": {"shop", "", "dev"}, "acct-2": {"acme"}}

	require.NoError(t, cli.SaveConfig(cli.Config{Token: "t", NumberedProjects: want}))

	got, err := cli.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, want, got.NumberedProjects)
}

func TestUpdateConfig_BrokenFileSavesNothing(t *testing.T) {
	dir := isolate(t)
	path := filepath.Join(dir, "trustattic", "config.yaml")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte("token: [broken"), 0o600))

	err := cli.UpdateConfig(func(c *cli.Config) { c.CurrentProject = "acme" })

	require.Error(t, err)
	data, readErr := os.ReadFile(path)
	require.NoError(t, readErr)
	require.Equal(t, "token: [broken", string(data))
}

func TestUpdateConfig_UnchangedLeavesTheFileUntouched(t *testing.T) {
	dir := isolate(t)
	path := filepath.Join(dir, "trustattic", "config.yaml")
	require.NoError(t, cli.SaveConfig(cli.Config{Token: "secret", NumberedProjects: map[string][]string{"acct": {"shop"}}}))
	old := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(path, old, old))

	require.NoError(t, cli.UpdateConfig(func(c *cli.Config) {}))

	info, err := os.Stat(path)
	require.NoError(t, err)
	require.True(t, info.ModTime().Before(time.Now().Add(-30*time.Minute)))
}

func TestUpdateConfig_UnchangedCreatesNoFile(t *testing.T) {
	dir := isolate(t)

	require.NoError(t, cli.UpdateConfig(func(c *cli.Config) {}))

	require.NoFileExists(t, filepath.Join(dir, "trustattic", "config.yaml"))
}

func TestUpdateConfig_ChangeInsideTheMapIsSaved(t *testing.T) {
	isolate(t)
	require.NoError(t, cli.SaveConfig(cli.Config{NumberedProjects: map[string][]string{"acct": {"shop", ""}}}))

	require.NoError(t, cli.UpdateConfig(func(c *cli.Config) { c.NumberedProjects["acct"][1] = "acme" }))

	cfg, err := cli.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, []string{"shop", "acme"}, cfg.NumberedProjects["acct"])
}
