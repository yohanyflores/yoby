package tui

import (
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// picker es el selector de carpetas de este host (design.md, decisión 13).
// Es del modelo, no de la ficha: lo abre quien necesite una carpeta, con qué
// hacer con la elegida, y al cerrarse todo queda como estaba.
type picker struct {
	title string
	// dir es la carpeta a la vista; loaded dice si ya llegó la primera.
	dir    commands.HostFolderResult
	loaded bool
	rows   []pickRow
	at     int
	hidden bool
	// input es la línea para crear una carpeta o escribir la ruta; nil, ninguna.
	input *pickInput
	err   string
	// seq es el número de la última lectura o creación, del contador del
	// modelo: una respuesta vieja no se muestra, tampoco la de un selector
	// que se cerró y se volvió a abrir.
	seq uint64
	// reading dice que hay una lectura en curso: sin carpeta, «leyendo…» o,
	// si no, que la primera falló.
	reading bool
	pick    func(m *model, path string) tea.Cmd
	// ficha dice que lo abrió la ficha: se cierra con ella.
	ficha bool
	// absolute dice que la carpeta se da como ruta absoluta, sin `~`: la de
	// un repositorio de origen local (design.md, decisión 6). Si no, en la
	// forma de un ajuste.
	absolute bool
	// files dice que se elige un archivo, no una carpeta. Muestra las
	// carpetas para recorrer y los archivos, y no tiene «usar esta carpeta»
	// ni crear carpetas.
	files bool
	// keys dice que el archivo es una llave SSH: sin los `.pub`, porque yoby
	// quiere la privada.
	keys bool
}

// pickRow es una fila del selector: «usar esta carpeta», una carpeta o, al
// elegir un archivo, un archivo.
type pickRow struct {
	use  bool
	file bool
	name string
}

// pickInput es lo que se escribe en el selector.
type pickInput struct {
	path bool // la ruta entera; si no, el nombre de una carpeta nueva
	text string
	back int // el cursor (textedit.go)
}

type (
	// pickReadMsg es una carpeta leída; from es la fila que se elige al
	// llegar (la carpeta de la que se vino o la recién creada).
	pickReadMsg struct {
		seq  uint64
		res  commands.HostFolderResult
		err  error
		from string
	}
	// pickMadeMsg es una carpeta creada, o por qué no.
	pickMadeMsg struct {
		seq  uint64
		name string
		err  error
	}
)

// picking dice si el selector está a la vista y recibe las teclas: no con
// la pregunta de salir encima.
func (m *model) picking() bool { return m.picker != nil && m.mode != modeQuit }

// openPicker abre el selector en start, o en la carpeta más cercana que
// exista; pick recibe la carpeta elegida, en la forma de un ajuste.
func (m *model) openPicker(title, start string, pick func(m *model, path string) tea.Cmd) tea.Cmd {
	m.picker = &picker{title: title, pick: pick}
	return m.readPicker(start, "")
}

// readPicker lee la carpeta dir; la de ahora queda hasta que llega.
func (m *model) readPicker(dir, from string) tea.Cmd {
	p := m.picker
	m.pickSeq++
	p.seq, p.reading = m.pickSeq, true
	seq, ctx, read := p.seq, m.ctx, m.cmds.HostFolder
	return func() tea.Msg {
		res, err := read(ctx, dir)
		return pickReadMsg{seq: seq, res: res, err: err, from: from}
	}
}

func (m *model) pickRead(msg pickReadMsg) {
	p := m.picker
	if p == nil || msg.seq != p.seq {
		return
	}
	p.reading = false
	if msg.err != nil {
		p.err = errorText(msg.err)
		return
	}
	p.dir, p.loaded, p.err = msg.res, true, ""
	p.fill(msg.from)
}

func (m *model) pickMade(msg pickMadeMsg) tea.Cmd {
	p := m.picker
	if p == nil || msg.seq != p.seq {
		return nil
	}
	if msg.err != nil {
		p.err = errorText(msg.err)
		return nil
	}
	p.input = nil
	// Si es oculta, se muestran: la carpeta nueva queda elegida a la vista.
	if strings.HasPrefix(msg.name, ".") {
		p.hidden = true
	}
	return m.readPicker(p.dir.Path, msg.name)
}

// errorText es el mensaje de un error de commands, o el error tal cual.
func errorText(err error) string {
	if e, ok := err.(*commands.Error); ok {
		return e.Message
	}
	return err.Error()
}

// fill arma las filas de la carpeta a la vista y elige la de nombre name, si
// está; si no, la primera.
func (p *picker) fill(name string) {
	p.rows = []pickRow{{use: true}}
	if p.files {
		p.rows = nil
	}
	shown := func(n string) bool { return p.hidden || !strings.HasPrefix(n, ".") }
	for _, e := range p.dir.Entries {
		if e.Dir && shown(e.Name) {
			p.rows = append(p.rows, pickRow{name: e.Name})
		}
	}
	if p.files {
		for _, e := range p.dir.Entries {
			if !e.Dir && shown(e.Name) && !(p.keys && strings.HasSuffix(e.Name, ".pub")) {
				p.rows = append(p.rows, pickRow{file: true, name: e.Name})
			}
		}
	}
	p.at = max(0, slices.IndexFunc(p.rows, func(r pickRow) bool { return !r.use && r.name == name }))
}

// hiddenDirs es cuántas carpetas ocultas no se muestran.
func (p *picker) hiddenDirs() int {
	if p.hidden {
		return 0
	}
	n := 0
	for _, e := range p.dir.Entries {
		if e.Dir && strings.HasPrefix(e.Name, ".") {
			n++
		}
	}
	return n
}

func (m *model) keyPicker(k tea.KeyPressMsg) tea.Cmd {
	p := m.picker
	if k.String() == "ctrl+c" {
		return m.askQuit()
	}
	if in := p.input; in != nil {
		switch k.String() {
		case "esc":
			p.input = nil
			if p.loaded {
				p.err = ""
			}
		case "enter":
			return m.pickSubmit()
		default:
			in.text, in.back, _, _ = editText(in.text, in.back, k)
		}
		return nil
	}
	room := m.pickRoom()
	// move deja la fila en at, dentro de las filas; sin filas (la primera
	// lectura falló o no llegó), en 0.
	move := func(at int) { p.at = max(0, min(at, len(p.rows)-1)) }
	switch k.String() {
	case "esc":
		m.picker = nil
	case "down", "j", "ctrl+n":
		move(p.at + 1)
	case "up", "k", "ctrl+p":
		move(p.at - 1)
	case "pgdown":
		move(p.at + max(1, room-1))
	case "pgup":
		move(p.at - max(1, room-1))
	case "home", "g":
		move(0)
	case "end", "G":
		move(len(p.rows) - 1)
	case "enter", "right", "l":
		return m.pickEnter(k.String() == "enter")
	case "left", "h", "backspace":
		if p.loaded && p.dir.Parent != "" {
			return m.readPicker(p.dir.Parent, filepath.Base(p.dir.Path))
		}
	case "~":
		return m.readPicker("~", "")
	case ".":
		name := ""
		if p.at >= 0 && p.at < len(p.rows) {
			name = p.rows[p.at].name
		}
		p.hidden = !p.hidden
		p.fill(name)
	case "a":
		if p.loaded && !p.files {
			p.input, p.err = &pickInput{}, ""
		}
	case "e":
		// Si la primera lectura falló, su error queda a la vista.
		p.input = &pickInput{path: true, text: p.dir.Short}
		if p.loaded {
			p.err = ""
		}
	}
	return nil
}

// pickEnter entra en la carpeta elegida; ⏎ sobre «usar esta carpeta» la
// elige.
func (m *model) pickEnter(enter bool) tea.Cmd {
	p := m.picker
	if !p.loaded || p.at < 0 || p.at >= len(p.rows) {
		return nil
	}
	r := p.rows[p.at]
	if r.file {
		// Un archivo se elige con ⏎; → no entra en él.
		if !enter {
			return nil
		}
		m.picker = nil
		if p.absolute {
			return p.pick(m, filepath.Join(p.dir.Path, r.name))
		}
		return p.pick(m, filepath.Join(p.dir.Short, r.name))
	}
	if r.use {
		if !enter {
			return nil
		}
		m.picker = nil
		if p.absolute {
			return p.pick(m, p.dir.Path)
		}
		return p.pick(m, p.dir.Short)
	}
	return m.readPicker(filepath.Join(p.dir.Path, r.name), "")
}

// pickSubmit crea la carpeta escrita o elige la ruta escrita; vacío cancela.
func (m *model) pickSubmit() tea.Cmd {
	p := m.picker
	text := strings.TrimSpace(p.input.text)
	if text == "" {
		p.input = nil
		if p.loaded {
			p.err = ""
		}
		return nil
	}
	if p.input.path {
		if p.absolute {
			// La ruta escrita, resuelta tal cual: nunca la carpeta de arriba
			// que exista.
			abs, err := m.cmds.HostPath(text)
			if err != nil {
				p.err = errorText(err)
				return nil
			}
			text = abs
		}
		m.picker = nil
		return p.pick(m, text)
	}
	m.pickSeq++
	p.seq = m.pickSeq
	seq, ctx, dir, mk := p.seq, m.ctx, p.dir.Path, m.cmds.MakeHostFolder
	return func() tea.Msg {
		_, err := mk(ctx, dir, text)
		return pickMadeMsg{seq: seq, name: text, err: err}
	}
}

// pickRoom es cuántas filas de carpetas entran en la ventana.
func (m *model) pickRoom() int { return max(3, m.height-14) }

// pickDownloads abre el selector para la carpeta de descargas del workspace
// de la ficha. Si mientras tanto la ficha se cerró o es de otro, no cambia
// nada.
func (m *model) pickDownloads() tea.Cmd {
	ws := m.ficha.ws
	start := m.ficha.cur().settings.Downloads.Value
	cmd := m.openPicker("carpeta de descargas de "+ws, start, func(m *model, path string) tea.Cmd {
		if m.ficha == nil || m.ficha.ws != ws {
			return nil
		}
		return m.changeSetting(commands.WorkspaceSettingsOptions{Downloads: path})
	})
	m.picker.ficha = true
	return cmd
}
