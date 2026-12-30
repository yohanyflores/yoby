package cli

import (
	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
)

// newControlCmd es el control del workspace (ADR-0045).
func (a *App) newControlCmd() *cobra.Command {
	var toggle bool
	cmd := &cobra.Command{
		Use:   "control <ws> | control --toggle",
		Short: "Muestra el control de un workspace, o lo alterna en su ventana de kitty",
		Long: "`yoby control <ws>` muestra el control del workspace en la terminal actual, hasta Ctrl+C: el lugar\n" +
			"fijo de un workspace en el host, desde el que se lanzan y se vigilan sus reenvíos, tareas y\n" +
			"worktrees. Necesita kitty, y cada workspace tiene como máximo un control vivo en el host.\n\n" +
			"`yoby control --toggle` es el atajo del control (ctrl+alt+y): en la ventana de kitty de yoby que lo\n" +
			"lanzó, enfoca el control, vuelve al tab anterior si el control ya tenía el foco, o lo abre en un tab\n" +
			"nuevo si no existe. Si el control vive en otra ventana, lo avisa con una notificación.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if toggle {
				return a.runResult(func() (commands.Result, error) {
					if len(args) > 0 {
						return nil, commands.NewError(commands.CategoryUsage, "cli.usage",
							"--toggle actúa sobre la ventana que lo lanzó y no recibe un workspace")
					}
					return commands.ControlToggle(cmd.Context())
				})
			}
			return a.runResult(func() (commands.Result, error) {
				if len(args) != 1 {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage",
						"falta el workspace: yoby control <ws>")
				}
				if a.jsonOutput {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage",
						"yoby control es interactivo y no admite --json")
				}
				if a.control == nil {
					return nil, commands.NewError(commands.CategoryGeneral, "control.unavailable",
						"este binario no trae el control")
				}
				return nil, a.control(cmd.Context(), args[0])
			})
		},
	}
	cmd.Flags().BoolVar(&toggle, "toggle", false, "alterna el control en la ventana de kitty de yoby que lanzó el atajo")
	return cmd
}
