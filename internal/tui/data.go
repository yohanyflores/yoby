package tui

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/yohanyflores/yoby/internal/commands"
)

// project es lo que el manager sabe de un proyecto del catálogo.
type project struct {
	id     string
	labels []string
	icon   string
	repos  []commands.ProjectRepoSummary
}

// entry es un workspace de la lista. Lo que el filtro deja fuera también se
// guarda, pero no se muestra (design.md, decisión 3).
type entry struct {
	id, project, target, identity string
	// icon es el ícono del workspace (<estilo>:<semilla>, ADR-0042).
	icon string
	// state es el último que dio su target: running, stopped, not_created,
	// foreign, unknown o unchecked.
	state      string
	lastOpened time.Time
	// window dice si tiene su ventana abierta en este host (ADR-0041).
	window bool
	// production son sus túneles de producción abiertos, según la última
	// consulta de su estado.
	production []string
	// estimated dice que lastOpened es la hora en que el manager lanzó la
	// apertura, hasta que su target dé la que anotó yoby.
	estimated bool
	// changed es el número de la última acción que terminó sobre él: una
	// consulta que empezó antes no pisa lo que esa acción dejó.
	changed uint64
	action  *action
	// failure es lo último que falló en él; nil si lo último salió bien.
	failure  *failure
	warnings []string
	// pending son los datos de una creación que todavía no está en el
	// catálogo, en curso o fallida; nil en una fila del catálogo (design.md,
	// decisión 3).
	pending *pendingCreate
}

// pendingCreate es una creación sin registrar: con qué se pidió y los datos
// del formulario, para volver a él.
type pendingCreate struct {
	opts   commands.WorkspaceCreateOptions
	values map[string]string
	named  bool
	// styled y seeded dicen que el usuario eligió la familia y escribió la
	// semilla del ícono: al reintentar no siguen al proyecto ni al nombre.
	styled, seeded bool
	// unknown dice que, después del fallo, no se pudo leer el catálogo para
	// saber si quedó registrada: hasta que una consulta lo diga, no se
	// repite ni se quita.
	unknown bool
	// fromAdmin dice que se pidió desde administrar, con admSel elegido en
	// su lista de workspaces: al registrarse queda elegida allí solo si
	// esa elección no cambió.
	fromAdmin bool
	admSel    string
}

// action es una apertura, un apagado, una creación, un borrado o un cambio de
// experiencia en curso.
type action struct {
	kind     string // actionOpen, actionStop, actionCreate, actionDelete o actionUpgrade
	cancel   context.CancelFunc
	progress []string
	// ceded dice si corre con la terminal cedida.
	ceded bool
	// started es cuándo el manager la lanzó.
	started time.Time
	// interrupted dice que un Ctrl+C la canceló con la terminal cedida.
	interrupted bool
	// newWindow dice que la apertura abre otra ventana aunque ya haya una
	// (`o`): reintentarla la repite igual.
	newWindow bool
}

const (
	actionOpen   = "open"
	actionStop   = "stop"
	actionCreate = "create"
	actionDelete = "delete"
	// actionUpgrade cambia la experiencia: actualizar o volver a la anterior.
	actionUpgrade = "upgrade"
)

// failure es una acción que falló.
type failure struct {
	kind    string
	code    string
	message string
	// cancelled dice si la canceló quien la lanzó.
	cancelled bool
	// catalog dice si es un error del catálogo o de la configuración
	// local, que puede nombrar cualquier archivo o workspace.
	catalog bool
	// act es la acción que falló.
	act *action
}

// inProduction son los túneles de producción que tiene abiertos, si está en
// marcha (ADR-0050).
func (e *entry) inProduction() []string {
	if e.state != commands.WorkspaceRunning {
		return nil
	}
	return e.production
}

// running dice si va en encendidos: en marcha, o abriéndose.
func (e *entry) running() bool {
	return e.state == commands.WorkspaceRunning || e.action != nil && e.action.kind == actionOpen
}

// targetState es lo que se sabe de un target.
type targetState struct {
	querying bool
	// started es el número con que empezó la consulta en curso.
	started uint64
	// err es el fallo de la última consulta; nil si respondió.
	err *commands.WorkspaceListTargetError
	// answered dice si ya respondió alguna vez: las consultas de cada 20 s
	// no se anuncian.
	answered bool
}

// byRecent ordena por última apertura, de la más reciente a la más antigua;
// al final, los que nunca se abrieron, por identificador.
func byRecent(a, b *entry) int {
	switch {
	case a.lastOpened.IsZero() && b.lastOpened.IsZero():
		return strings.Compare(a.id, b.id)
	case a.lastOpened.IsZero():
		return 1
	case b.lastOpened.IsZero():
		return -1
	}
	if c := b.lastOpened.Compare(a.lastOpened); c != 0 {
		return c
	}
	return strings.Compare(a.id, b.id)
}

// inFilter dice si el proyecto p tiene alguna de las labels del filtro.
func inFilter(p *project, filter []string) bool {
	if len(filter) == 0 {
		return true
	}
	if p == nil {
		return false
	}
	for _, l := range p.labels {
		if slices.Contains(filter, l) {
			return true
		}
	}
	return false
}

// matches dice si e coincide con lo que se busca: por workspace, proyecto o
// target.
func matches(e *entry, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	for _, s := range []string{e.id, e.project, e.target} {
		if strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	return false
}

// shown son los workspaces dentro del filtro, sin la búsqueda.
func (m *model) shown() []*entry {
	var out []*entry
	for _, e := range m.entries {
		if m.isShown(e) {
			out = append(out, e)
		}
	}
	return out
}

// isShown dice si e está dentro del filtro. Una fila sin registrar, además,
// solo si su target se puede mostrar (design.md, decisión 3).
func (m *model) isShown(e *entry) bool {
	if !inFilter(m.projects[e.project], m.filter) {
		return false
	}
	return e.pending == nil || m.targetShown(e.target)
}

// targetShown dice si el target t se puede nombrar con el filtro: si tiene un
// workspace del catálogo a la vista, o ninguno. Las filas sin registrar no
// cuentan.
func (m *model) targetShown(t string) bool {
	if len(m.filter) == 0 {
		return true
	}
	used := false
	for _, e := range m.entries {
		if e.pending != nil || e.target != t {
			continue
		}
		if inFilter(m.projects[e.project], m.filter) {
			return true
		}
		used = true
	}
	return !used
}

// groups son los dos grupos a la vista, con la búsqueda si hay una: se
// escriba o haya quedado puesta.
func (m *model) groups() (on, last []*entry) {
	for _, e := range m.shown() {
		if !matches(e, m.search) {
			continue
		}
		if e.running() {
			on = append(on, e)
		} else {
			last = append(last, e)
		}
	}
	slices.SortFunc(on, byRecent)
	slices.SortFunc(last, byRecent)
	return on, last
}

// rows son los workspaces a la vista, en el orden de la pantalla.
func (m *model) rows() []*entry {
	on, last := m.groups()
	return append(on, last...)
}

// visibleTargets son los targets de los workspaces dentro del filtro: los
// únicos que se consultan y se nombran.
func (m *model) visibleTargets() []string {
	set := map[string]bool{}
	for _, e := range m.shown() {
		set[e.target] = true
	}
	out := make([]string, 0, len(set))
	for t := range set {
		out = append(out, t)
	}
	slices.Sort(out)
	return out
}

// visibleLabels son las labels del filtro que existen en el catálogo.
func (m *model) catalogLabels() []string {
	set := map[string]bool{}
	for _, p := range m.projects {
		for _, l := range p.labels {
			set[l] = true
		}
	}
	out := make([]string, 0, len(set))
	for l := range set {
		out = append(out, l)
	}
	slices.Sort(out)
	return out
}

// selectedEntry es el workspace elegido según el modo, si está a la vista:
// en administrar, el de administrar (design.md, decisión 2).
func (m *model) selectedEntry() *entry {
	if m.adminOn {
		e := m.entries[m.adminWs()]
		if e == nil || e.pending != nil || !m.isShown(e) {
			return nil
		}
		return e
	}
	for _, e := range m.rows() {
		if e.id == m.selected {
			return e
		}
	}
	return nil
}

// fixSelection deja elegido un workspace a la vista: el mismo de antes si
// sigue estando; si no, el que ocupa su lugar. Mientras el usuario no eligió
// ninguno, sigue al primero.
func (m *model) fixSelection() {
	before := m.selected
	rows := m.rows()
	defer func() {
		// El menú es de lo elegido: si ya no está, sus acciones no pasan a
		// otro. Queda sin ninguna elegida, y enter no hace nada hasta que
		// el usuario elija una; sin filas, se cierra.
		if m.mode != modeMenu || m.adminOn {
			return
		}
		gone := ""
		if before != "" {
			gone = before + " ya no está"
		}
		switch {
		case len(rows) == 0 || m.selectedEntry() == nil:
			m.mode, m.menuText, m.menuSel = modeList, "", ""
			m.notice = gone
		case m.selected != before:
			m.menuSel = ""
			m.notice = gone
		}
	}()
	if len(rows) == 0 {
		// Sin filas no queda nada elegido: lo de antes puede estar oculto.
		m.selected, m.chosen = "", false
		return
	}
	if !m.chosen {
		m.selected = rows[0].id
		m.selectedAt = 0
		return
	}
	for i, e := range rows {
		if e.id == m.selected {
			m.selectedAt = i
			return
		}
	}
	i := min(max(m.selectedAt, 0), len(rows)-1)
	m.selected, m.selectedAt = rows[i].id, i
}

// move elige el workspace delta filas más abajo.
func (m *model) move(delta int) {
	rows := m.rows()
	if len(rows) == 0 {
		return
	}
	i := slices.IndexFunc(rows, func(e *entry) bool { return e.id == m.selected })
	i = min(max(i+delta, 0), len(rows)-1)
	m.selected, m.selectedAt, m.chosen = rows[i].id, i, true
}

// sortedProjects son los proyectos por identificador.
func sortedProjects(ps map[string]*project) []*project {
	out := make([]*project, 0, len(ps))
	for _, p := range ps {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b *project) int { return cmp.Compare(a.id, b.id) })
	return out
}
