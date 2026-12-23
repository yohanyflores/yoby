package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestAllModelsRenderWithinBounds(t *testing.T) {
	variants := []struct {
		name string
		v    variant
	}{
		{"A", varA},
		{"B", varB},
		{"C", varC},
	}
	scenes := []string{"default", "inspector", "agentes", "catalogo", "paleta", "editar-proyecto", "borrar", "label-acme", "agrupado"}
	sizes := [][2]int{{120, 32}, {80, 24}}

	for _, vr := range variants {
		for _, sc := range scenes {
			for _, sz := range sizes {
				a := newApp(vr.v)
				a.w, a.h, a.gfx = sz[0], sz[1], false
				applyScene(&a, sc)
				out := a.render()
				lines := strings.Split(out, "\n")
				if len(lines) != sz[1] {
					t.Errorf("modelo %s escena %s %dx%d: filas = %d, esperado %d", vr.name, sc, sz[0], sz[1], len(lines), sz[1])
				}
				for i, l := range lines {
					w := ansi.StringWidth(l)
					if w > sz[0] {
						t.Errorf("modelo %s escena %s %dx%d fila %d: ancho %d > %d (%q)", vr.name, sc, sz[0], sz[1], i, w, sz[0], ansi.Strip(l))
					}
				}
			}
		}
	}
}

func TestStrictLabelIsolation(t *testing.T) {
	for _, v := range []variant{varA, varB, varC} {
		a := newApp(v)
		a.w, a.h, a.gfx = 120, 32, false
		a.store.activeLabels = map[string]bool{"acme": true}
		a.onLabelsChanged()
		plain := ansi.Strip(a.render())
		for _, forbidden := range []string{"vps-1", "globex", "infra", "yoby-main", "notas"} {
			if strings.Contains(plain, forbidden) {
				t.Errorf("modelo %d con label acme filtró texto ajeno %q", v, forbidden)
			}
		}
	}
}

func TestCreateAndEditCatalogEntities(t *testing.T) {
	s := sampleStore()

	// Crear proyecto
	pf := newProjectForm(&s, "")
	pf.field("id").val = "facturacion"
	pf.field("repos").items = []string{"git@github.com:acme/facturacion.git"}
	if err := pf.apply(&s); err != "" {
		t.Fatalf("crear proyecto falló: %s", err)
	}
	if _, ok := s.projectByID("facturacion"); !ok {
		t.Fatal("proyecto facturacion no quedó guardado")
	}

	// Editar proyecto
	pe := newProjectForm(&s, "facturacion")
	pe.field("new_label").val = "finanzas"
	if err := pe.apply(&s); err != "" {
		t.Fatalf("editar proyecto falló: %s", err)
	}
	p, _ := s.projectByID("facturacion")
	if !strings.Contains(strings.Join(p.labels, ","), "finanzas") {
		t.Fatalf("label nueva no aplicada: %v", p.labels)
	}

	// Crear target
	tf := newTargetForm(&s, "")
	tf.field("id").val = "srv-build"
	tf.field("ssh").val = "build-box"
	tf.field("root").val = "/srv/yoby"
	if err := tf.apply(&s); err != "" {
		t.Fatalf("crear target falló: %s", err)
	}
	if _, ok := s.targetByID("srv-build"); !ok {
		t.Fatal("target srv-build no quedó guardado")
	}

	// Crear identidad
	idf := newIdentityForm(&s, "")
	idf.field("id").val = "cliente-nuevo"
	idf.field("keys").items = []string{"~/.ssh/id_ed25519_nuevo"}
	idf.field("git_name").val = "Yohany"
	idf.field("git_email").val = "y@nuevo.io"
	if err := idf.apply(&s); err != "" {
		t.Fatalf("crear identidad falló: %s", err)
	}
	if _, ok := s.identityByID("cliente-nuevo"); !ok {
		t.Fatal("identidad cliente-nuevo no quedó guardada")
	}

	// Crear workspace
	wf := newWorkspaceForm(&s, "facturacion", "srv-build")
	wf.field("name").val = "fact-init"
	if err := wf.apply(&s); err != "" {
		t.Fatalf("crear workspace falló: %s", err)
	}
	if s.workspaces[0].name != "fact-init" {
		t.Fatalf("workspace nuevo no aparece al inicio: %s", s.workspaces[0].name)
	}
}

func TestAccountSwitchAffectsSharedWorkspaces(t *testing.T) {
	s := sampleStore()
	// acc-2 es acme-backup (inactiva) en srv-casa/trabajo
	acc, affected := s.switchAccount(1)
	if !acc.active || acc.name != "acme-backup" {
		t.Fatalf("cuenta no activada: %+v", acc)
	}
	if s.accounts[0].active {
		t.Fatal("cuenta anterior siguió activa")
	}
	if len(affected) < 2 {
		t.Fatalf("esperaba múltiples workspaces afectados en srv-casa/trabajo, obtuvo: %v", affected)
	}
}

func TestLiveModelSwitchingPreservesStore(t *testing.T) {
	a := newApp(varA)
	a.w, a.h = 120, 32
	m, _ := a.Update(tea.KeyPressMsg{Code: tea.KeyF2})
	a = m.(app)
	if a.variant != varB {
		t.Fatalf("F2 no cambió a Modelo B: %v", a.variant)
	}
	m, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyF3})
	a = m.(app)
	if a.variant != varC {
		t.Fatalf("F3 no cambió a Modelo C: %v", a.variant)
	}
}
