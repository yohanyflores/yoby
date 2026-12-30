package cli

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"time"

	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
)

// forwardHandlers son los casos de uso de `yoby forward`; los tests los
// reemplazan.
type forwardHandlers struct {
	forward func(ctx context.Context, opts commands.ForwardOptions, onReady func(commands.ForwardResult), onEvent func(commands.ForwardEvent)) error
	list    func(ctx context.Context, workspace string) (commands.ForwardListResult, error)
	window  func(ctx context.Context, opts commands.ForwardOptions) (commands.ForwardWindowResult, error)
	// keep es --keep: el reenvío que se vuelve a levantar solo.
	keep func(ctx context.Context, opts commands.ForwardOptions, onReady func(commands.ForwardResult), onEvent func(commands.ForwardEvent), onRetry func(error, time.Duration)) error
	// stop y open son --stop y --open, sobre un reenvío vivo (ADR-0044).
	stop func(ctx context.Context, opts commands.ForwardTargetOptions) (commands.ForwardStopResult, error)
	open func(ctx context.Context, opts commands.ForwardTargetOptions) (commands.ForwardOpenResult, error)
}

func defaultForwardHandlers() forwardHandlers {
	return forwardHandlers{forward: commands.Forward, list: commands.ForwardList, window: commands.ForwardWindow, keep: commands.ForwardKeep,
		stop: commands.ForwardStop, open: commands.ForwardOpen}
}

// newForwardCmd reenvía puertos del contenedor del workspace al host
// (ADR-0030).
func (a *App) newForwardCmd(h forwardHandlers) *cobra.Command {
	var workspace string
	var list, window, keep, stop, open, openBrowser bool
	cmd := &cobra.Command{
		Use:   "forward [[<servicio>:]<puerto>[:<local>]…]",
		Short: "Reenvía puertos del workspace o de uno de sus servicios a 127.0.0.1 del host",
		Long: "Reenvía cada puerto TCP del contenedor a 127.0.0.1 del host, en primer plano, hasta Ctrl+C. En un\n" +
			"target remoto va por una conexión SSH propia; en el local, por un proxy de yoby. Nunca escucha en\n" +
			"otra interfaz del host ni publica puertos del contenedor.\n\n" +
			"Sin <local>, usa el mismo puerto si está libre y es 1024 o mayor; si no, el primero libre hacia\n" +
			"arriba (hasta 49151), y lo avisa. Un <local> indicado que está ocupado falla.\n\n" +
			"Una aplicación que escucha solo en localhost dentro del contenedor (como Vite) se alcanza con un\n" +
			"puente socat que yoby arranca en el contenedor y detiene al terminar. Cada pocos segundos vuelve\n" +
			"a mirar el contenedor: si la aplicación arranca después, cambia de dirección o el contenedor se\n" +
			"recrea, ajusta el puente y el destino; si se corta la conexión, reconecta con los mismos puertos.\n\n" +
			"Sin <local>, si el puerto tiene un puerto local configurado (yoby workspace port, o\n" +
			"projects/<proyecto>/ports.toml), usa ese, como si se indicara.\n\n" +
			"Con <servicio>:<puerto>, reenvía el puerto de un servicio encendido (`yoby service list`), como\n" +
			"postgres:5432:15432, y lo sigue si se recrea. Una llamada lleva puertos de un solo servicio, o solo\n" +
			"del workspace.\n\n" +
			"Con --list, muestra los puertos del workspace sin reenviar nada: los que escuchan en el contenedor,\n" +
			"con su alcance, los configurados y los que se reenvían en este host, con su dirección local.\n\n" +
			"Con --stop <puerto>, termina el reenvío vivo de ese puerto (y su panel); con --open <puerto>, abre\n" +
			"su dirección local en el navegador. El de un servicio es <servicio>:<puerto>.\n\n" +
			"Con --window, abre el reenvío en un panel de la pestaña de reenvíos de la ventana del workspace\n" +
			"(kitty; si ya existe, lo enfoca) o en una ventana aparte (ghostty), y termina. Ahí el reenvío se\n" +
			"vuelve a levantar solo si se cae, con los mismos puertos locales, hasta Ctrl+C o cerrar el panel.\n" +
			"Con kitty, la ventana del workspace tiene que estar abierta.\n\n" +
			"El workspace es el de --workspace o, si no se indica, el de la ventana (YOBY_WORKSPACE).",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if stop || open {
				return a.runResult(func() (commands.Result, error) {
					if stop && open || list || window || keep {
						return nil, commands.NewError(commands.CategoryUsage, "cli.usage", "--stop y --open van solos, con un puerto")
					}
					if len(args) != 1 {
						return nil, commands.NewError(commands.CategoryUsage, "cli.usage", "indica un puerto del contenedor")
					}
					opts := commands.ForwardTargetOptions{Workspace: workspace, Port: args[0]}
					if stop {
						return h.stop(cmd.Context(), opts)
					}
					return h.open(cmd.Context(), opts)
				})
			}
			if window {
				return a.runResult(func() (commands.Result, error) {
					if list || a.jsonOutput {
						return nil, commands.NewError(commands.CategoryUsage, "cli.usage", "--window no se puede usar con --list ni con --json")
					}
					return h.window(cmd.Context(), commands.ForwardOptions{Workspace: workspace, Ports: args, OpenBrowser: openBrowser})
				})
			}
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
			opts := commands.ForwardOptions{Workspace: workspace, Ports: args, OpenBrowser: openBrowser}
			if keep {
				// En la pestaña de --window: cada caída se muestra y se repite.
				onRetry := func(err error, wait time.Duration) {
					a.writeError(a.normalizeError(err), a.jsonOutput)
					_, _ = fmt.Fprintf(a.stderr, "Se vuelve a intentar en %d s; Ctrl+C lo termina.\n", int(wait.Seconds()))
				}
				err := h.keep(cmd.Context(), opts, onReady, onEvent, onRetry)
				if err == nil {
					err = writeErr
				}
				return err
			}
			err := h.forward(cmd.Context(), opts, onReady, onEvent)
			if err == nil {
				err = writeErr
			}
			return err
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
	cmd.Flags().BoolVar(&window, "window", false, "Abrir el reenvío en un panel de la ventana del workspace y terminar")
	cmd.Flags().BoolVar(&keep, "keep", false, "Volver a levantar el reenvío si se cae")
	_ = cmd.Flags().MarkHidden("keep")
	cmd.Flags().BoolVar(&stop, "stop", false, "Terminar el reenvío vivo de un puerto")
	cmd.Flags().BoolVar(&open, "open", false, "Abrir en el navegador el reenvío vivo de un puerto")
	cmd.Flags().BoolVar(&openBrowser, "open-browser", false, "Abrir el navegador cuando el reenvío queda listo")
	_ = cmd.Flags().MarkHidden("open-browser")
	return cmd
}

// negativePortFlag reconoce el error de pflag para un argumento como `-1` o
// `-1:3000`.
var negativePortFlag = regexp.MustCompile(`^unknown shorthand flag: '[0-9]' in (-[0-9]+(?::[0-9]+)?)$`)
