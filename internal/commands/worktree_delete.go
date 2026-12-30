package commands

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// WorktreeDeleteOptions son los parámetros de
// `yoby worktree delete <ws> <nombre> [--yes] [--discard-work <nombre>]`.
type WorktreeDeleteOptions struct {
	Workspace string
	Name      string
	Yes       bool
	// Discard dice si se pasó --discard-work, y DiscardWork, su valor.
	Discard     bool
	DiscardWork string
	// JSON dice si la salida es --json: entonces no se pregunta.
	JSON bool
}

// WorktreeDeleteResult es la revisión de un worktree y si se borró.
type WorktreeDeleteResult struct {
	Workspace string                   `json:"workspace"`
	Target    string                   `json:"target"`
	Worktree  string                   `json:"worktree"`
	Checkouts []workspace.CheckoutWork `json:"repositories"`
	AtRisk    bool                     `json:"at_risk"`
	Deleted   bool                     `json:"deleted"`
}

func (r WorktreeDeleteResult) Text() string {
	if r.Deleted {
		return fmt.Sprintf("Worktree %s borrado de %s: no quedan su carpeta, sus ramas %s ni su sesión.", r.Worktree, r.Workspace, r.Worktree)
	}
	flags := "--yes"
	if r.AtRisk {
		flags += " --discard-work " + r.Worktree
	}
	return r.review() + fmt.Sprintf("No se borró nada: repite con %s para borrarlo.", flags)
}

// review describe lo que se borraría y lo que se perdería.
func (r WorktreeDeleteResult) review() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Worktree %s de %s en %s\n", r.Worktree, r.Workspace, r.Target)
	var repos, ignored, risks []string
	for _, c := range r.Checkouts {
		name := interaction.DisplayPath(c.Repository)
		repos = append(repos, name)
		if c.Ignored > 0 {
			ignored = append(ignored, fmt.Sprintf("%s: %d", name, c.Ignored))
		}
		for _, risk := range c.Risks() {
			risks = append(risks, name+": "+interaction.DisplayPath(risk))
		}
	}
	if len(repos) > 0 {
		fmt.Fprintf(&b, "  Repositorios: %s\n", strings.Join(repos, ", "))
	}
	if len(ignored) > 0 {
		fmt.Fprintf(&b, "  Entradas ignoradas por Git: %s\n", strings.Join(ignored, ", "))
	}
	if len(risks) == 0 {
		b.WriteString("No hay trabajo en riesgo.\n")
		return b.String()
	}
	b.WriteString("Trabajo que se perdería:\n")
	for _, risk := range risks {
		fmt.Fprintf(&b, "  - %s\n", risk)
	}
	return b.String()
}

// WorktreeDelete borra un worktree: su sesión, sus checkouts, sus ramas
// marcadas y su carpeta. Antes comprueba que coincida con lo que creó yoby,
// revisa qué se perdería y pide la confirmación que corresponde (ADR-0046).
func WorktreeDelete(ctx context.Context, opts WorktreeDeleteOptions) (WorktreeDeleteResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (WorktreeDeleteResult, error) {
		return worktreeDeleteAt(ctx, catalogDir, localFile, opts, defaultLifecycleDeps())
	})
}

func worktreeDeleteAt(ctx context.Context, catalogDir, localFile string, opts WorktreeDeleteOptions, deps lifecycleDeps) (_ WorktreeDeleteResult, err error) {
	defer func() { err = preferTransport(err) }()
	none := WorktreeDeleteResult{}
	if opts.Discard {
		if !opts.Yes {
			return none, NewError(CategoryUsage, "cli.usage", "--discard-work solo se puede usar con --yes")
		}
		if opts.DiscardWork != opts.Name {
			return none, NewError(CategoryUsage, "cli.usage",
				fmt.Sprintf("--discard-work tiene que repetir el nombre del worktree, %q", opts.Name))
		}
	}
	w, closeAll, err := connectWorktrees(ctx, catalogDir, localFile, opts.Workspace, deps, true)
	if err != nil {
		return none, err
	}
	defer closeAll()
	notFound := NewError(CategoryGeneral, "worktree.not_found", fmt.Sprintf(
		"el worktree %q no existe en %s; `yoby worktree list %s` muestra los que hay", opts.Name, w.id, w.id))
	name, err := catalog.ParseID(opts.Name)
	if err != nil {
		return none, notFound
	}
	image, err := w.worktreeImage(ctx)
	if err != nil {
		return none, err
	}
	sess, err := w.openRelay(ctx, image, false)
	if err != nil {
		return none, err
	}
	defer sess.Close()
	rctx := sess.WithContext(ctx)
	relayFailed := func(err error) error {
		if errors.Is(err, local.ErrGitRelay) || errors.Is(err, local.ErrDockerUnavailable) {
			return mapWorktreeRelayError(sess.ClassifyError(ctx, err))
		}
		return err
	}

	res := WorktreeDeleteResult{Workspace: w.id.String(), Target: w.target, Worktree: name.String()}
	var in workspace.WorktreeDeleteInput
	// observe lee el worktree y revisa su trabajo; falla si ya no coincide.
	observe := func() error {
		if in, err = w.observeWorktreeDelete(rctx, name); err != nil {
			return relayFailed(err)
		}
		if !in.Found() {
			return notFound
		}
		if diverged := in.Diverged(); len(diverged) > 0 {
			return NewError(CategoryGeneral, "worktree.diverged", fmt.Sprintf(
				"el worktree %s de %s no coincide con lo que creó yoby y no se borró nada:\n  - %s",
				name, w.id, strings.Join(diverged, "\n  - ")))
		}
		if res.Checkouts, err = reviewWorktree(rctx, w.paths.wsDir, in); err != nil {
			return relayFailed(err)
		}
		res.AtRisk = slices.ContainsFunc(res.Checkouts, workspace.CheckoutWork.AtRisk)
		return nil
	}
	if err := observe(); err != nil {
		return none, err
	}

	cancelled := func(cause error) error {
		return WrapError(CategoryGeneral, "worktree.delete_cancelled", fmt.Sprintf("borrado cancelado: el worktree %s no cambió", name), cause)
	}
	switch workspace.DecideDelete(res.AtRisk, workspace.DeleteMode{
		Interactive: !opts.JSON && deps.interactive(), Yes: opts.Yes, Discard: opts.Discard,
	}) {
	case workspace.DeleteReport:
		return res, nil
	case workspace.DeleteRefuse:
		return none, NewError(CategoryGeneral, "worktree.unsaved_work", res.review()+fmt.Sprintf(
			"El worktree %s tiene trabajo que se perdería y no se borró. Para borrarlo igual, agrega --discard-work %s", name, name)).WithDetails(res)
	case workspace.DeleteAskYes:
		answer, err := askWithContext(ctx, deps.ask, res.review()+fmt.Sprintf("¿Borrar el worktree %s con todo su contenido? [s/N] ", name))
		if err != nil || !clipboard.IsYes(answer) {
			return none, cancelled(err)
		}
	case workspace.DeleteAskName:
		answer, err := askWithContext(ctx, deps.ask, res.review()+fmt.Sprintf("Para borrarlo igual, escribe el nombre del worktree (%s): ", name))
		if err != nil || answer != name.String() {
			return none, cancelled(err)
		}
	}
	if err := ctx.Err(); err != nil {
		return none, cancelled(err)
	}

	failed := func(err error) error {
		return WrapError(CategoryGeneral, "worktree.delete_failed", fmt.Sprintf(
			"no se pudo borrar el worktree %s: %s\nCorrige la causa y repite `yoby worktree delete %s %s` para completarlo",
			name, formatWorkspaceApplyError(relayFailed(err)), w.id, name), err)
	}
	// Se confirmó: primero la sesión, para que nadie escriba más.
	if err := w.endWorktreeSession(ctx, name); err != nil {
		return none, err
	}
	force := res.AtRisk
	if !res.AtRisk {
		// Lo que se confirmó fue borrar algo a salvo: se comprueba otra vez.
		if err := observe(); err != nil {
			return none, err
		}
		if res.AtRisk {
			return none, NewError(CategoryGeneral, "worktree.unsaved_work", res.review()+fmt.Sprintf(
				"El worktree %s cambió después de confirmar y no se borró nada: su sesión quedó cerrada", name)).WithDetails(res)
		}
	}
	p := workspace.PlanWorktreeDelete(in, force)
	if err := deps.gitApplier().Apply(rctx, p.Checkouts); err != nil {
		return none, failed(err)
	}
	if err := w.port.Apply(ctx, p.Leftovers); err != nil {
		return none, failed(err)
	}
	if err := deps.gitApplier().Apply(rctx, p.Branches); err != nil {
		return none, failed(err)
	}
	if err := w.port.Apply(ctx, p.Dir); err != nil {
		return none, failed(err)
	}
	res.Deleted = true
	return res, nil
}

// observeWorktreeDelete lee, por el relevo, lo que queda del worktree name en
// worktrees/ y en cada repositorio del proyecto.
func (w worktreeConn) observeWorktreeDelete(ctx context.Context, name catalog.ID) (workspace.WorktreeDeleteInput, error) {
	in := workspace.WorktreeDeleteInput{Name: name, RootDir: w.root, WorkspaceDir: w.paths.wsDir}
	dirs, err := w.port.ListWorktreeDirs(w.root, w.id)
	if err != nil {
		return in, err
	}
	for _, d := range dirs {
		if d.Name == name.String() {
			in.Dir = &workspace.WorktreeDirEntry{Name: d.Name, IsDir: d.IsDir, Entries: d.Entries}
		}
	}
	dir := workspace.WorktreeDir(w.paths.wsDir, name)
	for _, decl := range w.proj.Repositories() {
		r := workspace.WorktreeDeleteRepo{Name: decl.Name(), RepoDir: filepath.Join(w.paths.reposDir, decl.Name())}
		checkout := filepath.Join(dir, decl.Name())
		r.DirExists = in.Dir != nil && slices.Contains(in.Dir.Entries, decl.Name())
		cloned, err := local.GitPathExists(ctx, filepath.Join(r.RepoDir, ".git"))
		if err != nil {
			return in, worktreeGitError(err, "no se pudo observar "+decl.Name())
		}
		if !cloned {
			in.Repos = append(in.Repos, r)
			continue
		}
		mark, _, err := local.GitReadWorktreeMark(ctx, r.RepoDir, name.String())
		if err != nil {
			return in, worktreeGitError(err, "no se pudo leer la marca de "+decl.Name())
		}
		oid, exists, err := local.GitLookupRef(ctx, r.RepoDir, "refs/heads/"+name.String())
		if err != nil {
			return in, worktreeGitError(err, "no se pudo leer la rama de "+decl.Name())
		}
		wts, err := local.GitListWorktrees(ctx, r.RepoDir)
		if err != nil {
			return in, worktreeGitError(err, "no se pudieron leer los worktrees de "+decl.Name())
		}
		r.Cloned, r.Marked = true, mark == name.String()
		if exists {
			r.BranchOID = oid
		}
		for _, wt := range wts {
			p := filepath.Clean(wt.Path)
			if host, _, ok := workspace.HostCheckoutPath(wt.Path, w.paths.reposDir, w.paths.lanesDir, w.paths.worktreesDir); ok {
				p = host
			}
			switch {
			case p == checkout:
				r.Registered = &workspace.WorktreeRegistration{Path: p, Branch: wt.ShortBranch(), Incomplete: wt.Prunable || (wt.Locked && wt.LockedReason == "initializing")}
			case wt.ShortBranch() == name.String():
				r.Elsewhere = p
			}
		}
		in.Repos = append(in.Repos, r)
	}
	return in, nil
}

// reviewWorktree revisa por el relevo el trabajo en riesgo del worktree:
// cambios, operaciones a medias e ignorados de cada checkout, el contenido de
// los restos y los commits que solo tiene su rama. Los stashes son del
// repositorio y no cuentan (ADR-0046). Solo falla si falla el relevo.
func reviewWorktree(ctx context.Context, wsDir string, in workspace.WorktreeDeleteInput) ([]workspace.CheckoutWork, error) {
	name := in.Name.String()
	out := []workspace.CheckoutWork{}
	for _, r := range in.Repos {
		// Lo que apartó un borrado cortado también se borra: su contenido se
		// revisa como el de un resto, porque el contenedor puede escribir ahí.
		aside := in.Dir != nil && slices.Contains(in.Dir.Entries, ".deleting-"+r.Name)
		if !r.DirExists && !aside && r.Registered == nil && !(r.Marked && r.BranchOID != "") {
			continue
		}
		c := workspace.CheckoutWork{Repository: r.Name, Worktree: name, Path: path.Join("worktrees", name, r.Name), Branch: name, Unpushed: []workspace.UnpushedWork{}}
		dir := workspace.WorktreeRepoDir(wsDir, in.Name, r.Name)
		note := func(err error) error {
			switch {
			case err == nil:
				return nil
			case ctx.Err() != nil, errors.Is(err, local.ErrGitRelay), errors.Is(err, local.ErrDockerUnavailable), errors.Is(err, local.ErrGitMissingRunner):
				return err
			case c.Unreviewed == "":
				c.Unreviewed = unreviewedReason(err)
			}
			return nil
		}
		switch {
		case r.DirExists && r.Registered != nil && !r.Registered.Incomplete:
			co, err := local.GitReviewCheckout(ctx, dir)
			c.Changes, c.Hidden, c.Ignored = co.Changes, co.Hidden, co.Ignored
			if err := note(err); err != nil {
				return nil, err
			}
			ops, err := local.GitInProgressOps(ctx, dir)
			c.InProgress = ops
			if err := note(err); err != nil {
				return nil, err
			}
		case r.DirExists:
			has, err := local.GitDirHasEntries(ctx, dir)
			if err := note(err); err != nil {
				return nil, err
			}
			if has && c.Unreviewed == "" {
				c.Unreviewed = "checkout incompleto: su contenido se borra"
			}
		}
		if aside {
			has, err := local.GitDirHasEntries(ctx, workspace.WorktreeRepoDir(wsDir, in.Name, ".deleting-"+r.Name))
			if err := note(err); err != nil {
				return nil, err
			}
			if has && c.Unreviewed == "" {
				c.Unreviewed = "carpeta apartada por un borrado cortado: su contenido se borra"
			}
		}
		if r.Marked && r.BranchOID != "" {
			n, err := local.GitCountOnlyOnBranch(ctx, r.RepoDir, name)
			if err := note(err); err != nil {
				return nil, err
			}
			if n > 0 {
				c.Unpushed = append(c.Unpushed, workspace.UnpushedWork{Branch: name, Commits: n})
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// endWorktreeSession termina la sesión del worktree, si el contenedor está en
// marcha, espera a que haya terminado y quita su referencia.
func (w worktreeConn) endWorktreeSession(ctx context.Context, name catalog.ID) error {
	var container string
	for _, c := range w.containers {
		if c.Running {
			container = c.ID
			break
		}
	}
	if container == "" {
		return nil
	}
	s := workspace.WorktreeSession(w.proj, name)
	label := "del worktree " + name.String()
	failed := func(err error, msg string) error {
		if errors.Is(err, local.ErrDockerUnavailable) {
			return WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
		}
		if cut := findTransport(err); cut != nil {
			return cut
		}
		if err != nil {
			msg += ": " + err.Error()
		}
		return WrapError(CategoryGeneral, "worktree.session_failed", msg+"; no se borró nada", err)
	}
	sock, state, _, err := observePrivateSession(ctx, w.port.DockerExec, container, s, label)
	if err != nil {
		return failed(err, "no se pudo observar la sesión "+label)
	}
	if state == workspace.SessionAlive {
		if err := w.port.Apply(ctx, s.PlanKill(container, sock)); err != nil {
			return failed(err, "no se pudo terminar la sesión "+label)
		}
		deadline := time.Now().Add(worktreeSessionWait)
		for {
			_, state, _, err = observePrivateSession(ctx, w.port.DockerExec, container, s, label)
			if err != nil {
				return failed(err, "no se pudo observar la sesión "+label)
			}
			if state != workspace.SessionAlive {
				break
			}
			if time.Now().After(deadline) {
				return failed(nil, "la sesión "+label+" no terminó")
			}
			select {
			case <-ctx.Done():
				return failed(ctx.Err(), "se canceló la espera de la sesión "+label)
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	if state == workspace.SessionExited {
		if err := w.port.Apply(ctx, s.PlanDelete(container, sock)); err != nil {
			return failed(err, "no se pudo limpiar la sesión terminada "+label)
		}
	}
	if sock != "" {
		if err := w.port.Apply(ctx, s.PlanClearRef(container, sock)); err != nil {
			return failed(err, "no se pudo quitar la referencia de la sesión "+label)
		}
	}
	return nil
}

// worktreeSessionWait es cuánto se espera a que termine la sesión de un
// worktree antes de borrarlo.
const worktreeSessionWait = 10 * time.Second
