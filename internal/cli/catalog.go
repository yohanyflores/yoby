package cli

import (
	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
)

func (a *App) newInitCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "init [url]",
		Short: "Crea un catálogo nuevo o lo clona desde una URL git",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			url := ""
			if len(args) == 1 {
				url = args[0]
			}
			return a.runResult(func() (commands.Result, error) {
				return commands.InitCatalog(cmd.Context(), url)
			})
		},
	}
}

func (a *App) newCatalogCmd() *cobra.Command {
	catalogCmd := &cobra.Command{
		Use:   "catalog",
		Short: "Gestiona y valida el catálogo de yoby",
	}

	validateCmd := &cobra.Command{
		Use:   "validate",
		Short: "Valida el formato y las referencias del catálogo",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.ValidateCatalog()
			})
		},
	}

	catalogCmd.AddCommand(validateCmd)
	return catalogCmd
}
