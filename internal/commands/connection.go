package commands

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// NewConnectionCommand builds `trustattic connection`: list, get, create, update, keyless, check and delete.
func NewConnectionCommand() *cobra.Command {
	var project string
	var providerKinds, statuses []string
	var yes bool
	var providerKind, name string
	connection := group("connection", "Connections to cloud accounts")
	connection.PersistentFlags().StringVar(&project, "project", "", projectUsage)

	list := &cobra.Command{
		Use:   "list",
		Short: "List the connections of the project",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showAll(cmd, action.ConnectionFetch(api, slug, client.ConnectionGetParams{
				ProviderKind: strs[string](providerKinds),
				Status:       strs[client.ConnectionStatus](statuses),
			}))
		},
	}
	list.Flags().StringSliceVar(&providerKinds, "provider-kind", nil, "only connections of this provider, such as aws (repeatable)")
	list.Flags().StringSliceVar(&statuses, "status", nil, "only connections with this status (repeatable)")
	connection.AddCommand(list)

	connection.AddCommand(&cobra.Command{
		Use:   "get <id>",
		Short: "Show a connection",
		Args:  cli.Args(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showOne(cmd, action.ConnectionFetch(api, slug, client.ConnectionGetParams{}), args[0])
		},
	})

	create := &cobra.Command{
		Use:     "create",
		Short:   "Connect a cloud account; secrets are read from files or standard input, never from flags",
		Args:    cli.Args(cobra.NoArgs),
		PreRunE: refuseInReadOnly,
	}
	createFlags := credentialFlags(create)
	create.Flags().StringVar(&providerKind, "provider-kind", "", "provider of the account: aws, gcp or azure")
	create.Flags().StringVar(&name, "name", "", "name of the connection")
	create.Flags().BoolVar(&yes, "yes", false, "create without asking")
	create.RunE = func(cmd *cobra.Command, args []string) error {
		if providerKind == "" || name == "" {
			return fmt.Errorf("%w: --provider-kind and --name are required", cli.ErrUsage)
		}
		data, err := accessData(cmd, createFlags, providerKind)
		if err != nil {
			return err
		}
		api, slug, err := scoped(project)
		if err != nil {
			return err
		}
		if err := confirm(cmd, action.Get("connection.create"), yes, fmt.Sprintf("Create connection %q?", name), name); err != nil {
			return err
		}
		saved, err := action.CreateConnection(cmd.Context(), api, slug, client.ConnectionPostJSONRequestBody{Name: &name, ProviderKind: &providerKind, AccessData: &data})
		if err != nil {
			return err
		}
		return show(cmd, saved)
	}
	connection.AddCommand(create)

	update := &cobra.Command{
		Use:     "update <id>",
		Short:   "Rename a connection or give it new credentials; secrets are read from files or standard input, never from flags",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
	}
	updateFlags := credentialFlags(update)
	update.Flags().StringVar(&name, "name", "", "new name of the connection")
	update.Flags().BoolVar(&yes, "yes", false, "update without asking")
	update.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := uuid.Parse(args[0])
		if err != nil {
			return fmt.Errorf("%w: connection id: %w", cli.ErrUsage, err)
		}
		given := slices.DeleteFunc(slices.Clone(action.Credentials), func(c action.Credential) bool { return *updateFlags[c.Key] == "" })
		if !cmd.Flags().Changed("name") && len(given) == 0 {
			return fmt.Errorf("%w: nothing to change: give --name or credentials", cli.ErrUsage)
		}
		api, slug, err := scoped(project)
		if err != nil {
			return err
		}
		current, err := findConnection(cmd, api, slug, args[0])
		if err != nil {
			return err
		}

		var body client.ConnectionPutJSONRequestBody
		if cmd.Flags().Changed("name") {
			body.Name = &name
		}
		if len(given) > 0 {
			for _, c := range given {
				if c.Kind != current.ProviderKind {
					return fmt.Errorf("%w: the credentials of a %s connection do not fit %q, a %s connection", cli.ErrUsage, c.Kind, current.Name, current.ProviderKind)
				}
			}
			data, err := accessData(cmd, updateFlags, current.ProviderKind)
			if err != nil {
				return err
			}
			body.AccessData = &data
		}
		if err := confirm(cmd, action.Get("connection.update"), yes, fmt.Sprintf("Update connection %q?", current.Name), current.Name); err != nil {
			return err
		}
		saved, err := action.UpdateConnection(cmd.Context(), api, slug, id, body)
		if err != nil {
			return err
		}
		return show(cmd, saved)
	}
	connection.AddCommand(update)

	var keylessKind string
	keyless := &cobra.Command{
		Use:   "keyless",
		Short: "Show the External ID, broker role and links that set up a keyless AWS connection",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			setup, err := action.KeylessSetup(cmd.Context(), api, slug, keylessKind)
			if err != nil {
				return err
			}
			body, err := json.Marshal(setup)
			if err != nil {
				return fmt.Errorf("encode setup: %w", err)
			}
			return show(cmd, body)
		},
	}
	keyless.Flags().StringVar(&keylessKind, "provider-kind", "aws", "provider of the account")
	connection.AddCommand(keyless)

	connection.AddCommand(&cobra.Command{
		Use:   "check <id>",
		Short: "Check the credentials and permissions of a connection",
		Args:  cli.Args(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: connection id: %w", cli.ErrUsage, err)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			report, err := action.CheckConnection(cmd.Context(), api, slug, id)
			if err != nil {
				return err
			}
			return show(cmd, report)
		},
	})

	del := &cobra.Command{
		Use:     "delete <id>",
		Short:   "Delete a connection and its records from Trustattic",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: connection id: %w", cli.ErrUsage, err)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			connection, err := findConnection(cmd, api, slug, args[0])
			if err != nil {
				return err
			}

			act := action.Get("connection.delete")
			if err := confirm(cmd, act, yes, fmt.Sprintf("Delete connection %q?", connection.Name), connection.Name); err != nil {
				return err
			}
			if err := action.DeleteConnection(cmd.Context(), api, slug, id); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Connection %q deleted.\n", connection.Name)
			return nil
		},
	}
	del.Flags().BoolVar(&yes, "yes", false, "delete without asking")
	connection.AddCommand(del)
	return connection
}

// namedConnection is what a command needs of a connection: its name and provider.
type namedConnection struct {
	Name         string
	ProviderKind string `json:"provider_kind"`
}

// findConnection reads the connection with the id from the project's list.
func findConnection(cmd *cobra.Command, api client.ClientWithResponsesInterface, slug, id string) (namedConnection, error) {
	var found namedConnection
	all, err := action.ListAll(cmd.Context(), action.ConnectionFetch(api, slug, client.ConnectionGetParams{}))
	if err != nil {
		return found, fmt.Errorf("list: %w", err)
	}
	item, err := action.Find(all, id)
	if err != nil {
		return found, err
	}
	if err := json.Unmarshal(item, &found); err != nil {
		return found, fmt.Errorf("parse connection: %w", err)
	}
	return found, nil
}

// NewResourceCommand builds `trustattic resource`: list and get.
func NewResourceCommand() *cobra.Command {
	var project string
	var providerKinds, resourceTypes, regions, providerRegions, tags, statuses []string
	var connectionIDs, hasBackupByScheduleIDs uuidList
	resource := group("resource", "Resources found in the connections")
	resource.PersistentFlags().StringVar(&project, "project", "", projectUsage)

	list := &cobra.Command{
		Use:   "list",
		Short: "List the resources of the project",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showAll(cmd, action.ResourceFetch(api, slug, client.ResourceGetParams{
				ProviderKind:          strs[string](providerKinds),
				ConnectionId:          connectionIDs.filter(),
				ResourceType:          strs[string](resourceTypes),
				Region:                strs[string](regions),
				ProviderRegion:        strs[string](providerRegions),
				Tags:                  strs[string](tags),
				HasBackupByScheduleId: hasBackupByScheduleIDs.filter(),
				Status:                strs[client.ResourceStatus](statuses),
			}))
		},
	}
	list.Flags().StringSliceVar(&providerKinds, "provider-kind", nil, "only resources of this provider (repeatable)")
	list.Flags().Var(&connectionIDs, "connection-id", "only resources of this connection (repeatable)")
	list.Flags().StringSliceVar(&resourceTypes, "resource-type", nil, "only resources of this type (repeatable)")
	list.Flags().StringSliceVar(&regions, "region", nil, "only resources in this normalized region, such as europe-west (repeatable)")
	list.Flags().StringSliceVar(&providerRegions, "provider-region", nil, "only resources in this provider region, such as eu-west-1 (repeatable)")
	list.Flags().StringArrayVar(&tags, "tag", nil, "only resources with this tag, key:value or key; all given tags must match (repeatable)")
	list.Flags().Var(&hasBackupByScheduleIDs, "has-backup-by-schedule-id", "only resources that this schedule has backed up (repeatable)")
	list.Flags().StringSliceVar(&statuses, "status", nil, "only resources with this status (repeatable)")
	resource.AddCommand(list)

	resource.AddCommand(&cobra.Command{
		Use:   "get <id>",
		Short: "Show a resource",
		Args:  cli.Args(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showOne(cmd, action.ResourceFetch(api, slug, client.ResourceGetParams{}), args[0])
		},
	})
	return resource
}
