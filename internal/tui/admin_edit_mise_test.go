package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// runCeded hace que lo cedido corra de verdad, como con tea.Exec.
func (h *harness) runCeded() {
	h.m.execRun = func(c tea.ExecCommand, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return fn(c.Run()) }
	}
}

// Editar mise.toml desde la ficha: corre con la terminal, relee y dice que
// falta fijar.
func TestEditMiseProject(t *testing.T) {
	f := miseFakeProjs()
	f.misef().edits = func(target string) (commands.MiseEditResult, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for i := range f.projects {
			if f.projects[i].ID == target {
				f.projects[i].Tools = append(f.projects[i].Tools, commands.ProjectTool{Name: "fd", Origin: "manual"})
			}
		}
		return commands.MiseEditResult{Project: target, Path: "projects/" + target + "/mise.toml", Status: commands.MiseEditSaved, ToolsChanged: true}, nil
	}
	h := newHarness(t, f, 120, 36)
	h.runCeded()
	h.toProjectTools("pagos")
	h.keys("space")
	h.pickMenu("adm:edit-mise")
	h.settle()
	if got := f.list(&f.misef().editCalls); !slices.Equal(got, []string{"pagos"}) {
		t.Fatalf("ediciones: %v", got)
	}
	if h.m.notice != "falta fijar: mise.toml de pagos" {
		t.Fatalf("aviso: %q", h.m.notice)
	}
	// Entra en la barra a 80 columnas.
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.screenHas("falta fijar: mise.toml de pagos")
	h.tabHas("fd manual · sin fijar")
}

// Editar el perfil sin cambios: lo dice y relee el perfil.
func TestEditMiseProfileUnchanged(t *testing.T) {
	f := profileFake()
	f.misef().edits = func(string) (commands.MiseEditResult, error) {
		return commands.MiseEditResult{Path: "profile/config.toml", Status: commands.MiseEditUnchanged}, nil
	}
	h := newHarness(t, f, 120, 36)
	h.runCeded()
	h.toAdmin(kindProfile)
	h.settle()
	h.keys("space")
	h.pickMenu("adm:edit-mise")
	h.settle()
	if got := f.list(&f.misef().editCalls); !slices.Equal(got, []string{"profile"}) {
		t.Fatalf("ediciones: %v", got)
	}
	if h.m.notice != "sin cambios: config.toml del perfil" {
		t.Fatalf("aviso: %q", h.m.notice)
	}
}

// Descartado y error: el primero se avisa; el segundo, en una ventana con
// la causa, escapada.
func TestEditMiseDiscardedAndError(t *testing.T) {
	f := miseFakeProjs()
	var fail error
	f.misef().edits = func(target string) (commands.MiseEditResult, error) {
		if fail != nil {
			return commands.MiseEditResult{}, fail
		}
		return commands.MiseEditResult{Project: target, Path: "projects/" + target + "/mise.toml", Status: commands.MiseEditDiscarded}, nil
	}
	h := newHarness(t, f, 120, 36)
	h.runCeded()
	h.toProjectTools("pagos")
	h.keys("space")
	h.pickMenu("adm:edit-mise")
	h.settle()
	if h.m.notice != "descartado: mise.toml de pagos" {
		t.Fatalf("aviso: %q", h.m.notice)
	}
	fail = cmdErr("mise.editor_missing", "el editor no está instalado: mi\x1b[31mcro: revisa VISUAL o EDITOR")
	h.keys("space")
	h.pickMenu("adm:edit-mise")
	h.settle()
	if h.m.mode != modeInfo || h.m.info == nil {
		t.Fatalf("modo %v", h.m.mode)
	}
	got := h.m.info.build(h.m)
	if len(got) != 2 || got[0] != "No se pudo editar projects/pagos/mise.toml" || got[1] != commands.DisplayText("el editor no está instalado: mi\x1b[31mcro: revisa VISUAL o EDITOR") {
		t.Fatalf("ventana: %q", got)
	}
}

// Con fijar en curso no se ofrece editar.
func TestEditMiseBusy(t *testing.T) {
	f := miseFakeProjs()
	f.gate("lock:pagos")
	h := newHarness(t, f, 120, 36)
	h.toProjectTools("pagos")
	h.keys("space")
	h.pickMenu("adm:lock")
	h.keys("space")
	if h.menuHas("adm:edit-mise") {
		t.Fatal("ofrece editar con fijar en curso")
	}
	if cmd := h.m.startEditMise("pagos"); cmd != nil {
		t.Fatal("se lanzó la edición con fijar en curso")
	}
	h.keys("esc")
	f.release("lock:pagos")
	h.settle()
	h.keys("space")
	if !h.menuHas("adm:edit-mise") {
		t.Fatal("no ofrece editar al terminar")
	}
}

// Con un filtro, un error del catálogo no se muestra: puede nombrar algo
// oculto.
func TestEditMiseErrorFiltered(t *testing.T) {
	f := miseFakeProjs()
	f.misef().edits = func(string) (commands.MiseEditResult, error) {
		return commands.MiseEditResult{}, cmdErr("catalog.invalid", "projects/infra/mise.toml: línea 1")
	}
	h := newHarness(t, f, 120, 36)
	h.runCeded()
	h.toProjectTools("pagos")
	h.filterTo("acme")
	h.keys("right")
	h.keys("space")
	h.pickMenu("adm:edit-mise")
	h.settle()
	got := strings.Join(h.m.info.build(h.m), "\n")
	if strings.Contains(got, "infra") || !strings.Contains(got, "yoby project edit-mise pagos") {
		t.Fatalf("ventana: %q", got)
	}
}

// Si no se pudo ceder la terminal, el comando no corrió: es un error, no
// «sin cambios».
func TestEditMiseExecFailed(t *testing.T) {
	f := miseFakeProjs()
	h := newHarness(t, f, 120, 36)
	h.m.execRun = func(_ tea.ExecCommand, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return fn(errors.New("no hay terminal")) }
	}
	h.toProjectTools("pagos")
	h.keys("space")
	h.pickMenu("adm:edit-mise")
	h.settle()
	if h.m.mode != modeInfo || !strings.Contains(strings.Join(h.m.info.build(h.m), " "), "no hay terminal") {
		t.Fatalf("modo %v, aviso %q", h.m.mode, h.m.notice)
	}
	if n := len(f.list(&f.misef().editCalls)); n != 0 {
		t.Fatalf("ediciones: %d", n)
	}
}

// Con un nombre largo, a 80 columnas se sigue viendo que falta fijar.
func TestEditMiseNoticeLongName(t *testing.T) {
	h := newHarness(t, miseFakeProjs(), 80, 24)
	h.toAdmin(kindProjects)
	h.settle()
	h.m.editMiseDone(editMiseDoneMsg{project: "servicio-facturacion",
		res: commands.MiseEditResult{Status: commands.MiseEditSaved, ToolsChanged: true}})
	h.screenHas("falta fijar")
}
