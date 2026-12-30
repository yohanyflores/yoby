package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
)

// newTunnelCmd agrupa los túneles de un workspace (ADR-0050).
func (a *App) newTunnelCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tunnel",
		Short: "Abre y cierra los túneles de un workspace hacia servicios privados",
		Long: "Un túnel lleva un puerto del workspace a algo que no alcanza directo, como una base detrás de un\n" +
			"bastión, o a uno de sus servicios. El proyecto los declara en tunnels.toml (`yoby project tunnel`, o\n" +
			"`yoby project edit-tunnels`). Cada uno corre en un panel de la pestaña `túneles` de la sesión, y se\n" +
			"vuelve a conectar solo mientras su panel esté abierto. Los que tienen el mismo puerto son\n" +
			"alternativas: abrir uno cierra el otro.",
	}
	cmd.AddCommand(a.newTunnelListCmd(), a.newTunnelUpCmd(), a.newTunnelDownCmd())
	return cmd
}

func (a *App) newTunnelListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list <ws>",
		Short: "Lista los túneles de un workspace con su estado",
		Long: "Lista los túneles del proyecto con su puerto en el workspace, su destino, si son de producción y su\n" +
			"estado: cerrado, conectando, abierto, reintentando (con el código del último corte) o por reabrir, si\n" +
			"estaba abierto cuando el contenedor se detuvo o se recreó. También, los abiertos que ya no se declaran.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) { return commands.TunnelList(cmd.Context(), args[0]) })
		},
	}
}

func (a *App) newTunnelUpCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "up <ws> <túnel>",
		Short: "Abre un túnel en un panel de la pestaña `túneles` del workspace",
		Long: "Abre el túnel en un panel con su nombre, sin cambiar la pestaña con foco, y termina cuando su puerto\n" +
			"escucha en 127.0.0.1 del workspace; a los 30 s, avisa que sigue intentando. Usa solo el agente SSH del\n" +
			"perfil; si el bastión pide algo más, se responde en el panel. Uno de producción pide confirmación: sin\n" +
			"terminal o con --json hace falta --yes. Si otro túnel tiene ese puerto, lo reemplaza: sus conexiones\n" +
			"se cortan. Necesita la ventana del workspace abierta.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error { return a.runTunnel(cmd, args, yes, commands.TunnelUp) },
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Abrir uno de producción sin preguntar")
	return cmd
}

func (a *App) newTunnelDownCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "down <ws> <túnel>",
		Short: "Termina un túnel y cierra su panel",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runTunnel(cmd, args, false, commands.TunnelDown)
		},
	}
}

func (a *App) runTunnel(cmd *cobra.Command, args []string, yes bool, run func(context.Context, commands.TunnelOptions) (commands.TunnelResult, error)) error {
	return a.runResult(func() (commands.Result, error) {
		return run(cmd.Context(), commands.TunnelOptions{Workspace: args[0], Tunnel: args[1], Yes: yes, JSON: a.jsonOutput})
	})
}
