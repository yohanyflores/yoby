package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// paused deja a medias lo que se abre o se crea, para mirar los pasos.
var paused bool

func settle(m model) model {
	for i := 0; i < len(m.wss); i++ {
		for name := m.wss[i].name; m.wss[i].busy(); {
			nm, _ := m.Update(stepMsg{name})
			m = nm.(model)
		}
	}
	return m
}

func send(t *testing.T, m model, ks ...tea.KeyPressMsg) model {
	t.Helper()
	for _, k := range ks {
		nm, _ := m.Update(k)
		m = nm.(model)
		if !paused {
			m = settle(m)
		}
		lines := strings.Split(m.render(), "\n")
		if len(lines) != m.h {
			t.Fatalf("%s a %dx%d: %d filas", k, m.w, m.h, len(lines))
		}
		for i, l := range lines {
			if lipgloss.Width(l) != m.w {
				t.Fatalf("%s a %dx%d: la fila %d mide %d", k, m.w, m.h, i, lipgloss.Width(l))
			}
		}
	}
	return m
}

func r(s string) (out []tea.KeyPressMsg) {
	for _, c := range s {
		out = append(out, tea.KeyPressMsg{Code: c, Text: string(c)})
	}
	return out
}

func typed(ks []tea.KeyPressMsg) (out []rune) {
	for _, k := range ks {
		out = append(out, k.Code)
	}
	return out
}

var (
	enter     = tea.KeyPressMsg{Code: tea.KeyEnter}
	ctrlEnter = tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl}
	space     = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	esc       = tea.KeyPressMsg{Code: tea.KeyEsc}
	tab       = tea.KeyPressMsg{Code: tea.KeyTab}
)

func (m model) names() (out []string) {
	for _, w := range m.wss {
		out = append(out, w.name)
	}
	return out
}

func start(w, h int, gfx bool) model {
	return model{w: w, h: h, gfx: gfx, wss: sample(), projects: sampleProjects(), known: sampleLabels(), focus: panWorkspaces}
}

func TestFlows(t *testing.T) {
	for _, gfx := range []bool{true, false} {
		for _, sz := range [][2]int{{80, 24}, {120, 30}, {200, 50}} {
			base := func() model { return start(sz[0], sz[1], gfx) }

			m := send(t, base(), enter, ctrlEnter)
			if w := m.wss[m.selected()]; w.name != "yoby-main" || w.windows != 2 {
				t.Fatalf("enter va a la ventana y ctrl+enter abre otra: %d", m.wss[m.selected()].windows)
			}
			m = send(t, base(), append(r("/api-pag"), enter)...)
			if m.wss[m.selected()].name != "api-pagos" || m.wss[m.selected()].windows != 1 || m.typing {
				t.Fatal("/api-pag y enter debía abrir api-pagos")
			}
			m = send(t, m, append(append(r("d"), r("api-pagos")...), enter)...)
			if slices.Contains(m.names(), "api-pagos") || len(m.wss) != 6 {
				t.Fatalf("debía borrar api-pagos: %v", m.names())
			}

			// Con una label elegida, nada de otro cliente aparece fuera de la
			// lista de labels.
			acme := send(t, base(), append(r("fj"), space, enter)...)
			for _, ks := range [][]tea.KeyPressMsg{nil, r("jjj"), r("1jjjj"), r("2jjjj"), r("3jjjj"), r("3n"), r("/"), r("/globex"),
				r("/infra"), r("1/"), r("1/globex"), r("1/infra"), r("1/a"), r("3d"), r("3s"), r("1n"), r("1e"), r("1je"), r("?"), {tab}, {tab, tab}, {esc}} {
				out := ansi.Strip(send(t, acme, ks...).render())
				for _, secret := range []string{"globex", "personal", "infra", "vps-1", "notas", "yoby-"} {
					if strings.Contains(out, secret) && !strings.Contains(string(typed(ks)), secret) {
						t.Fatalf("con acme elegida y %v se ve %q:\n%s", ks, secret, out)
					}
				}
			}

			send(t, base(), append(r("fjjjjk"), space, esc, enter)...)
			send(t, base(), r("1jjjjjjjjk2jjjk3jjjjjjjjkds")...)
			send(t, base(), append(r("/zzz"), enter, esc, tab)...)
			m = base()
			m.wss = nil
			send(t, m, append(r("jdosnek1j2j"), enter)...)
		}
	}
}

func TestCascada(t *testing.T) {
	m := send(t, start(120, 30, true), r("1jj")...)
	if m.project != "pagos" || len(m.visible()) != 2 || len(m.serverIDs()) != 3 {
		t.Fatalf("pagos tiene dos workspaces en dos servidores: %q %v %v", m.project, m.visible(), m.serverIDs())
	}
	m = send(t, m, append(r("2jj"), enter)...)
	if m.server != "srv-casa" || m.focus != panWorkspaces || m.wss[m.selected()].name != "api-pagos" {
		t.Fatalf("debía quedar en api-pagos: %q %d", m.server, m.focus)
	}
	m = send(t, m, r("1j")...)
	if m.project != "facturas" || m.server != "" || len(m.visible()) != 0 {
		t.Fatal("otro proyecto quita el servidor elegido, y facturas no tiene workspaces")
	}
	if m = send(t, m, append([]tea.KeyPressMsg{enter}, r("n")...)...); m.form == nil || m.form.get("proyecto") != "facturas" || m.form.get("nombre") != "facturas" {
		t.Fatalf("n debía abrir el formulario con facturas puesto: %+v", m.form)
	}
}

func TestUltimoFiltro(t *testing.T) {
	path := filepath.Join(t.TempDir(), "filtro.json")
	m := start(120, 30, true)
	m.path = path
	if m = m.load(); len(m.visible()) != 7 {
		t.Fatal("la primera vez no hay filtro")
	}
	send(t, m, append(append(r("fj"), enter), r("1j2jj")...)...)
	m = start(120, 30, true)
	m.path = path
	if m = m.load(); m.on != 1 || m.project != "pagos" || m.server != "srv-casa" {
		t.Fatalf("debía volver a acme, pagos y srv-casa: %b %q %q", m.on, m.project, m.server)
	}
}

func TestLabelElegidaEnLaBarra(t *testing.T) {
	first := func(m model) string { return ansi.Strip(strings.SplitN(m.render(), "\n", 2)[0]) }
	m := start(80, 24, true)
	if strings.Contains(first(m), "acme") {
		t.Fatal("sin filtro la barra no nombra labels")
	}
	if m = send(t, m, append(r("fj"), enter)...); !strings.Contains(first(m), "acme") || strings.Contains(first(m), "globex") {
		t.Fatalf("la barra debía nombrar solo acme: %q", first(m))
	}
}

func TestApagarPregunta(t *testing.T) {
	m := send(t, start(80, 24, true), r("s")...)
	if !m.stop || m.wss[m.selected()].st != running {
		t.Fatal("s pregunta antes de apagar")
	}
	if n := send(t, m, r("n")...); n.stop || n.wss[n.selected()].st != running {
		t.Fatal("n no apaga")
	}
	if n := send(t, m, r("s")...); n.wss[n.selected()].st != running {
		t.Fatal("dos toques de s no apagan")
	}
	if m = send(t, m, enter); m.stop || m.wss[m.selected()].st != stopped {
		t.Fatal("enter confirma")
	}
}

func TestAbrirPorPasos(t *testing.T) {
	paused = true
	defer func() { paused = false }()
	m := send(t, start(120, 30, true), append(r("/web"), enter)...)
	web := m.find("web-landing")
	if !m.wss[web].busy() {
		t.Fatal("abrir va por pasos")
	}
	// Mientras tanto se puede mover y abrir otro.
	m = send(t, m, append([]tea.KeyPressMsg{esc}, r("jj")...)...)
	for m.wss[web].busy() {
		nm, _ := m.Update(stepMsg{"web-landing"})
		m = nm.(model)
	}
	if m.wss[web].err == "" || m.wss[web].windows != 0 {
		t.Fatal("la primera vez falla y no abre nada")
	}
	m = send(t, m, append(r("/web"), enter)...)
	if m = settle(m); m.wss[m.find("web-landing")].windows != 1 || m.wss[m.selected()].name != "web-landing" {
		t.Fatal("enter reintenta, y el elegido sigue siendo el mismo aunque suba en la lista")
	}
	if m.visible()[0] != m.find("web-landing") {
		t.Fatal("lo último que se abrió va primero")
	}
}

func TestCrearProyectoYWorkspace(t *testing.T) {
	left, right := tea.KeyPressMsg{Code: tea.KeyLeft}, tea.KeyPressMsg{Code: tea.KeyRight}
	for _, sz := range [][2]int{{80, 24}, {120, 30}} {
		m := send(t, start(sz[0], sz[1], true), append(r("fj"), enter)...)
		// nombre, label ya puesta, identidad, dos repositorios, ícono
		ks := append(r("1npagos"), enter, enter, enter)
		ks = append(append(append(ks, r("acme/a")...), enter), r("acme/b")...)
		m = send(t, m, append(ks, enter, enter, left, enter)...)
		if m.form == nil || m.form.err == "" {
			t.Fatal("pagos ya existe")
		}
		m = send(t, m, append(r("-dos"), tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})...)
		p := m.projectOf("pagos-dos")
		if m.form != nil || p.label != "acme" || p.idents[0] != "trabajo" || !slices.Equal(p.repos, []string{"acme/a", "acme/b"}) || m.project != "pagos-dos" {
			t.Fatalf("proyecto mal creado: %+v %+v", p, m.form)
		}
		// proyecto puesto; servidor, rama y nombre sugerido
		m = send(t, m, append(append(r("3n"), right, enter), append(r("fix/login"), enter, enter)...)...)
		i := m.find("pagos-dos-fix-login")
		if i < 0 || m.wss[i].target != "srv-casa" || m.wss[i].repos[0].branch != "fix/login" || m.wss[i].creating || m.selected() != i {
			t.Fatalf("workspace mal creado: %v", m.names())
		}
		if m = send(t, m, enter); m.wss[m.find("pagos-dos-fix-login")].st != running {
			t.Fatal("enter abre el recién creado")
		}
	}
}

func TestAyudaCabe(t *testing.T) {
	m := send(t, start(80, 24, true), r("?")...)
	if out := ansi.Strip(m.render()); !strings.Contains(out, "las ventanas abiertas siguen") {
		t.Fatalf("la ayuda no cabe en 80x24:\n%s", out)
	}
}

func TestBuscarProyecto(t *testing.T) {
	m := send(t, start(80, 24, true), r("1/lan")...)
	if ids := m.listedProjects(); !slices.Equal(ids, []string{"landing"}) || len(m.visible()) != 1 {
		t.Fatalf("en proyectos, / filtra proyectos: %v %v", ids, m.visible())
	}
	if n := send(t, m, enter); n.project != "landing" || n.focus != panWorkspaces || n.typing || len(n.listedProjects()) != 7 {
		t.Fatalf("enter pasa a sus workspaces: %q %d", n.project, n.focus)
	}
	if n := send(t, m, esc); n.project != "" || n.typing || len(n.visible()) != 7 {
		t.Fatal("esc quita la búsqueda")
	}
	if n := send(t, m, append(r("zz"), enter, tea.KeyPressMsg{Code: tea.KeyDown})...); !n.typing || len(n.visible()) != 0 {
		t.Fatal("sin coincidencias no se ve nada ni se avanza")
	}
}
