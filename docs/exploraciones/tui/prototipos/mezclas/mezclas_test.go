package main

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var sizes = [][2]int{{80, 24}, {120, 30}, {200, 50}}

func check(t *testing.T, m model, trail string) {
	t.Helper()
	lines := strings.Split(m.render(), "\n")
	if len(lines) != m.h {
		t.Fatalf("%s a %dx%d: %d filas", trail, m.w, m.h, len(lines))
	}
	for i, l := range lines {
		if lipgloss.Width(l) != m.w {
			t.Fatalf("%s a %dx%d: la fila %d mide %d:\n%s", trail, m.w, m.h, i, lipgloss.Width(l), ansi.Strip(l))
		}
	}
}

// settle termina lo que está en curso.
func settle(m model) model {
	for i := 0; i < len(m.s.ws); i++ {
		for id := m.s.ws[i].id; m.ws(id) != nil && m.ws(id).busy(); {
			nm, _ := m.Update(stepMsg{id})
			m = nm.(model)
		}
	}
	for _, s := range m.s.srv {
		if s.asking {
			nm, _ := m.Update(askMsg{s.id})
			m = nm.(model)
		}
	}
	return m
}

func do(t *testing.T, m model, keys string) model {
	t.Helper()
	for _, k := range strings.Fields(keys) {
		m = settle(press(m, k))
		check(t, m, k)
	}
	return m
}

func both(t *testing.T, f func(t *testing.T, start func() model)) {
	for _, b := range []bool{false, true} {
		for _, z := range sizes {
			t.Run(map[bool]string{false: "a", true: "b"}[b], func(t *testing.T) { f(t, func() model { return newModel(b, z[0], z[1], z[0] != 200) }) })
		}
	}
}

func TestTeclasAlAzar(t *testing.T) {
	keys := strings.Fields("enter esc tab up down left right backspace space j k h l n e d x o r f / ? : [ ] 1 2 3 4 w p s i a g 5 - ctrl+s ctrl+f ctrl+o ctrl+x ctrl+n j k enter tab")
	both(t, func(t *testing.T, start func() model) {
		rnd := rand.New(rand.NewPCG(1, 2))
		for range 12 {
			m, trail := start(), []string{}
			for range 120 {
				k := keys[rnd.IntN(len(keys))]
				trail = append(trail, k)
				m = press(m, k)
				if rnd.IntN(4) == 0 {
					m = settle(m)
				}
				check(t, m, strings.Join(trail, " "))
			}
		}
	})
}

// Con acme elegida no aparece nada de otro cliente en ninguna pantalla.
func TestElFiltroNoTieneFugas(t *testing.T) {
	both(t, func(t *testing.T, start func() model) {
		m := start()
		if m.b {
			m = do(t, m, "ctrl+f j enter")
		} else {
			m = do(t, m, "f j enter")
		}
		if m.on != 1 {
			t.Fatalf("labels = %b", m.on)
		}
		admin := do(t, m, "tab")
		screens := map[string]model{"día": m, "administrar": admin, "ayuda": do(t, admin, "?")}
		for i, k := range []string{"w", "p", "s", "i"} {
			e := do(t, admin, "space "+k)
			if e.kind != kind(i) {
				t.Fatalf("espacio %s llevó a %s", k, plural[e.kind])
			}
			for range 4 {
				for _, extra := range []string{"enter", "l ]", "space", "space d", "n", "e", "r"} {
					s := do(t, e, extra)
					screens[plural[i]+" "+e.cur[i]+" "+extra] = s
					if s.ov == ovForm {
						for _, f := range s.form.fields {
							for _, o := range f.opts {
								if o == "globex" || o == "personal" || f.key == "servidor" && o == "vps-1" {
									t.Errorf("el formulario ofrece %s", o)
								}
							}
						}
					}
				}
				e = do(t, e, "j")
			}
		}
		for name, s := range screens {
			out := ansi.Strip(s.render())
			for _, secret := range []string{"globex", "personal", "infra", "vps-1", "notas", "yoby-"} {
				if strings.Contains(out, secret) {
					t.Fatalf("%s: se ve %q:\n%s", name, secret, out)
				}
			}
		}
	})
}

func TestDiaADia(t *testing.T) {
	both(t, func(t *testing.T, start func() model) {
		// Al entrar, enter va a lo último encendido.
		if m := do(t, start(), "enter"); !strings.Contains(m.flash, "ventana de yoby-main") {
			t.Errorf("enter = %q", m.flash)
		}
		search := "/ +pagos-l enter"
		if start().b {
			search = "+pagos-l enter"
		}
		m := do(t, start(), search)
		if w := m.ws("pagos-local"); w.st != running || w.windows != 1 || m.cur[kWs] != "pagos-local" || m.q != "" {
			t.Errorf("abrir buscando: %+v, elegido %s", w, m.cur[kWs])
		}
		// Apagar pide confirmar.
		stop := "space x"
		if m.b {
			stop = "ctrl+x"
		}
		if m = do(t, m, stop); m.ov != ovStop || m.ws("pagos-local").st != running {
			t.Fatal("apagar pregunta antes")
		}
		if m = do(t, m, "enter"); m.ws("pagos-local").st != stopped {
			t.Error("enter apaga")
		}
	})
}

// Crear, editar y borrar una de cada entidad, sin el CLI ni un TOML.
func TestEntidadesCompletas(t *testing.T) {
	both(t, func(t *testing.T, start func() model) {
		m := do(t, start(), "tab")
		m = do(t, m, "space i n +acme-dev enter +Yo enter +yo@acme.dev enter +~/.ssh/a enter ctrl+s")
		if i := m.ident("acme-dev"); i == nil || i.gitMail != "yo@acme.dev" || !slices.Equal(i.keys, []string{"~/.ssh/a"}) || m.cur[kID] != "acme-dev" {
			t.Fatalf("identidad = %+v", m.s.ids)
		}
		m = do(t, m, "space s n +nas ctrl+s")
		if m.form == nil || m.form.err == "" {
			t.Fatal("un servidor nuevo necesita un alias")
		}
		m = do(t, m, "left enter ctrl+s")
		if s := m.srv("nas"); s == nil || s.ssh != "nas" || s.asking || !strings.Contains(m.flash, "nas responde") {
			t.Fatalf("servidor = %+v, %q", m.s.srv, m.flash)
		}
		m = do(t, m, "space p n +tienda enter +acme enter left enter +git@h:acme/tienda.git ctrl+s")
		if p := m.proj("tienda"); p.label != "acme" || !slices.Equal(p.idents, []string{"acme-dev"}) || len(p.repos) != 1 {
			t.Fatalf("proyecto = %+v", p)
		}
		// Desde el proyecto, un workspace en el servidor nuevo.
		m, _ = m.newForm(kWs, "")
		m = do(t, m, "tab left enter +fix/login ctrl+s")
		w := m.ws("tienda-fix-login")
		if w == nil || w.server != "nas" || w.ident != "acme-dev" || w.repos[0].branch != "fix/login" || w.creating || m.cur[kWs] != w.id || m.kind != kWs {
			t.Fatalf("workspace = %+v en %s", w, plural[m.kind])
		}
		m = do(t, m, "e right ctrl+s")
		if m.ws(w.id).openIn != "panel derecho" {
			t.Error("e edita los ajustes")
		}

		// Nada que esté en uso se borra; después, de abajo hacia arriba, sí.
		for _, k := range []string{"p", "s", "i"} {
			e := do(t, m, "space "+k)
			id := []string{"", "tienda", "nas", "acme-dev"}[e.kind]
			e.cur[e.kind] = id
			if e = do(t, e, "space d right enter"); len(e.usedBy(e.kind, id)) == 0 || !slices.Contains(e.ids(e.kind, ""), id) {
				t.Errorf("se borró %s, que estaba en uso", id)
			}
		}
		for _, x := range []struct{ k, id string }{{"w", w.id}, {"p", "tienda"}, {"s", "nas"}, {"i", "acme-dev"}} {
			m = do(t, m, "space "+x.k)
			m.cur[m.kind] = x.id
			if n := do(t, m, "space d enter"); !slices.Contains(n.ids(n.kind, ""), x.id) {
				t.Errorf("espacio d enter borró %s: cancelar debía venir puesto", x.id)
			}
			if m = do(t, m, "space d right enter"); slices.Contains(m.ids(m.kind, ""), x.id) {
				t.Errorf("no se borró %s", x.id)
			}
		}
	})
}

func TestBorrarConTrabajoEnRiesgo(t *testing.T) {
	both(t, func(t *testing.T, start func() model) {
		m := do(t, start(), "tab space w")
		m.cur[kWs] = "api-pagos"
		if n := do(t, m, "space d right enter"); n.ws("api-pagos") == nil {
			t.Error("con trabajo sin subir hay que escribir el nombre")
		}
		if m = do(t, m, "space d +api-pagos enter"); m.ws("api-pagos") != nil {
			t.Error("no se borró")
		}
	})
}

func TestCatalogoVacio(t *testing.T) {
	both(t, func(t *testing.T, start func() model) {
		m := start()
		m.s.ws, m.s.proj = nil, nil
		m = m.settled()
		check(t, m, "vacío")
		m = do(t, m, "tab space w n")
		if m.form == nil || m.form.kind != kProj {
			t.Error("sin proyectos, crear un workspace empieza por el proyecto")
		}
	})
}

// El filtro tiene que verse en la pantalla, no solo existir.
func TestElFiltroSeAnuncia(t *testing.T) {
	both(t, func(t *testing.T, start func() model) {
		m := start()
		lines := strings.Split(ansi.Strip(m.render()), "\n")
		if !strings.Contains(lines[len(lines)-1], "labels") {
			t.Errorf("la barra de abajo no nombra las labels: %q", lines[len(lines)-1])
		}
		open := map[bool]string{false: "f", true: "ctrl+f"}[m.b]
		m = do(t, m, open+" j enter")
		if top := strings.SplitN(ansi.Strip(m.render()), "\n", 2)[0]; !strings.Contains(top, "acme") {
			t.Errorf("arriba no dice el filtro puesto: %q", top)
		}
	})
}
