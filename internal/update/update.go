// Package update tells whether a newer release of the CLI is out.
package update

import (
	"cmp"
	"context"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const (
	latestURL = "https://github.com/trustattic/trustattic-cli/releases/latest"
	scripts   = "https://raw.githubusercontent.com/trustattic/trustattic-cli/master/"
	// every is how long an answer is kept, a failure too, and patience how long GitHub may take.
	every    = 24 * time.Hour
	patience = 1500 * time.Millisecond
)

// Checker asks for the latest release at most once a day.
type Checker struct {
	// Version is the version that runs, URL the page that redirects to the latest release, and File where its answer is kept.
	Version, URL, File string
}

// New is the checker of the running version.
func New(version string) *Checker {
	file := ""
	if dir, err := os.UserCacheDir(); err == nil {
		file = filepath.Join(dir, "trustattic", "latest-version")
	}
	return &Checker{Version: version, URL: latestURL, File: file}
}

// Newer is the latest version when it is newer than the running one, else empty. Any failure is silent.
func (c *Checker) Newer(ctx context.Context) string {
	if !semver.IsValid("v"+c.Version) || c.File == "" || os.Getenv("TRUSTATTIC_NO_UPDATE_CHECK") != "" || os.Getenv("CI") != "" {
		return ""
	}
	latest := c.latest(ctx)
	if !semver.IsValid(latest) || semver.Compare(latest, "v"+c.Version) <= 0 {
		return ""
	}
	return strings.TrimPrefix(latest, "v")
}

func (c *Checker) latest(ctx context.Context) string {
	kept, err := os.ReadFile(c.File)
	if info, statErr := os.Stat(c.File); err == nil && statErr == nil && time.Since(info.ModTime()) < every {
		return string(kept)
	}
	latest := cmp.Or(c.ask(ctx), string(kept))
	if os.MkdirAll(filepath.Dir(c.File), 0o700) == nil {
		_ = os.WriteFile(c.File, []byte(latest), 0o600)
	}
	return latest
}

// ask reads the tag from the redirect, which needs no API quota; empty when there is none.
func (c *Checker) ask(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, c.URL, nil)
	if err != nil {
		return ""
	}
	stay := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := stay.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	to, err := resp.Location()
	if err != nil {
		return ""
	}
	if tag := path.Base(to.Path); semver.IsValid(tag) {
		return tag
	}
	return ""
}

// Notice says that the version is out and how to get it.
func Notice(version string) string {
	program, err := os.Executable()
	if err == nil {
		if real, err := filepath.EvalSymlinks(program); err == nil {
			program = real
		}
	}
	return "trustattic " + version + " is available. Update with: " + how(program, runtime.GOOS)
}

// how is the command that updates a program installed at that path.
func how(program, system string) string {
	switch {
	case strings.Contains(program, "/Cellar/"):
		return "brew update && brew upgrade trustattic-cli"
	case system == "windows":
		return "irm " + scripts + "install.ps1 | iex"
	}
	return "curl -fsSL " + scripts + "install.sh | bash"
}
