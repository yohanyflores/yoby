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

// newReceiveCmd trae al host un archivo del contenedor del workspace.
func (a *App) newReceiveCmd() *cobra.Command {
	var opts commands.ReceiveOptions
	cmd := &cobra.Command{
		Use:   "receive <ruta> [<destino>]",
		Short: "Trae al host un archivo del contenedor del workspace, sin sobrescribir",
		Long: "Copia un archivo regular del contenedor, leído como su usuario, al host. Una ruta relativa parte de\n" +
			"/workspace. Sin destino va a la carpeta actual; en una carpeta, dentro.\n\n" +
			"Con --clipboard, además lo deja en el portapapeles del host: una imagen, con sus bytes y su tipo,\n" +
			"lista para pegar en otra aplicación; otro archivo, como referencia al archivo guardado.\n\n" +
			"El workspace es el de --workspace o, si no se indica, el de la ventana (YOBY_WORKSPACE).",
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				opts.Path, opts.Destination = args[0], ""
				if len(args) == 2 {
					opts.Destination = args[1]
				}
				return commands.Receive(cmd.Context(), opts)
			})
		},
	}
	cmd.Flags().StringVar(&opts.Workspace, "workspace", "", "Workspace de origen (por defecto, YOBY_WORKSPACE)")
	cmd.Flags().BoolVar(&opts.Clipboard, "clipboard", false, "Dejar también el archivo en el portapapeles del host")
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
