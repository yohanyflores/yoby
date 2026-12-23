// Package icon genera el ícono de un proyecto con DiceBear (ADR-0037 y
// ADR-0039): el SVG y su color, sin red y sin procesos externos. Es código
// puro: dibujar el SVG en píxeles lo hace un adaptador de internal/sys.
package icon

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"

	dicebear "github.com/dicebear/dicebear-go/v11"
	"github.com/dicebear/styles/v11"
)

const (
	// Background es el fondo oscuro contra el que se elige el color.
	Background = "#1E1E2E"
	// Fallback es el gris de un ícono sin ningún relleno que se distinga.
	Fallback = "#A6ADC8"
	// MinContrast es el contraste mínimo, como lo mide WCAG, que separa un
	// color del fondo.
	MinContrast = 2.0
)

// Styles son los estilos que trae DiceBear.
func Styles() []string { return styles.All() }

var (
	parsedMu sync.Mutex
	parsed   = map[string]*dicebear.Style{}
)

// style devuelve el estilo ya leído: leerlo valida su definición y lleva más
// que dibujar un ícono.
func style(name string) (*dicebear.Style, error) {
	parsedMu.Lock()
	defer parsedMu.Unlock()
	if s, ok := parsed[name]; ok {
		return s, nil
	}
	def, ok := styles.Get(name)
	if !ok {
		return nil, fmt.Errorf("DiceBear no tiene el estilo %q", name)
	}
	s, err := dicebear.NewStyle([]byte(def))
	if err != nil {
		return nil, fmt.Errorf("el estilo %q de DiceBear no es válido: %w", name, err)
	}
	parsed[name] = s
	return s, nil
}

// SVG genera el ícono de styleName y seed, de size píxeles de lado. La misma
// entrada da siempre el mismo SVG, mientras no cambie la versión de DiceBear.
func SVG(styleName, seed string, size int) (string, error) {
	s, err := style(styleName)
	if err != nil {
		return "", err
	}
	avatar, err := dicebear.NewAvatar(s, map[string]any{"seed": seed, "size": size})
	if err != nil {
		return "", fmt.Errorf("no se pudo generar el ícono %s:%s: %w", styleName, seed, err)
	}
	return avatar.SVG(), nil
}

// fillPattern encuentra los colores de relleno del SVG, como atributo o como
// propiedad de estilo.
var fillPattern = regexp.MustCompile(`(?i)(?:fill|stop-color)\s*(?:=\s*["']|:\s*)(#[0-9a-f]{3,8})\b`)

// Color es el color del ícono, que sale del texto del SVG sin dibujarlo: el
// relleno más usado que se distinga de Background; si ninguno, Fallback. Va
// como "#rrggbb".
func Color(svg string) string {
	counts := map[string]int{}
	var order []string
	for _, m := range fillPattern.FindAllStringSubmatch(svg, -1) {
		c, ok := normalize(m[1])
		if !ok || Contrast(c, Background) < MinContrast {
			continue
		}
		if counts[c] == 0 {
			order = append(order, c)
		}
		counts[c]++
	}
	best := ""
	for _, c := range order {
		if best == "" || counts[c] > counts[best] {
			best = c
		}
	}
	if best == "" {
		return Fallback
	}
	return best
}

// normalize pasa #rgb, #rgba, #rrggbb y #rrggbbaa a #rrggbb. Un color
// transparente no cuenta.
func normalize(hex string) (string, bool) {
	h := strings.ToLower(strings.TrimPrefix(hex, "#"))
	switch len(h) {
	case 3, 4:
		if len(h) == 4 && h[3] == '0' {
			return "", false
		}
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	case 6:
	case 8:
		if h[6:] == "00" {
			return "", false
		}
		h = h[:6]
	default:
		return "", false
	}
	return "#" + h, true
}

// RGB devuelve los componentes de un color "#rrggbb".
func RGB(hex string) (r, g, b uint8, ok bool) {
	h, valid := normalize(hex)
	if !valid {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(h[1:], 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return uint8(v >> 16), uint8(v >> 8), uint8(v), true
}

// Contrast es el contraste entre dos colores, de 1 a 21, como lo mide WCAG.
func Contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func luminance(hex string) float64 {
	r, g, b, ok := RGB(hex)
	if !ok {
		return 0
	}
	channel := func(c uint8) float64 {
		v := float64(c) / 255
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(r) + 0.7152*channel(g) + 0.0722*channel(b)
}
