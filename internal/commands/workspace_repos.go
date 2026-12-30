package commands

import (
	"context"
	"errors"
	"fmt"
	"github.com/yohanyflores/yoby/internal/experience"
	"strings"

	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// WorkspaceReposOptions son los parámetros de `yoby workspace repos <ws>`.
type WorkspaceReposOptions struct {
	Workspace string
}

// WorkspaceReposResult es el estado de los repos de un workspace (ADR-0046):
// cada checkout de repositories/ y de worktrees/ con su rama, sus cambios y
// sus commits sin subir, y por repositorio, las otras ramas y los stashes.
type WorkspaceReposResult struct {
	Workspace string                 `json:"workspace"`
	Target    string                 `json:"target"`
	Repos     []workspace.RepoStatus `json:"repositories"`
}

func (r WorkspaceReposResult) Text() string {
	if len(r.Repos) == 0 {
		return fmt.Sprintf("El workspace %s no tiene repositorios en %s.", r.Workspace, r.Target)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Repos de %s en %s:", r.Workspace, r.Target)
	for _, repo := range r.Repos {
		fmt.Fprintf(&b, "\n  %s", interaction.DisplayPath(repo.Repository))
		for _, c := range repo.Checkouts {
			fmt.Fprintf(&b, "\n    %s: %s", interaction.DisplayPath(c.Name), checkoutStatusText(c))
		}
		if len(repo.OtherBranches) > 0 {
			var others []string
			for _, u := range repo.OtherBranches {
				name := "HEAD de un worktree que ya no está"
				if u.Branch != "" {
					name = interaction.DisplayPath(u.Branch)
				}
				others = append(others, fmt.Sprintf("%s (%s)", name, countText(u.Commits, "commit sin subir", "commits sin subir")))
			}
			fmt.Fprintf(&b, "\n    otras ramas: %s", strings.Join(others, ", "))
		}
		if repo.Stashes > 0 {
			fmt.Fprintf(&b, "\n    %s", countText(repo.Stashes, "stash", "stashes"))
		}
	}
	return b.String()
}

// checkoutStatusText describe un checkout en una línea.
func checkoutStatusText(c workspace.CheckoutStatus) string {
	where := "rama desconocida"
	switch {
	case c.Detached:
		where = "HEAD separado"
	case c.Branch != "":
		where = interaction.DisplayPath(c.Branch)
	}
	parts := []string{where}
	if c.Changes > 0 {
		parts = append(parts, countText(c.Changes, "cambio sin commitear", "cambios sin commitear"))
	}
	if c.Hidden > 0 {
		parts = append(parts, countText(c.Hidden, "archivo oculto en el índice", "archivos ocultos en el índice"))
	}
	if c.Unpushed > 0 {
		parts = append(parts, countText(c.Unpushed, "commit sin subir", "commits sin subir"))
	}
	if c.Unreviewed != "" {
		parts = append(parts, "no se pudo revisar: "+interaction.DisplayPath(c.Unreviewed))
	} else if len(parts) == 1 {
		parts = append(parts, "al día")
	}
	return strings.Join(parts, " · ")
}

func countText(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// WorkspaceRepos muestra el estado de los repos sin modificar nada y sin
// necesitar el contenedor en marcha. Es la revisión del borrado, en solo
// lectura y sin la exclusión del workspace.
func WorkspaceRepos(ctx context.Context, opts WorkspaceReposOptions) (WorkspaceReposResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (WorkspaceReposResult, error) {
		return workspaceReposAt(ctx, catalogDir, localFile, opts, defaultLifecycleDeps())
	})
}

func workspaceReposAt(ctx context.Context, catalogDir, localFile string, opts WorkspaceReposOptions, deps lifecycleDeps) (_ WorkspaceReposResult, err error) {
	defer func() { err = preferTransport(err) }()
	none := WorkspaceReposResult{}
	cat, wsID, resolved, err := resolveTransferTarget(catalogDir, localFile, opts.Workspace)
	if err != nil {
		return none, err
	}
	port, resolved, err := deps.connect(ctx, resolved, deps.open.localTarget())
	if err != nil {
		return none, err
	}
	defer port.Close()
	if err := port.DockerCheck(ctx); err != nil {
		return none, mapContainerLookupError(err)
	}
	c := connectedWorkspace{port: port, id: wsID, root: resolved.RootDir, dir: resolved.WorkspaceDir(wsID),
		project: workspace.ComposeProjectName(port.Info().UID, wsID), deps: deps.open}
	c.deps.target = port
	if err := port.CheckWorkspacePaths(c.root, c.id); err != nil {
		if errors.Is(err, workspace.ErrWorkspaceLink) {
			return none, WrapError(CategoryGeneral, "workspace.symlink", err.Error(), err)
		}
		return none, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	containers, err := c.containers(ctx)
	if err != nil {
		return none, err
	}
	image, err := reviewImage(c, containers)
	if err != nil {
		return none, err
	}
	// Sin la imagen no corre el contenedor de Git: falla, en vez de dar los
	// repositorios por no revisados como la revisión del borrado.
	if image == "" {
		return none, NewError(CategoryGeneral, "experience.image_missing", fmt.Sprintf(
			"no se conoce la imagen de %s con la que yoby corre Git; ábrelo antes con `yoby open %s`", wsID, wsID))
	}
	details, err := port.DockerImageDetails(ctx, image)
	switch {
	case errors.Is(err, local.ErrDockerImageMissing):
		return none, WrapError(CategoryGeneral, "experience.image_missing", fmt.Sprintf(
			"falta en Docker la imagen de %s con la que yoby corre Git; ejecuta `yoby open %s --recreate` o `yoby experience upgrade %s`", wsID, wsID, wsID), err)
	case err != nil:
		return none, mapContainerLookupError(err)
	case !experience.SupportsRelativeWorktrees(details.Labels):
		return none, NewError(CategoryGeneral, "lane.git_incompatible", fmt.Sprintf(
			"la experiencia de %s no admite worktrees relativos; ejecuta `yoby experience upgrade %s`", wsID, wsID))
	}
	review, err := port.ReviewWork(ctx, c.root, c.id, image)
	if err != nil {
		return none, err
	}
	return WorkspaceReposResult{
		Workspace: wsID.String(),
		Target:    cat.Workspaces()[wsID].Target().String(),
		Repos:     workspace.ReposFromReview(review.Checkouts),
	}, nil
}
