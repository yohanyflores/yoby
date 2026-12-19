package cli

import (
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
	agentCmd.AddCommand(installCmd, upgradeCmd, listCmd)
	return agentCmd
}
