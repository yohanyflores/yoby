package main

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Los hallazgos de revision-codex.md (C) y revision-agy.md (A), con su número.
// Aquí las teclas no completan lo que está en curso: eso llega con later.

func keys(t *testing.T, m model, ks string) model {
	t.Helper()
	for _, k := range strings.Fields(ks) {
		m = press(m, k)
		check(t, m, k)
	}
	return m
}

func later(t *testing.T, m model, msgs ...tea.Msg) model {
	t.Helper()
	for _, msg := range msgs {
		nm, _ := m.Update(msg)
		m = nm.(model)
		check(t, m, "más tarde")
	}
	return m
}

func new120() model { return newModel(120, 30, true) }

func screen(m model) string { return ansi.Strip(m.render()) }

func lastLine(m model) string {
	l := strings.Split(screen(m), "\n")
	return l[len(l)-1]
}

func TestC1ElMenuNoCambiaDeAccionSolo(t *testing.T) {
	m := keys(t, new120(), "j enter space")
	for i := range m.menu() {
		n := m
		for range i {
			n = keys(t, n, "down")
		}
		was := n.menu()[max(0, n.row)]
		n = later(t, n, stepMsg{"api-pagos"}, stepMsg{"api-pagos"}, stepMsg{"api-pagos"})
		if n.row >= 0 && n.menu()[n.row] != was {
			t.Errorf("de %q pasó a %q", was.name, n.menu()[n.row].name)
		}
		m = keys(t, new120(), "j enter space")
	}
	// Limpiar el inbox muestra qué borraría, y por defecto solo lo viejo.
	n := keys(t, new120(), "j space +limpiar enter")
	if n.ov != ovInbox || strings.Contains(screen(n), "- captura.png") || !strings.Contains(screen(n), "- volcado.csv") {
		t.Fatalf("limpiar:\n%s", screen(n))
	}
	if n = keys(t, n, "enter"); len(n.ws("api-pagos").inbox) != 2 {
		t.Errorf("quedaron %v", n.ws("api-pagos").inbox)
	}
}

func TestC2LoQueSeVeEsLoQueSeAbre(t *testing.T) {
	if m := keys(t, new120(), "tab left j tab / +api"); m.cur[kWs] != "api-pagos" {
		t.Errorf("la lista muestra api-pagos y lo elegido es %s", m.cur[kWs])
	}
	m := keys(t, new120(), "j p enter j enter")
	m = later(t, m, stepMsg{"pagos-local"}, stepMsg{"pagos-local"})
	m = keys(t, m, "esc")
	secs, tab := m.pane(40)
	if l := secs[tab].links[m.sub]; l.id != "pagos-local" {
		t.Errorf("al volver, la fila es %s", l.id)
	}
}

func TestC3ElBorradoCuentaElInbox(t *testing.T) {
	if out := screen(keys(t, new120(), "j space d enter")); !strings.Contains(out, "3 archivos") {
		t.Errorf("no dice que se pierde el inbox:\n%s", out)
	}
}

func TestC4Cuentas(t *testing.T) {
	m := keys(t, new120(), "c enter")
	if !strings.Contains(m.flash, "codex resume") {
		t.Errorf("un codex abierto sigue con la anterior: %q", m.flash)
	}
	m = keys(t, new120(), "j c up s +prueba ctrl+s")
	var names []string
	for _, a := range m.accountsOf(*m.ws("api-pagos")) {
		if a.agent == "claude" {
			names = append(names, a.name)
		}
	}
	if !slices.Equal(names, []string{"prueba", "acme-backup"}) {
		t.Errorf("guardar la misma sesión la renombra: %v", names)
	}
	m = keys(t, new120(), "j c s")
	for _, id := range m.form.field("identidad").opts {
		if !slices.ContainsFunc(m.s.ws, func(w workspace) bool { return w.server == "srv-casa" && w.ident == id }) {
			t.Errorf("ofrece %s, que no tiene workspaces ahí", id)
		}
	}
	if m = keys(t, m, "esc"); m.ov != ovAccounts {
		t.Error("esc vuelve a las cuentas")
	}
}

func TestC5LasRespuestasTardiasRespetanElFiltro(t *testing.T) {
	m := keys(t, new120(), "f j enter space +nuevo space +serv enter")
	if slices.Contains(m.form.field("ssh").opts, "vps-1") {
		t.Error("ofrece el alias de un servidor de otra label")
	}
	m = keys(t, new120(), "space +infra enter r f j enter")
	if m = later(t, m, askMsg{"vps-1"}); strings.Contains(screen(m), "vps-1") {
		t.Errorf("bajo acme se nombra vps-1:\n%s", lastLine(m))
	}
	m = keys(t, new120(), "j c + +acme2 ctrl+s f j j enter")
	if m = later(t, m, loginMsg{account{"claude", "srv-casa", "trabajo", "acme2", true}}); strings.Contains(screen(m), "acme2") {
		t.Errorf("bajo globex se nombra acme2:\n%s", lastLine(m))
	}
}

func TestC6DeAVariosDaUnBalance(t *testing.T) {
	m := keys(t, new120(), "space U enter")
	if !strings.Contains(screen(m), "infra-prod") {
		t.Errorf("no dice cuál queda sin tocar:\n%s", screen(m))
	}
	m = keys(t, m, "enter")
	if m.ov != ovResult || !slices.Equal(m.pending(), []string{"web-landing"}) || m.ws("api-pagos").exp != latest || m.ws("web-landing").exp == latest {
		t.Fatalf("balance = %+v", m.results)
	}
	// Reintentar va solo con lo pendiente.
	if m = keys(t, m, "enter"); len(m.pending()) != 0 || m.ws("web-landing").exp != latest || m.ws("api-pagos").prev != "v5" {
		t.Errorf("tras reintentar: %+v, %+v", m.results, m.ws("api-pagos"))
	}
}

func TestC7ElSentidoDeLaExperiencia(t *testing.T) {
	m := keys(t, new120(), "j u enter space +volver enter")
	if out := screen(m); !strings.Contains(out, "v6 → v5") || !strings.Contains(out, "micro 2.0.15 → 2.0.14") || !strings.Contains(out, "- editor") {
		t.Errorf("volver atrás muestra los cambios al revés:\n%s", out)
	}
	m = keys(t, new120(), "j n ctrl+s")
	if w := m.ws("pagos"); w == nil || w.exp != latest {
		t.Errorf("un workspace nuevo está al día: %+v", w)
	}
}

func TestC8ApagarSueltaLosPuertos(t *testing.T) {
	m := keys(t, new120(), "j space x enter enter space +puertos enter")
	if out := screen(m); strings.Contains(out, "→ aquí") || !strings.Contains(out, "apagado: no hay puertos") {
		t.Errorf("sigue reenviado:\n%s", out)
	}
	if m = keys(t, m, "j enter"); m.ws("api-pagos").ports[1].on {
		t.Error("no se reenvía un puerto de un workspace apagado")
	}
}

func TestA1EnterNoSorprende(t *testing.T) {
	if m := keys(t, new120(), "/ +web esc"); m.cur[kWs] != "yoby-main" {
		t.Errorf("esc deja %s", m.cur[kWs])
	}
	if m := keys(t, new120(), "/ +web right"); m.cur[kWs] != "web-landing" || !m.peek || m.ws("web-landing").busy() {
		t.Error("→ en la búsqueda mira sin abrir")
	}
	for tab, want := range map[string]overlay{"repos": ovNone, "experiencia": ovUpgrade, "inbox": ovInbox, "ajustes": ovForm} {
		m := keys(t, new120(), "j right")
		for m.sections(kWs, "api-pagos", 40)[m.tab].title != tab {
			m = keys(t, m, "right")
		}
		if m = keys(t, m, "enter"); m.ov != want || m.ws("api-pagos").busy() {
			t.Errorf("enter en %s: ventana %d, abriendo %v", tab, m.ov, m.ws("api-pagos").busy())
		}
	}
	if m := keys(t, new120(), "@proyectos right right right enter"); m.tab != 2 {
		t.Errorf("enter en herramientas saltó a la pestaña %d", m.tab)
	}
}

func TestA2LaBarraDiceLaVerdad(t *testing.T) {
	if l := lastLine(keys(t, new120(), "tab left")); !strings.Contains(l, "su lista") || strings.Contains(l, "ficha") {
		t.Errorf("en las entidades: %q", l)
	}
	if l := lastLine(keys(t, new120(), "@perfil")); strings.Contains(l, "crear") {
		t.Errorf("el perfil no se crea: %q", l)
	}
	for _, ks := range []string{"", "tab", "tab J J J right"} {
		m := keys(t, newModel(80, 24, true), ks)
		if top := strings.SplitN(screen(m), "\n", 2)[0]; !strings.Contains(top, "tab") || !strings.Contains(top, "?") {
			t.Errorf("%q: arriba no dice tab ni ?: %q", ks, top)
		}
		if m.admin && !strings.Contains(lastLine(m), "esc") {
			t.Errorf("%q: no dice cómo volver: %q", ks, lastLine(m))
		}
	}
}

func TestA3MismasTeclas(t *testing.T) {
	if m := keys(t, new120(), "j right ]"); m.tab != 1 {
		t.Error("] cambia de pestaña también en el día a día")
	}
	m := keys(t, new120(), "j right right")
	if secs, tab := m.pane(40); secs[tab].links[m.sub].use.name != "acme-backup" {
		t.Error("en cuentas, el cursor empieza en la que no está en uso")
	}
	if n := keys(t, m, "+"); n.form == nil || n.form.what != "agregar" {
		t.Error("+ agrega una cuenta desde la ficha")
	}
	if m := keys(t, new120(), "space ctrl+n ctrl+n ctrl+p"); m.row != 1 {
		t.Errorf("ctrl+n y ctrl+p en el menú: %d", m.row)
	}
	if m := keys(t, new120(), "/ +pag ctrl+n"); m.cur[kWs] != "pagos-local" {
		t.Errorf("ctrl+n en la búsqueda: %s", m.cur[kWs])
	}
}

func TestA4TerminalChica(t *testing.T) {
	m := keys(t, newModel(80, 24, true), "j")
	if out := screen(m); !strings.Contains(out, "↑ v6 disponible") {
		t.Errorf("el aviso de la lista no tiene su explicación:\n%s", out)
	}
	if out := screen(newModel(80, 24, true)); !strings.Contains(out, "▣ ventana") {
		t.Errorf("el estado se corta:\n%s", out)
	}
	for _, l := range strings.Split(screen(m), "\n") {
		if strings.Contains(l, "srv-casa│") {
			t.Errorf("sin margen: %q", l)
		}
	}
}

func TestA5ApagarTodosEnCuatroTeclas(t *testing.T) {
	if m := keys(t, new120(), "space X enter enter"); len(m.lit()) != 0 {
		t.Errorf("siguen encendidos %v", m.lit())
	}
}

func TestA6LasPestañasCaben(t *testing.T) {
	out := screen(keys(t, new120(), "j right"))
	for _, s := range new120().sections(kWs, "api-pagos", 60) {
		if !strings.Contains(out, s.title) {
			t.Errorf("a 120 columnas no se ve %s", s.title)
		}
	}
}

func TestA8ServidorCaidoYMenu(t *testing.T) {
	m := keys(t, new120(), "space +infra-prod enter")
	if l := lastLine(m); !strings.Contains(l, "reintentar") {
		t.Errorf("no ofrece r: %q", l)
	}
	if m = keys(t, m, "c"); m.ov == ovAccounts {
		t.Error("no hay cuentas que cambiar en un servidor caído")
	}
	if out := screen(keys(t, newModel(80, 24, true), "j space")); !strings.Contains(out, "más ─") || !strings.Contains(out, "crear") {
		t.Errorf("el menú dice que sigue y de qué clase es cada acción:\n%s", out)
	}
}

// Editar con un filtro puesto no pierde lo que el filtro oculta.
func TestEditarConservaLoOculto(t *testing.T) {
	m := new120()
	i := slices.IndexFunc(m.s.proj, func(p project) bool { return p.id == "facturas" })
	m.s.proj[i].labels = []string{"acme", "globex"}
	m = keys(t, m, "f j enter space +facturas enter e")
	if out := screen(m); strings.Contains(out, "globex") || !strings.Contains(out, "1 fuera del filtro") {
		t.Errorf("el formulario:\n%s", out)
	}
	if m = keys(t, m, "ctrl+s"); !slices.Equal(m.proj("facturas").labels, []string{"acme", "globex"}) || len(m.proj("facturas").idents) != 2 {
		t.Errorf("quedó %+v", m.proj("facturas"))
	}
}
