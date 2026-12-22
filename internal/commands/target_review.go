package commands

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// Revisión, en el target, de lo que se perdería al borrar un workspace
// (ADR-0033). Git corre siempre en el contenedor desechable, con repositories/
// y lanes/ en solo lectura (ADR-0021).

// ReviewWork es la versión local de la revisión. image es la experiencia del
// workspace, o "" si no se conoce: si falta o no sirve, los repositorios quedan
// como no revisados. Que falle Docker o el contenedor de Git es un error.
func (t localTarget) ReviewWork(ctx context.Context, rootDir string, wsID catalog.ID, image string) (workspace.WorkReview, error) {
	leftover, err := observeLeftover(rootDir, wsID)
	if err != nil {
		return workspace.WorkReview{}, err
	}
	res := workspace.WorkReview{Checkouts: []workspace.CheckoutWork{}, Lanes: []string{}, Leftover: leftover}
	paths := resolveWorkspaceStructurePaths(filepath.Join(rootDir, "workspaces", wsID.String()))
	inbox, err := t.ListInbox(rootDir, wsID)
	if err != nil {
		return workspace.WorkReview{}, reviewFailed(wsID, err)
	}
	sandbox, err := hasEntries(filepath.Join(paths.wsDir, "sandbox"))
	if err != nil {
		return workspace.WorkReview{}, reviewFailed(wsID, err)
	}
	services, err := hasEntries(filepath.Join(paths.wsDir, "services"))
	if err != nil {
		return workspace.WorkReview{}, reviewFailed(wsID, err)
	}
	res.Inbox, res.Sandbox, res.Services = len(inbox), sandbox, services

	obs := workspace.NewAnchoredObserver(paths.reposDir, paths.lanesDir)
	if res.Checkouts, res.Lanes, err = listCheckouts(obs); err != nil {
		return workspace.WorkReview{}, reviewFailed(wsID, err)
	}
	if len(res.Checkouts) == 0 {
		return res, nil
	}

	problem, err := t.reviewImageProblem(ctx, image)
	if err != nil {
		return workspace.WorkReview{}, err
	}
	if problem != "" {
		for i := range res.Checkouts {
			res.Checkouts[i].Unreviewed = problem
		}
		return res, nil
	}

	mountRepos, err := obs.ReposDirExists()
	if err != nil {
		return workspace.WorkReview{}, reviewFailed(wsID, err)
	}
	mountLanes, err := obs.LanesDirExists()
	if err != nil {
		return workspace.WorkReview{}, reviewFailed(wsID, err)
	}
	open := t.openGitRelay
	if open == nil {
		open = local.OpenGitRelaySession
	}
	sess, err := open(ctx, local.GitRelaySessionOptions{
		Image:             image,
		RootDir:           rootDir,
		Workspace:         wsID.String(),
		WorkspaceDir:      paths.wsDir,
		RepositoriesDir:   paths.reposDir,
		MountRepositories: mountRepos,
		LanesDir:          paths.lanesDir,
		MountLanes:        mountLanes,
		ReadOnly:          true,
		UID:               t.info.UID,
		GID:               t.info.GID,
	})
	if err != nil {
		return workspace.WorkReview{}, reviewFailed(wsID, err)
	}
	defer sess.Close()
	rv := checkoutReviewer{ctx: sess.WithContext(ctx), paths: paths, seen: map[string]bool{}, refs: map[string]bool{}}
	if res.Checkouts, err = rv.reviewAll(res.Checkouts); err != nil {
		return workspace.WorkReview{}, reviewFailed(wsID, sess.ClassifyError(ctx, err))
	}
	return res, nil
}

// reviewFailed es el error de una revisión que no terminó: no dice nada del
// estado de los repositorios.
func reviewFailed(wsID catalog.ID, err error) error {
	if errors.Is(err, local.ErrDockerUnavailable) {
		return WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
	}
	return WrapError(CategoryGeneral, "workspace.review_failed",
		fmt.Sprintf("no se pudo revisar el workspace %s: %v", wsID, err), err)
}

// observeLeftover dice si queda la carpeta de un borrado cortado. Otra cosa en
// ese lugar, reservado para yoby, se rechaza.
func observeLeftover(rootDir string, wsID catalog.ID) (bool, error) {
	p := filepath.Join(rootDir, "workspaces", workspace.DeletingName(wsID))
	info, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, reviewFailed(wsID, err)
	}
	if !info.IsDir() {
		return false, NewError(CategoryGeneral, "workspace.delete_failed", fmt.Sprintf(
			"%s no es una carpeta: yoby reserva ese nombre para los restos de un borrado. Muévelo o quítalo y repite el comando", p))
	}
	return true, nil
}

// hasEntries dice si hay algo en una carpeta del workspace, que puede faltar.
func hasEntries(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return len(entries) > 0, err
}

// listCheckouts lista lo que hay en repositories/ y en cada lane, declarado o
// no en el proyecto, y las lanes, también las vacías.
func listCheckouts(obs workspace.AnchoredObserver) (out []workspace.CheckoutWork, laneNames []string, err error) {
	out, laneNames = []workspace.CheckoutWork{}, []string{}
	add := func(lane, repo, rel string) {
		out = append(out, workspace.CheckoutWork{Repository: repo, Lane: lane, Path: rel, Unpushed: []workspace.UnpushedWork{}})
	}
	repos, err := obs.ListRepos()
	if err != nil {
		return nil, nil, err
	}
	for _, r := range repos {
		add("", r.Name, path.Join("repositories", r.Name))
	}
	lanes, err := obs.ListLanes()
	if err != nil {
		return nil, nil, err
	}
	for _, l := range lanes {
		if !l.IsDir {
			add("", l.Name, path.Join("lanes", l.Name))
			continue
		}
		laneNames = append(laneNames, l.Name)
		_, _, entries, err := obs.ListLaneEntries(l.Name)
		if err != nil {
			return nil, nil, err
		}
		for _, e := range entries {
			add(l.Name, e.Name, path.Join("lanes", l.Name, e.Name))
		}
	}
	slices.Sort(laneNames)
	return out, laneNames, nil
}

// reviewImageProblem dice por qué image no sirve para revisar; "" si sirve.
func (t localTarget) reviewImageProblem(ctx context.Context, image string) (string, error) {
	if image == "" {
		return "no se conoce la imagen con la que yoby corre Git en este workspace", nil
	}
	details, err := t.dockerImageDetails(ctx, image)
	switch {
	case errors.Is(err, local.ErrDockerImageMissing):
		return "falta en Docker la imagen con la que yoby corre Git en este workspace", nil
	case err != nil:
		return "", mapContainerLookupError(err)
	case !experience.SupportsRelativeWorktrees(details.Labels):
		return "la imagen del workspace no admite worktrees relativos", nil
	}
	return "", nil
}

// checkoutReviewer revisa los checkouts de un workspace por el relevo.
type checkoutReviewer struct {
	ctx   context.Context
	paths workspaceStructurePaths
	// seen son las carpetas ya revisadas y refs, los repositorios (por su
	// directorio de Git) cuyas ramas y stashes ya se informaron.
	seen map[string]bool
	refs map[string]bool
}

// reviewAll revisa checkouts y los worktrees que sus repositorios registran en
// otras carpetas de repositories/ o lanes/, como los que crea un agente dentro
// del propio repositorio. Solo falla si falla el relevo.
func (r *checkoutReviewer) reviewAll(checkouts []workspace.CheckoutWork) ([]workspace.CheckoutWork, error) {
	for _, c := range checkouts {
		r.seen[r.dir(c.Path)] = true
	}
	out := make([]workspace.CheckoutWork, 0, len(checkouts))
	// La lista crece con los worktrees que aparecen.
	for queue := checkouts; len(queue) > 0; {
		c := queue[0]
		queue = queue[1:]
		extra, err := r.review(&c)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
		queue = append(queue, extra...)
	}
	return out, nil
}

// dir es la carpeta en el target de una ruta dentro del workspace.
func (r *checkoutReviewer) dir(rel string) string {
	if sub, ok := strings.CutPrefix(rel, "lanes/"); ok {
		return filepath.Join(r.paths.lanesDir, sub)
	}
	return filepath.Join(r.paths.reposDir, strings.TrimPrefix(rel, "repositories/"))
}

func (r *checkoutReviewer) review(c *workspace.CheckoutWork) ([]workspace.CheckoutWork, error) {
	dir := r.dir(c.Path)
	co, err := local.GitReviewCheckout(r.ctx, dir)
	c.Changes, c.Hidden, c.Ignored = co.Changes, co.Hidden, co.Ignored
	if co.DetachedUnpushed > 0 {
		c.Unpushed = append(c.Unpushed, workspace.UnpushedWork{Commits: co.DetachedUnpushed})
	}
	if err := r.note(c, err); err != nil {
		return nil, err
	}
	// Las referencias son del repositorio: se informan una vez.
	if co.CommonDir == "" || r.refs[co.CommonDir] {
		return nil, nil
	}
	r.refs[co.CommonDir] = true
	refs, err := local.GitReviewRefs(r.ctx, dir)
	for _, b := range refs.Unpushed {
		c.Unpushed = append(c.Unpushed, workspace.UnpushedWork{Branch: b.Branch, Commits: b.Commits})
	}
	c.Stashes = refs.Stashes
	if err := r.note(c, err); err != nil {
		return nil, err
	}

	var extra []workspace.CheckoutWork
	for _, wt := range refs.Worktrees {
		host, rel, ok := workspace.HostCheckoutPath(wt.Path, r.paths.reposDir, r.paths.lanesDir)
		if ok && r.seen[host] || wt.Bare {
			continue
		}
		exists := false
		if ok {
			if !utf8.ValidString(host) {
				err = fmt.Errorf("la ruta del worktree %q no es texto UTF-8", host)
			} else {
				exists, err = local.GitPathExists(r.ctx, host)
			}
			if err != nil {
				if err := r.note(c, err); err != nil {
					return nil, err
				}
				continue
			}
		}
		if exists {
			r.seen[host] = true
			extra = append(extra, workspace.CheckoutWork{Repository: c.Repository, Lane: c.Lane, Path: rel, Unpushed: []workspace.UnpushedWork{}})
			continue
		}
		// Un worktree que ya no está, o que está fuera de lo que se revisa,
		// puede tener commits que solo apunta su HEAD.
		if wt.Detached && strings.Trim(wt.HEAD, "0") != "" {
			n, err := local.GitCountUnpushed(r.ctx, dir, wt.HEAD)
			if err := r.note(c, err); err != nil {
				return nil, err
			}
			if n > 0 {
				c.Unpushed = append(c.Unpushed, workspace.UnpushedWork{Commits: n})
			}
		}
	}
	return extra, nil
}

// note anota en c por qué no se pudo revisar entero. Un fallo del relevo o una
// cancelación no dicen nada del repositorio: se devuelven.
func (r *checkoutReviewer) note(c *workspace.CheckoutWork, err error) error {
	switch {
	case err == nil:
		return nil
	case r.ctx.Err() != nil, errors.Is(err, local.ErrGitRelay), errors.Is(err, local.ErrDockerUnavailable), errors.Is(err, local.ErrGitMissingRunner):
		return err
	case c.Unreviewed == "":
		c.Unreviewed = unreviewedReason(err)
	}
	return nil
}

func unreviewedReason(err error) string {
	if errors.Is(err, fs.ErrNotExist) {
		return "no es un repositorio de Git"
	}
	msg, _, _ := strings.Cut(err.Error(), "\n")
	if strings.Contains(msg, "not a git repository") {
		return "no es un repositorio de Git, o está dañado"
	}
	return msg
}
