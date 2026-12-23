package main

import (
	"strings"
	"testing"
)

func deskStart() model {
	m := start(80, 24, true)
	m.v5 = true
	return m
}

func TestFiltrarSinPerderElLugar(t *testing.T) {
	m := send(t, deskStart(), keys("jf", "j", space, tab, "j", space, tab, "j", space)...)
	if m.chosen() != "pagos-local" || len(m.visible()) != 1 {
		t.Fatal("la vista previa debe combinar acme, pagos y laptop")
	}
	cancel := send(t, m, esc)
	if cancel.chosen() != "api-pagos" || len(cancel.visible()) != 7 || cancel.scope() != "" {
		t.Fatal("cancelar debe recuperar la lista y su selección")
	}
	m = send(t, m, keys(enter, "/api")...)
	if len(m.visible()) != 0 {
		t.Fatal("buscar no debe ampliar el filtro")
	}
	m = send(t, m, esc, esc)
	if len(m.visible()) != 3 || m.scope() != "#acme" || m.chosen() != "pagos-local" {
		t.Fatal("esc debe conservar la label y el workspace")
	}
	for _, k := range []string{"f", "p"} {
		panel := screen(send(t, m, r(k)...))
		if strings.Contains(panel, "globex") || strings.Contains(panel, "vps-1") {
			t.Fatal("abrir el panel muestra otro cliente")
		}
	}
	m = send(t, m, keys("flk", enter)...)
	if m.scope() != "" || len(m.visible()) != 7 {
		t.Fatal("solo al elegir todas se quita la label")
	}
}

func TestProyectosDesdeElWorkspace(t *testing.T) {
	m := send(t, deskStart(), keys("jpe")...)
	if m.form == nil || m.form.edit != "pagos" {
		t.Fatal("p e debe editar el proyecto del workspace seleccionado")
	}
	m = send(t, m, keys("2", save, esc)...)
	if m.projectOf("pagos").label != "acme2" || m.chosen() != "api-pagos" || m.scope() != "" {
		t.Fatal("editar el proyecto no debe filtrar la lista")
	}
	m = send(t, m, keys("p/fac", enter, enter)...)
	if m.form == nil || !m.form.workspace || m.form.get("proyecto") != "facturas" {
		t.Fatal("enter en un proyecto vacío debe proponer su primer workspace")
	}
	m = send(t, m, esc)
	if !strings.Contains(screen(m), "borrar") || !strings.Contains(screen(m), "crear workspace") {
		t.Fatal("las acciones de un proyecto vacío deben caber a 80×24")
	}
	m = send(t, m, keys(esc, "pnportal", save, enter, save)...)
	if m.chosen() != "portal" || m.count("portal") != 1 || m.drawer.panel != "" {
		t.Fatal("crear proyecto y primer workspace debe terminar en la lista")
	}
}

func TestBorrarSoloProyectoVacio(t *testing.T) {
	m := send(t, deskStart(), keys("pd")...)
	if m.drawer.deleting || m.count("yoby") != 2 {
		t.Fatal("no se puede borrar un proyecto con workspaces")
	}
	m = send(t, m, keys("jjdfactura", enter)...)
	if !m.drawer.deleting || len(m.projects) != 6 {
		t.Fatal("no basta un prefijo del nombre")
	}
	m = send(t, m, keys("s", enter, esc)...)
	if len(m.projects) != 5 || m.chosen() != "yoby-main" {
		t.Fatal("eliminar un proyecto vacío no debe mover la selección")
	}
}
