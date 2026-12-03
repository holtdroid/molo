package main

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/holtdroid/molo/internal/scripthost"
)

func scriptHostCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "script-host",
		Short:  "Run one studio script from stdin (started by the server, not by hand)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return scripthost.Serve(cmd.Context(), os.Stdin, os.Stdout)
		},
	}
}
