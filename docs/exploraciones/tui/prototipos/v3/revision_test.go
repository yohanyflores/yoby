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

// Recorridos de docs/exploraciones/tui/revision.md, con su número.

var (
	save  = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	left  = tea.KeyPressMsg{Code: tea.KeyLeft}
	right = tea.KeyPressMsg{Code: tea.KeyRight}
	back  = tea.KeyPressMsg{Code: tea.KeyBackspace}
)

func keys(parts ...any) (out []tea.KeyPressMsg) {
	for _, p := range parts {
		switch p := p.(type) {
		case string:
			out = append(out, r(p)...)
		case tea.KeyPressMsg:
			out = append(out, p)
		}
	}
	return out
}

func screen(m model) string { return ansi.Strip(m.render()) }

func (m model) chosen() string {
	if i := m.selected(); i >= 0 {
		return m.wss[i].name
	}
	return ""
}

func TestR1BorrarNoSeConfirmaConTeclasDeOtraAccion(t *testing.T) {
	for _, ks := range [][]tea.KeyPressMsg{keys("ds"), keys("d", enter), keys("dss", enter)} {
		if m := send(t, start(80, 24, true), ks...); len(m.wss) != 7 {
			t.Errorf("%v borró un workspace", ks)
		}
	}
	if m := send(t, start(80, 24, true), keys("d", right, enter)...); len(m.wss) != 6 {
		t.Error("elegir borrar y enter debía borrar")
	}
}

func TestR2FiltroGuardadoQueYaNoExiste(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f.json")
	m := start(80, 24, true)
	m.path, m.project, m.server = path, "facturas", "laptop"
	m.save()
	m = start(80, 24, true)
	m.path = path
	m = m.load()
	if m.project != "facturas" || m.server != "" {
		t.Errorf("queda el proyecto y se quita el servidor: %q %q", m.project, m.server)
	}
	send(t, m, r("2jk1jk")...)

	m.on = 1
	m.save()
	m = start(80, 24, true)
	m.path, m.known, m.projects = path, []string{"globex", "personal"}, sampleProjects()[4:]
	if m = m.load(); len(m.visible()) != 0 || !strings.Contains(screen(m), "f") {
		t.Errorf("si la única label guardada ya no existe no se muestra todo: %v", m.visible())
	}
}

func TestR3ElFormularioRespetaElFiltro(t *testing.T) {
	acme := send(t, start(120, 30, true), keys("fj", enter)...)
	m := send(t, acme, r("3n")...)
	for _, key := range []string{"servidor", "proyecto"} {
		for _, bad := range []string{"vps-1", "infra", "notas", "yoby"} {
			if slices.Contains(m.form.field(key).opts, bad) {
				t.Errorf("con acme, el formulario ofrece %s", bad)
			}
		}
	}
	globex := send(t, start(120, 30, true), keys("fjj", enter)...)
	if m = send(t, globex, r("1n")...); slices.Contains(m.form.field("identidad").opts, "personal") {
		t.Error("con globex, el formulario ofrece una identidad que globex no usa")
	}
}

func TestR4CambiarDeLabelLimpiaBusquedaYAvisos(t *testing.T) {
	m := send(t, start(80, 24, true), keys("/infra", enter, "fj", enter)...)
	if out := screen(m); strings.Contains(out, "infra") {
		t.Errorf("con acme sigue infra:\n%s", out)
	}
	paused = true
	defer func() { paused = false }()
	m = send(t, start(120, 30, true), keys("/web", enter, "fjj", enter)...)
	if out := screen(settle(m)); strings.Contains(out, "web-landing") {
		t.Errorf("con globex llega un aviso de acme:\n%s", out)
	}
}

func TestR5LasLabelsSeAplicanConEnter(t *testing.T) {
	acme := send(t, start(80, 24, true), keys("fj", enter)...)
	if m := send(t, acme, keys("fj", space, esc)...); m.on != 1 {
		t.Errorf("esc descarta: %b", m.on)
	}
	if m := send(t, acme, keys("fjj", enter)...); m.on != 2 {
		t.Errorf("enter sin marcar nada elige la fila: %b", m.on)
	}
	if m := send(t, acme, keys("fjj", space, enter)...); m.on != 3 {
		t.Errorf("espacio suma y enter aplica: %b", m.on)
	}
	m := send(t, acme, keys("1nsin-label", tab, back, back, back, back, save)...)
	if m.on != 1 || !strings.Contains(m.flash, "filtro") {
		t.Errorf("guardar un proyecto no cambia el filtro: %b %q", m.on, m.flash)
	}
}

func TestR7CancelarDevuelveLoQueHabia(t *testing.T) {
	m := send(t, start(80, 24, true), keys("1jj2jj", enter)...)
	if m.chosen() != "api-pagos" || m.server != "srv-casa" {
		t.Fatalf("preparación: %q %q", m.chosen(), m.server)
	}
	if n := send(t, m, keys("/yoby", esc)...); n.chosen() != "api-pagos" || n.server != "srv-casa" || n.project != "pagos" {
		t.Errorf("esc en la búsqueda: %q %q %q", n.chosen(), n.project, n.server)
	}
	if n := send(t, m, keys("1/yo", esc)...); n.project != "pagos" || n.server != "srv-casa" {
		t.Errorf("esc en la búsqueda de proyectos: %q %q", n.project, n.server)
	}
	m = send(t, start(80, 24, true), keys("jj", esc)...)
	if m.cursor != 2 {
		t.Errorf("esc no mueve el cursor: %d", m.cursor)
	}
	if m = send(t, start(80, 24, true), keys("/pagos-l", enter)...); m.filter != "" || m.chosen() != "pagos-local" {
		t.Errorf("al aceptar termina la búsqueda y queda lo elegido: %q %q", m.filter, m.chosen())
	}
}

func TestR9ReintentarUnServidorCaido(t *testing.T) {
	m := start(120, 30, true)
	m = m.follow("infra")
	nm, cmd := m.Update(r("r")[0])
	if out := screen(nm.(model)); cmd == nil || !strings.Contains(out, "consultando") {
		t.Errorf("r debía volver a consultar:\n%s", out)
	}
}

func TestR10IdentidadSinElegir(t *testing.T) {
	m := send(t, start(120, 30, true), keys("1/fac", enter, "n", save)...)
	if m.form == nil || m.form.err == "" || m.find("facturas") >= 0 {
		t.Error("con dos identidades hay que elegir una")
	}
}

func TestR11CreacionFallida(t *testing.T) {
	m := send(t, start(120, 30, true), keys("n", tab, left, save)...)
	i := m.find("yoby")
	if i < 0 || m.wss[i].err == "" {
		t.Fatalf("debía fallar en vps-1: %v", m.names())
	}
	m = send(t, m, r("d")...)
	if m.confirm || m.find("yoby") >= 0 {
		t.Error("lo que no se creó se descarta, no se borra")
	}
}

func TestR12NadaSeSaleNiSeCorta(t *testing.T) {
	send(t, start(80, 24, true), keys("/abcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyz")...)
	send(t, start(80, 24, true), keys("1/abcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyz")...)

	ks := keys("1nx", tab, tab, tab)
	for range 14 {
		ks = append(ks, keys("a/repo", enter)...)
	}
	m := send(t, start(80, 24, true), append(ks, enter)...)
	if out := screen(m); !strings.Contains(out, "‹") {
		t.Errorf("el campo activo quedó fuera de la vista:\n%s", out)
	}

	m = start(80, 24, true)
	m = send(t, m.follow("api-pagos"), r("d")...)
	out := screen(m)
	for _, want := range []string{"catálogo", "3 archivos sin commitear", "srv-casa"} {
		if !strings.Contains(out, want) {
			t.Errorf("al borrar falta %q:\n%s", want, out)
		}
	}
	if out := screen(start(80, 24, true)); !strings.Contains(out, "ayuda") {
		t.Error("? no puede faltar en la barra")
	}
	_ = lipgloss.Width
}
