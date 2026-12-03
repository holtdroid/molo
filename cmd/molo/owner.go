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
			cfg, err := config.Load(c.configPath)
			if err != nil {
				return err
			}
			if cfg.Database.Type != config.DatabaseSQLite {
				return errors.New("owner recover needs database.type sqlite; with memory, restart the server for a new setup link")
			}
			app, err := server.OpenApp(cmd.Context(), cfg, server.AppOptions{Version: version})
			if err != nil {
				return err
			}
			defer app.Close()
			link, err := app.Owner.RecoveryLink(cmd.Context())
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), link)
			return err
		},
	})
	return cmd
}
