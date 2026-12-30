package tui

import (
	"context"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// La pestaña inbox (ADR-0048): la vista previa del archivo elegido y lo que
// se hace con él. La comparten la ficha y el control del workspace.

const (
	// previewDelay es cuánto se espera después de la última tecla para pedir
	// una vista previa: recorrer la lista no pide una por fila.
	previewDelay = 150 * time.Millisecond
	// previewCache es cuántas vistas previas se guardan en una visita.
	previewCache = 20
	// uploadedShown es cuántos archivos subidos se nombran.
	uploadedShown = 5
)

// previewState es la vista previa del archivo elegido del inbox, y las que ya
// se vieron en esta visita de la ficha.
type previewState struct {
	visit uint64
	// on dice si hay un archivo con su vista previa a la vista: file, pedido
	// con el número seq; done, si ya respondió.
	on   bool
	file commands.InboxFile
	seq  uint64
	done bool
	res  commands.InboxPreviewResult
	err  *failure
	// cancel corta el pedido en curso.
	cancel context.CancelFunc
	// cache son las ya vistas, de la más vieja a la última.
	cache []previewed
}

// previewed es una vista previa que ya llegó; seq la identifica.
type previewed struct {
	file commands.InboxFile
	seq  uint64
	res  commands.InboxPreviewResult
}

// tabRetry es una acción que falló en la conexión con el target: `t` la
// repite con la terminal cedida.
type tabRetry struct {
	what string
	run  func(ctx context.Context) fichaDoneMsg
}

type (
	// previewTickMsg dice que pasó la espera del pedido seq.
	previewTickMsg struct{ seq uint64 }
	// previewMsg es la respuesta del pedido seq.
	previewMsg struct {
		seq uint64
		res commands.InboxPreviewResult
		err error
	}
)

// stop corta el pedido en curso y suelta el archivo a la vista.
func (p *previewState) stop() {
	if p.cancel != nil {
		p.cancel()
	}
	p.cancel, p.on, p.done, p.err, p.res = nil, false, false, nil, commands.InboxPreviewResult{}
}

// inboxFile es el archivo elegido del inbox, si se ve esa pestaña.
func (m *model) inboxFile() *commands.InboxFile {
	if m.ficha == nil || m.ficha.tab != tabInbox {
		return nil
	}
	if r, ok := m.selectedRow(); ok {
		return r.file
	}
	return nil
}

// syncPreview sigue al archivo elegido: corre después de cada mensaje y, si
// cambió, corta el pedido anterior y programa el suyo.
func (m *model) syncPreview() tea.Cmd {
	p, f := &m.pre, m.ficha
	if f == nil || p.visit != f.visit {
		p.stop()
		*p = previewState{}
		if f == nil {
			return nil
		}
		p.visit = f.visit
	}
	file := m.inboxFile()
	if file != nil {
		f.cur().selFile = file
	}
	if file == nil || previewSpot(m.paneSize()) == spotNone {
		p.stop()
		return nil
	}
	if p.on && p.file.SameFile(*file) {
		return nil
	}
	p.stop()
	p.on, p.file = true, *file
	if i := slices.IndexFunc(p.cache, func(c previewed) bool { return c.file.SameFile(*file) }); i >= 0 {
		c := p.cache[i]
		p.cache = append(slices.Delete(p.cache, i, i+1), c)
		p.seq, p.res, p.done = c.seq, c.res, true
		return nil
	}
	m.seq++
	seq := m.seq
	p.seq = seq
	return tea.Tick(m.previewWait, func(time.Time) tea.Msg { return previewTickMsg{seq: seq} })
}

// previewTick pide la vista previa, si el archivo elegido sigue siendo el
// mismo.
func (m *model) previewTick(msg previewTickMsg) tea.Cmd {
	p := &m.pre
	if !p.on || p.done || p.seq != msg.seq {
		return nil
	}
	ctx, cancel := context.WithCancel(commands.WithoutPrompts(m.ctx))
	p.cancel = cancel
	ws, file, preview := m.ficha.ws, p.file, m.cmds.InboxPreview
	return m.background(func() tea.Msg {
		defer cancel()
		res, err := preview(ctx, ws, file)
		return previewMsg{seq: msg.seq, res: res, err: err}
	})
}

// previewRead guarda la respuesta del último pedido; otra se descarta.
func (m *model) previewRead(msg previewMsg) {
	p := &m.pre
	if !p.on || p.done || p.seq != msg.seq {
		return
	}
	p.done, p.cancel = true, nil
	if msg.err != nil {
		p.err = plainFailure(msg.err)
		return
	}
	p.res = msg.res
	p.cache = append(p.cache, previewed{file: p.file, seq: msg.seq, res: msg.res})
	if n := len(p.cache) - previewCache; n > 0 {
		p.cache = slices.Delete(p.cache, 0, n)
	}
}

// inboxRow es la fila que queda elegida con la lista nueva de st: lo recién
// subido, el archivo que ya estaba elegido, el que lo reemplazó con su nombre
// o, sin ninguno, la fila row.
func (st *tabState) inboxRow(row int) int {
	files := st.inbox.Files
	at := -1
	if st.pick != "" {
		at = slices.IndexFunc(files, func(f commands.InboxFile) bool { return f.Name == st.pick })
	}
	if at < 0 && st.selFile != nil {
		if at = slices.IndexFunc(files, st.selFile.SameFile); at < 0 {
			at = slices.IndexFunc(files, func(f commands.InboxFile) bool { return f.Name == st.selFile.Name })
		}
	}
	if at < 0 {
		return min(row, max(0, len(files)-1))
	}
	st.selFile = &files[at]
	return at
}

// inboxListed pone al día lo que depende de la lista del inbox que acaba de
// llegar.
func (m *model) inboxListed(st *tabState) {
	f := m.ficha
	picked := st.pick != ""
	row := st.inboxRow(f.row)
	st.pick = ""
	if f.tab == tabInbox {
		f.row = row
		if picked {
			f.follow = true
		}
	}
	// Una vista previa que falló se vuelve a pedir.
	if m.pre.err != nil {
		m.pre.stop()
	}
}

// inboxActions son las acciones de la pestaña inbox.
func (m *model) inboxActions() []menuItem {
	f := m.ficha
	if f == nil || f.tab != tabInbox || f.cur().acting {
		return nil
	}
	var out []menuItem
	if file := m.inboxFile(); file != nil {
		// Si la lista cambia con el menú abierto, la acción es sobre el que
		// se vio.
		id, name := file.ID(), commands.InboxDisplayName(file.Name)
		out = append(out,
			menuItem{id: "inbox:open:" + id, key: "enter", name: "abrir en este host: " + name},
			menuItem{id: "inbox:path:" + id, key: "y", name: "copiar su ruta en el contenedor"},
			menuItem{id: "inbox:local:" + id, key: "Y", name: "copiar su ruta en este host"})
	}
	out = append(out,
		menuItem{id: "inbox:upload", key: "u", name: "subir un archivo…"},
		menuItem{id: "inbox:paste", key: "p", name: "subir lo del portapapeles"})
	if len(f.cur().inbox.Files) > 0 && f.cur().loaded {
		key := ""
		if m.control {
			key = "c"
		}
		out = append(out, menuItem{id: "inbox:clean", key: key, name: "limpiar el inbox…"})
	}
	return out
}

// inboxKeys es lo que dicen las barras de abajo de las teclas del inbox.
var inboxKeys = map[string]string{"y": "ruta interna", "Y": "ruta local", "u": "subir", "p": "portapapeles"}

// keyInbox hace lo de la tecla k en la pestaña inbox.
func (m *model) keyInbox(k string) tea.Cmd {
	for _, it := range m.inboxActions() {
		if it.key == k {
			return m.doInbox(it.id)
		}
	}
	return nil
}

// doInbox hace la acción id de inboxActions.
func (m *model) doInbox(id string) tea.Cmd {
	f := m.ficha
	if f == nil || f.tab != tabInbox || f.cur().acting {
		return nil
	}
	parts := strings.SplitN(id, ":", 3)
	if len(parts) == 2 {
		switch parts[1] {
		case "upload":
			return m.pickUpload()
		case "paste":
			return m.pasteToInbox()
		case "clean":
			f.dlg = m.inboxDialog()
		}
		return nil
	}
	for _, r := range m.tabRows() {
		if r.file == nil || r.file.ID() != parts[2] {
			continue
		}
		switch parts[1] {
		case "open":
			return m.openInboxFile(*r.file)
		case "path":
			return m.copyInboxPath(*r.file, false)
		case "local":
			return m.copyInboxPath(*r.file, true)
		}
	}
	f.cur().notice = []note{{st: sSub, text: "Ese archivo ya no está en la lista."}}
	return nil
}

// inboxAct corre una acción del inbox en segundo plano, sin preguntas. La
// lista solo se vuelve a leer si run dice que cambió (pick o changed): si
// falla, sigue sirviendo.
func (m *model) inboxAct(what string, run func(ctx context.Context) (fichaDoneMsg, error)) tea.Cmd {
	f := m.ficha
	st := f.state(tabInbox)
	if st.acting {
		return nil
	}
	st.acting, st.notice, st.retry = true, nil, nil
	ws, visit := f.ws, f.visit
	var do func(ctx context.Context) fichaDoneMsg
	do = func(ctx context.Context) fichaDoneMsg {
		msg, err := run(ctx)
		msg.ws, msg.visit, msg.tab, msg.keep = ws, visit, tabInbox, msg.pick == "" && !msg.changed
		switch {
		case err == nil:
		case ctx.Err() != nil:
			msg.notice = []note{{st: sWarn, text: "Se canceló " + what + "."}}
			msg.retry = &tabRetry{what: what, run: do}
		default:
			msg.notice = []note{errNote(err)}
			if errorCode(err) == "target.ssh_failed" {
				msg.retry = &tabRetry{what: what, run: do}
			}
		}
		return msg
	}
	ctx := commands.WithoutPrompts(m.ctx)
	return m.background(func() tea.Msg { return do(ctx) })
}

// cedeTab repite r con la terminal cedida: lo que pregunte, como la
// passphrase de la llave del target, pregunta aquí (ADR-0038).
func (m *model) cedeTab(r *tabRetry) tea.Cmd {
	f := m.ficha
	st := f.cur()
	st.retry, st.acting, st.notice = nil, true, nil
	ctx, cancel := context.WithCancel(m.ctx)
	run := &cededRun{intro: "yoby: " + r.what + " en esta terminal; Ctrl+C lo cancela.\n", ceding: m.ceding, cancel: cancel}
	// Si la terminal no se pudo ceder, la pestaña no queda «en curso».
	msg := fichaDoneMsg{ws: f.ws, visit: f.visit, tab: f.tab, keep: true, retry: r,
		notice: []note{{st: sWarn, text: "No se pudo usar la terminal."}}}
	run.run = func(io.Writer) { msg = r.run(ctx) }
	exec := tea.Exec
	if m.execRun != nil {
		exec = m.execRun
	}
	return exec(run, func(error) tea.Msg {
		cancel()
		return msg
	})
}

// openInboxFile abre file en este host, como `yoby receive --downloads
// --open`.
func (m *model) openInboxFile(file commands.InboxFile) tea.Cmd {
	ws, cmds, flight, all := m.ficha.ws, m.cmds, m.inflight, m.ctx
	name := commands.InboxDisplayName(file.Name)
	kept := func(p string) []note {
		return []note{{st: sOK, text: "Quedó en " + commands.InboxDisplayName(p) + "."},
			{st: sSub, text: "No se abrió: no es de un tipo que yoby abra directo."}}
	}
	return m.inboxAct("abrir "+name, func(ctx context.Context) (fichaDoneMsg, error) {
		// La notificación con botones de uno que no se abre espera al usuario;
		// la pestaña, y la terminal si está cedida, no: Receive sigue aparte,
		// hasta que el usuario responda o se cierre la TUI.
		own, stop := context.WithCancel(context.WithoutCancel(ctx))
		unhook := context.AfterFunc(ctx, stop)
		where, done := make(chan string, 1), make(chan struct{})
		var res commands.ReceiveResult
		var err error
		if !flight.start() {
			stop()
			return fichaDoneMsg{}, context.Canceled
		}
		go func() {
			defer flight.end()
			defer stop()
			defer close(done)
			defer func() { unhook() }()
			res, err = cmds.Receive(own, commands.ReceiveOptions{Workspace: ws, Path: commands.InboxContainerPath(file.Name), Inbox: &file,
				Downloads: true, Open: true, Kept: func(p string) {
					unhook()
					unhook = context.AfterFunc(all, stop)
					where <- p
				}})
		}()
		select {
		case p := <-where:
			return fichaDoneMsg{notice: kept(p)}, nil
		case <-done:
		}
		switch {
		case err != nil:
			return fichaDoneMsg{}, err
		case res.Open == "none" || res.Open == "":
			return fichaDoneMsg{notice: kept(res.Path)}, nil
		}
		return fichaDoneMsg{notice: []note{{st: sOK, text: "Abierto en este host: quedó en " + commands.InboxDisplayName(res.Path) + "."}}}, nil
	})
}

// copyInboxPath deja en el portapapeles del host la ruta de file: la del
// contenedor o, con host, la de este host.
func (m *model) copyInboxPath(file commands.InboxFile, host bool) tea.Cmd {
	ws, cmds := m.ficha.ws, m.cmds
	what := "copiar la ruta de " + commands.InboxDisplayName(file.Name)
	return m.inboxAct(what, func(ctx context.Context) (fichaDoneMsg, error) {
		res, err := cmds.InboxCopyPath(ctx, commands.InboxCopyOptions{Workspace: ws, File: file, Host: host})
		if err != nil {
			return fichaDoneMsg{}, err
		}
		p := commands.InboxDisplayName(res.Path)
		out := []note{{st: sOK, text: "Ruta copiada: " + p}}
		if !res.Copied {
			out = []note{{st: sText, text: "Ruta: " + p}, {st: sWarn, text: "No se copió: este host no tiene un portapapeles que yoby pueda usar."}}
		}
		if res.Received {
			out = append(out, note{st: sSub, text: "Se trajo a la carpeta de descargas."})
		}
		return fichaDoneMsg{notice: out}, nil
	})
}

// pickUpload abre el selector para subir un archivo de este host. Un enlace
// se confirma antes, con el archivo que se leería.
func (m *model) pickUpload() tea.Cmd {
	ws, cmds := m.ficha.ws, m.cmds
	cmd := m.openPicker("subir al inbox de "+ws, "~", func(m *model, p string) tea.Cmd {
		if m.ficha == nil || m.ficha.ws != ws {
			return nil
		}
		name := commands.InboxDisplayName(path.Base(p))
		return m.inboxAct("subir "+name, func(ctx context.Context) (fichaDoneMsg, error) {
			file, err := cmds.HostFile(ctx, p)
			if err != nil {
				return fichaDoneMsg{}, err
			}
			files := []commands.ClipboardFile{file}
			if file.Linked() {
				return fichaDoneMsg{confirm: files, link: name}, nil
			}
			res, err := cmds.Send(ctx, commands.SendOptions{Workspace: ws, Confirmed: files, NoDeliver: true})
			if err != nil {
				return fichaDoneMsg{}, err
			}
			return uploaded(res), nil
		})
	})
	m.picker.ficha, m.picker.files, m.picker.absolute = true, true, true
	return cmd
}

// upload envía lo de opts al inbox, sin escribir las rutas en ningún lado, y
// deja elegido lo subido.
func (m *model) upload(what string, opts commands.SendOptions) tea.Cmd {
	cmds := m.cmds
	opts.Workspace, opts.NoDeliver = m.ficha.ws, true
	return m.inboxAct(what, func(ctx context.Context) (fichaDoneMsg, error) {
		res, err := cmds.Send(ctx, opts)
		if err != nil {
			return fichaDoneMsg{}, err
		}
		return uploaded(res), nil
	})
}

// uploaded dice qué se subió y dónde quedó en el contenedor.
func uploaded(res commands.SendResult) fichaDoneMsg {
	var msg fichaDoneMsg
	var sent, had []string
	seen := map[string]bool{}
	for _, f := range res.Files {
		// Dos archivos con el mismo contenido quedan en uno.
		if seen[f.Path] {
			continue
		}
		seen[f.Path] = true
		if msg.pick == "" {
			msg.pick = path.Base(f.Path)
		}
		if f.Reused {
			had = append(had, f.Path)
		} else {
			sent = append(sent, f.Path)
		}
	}
	say := func(st lipgloss.Style, one, many string, paths []string) {
		switch {
		case len(paths) == 1:
			msg.notice = append(msg.notice, note{st: st, text: one + ": " + commands.InboxDisplayName(paths[0])})
		case len(paths) > 1:
			msg.notice = append(msg.notice, note{st: st, text: fmt.Sprintf("%s: %d archivos en %s (%s).", many, len(paths),
				commands.InboxDisplayName(path.Dir(paths[0])), namesOf(paths))})
		}
	}
	say(sOK, "Subido", "Subidos", sent)
	say(sSub, "Ya estaba en el inbox", "Ya estaban en el inbox", had)
	return msg
}

// namesOf nombra los primeros archivos de paths, y dice cuántos más hay.
func namesOf(paths []string) string {
	var names []string
	for _, p := range paths[:min(len(paths), uploadedShown)] {
		names = append(names, commands.InboxDisplayName(path.Base(p)))
	}
	out := strings.Join(names, ", ")
	if rest := len(paths) - len(names); rest > 0 {
		out += fmt.Sprintf(" y %d más", rest)
	}
	return out
}

// pasteToInbox sube lo que hay en el portapapeles del host: una imagen, sin
// más; unos archivos, después de confirmarlos en una ventana.
func (m *model) pasteToInbox() tea.Cmd {
	ws, cmds := m.ficha.ws, m.cmds
	return m.inboxAct("subir lo del portapapeles", func(ctx context.Context) (fichaDoneMsg, error) {
		clip, err := cmds.HostClipboard(ctx)
		switch {
		case err != nil:
			return fichaDoneMsg{}, err
		case len(clip.Files) > 0:
			return fichaDoneMsg{confirm: clip.Files}, nil
		case !clip.Image:
			return fichaDoneMsg{notice: []note{{st: sSub, text: "En el portapapeles no hay archivos ni una imagen."}}}, nil
		}
		res, err := cmds.Send(ctx, commands.SendOptions{Workspace: ws, ImageOnly: true, NoDeliver: true})
		if err != nil {
			return fichaDoneMsg{}, err
		}
		return uploaded(res), nil
	})
}

// confirmUpload muestra los archivos del portapapeles, o el enlace link que se
// eligió con el selector, con su ruta real, antes de subirlos. Si ya no se ve el inbox, no interrumpe: lo dice al
// volver.
func (m *model) confirmUpload(files []commands.ClipboardFile, link string) {
	f := m.ficha
	what, ask := clipCount(files), "¿Subir al inbox de "+f.ws+" "+clipCount(files)+"?"
	again := "p vuelve a mostrar los archivos del portapapeles, para confirmarlos."
	if link != "" {
		what, ask = link, "Es un enlace: se subiría el archivo al que apunta. ¿Subirlo al inbox de "+f.ws+"?"
		again = link + " es un enlace, y u vuelve a elegirlo, para confirmarlo."
	}
	if f.tab != tabInbox || f.dlg != nil || m.mode != modeFicha || m.picker != nil || m.away {
		f.state(tabInbox).notice = []note{{st: sSub, text: "No se subió nada: " + again}}
		return
	}
	f.dlg = &dialog{kind: dlgConfirm, purpose: "upload", title: "subir al inbox", clip: files, clipWhat: what,
		intro: []string{ask}}
}

// canRepeat dice si `t` repite la última acción de la pestaña.
func (m *model) canRepeat() bool {
	st := m.ficha.cur()
	return st.retry != nil && !st.acting
}

// clipCount dice cuántos archivos del portapapeles son.
func clipCount(files []commands.ClipboardFile) string {
	if len(files) == 1 {
		return "un archivo del portapapeles"
	}
	return fmt.Sprintf("%d archivos del portapapeles", len(files))
}
