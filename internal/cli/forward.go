package cli

import (
	"context"
	"io"
	"regexp"

	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
)

// forwardHandlers son los casos de uso de `yoby forward`; los tests los
// reemplazan.
type forwardHandlers struct {
	forward func(ctx context.Context, opts commands.ForwardOptions, onReady func(commands.ForwardResult), onEvent func(commands.ForwardEvent)) error
	list    func(ctx context.Context, workspace string) (commands.ForwardListResult, error)
}

func defaultForwardHandlers() forwardHandlers {
	return forwardHandlers{forward: commands.Forward, list: commands.ForwardList}
}

// newForwardCmd reenvía puertos del contenedor del workspace al host
// (ADR-0030).
func (a *App) newForwardCmd(h forwardHandlers) *cobra.Command {
	var workspace string
	var list bool
	cmd := &cobra.Command{
		Use:   "forward [<puerto>[:<local>]…]",
		Short: "Reenvía puertos del contenedor del workspace a 127.0.0.1 del host",
		Long: "Reenvía cada puerto TCP del contenedor a 127.0.0.1 del host, en primer plano, hasta Ctrl+C. En un\n" +
			"target remoto va por una conexión SSH propia; en el local, por un proxy de yoby. Nunca escucha en\n" +
			"otra interfaz del host ni publica puertos del contenedor.\n\n" +
			"Sin <local>, usa el mismo puerto si está libre y es 1024 o mayor; si no, el primero libre hacia\n" +
			"arriba (hasta 49151), y lo avisa. Un <local> indicado que está ocupado falla.\n\n" +
			"Una aplicación que escucha solo en localhost dentro del contenedor (como Vite) se alcanza con un\n" +
			"puente socat que yoby arranca en el contenedor y detiene al terminar. Cada pocos segundos vuelve\n" +
			"a mirar el contenedor: si la aplicación arranca después, cambia de dirección o el contenedor se\n" +
			"recrea, ajusta el puente y el destino; si se corta la conexión, reconecta con los mismos puertos.\n\n" +
			"Con --list, muestra los puertos que escuchan en el contenedor y su alcance, sin reenviar nada.\n\n" +
			"El workspace es el de --workspace o, si no se indica, el de la ventana (YOBY_WORKSPACE).",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if list {
				return a.runResult(func() (commands.Result, error) {
					if len(args) > 0 {
						return nil, commands.NewError(commands.CategoryUsage, "cli.usage", "--list no lleva puertos")
					}
					return h.list(cmd.Context(), workspace)
				})
			}
			a.ranCommand = true
			var writeErr error
			onReady := func(res commands.ForwardResult) { writeErr = a.writeResult(res) }
			// Los avisos van siempre en texto por la salida de errores, también
			// con --json.
			onEvent := func(e commands.ForwardEvent) { _, _ = io.WriteString(a.stderr, e.Message+"\n") }
			if err := h.forward(cmd.Context(), commands.ForwardOptions{Workspace: workspace, Ports: args}, onReady, onEvent); err != nil {
				return err
			}
			return writeErr
		},
	}
	// Un número negativo (`forward -1`) llega como un flag corto desconocido:
	// es un puerto inválido, no un error de uso genérico. Un flag con letras
	// sigue siendo cli.usage.
	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		if m := negativePortFlag.FindStringSubmatch(err.Error()); m != nil {
			if _, perr := commands.ParseForwardPorts([]string{m[1]}); perr != nil {
				return perr
			}
		}
		return err
	})
	cmd.Flags().StringVar(&workspace, "workspace", "", "Workspace de origen (por defecto, YOBY_WORKSPACE)")
	cmd.Flags().BoolVar(&list, "list", false, "Mostrar los puertos que escuchan en el contenedor y su alcance")
	return cmd
}

// negativePortFlag reconoce el error de pflag para un argumento como `-1` o
// `-1:3000`.
var negativePortFlag = regexp.MustCompile(`^unknown shorthand flag: '[0-9]' in (-[0-9]+(?::[0-9]+)?)$`)
