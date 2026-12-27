package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// TargetListOptions son los parámetros de `yoby target list`.
type TargetListOptions struct {
	// Labels deja solo los targets con algún workspace de un proyecto con una
	// de ellas; vacío son todos.
	Labels []string
}

// TargetListItem es un target del catálogo.
type TargetListItem struct {
	ID  string `json:"id"`
	SSH string `json:"ssh"`
	// Root es la raíz declarada, o la por defecto, sin expandir `~`.
	Root        string `json:"root"`
	ThisMachine bool   `json:"this_machine"`
	// Workspaces son los suyos; con un filtro, solo los que el filtro deja.
	Workspaces []string `json:"workspaces"`
}

// TargetListResult es el resultado de `yoby target list`.
type TargetListResult struct {
	Targets []TargetListItem `json:"targets"`
	filter  []string
}

func (r TargetListResult) Text() string {
	if len(r.Targets) == 0 && len(r.filter) > 0 {
		return fmt.Sprintf("Ningún target tiene workspaces con %s.", describeLabels(r.filter))
	}
	if len(r.Targets) == 0 {
		return "No hay targets en el catálogo."
	}
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "TARGET\tSSH\tRAÍZ\tWORKSPACES")
	for _, t := range r.Targets {
		id := t.ID
		if t.ThisMachine {
			id += " (esta máquina)"
		}
		ssh := t.SSH
		if ssh == "" {
			ssh = "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", id, ssh, t.Root, cell(t.Workspaces))
	}
	_ = w.Flush()
	return b.String()
}

// TargetList muestra los targets del catálogo, sin conectarse a ninguno.
func TargetList(opts TargetListOptions) (TargetListResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (TargetListResult, error) {
		return targetListAt(catalogDir, localFile, opts)
	})
}

func targetListAt(catalogDir, localFile string, opts TargetListOptions) (TargetListResult, error) {
	filter, err := parseProjectLabels(opts.Labels)
	if err != nil {
		return TargetListResult{}, err
	}
	cat, localCfg, err := loadCatalogAndLocal(catalogDir, localFile)
	if err != nil {
		return TargetListResult{}, hideFiltered(err, filter)
	}
	workspaces := map[catalog.ID][]string{}
	for id, ws := range cat.Workspaces() {
		if _, ok := matchLabels(cat.Projects()[ws.Project()], filter); ok {
			workspaces[ws.Target()] = append(workspaces[ws.Target()], id.String())
		}
	}
	res := TargetListResult{Targets: []TargetListItem{}, filter: idStrings(filter)}
	targets := cat.Targets()
	for _, id := range slices.SortedFunc(maps.Keys(targets), compareIDs) {
		in := workspaces[id]
		if len(filter) > 0 && len(in) == 0 {
			continue
		}
		t := targets[id]
		res.Targets = append(res.Targets, TargetListItem{
			ID: id.String(), SSH: t.SSH(), Root: t.Root(),
			ThisMachine: localCfg.ThisTarget == id.String(),
			Workspaces:  sortedOrEmpty(in),
		})
	}
	return res, nil
}

// loadCatalogAndLocal carga el catálogo válido y local.toml sin referencias
// huérfanas, con los errores del contrato de salida.
func loadCatalogAndLocal(catalogDir, localFile string) (catalog.Catalog, config.LocalConfig, error) {
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return catalog.Catalog{}, config.LocalConfig{}, err
	}
	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return catalog.Catalog{}, config.LocalConfig{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	if localCfg, err = catalog.ValidateLocalRefs(cat, localCfg); err != nil {
		return catalog.Catalog{}, config.LocalConfig{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	return cat, localCfg, nil
}

func compareIDs(a, b catalog.ID) int { return strings.Compare(a.String(), b.String()) }

// sortedOrEmpty ordena values; nunca es nil.
func sortedOrEmpty(values []string) []string {
	out := slices.Sorted(slices.Values(values))
	if out == nil {
		out = []string{}
	}
	return out
}

// TargetEditOptions son los parámetros de `yoby target edit <id>`.
type TargetEditOptions struct {
	ID string
	// SetSSH dice si se pidió --ssh; NoSSH quita el alias.
	SetSSH bool
	SSH    string
	NoSSH  bool
	// SetRoot dice si se pidió --root.
	SetRoot     bool
	Root        string
	ThisMachine bool
}

// TargetEditResult es el resultado de `yoby target edit`.
type TargetEditResult struct {
	ID          string `json:"id"`
	Path        string `json:"path"`
	SSH         string `json:"ssh"`
	Root        string `json:"root"`
	ThisMachine bool   `json:"this_machine"`
	Changed     bool   `json:"changed"`
	// PreviousRoot es la raíz que tenía, si cambió: yoby no la toca.
	PreviousRoot string `json:"previous_root,omitempty"`
}

func (r TargetEditResult) Text() string {
	if !r.Changed {
		return fmt.Sprintf("El target %s ya estaba así: no había nada que cambiar.", r.ID)
	}
	ssh := r.SSH
	if ssh == "" {
		ssh = "-"
	}
	text := fmt.Sprintf("Target %s actualizado en %s\n  SSH: %s\n  Raíz: %s", r.ID, r.Path, ssh, r.Root)
	if r.ThisMachine {
		text += "\n  Es esta máquina (this_target en local.toml)"
	}
	if r.PreviousRoot != "" {
		text += fmt.Sprintf("\nLa raíz anterior, %s en %s, queda como estaba: yoby no la toca.", r.PreviousRoot, r.ID)
	}
	return text
}

// TargetEdit cambia el alias SSH o la raíz de un target, o lo declara como la
// máquina actual (ADR-0040).
func TargetEdit(ctx context.Context, opts TargetEditOptions) (TargetEditResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (TargetEditResult, error) {
		return targetEditAt(ctx, catalogDir, localFile, opts, local.NewExecutor())
	})
}

func targetEditAt(ctx context.Context, catalogDir, localFile string, opts TargetEditOptions, applier planApplier) (TargetEditResult, error) {
	switch {
	case !opts.SetSSH && !opts.NoSSH && !opts.SetRoot && !opts.ThisMachine:
		return TargetEditResult{}, NewError(CategoryUsage, "cli.usage", "indica qué cambiar: --ssh, --no-ssh, --root o --this-machine")
	case opts.SetSSH && opts.NoSSH:
		return TargetEditResult{}, NewError(CategoryUsage, "cli.usage", "--ssh y --no-ssh no se pueden usar juntos")
	}
	cat, err := preflightCatalogMutation(ctx, catalogDir)
	if err != nil {
		return TargetEditResult{}, err
	}
	id, err := catalog.ParseID(opts.ID)
	tgt, exists := cat.Targets()[id]
	if err != nil || !exists {
		return TargetEditResult{}, NewError(CategoryGeneral, "target.not_found", fmt.Sprintf("el target %q no existe en el catálogo", opts.ID))
	}

	ssh, root := tgt.SSH(), tgt.Root()
	var edit catalog.TargetEdit
	switch {
	case opts.SetSSH:
		if opts.SSH == "" {
			return TargetEditResult{}, NewError(CategoryGeneral, "target.invalid", "el alias SSH no puede estar vacío: para quitarlo, usa --no-ssh").WithDetails(fieldDetails("ssh"))
		}
		if err := catalog.ValidateSSHAlias(opts.SSH); err != nil {
			return TargetEditResult{}, WrapError(CategoryGeneral, "target.invalid", err.Error(), err).WithDetails(fieldDetails("ssh"))
		}
		if opts.SSH != ssh {
			ssh, edit.SSH = opts.SSH, &opts.SSH
		}
	case opts.NoSSH && ssh != "":
		none := ""
		ssh, edit.SSH = "", &none
	}
	var previousRoot string
	if opts.SetRoot {
		if err := config.ValidateAbsOrHome(opts.Root); err != nil {
			return TargetEditResult{}, WrapError(CategoryGeneral, "target.invalid", err.Error(), err).WithDetails(fieldDetails("root"))
		}
		if in := targetWorkspaces(cat, id); len(in) > 0 {
			return TargetEditResult{}, NewError(CategoryGeneral, "target.in_use", fmt.Sprintf(
				"no se puede cambiar la raíz de %s: sus workspaces (%s) quedarían en la anterior", id, strings.Join(in, ", "))).
				WithDetails(map[string][]string{"workspaces": in})
		}
		if opts.Root != root {
			previousRoot, root, edit.Root = root, opts.Root, &opts.Root
		}
	}

	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return TargetEditResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	var localUpd *localFileUpdate
	if opts.ThisMachine {
		prev, err := readOptionalFile(localFile)
		if err != nil {
			return TargetEditResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
		}
		next, err := config.FormatDeclareThisTarget(prev, id.String(), orphanTarget(cat))
		if err != nil {
			return TargetEditResult{}, thisMachineError(err, localFile)
		}
		if !bytes.Equal(next, prev) {
			localUpd = &localFileUpdate{path: localFile, next: next}
		}
	}

	relPath := fmt.Sprintf("targets/%s.toml", id)
	path := filepath.Join(catalogDir, filepath.FromSlash(relPath))
	res := TargetEditResult{ID: id.String(), Path: path, SSH: ssh, Root: root,
		ThisMachine: opts.ThisMachine || localCfg.ThisTarget == id.String(), PreviousRoot: previousRoot}

	catalogChange := false
	var content []byte
	if opts.SetSSH || opts.NoSSH || opts.SetRoot {
		existing, err := os.ReadFile(path)
		if err != nil {
			return TargetEditResult{}, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
		}
		content, err = catalog.EditTargetTOML(existing, edit)
		if errors.Is(err, catalog.ErrEntityEditUnsupported) {
			return TargetEditResult{}, WrapError(CategoryGeneral, "target.edit_unsupported", fmt.Sprintf(
				"%s declara el alias o la raíz de una forma que yoby no sabe editar: ponlos en una sola línea, como `ssh = \"vps-1\"`, o edítalo a mano", path), err)
		}
		if err != nil {
			return TargetEditResult{}, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
		}
		// Lo pedido puede estar en el archivo y no en el último commit, si una
		// edición anterior se cortó: repetirla lo registra.
		catalogChange = !bytes.Equal(content, existing)
		if !catalogChange {
			if catalogChange, err = local.CatalogFileUncommitted(ctx, catalogDir, relPath); err != nil {
				return TargetEditResult{}, WrapError(CategoryGeneral, "git.check_failed", err.Error(), err)
			}
		}
	}

	switch {
	case catalogChange:
		err = applyEntityAndLocal(ctx, catalogDir, relPath, string(content), fmt.Sprintf("feat(catalog): editar target %s", id), localUpd, applier)
	case localUpd != nil:
		err = applyLocalOnly(ctx, *localUpd, applier)
	default:
		return res, nil
	}
	if err != nil {
		return TargetEditResult{}, err
	}
	res.Changed = true
	return res, nil
}

// thisMachineError traduce un error al declarar la máquina actual en
// local.toml.
func thisMachineError(err error, localFile string) error {
	var localErr *config.LocalConfigError
	switch {
	case errors.As(err, &localErr):
		return WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	case errors.Is(err, config.ErrLocalEditUnsupported):
		return WrapError(CategoryGeneral, "target.edit_unsupported", fmt.Sprintf(
			"%s declara this_target de una forma que yoby no sabe editar: edítalo a mano", localFile), err)
	}
	return WrapError(CategoryGeneral, "target.this_machine_conflict", err.Error(), err)
}

// targetWorkspaces son los workspaces del target, ordenados.
func targetWorkspaces(cat catalog.Catalog, id catalog.ID) []string {
	var out []string
	for wsID, ws := range cat.Workspaces() {
		if ws.Target() == id {
			out = append(out, wsID.String())
		}
	}
	return sortedOrEmpty(out)
}

// applyLocalOnly reemplaza local.toml de forma atómica, sin tocar el catálogo.
func applyLocalOnly(ctx context.Context, upd localFileUpdate, applier planApplier) error {
	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: filepath.Dir(upd.path)},
		plan.WriteFileStep{Path: upd.path, Content: string(upd.next), Perm: 0o600, Atomic: true},
	)
	if err := applier.Apply(ctx, p); err != nil {
		return WrapError(CategoryGeneral, "config.write_failed", err.Error(), err)
	}
	return nil
}

// TargetDeleteOptions son los parámetros de `yoby target delete <id>`.
type TargetDeleteOptions struct {
	ID string
}

// TargetRemains es lo que queda en la máquina de un target borrado: yoby no se
// conecta a ella para borrarlo (ADR-0040).
type TargetRemains struct {
	// Root es su raíz de yoby, sin expandir `~`.
	Root string `json:"root"`
	// Binaries es la carpeta de las copias del binario de yoby.
	Binaries string `json:"binaries"`
}

// TargetDeleteResult es el resultado de `yoby target delete`.
type TargetDeleteResult struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
	// ThisMachineCleared dice si se quitó this_target de local.toml.
	ThisMachineCleared bool          `json:"this_machine_cleared"`
	Remains            TargetRemains `json:"remains"`
}

func (r TargetDeleteResult) Text() string {
	text := fmt.Sprintf("Target %s borrado del catálogo.", r.ID)
	if r.ThisMachineCleared {
		text += "\nlocal.toml ya no lo declara como esta máquina."
	}
	return text + fmt.Sprintf("\nEn %s quedan, sin tocar, su raíz de yoby (%s) y la copia del binario (%s): bórralas a mano si ya no las usas.",
		r.ID, r.Remains.Root, r.Remains.Binaries)
}

// targetBinariesDir es donde yoby deja la copia de su binario en un target.
const targetBinariesDir = "~/.cache/yoby/bin/"

// TargetDelete quita un target sin workspaces del catálogo, y su this_target
// de local.toml, sin conectarse a él (ADR-0040).
func TargetDelete(ctx context.Context, opts TargetDeleteOptions) (TargetDeleteResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (TargetDeleteResult, error) {
		return targetDeleteAt(ctx, catalogDir, localFile, opts, local.NewExecutor())
	})
}

func targetDeleteAt(ctx context.Context, catalogDir, localFile string, opts TargetDeleteOptions, applier planApplier) (TargetDeleteResult, error) {
	cat, err := preflightCatalogMutation(ctx, catalogDir)
	if err != nil {
		return TargetDeleteResult{}, err
	}
	notFound := NewError(CategoryGeneral, "target.not_found", fmt.Sprintf("el target %q no existe en el catálogo", opts.ID))
	id, err := catalog.ParseID(opts.ID)
	if err != nil {
		return TargetDeleteResult{}, notFound
	}
	rel := catalog.TargetFile(id)
	tgt, ok := cat.Targets()[id]
	if !ok {
		// Un borrado cortado antes del commit dejó la ficha solo en el último
		// commit: repetirlo lo completa.
		data, found, err := deletedAtHead(ctx, catalogDir, rel)
		if err != nil {
			return TargetDeleteResult{}, err
		}
		if !found {
			return TargetDeleteResult{}, notFound
		}
		if tgt, err = catalog.ParseTargetFile(id, data); err != nil {
			return TargetDeleteResult{}, WrapError(CategoryCatalogInvalid, "catalog.invalid",
				fmt.Sprintf("la ficha de %s en el último commit del catálogo no es válida: %v", id, err), err)
		}
	}
	if in := targetWorkspaces(cat, id); len(in) > 0 {
		return TargetDeleteResult{}, NewError(CategoryGeneral, "target.in_use", fmt.Sprintf(
			"no se puede borrar %s: tiene workspaces (%s); bórralos antes con `yoby workspace delete`", id, strings.Join(in, ", "))).
			WithDetails(map[string][]string{"workspaces": in})
	}
	if err := checkDeleteCommittable(ctx, catalogDir, rel, id, "workspaces/"); err != nil {
		return TargetDeleteResult{}, err
	}

	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return TargetDeleteResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	res := TargetDeleteResult{ID: id.String(), Deleted: true, Remains: TargetRemains{Root: tgt.Root(), Binaries: targetBinariesDir}}
	var localPath, localContent string
	if localCfg.ThisTarget == id.String() {
		prev, err := readOptionalFile(localFile)
		if err != nil {
			return TargetDeleteResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
		}
		next, err := config.FormatRemoveThisTarget(prev)
		if err != nil {
			return TargetDeleteResult{}, thisMachineError(err, localFile)
		}
		localPath, localContent, res.ThisMachineCleared = localFile, string(next), true
	}

	p, err := catalog.PlanDeleteEntityAndLocal(catalogDir, rel, localPath, localContent, fmt.Sprintf("feat(catalog): borrar target %s", id))
	if err != nil {
		return TargetDeleteResult{}, WrapError(CategoryGeneral, "catalog.write_plan_failed", err.Error(), err)
	}
	if err := applyCatalogPlan(ctx, applier, p); err != nil {
		return TargetDeleteResult{}, err
	}
	return res, nil
}

// checkDeleteCommittable comprueba que el commit del borrado de rel quede como
// el catálogo que se validó: la ficha está en el último commit, y lo que la
// referencia (refs) no tiene cambios sin registrar, que el commit no
// incluiría (ADR-0040).
func checkDeleteCommittable(ctx context.Context, catalogDir, rel string, id catalog.ID, refs ...string) error {
	_, found, err := deletedAtHead(ctx, catalogDir, rel)
	if err != nil {
		return err
	}
	if !found {
		return NewError(CategoryGeneral, "catalog.uncommitted", fmt.Sprintf(
			"%s no está en el último commit del catálogo: regístralo con `git commit` antes de borrarlo con yoby, o bórralo a mano", rel))
	}
	dirty, err := local.CatalogPathsUncommitted(ctx, catalogDir, refs...)
	if err != nil {
		return WrapError(CategoryGeneral, "git.check_failed", err.Error(), err)
	}
	if dirty {
		return NewError(CategoryGeneral, "catalog.uncommitted", fmt.Sprintf(
			"hay cambios sin registrar en %s del catálogo: regístralos con `git commit` antes de borrar %s, para que el commit no deje referencias a %s",
			strings.Join(refs, " o "), id, id))
	}
	return nil
}

// deletedAtHead lee del último commit la ficha rel, que ya no está en el
// catálogo cargado.
func deletedAtHead(ctx context.Context, catalogDir, rel string) ([]byte, bool, error) {
	data, found, err := local.CatalogFileAtHead(ctx, catalogDir, rel)
	if err != nil {
		return nil, false, WrapError(CategoryGeneral, "git.check_failed", fmt.Sprintf("no se pudo leer el último commit del catálogo: %v", err), err)
	}
	return data, found, nil
}
