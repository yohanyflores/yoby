package tui

import (
	"slices"
	"testing"

	"github.com/yohanyflores/yoby/internal/commands"
)

// Cambiar el lugar: los lugares por su nombre en español, y heredar solo si
// es del workspace.
func TestFichaSettingsOpenIn(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 120, 36)
	h.keys("right", "right", "right", "right", "right")
	h.fichaShows("abrir rutas en panel flotante por defecto", "descargas ~/Downloads/yoby/api por defecto")
	if !h.barHas("⏎", "cambiar…") {
		t.Fatalf("barra %q", lastLine(h.screen()))
	}
	h.keys("enter")
	h.mustShow("panel flotante (floating)", "panel derecho (right)", "panel abajo (down)", "pestaña (tab)")
	h.mustNotShow("heredar")
	h.keys("down", "down", "down", "enter")
	if got := f.list(&f.changed); !slices.Equal(got, []string{"api open_in=tab downloads="}) {
		t.Fatalf("cambios = %v", got)
	}
	h.fichaShows("abrir rutas en pestaña del workspace", "Guardado en local.toml.")
	// Ahora es del workspace: se puede volver a heredar.
	h.keys("enter")
	h.mustShow("heredar")
	h.keys("down", "down", "down", "down", "enter")
	if got := f.list(&f.changed); got[len(got)-1] != "api open_in=inherit downloads=" {
		t.Fatalf("cambios = %v", got)
	}
	h.fichaShows("abrir rutas en panel flotante por defecto")
}

// La carpeta: escribirla (vacía cancela, relativa es un error que no cambia
// nada) y volver a heredar.
func TestFichaSettingsDownloads(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 120, 36)
	h.keys("right", "right", "right", "right", "right")
	h.choose2("downloads")
	// Hereda: va directo al selector; e escribe la ruta, vacía cancela.
	h.keys("enter")
	h.mustShow("carpeta de descargas de api", "✓ usar esta carpeta")
	h.keys("e", "backspace", "enter")
	if h.m.picker == nil || h.m.picker.input != nil || len(f.list(&f.changed)) != 0 {
		t.Fatalf("vacía no canceló: %+v, %v", h.m.picker, f.list(&f.changed))
	}
	h.keys("e", "backspace")
	h.typeText("descargas")
	h.keys("enter")
	if h.m.picker != nil {
		t.Fatal("escribir la ruta no cerró el selector")
	}
	h.fichaShows("tiene que ser absoluta o empezar con ~/", "descargas ~/Downloads/yoby/api por defecto")
	h.keys("enter", "e", "backspace")
	h.typeText("/datos/bajadas")
	h.keys("enter")
	h.fichaShows("descargas /datos/bajadas del workspace")
	// Del workspace: elegir otra o heredar.
	h.keys("enter")
	h.mustShow("elegir otra carpeta", "heredar")
	h.keys("enter")
	if h.m.picker == nil {
		t.Fatal("«elegir otra carpeta» no abrió el selector")
	}
	h.keys("esc", "enter", "down", "enter")
	h.fichaShows("descargas ~/Downloads/yoby/api por defecto")
	if got := f.list(&f.changed); got[len(got)-1] != "api open_in= downloads=inherit" {
		t.Fatalf("cambios = %v", got)
	}
}

// Un error que nombra lo oculto: con un filtro, el de local.toml no se
// muestra entero.
func TestFichaSettingsPrivateError(t *testing.T) {
	f := fichaFake()
	f.remembered = []string{"acme"}
	f.readErr["settings:api"] = &commands.Error{Code: "config.local_invalid", Message: "local.toml: [workspaces.infra] tiene una clave desconocida"}
	h := newHarness(t, f, 120, 36)
	h.keys("right", "right", "right", "right", "right")
	h.fichaShows("No se pudieron leer los ajustes", "config.local_invalid", "yoby catalog validate")
	h.mustNotShow("infra")
}
