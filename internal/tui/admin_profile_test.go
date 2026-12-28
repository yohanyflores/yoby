package tui

import (
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/commands"
)

// profileFake es dayFake con un perfil: ripgrep sin fijar y sin lockfile,
// init.lua reemplazado y .zshrc editado, sin carpetas persistentes.
func profileFake() *fake {
	f := dayFake()
	f.misef().profile = commands.ProfileShowResult{
		ConfigPath: "profile/config.toml", ConfigExists: true,
		Tools: []commands.ProjectTool{{Name: "ripgrep"}},
		Lock:  commands.ProjectLockState{Path: "profile/mise.lock"},
		Dotfiles: []commands.ProfileDotfile{
			{Target: "~/.config/nvim/init.lua", Kind: catalog.DotfileReplace},
			{Target: "~/.zshrc", Kind: catalog.DotfileEdit},
		},
	}
	return f
}

// J desde identidades lleva al perfil, con su única fila elegida; K vuelve.
// Entrar lo lee una vez, sin conectarse a nada.
func TestAdminProfileKeys(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			f := profileFake()
			h := newHarness(t, f, size[0], size[1])
			h.toAdmin(kindIdentities)
			h.keys("J")
			h.settle()
			if h.m.adm.kind != kindProfile || h.m.adminSel() != profileRow {
				t.Fatalf("J: entidad %v, fila %q", h.m.adm.kind, h.m.adminSel())
			}
			if got := h.m.adminRows(kindProfile); !slices.Equal(got, []string{profileRow}) {
				t.Fatalf("filas: %v", got)
			}
			h.mustShow("perfil", "1 de 1")
			if got := slices.DeleteFunc(h.f.list(&h.f.reads), func(r string) bool { return r != "profile" }); len(got) != 1 {
				t.Fatalf("lecturas del perfil: %v", got)
			}
			// J en la última no hace nada; K vuelve a identidades.
			h.keys("J")
			if h.m.adm.kind != kindProfile {
				t.Fatalf("J en la última: %v", h.m.adm.kind)
			}
			h.keys("K")
			if h.m.adm.kind != kindIdentities {
				t.Fatalf("K: %v", h.m.adm.kind)
			}
		})
	}
}

// Un clic en perfil del panel lo elige.
func TestAdminProfileClick(t *testing.T) {
	h := newHarness(t, profileFake(), 80, 24)
	h.toAdmin(kindWorkspaces)
	h.clickOn("akind", strconv.Itoa(int(kindProfile)))
	h.settle()
	if h.m.adm.kind != kindProfile || h.m.adm.col != 1 {
		t.Fatalf("clic: entidad %v, columna %d", h.m.adm.kind, h.m.adm.col)
	}
}

// La ficha: herramientas con si están fijadas, dotfiles con si se editan o
// se reemplazan, y carpetas vacía explicada.
func TestAdminProfileFicha(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			h := newHarness(t, profileFake(), size[0], size[1])
			h.toAdmin(kindProfile)
			h.settle()
			h.keys("right")
			h.mustShow("herramientas", "dotfiles", "carpetas")
			h.tabHas("sin lockfile: hay herramientas sin fijar", "ripgrep sin fijar")
			h.keys("right")
			h.tabHas("~/.config/nvim/init.lua lo reemplaza", "~/.zshrc lo edita")
			h.keys("right")
			h.tabHas("El perfil no declara carpetas persistentes.")
		})
	}
	f := dayFake()
	f.misef().profile = commands.ProfileShowResult{ConfigPath: "profile/config.toml"}
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProfile)
	h.settle()
	h.keys("right")
	h.tabHas("El perfil no declara herramientas: no hay profile/config.toml.")
	h.keys("right")
	h.tabHas("El perfil no declara dotfiles.")
}

// Fijar el perfil: en segundo plano, y al terminar lo vuelve a leer.
func TestAdminProfileLock(t *testing.T) {
	f := profileFake()
	f.gate("lock:profile")
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProfile)
	h.settle()
	h.keys("right")
	h.keys("space")
	h.pickMenu("adm:lock")
	h.tabHas("fijando las herramientas…")
	h.keys("space")
	if h.menuHas("adm:lock") {
		t.Fatal("ofrece fijar otra vez con una en curso")
	}
	h.keys("esc")
	f.release("lock:profile")
	h.settle()
	if h.m.notice != "lockfile del perfil: actualizado" {
		t.Fatalf("aviso: %q", h.m.notice)
	}
	h.tabHas("Lockfile actualizado.", "lockfile completo", "ripgrep fijada")
	if got := f.list(&f.misef().lockCalls); !slices.Equal(got, []string{"profile"}) {
		t.Fatalf("fijados: %v", got)
	}
}

// Sin config.toml no se ofrece fijar, aunque haya un lockfile.
func TestAdminProfileNoConfig(t *testing.T) {
	f := dayFake()
	f.misef().profile = commands.ProfileShowResult{ConfigPath: "profile/config.toml", Lock: commands.ProjectLockState{Path: "profile/mise.lock", Exists: true, Complete: true}}
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProfile)
	h.settle()
	h.keys("right")
	h.keys("space")
	if h.menuHas("adm:lock") {
		t.Fatalf("ofrece fijar sin config.toml: %v", h.m.menu())
	}
	h.keys("esc")
	h.tabHas("Tiene un lockfile sin profile/config.toml")
	// Sin config.toml ni lockfile, también lo dice, y se ofrece editar.
	f.mu.Lock()
	f.misefLocked().profile.Lock.Exists = false
	f.mu.Unlock()
	h.keys("space")
	h.pickMenu("act:refresh")
	h.settle()
	h.tabHas("Sin lockfile: no hace falta, no hay herramientas.", "espacio edita profile/config.toml")
	h.keys("space")
	if !h.menuHas("adm:edit-mise") {
		t.Fatalf("no ofrece editar: %v", h.m.menu())
	}
}

// El perfil se ve con cualquier filtro.
func TestAdminProfileFilter(t *testing.T) {
	h := newHarness(t, profileFake(), 120, 36)
	h.toAdmin(kindProfile)
	h.settle()
	h.filterTo("globex")
	if got := h.m.adminRows(kindProfile); !slices.Equal(got, []string{profileRow}) {
		t.Fatalf("con globex: %v", got)
	}
	h.mustShow("perfil")
}

// Un error al leerlo queda en la ficha.
func TestAdminProfileError(t *testing.T) {
	f := dayFake()
	f.misef().profileErr = cmdErr("catalog.invalid", "profile/yoby.toml: clave desconocida")
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProfile)
	h.settle()
	h.tabHas("No se pudo leer el perfil: profile/yoby.toml: clave desconocida")
}

// r vuelve a leer el perfil.
func TestAdminProfileRefresh(t *testing.T) {
	f := profileFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProfile)
	h.settle()
	f.mu.Lock()
	f.mise.profile.Persist = []commands.ProfilePersisted{{Path: "~/.cache/go-build", Level: catalog.PersistUser}}
	f.mu.Unlock()
	h.keys("r")
	h.settle()
	h.keys("right", "right", "right")
	h.tabHas("~/.cache/go-build nivel user")
}
