package cli

import (
	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
)

func (a *App) newOpenCmd() *cobra.Command {
	var (
		here      bool
		recreate  bool
		newWindow bool
	)
	cmd := &cobra.Command{
		Use:   "open <workspace>",
		Short: "Prepara el workspace, levanta su contenedor y abre su terminal",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				if here && newWindow {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage",
						"--here se conecta en la terminal actual y no se puede combinar con --new-window")
				}
				if here && a.jsonOutput {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage",
						"la opción --here es interactiva y no se puede combinar con --json")
				}
				return commands.Open(cmd.Context(), commands.OpenOptions{
					Workspace: args[0],
					Here:      here,
					Recreate:  recreate,
					NewWindow: newWindow,
					Progress:  a.progress(),
				})
			})
		},
	}
	cmd.Flags().BoolVar(&here, "here", false, "Conectarse a la sesión del workspace en la terminal actual")
	cmd.Flags().BoolVar(&recreate, "recreate", false, "Eliminar el contenedor existente y crear uno nuevo")
	cmd.Flags().BoolVar(&newWindow, "new-window", false, "Abrir otra ventana aunque el workspace ya tenga una")
	return cmd
}

func (a *App) newAttachCmd() *cobra.Command {
	var lane, agentHandoff string
	cmd := &cobra.Command{
		Use:   "attach <workspace>",
		Short: "Conecta la terminal actual a la sesión de un workspace o lane en marcha",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				if a.jsonOutput {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage",
						"yoby attach es interactivo y no admite --json")
				}
				return commands.Attach(cmd.Context(), commands.AttachOptions{
					Workspace:    args[0],
					Lane:         lane,
					AgentHandoff: agentHandoff,
					Progress:     a.progress(),
				})
			})
		},
	}
	cmd.Flags().StringVar(&lane, "lane", "", "Conectar a la sesión viva de la lane indicada")
	// La pasa `yoby open` a la ventana que lanza; no es para personas.
	cmd.Flags().StringVar(&agentHandoff, "agent-handoff", "", "Marca del open que lanzó la ventana")
	_ = cmd.Flags().MarkHidden("agent-handoff")
	return cmd
}
