package cli

import (
	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
)

// newSendCmd envía archivos, o el portapapeles del host, a inbox/ del
// workspace (ADR-0028).
func (a *App) newSendCmd() *cobra.Command {
	var opts commands.SendOptions
	cmd := &cobra.Command{
		Use:   "send [<archivo>…]",
		Short: "Envía archivos, o lo copiado en el host, a /workspace/inbox/ del workspace",
		Long: "Copia cada archivo a /workspace/inbox/ del workspace, sin sobrescribir, y escribe sus rutas en el\n" +
			"panel con foco de la sesión de zellij. Sin archivos, envía lo que hay en el portapapeles del host:\n" +
			"los archivos copiados en el gestor de archivos, después de confirmarlos, o la imagen.\n\n" +
			"El workspace es el de --workspace o, si no se indica, el de la ventana (YOBY_WORKSPACE).",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				opts.Files = args
				return commands.Send(cmd.Context(), opts)
			})
		},
	}
	cmd.Flags().StringVar(&opts.Workspace, "workspace", "", "Workspace de destino (por defecto, YOBY_WORKSPACE)")
	cmd.Flags().BoolVar(&opts.Notify, "notify", false, "Mostrar el resultado y los errores como notificación del escritorio")
	cmd.Flags().BoolVar(&opts.ActiveWindow, "active-window", false, "Tomar el workspace de la ventana activa de Hyprland (para un atajo del escritorio)")
	return cmd
}

// clipboardWarning es la advertencia de --from-clipboard (ADR-0031).
const clipboardWarning = "Con --from-clipboard, la ruta sale del portapapeles del host: antes de conectarse se exige que\n" +
	"tenga forma de ruta (una línea, sin caracteres de control, con una / o una extensión). Un texto\n" +
	"así viaja a su target como ruta, aunque sea otra cosa que copiaste, como una contraseña con /."

// pointedArgs valida los argumentos de una ruta señalada: con
// --from-clipboard, ninguno; si no, la ruta y hasta extra más.
func pointedArgs(fromClipboard bool, args []string, extra int) error {
	if fromClipboard {
		if len(args) > 0 {
			return commands.NewError(commands.CategoryUsage, "cli.usage", "con --from-clipboard la ruta sale del portapapeles: no se indica un argumento")
		}
		return nil
	}
	if len(args) == 0 || len(args) > 1+extra {
		return commands.NewError(commands.CategoryUsage, "cli.usage", "indica una ruta")
	}
	if args[0] == "" {
		return commands.NewError(commands.CategoryUsage, "cli.usage", "la ruta no puede ser vacía")
	}
	return nil
}

// newReceiveCmd trae al host un archivo del contenedor del workspace.
func (a *App) newReceiveCmd() *cobra.Command {
	var opts commands.ReceiveOptions
	cmd := &cobra.Command{
		Use:   "receive [<ruta> [<destino>]]",
		Short: "Trae al host un archivo del contenedor del workspace, sin sobrescribir",
		Long: "Copia un archivo regular del contenedor, leído como su usuario, al host. Una ruta relativa parte de\n" +
			"/workspace. Sin destino va a la carpeta actual; en una carpeta, dentro.\n\n" +
			"Con --clipboard, además lo deja en el portapapeles del host: una imagen, con sus bytes y su tipo,\n" +
			"lista para pegar en otra aplicación; otro archivo, como referencia al archivo guardado.\n\n" +
			"Con --from-pane, la ruta es una ruta señalada: una relativa se busca primero en la carpeta del\n" +
			"panel con foco de la sesión y después en los repositorios del workspace, y puede llevar :línea.\n\n" +
			"Con --downloads, guarda en la carpeta de descargas del workspace (por defecto,\n" +
			"<descargas>/yoby/<ws>), con -1, -2… si el nombre está ocupado. Con --open, abre lo descargado en\n" +
			"el host: imágenes, PDF, audio y video con su visor; el texto, con la aplicación de text/plain;\n" +
			"cualquier otro tipo no se abre, y una notificación ofrece abrirlo como texto o mostrar la carpeta.\n\n" +
			clipboardWarning + "\n\n" +
			"El workspace es el de --workspace o, si no se indica, el de la ventana (YOBY_WORKSPACE).",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				if err := pointedArgs(opts.FromClipboard, args, 1); err != nil {
					return nil, err
				}
				if opts.Downloads && len(args) == 2 {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage", "<destino> no se puede usar con --downloads")
				}
				opts.Path, opts.Destination = "", ""
				if len(args) > 0 {
					opts.Path = args[0]
				}
				if len(args) == 2 {
					opts.Destination = args[1]
				}
				return commands.Receive(cmd.Context(), opts)
			})
		},
	}
	cmd.Flags().StringVar(&opts.Workspace, "workspace", "", "Workspace de origen (por defecto, YOBY_WORKSPACE)")
	cmd.Flags().BoolVar(&opts.Clipboard, "clipboard", false, "Dejar también el archivo en el portapapeles del host")
	cmd.Flags().BoolVar(&opts.FromPane, "from-pane", false, "Resolver la ruta en la carpeta del panel con foco y en los repositorios")
	cmd.Flags().BoolVar(&opts.FromClipboard, "from-clipboard", false, "Tomar la ruta del portapapeles del host (ver la advertencia arriba)")
	cmd.Flags().BoolVar(&opts.Downloads, "downloads", false, "Guardar en la carpeta de descargas del workspace, con un nombre libre")
	cmd.Flags().BoolVar(&opts.Open, "open", false, "Abrir en el host lo recibido, según su tipo")
	cmd.Flags().BoolVar(&opts.Notify, "notify", false, "Mostrar el resultado y los errores como notificación del escritorio")
	cmd.MarkFlagsMutuallyExclusive("from-pane", "from-clipboard")
	return cmd
}

// newViewCmd abre una ruta del workspace con el editor, en su sesión de
// zellij (ADR-0031).
func (a *App) newViewCmd() *cobra.Command {
	var opts commands.ViewOptions
	cmd := &cobra.Command{
		Use:   "view [<ruta>[:<línea>[:<columna>]]]",
		Short: "Abre una ruta del workspace con el editor, en un panel nuevo de su sesión",
		Long: "Abre un archivo regular del contenedor con el editor del workspace ($VISUAL o $EDITOR del entorno\n" +
			"de mise, o nvim) en un panel nuevo de la sesión de zellij, en la línea indicada si la hay.\n" +
			"Necesita exactamente un cliente conectado: la ventana del workspace.\n\n" +
			"Una ruta relativa se busca primero en la carpeta del panel con foco y después en los repositorios\n" +
			"del workspace. --in elige el lugar: floating, right, down o tab; sin --in, el configurado con\n" +
			"`yoby workspace settings` (por defecto, floating).\n\n" +
			clipboardWarning + "\n\n" +
			"El workspace es el de --workspace o, si no se indica, el de la ventana (YOBY_WORKSPACE).",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				if err := pointedArgs(opts.FromClipboard, args, 0); err != nil {
					return nil, err
				}
				opts.Path = ""
				if len(args) > 0 {
					opts.Path = args[0]
				}
				return commands.View(cmd.Context(), opts)
			})
		},
	}
	cmd.Flags().StringVar(&opts.Workspace, "workspace", "", "Workspace (por defecto, YOBY_WORKSPACE)")
	cmd.Flags().StringVar(&opts.In, "in", "", "Lugar: floating, right, down o tab (por defecto, el configurado)")
	cmd.Flags().BoolVar(&opts.FromClipboard, "from-clipboard", false, "Tomar la ruta del portapapeles del host (ver la advertencia arriba)")
	cmd.Flags().BoolVar(&opts.Notify, "notify", false, "Mostrar el resultado y los errores como notificación del escritorio")
	return cmd
}

// newInboxCmd agrupa `yoby inbox list` e `yoby inbox clean` (ADR-0029).
func (a *App) newInboxCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "inbox",
		Short: "Lista o limpia /workspace/inbox/ de un workspace",
	}
	cmd.AddCommand(a.newInboxListCmd(), a.newInboxCleanCmd())
	return cmd
}

func (a *App) newInboxListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list [<ws>]",
		Short: "Lista los archivos de /workspace/inbox/, del más nuevo al más viejo",
		Long: "Lista los archivos regulares de primer nivel de /workspace/inbox/ con su tamaño y su fecha, sin\n" +
			"seguir enlaces. No necesita el contenedor.\n\n" +
			"El workspace es el del argumento o, si no se indica, el de la ventana (YOBY_WORKSPACE).",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				ws, err := inboxWorkspaceArg(args)
				if err != nil {
					return nil, err
				}
				return commands.InboxList(cmd.Context(), commands.InboxOptions{Workspace: ws})
			})
		},
	}
}

func (a *App) newInboxCleanCmd() *cobra.Command {
	var opts commands.InboxOptions
	cmd := &cobra.Command{
		Use:   "clean [<ws>]",
		Short: "Borra de /workspace/inbox/ los archivos de más de 7 días, o todos",
		Long: "Borra los archivos regulares de primer nivel de /workspace/inbox/ modificados hace más de 7 días\n" +
			"(--older-than cambia el plazo y --all borra todos), sin seguir enlaces ni borrar carpetas.\n" +
			"Pregunta en la terminal antes de borrar; sin terminal, o con --json, solo informa qué borraría,\n" +
			"salvo con --yes. No necesita el contenedor.\n\n" +
			"El workspace es el del argumento o, si no se indica, el de la ventana (YOBY_WORKSPACE).",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				ws, err := inboxWorkspaceArg(args)
				if err != nil {
					return nil, err
				}
				// Un --older-than vacío no es la ausencia del flag.
				if cmd.Flags().Changed("older-than") && opts.OlderThan == "" {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage", "--older-than necesita un plazo: <n>d, <n>h o <n>m")
				}
				opts.Workspace, opts.JSON = ws, a.jsonOutput
				return commands.InboxClean(cmd.Context(), opts)
			})
		},
	}
	cmd.Flags().StringVar(&opts.OlderThan, "older-than", "", "Plazo: <n>d, <n>h o <n>m (por defecto, 7d)")
	cmd.Flags().BoolVar(&opts.All, "all", false, "Borrar todos los archivos")
	cmd.Flags().BoolVar(&opts.Yes, "yes", false, "Borrar sin preguntar")
	cmd.MarkFlagsMutuallyExclusive("older-than", "all")
	return cmd
}

// inboxWorkspaceArg es el workspace del argumento: sin argumento, "" (el de
// YOBY_WORKSPACE); un argumento vacío ("$ws" sin valor) es un error de uso,
// no la ausencia de argumento.
func inboxWorkspaceArg(args []string) (string, error) {
	if len(args) == 0 {
		return "", nil
	}
	if args[0] == "" {
		return "", commands.NewError(commands.CategoryUsage, "cli.usage", "el workspace no puede ser vacío")
	}
	return args[0], nil
}
