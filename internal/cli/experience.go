package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
)

type experienceCommand func(context.Context, commands.ExperienceOptions) (commands.ExperienceResult, error)

func (a *App) newExperienceCmd(upgrade, rollback experienceCommand) *cobra.Command {
	root := &cobra.Command{Use: "experience", Short: "Actualiza o restaura la experiencia de cada workspace"}
	root.AddCommand(
		a.experienceSubcommand("upgrade [ws...]", "Revisa o aplica la experiencia actual de yoby", cobra.ArbitraryArgs, upgrade),
		a.experienceSubcommand("rollback <ws>", "Revisa o vuelve a la experiencia anterior de un workspace", cobra.ExactArgs(1), rollback),
	)
	return root
}

func (a *App) experienceSubcommand(use, short string, args cobra.PositionalArgs, execute experienceCommand) *cobra.Command {
	var targetFlag string
	cmd := &cobra.Command{
		Use: use, Short: short, Args: args,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runResult(func() (commands.Result, error) {
				return execute(cmd.Context(), commands.ExperienceOptions{
					Workspaces: args, Target: targetFlag, Yes: a.confirmExperience, Progress: a.progress(),
				})
			})
		},
	}
	cmd.Flags().BoolVar(&a.confirmExperience, "yes", false, "Aplicar el cambio y eliminar el contenedor observado")
	cmd.Flags().StringVar(&targetFlag, "target", "", "Target de la operación (por defecto, this_target de local.toml)")
	return cmd
}
