package main

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/holtdroid/molo/internal/config"
	"github.com/holtdroid/molo/internal/server"
)

func ownerCmd(c *common) *cobra.Command {
	cmd := &cobra.Command{Use: "owner", Short: "The server's owner account"}
	cmd.AddCommand(&cobra.Command{
		Use:   "recover",
		Short: "Print a one-hour link that sets a new password or passkey and signs out every session",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withOwner(cmd, c, "owner recover", func(app *server.App) (string, error) {
				return app.Owner.RecoveryLink(cmd.Context())
			})
		},
	}, &cobra.Command{
		Use:   "setup-link",
		Short: "Print a new 24-hour first-run link while there is no owner; earlier setup links stop working",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withOwner(cmd, c, "owner setup-link", func(app *server.App) (string, error) {
				link, ok, err := app.Owner.SetupLink(cmd.Context())
				if err == nil && !ok {
					err = errors.New("the owner already exists: molo owner recover prints a sign-in link")
				}
				return link, err
			})
		},
	})
	return cmd
}

func withOwner(cmd *cobra.Command, c *common, name string, link func(*server.App) (string, error)) error {
	cfg, err := config.Load(c.configPath)
	if err != nil {
		return err
	}
	if cfg.Database.Type != config.DatabaseSQLite {
		return errors.New(name + " needs database.type sqlite; with memory, restart the server for a new setup link")
	}
	app, err := server.OpenApp(cmd.Context(), cfg, server.AppOptions{Version: version})
	if err != nil {
		return err
	}
	defer app.Close()
	l, err := link(app)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), l)
	return err
}
