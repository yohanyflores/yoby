package cli

import (
	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
)

func (a *App) newWorkspaceCmd() *cobra.Command {
	wsCmd := &cobra.Command{
		Use:   "workspace",
		Short: "Gestiona workspaces de yoby",
	}

	var (
		project  string
		target   string
		identity string
		branch   string
	)
	createCmd := &cobra.Command{
		Use:   "create <id>",
		Short: "Crea un workspace en su target y clona sus repositorios",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.WorkspaceCreate(cmd.Context(), commands.WorkspaceCreateOptions{
					ID:       args[0],
					Project:  project,
					Target:   target,
					Identity: identity,
					Branch:   branch,
				})
			})
		},
	}
	createCmd.Flags().StringVar(&project, "project", "", "Identificador del proyecto (obligatorio)")
	createCmd.Flags().StringVar(&target, "target", "", "Target destino (por defecto, this_target de local.toml)")
	createCmd.Flags().StringVar(&identity, "identity", "", "Identidad a usar (por defecto, la única permitida por el proyecto)")
	createCmd.Flags().StringVar(&branch, "branch", "", "Rama inicial del repositorio principal")
	_ = createCmd.MarkFlagRequired("project")

	wsCmd.AddCommand(createCmd)
	return wsCmd
}
