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
	return cmd
}
