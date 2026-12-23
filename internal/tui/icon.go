package tui

import (
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// iconState es el ícono de un proyecto: se pide una vez y llega cuando está.
type iconState struct {
	res  commands.IconResult
	done bool
}

type iconMsg struct {
	project string
	res     commands.IconResult
}

// Tamaños en celdas: el grande de la vista previa y el chico de la lista.
const (
	bigW, bigH     = 8, 4
	smallW, smallH = 2, 1
)

// loadIcons pide los íconos de los proyectos a la vista que faltan. No
// demoran la lista: mientras no llegan, se ve el cuadro de color.
func (m *model) loadIcons() tea.Cmd {
	var cmds []tea.Cmd
	seen := map[string]bool{}
	for _, e := range m.shown() {
		p := m.projects[e.project]
		if p == nil || seen[p.id] || m.icons[p.id] != nil {
			continue
		}
		seen[p.id] = true
		m.icons[p.id] = &iconState{}
		ctx, raw, id, icon := m.ctx, p.icon, p.id, m.cmds.Icon
		cmds = append(cmds, func() tea.Msg {
			return iconMsg{project: id, res: icon(ctx, raw, iconPixels)}
		})
	}
	return tea.Batch(cmds...)
}

// iconOf es el ícono del proyecto, o nada si no llegó.
func (m *model) iconOf(project string) (commands.IconResult, bool) {
	st := m.icons[project]
	if st == nil || !st.done {
		return commands.IconResult{}, false
	}
	return st.res, true
}

// iconColor es el color del proyecto: el de su ícono, o el de reserva.
func (m *model) iconColor(project string) color.Color {
	if res, ok := m.iconOf(project); ok && res.Color != "" {
		return lipgloss.Color(res.Color)
	}
	return cSub
}

// images dice si se dibujan imágenes: no con una ventana del manager
// encima, que quedaría debajo de ellas.
func (m *model) images() bool {
	return m.mode == modeList || m.mode == modeSearch
}

// sharpImages dice si la terminal dibuja imágenes de verdad, no con bloques.
func (m *model) sharpImages() bool {
	return m.imagesKnow && m.imageProto != tea.ImageProtocolHalfBlocks
}

// bigIcon son las filas del ícono grande, y la imagen que va encima si la
// hay. Sin imagen, un bloque del color del proyecto.
func (m *model) bigIcon(project string, x, y int) ([]string, *tea.Image) {
	res, ok := m.iconOf(project)
	if ok && res.Image != nil && m.images() {
		rows := make([]string, bigH)
		for i := range rows {
			rows[i] = strings.Repeat(" ", bigW)
		}
		return rows, &tea.Image{Image: res.Image, Key: "big-" + project, X: x, Y: y, Width: bigW, Height: bigH}
	}
	block := fg(m.iconColor(project)).Render(strings.Repeat("█", bigW))
	rows := make([]string, bigH)
	for i := range rows {
		rows[i] = block
	}
	return rows, nil
}

// smallIcon es el ícono chico de una fila, y la imagen si la terminal la
// dibuja de verdad. Si no, un cuadro del color del proyecto.
func (m *model) smallIcon(project string, x, y int) (seg, *tea.Image) {
	res, ok := m.iconOf(project)
	if ok && res.Image != nil && m.images() && m.sharpImages() {
		return seg{strings.Repeat(" ", smallW), sText}, &tea.Image{Image: res.Image, Key: "small-" + project, X: x, Y: y, Width: smallW, Height: smallH}
	}
	return seg{"■ ", fg(m.iconColor(project))}, nil
}
