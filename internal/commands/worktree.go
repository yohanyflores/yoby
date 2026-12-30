package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/terminal"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// Worktrees del workspace (ADR-0046): otra copia de todos sus repositorios en
// worktrees/<nombre>/, con una rama <nombre> marcada en cada uno. Todo su Git
// corre en el relevo, que en un target remoto se abre por su puerto.

// worktreeConn es un workspace conectado para un comando de worktrees.
type worktreeConn struct {
	connectedWorkspace
	proj       catalog.Project
	target     string
	paths      workspaceStructurePaths
	containers []local.ContainerInfo
}

// connectWorktrees conecta con el target del workspace y observa su
// contenedor; con lock, toma además la exclusión del workspace. close suelta
// todo.
func connectWorktrees(ctx context.Context, catalogDir, localFile, name string, deps lifecycleDeps, lock bool) (_ worktreeConn, close func(), err error) {
	cat, wsID, resolved, err := resolveTransferTarget(catalogDir, localFile, name)
	if err != nil {
		return worktreeConn{}, nil, err
	}
	ws := cat.Workspaces()[wsID]
	var c connectedWorkspace
	// release es aparte del resultado: las salidas con error lo dejan en nil.
	var release func()
	if lock {
		c, release, err = connectWorkspace(ctx, deps, wsID, resolved)
	} else {
		c, release, err = connectWorkspaceUnlocked(ctx, deps, wsID, resolved)
	}
	if err != nil {
		return worktreeConn{}, nil, err
	}
	defer func() {
		if err != nil {
			release()
		}
	}()
	if err := c.port.CheckWorkspacePaths(c.root, c.id); err != nil {
		if errors.Is(err, workspace.ErrWorkspaceLink) {
			return worktreeConn{}, nil, WrapError(CategoryGeneral, "workspace.symlink", err.Error(), err)
		}
		return worktreeConn{}, nil, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	containers, err := c.containers(ctx)
	if err != nil {
		return worktreeConn{}, nil, err
	}
	return worktreeConn{
		connectedWorkspace: c,
		proj:               cat.Projects()[ws.Project()],
		target:             ws.Target().String(),
		paths:              resolveWorkspaceStructurePaths(c.dir),
		containers:         containers,
	}, release, nil
}

// connectWorkspaceUnlocked es connectWorkspace sin la exclusión: para los
// comandos que solo leen.
func connectWorkspaceUnlocked(ctx context.Context, deps lifecycleDeps, wsID catalog.ID, resolved target.Resolved) (_ connectedWorkspace, close func(), err error) {
	port, resolved, err := deps.connect(ctx, resolved, deps.open.localTarget())
	if err != nil {
		return connectedWorkspace{}, nil, err
	}
	if err := port.DockerCheck(ctx); err != nil {
		_ = port.Close()
		return connectedWorkspace{}, nil, mapContainerLookupError(err)
	}
	c := connectedWorkspace{port: port, id: wsID, root: resolved.RootDir, dir: resolved.WorkspaceDir(wsID),
		project: workspace.ComposeProjectName(port.Info().UID, wsID), deps: deps.open}
	c.deps.target = port
	return c, func() { _ = port.Close() }, nil
}

// worktreeImage elige la imagen del relevo y comprueba que admita worktrees
// relativos (ADR-0046).
func (w worktreeConn) worktreeImage(ctx context.Context) (string, error) {
	image, err := reviewImage(w.connectedWorkspace, w.containers)
	if err != nil {
		return "", err
	}
	if image == "" {
		return "", NewError(CategoryGeneral, "experience.image_missing", fmt.Sprintf(
			"no se conoce la imagen de %s con la que yoby corre Git; ábrelo antes con `yoby open %s`", w.id, w.id))
	}
	details, err := w.port.DockerImageDetails(ctx, image)
	switch {
	case errors.Is(err, local.ErrDockerImageMissing):
		return "", WrapError(CategoryGeneral, "experience.image_missing", fmt.Sprintf(
			"falta en Docker la imagen de %s con la que yoby corre Git; ejecuta `yoby open %s --recreate` o `yoby experience upgrade %s`", w.id, w.id, w.id), err)
	case err != nil:
		return "", mapContainerLookupError(err)
	case !experience.SupportsRelativeWorktrees(details.Labels):
		return "", NewError(CategoryGeneral, "worktree.git_incompatible", fmt.Sprintf(
			"la imagen de %s no admite worktrees relativos; actualízala con `yoby experience upgrade %s`", w.id, w.id))
	}
	return image, nil
}

// checkWorktreesMount falla con worktree.needs_recreate si el workspace tiene
// un contenedor que no monta worktrees/ con escritura.
func (w worktreeConn) checkWorktreesMount() error {
	current := pickCurrentContainer(w.containers)
	if current == nil {
		return nil
	}
	ok, err := hasWritableMount(w.port, *current, filepath.Join(w.dir, "worktrees"), workspace.ContainerWorktreesDir)
	if cut := findTransport(err); cut != nil {
		return cut
	}
	if err != nil || !ok {
		return WrapError(CategoryGeneral, "worktree.needs_recreate", fmt.Sprintf(
			"el contenedor de %s no monta %s con escritura; recréalo con `yoby open %s --recreate`", w.id, workspace.ContainerWorktreesDir, w.id), err)
	}
	return nil
}

// openRelay abre el relevo de Git del workspace con image.
func (w worktreeConn) openRelay(ctx context.Context, image string, readOnly bool) (*local.GitRelaySession, error) {
	sess, err := w.port.OpenGitRelay(ctx, gitRelayRequest{Root: w.root, Workspace: w.id.String(), Image: image, ReadOnly: readOnly})
	if err != nil {
		return nil, mapWorktreeRelayError(err)
	}
	return sess, nil
}

// mapWorktreeRelayError da el código de un fallo del relevo: no dice nada de
// los repositorios.
func mapWorktreeRelayError(err error) error {
	if _, ok := AsError(err); ok {
		return err
	}
	if cut := findTransport(err); cut != nil {
		return cut
	}
	if errors.Is(err, local.ErrDockerUnavailable) {
		return WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
	}
	return WrapError(CategoryGeneral, "git.relay", fmt.Sprintf("falló el contenedor de Git del workspace: %v", err), err)
}

// worktreeGitError clasifica un error de Git leído por el relevo.
func worktreeGitError(err error, what string) error {
	if errors.Is(err, local.ErrGitRelay) || errors.Is(err, local.ErrDockerUnavailable) {
		return mapWorktreeRelayError(err)
	}
	return WrapError(CategoryGeneral, "git.check_failed", fmt.Sprintf("%s: %v", what, err), err)
}

// observeWorktreeRepos lee, por el relevo, cada repositorio del proyecto para
// el worktree name.
func (w worktreeConn) observeWorktreeRepos(ctx context.Context, name catalog.ID) ([]workspace.WorktreeRepoState, error) {
	branch := name.String()
	out := make([]workspace.WorktreeRepoState, 0, len(w.proj.Repositories()))
	for _, decl := range w.proj.Repositories() {
		r := workspace.WorktreeRepoState{Name: decl.Name(), RepoDir: filepath.Join(w.paths.reposDir, decl.Name())}
		cloned, err := local.GitPathExists(ctx, filepath.Join(r.RepoDir, ".git"))
		if err != nil {
			return nil, worktreeGitError(err, "no se pudo observar "+decl.Name())
		}
		r.Cloned = cloned
		if !cloned {
			out = append(out, r)
			continue
		}
		if r.Head, r.Empty, err = local.GitHeadCommit(ctx, r.RepoDir); err != nil {
			return nil, worktreeGitError(err, "no se pudo leer el commit actual de "+decl.Name())
		}
		if _, r.BranchExists, err = local.GitLookupRef(ctx, r.RepoDir, "refs/heads/"+branch); err != nil {
			return nil, worktreeGitError(err, "no se pudo leer la rama "+branch+" de "+decl.Name())
		}
		mark, marked, err := local.GitReadWorktreeMark(ctx, r.RepoDir, branch)
		if err != nil {
			return nil, worktreeGitError(err, "no se pudo leer la marca de "+decl.Name())
		}
		r.BranchMarked = marked && mark == branch
		if r.Marks, err = local.GitListWorktreeMarks(ctx, r.RepoDir, branch); err != nil {
			return nil, worktreeGitError(err, "no se pudieron leer las marcas de "+decl.Name())
		}
		if r.Blocking, err = local.GitFirstBranchUnder(ctx, r.RepoDir, branch); err != nil {
			return nil, worktreeGitError(err, "no se pudieron leer las ramas de "+decl.Name())
		}
		out = append(out, r)
	}
	return out, nil
}

// ensureWorktreesDir crea worktrees/ si falta, para que el relevo la monte.
func (w worktreeConn) ensureWorktreesDir(ctx context.Context) error {
	var p plan.Plan
	p.Add(plan.AnchoredMkdirStep{Root: w.root, Rel: path.Join("workspaces", w.id.String(), "worktrees"), Perm: 0o755})
	if err := w.port.Apply(ctx, p); err != nil {
		return WrapError(CategoryGeneral, "workspace.observe_failed", fmt.Sprintf(
			"no se pudo crear worktrees/ en %s: %s", w.id, formatWorkspaceApplyError(err)), err)
	}
	return nil
}

// upgradeRootFormat declara el formato 2 en la raíz antes del primer
// worktree (ADR-0046). Una raíz que ya lo declara no cambia.
func (w worktreeConn) upgradeRootFormat(ctx context.Context) error {
	data, err := w.port.ReadRootFormat(w.root)
	if err != nil {
		return rootFormatReadError(w.root, err)
	}
	step, ok, err := target.RootFormatUpgradeStep(w.root, data, target.WorktreesRootFormat)
	if err != nil {
		return rootFormatError(w.root, err)
	}
	if !ok {
		return nil
	}
	var p plan.Plan
	p.Add(step)
	if err := w.port.Apply(ctx, p); err != nil {
		return WrapError(CategoryGeneral, "target.format_failed", fmt.Sprintf(
			"no se pudo declarar el formato %d en %s: %s", target.WorktreesRootFormat, target.RootFormatPath(w.root), formatWorkspaceApplyError(err)), err)
	}
	return nil
}

// worktreeDomainError pasa un error del núcleo a un error del comando.
func worktreeDomainError(err error) error {
	var we *workspace.WorktreeError
	if errors.As(err, &we) {
		return NewError(CategoryGeneral, we.Code, we.Message)
	}
	return err
}

// WorktreeCreateOptions son los parámetros de `yoby worktree create <ws> <nombre>`.
type WorktreeCreateOptions struct {
	Workspace string
	Name      string
}

// WorktreeCreateResult es el worktree creado.
type WorktreeCreateResult struct {
	Workspace string                       `json:"workspace"`
	Target    string                       `json:"target"`
	Worktree  string                       `json:"worktree"`
	Checkouts []workspace.WorktreeCheckout `json:"repositories"`
}

func (r WorktreeCreateResult) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Worktree %s creado en %s (%s), en la rama %s:", r.Worktree, r.Workspace, r.Target, r.Worktree)
	for _, c := range r.Checkouts {
		fmt.Fprintf(&b, "\n  %s: worktrees/%s/%s", c.Repository, r.Worktree, c.Repository)
	}
	fmt.Fprintf(&b, "\nÁbrelo con `yoby worktree open %s %s` o `yoby attach %s --worktree %s`.", r.Workspace, r.Worktree, r.Workspace, r.Worktree)
	return b.String()
}

// WorktreeCreate crea el worktree <nombre> en cada repositorio del proyecto
// (ADR-0046).
func WorktreeCreate(ctx context.Context, opts WorktreeCreateOptions) (WorktreeCreateResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (WorktreeCreateResult, error) {
		return worktreeCreateAt(ctx, catalogDir, localFile, opts, defaultLifecycleDeps())
	})
}

func worktreeCreateAt(ctx context.Context, catalogDir, localFile string, opts WorktreeCreateOptions, deps lifecycleDeps) (_ WorktreeCreateResult, err error) {
	defer func() { err = preferTransport(err) }()
	none := WorktreeCreateResult{}
	name, err := workspace.ParseWorktreeName(opts.Name)
	if err != nil {
		return none, worktreeDomainError(err)
	}
	w, closeAll, err := connectWorktrees(ctx, catalogDir, localFile, opts.Workspace, deps, true)
	if err != nil {
		return none, err
	}
	defer closeAll()
	if len(w.proj.Repositories()) == 0 {
		_, err := workspace.PlanWorktreeCreate(workspace.WorktreeCreateInput{WorkspaceID: w.id, Name: name})
		return none, worktreeDomainError(err)
	}
	if err := w.checkWorktreesMount(); err != nil {
		return none, err
	}
	image, err := w.worktreeImage(ctx)
	if err != nil {
		return none, err
	}
	if err := w.ensureWorktreesDir(ctx); err != nil {
		return none, err
	}
	sess, err := w.openRelay(ctx, image, false)
	if err != nil {
		return none, err
	}
	defer sess.Close()
	rctx := sess.WithContext(ctx)
	repos, err := w.observeWorktreeRepos(rctx, name)
	if err != nil {
		return none, err
	}
	dirExists, err := local.GitPathExists(rctx, workspace.WorktreeDir(w.paths.wsDir, name))
	if err != nil {
		return none, worktreeGitError(err, "no se pudo observar worktrees/")
	}
	p, err := workspace.PlanWorktreeCreate(workspace.WorktreeCreateInput{
		RootDir: w.root, WorkspaceID: w.id, WorkspaceDir: w.paths.wsDir, Name: name, Repos: repos, DirExists: dirExists,
	})
	if err != nil {
		return none, worktreeDomainError(err)
	}
	if err := w.upgradeRootFormat(ctx); err != nil {
		return none, err
	}
	if err := w.port.Apply(ctx, p.Dir); err != nil {
		return none, WrapError(CategoryGeneral, "worktree.create_failed", fmt.Sprintf(
			"no se pudo crear worktrees/%s: %s", name, formatWorkspaceApplyError(err)), err)
	}
	if err := deps.gitApplier().Apply(rctx, p.Git); err != nil {
		// El ejecutor deshizo lo que alcanzó a crear; la carpeta, si quedó
		// vacía, se quita.
		var rm plan.Plan
		rm.Add(plan.AnchoredRmdirStep{Root: w.root, Rel: path.Join("workspaces", w.id.String(), "worktrees", name.String()), IgnoreNotEmpty: true})
		_ = w.port.Apply(context.WithoutCancel(ctx), rm)
		if errors.Is(err, local.ErrGitRelay) || errors.Is(err, local.ErrDockerUnavailable) {
			return none, mapWorktreeRelayError(sess.ClassifyError(ctx, err))
		}
		return none, WrapError(CategoryGeneral, "worktree.create_failed", fmt.Sprintf(
			"no se pudo crear el worktree %s: %s", name, formatWorkspaceApplyError(err)), err)
	}
	return WorktreeCreateResult{Workspace: w.id.String(), Target: w.target, Worktree: name.String(), Checkouts: p.Checkouts}, nil
}

// WorktreeListOptions son los parámetros de `yoby worktree list <ws>`.
type WorktreeListOptions struct {
	Workspace string
}

// WorktreeListResult son los worktrees de un workspace.
type WorktreeListResult struct {
	Workspace string                      `json:"workspace"`
	Target    string                      `json:"target"`
	Worktrees []workspace.WorktreeSummary `json:"worktrees"`
}

func (r WorktreeListResult) Text() string {
	if len(r.Worktrees) == 0 {
		return fmt.Sprintf("El workspace %s no tiene worktrees. Crea uno con `yoby worktree create %s <nombre>`.", r.Workspace, r.Workspace)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Worktrees de %s en %s:", r.Workspace, r.Target)
	for _, w := range r.Worktrees {
		var repos []string
		for _, rs := range w.Repositories {
			repos = append(repos, rs.Repository)
		}
		state := "completo"
		if !w.Complete {
			state = "incompleto"
		}
		session := map[string]string{"alive": "sesión viva", "absent": "sin sesión", "unknown": "sesión desconocida (contenedor apagado)"}[w.Session]
		fmt.Fprintf(&b, "\n  %s: rama %s, %s, %s (%s)", w.Name, w.Branch, strings.Join(repos, ", "), state, session)
		for _, m := range w.Missing {
			fmt.Fprintf(&b, "\n    - %s", m)
		}
		if !w.Complete {
			fmt.Fprintf(&b, "\n    Para quitar lo que queda: `yoby worktree delete %s %s`", r.Workspace, w.Name)
		}
	}
	return b.String()
}

// WorktreeList lista los worktrees del workspace, completos o no, sin
// modificar nada y sin necesitar el contenedor en marcha.
func WorktreeList(ctx context.Context, opts WorktreeListOptions) (WorktreeListResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (WorktreeListResult, error) {
		return worktreeListAt(ctx, catalogDir, localFile, opts, defaultLifecycleDeps())
	})
}

func worktreeListAt(ctx context.Context, catalogDir, localFile string, opts WorktreeListOptions, deps lifecycleDeps) (_ WorktreeListResult, err error) {
	defer func() { err = preferTransport(err) }()
	none := WorktreeListResult{}
	w, closeAll, err := connectWorktrees(ctx, catalogDir, localFile, opts.Workspace, deps, false)
	if err != nil {
		return none, err
	}
	defer closeAll()
	summaries, err := w.listWorktrees(ctx)
	if err != nil {
		return none, err
	}
	return WorktreeListResult{Workspace: w.id.String(), Target: w.target, Worktrees: summaries}, nil
}

// listWorktrees observa worktrees/, los repositorios por el relevo y, con el
// contenedor listo, las sesiones.
func (w worktreeConn) listWorktrees(ctx context.Context) ([]workspace.WorktreeSummary, error) {
	dirs, err := w.port.ListWorktreeDirs(w.root, w.id)
	if err != nil {
		return nil, err
	}
	in := workspace.WorktreeListInput{WorkspaceDir: w.paths.wsDir}
	names := map[string]bool{}
	for _, d := range dirs {
		in.Dirs = append(in.Dirs, workspace.WorktreeDirEntry{Name: d.Name, IsDir: d.IsDir, Entries: d.Entries})
		names[d.Name] = true
	}
	if len(w.proj.Repositories()) > 0 {
		image, err := w.worktreeImage(ctx)
		if err != nil {
			return nil, err
		}
		sess, err := w.openRelay(ctx, image, true)
		if err != nil {
			return nil, err
		}
		defer sess.Close()
		rctx := sess.WithContext(ctx)
		for _, decl := range w.proj.Repositories() {
			r, err := observeWorktreeListRepo(rctx, filepath.Join(w.paths.reposDir, decl.Name()), decl.Name(), names)
			if err != nil {
				return nil, err
			}
			in.Repos = append(in.Repos, r)
		}
	}
	if ready, ok := workspace.ReadyContainer(toWorkspaceContainers(w.containers), w.project); ok {
		in.Sessions = map[string]workspace.ZellijSessionState{}
		for name := range names {
			id, err := catalog.ParseID(name)
			if err != nil {
				continue
			}
			_, state, _, err := observePrivateSession(ctx, w.port.DockerExec, ready.ID, workspace.WorktreeSession(w.proj, id), "del worktree "+name)
			if err != nil {
				if errors.Is(err, local.ErrDockerUnavailable) {
					return nil, WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
				}
				if cut := findTransport(err); cut != nil {
					return nil, cut
				}
				continue
			}
			in.Sessions[name] = state
		}
	}
	return workspace.BuildWorktreeList(in), nil
}

// observeWorktreeListRepo lee un repositorio para la lista. names recibe los
// worktrees que nombran sus marcas. Un repositorio que no se puede leer queda
// como no clonado; un fallo del relevo es un error.
func observeWorktreeListRepo(ctx context.Context, repoDir, name string, names map[string]bool) (workspace.WorktreeListRepo, error) {
	r := workspace.WorktreeListRepo{Name: name, RepoDir: repoDir, Branches: map[string]bool{}}
	relayErr := func(err error) bool {
		return errors.Is(err, local.ErrGitRelay) || errors.Is(err, local.ErrDockerUnavailable) || ctx.Err() != nil
	}
	cloned, err := local.GitPathExists(ctx, filepath.Join(repoDir, ".git"))
	if err != nil {
		return r, worktreeGitError(err, "no se pudo observar "+name)
	}
	if !cloned {
		return r, nil
	}
	marks, err := local.GitListAllWorktreeMarks(ctx, repoDir)
	if err != nil {
		if relayErr(err) {
			return r, mapWorktreeRelayError(err)
		}
		return r, nil
	}
	wts, err := local.GitListWorktrees(ctx, repoDir)
	if err != nil {
		if relayErr(err) {
			return r, mapWorktreeRelayError(err)
		}
		return r, nil
	}
	r.Marks = marks
	for _, v := range marks {
		names[v] = true
	}
	for _, wt := range wts {
		r.Worktrees = append(r.Worktrees, workspace.WorktreeRegistration{Path: wt.Path, Branch: strings.TrimPrefix(wt.Branch, "refs/heads/"), Incomplete: wt.Prunable || (wt.Locked && wt.LockedReason == "initializing")})
	}
	for n := range names {
		_, exists, err := local.GitLookupRef(ctx, repoDir, "refs/heads/"+n)
		if err != nil {
			if relayErr(err) {
				return r, mapWorktreeRelayError(err)
			}
			continue
		}
		r.Branches[n] = exists
	}
	r.Cloned = true
	return r, nil
}

// worktreeSessionTarget es lo que hace falta para preparar la sesión de un
// worktree en el contenedor listo del workspace.
type worktreeSessionTarget struct {
	root, wsDir string
	wsID        catalog.ID
	project     string
	proj        catalog.Project
	container   local.ContainerInfo
	ownZellij   bool
}

// prepareWorktreeSession comprueba el worktree y deja viva su sesión privada,
// con la exclusión del workspace solo mientras tanto (ADR-0046). Devuelve el
// plan de conexión a esa sesión.
func prepareWorktreeSession(ctx context.Context, port targetPort, t worktreeSessionTarget, rawName string) (plan.Plan, error) {
	notFound := func() (plan.Plan, error) {
		return plan.Plan{}, NewError(CategoryGeneral, "worktree.not_found", fmt.Sprintf(
			"el worktree %q no existe en %s; créalo con `yoby worktree create %s %s`", rawName, t.wsID, t.wsID, rawName))
	}
	name, err := catalog.ParseID(rawName)
	if err != nil {
		return notFound()
	}
	release, err := port.LockWorkspace(t.project)
	if err != nil {
		return plan.Plan{}, err
	}
	defer release()
	dirs, err := port.ListWorktreeDirs(t.root, t.wsID)
	if err != nil {
		return plan.Plan{}, err
	}
	if !slices.ContainsFunc(dirs, func(d worktreeDir) bool { return d.Name == name.String() && d.IsDir }) {
		return notFound()
	}
	ok, err := hasWritableMount(port, t.container, filepath.Join(t.wsDir, "worktrees"), workspace.ContainerWorktreesDir)
	if cut := findTransport(err); cut != nil {
		return plan.Plan{}, cut
	}
	if err != nil || !ok {
		return plan.Plan{}, WrapError(CategoryGeneral, "worktree.needs_recreate", fmt.Sprintf(
			"el contenedor de %s no monta %s con escritura; recréalo con `yoby open %s --recreate`", t.wsID, workspace.ContainerWorktreesDir, t.wsID), err)
	}
	s := workspace.WorktreeSession(t.proj, name)
	socketDir, err := ensurePrivateSession(ctx, port, t.container.ID, s, t.ownZellij, "del worktree "+name.String())
	if err != nil {
		return plan.Plan{}, err
	}
	return s.PlanAttach(t.container.ID, socketDir, t.ownZellij), nil
}

// ensurePrivateSession reutiliza la sesión privada s si está viva o la crea,
// y devuelve su ZELLIJ_SOCKET_DIR.
func ensurePrivateSession(ctx context.Context, port targetPort, container string, s workspace.PrivateSession, ownZellij bool, label string) (string, error) {
	failed := func(err error, format string, args ...any) (string, error) {
		if errors.Is(err, local.ErrDockerUnavailable) {
			return "", WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
		}
		if cut := findTransport(err); cut != nil {
			return "", cut
		}
		msg := fmt.Sprintf(format, args...)
		if err != nil {
			msg += ": " + err.Error()
		}
		return "", WrapError(CategoryGeneral, "worktree.session_failed", msg, err)
	}
	sock, state, live, err := observePrivateSession(ctx, port.DockerExec, container, s, label)
	if err != nil {
		return failed(err, "no se pudo observar la sesión %s", label)
	}
	if state == workspace.SessionAlive && live == 1 {
		return sock, nil
	}
	if state == workspace.SessionExited {
		if err := port.Apply(ctx, s.PlanDelete(container, sock)); err != nil {
			return failed(err, "no se pudo limpiar la sesión terminada %s", label)
		}
	}
	if sock != "" {
		_ = port.Apply(ctx, s.PlanClearRef(container, sock))
	}
	sock = workspace.LaneSocketDir(randomSuffix()[:8])
	if err := port.Apply(ctx, s.PlanPrepare(container, sock, ownZellij)); err != nil {
		return failed(err, "no se pudo iniciar la sesión de zellij %s", s.Name)
	}
	_, state, live, err = observePrivateSession(ctx, port.DockerExec, container, s, label)
	if err != nil || state != workspace.SessionAlive || live != 1 {
		return failed(err, "la sesión %s no quedó activa tras crearla", s.Name)
	}
	return sock, nil
}

// WorktreeOpenOptions son los parámetros de `yoby worktree open <ws> <nombre>`.
type WorktreeOpenOptions struct {
	Workspace string
	Name      string
}

// WorktreeOpenResult dice dónde quedó el worktree: una pestaña de la ventana
// del workspace (kitty) o una ventana aparte (ghostty).
type WorktreeOpenResult struct {
	Workspace string `json:"workspace"`
	Worktree  string `json:"worktree"`
	Terminal  string `json:"terminal"`
	Place     string `json:"place"`
}

func (r WorktreeOpenResult) Text() string {
	if r.Place == ForwardInWindow {
		return fmt.Sprintf("Worktree %s de %s abierto en una ventana aparte de %s.", r.Worktree, r.Workspace, r.Terminal)
	}
	return fmt.Sprintf("Worktree %s abierto en su pestaña de la ventana de %s.", r.Worktree, r.Workspace)
}

// WorktreeOpen abre el worktree en un tab de la ventana del workspace, o lo
// enfoca si ya está, sin tomar la exclusión: la toma `attach --worktree`
// dentro del tab (ADR-0046).
func WorktreeOpen(ctx context.Context, opts WorktreeOpenOptions) (WorktreeOpenResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (WorktreeOpenResult, error) {
		return worktreeOpenAt(ctx, catalogDir, localFile, opts, defaultLifecycleDeps(), local.FindKittySocket, os.Getenv)
	})
}

func worktreeOpenAt(ctx context.Context, catalogDir, localFile string, opts WorktreeOpenOptions, deps lifecycleDeps,
	findKittySocket func(dir, ws string) (string, bool), getenv func(string) string) (_ WorktreeOpenResult, err error) {
	defer func() { err = preferTransport(err) }()
	none := WorktreeOpenResult{}
	w, closeAll, err := connectWorktrees(ctx, catalogDir, localFile, opts.Workspace, deps, false)
	if err != nil {
		return none, err
	}
	defer closeAll()
	if _, ok := workspace.ReadyContainer(toWorkspaceContainers(w.containers), w.project); !ok {
		return none, NewError(CategoryGeneral, "workspace.not_running",
			fmt.Sprintf("el contenedor de %s no está en marcha y listo; ejecuta `yoby open %s` primero", w.id, w.id))
	}
	name, err := catalog.ParseID(opts.Name)
	notFound := NewError(CategoryGeneral, "worktree.not_found", fmt.Sprintf(
		"el worktree %q no existe en %s; créalo con `yoby worktree create %s %s`", opts.Name, w.id, w.id, opts.Name))
	if err != nil {
		return none, notFound
	}
	dirs, err := w.port.ListWorktreeDirs(w.root, w.id)
	if err != nil {
		return none, err
	}
	if !slices.ContainsFunc(dirs, func(d worktreeDir) bool { return d.Name == name.String() && d.IsDir }) {
		return none, notFound
	}
	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return none, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	choice, err := chooseTerminal(localCfg, deps.open)
	if err != nil {
		return none, err
	}
	yobyExec, err := deps.open.executable()
	if err != nil {
		return none, WrapError(CategoryGeneral, "terminal.launch_failed",
			fmt.Sprintf("no se pudo determinar la ruta del ejecutable yoby: %v", err), err)
	}
	res := WorktreeOpenResult{Workspace: w.id.String(), Worktree: name.String(), Terminal: string(choice.Name), Place: ForwardInWindow}
	p := terminal.PlanWorktreeLaunch(choice, w.id, name, yobyExec)
	if choice.Name == config.TerminalKitty {
		socket, ok := findKittySocket(terminal.KittySocketDir(getenv("XDG_RUNTIME_DIR")), w.id.String())
		if !ok {
			return none, NewError(CategoryGeneral, "worktree.no_window", fmt.Sprintf(
				"la ventana de %s no está abierta, o se abrió con una versión anterior de yoby: ábrela con `yoby open %s` (si está abierta, ciérrala antes) y vuelve a abrir el worktree", w.id, w.id))
		}
		p, res.Place = terminal.PlanWorktreeTab(choice, socket, w.id, name, yobyExec), ForwardInTab
	}
	if err := deps.open.hostApplier.Apply(ctx, p); err != nil {
		return none, WrapError(CategoryGeneral, "terminal.launch_failed", formatWorkspaceApplyError(err), err)
	}
	return res, nil
}
