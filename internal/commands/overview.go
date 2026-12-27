package commands

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

// NewOverviewCommand builds `trustattic overview`: whether the project is protected, and what it holds.
func NewOverviewCommand() *cobra.Command {
	var project string
	overview := &cobra.Command{
		Use:   "overview",
		Short: "Sum up whether the project is protected: connections, schedules, recent failures and notifications",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			rows, err := action.Overview(cmd.Context(), api, slug, time.Now())
			if err != nil {
				return fmt.Errorf("overview: %w", err)
			}
			body, err := json.Marshal(map[string]any{"data": rows, "meta": map[string]int{"total": len(rows)}})
			if err != nil {
				return fmt.Errorf("encode overview: %w", err)
			}
			return show(cmd, body)
		},
	}
	overview.Flags().StringVar(&project, "project", "", projectUsage)
	return overview
}
