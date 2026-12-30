package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// portsFake es redFake con configuración y reenvíos vivos: el 5173 «web»
// reenviado y listo, el 8000 sin reenviar, el 3000 reenviado pero sin nada
// que escuche, el 4000 reintentando y el 9229 escondido.
func portsFake() *fake {
	f := fichaFake()
	def := commands.PortConfig{OnAppear: "notify"}
	f.misef().ports["api"] = []commands.ListenedPort{
		{Port: 5173, Scope: "localhost", Listening: true, Reachable: true,
			Config:  commands.PortConfig{Label: "web", LabelFrom: "project", OnAppear: "open", OnAppearFrom: "project"},
			Forward: &commands.LiveForward{Port: 5173, Local: 5174, PID: 321, State: "ready"}},
		{Port: 8000, Scope: "all", Listening: true, Reachable: true, Config: def},
		{Port: 3000, Scope: "none", Config: def, Forward: &commands.LiveForward{Port: 3000, Local: 3000, PID: 7, State: "ready"}},
		{Port: 4000, Scope: "all", Listening: true, Reachable: true, Config: def, Forward: &commands.LiveForward{Port: 4000, Local: 4001, PID: 8, State: "retrying"}},
		{Port: 9229, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "ignore", OnAppearFrom: "workspace", InWorkspace: true}},
	}
	return f
}

// El estado de cada puerto, con su color, el escondido contado y el
// detalle del elegido.
func TestFichaPortsStatus(t *testing.T) {
	h := newHarness(t, portsFake(), 120, 40)
	h.toNetwork()
	h.fichaShows("→ ◐ 127.0.0.1:3000, sin aplicación detrás",
		"→ ◐ 127.0.0.1:4001, reintentando",
		"→ ● 127.0.0.1:5174",
		"8000 todas las interfaces",
		"1 escondido(s)")
	h.mustNotShow("9229")
	// Los dos puntos: origen y reenvío, con la leyenda.
	h.fichaShows("contenedor → este host",
		"○ 3000 no escucha",
		"● 4000 todas las interfaces",
		"● 5173 web solo localhost (con puente)",
		"● 8000 todas las interfaces → ○ sin reenviar",
		"→ ○ sin reenviar")
	// El primero, el 3000: reenviado y roto.
	h.fichaShows("Reenvío: reenviado a 127.0.0.1:3000, listo (proceso 7).")
	// Hasta el 5173: su detalle y ⏎ abre.
	h.keys("down", "down")
	h.fichaShows("El 5173 (web, del proyecto): escucha en solo localhost (con puente).",
		"Al aparecer: reenviarlo y abrir el navegador (del proyecto).",
		"Puerto local: el que elija forward.")
	if !h.barHas("⏎", "abrir") {
		t.Fatalf("barra %q", lastLine(h.screen()))
	}
	h.keys("enter")
	h.settle()
	h.fichaShows("Abierto http://127.0.0.1:5174 en el navegador.")
	if got := h.f.list(&h.f.misef().fwdCalls); !slices.Contains(got, "open api 5173") {
		t.Fatalf("llamadas %v", got)
	}
	// Los colores: verde con aplicación, amarillo sin ella o reintentando,
	// rojo si forward no llega, y sin color lo no reenviado.
	ports := h.f.misef().ports["api"]
	broken := commands.ListenedPort{Port: 9000, Scope: "other", Listening: true, Forward: &commands.LiveForward{Local: 9000, State: "ready"}}
	for _, c := range []struct {
		p    commands.ListenedPort
		want any
	}{{ports[0], sOK}, {ports[1], sSub}, {ports[2], sWarn}, {ports[3], sWarn}, {broken, sDanger},
		{commands.ListenedPort{Port: 1, Scope: "none", Config: commands.PortConfig{Declared: true}}, sDanger}} {
		if st, _ := portStatus(c.p); st.Render("x") != c.want.(interface{ Render(...string) string }).Render("x") {
			t.Errorf("%d: color inesperado", c.p.Port)
		}
	}
}

// Detener un reenvío desde espacio.
func TestFichaPortsStop(t *testing.T) {
	f := portsFake()
	h := newHarness(t, f, 120, 40)
	h.toNetwork()
	h.keys("down", "down", "space")
	h.pickMenu("port:stop:5173")
	h.settle()
	h.fichaShows("Reenvío del 5173 (127.0.0.1:5174) terminado.", "5173 web solo localhost (con puente)")
	if got := f.list(&f.misef().fwdCalls); !slices.Contains(got, "stop api 5173") {
		t.Fatalf("llamadas %v", got)
	}
}

// Reenviar en otro puerto local: la entrada propone el mismo número.
func TestFichaPortsForwardLocal(t *testing.T) {
	f := portsFake()
	h := newHarness(t, f, 120, 40)
	h.toNetwork()
	h.keys("down", "down", "down", "space") // el 8000
	h.pickMenu("port:forward-local:8000")
	if d := h.m.ficha.dlg; d == nil || d.text != "8000" {
		t.Fatalf("ventana = %+v", d)
	}
	h.keys("backspace", "backspace", "backspace", "backspace")
	h.typeText("9000")
	h.keys("enter")
	h.settle()
	if got := f.list(&f.misef().fwdCalls); !slices.Contains(got, "window api 8000:9000") {
		t.Fatalf("llamadas %v", got)
	}
}

// Configurar desde la ficha: nombre, puerto local, al aparecer y quitar lo
// del workspace.
func TestFichaPortsConfigure(t *testing.T) {
	f := portsFake()
	h := newHarness(t, f, 120, 40)
	h.toNetwork()
	h.keys("down", "down", "down") // el 8000
	h.keys("space")
	h.pickMenu("port:label:8000")
	h.typeText("api")
	h.keys("enter")
	h.settle()
	h.fichaShows("Guardado en api: el 8000.", "8000 api todas las interfaces", "→ ✕ sin reenviar (definido)")

	h.keys("space")
	h.pickMenu("port:local:8000")
	h.typeText("9100")
	h.keys("enter")
	h.settle()
	h.fichaShows("Puerto local: 9100 (del workspace).")

	h.keys("space")
	h.pickMenu("port:appear:8000")
	h.keys("down", "down", "enter") // forward
	h.settle()
	h.fichaShows("Al aparecer: reenviarlo (del workspace).")

	h.keys("space")
	h.pickMenu("port:reset:8000")
	h.settle()
	edits := f.misef().portEdits
	if len(edits) != 4 || *edits[0].Label != "api" || *edits[1].Local != "9100" || *edits[2].OnAppear != "forward" || !edits[3].Reset {
		t.Fatalf("cambios = %+v", edits)
	}
	h.fichaShows("Al aparecer: avisar (por defecto).")
}

// Al aparecer: la primera consulta es la base; después, notify avisa y
// marca, forward y open reenvían (open con el navegador).
func TestFichaPortsAppear(t *testing.T) {
	f := fichaFake()
	f.misef().ports["api"] = []commands.ListenedPort{{Port: 8000, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "forward"}}}
	h := newHarness(t, f, 120, 40)
	h.toNetwork()
	// Ya escuchaba: no se reenvía solo.
	if got := f.list(&f.misef().fwdCalls); slices.ContainsFunc(got, func(c string) bool { return c[:6] == "window" }) {
		t.Fatalf("reenvió lo que ya escuchaba: %v", got)
	}
	mf := f.misef()
	f.mu.Lock()
	mf.ports["api"] = append(mf.ports["api"],
		commands.ListenedPort{Port: 5173, Scope: "localhost", Listening: true, Reachable: true, Config: commands.PortConfig{Label: "web", OnAppear: "open"}},
		commands.ListenedPort{Port: 6006, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "notify"}},
		commands.ListenedPort{Port: 7000, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "forward"}},
	)
	f.mu.Unlock()
	h.tickNet()
	got := f.list(&f.misef().fwdCalls)
	if !slices.Contains(got, "window api 7000") || !slices.Contains(got, "window api 5173") || slices.Contains(got, "window api 8000") || slices.Contains(got, "window api 6006") {
		t.Fatalf("llamadas %v", got)
	}
	if !f.misef().lastOpenBrowser["5173"] || f.misef().lastOpenBrowser["7000"] {
		t.Fatalf("navegador = %v", f.misef().lastOpenBrowser)
	}
	h.fichaShows("6006 nuevo todas las interfaces")
}

// Notify avisa con el nombre; con el workspace apagado no se consulta.
func TestFichaPortsNotify(t *testing.T) {
	f := fichaFake()
	f.misef().ports["api"] = []commands.ListenedPort{}
	h := newHarness(t, f, 120, 40)
	h.toNetwork()
	mf := f.misef()
	f.mu.Lock()
	mf.ports["api"] = []commands.ListenedPort{{Port: 5173, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{Label: "web", OnAppear: "notify"}}}
	f.mu.Unlock()
	h.tickNet()
	h.fichaShows("Apareció el 5173 (web).", "5173 web nuevo todas las interfaces")
	// Un tick viejo (de una consulta anterior) no consulta otra vez.
	before := len(f.list(&f.misef().fwdCalls))
	h.send(netTickMsg{ws: "api", visit: h.m.ficha.visit, seq: h.m.ficha.cur().seq - 1})
	if after := len(f.list(&f.misef().fwdCalls)); after != before {
		t.Fatalf("un tick viejo consultó: %d → %d", before, after)
	}
}

// tickNet manda el tick de la consulta periódica de los puertos a la vista.
func (h *harness) tickNet() {
	h.t.Helper()
	h.send(netTickMsg{ws: h.m.ficha.ws, visit: h.m.ficha.visit, seq: h.m.ficha.cur().seq})
}

// Ya reenviado: la ficha lo dice sin abrir otra pestaña.
func TestFichaPortsAlreadyForwarded(t *testing.T) {
	f := redFake()
	f.misef().windowLive = map[string]uint16{"5173": 5174}
	h := newHarness(t, f, 120, 40)
	h.toNetwork()
	h.keys("enter")
	h.settle()
	h.fichaShows("El 5173 ya se reenvía en 127.0.0.1:5174.")
}

// Editar ports.toml desde administrar.
func TestEditPortsProject(t *testing.T) {
	f := miseFakeProjs()
	h := newHarness(t, f, 120, 36)
	h.runCeded()
	h.toProjectTools("pagos")
	h.keys("space")
	h.pickMenu("adm:edit-ports")
	h.settle()
	if got := f.list(&f.misef().editCalls); !slices.Equal(got, []string{"ports:pagos"}) {
		t.Fatalf("ediciones: %v", got)
	}
	if h.m.notice != "guardado: ports.toml de pagos" {
		t.Fatalf("aviso: %q", h.m.notice)
	}
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.screenHas("guardado: ports.toml de pagos")
}

// Agregar un puerto que no escucha: queda definido en rojo y ⏎ lo reenvía,
// que espera a que escuche. Sin puertos, espacio igual ofrece agregar.
func TestFichaPortsAdd(t *testing.T) {
	f := fichaFake()
	f.misef().ports["api"] = []commands.ListenedPort{}
	h := newHarness(t, f, 120, 40)
	h.toNetwork()
	h.fichaShows("espacio: agregar un puerto.")
	h.keys("space")
	h.pickMenu("port:add")
	h.typeText("3000")
	h.keys("enter")
	h.settle()
	h.fichaShows("Definido el 3000 en api: ⏎ lo reenvía.",
		"3000 no escucha", "→ ✕ sin reenviar (definido)",
		"Definido: en el workspace.",
		"⏎ lo reenvía cuando escuche")
	if st, _ := portStatus(f.misef().ports["api"][0]); st.Render("x") != sDanger.Render("x") {
		t.Fatal("el definido sin reenviar no está en rojo")
	}
	if !h.barHas("⏎", "reenviar") {
		t.Fatalf("barra %q", lastLine(h.screen()))
	}
	h.keys("enter")
	h.settle()
	if got := f.list(&f.misef().fwdCalls); !slices.Contains(got, "window api 3000") {
		t.Fatalf("llamadas %v", got)
	}
	// Otra vez el mismo: ya estaba.
	h.keys("space")
	h.pickMenu("port:add")
	h.typeText("3000")
	h.keys("enter")
	h.settle()
	h.fichaShows("El 3000 ya estaba definido en api.")
	// Un número inválido lo dice.
	h.keys("space")
	h.pickMenu("port:add")
	h.typeText("70000")
	h.keys("enter")
	h.settle()
	h.fichaShows("puerto 70000 inválido")
}

// El menú actúa sobre el puerto elegido al abrirlo, aunque la lista cambie
// mientras está abierto; la fila elegida sigue a su puerto.
func TestFichaPortsMenuFollowsPort(t *testing.T) {
	f := portsFake()
	h := newHarness(t, f, 120, 40)
	h.toNetwork()
	h.keys("down", "down") // el 5173
	h.keys("space")
	// Aparece un puerto menor mientras el menú está abierto.
	mf := f.misef()
	f.mu.Lock()
	mf.ports["api"] = append([]commands.ListenedPort{{Port: 1000, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "silent"}}}, mf.ports["api"]...)
	f.mu.Unlock()
	h.tickNet()
	h.settle()
	if r, ok := h.m.selectedRow(); !ok || r.port == nil || r.port.Port != 5173 {
		t.Fatalf("fila elegida = %+v", r)
	}
	h.pickMenu("port:stop:5173")
	h.settle()
	if got := f.list(&mf.fwdCalls); !slices.Contains(got, "stop api 5173") || slices.Contains(got, "stop api 4000") {
		t.Fatalf("llamadas %v", got)
	}
}

// Un corte pasajero (o el workspace apagado) no detiene la consulta
// periódica; una respuesta que llega con otra pestaña a la vista no dispara
// «al aparecer».
func TestFichaPortsKeepsPolling(t *testing.T) {
	f := portsFake()
	h := newHarness(t, f, 120, 40)
	h.toNetwork()
	h.m.netEvery = time.Hour // programa, sin disparar en el test
	st := h.m.ficha.cur()
	cmd := h.m.fichaRead(fichaReadMsg{ws: "api", visit: h.m.ficha.visit, tab: tabNetwork, seq: st.seq,
		err: cmdErr("target.ssh_failed", "se cortó la conexión")})
	if cmd == nil {
		t.Fatal("tras un corte no programó otra consulta")
	}
	h.m.netEvery = 0

	// Pasa a inbox; llega tarde una respuesta de los puertos con un puerto nuevo
	// que se reenvía al aparecer.
	h.keys("right")
	if h.m.ficha.tab == tabNetwork {
		t.Fatal("no cambió de pestaña")
	}
	netSt := h.m.ficha.tabs[tabNetwork]
	netSt.listening = map[uint16]bool{}
	late := commands.ForwardListResult{Workspace: "api", Ports: []commands.ListenedPort{{Port: 7000, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "forward"}}}}
	h.send(fichaReadMsg{ws: "api", visit: h.m.ficha.visit, tab: tabNetwork, seq: netSt.seq, ports: late})
	h.settle()
	if got := f.list(&f.misef().fwdCalls); slices.Contains(got, "window api 7000") {
		t.Fatalf("reenvió con otra pestaña a la vista: %v", got)
	}
}

// open con el reenvío ya vivo, esperando la aplicación: al aparecer, abre
// el navegador. Y un notify junto a un forward conserva su aviso.
func TestFichaPortsAppearOpenLiveAndNotify(t *testing.T) {
	f := fichaFake()
	f.misef().ports["api"] = []commands.ListenedPort{
		{Port: 5173, Scope: "none", Config: commands.PortConfig{OnAppear: "open", Declared: true}, Forward: &commands.LiveForward{Port: 5173, Local: 5174, State: "ready"}},
	}
	h := newHarness(t, f, 120, 40)
	h.toNetwork()
	mf := f.misef()
	f.mu.Lock()
	mf.ports["api"] = []commands.ListenedPort{
		{Port: 5173, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "open", Declared: true}, Forward: &commands.LiveForward{Port: 5173, Local: 5174, State: "ready"}},
		{Port: 6006, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "notify"}},
		{Port: 7000, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "forward"}},
	}
	f.mu.Unlock()
	h.tickNet()
	h.settle()
	got := f.list(&mf.fwdCalls)
	if !slices.Contains(got, "open api 5173") || !slices.Contains(got, "window api 7000") || slices.Contains(got, "window api 5173") {
		t.Fatalf("llamadas %v", got)
	}
	h.fichaShows("Apareció el 6006.", "Apareció el 5173: abierto http://127.0.0.1:5174 en el navegador.")
	// La ficha está a la vista: no hay notificación del escritorio.
	if got := f.list(&f.ctlf().notified); len(got) > 0 {
		t.Fatalf("notificó desde la ficha: %q", got)
	}
}

// Si el workspace se apaga con puertos a la vista, lo dice y deja de ofrecer
// los puertos de antes; ⏎ no reenvía nada.
func TestFichaPortsWorkspaceStops(t *testing.T) {
	f := redFake()
	h := newHarness(t, f, 120, 40)
	h.toNetwork()
	h.fichaShows("5173 solo localhost (con puente)")
	h.m.entries["api"].state = commands.WorkspaceStopped
	h.tickNet()
	h.fichaShows("api está apagado: no hay puertos que ver. r consulta igual.")
	h.mustNotShow("5173 solo localhost")
	before := len(f.list(&f.misef().fwdCalls))
	h.keys("enter")
	h.settle()
	if got := f.list(&f.misef().fwdCalls); len(got) != before {
		t.Fatalf("⏎ con el workspace apagado: %v", got)
	}
}

// open con el reenvío reintentando: se abre cuando queda listo, no antes.
func TestFichaPortsAppearOpenPending(t *testing.T) {
	f := fichaFake()
	cfg := commands.PortConfig{OnAppear: "open", Declared: true}
	set := func(listening bool, state string) {
		mf := f.misef()
		f.mu.Lock()
		scope := "none"
		if listening {
			scope = "all"
		}
		mf.ports["api"] = []commands.ListenedPort{{Port: 5173, Scope: scope, Listening: listening, Reachable: listening, Config: cfg,
			Forward: &commands.LiveForward{Port: 5173, Local: 5174, State: state}}}
		f.mu.Unlock()
	}
	set(false, "retrying")
	h := newHarness(t, f, 120, 40)
	h.toNetwork()
	set(true, "retrying")
	h.tickNet()
	h.settle()
	if got := f.list(&f.misef().fwdCalls); slices.Contains(got, "open api 5173") {
		t.Fatalf("abrió mientras reintentaba: %v", got)
	}
	set(true, "ready")
	h.tickNet()
	h.settle()
	if got := f.list(&f.misef().fwdCalls); !slices.Contains(got, "open api 5173") {
		t.Fatalf("no abrió al quedar listo: %v", got)
	}
}

// Tras un corte, la fila elegida vuelve a su puerto aunque la lista cambie.
func TestFichaPortsSelectionAfterError(t *testing.T) {
	f := portsFake()
	h := newHarness(t, f, 120, 40)
	h.toNetwork()
	h.keys("down", "down") // el 5173
	st := h.m.ficha.cur()
	h.send(fichaReadMsg{ws: "api", visit: h.m.ficha.visit, tab: tabNetwork, seq: st.seq, err: cmdErr("target.ssh_failed", "se cortó")})
	mf := f.misef()
	f.mu.Lock()
	mf.ports["api"] = append([]commands.ListenedPort{{Port: 1000, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "silent"}}}, mf.ports["api"]...)
	f.mu.Unlock()
	h.keys("r")
	h.settle()
	if r, ok := h.m.selectedRow(); !ok || r.port == nil || r.port.Port != 5173 {
		t.Fatalf("fila elegida = %+v", r)
	}
}

// Con el control de api vivo, la ficha no reenvía ni abre lo que aparece:
// lo hace el control; solo lo marca como nuevo. notify sigue igual
// (ADR-0045).
func TestFichaPortsAppearWithControl(t *testing.T) {
	f := fichaFake()
	f.misef().ports["api"] = []commands.ListenedPort{}
	f.ctlf().alive["api"] = true
	h := newHarness(t, f, 120, 40)
	h.toNetwork()
	mf := f.misef()
	f.mu.Lock()
	mf.ports["api"] = []commands.ListenedPort{
		{Port: 5173, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "open"}},
		{Port: 7000, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "forward"}},
		{Port: 6006, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "notify"}},
	}
	f.mu.Unlock()
	h.tickNet()
	if got := f.list(&mf.fwdCalls); slices.ContainsFunc(got, func(c string) bool { return strings.HasPrefix(c, "window") || strings.HasPrefix(c, "open") }) {
		t.Fatalf("la ficha reenvió con el control vivo: %v", got)
	}
	h.fichaShows("Apareció el 6006.", "5173 nuevo todas las interfaces", "7000 nuevo todas las interfaces")
}

// Reenviar a mano con el control vivo: como sin el control.
func TestFichaPortsManualWithControl(t *testing.T) {
	f := redFake()
	f.ctlf().alive["api"] = true
	h := newHarness(t, f, 120, 40)
	h.toNetwork()
	h.keys("enter")
	h.settle()
	if got := f.list(&f.misef().fwdCalls); !slices.ContainsFunc(got, func(c string) bool { return strings.HasPrefix(c, "window api ") }) {
		t.Fatalf("llamadas %v", got)
	}
}

// Cada punto, con su forma y su color: el origen en el contenedor y el
// reenvío en este host.
func TestPortDots(t *testing.T) {
	ready := &commands.LiveForward{Port: 9000, Local: 9001, State: "ready"}
	cases := []struct {
		name           string
		p              commands.ListenedPort
		source, fwd    string
		sStyle, fStyle string
	}{
		{"listo", commands.ListenedPort{Scope: "localhost", Listening: true, Reachable: true, Forward: ready}, "● ", "● ", "ok", "ok"},
		{"otra dirección y no llega", commands.ListenedPort{Scope: "other", Listening: true, Forward: ready}, "◐ ", "✕ ", "warn", "danger"},
		{"sin aplicación detrás", commands.ListenedPort{Scope: "none", Forward: ready}, "○ ", "◐ ", "muted", "warn"},
		{"definido sin reenviar", commands.ListenedPort{Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{Declared: true}}, "● ", "✕ ", "ok", "danger"},
		{"sin reenviar", commands.ListenedPort{Scope: "all", Listening: true, Reachable: true}, "● ", "○ ", "ok", "muted"},
	}
	styles := map[string]string{"ok": sOK.Render("x"), "warn": sWarn.Render("x"), "danger": sDanger.Render("x"), "muted": sMuted.Render("x")}
	for _, c := range cases {
		s, f := sourceDot(c.p), forwardDot(c.p)
		if s.t != c.source || f.t != c.fwd || s.st.Render("x") != styles[c.sStyle] || f.st.Render("x") != styles[c.fStyle] {
			t.Errorf("%s: origen %q, reenvío %q", c.name, s.t, f.t)
		}
	}
}
