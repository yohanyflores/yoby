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
		icon     string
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
					SetIcon:  cmd.Flags().Changed("icon"),
					Icon:     icon,
				})
			})
		},
	}
	createCmd.Flags().StringVar(&project, "project", "", "Identificador del proyecto (obligatorio)")
	createCmd.Flags().StringVar(&target, "target", "", "Target destino (por defecto, this_target de local.toml)")
	createCmd.Flags().StringVar(&identity, "identity", "", "Identidad a usar (por defecto, la única permitida por el proyecto)")
	createCmd.Flags().StringVar(&branch, "branch", "", "Rama inicial del repositorio principal")
	createCmd.Flags().StringVar(&icon, "icon", "", workspaceIconFlagHelp)
	_ = createCmd.MarkFlagRequired("project")

	wsCmd.AddCommand(createCmd, a.newWorkspaceListCmd(), a.newWorkspaceStopCmd(), a.newWorkspaceReposCmd(), a.newWorkspaceDeleteCmd(), a.newWorkspaceSettingsCmd(), a.newWorkspaceEditCmd(), a.newWorkspacePortCmd())
	return wsCmd
}

const workspaceIconFlagHelp = "Ícono del workspace, como <estilo>:<semilla>: un estilo de DiceBear y una semilla en kebab-case (por defecto, el estilo del ícono del proyecto y el id del workspace)"

// newWorkspaceEditCmd cambia el ícono de un workspace en su ficha (ADR-0042).
func (a *App) newWorkspaceEditCmd() *cobra.Command {
	var opts commands.WorkspaceEditOptions
	cmd := &cobra.Command{
		Use:   "edit <id>",
		Short: "Cambia el ícono de un workspace",
		Long: "Cambia el ícono de un workspace sin tocar el resto de workspaces/<id>.toml, y lo registra en un\n" +
			"commit local. No se conecta a su target. --no-icon, o un --icon igual al de por defecto, vuelve al\n" +
			"estilo del ícono del proyecto con el id del workspace como semilla.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				opts.ID, opts.SetIcon = args[0], cmd.Flags().Changed("icon")
				return commands.WorkspaceEdit(cmd.Context(), opts)
			})
		},
	}
	cmd.Flags().StringVar(&opts.Icon, "icon", "", workspaceIconFlagHelp)
	cmd.Flags().BoolVar(&opts.NoIcon, "no-icon", false, "Volver al ícono por defecto")
	return cmd
}

// newWorkspacePortCmd cambia lo que un workspace declara de un puerto
// (ADR-0044).
func (a *App) newWorkspacePortCmd() *cobra.Command {
	var label, localPort, onAppear string
	var reset bool
	cmd := &cobra.Command{
		Use:   "port <ws> <puerto>",
		Short: "Define un puerto del workspace, o cambia su nombre, su puerto local o qué hacer al aparecer",
		Long: "Guarda en workspaces/<ws>.toml, en la tabla [ports.<puerto>], lo que se indique, y lo registra en un\n" +
			"commit local. Lo que el workspace declara gana, campo por campo, sobre projects/<proyecto>/ports.toml.\n" +
			"Sin opciones, define el puerto en el workspace aunque nada escuche: la ficha lo pinta de rojo mientras\n" +
			"no se reenvía. Un valor vacío (--label \"\") quita ese campo, y el puerto sigue definido; --reset quita el\n" +
			"puerto del workspace.\n" +
			"--local fija el puerto local de forward; --on-appear es notify, silent, forward, open o ignore.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				opts := commands.WorkspacePortOptions{Workspace: args[0], Port: args[1], Reset: reset}
				if cmd.Flags().Changed("label") {
					opts.Label = &label
				}
				if cmd.Flags().Changed("local") {
					opts.Local = &localPort
				}
				if cmd.Flags().Changed("on-appear") {
					opts.OnAppear = &onAppear
				}
				return commands.WorkspacePort(cmd.Context(), opts)
			})
		},
	}
	cmd.Flags().StringVar(&label, "label", "", "Nombre del puerto, hasta 40 caracteres")
	cmd.Flags().StringVar(&localPort, "local", "", "Puerto local fijo de forward")
	cmd.Flags().StringVar(&onAppear, "on-appear", "", "Qué hacer cuando aparece: notify, silent, forward, open o ignore")
	cmd.Flags().BoolVar(&reset, "reset", false, "Quitar todo lo que el workspace declara del puerto")
	return cmd
}

func (a *App) newWorkspaceListCmd() *cobra.Command {
	var opts commands.WorkspaceListOptions
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Lista los workspaces y el estado de su contenedor",
		Long: "Lista los workspaces del catálogo con su proyecto y sus labels, su target, su perfil de identidad y\n" +
			"el estado de su contenedor. Un target que no responde no lo hace fallar: sus workspaces salen como\n" +
			"desconocidos, con un aviso.\n\n" +
			"Con --label solo se consultan los targets de los workspaces que quedan. Con --target, solo ese\n" +
			"target, y con --no-state, ninguno: el estado sale como sin consultar.\n\n" +
			"La última apertura es la de este host: la anota `yoby open` cuando abre bien.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.runResult(func() (commands.Result, error) { return commands.WorkspaceList(cmd.Context(), opts) })
		},
	}
	cmd.Flags().StringArrayVar(&opts.Labels, "label", nil, "Mostrar solo los workspaces de proyectos con esta label (repetible: cualquiera de ellas)")
	cmd.Flags().StringVar(&opts.Target, "target", "", "Mostrar solo los workspaces de este target, y consultar solo ese")
	cmd.Flags().BoolVar(&opts.NoState, "no-state", false, "No consultar ningún target: el estado sale como sin consultar")
	return cmd
}

func (a *App) newWorkspaceStopCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stop <ws>",
		Short: "Apaga el contenedor de un workspace sin tocar sus datos",
		Long: "Detiene el contenedor del workspace sin eliminarlo: se cierran sus sesiones y los procesos que\n" +
			"tenía, y no cambia ningún dato. `yoby open <ws>` lo vuelve a arrancar.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.WorkspaceStop(cmd.Context(), commands.WorkspaceStopOptions{Workspace: args[0]})
			})
		},
	}
}

// newWorkspaceReposCmd muestra el estado de los repos de un workspace
// (ADR-0046).
func (a *App) newWorkspaceReposCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "repos <ws>",
		Short: "Muestra el estado de los repositorios y los worktrees de un workspace",
		Long: "Muestra cada repositorio de repositories/ y cada worktree de worktrees/ con su rama, sus cambios\n" +
			"sin commitear y sus commits sin subir; por repositorio, las otras ramas con commits sin subir y los\n" +
			"stashes. No modifica nada y no necesita el contenedor en marcha: Git corre en un contenedor\n" +
			"desechable con la imagen del workspace.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.WorkspaceRepos(cmd.Context(), commands.WorkspaceReposOptions{Workspace: args[0]})
			})
		},
	}
}

// newWorkspaceDeleteCmd borra un workspace (ADR-0033). El nombre es siempre un
// argumento: nunca sale de YOBY_WORKSPACE.
func (a *App) newWorkspaceDeleteCmd() *cobra.Command {
	var opts commands.WorkspaceDeleteOptions
	cmd := &cobra.Command{
		Use:   "delete <ws>",
		Short: "Borra un workspace: su contenedor, su carpeta y su registro en el catálogo",
		Long: "Borra el contenedor del workspace, su carpeta con todo su contenido y su registro en el catálogo.\n" +
			"No se puede deshacer. No toca user/ ni los demás workspaces.\n\n" +
			"Antes revisa los repositorios. Si todo está a salvo pide un sí o no; si se perdería trabajo (cambios\n" +
			"sin commitear, commits sin subir, stashes o algo que no se pudo revisar), pide escribir el nombre del\n" +
			"workspace. Lo que ignora Git, como un .env, se borra: la revisión dice cuántas entradas hay.\n\n" +
			"Sin terminal o con --json no pregunta: solo informa la revisión, salvo con --yes. Con trabajo en\n" +
			"riesgo hace falta además --discard-work <ws>, que repite el nombre.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				opts.Workspace, opts.JSON = args[0], a.jsonOutput
				opts.Discard = cmd.Flags().Changed("discard-work")
				return commands.WorkspaceDelete(cmd.Context(), opts)
			})
		},
	}
	cmd.Flags().BoolVar(&opts.Yes, "yes", false, "Borrar sin preguntar si no hay trabajo en riesgo")
	cmd.Flags().StringVar(&opts.DiscardWork, "discard-work", "", "Con --yes, borrar también el trabajo en riesgo; repite el nombre del workspace")
	return cmd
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
