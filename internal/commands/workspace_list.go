package commands

import (
	"context"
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
	"github.com/yohanyflores/yoby/internal/terminal"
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
	Labels []string `json:"labels"`
	// Icon es el ícono del workspace: el que declara, o el que le toca según
	// su proyecto (ADR-0042). No va en el texto.
	Icon     string `json:"icon"`
	Target   string `json:"target"`
	Identity string `json:"identity"`
	State    string `json:"state"`
	// LastOpened es la última vez que yoby lo abrió bien desde este host;
	// nil si nunca (ADR-0038).
	LastOpened *time.Time `json:"last_opened"`
	// Window dice si tiene su ventana principal abierta en este host; nil
	// fuera de Hyprland o si no se pudo buscar (ADR-0041).
	Window *bool `json:"window,omitempty"`
	// Production son los túneles de producción abiertos (ADR-0050).
	Production []string `json:"production_tunnels,omitempty"`
}

// WorkspaceListTargetError es un target que no se pudo consultar: su código
// dice qué hacer, por ejemplo target.ssh_failed, que se arregla conectando
// con la terminal.
type WorkspaceListTargetError struct {
	Target  string `json:"target"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WorkspaceListResult es el resultado de `yoby workspace list`.
type WorkspaceListResult struct {
	Workspaces []WorkspaceListItem `json:"workspaces"`
	Warnings   []string            `json:"warnings,omitempty"`
	// TargetErrors son los targets que no se pudieron consultar, con lo
	// mismo que sus avisos.
	TargetErrors []WorkspaceListTargetError `json:"target_errors,omitempty"`
	filter       []string
	target       string
}

// WorkspaceListOptions son los parámetros de `yoby workspace list`.
type WorkspaceListOptions struct {
	// Labels deja solo los workspaces cuyo proyecto tiene al menos una; vacío
	// son todos.
	Labels []string
	// Target deja solo los workspaces de ese target, y consulta solo ese.
	Target string
	// NoState no consulta ningún target: el estado es WorkspaceUnchecked.
	NoState bool
}

func (r WorkspaceListResult) Text() string {
	in := ""
	if r.target != "" {
		in = " en el target " + r.target
	}
	if len(r.Workspaces) == 0 && len(r.filter) > 0 {
		return fmt.Sprintf("Ningún workspace%s tiene %s.", in, describeLabels(r.filter))
	}
	if len(r.Workspaces) == 0 && r.target != "" {
		return fmt.Sprintf("No hay workspaces%s.", in)
	}
	if len(r.Workspaces) == 0 {
		return "No hay workspaces en el catálogo."
	}
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	// La columna de las ventanas, solo si se pudieron buscar.
	windows := slices.ContainsFunc(r.Workspaces, func(i WorkspaceListItem) bool { return i.Window != nil })
	header := "WORKSPACE\tPROYECTO\tLABELS\tTARGET\tPERFIL\tESTADO\tÚLTIMA APERTURA"
	if windows {
		header += "\tVENTANA"
	}
	fmt.Fprintln(w, header)
	for _, i := range r.Workspaces {
		opened := "-"
		if i.LastOpened != nil {
			opened = i.LastOpened.Local().Format("2006-01-02 15:04")
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s", i.Workspace, i.Project, cell(i.Labels), i.Target, i.Identity, stateText[i.State], opened)
		if windows {
			window := "-"
			if i.Window != nil && *i.Window {
				window = "abierta"
			}
			fmt.Fprintf(w, "\t%s", window)
		}
		fmt.Fprintln(w)
	}
	_ = w.Flush()
	for _, warning := range r.Warnings {
		fmt.Fprintf(&b, "Aviso: %s\n", warning)
	}
	return b.String()
}

// WorkspaceList muestra los workspaces del catálogo con el estado de su
// contenedor y su última apertura en este host. No toma la exclusión de
// ninguno, y un target que no se puede consultar no lo hace fallar.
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
	if localCfg, err = catalog.ValidateLocalRefs(cat, localCfg); err != nil {
		return WorkspaceListResult{}, hideFiltered(WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err), filter)
	}

	var only catalog.ID
	hasTarget := opts.Target != ""
	if hasTarget {
		notFound := NewError(CategoryGeneral, "target.not_found", fmt.Sprintf("el target %q no existe en el catálogo", opts.Target))
		id, err := catalog.ParseID(opts.Target)
		if err != nil {
			return WorkspaceListResult{}, notFound
		}
		if _, ok := cat.Targets()[id]; !ok {
			return WorkspaceListResult{}, notFound
		}
		only = id
	}

	// Lo que el filtro deja fuera no se consulta ni se nombra.
	projects, workspaces := cat.Projects(), cat.Workspaces()
	labels := map[catalog.ID][]string{}
	byTarget := map[catalog.ID][]catalog.ID{}
	for id, ws := range workspaces {
		shown, ok := matchLabels(projects[ws.Project()], filter)
		if !ok || hasTarget && ws.Target() != only {
			continue
		}
		labels[id] = shown
		byTarget[ws.Target()] = append(byTarget[ws.Target()], id)
	}
	byID := func(a, b catalog.ID) int { return strings.Compare(a.String(), b.String()) }
	targets := slices.SortedFunc(maps.Keys(byTarget), byID)
	states := make([]map[catalog.ID]listedState, len(targets))
	errs := make([]error, len(targets))
	var wg sync.WaitGroup
	for i, tgt := range targets {
		if opts.NoState {
			break
		}
		wg.Go(func() {
			states[i], errs[i] = listTargetStates(ctx, deps, target.Classify(cat.Targets()[tgt], localCfg), cat, byTarget[tgt])
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return WorkspaceListResult{}, WrapError(CategoryGeneral, "workspace.list_cancelled", "consulta cancelada", err)
	}

	// Las ventanas de este host, en una sola búsqueda y para todos los
	// targets. Fuera de Hyprland, o si falla, no se dice nada: el manager
	// consulta cada pocos segundos (ADR-0041).
	var windows []terminal.Window
	haveWindows := false
	if deps.open.windows != nil && len(labels) > 0 {
		if found, err := deps.open.windows(ctx); err == nil {
			windows, haveWindows = found, true
		}
	}

	res := WorkspaceListResult{Workspaces: []WorkspaceListItem{}, filter: idStrings(filter), target: opts.Target}
	state := map[catalog.ID]listedState{}
	for i, tgt := range targets {
		if errs[i] != nil {
			cause := preferTransport(errs[i])
			if e, ok := AsError(cause); ok && e.Code == "target.unreachable" && len(filter) > 0 && localCfg.ThisTarget != "" {
				// El motivo completo nombra esta máquina, que puede ser otro target.
				cause = NewError(CategoryGeneral, "target.unreachable", "es otra máquina y no declara alias SSH")
			}
			res.Warnings = append(res.Warnings, fmt.Sprintf("no se pudo consultar el target %s: %v", tgt, cause))
			code := "target.error"
			if e, ok := AsError(cause); ok {
				code = e.Code
			}
			res.TargetErrors = append(res.TargetErrors, WorkspaceListTargetError{Target: tgt.String(), Code: code, Message: cause.Error()})
		}
		maps.Copy(state, states[i])
	}
	for _, id := range slices.SortedFunc(maps.Keys(labels), byID) {
		ws := workspaces[id]
		item := WorkspaceListItem{Workspace: id.String(), Project: ws.Project().String(), Labels: labels[id], Icon: ws.Icon(projects[ws.Project()]).String(), Target: ws.Target().String(),
			Identity: ws.Identity().String(), State: state[id].state, Production: state[id].production}
		if w := state[id].warning; w != "" {
			res.Warnings = append(res.Warnings, w)
		}
		switch {
		case opts.NoState:
			item.State = WorkspaceUnchecked
		case item.State == "":
			item.State = WorkspaceUnknown
		}
		if haveWindows {
			_, open := terminal.MainWindow(id, windows)
			item.Window = &open
		}
		if t := deps.open.hostState.lastOpened(id); !t.IsZero() {
			item.LastOpened = &t
		}
		res.Workspaces = append(res.Workspaces, item)
	}
	return res, nil
}

// listedState es lo que se consulta de un workspace en su target.
type listedState struct {
	state string
	// production son sus túneles de producción abiertos; warning, por qué no
	// se pudieron leer.
	production []string
	warning    string
}

// listTargetStates consulta, en una sola conexión, los contenedores de ids y,
// de los que están en marcha, sus túneles de producción, sin entrar en ellos.
func listTargetStates(ctx context.Context, deps lifecycleDeps, resolved target.Resolved, cat catalog.Catalog, ids []catalog.ID) (map[catalog.ID]listedState, error) {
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
	out := make(map[catalog.ID]listedState, len(ids))
	for _, id := range ids {
		containers := byProject[workspace.ComposeProjectName(port.Info().UID, id)]
		st := listedState{state: containerState(containers)}
		for _, info := range containers {
			owns, err := ownsWorkspaceContainer(port, info, filepath.Join(resolved.WorkspaceDir(id), "repositories"))
			if err != nil {
				return nil, err
			}
			if !owns {
				st.state = WorkspaceForeign
			}
		}
		if current := pickCurrentContainer(containers); st.state == WorkspaceRunning && current != nil {
			st.production, err = productionTunnels(port, resolved.WorkspaceDir(id), id, cat.Projects()[cat.Workspaces()[id].Project()], *current)
			if t := findTransport(err); t != nil {
				return nil, t
			}
			if err != nil {
				st.warning = err.Error()
			}
		}
		out[id] = st
	}
	return out, nil
}
