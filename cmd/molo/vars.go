package main

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/holtdroid/holtdroid/secrets"
	"github.com/spf13/cobra"

	"github.com/holtdroid/molo/internal/config"
	"github.com/holtdroid/molo/internal/server"
	"github.com/holtdroid/molo/internal/vars"
)

func varsCmd(c *common) *cobra.Command {
	cmd := &cobra.Command{Use: "vars", Short: "Variables and secrets"}
	var oldKey string
	rekey := &cobra.Command{
		Use:   "rekey",
		Short: "Re-encrypt variables and secrets after a sessionKey change; --old-key takes an env:/file: reference to the previous key",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(c.configPath)
			if err != nil {
				return err
			}
			if cfg.Database.Type != config.DatabaseSQLite {
				return errors.New("vars rekey needs database.type sqlite")
			}
			if !secrets.IsRef(oldKey) {
				return errors.New("--old-key takes a reference, env:NAME or file:/path, so the key stays out of shell history")
			}
			ctx := cmd.Context()
			key, err := server.SessionKey(ctx, cfg, slog.Default())
			if err != nil {
				return err
			}
			old, err := config.Resolve(ctx, cfg.Registry(), oldKey)
			if err != nil {
				return fmt.Errorf("--old-key: %w", err)
			}
			d, err := server.OpenDB(ctx, cfg)
			if err != nil {
				return err
			}
			defer d.Close()
			n, err := vars.Rekey(ctx, d, []byte(old), key)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "re-encrypted %d variables\n", n)
			return err
		},
	}
	rekey.Flags().StringVar(&oldKey, "old-key", "", "the previous sessionKey as env:NAME or file:/path")
	cmd.AddCommand(rekey)
	return cmd
}
