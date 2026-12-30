package tui

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/trustattic/trustattic-cli/internal/client"
	"github.com/trustattic/trustattic-cli/internal/update"
)

// Run opens the app, on the overview of the project when one is set, and returns when the person quits.
func Run(ctx context.Context, api client.ClientWithResponsesInterface, project, version string) error {
	app := NewApp(api, project, version)
	app.findNewer = update.New(version).Newer
	if _, err := tea.NewProgram(app, tea.WithContext(ctx)).Run(); err != nil {
		return fmt.Errorf("run app: %w", err)
	}
	return nil
}
