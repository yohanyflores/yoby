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
		labels     []string
		icon       string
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
					Labels:     labels,
					SetIcon:    cmd.Flags().Changed("icon"),
					Icon:       icon,
				})
			})
		},
	}
	createCmd.Flags().StringArrayVar(&identities, "identity", nil, "Identidad permitida por el proyecto (repetible)")
	createCmd.Flags().StringArrayVar(&repos, "repo", nil, "URL de repositorio del proyecto (repetible; el primero es el principal)")
	createCmd.Flags().StringArrayVar(&labels, "label", nil, "Label del proyecto en kebab-case, por ejemplo su cliente (repetible); la heredan sus workspaces")
	createCmd.Flags().StringVar(&icon, "icon", "", iconFlagHelp)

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

	var (
		importFrom  string
		importTools []string
		importTasks []string
		importClear bool
		importYes   bool
	)
	importCmd := &cobra.Command{
		Use:   "import-mise <proyecto> (--from <workspace> [--tool <nombre>]... [--task <nombre>]... | --clear) [--yes]",
		Short: "Revisa o aplica la importación de herramientas y tareas del mise.toml del repositorio principal",
		Long: "Revisa las herramientas y tareas del mise.toml del repositorio principal en el checkout de un workspace\n" +
			"local del proyecto, o el retiro de la importación aprobada con --clear. Solo con --yes guarda el\n" +
			"registro projects/<proyecto>/mise-imports.toml en un commit local.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.ProjectImportMise(cmd.Context(), commands.ProjectImportMiseOptions{
					Project: args[0],
					From:    importFrom,
					FromSet: cmd.Flags().Changed("from"),
					Tools:   importTools,
					Tasks:   importTasks,
					Clear:   importClear,
					Yes:     importYes,
				})
			})
		},
	}
	importCmd.Flags().StringVar(&importFrom, "from", "", "Workspace local del proyecto cuyo checkout se revisa")
	importCmd.Flags().StringArrayVar(&importTools, "tool", nil, "Herramienta que se importa (repetible; sin --tool ni --task, todo lo compatible)")
	importCmd.Flags().StringArrayVar(&importTasks, "task", nil, "Tarea que se importa (repetible)")
	importCmd.Flags().BoolVar(&importClear, "clear", false, "Revisar el retiro de la importación aprobada")
	importCmd.Flags().BoolVar(&importYes, "yes", false, "Aplicar lo revisado y registrarlo en un commit local")

	projectCmd.AddCommand(createCmd, a.newProjectListCmd(), a.newProjectEditCmd(), lockCmd, importCmd)
	return projectCmd
}

const iconFlagHelp = "Ícono del proyecto, como <estilo>:<semilla>: un estilo de DiceBear y hasta 64 caracteres en kebab-case (por defecto, shapes:<id>)"

func (a *App) newProjectListCmd() *cobra.Command {
	var opts commands.ProjectListOptions
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Lista los proyectos del catálogo, también los que no tienen workspaces",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.runResult(func() (commands.Result, error) { return commands.ProjectList(opts) })
		},
	}
	cmd.Flags().StringArrayVar(&opts.Labels, "label", nil, "Mostrar solo los proyectos con esta label (repetible: cualquiera de ellas)")
	return cmd
}

func (a *App) newProjectEditCmd() *cobra.Command {
	var opts commands.ProjectEditOptions
	cmd := &cobra.Command{
		Use:   "edit <id>",
		Short: "Cambia las labels o el ícono de un proyecto",
		Long: "Cambia las labels o el ícono de un proyecto sin tocar el resto de su project.toml, y lo registra en\n" +
			"un commit local. --label reemplaza todas las que tenía.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				opts.ID, opts.SetIcon = args[0], cmd.Flags().Changed("icon")
				return commands.ProjectEdit(cmd.Context(), opts)
			})
		},
	}
	cmd.Flags().StringArrayVar(&opts.Labels, "label", nil, "Label del proyecto en kebab-case (repetible); reemplaza todas las que tenía")
	cmd.Flags().BoolVar(&opts.NoLabels, "no-labels", false, "Quitar todas las labels")
	cmd.Flags().StringVar(&opts.Icon, "icon", "", iconFlagHelp)
	return cmd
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
