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

	wsCmd.AddCommand(createCmd, a.newWorkspaceSettingsCmd())
	return wsCmd
}

// newWorkspaceSettingsCmd muestra y cambia la configuración de rutas de un
// workspace en local.toml (ADR-0031).
func (a *App) newWorkspaceSettingsCmd() *cobra.Command {
	var opts commands.WorkspaceSettingsOptions
	cmd := &cobra.Command{
		Use:   "settings <ws>",
		Short: "Muestra o cambia dónde abre view y la carpeta de descargas de un workspace",
		Long: "Muestra el lugar donde abre `yoby view` y la carpeta de descargas de `yoby receive --downloads`\n" +
			"del workspace, cada uno con su origen: default, local (la tabla [interaction] de local.toml) o\n" +
			"workspace (la tabla [interaction.workspaces.<ws>]).\n\n" +
			"--open-in (floating, right, down o tab) y --downloads (una carpeta absoluta o que empieza con ~/)\n" +
			"los cambian solo para ese workspace en local.toml; con el valor inherit vuelven a heredar el\n" +
			"general. No se conecta al target.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				if args[0] == "" {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage", "el workspace no puede ser vacío")
				}
				for _, f := range []string{"open-in", "downloads"} {
					if v, _ := cmd.Flags().GetString(f); cmd.Flags().Changed(f) && v == "" {
						return nil, commands.NewError(commands.CategoryUsage, "cli.usage", "--"+f+" necesita un valor (o inherit)")
					}
				}
				opts.Workspace = args[0]
				return commands.WorkspaceSettings(cmd.Context(), opts)
			})
		},
	}
	cmd.Flags().StringVar(&opts.OpenIn, "open-in", "", "Lugar de view: floating, right, down, tab o inherit")
	cmd.Flags().StringVar(&opts.Downloads, "downloads", "", "Carpeta de descargas (absoluta o ~/…) o inherit")
	return cmd
}
