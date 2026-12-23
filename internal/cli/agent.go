package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
)

// newAgentCmd arma `yoby agent install|upgrade|list` (ADR-0015).
func (a *App) newAgentCmd() *cobra.Command {
	agentCmd := &cobra.Command{
		Use:   "agent",
		Short: "Instala, actualiza y lista los agentes de código de un target",
	}
	var installTarget, upgradeTarget, listTarget string

	installCmd := &cobra.Command{
		Use:   "install <agente>...",
		Short: "Instala agentes con su instalador oficial, en su última versión",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.AgentInstall(cmd.Context(), commands.AgentInstallOptions{Agents: args, Target: installTarget, Progress: a.progress()})
			})
		},
	}

	upgradeCmd := &cobra.Command{
		Use:   "upgrade [agente...]",
		Short: "Actualiza los agentes instalados (o los indicados) a su última versión oficial",
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.AgentUpgrade(cmd.Context(), commands.AgentUpgradeOptions{Agents: args, Target: upgradeTarget, Progress: a.progress()})
			})
		},
	}

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "Lista los agentes definidos y su versión instalada en el target",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.AgentList(cmd.Context(), commands.AgentListOptions{Target: listTarget})
			})
		},
	}

	const targetHelp = "Target de la operación (por defecto, this_target de local.toml)"
	installCmd.Flags().StringVar(&installTarget, "target", "", targetHelp)
	upgradeCmd.Flags().StringVar(&upgradeTarget, "target", "", targetHelp)
	listCmd.Flags().StringVar(&listTarget, "target", "", targetHelp)
	agentCmd.AddCommand(installCmd, upgradeCmd, listCmd, a.newAgentAccountCmd())
	return agentCmd
}

// newAgentAccountCmd arma `yoby agent account save|use|list` (ADR-0036).
func (a *App) newAgentAccountCmd() *cobra.Command {
	accountCmd := &cobra.Command{
		Use:   "account",
		Short: "Guarda y cambia las cuentas de claude y codex sin perder la conversación",
		Long: "Guarda con un nombre las cuentas con las que inicias sesión en claude y codex, y cambia de una a\n" +
			"otra sin volver a iniciar sesión. Solo cambia la credencial: las conversaciones, la configuración y\n" +
			"los skills quedan igual, así que la misma conversación sigue con la otra cuenta.\n\n" +
			"Las cuentas son del perfil de identidad y el target de --workspace: el cambio vale para todos los\n" +
			"workspaces de ese perfil en ese target. No hace falta que el workspace esté en marcha.",
	}
	var save, use commands.AgentAccountOptions
	var listWorkspace string
	run := func(opts *commands.AgentAccountOptions, fn func(context.Context, commands.AgentAccountOptions) (commands.AgentAccountResult, error)) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				opts.Agent, opts.Account = args[0], args[1]
				opts.JSON, opts.Progress = a.jsonOutput, a.progress()
				return fn(cmd.Context(), *opts)
			})
		}
	}
	saveCmd := &cobra.Command{
		Use:   "save <agente> <cuenta>",
		Short: "Guarda la sesión abierta del agente con un nombre, o le cambia el nombre",
		Args:  cobra.ExactArgs(2),
		RunE:  run(&save, commands.AgentAccountSave),
	}
	useCmd := &cobra.Command{
		Use:   "use <agente> <cuenta>",
		Short: "Cambia a una cuenta guardada o, con --new, agrega una",
		Long: "Cambia el agente a una cuenta guardada. Antes pone al día lo guardado de la que está en uso.\n\n" +
			"Con --new agrega una cuenta: guarda la que está en uso, deja al agente sin sesión, espera a que\n" +
			"inicies la otra y la guarda con ese nombre. No cierra la anterior en el proveedor. Sin terminal o\n" +
			"con --json no espera: después de iniciar la sesión hay que guardarla con `save`.",
		Args: cobra.ExactArgs(2),
		RunE: run(&use, commands.AgentAccountUse),
	}
	useCmd.Flags().BoolVar(&use.New, "new", false, "Agregar la cuenta: deja al agente sin sesión y espera a que inicies la otra")
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "Lista las cuentas guardadas y cuál está activa",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.runResult(func() (commands.Result, error) {
				return commands.AgentAccountList(cmd.Context(), listWorkspace)
			})
		},
	}
	for cmd, workspace := range map[*cobra.Command]*string{saveCmd: &save.Workspace, useCmd: &use.Workspace, listCmd: &listWorkspace} {
		cmd.Flags().StringVar(workspace, "workspace", "", "Workspace que indica el perfil de identidad y el target")
		_ = cmd.MarkFlagRequired("workspace")
	}
	accountCmd.AddCommand(saveCmd, useCmd, listCmd)
	return accountCmd
}
