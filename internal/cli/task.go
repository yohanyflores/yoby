package cli

import (
	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
)

// newTaskCmd agrupa las tareas de mise del workspace (ADR-0047).
func (a *App) newTaskCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "task",
		Short: "Lista y corre las tareas de mise de un workspace, cada una en un tab de su sesión",
	}
	cmd.AddCommand(a.newTaskListCmd(), a.newTaskRunCmd())
	return cmd
}

func (a *App) newTaskListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list <ws>",
		Short: "Lista las tareas de mise del workspace con su último resultado",
		Long: "Lista las tareas de mise que ve el workspace (las del perfil, el proyecto y el workspace, incluidas\n" +
			"las importadas), con su descripción y su último resultado en el contenedor actual: código de salida,\n" +
			"inicio y duración, si está corriendo o si quedó interrumpida. Las tareas de los repositorios no se\n" +
			"listan. Necesita el contenedor en marcha.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.TaskList(cmd.Context(), commands.TaskListOptions{Workspace: args[0]})
			})
		},
	}
}

func (a *App) newTaskRunCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "run <ws> <tarea>",
		Short: "Corre una tarea en el tab `tarea <tarea>` de la sesión del workspace",
		Long: "Abre en la sesión de zellij del workspace un tab `tarea <tarea>` que corre `mise run <tarea>` en el\n" +
			"repositorio principal, y termina sin esperar a la tarea. Si la tarea ya corre, enfoca su tab; si\n" +
			"terminó y su tab sigue abierto, lo reemplaza. Al terminar, el tab queda con la salida: ⏎ la repite\n" +
			"y Ctrl+C lo cierra. Necesita la ventana del workspace abierta.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.TaskRun(cmd.Context(), commands.TaskRunOptions{Workspace: args[0], Task: args[1]})
			})
		},
	}
}
