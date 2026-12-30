package cli

import (
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/yohanyflores/yoby/internal/commands"
)

const (
	// ExitOK indica ejecución exitosa.
	ExitOK = 0
	// ExitError indica un error general.
	ExitError = 1
	// ExitUsage indica uso inválido del CLI (comando, opción o argumentos).
	ExitUsage = 2
	// ExitCatalogInvalid indica errores de validación en el catálogo.
	ExitCatalogInvalid = 3
)

// App encapsula el comando raíz y los flujos de salida del CLI.
type App struct {
	root       *cobra.Command
	stdout     io.Writer
	stderr     io.Writer
	version    string
	jsonOutput bool
	ranCommand bool
	// errorShown dice que el comando ya mostró su error (forward
	// --hold-on-error): no se escribe otra vez.
	errorShown        bool
	confirmExperience bool
	// manager es la pantalla interactiva que abre `yoby` sin argumentos en
	// una terminal (ADR-0038); la arma cmd/yoby. Sin ella, `yoby` muestra la
	// ayuda.
	manager func(ctx context.Context) error
	// control es el control de un workspace (`yoby control <ws>`, ADR-0045);
	// lo arma cmd/yoby, como el manager.
	control func(ctx context.Context, ws string) error
	// interactive dice si la entrada y la salida son una terminal.
	interactive func() bool
}

// NewApp construye una instancia del CLI lista para ejecutar argumentos.
func NewApp(stdout, stderr io.Writer, version string) *App {
	app := &App{
		stdout:      stdout,
		stderr:      stderr,
		version:     version,
		interactive: commands.InteractiveTerminal,
	}

	root := &cobra.Command{
		Use:   "yoby",
		Short: "Gestor terminal-first de workspaces",
		Long: "Gestor terminal-first de workspaces.\n\n" +
			"Sin argumentos, en una terminal, abre el manager: los workspaces encendidos y los últimos,\n" +
			"para abrirlos y apagarlos sin recordar comandos.",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if app.manager != nil && !app.jsonOutput && app.interactive() {
				app.ranCommand = true
				return app.manager(cmd.Context())
			}
			return cmd.Help()
		},
	}
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.PersistentFlags().BoolVar(&app.jsonOutput, "json", false, "Emitir la salida en formato JSON")

	app.root = root
	app.root.AddCommand(
		app.newVersionCmd(),
		app.newInitCmd(),
		app.newCatalogCmd(),
		app.newTargetCmd(),
		app.newIdentityCmd(),
		app.newProjectCmd(),
		app.newProfileCmd(),
		app.newWorkspaceCmd(),
		app.newOpenCmd(),
		app.newAttachCmd(),
		app.newSendCmd(),
		app.newReceiveCmd(),
		app.newViewCmd(),
		app.newForwardCmd(defaultForwardHandlers()),
		app.newInboxCmd(),
		app.newLaneCmd(defaultLaneHandlers()),
		app.newWorktreeCmd(),
		app.newTaskCmd(),
		app.newServiceCmd(),
		app.newTunnelCmd(),
		app.newControlCmd(),
		app.newAgentCmd(),
		app.newExperienceCmd(commands.ExperienceUpgrade, commands.ExperienceRollback),
		app.newGitRelayCmd(),
		app.newTargetServeCmd(),
		app.newTargetAttachCmd(),
		app.newTargetTransferCmd(commands.TargetSendHiddenSubcommand, commands.TargetSend),
		app.newTargetTransferCmd(commands.TargetReceiveHiddenSubcommand, commands.TargetReceive),
		app.newTargetTransferCmd(commands.TargetRelayHiddenSubcommand, commands.TargetRelay),
		app.newTargetTransferCmd(commands.TargetLogsHiddenSubcommand, commands.TargetLogs),
	)
	return app
}

func (a *App) newGitRelayCmd() *cobra.Command {
	return &cobra.Command{
		Use:    commands.GitRelayHiddenSubcommand,
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a.ranCommand = true
			return commands.ServeGitRelay(cmd.Context(), cmd.InOrStdin(), a.stdout)
		},
	}
}

// newTargetServeCmd es el servidor que la copia de yoby de un target remoto
// atiende por SSH (ADR-0023). Oculto: no es para personas.
func (a *App) newTargetServeCmd() *cobra.Command {
	return &cobra.Command{
		Use:    commands.TargetServeHiddenSubcommand,
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a.ranCommand = true
			return commands.ServeTarget(cmd.Context(), cmd.InOrStdin(), a.stdout)
		},
	}
}

// newTargetAttachCmd aplica en el target el AttachStep de un `attach`
// remoto. Oculto: no es para personas.
func (a *App) newTargetAttachCmd() *cobra.Command {
	return &cobra.Command{
		Use:    commands.TargetAttachHiddenSubcommand + " <paso>",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a.ranCommand = true
			return commands.TargetAttach(cmd.Context(), args[0])
		},
	}
}

// newTargetTransferCmd atiende en el target un envío o una recepción de
// archivos con el pedido y los bytes por la entrada y la salida estándar
// (ADR-0028). Oculto: no es para personas.
func (a *App) newTargetTransferCmd(use string, serve func(ctx context.Context, in io.Reader, out io.Writer) error) *cobra.Command {
	return &cobra.Command{
		Use:    use,
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a.ranCommand = true
			return serve(cmd.Context(), cmd.InOrStdin(), a.stdout)
		},
	}
}

// Run ejecuta el CLI con los argumentos indicados y devuelve el código de salida.
func Run(args []string, stdout, stderr io.Writer, version string) int {
	return RunContext(context.Background(), args, stdout, stderr, version)
}

// RunContext ejecuta el CLI con ctx (por ejemplo, cancelable por SIGINT/SIGTERM)
// y devuelve el código de salida.
func RunContext(ctx context.Context, args []string, stdout, stderr io.Writer, version string) int {
	return NewApp(stdout, stderr, version).ExecuteContext(ctx, args)
}

// RunWithManager es RunContext con el manager que abre `yoby` sin argumentos
// en una terminal.
func RunWithManager(ctx context.Context, args []string, stdout, stderr io.Writer, version string, manager func(context.Context) error) int {
	app := NewApp(stdout, stderr, version)
	app.manager = manager
	return app.ExecuteContext(ctx, args)
}

// RunWithDrivers es RunWithManager con el control de un workspace.
func RunWithDrivers(ctx context.Context, args []string, stdout, stderr io.Writer, version string, manager func(context.Context) error, control func(context.Context, string) error) int {
	app := NewApp(stdout, stderr, version)
	app.manager, app.control = manager, control
	return app.ExecuteContext(ctx, args)
}

// Execute corre el comando raíz con args y devuelve el código de salida (0, 1, 2 o 3).
func (a *App) Execute(args []string) int {
	return a.ExecuteContext(context.Background(), args)
}

// ExecuteContext corre el comando raíz con ctx y args, devolviendo el código de salida (0, 1, 2 o 3).
func (a *App) ExecuteContext(ctx context.Context, args []string) int {
	a.ranCommand = false
	a.errorShown = false
	a.jsonOutput = false
	a.confirmExperience = false
	resetFlags(a.root)
	a.root.SetArgs(args)

	err := a.root.ExecuteContext(ctx)
	if err == nil {
		return ExitOK
	}

	useJSON := a.jsonOutput || hasJSONFlag(args)
	cmdErr := a.normalizeError(err)
	if !a.errorShown {
		a.writeError(cmdErr, useJSON)
	}
	return exitCodeFor(cmdErr)
}

// resetFlags devuelve todos los flags del árbol de comandos a su valor por
// defecto: cobra solo asigna los que aparecen en los argumentos, así que sin
// esto una ejecución heredaría, por ejemplo, el --yes de la anterior en la
// misma App.
func resetFlags(cmd *cobra.Command) {
	reset := func(f *pflag.Flag) {
		if sv, ok := f.Value.(pflag.SliceValue); ok {
			_ = sv.Replace([]string{})
		} else {
			_ = f.Value.Set(f.DefValue)
		}
		f.Changed = false
	}
	cmd.Flags().VisitAll(reset)
	cmd.PersistentFlags().VisitAll(reset)
	for _, sub := range cmd.Commands() {
		resetFlags(sub)
	}
}

// progress es donde los comandos escriben sus avisos de progreso: la salida de
// error estándar, salvo con --json, que los calla.
func (a *App) progress() io.Writer {
	if a.jsonOutput {
		return nil
	}
	return a.stderr
}

// runResult ejecuta un caso de uso de internal/commands y escribe su resultado.
func (a *App) runResult(fn func() (commands.Result, error)) error {
	a.ranCommand = true
	res, err := fn()
	if err != nil {
		return err
	}
	return a.writeResult(res)
}

func (a *App) writeResult(res commands.Result) error {
	if res == nil {
		return nil
	}
	if a.jsonOutput {
		enc := json.NewEncoder(a.stdout)
		enc.SetEscapeHTML(false)
		return enc.Encode(res)
	}
	text := res.Text()
	if text == "" {
		return nil
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	_, err := io.WriteString(a.stdout, text)
	return err
}

func (a *App) writeError(err *commands.Error, useJSON bool) {
	if useJSON {
		enc := json.NewEncoder(a.stdout)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(commands.ErrorEnvelope{Error: err})
		return
	}
	msg := err.Message
	if !strings.HasSuffix(msg, "\n") {
		msg += "\n"
	}
	_, _ = io.WriteString(a.stderr, msg)
}

func (a *App) normalizeError(err error) *commands.Error {
	if cmdErr, ok := commands.AsError(err); ok {
		return cmdErr
	}
	if !a.ranCommand {
		return commands.WrapError(commands.CategoryUsage, "cli.usage", err.Error(), err)
	}
	return commands.WrapError(commands.CategoryGeneral, "internal.error", err.Error(), err)
}

func exitCodeFor(err error) int {
	switch commands.CategoryOf(err) {
	case "":
		return ExitOK
	case commands.CategoryUsage:
		return ExitUsage
	case commands.CategoryCatalogInvalid:
		return ExitCatalogInvalid
	default:
		return ExitError
	}
}

// hasJSONFlag detecta --json en los argumentos previos a "--" incluso cuando
// cobra falla antes de parsear las banderas (por ejemplo, comando inexistente).
func hasJSONFlag(args []string) bool {
	found := false
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--json" || arg == "--json=true" {
			found = true
		} else if arg == "--json=false" {
			found = false
		}
	}
	return found
}
