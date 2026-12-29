package tui

import (
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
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

func (m *Model) openLink(link string) tea.Cmd {
	m.message = "opening the link in your browser"
	return func() tea.Msg { return linkMsg{openURL(link)} }
}

func (m *Model) copyLink(link string) tea.Cmd {
	m.message = "the link is copied to the clipboard"
	return tea.SetClipboard(link)
}

// bare starts a line that is drawn without the frame, so that a selection of it holds nothing else. Text of the API cannot hold it: clean removes it.
const bare = "\x1f"

// linkLines is the whole link over as many bare lines as it needs, to select and copy where a click opens nothing, such as over SSH.
func linkLines(link string, width int) []string {
	parts := strings.Split(ansi.Hardwrap(clean(link), max(1, width), true), "\n")
	for i, part := range parts {
		parts[i] = bare + hyperlink(part, link)
	}
	return parts
}

// hyperlink is a label a terminal with links opens on a click.
func hyperlink(label, link string) string {
	return lipgloss.NewStyle().Foreground(linkColour).Underline(true).Hyperlink(clean(link)).Render(clean(label))
}
