package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
)

func (a *App) newEditServicesCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "edit-services <proyecto>",
		Short: "Edita projects/<proyecto>/services.yaml con tu editor, lo valida y lo guarda con un commit",
		Long: "Abre una copia de projects/<proyecto>/services.yaml (los servicios del proyecto: un fragmento de\n" +
			"compose) con $VISUAL, o $EDITOR, o nvim, en esta terminal. Si no existe, empieza con un ejemplo\n" +
			"comentado. Al cerrar el editor, si cambió y yoby lo admite, lo guarda con un commit; si no, ofrece\n" +
			"volver al editor con lo escrito o descartarlo. Se valida con el compose de este host; sin Docker se\n" +
			"guarda con un aviso. Un servicio encendido no cambia hasta `yoby service restart`.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				if a.jsonOutput {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage", "edit-services necesita la terminal: no se puede usar con --json")
				}
				return commands.ProjectEditServices(cmd.Context(), args[0])
			})
		},
	}
}

func (a *App) newEditTunnelsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "edit-tunnels <proyecto>",
		Short: "Edita projects/<proyecto>/tunnels.toml con tu editor, lo valida y lo guarda con un commit",
		Long: "Abre una copia de projects/<proyecto>/tunnels.toml (los túneles del proyecto) con $VISUAL, o\n" +
			"$EDITOR, o nvim, en esta terminal. Si no existe, empieza con un ejemplo comentado. Al cerrar el\n" +
			"editor, si cambió y el catálogo sigue válido, lo guarda con un commit; si no es válido, ofrece\n" +
			"volver al editor con lo escrito o descartarlo.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				if a.jsonOutput {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage", "edit-tunnels necesita la terminal: no se puede usar con --json")
				}
				return commands.ProjectEditTunnels(cmd.Context(), args[0])
			})
		},
	}
}

// newProjectServiceCmd cambia cuándo arranca un servicio sin abrir un editor
// (ADR-0049).
func (a *App) newProjectServiceCmd() *cobra.Command {
	var start string
	cmd := &cobra.Command{
		Use:   "service <proyecto> <servicio> --start auto|manual",
		Short: "Cambia cuándo arranca un servicio del proyecto, sin abrir un editor",
		Long: "Guarda en projects/<proyecto>/services.yaml si el servicio arranca con el workspace (auto) o a pedido\n" +
			"(manual, solo con `yoby service start`), y lo registra en un commit local. Cambia solo eso: lo demás y\n" +
			"los comentarios quedan igual. Vale para todos los workspaces del proyecto, y no enciende ni apaga nada.\n" +
			"Uno a pedido se enciende igual si otro que arranca con el workspace depende de él.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.ProjectService(cmd.Context(), commands.ProjectServiceOptions{Project: args[0], Service: args[1], Start: start})
			})
		},
	}
	cmd.Flags().StringVar(&start, "start", "", "Cuándo arranca: auto, con el workspace; manual, a pedido")
	return cmd
}

// newProjectTunnelCmd guarda un túnel del proyecto sin abrir un editor
// (ADR-0050).
func (a *App) newProjectTunnelCmd() *cobra.Command {
	var port, to, via string
	var production, del bool
	cmd := &cobra.Command{
		Use:   "tunnel <proyecto> <nombre> [flags] [-- comando [argumento...]]",
		Short: "Crea, cambia o borra un túnel del proyecto, sin abrir un editor",
		Long: "Guarda en projects/<proyecto>/tunnels.toml el túnel <nombre>, y lo registra en un commit local. Si ya\n" +
			"existe, cambia solo lo que se indique; los demás túneles y sus comentarios quedan igual. Vale para todos\n" +
			"los workspaces del proyecto.\n\n" +
			"--to es el destino, como postgres:5432, y --via, el bastión por el que se llega; sin bastión, el túnel\n" +
			"es directo. Un --via vacío lo quita. En su lugar, un comando después de `--`, que corre en el\n" +
			"repositorio principal. Varios túneles pueden tener el mismo --port: son alternativas, y abrir uno\n" +
			"cierra el otro.",
		Args: func(cmd *cobra.Command, args []string) error {
			if n := cmd.ArgsLenAtDash(); n >= 0 {
				args = args[:n]
			}
			return cobra.ExactArgs(2)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				opts := commands.ProjectTunnelOptions{Project: args[0], Name: args[1], Delete: del}
				if cmd.ArgsLenAtDash() >= 0 {
					opts.Command = args[2:]
				}
				for flag, set := range map[string]func(){
					"port": func() { opts.Port = &port }, "to": func() { opts.To = &to }, "via": func() { opts.Via = &via },
					"production": func() { opts.Production = &production },
				} {
					if cmd.Flags().Changed(flag) {
						set()
					}
				}
				return commands.ProjectTunnel(cmd.Context(), opts)
			})
		},
	}
	cmd.Flags().StringVar(&port, "port", "", "Puerto en 127.0.0.1 del workspace")
	cmd.Flags().StringVar(&to, "to", "", "Destino, como host:puerto; con --via, visto desde el bastión")
	cmd.Flags().StringVar(&via, "via", "", "Bastión, como [usuario@]host[:puerto]")
	cmd.Flags().BoolVar(&production, "production", false, "Es de producción: pide confirmación y se señala en rojo (--production=false lo quita)")
	cmd.Flags().BoolVar(&del, "delete", false, "Borrar el túnel")
	return cmd
}

// newServiceCmd agrupa los servicios de un workspace (ADR-0049).
func (a *App) newServiceCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "service",
		Short: "Enciende y maneja los servicios de un workspace, como su base de datos",
		Long: "Los servicios son los programas que un proyecto declara en services.yaml (`yoby project\n" +
			"edit-services`), un fragmento de compose. Cada workspace tiene los suyos, con sus propios datos, y\n" +
			"desde el workspace responden en <servicio>:<puerto>. `yoby open` los enciende.",
	}
	cmd.AddCommand(
		a.newServiceListCmd(),
		a.newServiceRunCmd("start", "Enciende servicios y espera a que queden listos",
			"Sin nombres, los que arrancan solos. Enciende también aquellos de los que dependen. Necesita el\n"+
				"workspace en marcha.", commands.ServiceStart),
		a.newServiceRunCmd("stop", "Apaga servicios, sin borrar nada",
			"Sin nombres, todos los encendidos.", commands.ServiceStop),
		a.newServiceRunCmd("restart", "Vuelve a crear servicios con su configuración actual, sin tocar sus datos",
			"Sin nombres, todos los encendidos. Necesita el workspace en marcha.", commands.ServiceRestart),
		a.newServiceLogsCmd(),
		a.newServiceConfigCmd(),
		a.newServiceResetCmd(),
	)
	return cmd
}

func (a *App) newServiceListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list <ws>",
		Short: "Lista los servicios de un workspace con su estado",
		Long: "Lista los servicios que declara el proyecto y los que quedaron de antes, con su estado, su imagen,\n" +
			"sus puertos, si arrancan solos y dónde se reenvían en este host. «Desactualizado» quiere decir que\n" +
			"corre con otra configuración: la nueva se aplica con `yoby service restart`.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.ServiceList(cmd.Context(), args[0])
			})
		},
	}
}

func (a *App) newServiceRunCmd(use, short, long string, run func(context.Context, commands.ServiceRunOptions) (commands.ServiceRunResult, error)) *cobra.Command {
	return &cobra.Command{
		Use: use + " <ws> [servicio…]", Short: short, Long: short + ".\n" + long,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return run(cmd.Context(), commands.ServiceRunOptions{Workspace: args[0], Services: args[1:], Progress: a.progress()})
			})
		},
	}
}

func (a *App) newServiceLogsCmd() *cobra.Command {
	var follow bool
	cmd := &cobra.Command{
		Use:   "logs <ws> <servicio>",
		Short: "Muestra la salida de un servicio, también si ya terminó",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts := commands.ServiceLogsOptions{Workspace: args[0], Service: args[1]}
			if !follow {
				return a.runResult(func() (commands.Result, error) { return commands.ServiceLogs(cmd.Context(), opts) })
			}
			if a.jsonOutput {
				return a.runResult(func() (commands.Result, error) {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage", "--follow no se puede usar con --json")
				})
			}
			a.ranCommand = true
			res, err := commands.ServiceFollowLogs(cmd.Context(), opts, a.stdout)
			if err == nil && !res.Created {
				_, err = fmt.Fprintln(a.stdout, res.Text())
			}
			return err
		},
	}
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "Seguir la salida hasta cortarla con Ctrl+C")
	return cmd
}

func (a *App) newServiceConfigCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "config <ws>",
		Short: "Muestra los archivos de compose que usa yoby, en YAML",
		Long: "Muestra, sin cambiar nada, los archivos de compose de un workspace: el de su contenedor, según la\n" +
			"última vez que se abrió, y el de sus servicios, según lo que declara hoy el proyecto. Avisa lo que\n" +
			"corre con otra configuración. La contraseña de los servicios va como ${YOBY_PASSWORD}.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.ServiceConfig(cmd.Context(), args[0])
			})
		},
	}
}

func (a *App) newServiceResetCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "reset <ws> <servicio>",
		Short: "Borra los datos de un servicio y lo vuelve a encender si estaba encendido",
		Long: "Borra los datos de un servicio, después de confirmarlo, y lo vuelve a encender, vacío, si estaba\n" +
			"encendido. Los datos de los demás servicios no cambian. Sin terminal o con --json no pregunta: sin\n" +
			"--yes dice qué borraría.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.ServiceReset(cmd.Context(), commands.ServiceResetOptions{
					Workspace: args[0], Service: args[1], Yes: yes, JSON: a.jsonOutput, Progress: a.progress()})
			})
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Borrar los datos sin preguntar")
	return cmd
}
