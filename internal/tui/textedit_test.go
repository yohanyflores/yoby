package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// El editor de una línea: ← → mueven, inicio y fin saltan, lo escrito entra
// en el cursor, ⌫ borra lo de antes y supr lo de después.
func TestEditText(t *testing.T) {
	type step struct {
		key  string
		want string
		back int
	}
	run := func(start string, steps []step) {
		t.Helper()
		v, b := start, 0
		for _, s := range steps {
			v, b, _, _ = editText(v, b, keyMsg(s.key))
			if v != s.want || b != s.back {
				t.Fatalf("%q tras %q: %q con %d atrás, quiero %q con %d", start, s.key, v, b, s.want, s.back)
			}
		}
	}
	run("vps", []step{
		{"left", "vps", 1}, {"left", "vps", 2}, {"x", "vxps", 2},
		{"backspace", "vps", 2}, {"delete", "vs", 1}, {"home", "vs", 2},
		{"-", "-vs", 2}, {"end", "-vs", 0}, {"right", "-vs", 0},
		{"ctrl+a", "-vs", 3}, {"left", "-vs", 3}, {"backspace", "-vs", 3},
		{"ctrl+e", "-vs", 0}, {"delete", "-vs", 0},
	})
	run("ñandú", []step{{"left", "ñandú", 1}, {"backspace", "ñanú", 1}, {"d", "ñandú", 1}})
	// Una tecla que no edita no cambia nada.
	if _, _, handled, _ := editText("x", 0, keyMsg("up")); handled {
		t.Fatal("↑ cuenta como edición")
	}
}

// El cursor se dibuja sobre el carácter, o al final; si no entra, se ve la
// parte del cursor.
func TestTextSegs(t *testing.T) {
	plain := func(segs []seg) string {
		var b strings.Builder
		for _, s := range segs {
			b.WriteString(s.t)
		}
		return ansi.Strip(b.String())
	}
	if got := plain(textSegs("abc", 0, 10, sText, cBrand)); got != "abc " {
		t.Fatalf("al final = %q", got)
	}
	if got := plain(textSegs("abc", 2, 10, sText, cBrand)); got != "abc" {
		t.Fatalf("en medio = %q", got)
	}
	long := strings.Repeat("a", 30) + "XYZ" + strings.Repeat("b", 30)
	got := plain(textSegs(long, 31, 12, sText, cBrand))
	if !strings.Contains(got, "XY") || len([]rune(got)) > 12 {
		t.Fatalf("largo = %q", got)
	}
}

// En un formulario: corregir el principio sin borrar todo.
func TestFormCursor(t *testing.T) {
	f := targetsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.keys("n")
	h.typeField("nombre", "vps3")
	h.keys("left", "-")
	if got := h.m.form.get("nombre"); got != "vps-3" {
		t.Fatalf("insertar en medio dejó %q", got)
	}
	h.typeField("ssh", "x")
	h.keys("home", "-")
	if got := h.m.form.get("ssh"); got != "-x" {
		t.Fatalf("inicio y escribir dejó %q", got)
	}
	h.keys("delete", "end", "backspace")
	if got := h.m.form.get("ssh"); got != "" {
		t.Fatalf("supr y ⌫ dejaron %q", got)
	}
	// En una opción, ← → siguen cambiándola.
	f2 := targetsFake()
	f2.thisMachine = ""
	h = newHarness(t, f2, 120, 36)
	h.toAdmin(kindTargets)
	h.keys("n")
	for h.m.form.current() == nil || h.m.form.current().key != "esta" {
		h.keys("tab")
	}
	h.keys("right")
	if got := h.m.form.get("esta"); got != "sí" {
		t.Fatalf("→ en una opción dejó %q", got)
	}
}

// En la búsqueda y en el menú, igual.
func TestSearchAndMenuCursor(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	h.keys("/")
	h.typeText("wb")
	h.keys("left")
	h.typeText("e")
	if h.m.search != "web" || !slices.Equal(h.rowIDs(), []string{"web"}) {
		t.Fatalf("búsqueda %q, filas %v", h.m.search, h.rowIDs())
	}
	h.keys("esc", "space")
	h.typeText("ayda")
	h.keys("left", "left")
	h.typeText("u")
	if h.m.menuText != "ayuda" {
		t.Fatalf("menú = %q", h.m.menuText)
	}
}
