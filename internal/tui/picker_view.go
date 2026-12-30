package tui

import (
	"fmt"
	"image/color"
	"strconv"

	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// pickerLines es el contenido de la ventana del selector, de bw de ancho, y
// sus filas que responden a un clic.
func (m *model) pickerLines(bw, h int) (title string, lines []string, marks []mark) {
	p := m.picker
	w := bw - 4
	switch {
	case !p.loaded && p.reading:
		lines = append(lines, sMuted.Render("leyendo…"))
	case !p.loaded:
		// La primera lectura falló: solo el error, y ~ o e para seguir.
		lines = append(lines, sSub.Render("~ va al home; e escribe la ruta."))
	default:
		lines = append(lines, sBold.Render(fitLeft(p.dir.Display, w)), "")
		from, to := scroll(len(p.rows), p.at, m.pickRoom())
		if from > 0 {
			lines = append(lines, sMuted.Render(fmt.Sprintf("  ↑ %d más", from)))
		}
		for i := from; i < to; i++ {
			r := p.rows[i]
			var bg color.Color
			cursor := seg{"  ", sText}
			if i == p.at {
				bg, cursor = cSel, seg{"▌ ", sBrand}
			}
			item := seg{"▸ " + commands.HostDisplayName(r.name) + "/", sText}
			switch {
			case r.use:
				item = seg{"✓ usar esta carpeta", sOK}
			case r.file:
				item = seg{"  " + commands.HostDisplayName(r.name), sBold}
			}
			marks = append(marks, mark{len(lines), "prow", strconv.Itoa(i)})
			lines = append(lines, paint(w, bg, cursor, item))
		}
		if to < len(p.rows) {
			lines = append(lines, sMuted.Render(fmt.Sprintf("  ↓ %d más", len(p.rows)-to)))
		}
		switch {
		case p.files && len(p.rows) == 0:
			lines = append(lines, sMuted.Render("  no tiene carpetas ni archivos adentro"))
		case !p.files && len(p.rows) == 1:
			lines = append(lines, sMuted.Render("  no tiene carpetas adentro"))
		}
		if n := p.hiddenDirs(); n > 0 {
			what := fmt.Sprintf("%d carpetas ocultas", n)
			if n == 1 {
				what = "1 carpeta oculta"
			}
			lines = append(lines, sMuted.Render("  "+what+": . las muestra"))
		}
	}
	if in := p.input; in != nil {
		ask := "Nombre de la carpeta nueva, dentro de esta (vacío cancela):"
		if in.path {
			ask = "Ruta de la carpeta, absoluta o con ~/ (vacía cancela):"
			if p.files {
				ask = "Ruta del archivo, absoluta o con ~/ (vacía cancela):"
			}
		}
		lines = append(lines, "")
		for _, l := range wrap(ask, w) {
			lines = append(lines, sSub.Render(l))
		}
		lines = append(lines, paint(w, nil, append([]seg{{"› ", sBrand}}, textSegs(in.text, in.back, w-3, sText, cBrand)...)...))
	}
	if p.err != "" {
		lines = append(lines, "")
		for _, l := range wrap(p.err, w) {
			lines = append(lines, sDanger.Render(l))
		}
	}
	return p.title, lines, marks
}

// fitLeft es s en w celdas: si no entra, se corta por la izquierda, que en
// una ruta es lo menos importante.
func fitLeft(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width("…"+string(r)) > w {
		r = r[1:]
	}
	return "…" + string(r)
}
