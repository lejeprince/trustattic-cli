package update

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// releases is a fake release page that names the tag, and counts how often it is asked.
func releases(t *testing.T, tag string) (*Checker, *int) {
	t.Helper()
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if tag == "" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/releases/tag/"+tag, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return &Checker{Version: "1.2.0", URL: srv.URL + "/releases/latest", File: filepath.Join(t.TempDir(), "sub", "latest.json")}, &asked
}

func TestNewer(t *testing.T) {
	for name, c := range map[string]struct{ current, latest, want string }{
		"a newer minor":              {"1.2.0", "v1.3.0", "1.3.0"},
		"numbers, not text":          {"1.9.0", "v1.10.0", "1.10.0"},
		"the same":                   {"1.3.0", "v1.3.0", ""},
		"older than the build":       {"1.4.0", "v1.3.0", ""},
		"a release after its rc":     {"1.3.0-rc1", "v1.3.0", "1.3.0"},
		"a tag that is no version":   {"1.2.0", "nightly", ""},
		"terminal codes in the name": {"1.2.0", "v1.3.0%1b[31m", ""},
	} {
		t.Run(name, func(t *testing.T) {
			checker, _ := releases(t, c.latest)
			checker.Version = c.current
			require.Equal(t, c.want, checker.Newer(t.Context()))
		})
	}
}

func TestNewer_AsksOnceADay(t *testing.T) {
	checker, asked := releases(t, "v1.3.0")
	require.Equal(t, "1.3.0", checker.Newer(t.Context()))
	require.Equal(t, "1.3.0", checker.Newer(t.Context()))
	require.Equal(t, 1, *asked)

	checker.Version = "1.3.0"
	require.Empty(t, checker.Newer(t.Context()), "after the update the kept answer is no news")

	old := time.Now().Add(-25 * time.Hour)
	require.NoError(t, os.Chtimes(checker.File, old, old))
	checker.Newer(t.Context())
	require.Equal(t, 2, *asked)
}

func TestNewer_AFailureIsSilentAndNotRepeated(t *testing.T) {
	checker, asked := releases(t, "")
	require.Empty(t, checker.Newer(t.Context()))
	require.Empty(t, checker.Newer(t.Context()))
	require.Equal(t, 1, *asked, "a person without a network does not wait at every command")
}

func TestNewer_NeverForADevelopmentBuildOrWhenTurnedOff(t *testing.T) {
	checker, asked := releases(t, "v1.3.0")
	checker.Version = "dev"
	require.Empty(t, checker.Newer(t.Context()))

	checker.Version = "1.2.0"
	for _, name := range []string{"TRUSTATTIC_NO_UPDATE_CHECK", "CI"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("CI", "")
			t.Setenv(name, "1")
			require.Empty(t, checker.Newer(t.Context()))
		})
	}
	require.Zero(t, *asked)
}

func TestHow(t *testing.T) {
	require.Equal(t, "brew update && brew upgrade trustattic-cli", how("/opt/homebrew/Cellar/trustattic-cli/1.2.0/bin/trustattic", "darwin"))
	require.Contains(t, how("/usr/local/bin/trustattic", "linux"), "install.sh | bash")
	require.Contains(t, how(`C:\Users\a\trustattic.exe`, "windows"), "install.ps1 | iex")
}

func TestMain(m *testing.M) {
	os.Unsetenv("CI")
	os.Exit(m.Run())
}
