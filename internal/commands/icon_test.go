package commands

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"slices"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/icon"
	"github.com/yohanyflores/yoby/internal/sys/svg"
)

// El catálogo admite cada estilo que dibuja DiceBear (ADR-0037).
func TestCatalogAdmitsEveryIconStyle(t *testing.T) {
	for _, style := range icon.Styles() {
		if _, err := catalog.ParseIcon(style + ":pagos"); err != nil {
			t.Errorf("%s: %v", style, err)
		}
	}
}

// Los estilos que se ofrecen son los que acepta el catálogo, con el de por
// defecto entre ellos.
func TestIconStyles(t *testing.T) {
	res := IconStyles()
	if len(res.Styles) == 0 {
		t.Fatal("sin estilos")
	}
	for _, style := range res.Styles {
		if _, err := catalog.ParseIcon(style + ":pagos"); err != nil {
			t.Errorf("%s: %v", style, err)
		}
	}
	if !slices.Contains(res.Styles, res.Default) {
		t.Errorf("el de por defecto %q no está en %v", res.Default, res.Styles)
	}
	pagos, _ := catalog.ParseID("pagos")
	if got := catalog.DefaultIcon(pagos).Style(); got != res.Default {
		t.Errorf("por defecto = %q, el catálogo usa %q", res.Default, got)
	}
	if _, err := catalog.ParseIcon("no-existe:pagos"); err == nil || slices.Contains(res.Styles, "no-existe") {
		t.Error("un estilo que el catálogo rechaza se ofrece")
	}
	// Es una copia: cambiarla no cambia lo que admite el catálogo.
	res.Styles[0] = "otro"
	if IconStyles().Styles[0] == "otro" {
		t.Error("IconStyles devuelve la lista del catálogo, no una copia")
	}
}

func TestProjectIcon(t *testing.T) {
	ctx := context.Background()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 32, 32))); err != nil {
		t.Fatal(err)
	}
	drawn := func(context.Context, []byte, int) ([]byte, error) { return buf.Bytes(), nil }
	res := projectIcon(ctx, "shapes:pagos", 32, drawn)
	if res.Image == nil || res.Image.Bounds().Dx() != 32 || icon.Contrast(res.Color, icon.Background) < icon.MinContrast {
		t.Fatalf("dibujado = %+v", res)
	}
	svgText, _ := icon.SVG("shapes", "pagos", 32)
	if res.Color != icon.Color(svgText) {
		t.Errorf("color = %s", res.Color)
	}

	// Sin rsvg-convert, si falla o si no da un PNG, queda el color.
	for name, toPNG := range map[string]func(context.Context, []byte, int) ([]byte, error){
		"sin el binario": func(context.Context, []byte, int) ([]byte, error) { return nil, svg.ErrUnavailable },
		"falla":          func(context.Context, []byte, int) ([]byte, error) { return nil, errors.New("roto") },
		"no es un PNG":   func(context.Context, []byte, int) ([]byte, error) { return []byte("\x89PNG roto"), nil },
	} {
		got := projectIcon(ctx, "shapes:pagos", 32, toPNG)
		if got.Image != nil || got.Color != res.Color {
			t.Errorf("%s = %+v", name, got)
		}
	}
	// Un ícono que no es válido no hace fallar: es gris.
	if got := projectIcon(ctx, "nada", 32, drawn); got.Image != nil || got.Color != icon.Fallback {
		t.Errorf("inválido = %+v", got)
	}

	// Con el rsvg-convert del sistema, si está.
	t.Setenv("PATH", "/usr/bin:/bin")
	if real := ProjectIcon(ctx, "shapes:pagos", 32); real.Image != nil {
		var c color.Color = real.Image.At(16, 16)
		if _, _, _, a := c.RGBA(); a == 0 {
			t.Error("el centro del ícono es transparente")
		}
	}
}
