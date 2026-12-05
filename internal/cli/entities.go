package cli

import (
	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
)

func (a *App) newTargetCmd() *cobra.Command {
	targetCmd := &cobra.Command{
		Use:   "target",
		Short: "Gestiona targets (máquinas) del catálogo",
	}

	var (
		sshAlias    string
		root        string
		thisMachine bool
	)
	addCmd := &cobra.Command{
		Use:   "add <id>",
		Short: "Registra un target en el catálogo",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.TargetAdd(cmd.Context(), commands.TargetAddOptions{
					ID:          args[0],
					SSH:         sshAlias,
					Root:        root,
					ThisMachine: thisMachine,
				})
			})
		},
	}
	addCmd.Flags().StringVar(&sshAlias, "ssh", "", "Alias de ~/.ssh/config para llegar a esta máquina")
	addCmd.Flags().StringVar(&root, "root", "", "Raíz de yoby en esta máquina (absoluta o ~/)")
	addCmd.Flags().BoolVar(&thisMachine, "this-machine", false, "Declarar este target como la máquina actual en local.toml")

	targetCmd.AddCommand(addCmd)
	return targetCmd
}

func (a *App) newIdentityCmd() *cobra.Command {
	identityCmd := &cobra.Command{
		Use:   "identity",
		Short: "Gestiona perfiles de identidad del catálogo",
	}

	var keys []string
	addCmd := &cobra.Command{
		Use:   "add <id>",
		Short: "Registra una identidad en el catálogo",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.IdentityAdd(cmd.Context(), commands.IdentityAddOptions{
					ID:   args[0],
					Keys: keys,
				})
			})
		},
	}
	addCmd.Flags().StringArrayVar(&keys, "key", nil, "Ruta a una llave privada SSH en esta máquina (repetible)")

	identityCmd.AddCommand(addCmd)
	return identityCmd
}

func (a *App) newProjectCmd() *cobra.Command {
	projectCmd := &cobra.Command{
		Use:   "project",
		Short: "Gestiona proyectos del catálogo",
	}

	var (
		identities []string
		repos      []string
	)
	createCmd := &cobra.Command{
		Use:   "create <id>",
		Short: "Crea un proyecto nuevo en el catálogo",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.ProjectCreate(cmd.Context(), commands.ProjectCreateOptions{
					ID:         args[0],
					Identities: identities,
					Repos:      repos,
				})
			})
		},
	}
	createCmd.Flags().StringArrayVar(&identities, "identity", nil, "Identidad permitida por el proyecto (repetible)")
	createCmd.Flags().StringArrayVar(&repos, "repo", nil, "URL de repositorio del proyecto (repetible; el primero es el principal)")

	lockCmd := &cobra.Command{
		Use:   "lock <id>",
		Short: "Fija las herramientas del proyecto en projects/<id>/mise.lock",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.ProjectLock(cmd.Context(), commands.ProjectLockOptions{Project: args[0], Progress: a.progress()})
			})
		},
	}

	projectCmd.AddCommand(createCmd, lockCmd)
	return projectCmd
}

func (a *App) newProfileCmd() *cobra.Command {
	profileCmd := &cobra.Command{
		Use:   "profile",
		Short: "Gestiona el perfil del usuario en el catálogo",
	}
	lockCmd := &cobra.Command{
		Use:   "lock",
		Short: "Fija las herramientas del perfil en profile/mise.lock",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.ProfileLock(cmd.Context(), commands.ProfileLockOptions{Progress: a.progress()})
			})
		},
	}
	profileCmd.AddCommand(lockCmd)
	return profileCmd
}
