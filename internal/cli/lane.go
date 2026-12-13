package cli

import (
	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
)

func (a *App) newLaneCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "lane",
		Short: "Gestiona lanes (worktrees paralelos y sesiones) dentro de un workspace",
	}
	cmd.AddCommand(
		a.newLaneOpenCmd(),
		a.newLaneListCmd(),
		a.newLaneDiffCmd(),
		a.newLaneApplyCmd(),
		a.newLaneCloseCmd(),
	)
	return cmd
}

func (a *App) newLaneOpenCmd() *cobra.Command {
	var (
		from   string
		resume bool
		here   bool
	)
	cmd := &cobra.Command{
		Use:   "open <workspace> <nombre>",
		Short: "Crea o retoma una lane y abre su sesión de terminal",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				if here && a.jsonOutput {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage",
						"la opción --here es interactiva y no se puede combinar con --json")
				}
				if resume && (from != "" || cmd.Flags().Changed("from")) {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage",
						"las opciones --resume y --from no se pueden combinar")
				}
				return commands.LaneOpen(cmd.Context(), commands.LaneOpenOptions{
					Workspace: args[0],
					Lane:      args[1],
					From:      from,
					Resume:    resume,
					Here:      here,
					Progress:  a.progress(),
				})
			})
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "Revisión inicial del repositorio principal al crear una lane nueva")
	cmd.Flags().BoolVar(&resume, "resume", false, "Retomar una lane cerrada desde sus ramas conservadas")
	cmd.Flags().BoolVar(&here, "here", false, "Conectarse a la sesión de la lane en la terminal actual")
	return cmd
}

func (a *App) newLaneListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list <workspace>",
		Short: "Lista las lanes registradas en Git para el workspace",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.LaneList(cmd.Context(), commands.LaneListOptions{
					Workspace: args[0],
				})
			})
		},
	}
}

func (a *App) newLaneDiffCmd() *cobra.Command {
	var base []string
	cmd := &cobra.Command{
		Use:   "diff <workspace> <nombre>",
		Short: "Consulta los cambios y el estado de integración de una lane",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.LaneDiff(cmd.Context(), commands.LaneDiffOptions{
					Workspace: args[0],
					Lane:      args[1],
					Base:      base,
				})
			})
		},
	}
	cmd.Flags().StringArrayVar(&base, "base", nil, "Base de origen explícita para un repositorio (<repo>=<revisión>, repetible)")
	return cmd
}

func (a *App) newLaneApplyCmd() *cobra.Command {
	var (
		message string
		strict  bool
		base    []string
	)
	cmd := &cobra.Command{
		Use:   "apply <workspace> <nombre>",
		Short: "Integra los cambios pendientes de una lane en los checkouts de repositories/",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.LaneApply(cmd.Context(), commands.LaneApplyOptions{
					Workspace: args[0],
					Lane:      args[1],
					Message:   message,
					Strict:    strict,
					Base:      base,
				})
			})
		},
	}
	cmd.Flags().StringVarP(&message, "message", "m", "", "Mensaje personalizado para el commit de integración")
	cmd.Flags().BoolVar(&strict, "strict", false, "Fallar si algún repositorio pendiente no contiene el commit actual del destino")
	cmd.Flags().StringArrayVar(&base, "base", nil, "Base de origen explícita para un repositorio (<repo>=<revisión>, repetible)")
	return cmd
}

func (a *App) newLaneCloseCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "close <workspace> <nombre>",
		Short: "Detiene la sesión de una lane y retira sus worktrees conservando las ramas",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.LaneClose(cmd.Context(), commands.LaneCloseOptions{
					Workspace: args[0],
					Lane:      args[1],
				})
			})
		},
	}
}
