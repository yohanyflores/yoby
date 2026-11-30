package cli

import (
	"io"

	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
)

func (a *App) newOpenCmd() *cobra.Command {
	var (
		here     bool
		recreate bool
	)
	cmd := &cobra.Command{
		Use:   "open <workspace>",
		Short: "Prepara el workspace, levanta su contenedor y abre su terminal",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				if here && a.jsonOutput {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage",
						"la opción --here es interactiva y no se puede combinar con --json")
				}
				var progress io.Writer
				if !a.jsonOutput {
					progress = a.stderr
				}
				return commands.Open(cmd.Context(), commands.OpenOptions{
					Workspace: args[0],
					Here:      here,
					Recreate:  recreate,
					Progress:  progress,
				})
			})
		},
	}
	cmd.Flags().BoolVar(&here, "here", false, "Conectarse a la sesión del workspace en la terminal actual")
	cmd.Flags().BoolVar(&recreate, "recreate", false, "Eliminar el contenedor existente y crear uno nuevo")
	return cmd
}

func (a *App) newAttachCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "attach <workspace>",
		Short: "Conecta la terminal actual a la sesión de un workspace en marcha",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				if a.jsonOutput {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage",
						"yoby attach es interactivo y no admite --json")
				}
				return commands.Attach(cmd.Context(), commands.AttachOptions{
					Workspace: args[0],
				})
			})
		},
	}
	return cmd
}
