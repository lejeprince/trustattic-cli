package commands

import (
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// NewScheduleCommand builds `trustattic schedule`: list, get, history, run, pause, resume and delete.
func NewScheduleCommand() *cobra.Command {
	var project string
	var statuses []string
	var yesRun, yesPause, yesDelete bool
	schedule := group("schedule", "Backup schedules")
	schedule.PersistentFlags().StringVar(&project, "project", "", projectUsage)

	list := &cobra.Command{
		Use:   "list",
		Short: "List the schedules of the project",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showAll(cmd, action.ScheduleFetch(api, slug, client.ScheduleGetParams{Status: strs[client.ScheduleStatus](statuses)}))
		},
	}
	list.Flags().StringSliceVar(&statuses, "status", nil, "only schedules with this status (repeatable)")
	schedule.AddCommand(list)

	schedule.AddCommand(&cobra.Command{
		Use:   "get <id>",
		Short: "Show a schedule",
		Args:  cli.Args(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showOne(cmd, action.ScheduleFetch(api, slug, client.ScheduleGetParams{}), args[0])
		},
	})

	schedule.AddCommand(&cobra.Command{
		Use:   "history <id>",
		Short: "List the runs of a schedule",
		Args:  cli.Args(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: schedule id: %w", cli.ErrUsage, err)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			body, status, err := action.HistoryFetch(api, slug, id)(cmd.Context(), nil)
			if err != nil {
				return fmt.Errorf("schedule history: %w", err)
			}
			if err := cli.CheckStatus(status, body); err != nil {
				return fmt.Errorf("schedule history: %w", err)
			}
			return show(cmd, body)
		},
	})

	run := &cobra.Command{
		Use:     "run <id>",
		Short:   "Run a schedule now; it creates backups and costs money",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: schedule id: %w", cli.ErrUsage, err)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			if err := confirm(cmd, action.Get("schedule.run"), yesRun, "Run schedule "+args[0]+"?", ""); err != nil {
				return err
			}
			if err := action.RunSchedule(cmd.Context(), api, slug, id); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Schedule %s is running.\n", args[0])
			return nil
		},
	}
	run.Flags().BoolVar(&yesRun, "yes", false, "run without asking")
	schedule.AddCommand(run)

	pause := &cobra.Command{
		Use:     "pause <id>",
		Short:   "Pause a schedule: it stops running until it is resumed",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: schedule id: %w", cli.ErrUsage, err)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			if err := confirm(cmd, action.Get("schedule.pause"), yesPause, "Pause schedule "+args[0]+"?", ""); err != nil {
				return err
			}
			if err := action.SetScheduleStatus(cmd.Context(), api, slug, id, client.DISABLED); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Schedule %s paused.\n", args[0])
			return nil
		},
	}
	pause.Flags().BoolVar(&yesPause, "yes", false, "pause without asking")
	schedule.AddCommand(pause)

	schedule.AddCommand(&cobra.Command{
		Use:     "resume <id>",
		Short:   "Resume a paused schedule",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: schedule id: %w", cli.ErrUsage, err)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			if err := action.SetScheduleStatus(cmd.Context(), api, slug, id, client.ENABLED); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Schedule %s resumed.\n", args[0])
			return nil
		},
	})

	del := &cobra.Command{
		Use:     "delete <id>",
		Short:   "Delete a schedule that has never run",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: schedule id: %w", cli.ErrUsage, err)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			if err := confirm(cmd, action.Get("schedule.delete"), yesDelete, "Delete schedule "+args[0]+"?", ""); err != nil {
				return err
			}
			err = action.DeleteSchedule(cmd.Context(), api, slug, id)
			if errors.Is(err, action.ErrScheduleHasRun) {
				return fmt.Errorf("%w: pause it instead with `trustattic schedule pause %s`", err, args[0])
			}
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Schedule %s deleted.\n", args[0])
			return nil
		},
	}
	del.Flags().BoolVar(&yesDelete, "yes", false, "delete without asking")
	schedule.AddCommand(del)
	return schedule
}
