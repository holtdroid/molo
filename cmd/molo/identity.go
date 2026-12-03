package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/holtdroid/molo/internal/config"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/secrets"
	"github.com/holtdroid/molo/internal/server"
	"github.com/holtdroid/molo/moloid"
)

func identityCmd(c *common) *cobra.Command {
	cmd := &cobra.Command{Use: "identity", Short: "Molo ID: the key behind achievements"}
	cmd.AddCommand(&cobra.Command{
		Use:   "new",
		Short: "Print a fresh recovery phrase and its ID; nothing is stored",
		RunE: func(cmd *cobra.Command, _ []string) error {
			id, err := moloid.Generate(nil)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n\nMOLO_IDENTITY=%s\n", id.ID(), id.Mnemonic())
			return err
		},
	}, &cobra.Command{
		Use:   "show",
		Short: "Print the server's public Molo ID",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(c.configPath)
			if err != nil {
				return err
			}
			id, err := publicID(cmd.Context(), cfg)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), id)
			return err
		},
	})
	return cmd
}

func publicID(ctx context.Context, cfg config.Config) (string, error) {
	switch {
	case cfg.IntegrationsOff():
		return "", errors.New("integrations are off: the server has no Molo ID")
	case cfg.Identity != "":
		phrase, err := secrets.Resolve(cfg.Identity)
		if err != nil {
			return "", err
		}
		id, err := moloid.FromMnemonic(phrase)
		if err != nil {
			return "", fmt.Errorf("MOLO_IDENTITY: %w", err)
		}
		return id.ID(), nil
	case cfg.Database.Type != config.DatabaseSQLite:
		return "", errors.New("no Molo ID: it needs database.type sqlite or MOLO_IDENTITY")
	}
	d, err := server.OpenDB(ctx, cfg)
	if err != nil {
		return "", err
	}
	defer d.Close()
	row, err := d.GetIdentity(ctx)
	if db.IsNotFound(err) {
		return "", errors.New("no Molo ID yet: the server creates one on its first start")
	}
	if err != nil {
		return "", err
	}
	return row.PublicID, nil
}
