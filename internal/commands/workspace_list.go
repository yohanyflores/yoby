package commands

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// listConnectTimeout es cuánto espera `workspace list` a que un target remoto
// acepte la conexión.
const listConnectTimeout = 10 * time.Second

// WorkspaceListItem es un workspace del catálogo y el estado de su contenedor.
type WorkspaceListItem struct {
	Workspace string `json:"workspace"`
	Project   string `json:"project"`
	// Labels son las de su proyecto; con un filtro, solo las del filtro.
	Labels   []string `json:"labels"`
	Target   string   `json:"target"`
	Identity string   `json:"identity"`
	State    string   `json:"state"`
}

// WorkspaceListResult es el resultado de `yoby workspace list`.
type WorkspaceListResult struct {
	Workspaces []WorkspaceListItem `json:"workspaces"`
	Warnings   []string            `json:"warnings,omitempty"`
	filter     []string
}

// WorkspaceListOptions son los parámetros de `yoby workspace list`.
type WorkspaceListOptions struct {
	// Labels deja solo los workspaces cuyo proyecto tiene al menos una; vacío
	// son todos.
	Labels []string
}

func (r WorkspaceListResult) Text() string {
	if len(r.Workspaces) == 0 && len(r.filter) > 0 {
		return fmt.Sprintf("Ningún workspace tiene %s.", describeLabels(r.filter))
	}
	if len(r.Workspaces) == 0 {
		return "No hay workspaces en el catálogo."
	}
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "WORKSPACE\tPROYECTO\tLABELS\tTARGET\tPERFIL\tESTADO")
	for _, i := range r.Workspaces {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", i.Workspace, i.Project, cell(i.Labels), i.Target, i.Identity, stateText[i.State])
	}
	_ = w.Flush()
	for _, warning := range r.Warnings {
		fmt.Fprintf(&b, "Aviso: %s\n", warning)
	}
	return b.String()
}

// WorkspaceList muestra los workspaces del catálogo con el estado de su
// contenedor. No toma la exclusión de ninguno, y un target que no se puede
// consultar no lo hace fallar.
func WorkspaceList(ctx context.Context, opts WorkspaceListOptions) (WorkspaceListResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (WorkspaceListResult, error) {
		return workspaceListAt(ctx, catalogDir, localFile, opts, defaultLifecycleDeps())
	})
}

func workspaceListAt(ctx context.Context, catalogDir, localFile string, opts WorkspaceListOptions, deps lifecycleDeps) (WorkspaceListResult, error) {
	filter, err := parseProjectLabels(opts.Labels)
	if err != nil {
		return WorkspaceListResult{}, err
	}
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return WorkspaceListResult{}, hideFiltered(err, filter)
	}
	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return WorkspaceListResult{}, hideFiltered(WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err), filter)
	}
	if err := catalog.ValidateLocalRefs(cat, localCfg); err != nil {
		return WorkspaceListResult{}, hideFiltered(WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err), filter)
	}

	// Lo que el filtro deja fuera no se consulta ni se nombra.
	projects, workspaces := cat.Projects(), cat.Workspaces()
	labels := map[catalog.ID][]string{}
	byTarget := map[catalog.ID][]catalog.ID{}
	for id, ws := range workspaces {
		shown, ok := matchLabels(projects[ws.Project()], filter)
		if !ok {
			continue
		}
		labels[id] = shown
		byTarget[ws.Target()] = append(byTarget[ws.Target()], id)
	}
	byID := func(a, b catalog.ID) int { return strings.Compare(a.String(), b.String()) }
	targets := slices.SortedFunc(maps.Keys(byTarget), byID)
	states := make([]map[catalog.ID]string, len(targets))
	errs := make([]error, len(targets))
	var wg sync.WaitGroup
	for i, tgt := range targets {
		wg.Go(func() {
			states[i], errs[i] = listTargetStates(ctx, deps, target.Classify(cat.Targets()[tgt], localCfg), byTarget[tgt])
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return WorkspaceListResult{}, WrapError(CategoryGeneral, "workspace.list_cancelled", "consulta cancelada", err)
	}

	res := WorkspaceListResult{Workspaces: []WorkspaceListItem{}, filter: idStrings(filter)}
	state := map[catalog.ID]string{}
	for i, tgt := range targets {
		if errs[i] != nil {
			cause := preferTransport(errs[i])
			if e, ok := AsError(cause); ok && e.Code == "target.unreachable" && len(filter) > 0 && localCfg.ThisTarget != "" {
				// El motivo completo nombra esta máquina, que puede ser otro target.
				cause = errors.New("es otra máquina y no declara alias SSH")
			}
			res.Warnings = append(res.Warnings, fmt.Sprintf("no se pudo consultar el target %s: %v", tgt, cause))
		}
		maps.Copy(state, states[i])
	}
	for _, id := range slices.SortedFunc(maps.Keys(labels), byID) {
		ws := workspaces[id]
		item := WorkspaceListItem{Workspace: id.String(), Project: ws.Project().String(), Labels: labels[id], Target: ws.Target().String(),
			Identity: ws.Identity().String(), State: state[id]}
		if item.State == "" {
			item.State = WorkspaceUnknown
		}
		res.Workspaces = append(res.Workspaces, item)
	}
	return res, nil
}

// listTargetStates consulta, en una sola conexión, los contenedores de ids.
func listTargetStates(ctx context.Context, deps lifecycleDeps, resolved target.Resolved, ids []catalog.ID) (map[catalog.ID]string, error) {
	if resolved.Kind == target.KindUnreachable {
		return nil, NewError(CategoryGeneral, "target.unreachable", resolved.Reason)
	}
	port, resolved, err := deps.connect(withConnectTimeout(ctx, listConnectTimeout), resolved, deps.open.localTarget())
	if err != nil {
		return nil, err
	}
	defer port.Close()
	if err := port.DockerCheck(ctx); err != nil {
		return nil, err
	}
	infos, err := port.DockerFindContainers(ctx, map[string]string{workspace.LabelComposeService: workspace.ComposeService})
	if err != nil {
		return nil, err
	}
	byProject := map[string][]local.ContainerInfo{}
	for _, info := range infos {
		project := info.Labels[workspace.LabelComposeProject]
		byProject[project] = append(byProject[project], info)
	}
	out := make(map[catalog.ID]string, len(ids))
	for _, id := range ids {
		containers := byProject[workspace.ComposeProjectName(port.Info().UID, id)]
		out[id] = containerState(containers)
		for _, info := range containers {
			owns, err := ownsWorkspaceContainer(port, info, filepath.Join(resolved.WorkspaceDir(id), "repositories"))
			if err != nil {
				return nil, err
			}
			if !owns {
				out[id] = WorkspaceForeign
			}
		}
	}
	return out, nil
}
