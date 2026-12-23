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
	for _, a := range m.s.agents {
		if a.updating {
			nm, _ := m.Update(updatedMsg{a.id()})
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
		// «@proyectos» va a una entidad, como desde el menú de espacio.
		if to, ok := strings.CutPrefix(k, "@"); ok {
			m, _ = m.do("go" + string(rune('0'+slices.Index(plural, to))))
			m = m.settled()
			continue
		}
		m = settle(press(m, k))
		check(t, m, k)
	}
	return m
}

func each(t *testing.T, f func(t *testing.T, start func() model)) {
	for _, z := range sizes {
		t.Run("", func(t *testing.T) { f(t, func() model { return newModel(z[0], z[1], z[0] != 200) }) })
	}
}

func TestTeclasAlAzar(t *testing.T) {
	keys := strings.Fields("enter esc tab up down left right backspace space j k h l n e d x o r u c p s + f / ? : [ ] J K J K a g - ctrl+s j k enter tab space enter")
	each(t, func(t *testing.T, start func() model) {
		rnd := rand.New(rand.NewPCG(1, 2))
		for range 25 {
			m, trail := start(), []string{}
			for range 150 {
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
	each(t, func(t *testing.T, start func() model) {
		m := do(t, start(), "f j enter")
		screens := map[string]model{"día": m, "menú": do(t, m, "space"), "cuentas": do(t, m, "c"), "experiencia": do(t, m, "u"), "todas": do(t, m, "space +todos enter")}
		for _, q := range []string{"glo", "person", "inf", "vps", "nota", "yoby-"} {
			for _, a := range do(t, m, "space +"+q).menu() {
				t.Errorf("espacio %s encuentra %q", q, a.name)
			}
		}
		for i := range kinds {
			e := do(t, m, "@"+plural[i])
			for range 4 {
				for _, extra := range []string{"enter", "l ] j enter", "l ] ] j", "space", "space d enter", "n", "e", "r", "s", "+", "u"} {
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
			for _, secret := range []string{"globex", "personal", "infra", "vps-1", "notas", "yoby-", "yohany-max"} {
				if strings.Contains(out, secret) {
					t.Fatalf("%s: se ve %q:\n%s", name, secret, out)
				}
			}
		}
	})
}

func TestDiaADia(t *testing.T) {
	each(t, func(t *testing.T, start func() model) {
		if m := do(t, start(), "enter"); !strings.Contains(m.flash, "ventana de yoby-main") {
			t.Errorf("enter = %q", m.flash)
		}
		m := do(t, start(), "/ +pagos-l enter")
		if w := m.ws("pagos-local"); w.st != running || w.windows != 1 || m.cur[kWs] != "pagos-local" || m.q != "" {
			t.Errorf("abrir buscando: %+v, elegido %s", w, m.cur[kWs])
		}
		if n := do(t, m, "x"); n.ov != ovNone || !strings.Contains(n.flash, "espacio x") {
			t.Error("x solo avisa")
		}
		if m = do(t, m, "space x enter"); m.ov != ovStop || m.ws("pagos-local").st != running {
			t.Fatal("apagar pregunta antes")
		}
		if m = do(t, m, "enter"); m.ws("pagos-local").st != stopped {
			t.Error("enter apaga")
		}
		if n := do(t, m, "space +apagar-no backspace"); n.mq != "apagar-n" {
			t.Errorf("menú = %q", n.mq)
		}
		if n := do(t, m, "space +encendidos enter enter"); len(n.lit()) != 0 {
			t.Errorf("apagar todos dejó %v", n.lit())
		}
	})
}

// p va al proyecto del workspace elegido; enter en uno vacío propone crear su
// primer workspace; esc desanda el camino.
func TestDelWorkspaceAlProyecto(t *testing.T) {
	each(t, func(t *testing.T, start func() model) {
		m := do(t, start(), "j p")
		if !m.admin || m.kind != kProj || m.cur[kProj] != "pagos" {
			t.Fatalf("p llevó a %s %s", plural[m.kind], m.cur[m.kind])
		}
		if n := do(t, m, "esc"); n.admin || n.cur[kWs] != "api-pagos" {
			t.Error("esc vuelve a api-pagos")
		}
		n := do(t, m, "enter")
		if n.col != 2 || n.ov != ovNone {
			t.Fatal("enter muestra los workspaces de pagos")
		}
		if o := do(t, n, "j enter"); o.ws("pagos-local").windows != 1 {
			t.Error("enter en uno lo abre")
		}
		if o := do(t, n, "esc esc"); o.admin || o.cur[kWs] != "api-pagos" {
			t.Error("dos esc vuelven al día a día")
		}
		f := do(t, m, "j enter")
		if f.ov != ovForm || f.form.kind != kWs || f.form.get("proyecto") != "facturas" {
			t.Fatalf("facturas no tiene workspaces: %+v", f.form)
		}
		if o := do(t, f, "esc"); o.cur[kProj] != "facturas" || o.ov != ovNone {
			t.Error("cancelar deja en facturas")
		}
		f = do(t, f, "tab right ctrl+s")
		if w := f.ws("facturas"); w == nil || w.creating || f.cur[kWs] != "facturas" || f.kind != kWs {
			t.Errorf("no se creó: %+v", f.form)
		}
	})
}

func TestMenuDeEspacio(t *testing.T) {
	each(t, func(t *testing.T, start func() model) {
		m := do(t, start(), "space")
		if len(m.menu()) < 15 {
			t.Error("sin escribir salen todas las acciones")
		}
		// La tecla de una acción la pone primero, aunque otras la contengan.
		for key, want := range map[string]string{"x": "apagar", "d": "borrar", "e": "ajustes", "c": "cuentas de sus agentes"} {
			if got := do(t, m, key).menu()[0].name; got != want {
				t.Errorf("espacio %s = %q, no %q", key, got, want)
			}
		}
		if n := do(t, m, "+fact enter"); !n.admin || n.kind != kProj || n.cur[kProj] != "facturas" {
			t.Errorf("escribir un nombre lleva a él: %s %s", plural[n.kind], n.cur[n.kind])
		}
		if n := do(t, m, "+nuevo space +serv enter"); n.form == nil || n.form.kind != kSrv {
			t.Error("nuevo serv crea un servidor")
		}
		if n := do(t, m, "+zzz enter"); n.ov != ovMenu {
			t.Error("sin coincidencias no hace nada")
		}
	})
}

func TestCuentas(t *testing.T) {
	each(t, func(t *testing.T, start func() model) {
		active := func(m model, agent, server, ident string) (out []string) {
			for _, a := range m.s.accounts {
				if a.agent == agent && a.server == server && a.ident == ident && a.active {
					out = append(out, a.name)
				}
			}
			return out
		}
		// Desde el día a día: c y enter pasan a la otra.
		m := do(t, start(), "j c")
		if m.ov != ovAccounts || !strings.Contains(ansi.Strip(m.render()), "web-landing") {
			t.Fatalf("la ventana dice en qué otros cambia:\n%s", ansi.Strip(m.render()))
		}
		m = do(t, m, "enter")
		if got := active(m, "claude", "srv-casa", "trabajo"); !slices.Equal(got, []string{"acme-backup"}) || !strings.Contains(m.flash, "web-landing") {
			t.Errorf("en uso = %v, %q", got, m.flash)
		}
		if got := active(m, "claude", "laptop", "trabajo"); !slices.Equal(got, []string{"acme-pro"}) {
			t.Errorf("no cambia en otro servidor: %v", got)
		}
		// Desde el agente, y agregar otra.
		m = do(t, m, "@agentes")
		m.cur[kAgent] = "claude · srv-casa"
		m = do(t, m, "enter enter")
		if got := active(m, "claude", "srv-casa", "trabajo"); !slices.Equal(got, []string{"acme-pro"}) {
			t.Errorf("desde el agente = %v", got)
		}
		m = do(t, m, "+ +tercera ctrl+s")
		nm, _ := m.Update(loginMsg{account{"claude", "srv-casa", "trabajo", "tercera", true}})
		if got := active(nm.(model), "claude", "srv-casa", "trabajo"); !slices.Equal(got, []string{"tercera"}) {
			t.Errorf("agregar = %v", got)
		}
	})
}

func TestExperiencia(t *testing.T) {
	each(t, func(t *testing.T, start func() model) {
		m := do(t, start(), "j u")
		if m.ov != ovUpgrade || m.ws("api-pagos").exp != "v5" {
			t.Fatal("u muestra la revisión antes")
		}
		if n := do(t, m, "esc"); n.ws("api-pagos").exp != "v5" || n.ws("api-pagos").st != running {
			t.Error("esc no cambia nada")
		}
		m = do(t, m, "enter")
		if w := m.ws("api-pagos"); w.exp != "v6" || w.prev != "v5" || w.st != stopped {
			t.Errorf("actualizada = %+v", w)
		}
		n := do(t, m, "space +experiencia space +todos enter")
		if n.ov != ovUpgrade || !slices.Equal(n.batch, []string{"web-landing"}) {
			t.Fatalf("todas = %v", n.batch)
		}
		if n = do(t, n, "enter"); len(n.outdated()) != 0 {
			t.Error("quedaron sin actualizar")
		}
		n.cur[kWs] = "api-pagos"
		if n = do(t, n, "space +volver enter enter"); n.ws("api-pagos").exp != "v5" {
			t.Error("volver a la anterior")
		}
	})
}

// Crear, editar y borrar una de cada entidad, sin el CLI ni un TOML.
func TestEntidadesCompletas(t *testing.T) {
	each(t, func(t *testing.T, start func() model) {
		m := do(t, start(), "@identidades n +acme-dev enter +Yo enter +yo@acme.dev enter +~/.ssh/a enter ctrl+s")
		if i := m.ident("acme-dev"); i == nil || i.gitMail != "yo@acme.dev" || !slices.Equal(i.keys, []string{"~/.ssh/a"}) || m.cur[kID] != "acme-dev" {
			t.Fatalf("identidad = %+v", m.s.ids)
		}
		m = do(t, m, "@servidores n +nas enter left enter ctrl+s")
		if s := m.srv("nas"); s == nil || s.ssh != "nas" || s.asking {
			t.Fatalf("servidor = %+v", m.s.srv)
		}
		m = do(t, m, "@proyectos n +tienda enter +acme enter left enter +git@h:acme/tienda.git ctrl+s")
		if p := m.proj("tienda"); p.label != "acme" || !slices.Equal(p.idents, []string{"acme-dev"}) || m.cur[kProj] != "tienda" {
			t.Fatalf("proyecto = %+v", p)
		}
		m = do(t, m, "enter left enter +fix/login ctrl+s")
		w := m.ws("tienda-fix-login")
		if w == nil || w.server != "nas" || w.ident != "acme-dev" || w.creating || m.kind != kWs || m.cur[kWs] != w.id {
			t.Fatalf("workspace = %+v en %s", w, plural[m.kind])
		}
		m = do(t, m, "@agentes n +x right tab left ctrl+s")
		if m.agent("codex · nas") == nil {
			t.Fatalf("agentes = %+v, %+v", m.s.agents, m.form)
		}
		for _, x := range []struct{ k, id string }{{"@proyectos", "tienda"}, {"@servidores", "nas"}, {"@identidades", "acme-dev"}} {
			e := do(t, m, x.k)
			e.cur[e.kind] = x.id
			if e = do(t, e, "space d enter right enter"); !slices.Contains(e.ids(e.kind, ""), x.id) {
				t.Errorf("se borró %s, que estaba en uso", x.id)
			}
		}
		for _, x := range []struct{ k, id string }{{"@workspaces", w.id}, {"@proyectos", "tienda"}, {"@servidores", "nas"}, {"@identidades", "acme-dev"}} {
			m = do(t, m, x.k)
			m.cur[m.kind] = x.id
			if n := do(t, m, "space d enter enter"); !slices.Contains(n.ids(n.kind, ""), x.id) {
				t.Errorf("borró %s: cancelar debía venir puesto", x.id)
			}
			if m = do(t, m, "space d enter right enter"); slices.Contains(m.ids(m.kind, ""), x.id) {
				t.Errorf("no se borró %s", x.id)
			}
		}
	})
}

func TestCatalogoVacio(t *testing.T) {
	each(t, func(t *testing.T, start func() model) {
		m := start()
		m.s.ws, m.s.proj, m.s.agents, m.s.accounts = nil, nil, nil, nil
		m = m.settled()
		check(t, m, "vacío")
		if n := do(t, m, "n"); n.form == nil || n.form.kind != kProj {
			t.Error("sin proyectos, crear un workspace empieza por el proyecto")
		}
		do(t, m, "p c u x space enter esc tab enter esc @workspaces enter esc @agentes enter esc @perfil enter esc u s + l j enter")
	})
}

// Lo que se puede hacer tiene que verse, también a 80x24.
func TestSeAnuncia(t *testing.T) {
	each(t, func(t *testing.T, start func() model) {
		for keys, words := range map[string][]string{"j": {"labels", "proyecto", "cuentas", "más"}, "tab": {"labels", "crear", "más"}} {
			lines := strings.Split(ansi.Strip(do(t, start(), keys).render()), "\n")
			for _, w := range words {
				if !strings.Contains(lines[len(lines)-1], w) {
					t.Errorf("%s: la barra no dice %q: %q", keys, w, lines[len(lines)-1])
				}
			}
		}
	})
}

// Cada entidad está una vez en el panel de la izquierda, sin números, y se
// recorre entera sin salir de la lista.
func TestPanelDeEntidades(t *testing.T) {
	if order := navOrder(); len(order) != int(kinds) || len(slices.Compact(slices.Sorted(slices.Values(order)))) != int(kinds) {
		t.Fatalf("falta o sobra una entidad: %v", order)
	}
	each(t, func(t *testing.T, start func() model) {
		m := do(t, start(), "tab")
		for _, k := range navOrder() {
			if m.kind != k || m.col != 1 {
				t.Fatalf("J llegó a %s, no a %s", plural[m.kind], plural[k])
			}
			for _, l := range strings.Split(ansi.Strip(m.render()), "\n")[1:12] {
				if strings.ContainsAny(string([]rune(l)[:16]), "0123456789") {
					t.Errorf("hay números en el panel: %q", l)
				}
			}
			m = do(t, m, "J")
		}
	})
}

// Todo lo que hoy hace el CLI con lo que administra el manager tiene su lugar.
func TestAccionesDelCLI(t *testing.T) {
	for where, names := range map[string][]string{
		"@workspaces":  {"abrir ventana", "abrir otra", "apagar", "borrar", "ajustes", "experiencia", "cuentas", "puertos", "inbox", "limpiar", "nuevo workspace"},
		"@proyectos":   {"editar", "borrar", "fijar", "importar", "nuevo proyecto"},
		"@servidores":  {"probar", "editar", "borrar", "nuevo servidor"},
		"@identidades": {"editar", "borrar", "nueva identidad"},
		"@agentes":     {"cuentas", "actualizar claude", "guardar", "agregar", "instalar"},
		"@perfil":      {"fijar"},
		"":             {"revisar el catálogo", "actualizar la experiencia de todos", "ir a perfil"},
	} {
		n := do(t, newModel(120, 30, true), "j "+where)
		all := ""
		add := func() {
			for _, a := range n.menu() {
				all += a.name + "\n"
			}
		}
		add()
		if where == "@workspaces" {
			n = do(t, n, "enter") // con una ventana abierta se puede abrir otra
			add()
		}
		for _, want := range names {
			if !strings.Contains(all, want) {
				t.Errorf("%s: falta «%s»", where, want)
			}
		}
	}
	// Los puertos se reenvían desde su pestaña.
	n := do(t, newModel(120, 30, true), "j space +puertos enter j enter")
	if p := n.ws("api-pagos").ports[1]; !p.on || !strings.Contains(n.flash, "9229") {
		t.Errorf("puerto = %+v, %q", p, n.flash)
	}
}

// La pestaña elegida se ve entera, aunque no quepan todas.
func TestPestañaElegidaALaVista(t *testing.T) {
	each(t, func(t *testing.T, start func() model) {
		m := do(t, start(), "j @workspaces")
		m.cur[kWs] = "api-pagos"
		for _, s := range m.sections(kWs, "api-pagos", 40) {
			found := false
			for _, l := range strings.Split(ansi.Strip(m.render()), "\n")[1:10] {
				found = found || strings.Contains(l, s.title)
			}
			if !found {
				t.Errorf("no se ve la pestaña %s:\n%s", s.title, ansi.Strip(m.render()))
			}
			m = do(t, m, "]")
		}
	})
}

// La flecha derecha recorre la ficha sin salir del día a día, y la izquierda
// vuelve a la lista.
func TestLlegarALasPestañas(t *testing.T) {
	each(t, func(t *testing.T, start func() model) {
		m := do(t, start(), "j")
		if !strings.Contains(ansi.Strip(m.render()), "→ ficha") {
			t.Error("la vista previa dice cómo entrar")
		}
		n := do(t, m, "right")
		secs := n.sections(kWs, "api-pagos", 40)
		for i, s := range secs {
			if n.admin || !n.peek || n.cur[kWs] != "api-pagos" || n.tab != i {
				t.Fatalf("pestaña %d, no %d; administrar %v", n.tab, i, n.admin)
			}
			if out := ansi.Strip(n.render()); !strings.Contains(out, "encendidos") || !strings.Contains(out, s.title) {
				t.Errorf("la lista sigue a la vista junto a %s:\n%s", s.title, out)
			}
			n = do(t, n, "right")
		}
		if o := do(t, n, "esc"); o.peek || o.admin || o.cur[kWs] != "api-pagos" {
			t.Error("esc vuelve a la lista")
		}
		for range secs {
			n = do(t, n, "left")
		}
		if n.peek || n.admin {
			t.Error("desde la primera, izquierda vuelve a la lista")
		}
		// Lo de la ficha se usa ahí mismo.
		if o := do(t, m, "right right j enter"); o.admin || !strings.Contains(o.flash, "acme-backup") {
			t.Errorf("cambiar la cuenta desde la ficha: %q", o.flash)
		}
		if o := do(t, m, "space +puertos enter"); o.admin || !o.peek {
			t.Error("espacio puertos tampoco sale del día a día")
		}
		// p sí va a administrar, y esc devuelve a la ficha.
		if o := do(t, m, "right p"); !o.admin || o.kind != kProj {
			t.Error("p va al proyecto")
		} else if o = do(t, o, "esc"); o.admin || !o.peek {
			t.Error("esc vuelve a donde estaba")
		}
	})
}
