package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// WorkspaceDeleteOptions agrupa los parámetros de
// `yoby workspace delete <ws> [--yes] [--discard-work <ws>]`.
type WorkspaceDeleteOptions struct {
	Workspace string
	Yes       bool
	// Discard dice si se pasó --discard-work, y DiscardWork, su valor.
	Discard     bool
	DiscardWork string
	// JSON dice si la salida es --json: entonces no se pregunta.
	JSON bool
	// Reviewed es la revisión que se mostró al confirmar en otra ventana: con
	// Yes y sin Discard, los datos de un servicio que no estaba ahí no se
	// borran.
	Reviewed *WorkspaceDeleteResult
}

// WorkspaceDeleteResult es la revisión de un workspace y si se borró.
type WorkspaceDeleteResult struct {
	Workspace string `json:"workspace"`
	Project   string `json:"project"`
	Target    string `json:"target"`
	// Container es el estado de su contenedor al revisar: running, stopped o
	// not_created.
	Container string `json:"container"`
	workspace.WorkReview
	// ServicesData son los servicios cuyos datos se borran: no cuentan como
	// trabajo en riesgo (ADR-0049).
	ServicesData []string `json:"services_data,omitempty"`
	// AtRisk dice si borrarlo pierde trabajo.
	AtRisk   bool     `json:"at_risk"`
	Deleted  bool     `json:"deleted"`
	Warnings []string `json:"warnings,omitempty"`
}

func (r WorkspaceDeleteResult) Text() string {
	if r.Deleted {
		text := fmt.Sprintf("Workspace %s borrado de %s: no quedan sus contenedores, su carpeta ni su registro en el catálogo.", r.Workspace, r.Target)
		for _, w := range r.Warnings {
			text += "\nAviso: " + w
		}
		return text
	}
	flags := "--yes"
	if r.AtRisk {
		flags += " --discard-work " + r.Workspace
	}
	return r.review() + fmt.Sprintf("No se borró nada: repite con %s para borrarlo.", flags)
}

// review describe lo que se borraría y lo que se perdería.
func (r WorkspaceDeleteResult) review() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Workspace %s (proyecto %s) en %s\n", r.Workspace, r.Project, r.Target)
	fmt.Fprintf(&b, "  Contenedor: %s\n", stateText[r.Container])
	var repos, ignored, risks []string
	laneRepos, worktreeRepos := map[string][]string{}, map[string][]string{}
	for _, c := range r.Checkouts {
		label := interaction.DisplayPath(c.Label())
		switch {
		case c.Lane != "":
			laneRepos[c.Lane] = append(laneRepos[c.Lane], interaction.DisplayPath(c.Repository))
		case c.Worktree != "":
			worktreeRepos[c.Worktree] = append(worktreeRepos[c.Worktree], interaction.DisplayPath(c.Repository))
		default:
			repos = append(repos, label)
		}
		if c.Ignored > 0 {
			ignored = append(ignored, fmt.Sprintf("%s: %d", label, c.Ignored))
		}
		for _, risk := range c.Risks() {
			risks = append(risks, label+": "+interaction.DisplayPath(risk))
		}
	}
	line := func(name string, items []string) {
		if len(items) > 0 {
			fmt.Fprintf(&b, "  %s: %s\n", name, strings.Join(items, ", "))
		}
	}
	line("Repositorios", repos)
	var lanes []string
	for _, l := range r.Lanes {
		text := interaction.DisplayPath(l)
		if in := laneRepos[l]; len(in) > 0 {
			text += " (" + strings.Join(in, ", ") + ")"
		}
		lanes = append(lanes, text)
	}
	line("Lanes", lanes)
	var worktrees []string
	for _, w := range r.Worktrees {
		text := interaction.DisplayPath(w)
		if in := worktreeRepos[w]; len(in) > 0 {
			text += " (" + strings.Join(in, ", ") + ")"
		}
		worktrees = append(worktrees, text)
	}
	line("Worktrees", worktrees)
	line("Entradas ignoradas por Git", ignored)
	var folders []string
	if r.Inbox > 0 {
		folders = append(folders, fmt.Sprintf("inbox/ (%d)", r.Inbox))
	}
	if r.Sandbox {
		folders = append(folders, "sandbox/")
	}
	if r.Services {
		folders = append(folders, "services/")
	}
	line("Carpetas con contenido", folders)
	line("Datos de sus servicios", r.ServicesData)
	if r.Leftover {
		b.WriteString("  Quedan restos de un borrado anterior que se cortó: también se borran\n")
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

// WorkspaceDelete borra un workspace: su contenedor y su red, su carpeta y su
// registro del catálogo. Antes revisa qué se perdería y pide la confirmación
// que corresponde (ADR-0033).
func WorkspaceDelete(ctx context.Context, opts WorkspaceDeleteOptions) (WorkspaceDeleteResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (WorkspaceDeleteResult, error) {
		return workspaceDeleteAt(ctx, catalogDir, localFile, opts, defaultLifecycleDeps())
	})
}

func workspaceDeleteAt(ctx context.Context, catalogDir, localFile string, opts WorkspaceDeleteOptions, deps lifecycleDeps) (_ WorkspaceDeleteResult, err error) {
	defer func() { err = preferTransport(err) }()
	none := WorkspaceDeleteResult{}
	if opts.Discard {
		if !opts.Yes {
			return none, NewError(CategoryUsage, "cli.usage", "--discard-work solo se puede usar con --yes")
		}
		if opts.DiscardWork != opts.Workspace {
			return none, NewError(CategoryUsage, "cli.usage",
				fmt.Sprintf("--discard-work tiene que repetir el nombre del workspace, %q", opts.Workspace))
		}
	}

	ws, resolved, err := findWorkspaceToDelete(ctx, catalogDir, localFile, opts.Workspace)
	if err != nil {
		return none, err
	}
	if err := checkGitIdentityIn(ctx, catalogDir); err != nil {
		return none, err
	}
	// La ficha, en este host, durante toda la parte exclusiva: una edición no
	// la reescribe mientras se revisa, se confirma o se borra (ADR-0042).
	unlockCard, err := acquireWorkspaceCardLock(ws.ID(), os.Getuid())
	if err != nil {
		return none, err
	}
	defer unlockCard()
	c, closeAll, err := connectWorkspace(ctx, deps, ws.ID(), resolved)
	if err != nil {
		return none, err
	}
	defer closeAll()
	// Bajo la exclusión: otro comando pudo borrarlo mientras tanto.
	if ws, _, err = findWorkspaceToDelete(ctx, catalogDir, localFile, opts.Workspace); err != nil {
		return none, err
	}
	if err := c.port.CheckWorkspacePaths(c.root, c.id); err != nil {
		if errors.Is(err, workspace.ErrWorkspaceLink) {
			return none, WrapError(CategoryGeneral, "workspace.symlink", err.Error(), err)
		}
		return none, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	containers, err := c.containers(ctx)
	if err != nil {
		return none, err
	}
	services, err := c.servicesState(ctx)
	if err != nil {
		return none, err
	}
	image, err := reviewImage(c, containers)
	if err != nil {
		return none, err
	}

	res := WorkspaceDeleteResult{ServicesData: services.WithData(), Workspace: c.id.String(), Project: ws.Project().String(), Target: ws.Target().String(), Container: containerState(containers)}
	cancelled := func(cause error) error {
		return WrapError(CategoryGeneral, "workspace.delete_cancelled", fmt.Sprintf("borrado cancelado: %s no cambió", c.id), cause)
	}
	review := func() error {
		if res.WorkReview, err = c.port.ReviewWork(ctx, c.root, c.id, image); err != nil {
			return err
		}
		res.AtRisk = res.WorkReview.AtRisk()
		return nil
	}
	if err := review(); err != nil {
		if ctx.Err() != nil {
			return none, cancelled(ctx.Err())
		}
		return none, err
	}

	decision := workspace.DecideDelete(res.AtRisk, workspace.DeleteMode{
		Interactive: !opts.JSON && deps.interactive(), Yes: opts.Yes, Discard: opts.Discard,
	})
	switch decision {
	case workspace.DeleteReport:
		return res, nil
	case workspace.DeleteRefuse:
		return none, NewError(CategoryGeneral, "workspace.unsaved_work", res.review()+fmt.Sprintf(
			"%s tiene trabajo que se perdería y no se borró. Para borrarlo igual, agrega --discard-work %s", c.id, c.id)).WithDetails(res)
	case workspace.DeleteAskYes:
		answer, err := askWithContext(ctx, deps.ask, res.review()+fmt.Sprintf("¿Borrar %s con todo su contenido? [s/N] ", c.id))
		if err != nil || !clipboard.IsYes(answer) {
			return none, cancelled(err)
		}
	case workspace.DeleteAskName:
		answer, err := askWithContext(ctx, deps.ask, res.review()+fmt.Sprintf("Para borrarlo igual, escribe el nombre del workspace (%s): ", c.id))
		if err != nil || answer != c.id.String() {
			return none, cancelled(err)
		}
	}
	if opts.Reviewed != nil && !opts.Discard {
		if extra := missingFrom(res.ServicesData, opts.Reviewed.ServicesData); len(extra) > 0 {
			return none, NewError(CategoryGeneral, "workspace.delete_changed", fmt.Sprintf(
				"%s cambió después de revisarlo: ahora también se perderían los datos de %s. No se borró nada; vuelve a pedirlo", c.id, strings.Join(extra, ", ")))
		}
	}
	if err := ctx.Err(); err != nil {
		return none, cancelled(err)
	}

	failed := func(err error) error {
		return WrapError(CategoryGeneral, "workspace.delete_failed", fmt.Sprintf(
			"no se pudo borrar %s: %s\nSigue en el catálogo: corrige la causa y repite `yoby workspace delete %s` para completarlo", c.id, formatWorkspaceApplyError(err), c.id), err)
	}
	// Se confirmó: primero se detiene, para que nadie escriba más.
	stop := stopPlan(containers)
	stopServices, _ := services.PlanStopServices(nil, nil)
	stop.Add(stopServices.Steps...)
	if len(stop.Steps) > 0 {
		if err := c.port.Apply(ctx, stop); err != nil {
			return none, failed(err)
		}
	}
	if !res.AtRisk {
		// Lo que se confirmó fue borrar algo a salvo: se comprueba otra vez.
		if err := review(); err != nil {
			if ctx.Err() != nil {
				return none, failed(ctx.Err())
			}
			return none, err
		}
		if res.AtRisk {
			if len(containers) > 0 {
				res.Container = WorkspaceStopped
			}
			return none, NewError(CategoryGeneral, "workspace.unsaved_work", res.review()+fmt.Sprintf(
				"%s cambió después de confirmar y no se borró nada: su contenedor queda apagado", c.id)).WithDetails(res)
		}
	}
	if err := c.port.Apply(ctx, targetDeletePlan(c, containers, services)); err != nil {
		return none, failed(err)
	}
	// Al final el catálogo: hasta acá, repetir el comando completa el borrado.
	if err := applyCatalogPlan(ctx, deps.open.hostApplier, catalogDeletePlan(catalogDir, c.id)); err != nil {
		if e, ok := AsError(err); ok {
			e.Message = fmt.Sprintf("se borraron el contenedor y la carpeta de %s, pero no se pudo registrar en el catálogo: %s\nRepite `yoby workspace delete %s` para completarlo", c.id, e.Message, c.id)
		}
		return none, err
	}
	res.Deleted = true
	// La última apertura es de este host: la de otro queda hasta que se lo
	// borre o se abra otro workspace con el mismo nombre.
	if err := deps.open.hostState.forgetOpened(c.id); err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("no se pudo quitar la última apertura de %s en este host: %v", c.id, err))
	}
	// La entrada de escritorio de su ventana, también de este host (ADR-0041).
	res.Warnings = append(res.Warnings, removeDesktopEntry(ctx, deps.open, c.id)...)
	// Y sus ventanas en este host, que ya no tienen workspace (ADR-0045).
	if _, warning := closeWorkspaceWindows(ctx, deps.open, c.id); warning != "" {
		res.Warnings = append(res.Warnings, warning)
	}
	return res, nil
}

// findWorkspaceToDelete busca el workspace en el catálogo y clasifica su
// target. Si su ficha no está en el disco pero sigue en el último commit, la
// toma de ahí: es un borrado que se cortó antes de registrarse.
func findWorkspaceToDelete(ctx context.Context, catalogDir, localFile, name string) (catalog.Workspace, target.Resolved, error) {
	fail := func(err error) (catalog.Workspace, target.Resolved, error) {
		return catalog.Workspace{}, target.Resolved{}, err
	}
	notFound := NewError(CategoryGeneral, "workspace.not_found", fmt.Sprintf("el workspace %q no existe en el catálogo", name))
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return fail(err)
	}
	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return fail(WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err))
	}
	if localCfg, err = catalog.ValidateLocalRefs(cat, localCfg); err != nil {
		return fail(WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err))
	}
	id, err := catalog.ParseID(name)
	if err != nil {
		return fail(notFound)
	}
	ws, ok := cat.Workspaces()[id]
	if !ok {
		data, found, err := local.CatalogFileAtHead(ctx, catalogDir, catalog.WorkspaceFile(id))
		if err != nil {
			return fail(WrapError(CategoryGeneral, "git.check_failed", fmt.Sprintf("no se pudo leer el último commit del catálogo: %v", err), err))
		}
		if !found {
			return fail(notFound)
		}
		if ws, err = catalog.ParseWorkspaceFile(id, data); err != nil {
			return fail(WrapError(CategoryCatalogInvalid, "catalog.invalid", fmt.Sprintf("la ficha de %s en el último commit del catálogo no es válida: %v", id, err), err))
		}
	}
	tgt, ok := cat.Targets()[ws.Target()]
	if !ok {
		return fail(NewError(CategoryGeneral, "target.not_found", fmt.Sprintf("el target %q de %s no existe en el catálogo", ws.Target(), id)))
	}
	resolved := target.Classify(tgt, localCfg)
	if resolved.Kind == target.KindUnreachable {
		return fail(NewError(CategoryGeneral, "target.unreachable", resolved.Reason))
	}
	return ws, resolved, nil
}

// reviewImage elige la imagen del contenedor de Git: la experiencia registrada
// del workspace o, sin un registro que sirva, la de su contenedor. Sin ninguna,
// "": los repositorios quedan como no revisados.
func reviewImage(c connectedWorkspace, containers []local.ContainerInfo) (string, error) {
	record, err := readStoredExperience(c.port, c.dir, c.id)
	if transport := findTransport(err); transport != nil {
		return "", transport
	}
	if err == nil && record.Current().ID() != "" {
		return record.Current().ID(), nil
	}
	if current := pickCurrentContainer(containers); current != nil {
		return current.ImageID, nil
	}
	return "", nil
}

// targetDeletePlan borra lo que hay en el target: el contenedor, los de los
// servicios con sus datos, la red y la carpeta, en ese orden, para que nadie
// escriba en ella (ADR-0033, ADR-0049).
func targetDeletePlan(c connectedWorkspace, containers []local.ContainerInfo, services workspace.ServicesState) plan.Plan {
	var p plan.Plan
	for _, info := range containers {
		p.Add(plan.ContainerRemoveStep{Container: info.ID})
	}
	p.Add(services.PlanDeleteServices().Steps...)
	p.Add(
		plan.NetworkRemoveStep{Project: c.project},
		plan.DiscardDirStep{Root: filepath.Join(c.root, "workspaces"), Name: c.id.String(), Aside: workspace.DeletingName(c.id)},
	)
	return p
}

// catalogDeletePlan quita la ficha del catálogo y lo registra en un commit. Si
// el commit falla, la ficha vuelve.
func catalogDeletePlan(catalogDir string, id catalog.ID) plan.Plan {
	rel := catalog.WorkspaceFile(id)
	var p plan.Plan
	p.Add(
		plan.RemoveStep{Path: filepath.Join(catalogDir, filepath.FromSlash(rel))},
		plan.GitCommitStep{Dir: catalogDir, Files: []string{rel}, Message: fmt.Sprintf("feat(catalog): borrar workspace %s", id)},
	)
	return p
}
