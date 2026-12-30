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

	targetCmd.AddCommand(addCmd, a.newTargetListCmd(), a.newTargetEditCmd(), a.newTargetDeleteCmd(), a.newTargetCheckCmd())
	return targetCmd
}

func (a *App) newTargetListCmd() *cobra.Command {
	var opts commands.TargetListOptions
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Lista los targets del catálogo con sus workspaces, sin conectarse a ninguno",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.runResult(func() (commands.Result, error) { return commands.TargetList(opts) })
		},
	}
	cmd.Flags().StringArrayVar(&opts.Labels, "label", nil, "Mostrar solo los targets con workspaces de proyectos con esta label (repetible: cualquiera de ellas)")
	return cmd
}

func (a *App) newTargetEditCmd() *cobra.Command {
	var opts commands.TargetEditOptions
	cmd := &cobra.Command{
		Use:   "edit <id>",
		Short: "Cambia el alias SSH o la raíz de un target, o lo declara como esta máquina",
		Long: "Cambia el alias SSH o la raíz de un target sin tocar el resto de su archivo, y lo registra en un\n" +
			"commit local. La raíz solo cambia si el target no tiene workspaces, y la anterior queda como estaba.\n" +
			"--this-machine escribe this_target en local.toml, sin commit.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				opts.ID = args[0]
				opts.SetSSH, opts.SetRoot = cmd.Flags().Changed("ssh"), cmd.Flags().Changed("root")
				return commands.TargetEdit(cmd.Context(), opts)
			})
		},
	}
	cmd.Flags().StringVar(&opts.SSH, "ssh", "", "Alias de ~/.ssh/config para llegar a esta máquina")
	cmd.Flags().BoolVar(&opts.NoSSH, "no-ssh", false, "Quitar el alias SSH")
	cmd.Flags().StringVar(&opts.Root, "root", "", "Raíz de yoby en esta máquina (absoluta o ~/); solo sin workspaces")
	cmd.Flags().BoolVar(&opts.ThisMachine, "this-machine", false, "Declarar este target como la máquina actual en local.toml")
	return cmd
}

func (a *App) newTargetCheckCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "check <id>",
		Short: "Prueba la conexión con un target y lo que yoby necesita de él: Docker, compose y git",
		Long: "Comprueba, en orden, la conexión (en un target remoto, SSH con su alias, la copia de yoby y la raíz;\n" +
			"en esta máquina, la raíz), Docker con un motor soportado, su plugin de compose y git, y dice el\n" +
			"resultado de cada una. No modifica nada, salvo la copia de yoby en un target remoto.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.TargetCheck(cmd.Context(), commands.TargetCheckOptions{ID: args[0]})
			})
		},
	}
}

func (a *App) newTargetDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "delete <id>",
		Short: "Borra del catálogo un target sin workspaces, sin conectarse a él",
		Long: "Quita targets/<id>.toml con un commit local y, si es esta máquina, this_target de local.toml.\n" +
			"No se conecta al target: su raíz de yoby y la copia del binario quedan allí, y el resultado las nombra.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.TargetDelete(cmd.Context(), commands.TargetDeleteOptions{ID: args[0]})
			})
		},
	}
}

func (a *App) newIdentityCmd() *cobra.Command {
	identityCmd := &cobra.Command{
		Use:   "identity",
		Short: "Gestiona perfiles de identidad del catálogo",
	}

	var keys []string
	var gitName, gitEmail string
	addCmd := &cobra.Command{
		Use:   "add <id>",
		Short: "Registra una identidad en el catálogo",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				opts := commands.IdentityAddOptions{ID: args[0], Keys: keys}
				if cmd.Flags().Changed("git-name") {
					opts.GitName = &gitName
				}
				if cmd.Flags().Changed("git-email") {
					opts.GitEmail = &gitEmail
				}
				return commands.IdentityAdd(cmd.Context(), opts)
			})
		},
	}
	addCmd.Flags().StringArrayVar(&keys, "key", nil, "Ruta a una llave privada SSH en esta máquina (repetible)")
	addCmd.Flags().StringVar(&gitName, "git-name", "", "Nombre de los commits hechos con esta identidad (va con --git-email)")
	addCmd.Flags().StringVar(&gitEmail, "git-email", "", "Correo de los commits hechos con esta identidad (va con --git-name)")

	identityCmd.AddCommand(addCmd, a.newIdentityListCmd(), a.newIdentityEditCmd(), a.newIdentityDeleteCmd())
	return identityCmd
}

func (a *App) newIdentityEditCmd() *cobra.Command {
	var opts commands.IdentityEditOptions
	var gitName, gitEmail string
	cmd := &cobra.Command{
		Use:   "edit <id>",
		Short: "Cambia la identidad de git de una identidad o sus llaves en esta máquina",
		Long: "Cambia la tabla [git] de identities/<id>.toml, con un commit local, o las llaves de esta máquina\n" +
			"en local.toml, sin commit. La identidad de git se aplica desde el próximo `yoby open`; las llaves,\n" +
			"desde que el agente del perfil vuelve a arrancar.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				opts.ID = args[0]
				if cmd.Flags().Changed("git-name") {
					opts.GitName = &gitName
				}
				if cmd.Flags().Changed("git-email") {
					opts.GitEmail = &gitEmail
				}
				return commands.IdentityEdit(cmd.Context(), opts)
			})
		},
	}
	cmd.Flags().StringVar(&gitName, "git-name", "", "Nombre de los commits hechos con esta identidad (va con --git-email)")
	cmd.Flags().StringVar(&gitEmail, "git-email", "", "Correo de los commits hechos con esta identidad (va con --git-name)")
	cmd.Flags().BoolVar(&opts.NoGit, "no-git", false, "Quitar la identidad de git")
	cmd.Flags().StringArrayVar(&opts.Keys, "key", nil, "Ruta a una llave privada SSH en esta máquina; reemplaza las de antes (repetible)")
	cmd.Flags().BoolVar(&opts.NoKeys, "no-keys", false, "Quitar las llaves de esta máquina")
	return cmd
}

func (a *App) newIdentityDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "delete <id>",
		Short: "Borra del catálogo una identidad que nada usa, sin conectarse a ningún target",
		Long: "Quita identities/<id>.toml con un commit local y sus llaves de local.toml. Los archivos de las llaves\n" +
			"y sus carpetas en cada target quedan donde están, y el resultado los nombra.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.IdentityDelete(cmd.Context(), commands.IdentityDeleteOptions{ID: args[0]})
			})
		},
	}
}

func (a *App) newIdentityListCmd() *cobra.Command {
	var labels []string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Muestra las identidades del catálogo, sus llaves en esta máquina y dónde se usan",
		Long: "Muestra cada identidad con su identidad de git, las llaves que local.toml declara en esta máquina\n" +
			"(y si existen), los proyectos que la permiten y los workspaces que la usan. No se conecta a ningún target.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.IdentityList(commands.IdentityListOptions{Labels: labels})
			})
		},
	}
	cmd.Flags().StringArrayVar(&labels, "label", nil, "Mostrar solo las identidades que permite un proyecto con esta label (repetible: cualquiera de ellas)")
	return cmd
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

	editMiseCmd := &cobra.Command{
		Use:   "edit-mise <proyecto>",
		Short: "Edita projects/<proyecto>/mise.toml con tu editor, lo valida y lo guarda con un commit",
		Long:  editMiseLong("projects/<proyecto>/mise.toml", "yoby project lock <proyecto>"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				if a.jsonOutput {
					return nil, editMiseNoJSON()
				}
				return commands.ProjectEditMise(cmd.Context(), args[0])
			})
		},
	}
	editPortsCmd := &cobra.Command{
		Use:   "edit-ports <proyecto>",
		Short: "Edita projects/<proyecto>/ports.toml con tu editor, lo valida y lo guarda con un commit",
		Long: "Abre una copia de projects/<proyecto>/ports.toml (la receta de los puertos del proyecto) con\n" +
			"$VISUAL, o $EDITOR, o nvim, en esta terminal. Si no existe, empieza con un ejemplo comentado. Al\n" +
			"cerrar el editor, si cambió y el catálogo sigue válido, la guarda con un commit; si no es válida,\n" +
			"ofrece volver al editor con lo escrito o descartarla. Cada workspace puede cambiar un puerto con\n" +
			"`yoby workspace port`.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				if a.jsonOutput {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage", "edit-ports necesita la terminal: no se puede usar con --json")
				}
				return commands.ProjectEditPorts(cmd.Context(), args[0])
			})
		},
	}
	projectCmd.AddCommand(createCmd, a.newProjectListCmd(), a.newProjectEditCmd(), a.newProjectDeleteCmd(), lockCmd, importCmd, editMiseCmd, editPortsCmd, a.newEditServicesCmd(), a.newEditTunnelsCmd(), a.newProjectServiceCmd(), a.newProjectTunnelCmd())
	return projectCmd
}

const iconFlagHelp = "Ícono del proyecto, como <estilo>:<semilla>: un estilo de DiceBear y una semilla en kebab-case (por defecto, shapes:<id>)"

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
		Short: "Cambia las labels, el ícono, las identidades o los repositorios de un proyecto",
		Long: "Cambia las labels, el ícono, las identidades permitidas o los repositorios de un proyecto sin tocar el\n" +
			"resto de su project.toml, y lo registra en un commit local. --label, --identity y --repo reemplazan\n" +
			"todos los que tenía. No toca los workspaces: un repositorio nuevo se clona al abrir cada uno.",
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
	cmd.Flags().StringArrayVar(&opts.Identities, "identity", nil, "Identidad permitida por el proyecto (repetible); reemplaza todas las que tenía")
	cmd.Flags().StringArrayVar(&opts.Repos, "repo", nil, "URL de repositorio del proyecto (repetible; el primero es el principal); reemplaza todos los que tenía")
	cmd.Flags().BoolVar(&opts.NoRepos, "no-repos", false, "Quitar todos los repositorios")
	return cmd
}

func (a *App) newProjectDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "delete <id>",
		Short: "Borra del catálogo un proyecto sin workspaces, sin conectarse a ningún target",
		Long: "Quita projects/<id>/ entero (project.toml, sus capas de mise, su lockfile y lo aprobado de la\n" +
			"importación) con un commit local. Solo si el proyecto no tiene workspaces.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.ProjectDelete(cmd.Context(), commands.ProjectDeleteOptions{ID: args[0]})
			})
		},
	}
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
	showCmd := &cobra.Command{
		Use:   "show",
		Short: "Muestra las herramientas, los dotfiles y las carpetas persistentes del perfil",
		Long: "Muestra, sin conectarse a ningún target ni ejecutar Docker, las herramientas de\n" +
			"profile/config.toml y si figuran en profile/mise.lock (por nombre, como `yoby open`), los\n" +
			"archivos que el perfil edita o reemplaza, y las carpetas persistentes de profile/yoby.toml.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.ProfileShow()
			})
		},
	}
	editMiseCmd := &cobra.Command{
		Use:   "edit-mise",
		Short: "Edita profile/config.toml con tu editor, lo valida y lo guarda con un commit",
		Long:  editMiseLong("profile/config.toml", "yoby profile lock"),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				if a.jsonOutput {
					return nil, editMiseNoJSON()
				}
				return commands.ProfileEditMise(cmd.Context())
			})
		},
	}
	profileCmd.AddCommand(lockCmd, showCmd, editMiseCmd)
	return profileCmd
}

func editMiseLong(file, lock string) string {
	return "Abre una copia de " + file + " con $VISUAL, o $EDITOR, o nvim, en esta terminal. Al cerrar\n" +
		"el editor, si cambió y el catálogo sigue válido, la guarda con un commit; si no es válida,\n" +
		"ofrece volver al editor con lo escrito o descartarla. Si cambiaron las herramientas, fíjalas\n" +
		"después con `" + lock + "`. Un editor gráfico tiene que esperar a que se cierre el archivo\n" +
		"(por ejemplo, EDITOR=\"code --wait\")."
}

func editMiseNoJSON() error {
	return commands.NewError(commands.CategoryUsage, "cli.usage", "edit-mise necesita la terminal: no se puede usar con --json")
}
