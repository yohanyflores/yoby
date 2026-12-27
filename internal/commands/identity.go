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
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// IdentityListOptions son los parámetros de `yoby identity list`.
type IdentityListOptions struct {
	// Labels deja solo las identidades que permite un proyecto con una de
	// ellas; vacío son todas.
	Labels []string
}

// IdentityKey es una llave que local.toml declara para una identidad en esta
// máquina.
type IdentityKey struct {
	// Path es la ruta tal como la declara local.toml.
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
}

// IdentityListItem es una identidad del catálogo.
type IdentityListItem struct {
	ID  string              `json:"id"`
	Git *GitIdentitySummary `json:"git,omitempty"`
	// Keys son las de esta máquina, en local.toml.
	Keys []IdentityKey `json:"keys"`
	// Projects son los que la permiten; Workspaces, los que la usan. Con un
	// filtro, solo los que el filtro deja.
	Projects   []string `json:"projects"`
	Workspaces []string `json:"workspaces"`
}

// IdentityListResult es el resultado de `yoby identity list`.
type IdentityListResult struct {
	Identities []IdentityListItem `json:"identities"`
	filter     []string
}

func (r IdentityListResult) Text() string {
	if len(r.Identities) == 0 && len(r.filter) > 0 {
		return fmt.Sprintf("Ningún proyecto con %s permite una identidad.", describeLabels(r.filter))
	}
	if len(r.Identities) == 0 {
		return "No hay identidades en el catálogo."
	}
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "IDENTIDAD\tGIT\tLLAVES\tPROYECTOS\tWORKSPACES")
	for _, i := range r.Identities {
		git := "-"
		if i.Git != nil {
			git = fmt.Sprintf("%s <%s>", i.Git.Name, i.Git.Email)
		}
		keys := make([]string, len(i.Keys))
		for k, key := range i.Keys {
			keys[k] = key.Path
			if !key.Exists {
				keys[k] += " (falta)"
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", i.ID, git, cell(keys), cell(i.Projects), cell(i.Workspaces))
	}
	_ = w.Flush()
	return b.String()
}

// IdentityList muestra las identidades del catálogo, sin conectarse a ningún
// target.
func IdentityList(opts IdentityListOptions) (IdentityListResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (IdentityListResult, error) {
		return identityListAt(catalogDir, localFile, opts)
	})
}

func identityListAt(catalogDir, localFile string, opts IdentityListOptions) (IdentityListResult, error) {
	filter, err := parseProjectLabels(opts.Labels)
	if err != nil {
		return IdentityListResult{}, err
	}
	cat, localCfg, err := loadCatalogAndLocal(catalogDir, localFile)
	if err != nil {
		return IdentityListResult{}, hideFiltered(err, filter)
	}
	home, _ := os.UserHomeDir()

	projects := map[catalog.ID][]string{}
	shown := map[catalog.ID]bool{}
	for pid, p := range cat.Projects() {
		if _, ok := matchLabels(p, filter); !ok {
			continue
		}
		shown[pid] = true
		for _, id := range p.Identities() {
			projects[id] = append(projects[id], pid.String())
		}
	}
	workspaces := map[catalog.ID][]string{}
	for wsID, ws := range cat.Workspaces() {
		if shown[ws.Project()] {
			workspaces[ws.Identity()] = append(workspaces[ws.Identity()], wsID.String())
		}
	}

	res := IdentityListResult{Identities: []IdentityListItem{}, filter: idStrings(filter)}
	identities := cat.Identities()
	for _, id := range slices.SortedFunc(maps.Keys(identities), compareIDs) {
		if len(filter) > 0 && len(projects[id]) == 0 {
			continue
		}
		item := IdentityListItem{
			ID: id.String(), Keys: []IdentityKey{},
			Projects: slices.Compact(sortedOrEmpty(projects[id])), Workspaces: sortedOrEmpty(workspaces[id]),
		}
		if g, ok := identities[id].Git(); ok {
			item.Git = &GitIdentitySummary{Name: g.Name(), Email: g.Email()}
		}
		for _, key := range localCfg.Identities[id.String()].Keys {
			item.Keys = append(item.Keys, IdentityKey{Path: key, Exists: keyExists(key, home)})
		}
		res.Identities = append(res.Identities, item)
	}
	return res, nil
}

// keyExists dice si la llave declarada en local.toml es un archivo de esta
// máquina.
func keyExists(key, home string) bool {
	if home == "" && strings.HasPrefix(key, "~/") {
		return false
	}
	info, err := os.Stat(config.ExpandHome(key, home))
	return err == nil && !info.IsDir()
}

// IdentityEditOptions son los parámetros de `yoby identity edit <id>`.
type IdentityEditOptions struct {
	ID string
	// GitName y GitEmail, si se piden, van juntos; NoGit quita [git].
	GitName  *string
	GitEmail *string
	NoGit    bool
	// Keys reemplaza las llaves de esta máquina; NoKeys las quita.
	Keys   []string
	NoKeys bool
}

// IdentityEditResult es el resultado de `yoby identity edit`.
type IdentityEditResult struct {
	ID   string              `json:"id"`
	Path string              `json:"path"`
	Git  *GitIdentitySummary `json:"git,omitempty"`
	// Keys son las de esta máquina después del cambio.
	Keys []string `json:"keys"`
	// GitChanged y KeysChanged dicen qué cambió.
	GitChanged  bool `json:"git_changed"`
	KeysChanged bool `json:"keys_changed"`
	// Notices son los avisos del resultado: cuándo se aplica lo que cambió.
	Notices []string `json:"notices,omitempty"`
}

func identityGitNotice() string {
	return "La identidad de git se aplica desde el próximo `yoby open` de cada workspace."
}

func identityKeysNotice(id string) string {
	return fmt.Sprintf("Las llaves nuevas se usan desde que el agente del perfil vuelve a arrancar: al cerrar todas las ventanas que usan %s.", id)
}

func (r IdentityEditResult) Text() string {
	if !r.GitChanged && !r.KeysChanged {
		return fmt.Sprintf("La identidad %s ya estaba así: no había nada que cambiar.", r.ID)
	}
	text := fmt.Sprintf("Identidad %s actualizada.", r.ID)
	gitNotice, keysNotice := identityGitNotice(), identityKeysNotice(r.ID)
	if r.GitChanged {
		git := "ninguna"
		if r.Git != nil {
			git = fmt.Sprintf("%s <%s>", r.Git.Name, r.Git.Email)
		}
		text += fmt.Sprintf("\n  Git: %s (en %s)", git, r.Path)
		if slices.Contains(r.Notices, gitNotice) {
			text += "\n" + gitNotice
		}
	}
	if r.KeysChanged {
		text += fmt.Sprintf("\n  Llaves en esta máquina: %s (en local.toml)", cell(r.Keys))
		if slices.Contains(r.Notices, keysNotice) {
			text += "\n" + keysNotice
		}
	}
	return text
}

// IdentityEdit cambia la identidad de git de un perfil, en el catálogo, o sus
// llaves en esta máquina, en local.toml (ADR-0040).
func IdentityEdit(ctx context.Context, opts IdentityEditOptions) (IdentityEditResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (IdentityEditResult, error) {
		return identityEditAt(ctx, catalogDir, localFile, opts, local.NewExecutor())
	})
}

func identityEditAt(ctx context.Context, catalogDir, localFile string, opts IdentityEditOptions, applier planApplier) (IdentityEditResult, error) {
	setGit := opts.GitName != nil || opts.GitEmail != nil
	usage := func(msg string) (IdentityEditResult, error) {
		return IdentityEditResult{}, NewError(CategoryUsage, "cli.usage", msg)
	}
	switch {
	case !setGit && !opts.NoGit && len(opts.Keys) == 0 && !opts.NoKeys:
		return usage("indica qué cambiar: --git-name y --git-email, --no-git, --key o --no-keys")
	case opts.GitName != nil && opts.GitEmail == nil:
		return usage("--git-name va con --git-email: indica los dos")
	case opts.GitEmail != nil && opts.GitName == nil:
		return usage("--git-email va con --git-name: indica los dos")
	case setGit && opts.NoGit:
		return usage("--git-name y --git-email no se pueden usar con --no-git")
	case len(opts.Keys) > 0 && opts.NoKeys:
		return usage("--key y --no-keys no se pueden usar juntos")
	}
	cat, err := preflightCatalogMutation(ctx, catalogDir)
	if err != nil {
		return IdentityEditResult{}, err
	}
	id, err := catalog.ParseID(opts.ID)
	identity, exists := cat.Identities()[id]
	if err != nil || !exists {
		return IdentityEditResult{}, NewError(CategoryGeneral, "identity.not_found", fmt.Sprintf("la identidad %q no existe en el catálogo", opts.ID))
	}

	rel := catalog.IdentityFile(id)
	path := filepath.Join(catalogDir, filepath.FromSlash(rel))
	res := IdentityEditResult{ID: id.String(), Path: path}
	if g, ok := identity.Git(); ok {
		res.Git = &GitIdentitySummary{Name: g.Name(), Email: g.Email()}
	}

	var content []byte
	if setGit || opts.NoGit {
		var git *catalog.GitIdentity
		if setGit {
			parsed, err := catalog.ParseGitIdentity(*opts.GitName, *opts.GitEmail)
			if err != nil {
				return IdentityEditResult{}, WrapError(CategoryGeneral, "identity.invalid", err.Error(), err).WithDetails(fieldDetails("git"))
			}
			git = &parsed
		}
		existing, err := os.ReadFile(path)
		if err != nil {
			return IdentityEditResult{}, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
		}
		content, err = catalog.EditIdentityGitTOML(existing, git)
		if errors.Is(err, catalog.ErrEntityEditUnsupported) {
			return IdentityEditResult{}, WrapError(CategoryGeneral, "identity.edit_unsupported", fmt.Sprintf(
				"%s declara la identidad de git de una forma que yoby no sabe editar: usa una tabla [git] con name y email, o edítalo a mano", path), err)
		}
		if err != nil {
			return IdentityEditResult{}, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
		}
		// Una edición cortada antes del commit se completa al repetirla.
		res.GitChanged = !bytes.Equal(content, existing)
		if !res.GitChanged {
			if res.GitChanged, err = local.CatalogFileUncommitted(ctx, catalogDir, rel); err != nil {
				return IdentityEditResult{}, WrapError(CategoryGeneral, "git.check_failed", err.Error(), err)
			}
		}
		res.Git = nil
		if git != nil {
			res.Git = &GitIdentitySummary{Name: git.Name(), Email: git.Email()}
		}
	}

	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return IdentityEditResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	res.Keys = slices.Clone(localCfg.Identities[id.String()].Keys)
	var localUpd *localFileUpdate
	if len(opts.Keys) > 0 || opts.NoKeys {
		if err := validateIdentityKeys(opts.Keys); err != nil {
			return IdentityEditResult{}, err
		}
		prev, err := readOptionalFile(localFile)
		if err != nil {
			return IdentityEditResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
		}
		var next []byte
		if opts.NoKeys {
			next, err = config.FormatRemoveIdentity(prev, id.String())
		} else {
			next, err = config.FormatSetIdentityKeys(prev, id.String(), opts.Keys)
		}
		var localErr *config.LocalConfigError
		switch {
		case errors.As(err, &localErr):
			return IdentityEditResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
		case errors.Is(err, config.ErrLocalEditUnsupported):
			return IdentityEditResult{}, WrapError(CategoryGeneral, "identity.edit_unsupported", fmt.Sprintf(
				"%s declara las llaves de %s de una forma que yoby no sabe editar: edítalo a mano", localFile, id), err)
		case err != nil:
			return IdentityEditResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
		}
		if !bytes.Equal(next, prev) {
			localUpd = &localFileUpdate{path: localFile, next: next}
			res.KeysChanged = true
		}
		res.Keys = slices.Clone(opts.Keys)
	}
	if res.Keys == nil {
		res.Keys = []string{}
	}

	switch {
	case res.GitChanged:
		err = applyEntityAndLocal(ctx, catalogDir, rel, string(content), fmt.Sprintf("feat(catalog): editar identidad %s", id), localUpd, applier)
	case localUpd != nil:
		err = applyLocalOnly(ctx, *localUpd, applier)
	}
	if err != nil {
		return IdentityEditResult{}, err
	}
	if res.GitChanged {
		res.Notices = append(res.Notices, identityGitNotice())
	}
	if res.KeysChanged {
		res.Notices = append(res.Notices, identityKeysNotice(res.ID))
	}
	return res, nil
}

// IdentityDeleteOptions son los parámetros de `yoby identity delete <id>`.
type IdentityDeleteOptions struct {
	ID string
}

// IdentityTargetRemains son las carpetas de una identidad borrada que pueden
// quedar en la raíz de un target.
type IdentityTargetRemains struct {
	Target string `json:"target"`
	// Dirs son rutas dentro de la raíz del target, sin expandir `~`.
	Dirs []string `json:"dirs"`
}

// IdentityDeleteResult es el resultado de `yoby identity delete`.
type IdentityDeleteResult struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
	// RemovedKeys son las llaves que se quitaron de local.toml; los archivos
	// siguen en esta máquina.
	RemovedKeys []string                `json:"removed_keys"`
	Remains     []IdentityTargetRemains `json:"remains"`
	// Notices son los avisos del resultado: la reutilización de las carpetas
	// que quedan, si hay.
	Notices []string `json:"notices,omitempty"`
}

func identityReuseNotice(id string) string {
	return fmt.Sprintf("Una identidad nueva que se llame %s volvería a usarlas.", id)
}

func (r IdentityDeleteResult) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Identidad %s borrada del catálogo.", r.ID)
	if len(r.RemovedKeys) > 0 {
		fmt.Fprintf(&b, "\nSe quitaron de local.toml sus llaves, que siguen en esta máquina: %s.", strings.Join(r.RemovedKeys, ", "))
	}
	if len(r.Remains) > 0 {
		b.WriteString("\nEn cada target pueden quedar sus carpetas; bórralas a mano si ya no las usas:")
		for _, t := range r.Remains {
			fmt.Fprintf(&b, "\n  %s: %s", t.Target, strings.Join(t.Dirs, ", "))
		}
	}
	for _, n := range r.Notices {
		b.WriteString("\n" + n)
	}
	return b.String()
}

// IdentityDelete quita del catálogo una identidad que nada usa, y sus llaves
// de local.toml, sin conectarse a ningún target (ADR-0040).
func IdentityDelete(ctx context.Context, opts IdentityDeleteOptions) (IdentityDeleteResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (IdentityDeleteResult, error) {
		return identityDeleteAt(ctx, catalogDir, localFile, opts, local.NewExecutor())
	})
}

func identityDeleteAt(ctx context.Context, catalogDir, localFile string, opts IdentityDeleteOptions, applier planApplier) (IdentityDeleteResult, error) {
	cat, err := preflightCatalogMutation(ctx, catalogDir)
	if err != nil {
		return IdentityDeleteResult{}, err
	}
	notFound := NewError(CategoryGeneral, "identity.not_found", fmt.Sprintf("la identidad %q no existe en el catálogo", opts.ID))
	id, err := catalog.ParseID(opts.ID)
	if err != nil {
		return IdentityDeleteResult{}, notFound
	}
	rel := catalog.IdentityFile(id)
	if _, ok := cat.Identities()[id]; !ok {
		// Un borrado cortado antes del commit dejó la ficha solo en el último
		// commit: repetirlo lo completa.
		_, found, err := deletedAtHead(ctx, catalogDir, rel)
		if err != nil {
			return IdentityDeleteResult{}, err
		}
		if !found {
			return IdentityDeleteResult{}, notFound
		}
	}

	var projects, workspaces []string
	for pid, p := range cat.Projects() {
		if p.AllowsIdentity(id) {
			projects = append(projects, pid.String())
		}
	}
	for wsID, ws := range cat.Workspaces() {
		if ws.Identity() == id {
			workspaces = append(workspaces, wsID.String())
		}
	}
	if len(projects) > 0 || len(workspaces) > 0 {
		projects, workspaces = sortedOrEmpty(projects), sortedOrEmpty(workspaces)
		var uses, todo []string
		if len(projects) > 0 {
			uses = append(uses, "la permiten los proyectos "+strings.Join(projects, ", "))
			todo = append(todo, "quítala de esos proyectos")
		}
		if len(workspaces) > 0 {
			uses = append(uses, "la usan los workspaces "+strings.Join(workspaces, ", "))
			todo = append(todo, "borra esos workspaces")
		}
		return IdentityDeleteResult{}, NewError(CategoryGeneral, "identity.in_use", fmt.Sprintf(
			"no se puede borrar %s: %s; %s antes", id, strings.Join(uses, " y "), strings.Join(todo, " y "))).
			WithDetails(map[string][]string{"projects": projects, "workspaces": workspaces})
	}
	if err := checkDeleteCommittable(ctx, catalogDir, rel, id, "projects/", "workspaces/"); err != nil {
		return IdentityDeleteResult{}, err
	}

	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return IdentityDeleteResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	res := IdentityDeleteResult{ID: id.String(), Deleted: true, RemovedKeys: []string{}, Remains: []IdentityTargetRemains{}}
	var localPath, localContent string
	if entry, ok := localCfg.Identities[id.String()]; ok {
		prev, err := readOptionalFile(localFile)
		if err != nil {
			return IdentityDeleteResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
		}
		next, err := config.FormatRemoveIdentity(prev, id.String())
		if err != nil {
			var localErr *config.LocalConfigError
			if errors.As(err, &localErr) {
				return IdentityDeleteResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
			}
			return IdentityDeleteResult{}, WrapError(CategoryGeneral, "identity.edit_unsupported", fmt.Sprintf(
				"%s declara las llaves de %s de una forma que yoby no sabe editar: edítalo a mano", localFile, id), err)
		}
		localPath, localContent = localFile, string(next)
		res.RemovedKeys = slices.Clone(entry.Keys)
	}
	targets := cat.Targets()
	for _, tid := range slices.SortedFunc(maps.Keys(targets), compareIDs) {
		root := strings.TrimSuffix(targets[tid].Root(), "/")
		var dirs []string
		for _, dir := range []string{"identities", "identity-home", "agent-accounts", "ssh-agents"} {
			dirs = append(dirs, fmt.Sprintf("%s/user/%s/%s/", root, dir, id))
		}
		res.Remains = append(res.Remains, IdentityTargetRemains{Target: tid.String(), Dirs: dirs})
	}
	if len(res.Remains) > 0 {
		res.Notices = []string{identityReuseNotice(res.ID)}
	}

	p, err := catalog.PlanDeleteEntityAndLocal(catalogDir, rel, localPath, localContent, fmt.Sprintf("feat(catalog): borrar identidad %s", id))
	if err != nil {
		return IdentityDeleteResult{}, WrapError(CategoryGeneral, "catalog.write_plan_failed", err.Error(), err)
	}
	if err := applyCatalogPlan(ctx, applier, p); err != nil {
		return IdentityDeleteResult{}, err
	}
	return res, nil
}
