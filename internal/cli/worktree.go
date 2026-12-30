package cli

import (
	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
)

// newWorktreeCmd agrupa los worktrees de un workspace (ADR-0046).
func (a *App) newWorktreeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "worktree",
		Short: "Gestiona los worktrees de un workspace: una rama de todos sus repositorios, con su propia sesión",
		Long: "Un worktree pone todos los repositorios del workspace en una rama propia, en worktrees/<nombre>/<repo>,\n" +
			"con su propia sesión de zellij. Se abre en un tab de la ventana del workspace.",
	}
	cmd.AddCommand(a.newWorktreeCreateCmd(), a.newWorktreeListCmd(), a.newWorktreeOpenCmd(), a.newWorktreeDeleteCmd())
	return cmd
}

func (a *App) newWorktreeCreateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "create <ws> <nombre>",
		Short: "Crea un worktree: la rama <nombre> en cada repositorio del workspace",
		Long: "Crea worktrees/<nombre>/<repo> en cada repositorio clonado del workspace, cada uno en una rama nueva\n" +
			"<nombre> desde la rama actual de ese repositorio. Falla si la rama ya existe en algún repositorio.\n" +
			"No necesita el contenedor en marcha: Git corre en un contenedor desechable con la imagen del\n" +
			"workspace.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.WorktreeCreate(cmd.Context(), commands.WorktreeCreateOptions{Workspace: args[0], Name: args[1]})
			})
		},
	}
}

func (a *App) newWorktreeListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list <ws>",
		Short: "Lista los worktrees de un workspace",
		Long: "Lista los worktrees del workspace con sus repositorios, su rama, si están completos y, con el\n" +
			"contenedor en marcha, si su sesión está viva. Un worktree incompleto se termina de quitar con\n" +
			"`yoby worktree delete`.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.WorktreeList(cmd.Context(), commands.WorktreeListOptions{Workspace: args[0]})
			})
		},
	}
}

func (a *App) newWorktreeOpenCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "open <ws> <nombre>",
		Short: "Abre un worktree en un tab de la ventana del workspace",
		Long: "Abre el tab del worktree en la ventana del workspace, o lo enfoca si ya está abierto; con ghostty,\n" +
			"en una ventana aparte. Necesita el contenedor en marcha y, con kitty, la ventana del workspace\n" +
			"abierta (`yoby open <ws>`).",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.WorktreeOpen(cmd.Context(), commands.WorktreeOpenOptions{Workspace: args[0], Name: args[1]})
			})
		},
	}
}

// newWorktreeDeleteCmd borra un worktree con las reglas de confirmación de
// `workspace delete`. El nombre del workspace es siempre un argumento.
func (a *App) newWorktreeDeleteCmd() *cobra.Command {
	var opts commands.WorktreeDeleteOptions
	cmd := &cobra.Command{
		Use:   "delete <ws> <nombre>",
		Short: "Borra un worktree: su sesión, sus carpetas y sus ramas",
		Long: "Termina la sesión del worktree y quita worktrees/<nombre>, sus worktrees de Git y las ramas que creó\n" +
			"yoby para él. No se puede deshacer.\n\n" +
			"Antes revisa cada repositorio. Si todo está a salvo pide un sí o no; si se perdería trabajo (cambios\n" +
			"sin commitear, commits que no están en otra rama ni en un remoto, una operación de Git a medias o\n" +
			"algo que no se pudo revisar), pide escribir el nombre del worktree. Lo que ignora Git se borra.\n\n" +
			"Sin terminal o con --json no pregunta: solo informa la revisión, salvo con --yes. Con trabajo en\n" +
			"riesgo hace falta además --discard-work <nombre>, que repite el nombre del worktree.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				opts.Workspace, opts.Name, opts.JSON = args[0], args[1], a.jsonOutput
				opts.Discard = cmd.Flags().Changed("discard-work")
				return commands.WorktreeDelete(cmd.Context(), opts)
			})
		},
	}
	cmd.Flags().BoolVar(&opts.Yes, "yes", false, "Borrar sin preguntar si no hay trabajo en riesgo")
	cmd.Flags().StringVar(&opts.DiscardWork, "discard-work", "", "Con --yes, borrar también el trabajo en riesgo; repite el nombre del worktree")
	return cmd
}
