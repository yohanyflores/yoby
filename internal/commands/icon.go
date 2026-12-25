package commands

import (
	"bytes"
	"context"
	"image"
	"image/png"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/icon"
	"github.com/yohanyflores/yoby/internal/sys/svg"
)

// IconResult es el ícono de un proyecto listo para mostrar (ADR-0039).
type IconResult struct {
	// Image es el dibujo; nil si no se pudo dibujar, por ejemplo sin
	// rsvg-convert.
	Image image.Image
	// Color es el del ícono, "#rrggbb": existe siempre.
	Color string
}

// ProjectIcon dibuja el ícono raw ("<estilo>:<semilla>", como lo da
// `project list`) de pixels de lado. Nunca falla: lo que no se puede dibujar
// queda sin imagen, y el color sale igual.
func ProjectIcon(ctx context.Context, raw string, pixels int) IconResult {
	return projectIcon(ctx, raw, pixels, svg.ToPNG)
}

func projectIcon(ctx context.Context, raw string, pixels int, toPNG func(context.Context, []byte, int) ([]byte, error)) IconResult {
	ic, err := catalog.ParseIcon(raw)
	if err != nil {
		return IconResult{Color: icon.Fallback}
	}
	text, err := icon.SVG(ic.Style(), ic.Seed(), pixels)
	if err != nil {
		return IconResult{Color: icon.Fallback}
	}
	res := IconResult{Color: icon.Color(text)}
	data, err := toPNG(ctx, []byte(text), pixels)
	if err != nil {
		return res
	}
	if img, err := png.Decode(bytes.NewReader(data)); err == nil {
		res.Image = img
	}
	return res
}

// IconStylesResult son los estilos del ícono de un proyecto que admite el
// catálogo (ADR-0037): los que ofrece el formulario de proyecto del manager.
type IconStylesResult struct {
	Styles []string `json:"styles"`
	// Default es el del proyecto que no declara un ícono.
	Default string `json:"default"`
}

// IconStyles da los estilos del ícono que admite el catálogo.
func IconStyles() IconStylesResult {
	return IconStylesResult{Styles: catalog.IconStyles(), Default: catalog.DefaultIconStyle()}
}
