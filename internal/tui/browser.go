package tui

import (
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"runtime"

	"charm.land/lipgloss/v2"
)

// linkMsg is the end of opening a link in the browser.
type linkMsg struct{ err error }

// openInBrowser opens a web link with the opener of the system.
func openInBrowser(link string) error {
	if u, err := url.Parse(link); err != nil || u.Scheme != "https" {
		return errors.New("not an https link")
	}
	name, args := "xdg-open", []string{link}
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", link}
	}
	if err := exec.Command(name, args...).Run(); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// hyperlink is a label a terminal with links opens on a click.
func hyperlink(label, link string) string {
	return lipgloss.NewStyle().Foreground(linkColour).Underline(true).Hyperlink(clean(link)).Render(clean(label))
}
