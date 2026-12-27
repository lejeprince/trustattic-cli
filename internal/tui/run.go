package tui

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// Run opens the app, on the overview of the project when one is set, and returns when the person quits.
func Run(ctx context.Context, api client.ClientWithResponsesInterface, project, version string) error {
	if _, err := tea.NewProgram(NewApp(api, project, version), tea.WithContext(ctx)).Run(); err != nil {
		return fmt.Errorf("run app: %w", err)
	}
	return nil
}
