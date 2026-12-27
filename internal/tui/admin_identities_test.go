package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/commands"
)

// identsFake es dayFake con cliente (una llave que falta), personal (sin
// llaves, permitida por pagos e infra) y vieja (que nada usa).
func identsFake() *fake {
	f := dayFake()
	f.idents = []string{"cliente", "personal", "trabajo", "vieja"}
	a := f.admin()
	a.identInfo["cliente"] = &fakeIdent{
		git:  &commands.GitIdentitySummary{Name: "Ana", Email: "ana@cliente.test"},
		keys: []commands.IdentityKey{{Path: "~/.ssh/cliente", Exists: false}},
	}
	a.identInfo["trabajo"] = &fakeIdent{keys: []commands.IdentityKey{{Path: "~/.ssh/trabajo", Exists: true}}}
	a.identProjects["personal"] = []string{"pagos", "infra"}
	return f
}

// La lista: git y la marca de las llaves que faltan.
func TestAdminIdentityList(t *testing.T) {
	h := newHarness(t, identsFake(), 120, 36)
	h.toAdmin(kindIdentities)
	if got := h.m.adminRows(kindIdentities); !slices.Equal(got, []string{"cliente", "personal", "trabajo", "vieja"}) {
		t.Fatalf("identidades = %v", got)
	}
	h.mustShow("cliente ! llaves", "Ana <ana@cliente.test>", "personal ! llaves")
	if strings.Contains(collapse(h.screen()), "trabajo ! llaves") {
		t.Fatal("trabajo tiene sus llaves y figura con la marca")
	}
	// La ficha: llaves con si existen, y proyectos.
	h.keys("right")
	h.mustShow("git: Ana <ana@cliente.test>", "~/.ssh/cliente", "no existe")
	h.keys("esc")
	h.adminPick("personal")
	h.keys("right")
	h.mustShow("No tiene llaves en esta máquina: e permite agregarlas.")
	h.keys("l")
	h.mustShow("La permiten infra, pagos.", "No se puede borrar mientras algo la use.")
}

// Con un filtro, la ficha cuenta lo oculto y el menú no ofrece borrar.
func TestAdminIdentityHiddenUse(t *testing.T) {
	h := newHarness(t, identsFake(), 120, 36)
	h.filterTo("acme")
	h.toAdmin(kindIdentities)
	h.adminPick("personal")
	h.keys("space")
	for _, it := range h.m.menu() {
		if it.id == "adm:delete" {
			t.Fatal("ofrece borrar personal")
		}
	}
	h.keys("esc", "right", "l")
	h.mustShow("La permiten pagos y uno más fuera del filtro.")
	h.mustNotShow("infra")
}

// Identidad nueva: git junto; el error en sus campos y nada escrito.
func TestAdminIdentityNew(t *testing.T) {
	f := identsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindIdentities)
	h.keys("n")
	h.mustShow("nueva identidad", "git: nombre", "git: correo", "llaves SSH")
	h.typeField("nombre", "otra")
	h.typeField("git-nombre", "Ana")
	h.acceptForm()
	if x := h.m.form.field("git-nombre"); x.err == "" {
		t.Fatal("el error de git no quedó en su campo")
	}
	h.mustShow("van juntos")
	if slices.Contains(f.idents, "otra") {
		t.Fatal("se creó otra")
	}
	h.typeField("git-correo", "ana@otra.test")
	h.typeField("llaves", "~/.ssh/otra")
	h.keys("enter")
	h.acceptForm()
	if got := admCalls(f, "identity add"); len(got) != 2 || got[1] != "identity add otra keys=~/.ssh/otra" {
		t.Fatalf("llamadas = %v", got)
	}
	if h.m.adminSel() != "otra" {
		t.Fatalf("elegido = %q", h.m.adminSel())
	}
}

// Cambiar la llave: se manda solo eso, y se muestran los avisos.
func TestAdminIdentityEditKeys(t *testing.T) {
	f := identsFake()
	f.admin().identNotices = []string{"Las llaves nuevas se usan desde que el agente del perfil vuelve a arrancar: al cerrar todas las ventanas que usan cliente."}
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindIdentities)
	h.keys("e")
	if got := h.m.form.field("llaves").items; !slices.Equal(got, []string{"~/.ssh/cliente"}) {
		t.Fatalf("llaves al abrir = %v", got)
	}
	h.typeField("llaves", "")
	h.keys("backspace")
	h.typeText("~/.ssh/nueva")
	h.acceptForm()
	if got := admCalls(f, "identity edit"); !slices.Equal(got, []string{"identity edit cliente keys=~/.ssh/nueva"}) {
		t.Fatalf("llamadas = %v", got)
	}
	h.mustShow("vuelve a arrancar")
	h.keys("enter")
	if h.m.mode != modeAdmin {
		t.Fatalf("después de cerrar el aviso: modo %v", h.m.mode)
	}
}

// Una llave que no existe: el error en las llaves, y nada cambió.
func TestAdminIdentityMissingKey(t *testing.T) {
	f := identsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindIdentities)
	h.keys("e")
	h.typeField("llaves", "~/.ssh/nada")
	h.keys("enter")
	h.acceptForm()
	x := h.m.form.field("llaves")
	if !strings.Contains(x.err, "~/.ssh/nada") || h.m.form.current() != x {
		t.Fatalf("error de las llaves = %q", x.err)
	}
}

// Editar sin cambios cierra sin llamar al comando.
func TestAdminIdentityEditNothing(t *testing.T) {
	f := identsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindIdentities)
	h.keys("e")
	h.acceptForm()
	if h.m.form != nil || len(admCalls(f, "identity edit")) != 0 {
		t.Fatalf("llamadas = %v", admCalls(f, "identity edit"))
	}
	h.mustShow("no había nada que cambiar en cliente")
}

// Borrar una identidad que nada usa: lo que queda y el aviso de
// reutilización.
func TestAdminIdentityDelete(t *testing.T) {
	f := identsFake()
	f.admin().identInfo["vieja"] = &fakeIdent{keys: []commands.IdentityKey{{Path: "~/.ssh/vieja", Exists: true}}}
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindIdentities)
	h.adminPick("vieja")
	h.keys("space", "d", "enter")
	h.mustShow("¿Borrar la identidad vieja?")
	h.keys("right", "enter")
	h.mustShow("Identidad vieja borrada", "~/.ssh/vieja", "laptop: /srv/laptop/identities/vieja", "vps: /srv/vps/identities/vieja", "volvería a usarlas")
	h.keys("enter")
	if slices.Contains(h.m.adminRows(kindIdentities), "vieja") {
		t.Fatal("la lista sigue mostrando vieja")
	}
}

// Si el filtro cambia antes del resultado, no se nombra lo borrado ni los
// servidores ocultos: se cuentan.
func TestAdminIdentityDeleteOtherFilter(t *testing.T) {
	f := identsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindIdentities)
	h.adminPick("vieja")
	f.gate("delete:vieja")
	h.keys("space", "d", "enter", "right", "enter")
	h.m.applyFilter([]string{"acme"})
	f.release("delete:vieja")
	h.settle()
	h.mustShow("Se borró una identidad del catálogo.", "Pueden quedar sus carpetas en laptop y uno más fuera del")
	h.mustNotShow("vieja", "vps")
}

// Sin identidades, la lista ofrece n.
func TestAdminIdentityEmpty(t *testing.T) {
	f := newFake()
	f.idents = nil
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindIdentities)
	h.mustShow("No hay identidades a la", "n crea la primera")
}

// ctrl+f en las llaves abre el selector en ~/.ssh, con los archivos y sin
// los .pub; ⏎ sobre una llave la agrega.
func TestAdminIdentityPickKey(t *testing.T) {
	f := identsFake()
	h := newHarness(t, f, 120, 36)
	home := os.Getenv("HOME")
	ssh := filepath.Join(home, ".ssh")
	for _, name := range []string{"id_ed25519", "id_ed25519.pub", "trabajo"} {
		if err := os.MkdirAll(ssh, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ssh, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(ssh, "clientes"), 0o700); err != nil {
		t.Fatal(err)
	}
	h.toAdmin(kindIdentities)
	h.keys("n")
	h.typeField("llaves", "")
	h.mustShow("ctrl+f archivo")
	h.send(keyMsgCtrl('f'))
	if h.m.picker == nil || !h.m.picker.files {
		t.Fatal("ctrl+f no abrió el selector de archivos")
	}
	h.mustShow("llave SSH de esta máquina", "~/.ssh", "clientes/", "id_ed25519", "trabajo")
	h.mustNotShow("id_ed25519.pub", "usar esta carpeta", "nueva carpeta")
	// Las carpetas primero; después los archivos, por nombre.
	var names []string
	for _, r := range h.m.picker.rows {
		names = append(names, r.name)
	}
	if !slices.Equal(names, []string{"clientes", "id_ed25519", "trabajo"}) {
		t.Fatalf("filas = %v", names)
	}
	h.keys("down", "enter")
	if h.m.picker != nil {
		t.Fatal("⏎ sobre una llave no cerró el selector")
	}
	if got := h.m.form.field("llaves").items; !slices.Equal(got, []string{"~/.ssh/id_ed25519"}) {
		t.Fatalf("llaves = %v", got)
	}
}

// Un error al borrar que llega con otro filtro no nombra lo borrado, ni en
// la línea para verlo con el CLI.
func TestAdminIdentityDeleteErrorOtherFilter(t *testing.T) {
	f := identsFake()
	f.admin().admErr["identity delete"] = &commands.Error{Code: "catalog.uncommitted", Message: "hay cambios sin registrar: vieja"}
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindIdentities)
	h.adminPick("vieja")
	f.gate("delete:vieja")
	h.keys("space", "d", "enter", "right", "enter")
	h.m.applyFilter([]string{"acme"})
	f.release("delete:vieja")
	h.settle()
	h.mustShow("No se pudo borrar una identidad", "catalog.uncommitted", "yoby identity delete` y su nombre")
	h.mustNotShow("vieja")
}

// La ventana del resultado se arma con el filtro de cuando se ve: si llega
// con el menú de labels abierto y el filtro cambia, no nombra lo borrado.
func TestAdminIdentityDeleteResultWaits(t *testing.T) {
	f := identsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindIdentities)
	h.adminPick("vieja")
	f.gate("delete:vieja")
	h.keys("space", "d", "enter", "right", "enter")
	h.keys("f")
	if h.m.mode != modeFilter {
		t.Fatalf("f no abrió las labels: modo %v", h.m.mode)
	}
	f.release("delete:vieja")
	h.settle()
	if h.m.mode != modeFilter {
		t.Fatalf("el resultado tapó el menú de labels: modo %v", h.m.mode)
	}
	for i, l := range h.m.catalogLabels() {
		h.m.labelAt = i
		if l == "acme" {
			h.keys("space")
		}
	}
	h.keys("enter")
	if h.m.mode != modeInfo {
		t.Fatalf("la ventana del resultado no apareció: modo %v", h.m.mode)
	}
	h.mustShow("Se borró una identidad del catálogo.")
	h.mustNotShow("vieja", "vps")
}

// Una ventana de resultado que no entra se recorre: nada se pierde abajo.
func TestAdminIdentityDeleteResultScroll(t *testing.T) {
	f := identsFake()
	in := &fakeIdent{}
	for i := range 40 {
		in.keys = append(in.keys, commands.IdentityKey{Path: fmt.Sprintf("~/.ssh/llave-de-prueba-%02d", i), Exists: true})
	}
	f.admin().identInfo["vieja"] = in
	h := newHarness(t, f, 80, 24)
	h.toAdmin(kindIdentities)
	h.adminPick("vieja")
	h.keys("space", "d", "enter", "right", "enter")
	h.settle()
	h.mustShow("Identidad vieja borrada", "más · ⏎ cierra")
	h.mustNotShow("volvería a usarlas")
	h.keys("pgdown", "pgdown", "pgdown")
	h.mustShow("volvería a usarlas", "↑ vuelve arriba")
	h.keys("enter")
	if h.m.mode != modeAdmin {
		t.Fatalf("⏎ no cerró la ventana: modo %v", h.m.mode)
	}
}

// Una ruta de llave larga se parte: se ve entera y si existe.
func TestAdminIdentityLongKey(t *testing.T) {
	f := identsFake()
	f.admin().identInfo["cliente"].keys = []commands.IdentityKey{{Path: "~/.ssh/identidades/cliente/produccion/id_ed25519", Exists: false}}
	h := newHarness(t, f, 80, 24)
	h.toAdmin(kindIdentities)
	h.adminPick("cliente")
	h.keys("right")
	h.mustShow("~/.ssh/identidades/cliente/produc", "id_ed25519 no existe")
}
