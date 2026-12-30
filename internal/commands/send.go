package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/terminal"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// SendOptions agrupa los parámetros de
// `yoby send [--workspace <ws>] [--notify] [--active-window] [<archivo>…]`.
type SendOptions struct {
	Workspace    string
	Files        []string
	Notify       bool
	ActiveWindow bool

	// Lo que sigue lo usa la TUI (ADR-0048); el CLI no lo expone.

	// Confirmed, si no es nil, son los archivos del portapapeles que el
	// usuario ya confirmó, como los dio HostClipboard: se envían exactamente
	// esos, sin leer el portapapeles ni preguntar.
	Confirmed []ClipboardFile
	// ImageOnly envía el portapapeles solo si sigue teniendo una imagen y no
	// una lista de archivos: sin confirmar, no se envía otra cosa.
	ImageOnly bool
	// NoDeliver no escribe las rutas en la sesión ni en el portapapeles.
	NoDeliver bool
}

// ClipboardFile es un archivo del host por enviar: de una lista del
// portapapeles, o el que da HostFile.
type ClipboardFile struct {
	// Listed es la ruta como está en la lista, y Real, la efectiva, sin
	// enlaces: la que se lee.
	Listed, Real string
}

// Display es el archivo como se muestra para confirmarlo: su ruta y, si es
// otra, la real.
func (f ClipboardFile) Display() string {
	s := interaction.DisplayPath(f.Listed)
	if f.Linked() {
		s += " → " + interaction.DisplayPath(f.Real)
	}
	return s
}

// Linked dice si se lee otro archivo que el que se nombra: hay que
// confirmarlo.
func (f ClipboardFile) Linked() bool { return f.Real != f.Listed }

// HostFile es el archivo path de este host, listo para SendOptions.Confirmed.
// Si es un enlace, Linked lo dice: pudo ponerlo un workspace en un repositorio
// montado, y lo que se lee es su destino.
func HostFile(_ context.Context, path string) (ClipboardFile, error) {
	return hostFileAt(defaultSendDeps(), path)
}

func hostFileAt(deps sendDeps, path string) (ClipboardFile, error) {
	files, err := resolveClipboardFiles(deps, []string{path})
	if err != nil {
		return ClipboardFile{}, err
	}
	// Una carpeta que se alcanza por un enlace no cambia el archivo elegido.
	dir, err := deps.resolveHostPath(filepath.Dir(path))
	if err != nil {
		return ClipboardFile{}, WrapError(CategoryGeneral, "send.invalid_file", fmt.Sprintf("%s no se puede enviar: %v", interaction.DisplayPath(path), err), err)
	}
	return ClipboardFile{Listed: filepath.Join(dir, filepath.Base(path)), Real: files[0].Real}, nil
}

// HostClipboardResult es qué se podría enviar del portapapeles del host: los
// archivos de una lista, que el usuario debe confirmar, o una imagen. Sin
// ninguno de los dos, no hay nada que enviar.
type HostClipboardResult struct {
	Files []ClipboardFile
	Image bool
}

// HostClipboard dice qué hay en el portapapeles del host, sin enviarlo: la
// TUI lo muestra y confirma antes de Send.
func HostClipboard(ctx context.Context) (HostClipboardResult, error) {
	return hostClipboardAt(ctx, defaultSendDeps())
}

func hostClipboardAt(ctx context.Context, deps sendDeps) (HostClipboardResult, error) {
	_, _, choice, err := clipboardChoice(ctx, deps)
	if err != nil {
		return HostClipboardResult{}, err
	}
	files, err := resolveClipboardFiles(deps, choice.Files)
	return HostClipboardResult{Files: files, Image: choice.Kind == interaction.ChoiceImage}, err
}

// Dónde quedaron las rutas de un envío.
const (
	DeliverySession   = "session"
	DeliveryClipboard = "clipboard"
	DeliveryNone      = "none"
)

// SentFile es un archivo enviado: su origen en el host y su ruta en el
// contenedor. Reused es true si su contenido ya estaba en inbox/, o en otra
// entrada del mismo envío, y se usó ese archivo (ADR-0029).
type SentFile struct {
	Source string `json:"source"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Reused bool   `json:"reused,omitempty"`
}

// SendResult es el resultado de `yoby send`.
type SendResult struct {
	Workspace string     `json:"workspace,omitempty"`
	Files     []SentFile `json:"files"`
	// Paths son las rutas en el contenedor, una por contenido.
	Paths []string `json:"paths"`
	// Delivery es dónde quedaron las rutas: en la sesión, en el portapapeles
	// del host o en ningún lado (solo se informan).
	Delivery string `json:"delivery,omitempty"`
	// Skipped es true si --active-window encontró una ventana que no es de
	// yoby: no se hizo nada.
	Skipped bool `json:"skipped,omitempty"`
}

func (r SendResult) Text() string {
	if r.Skipped {
		return "La ventana activa no es de yoby: no se envió nada."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Enviado a %s:\n", r.Workspace)
	// Una línea por ruta: «ya estaba» si el primer archivo con esa ruta
	// reusó uno que ya estaba en inbox/, y «repetido en el envío» si otro
	// archivo del envío tenía el mismo contenido.
	type line struct {
		size          int64
		before, again bool
	}
	lines := map[string]*line{}
	for _, f := range r.Files {
		if l, ok := lines[f.Path]; ok {
			l.again = true
			continue
		}
		lines[f.Path] = &line{size: f.Size, before: f.Reused}
	}
	for _, p := range r.Paths {
		l, ok := lines[p]
		if !ok {
			continue
		}
		notes := []string{humanSize(l.size)}
		if l.before {
			notes = append(notes, "ya estaba")
		}
		if l.again {
			notes = append(notes, "repetido en el envío")
		}
		fmt.Fprintf(&b, "  %s (%s)\n", p, strings.Join(notes, ", "))
	}
	switch r.Delivery {
	case DeliverySession:
		b.WriteString("Rutas escritas en la sesión.")
	case DeliveryClipboard:
		b.WriteString("Rutas copiadas al portapapeles del host.")
	default:
		b.WriteString("Las rutas no se pegaron en la sesión ni se copiaron al portapapeles del host.")
	}
	return b.String()
}

// humanSize presenta un tamaño en bytes.
func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

// sendClipboard es el portapapeles del host (clipboard.Clipboard).
type sendClipboard interface {
	Types(ctx context.Context) ([]string, error)
	Read(ctx context.Context, mime string) ([]byte, error)
	CanWrite() bool
	WriteText(ctx context.Context, text string) error
	WriteData(ctx context.Context, mime string, r io.Reader) error
}

// sendDeps son los bordes del host de `send` y `receive`, para probarlos sin
// escritorio ni archivos reales.
type sendDeps struct {
	open          openDeps
	getenv        func(string) string
	now           func() time.Time
	openClipboard func() (sendClipboard, error)
	activeWindow  func(ctx context.Context) (clipboard.Window, error)
	// interactive dice si se puede preguntar en la terminal.
	interactive     func() bool
	terminalConfirm func(prompt string) (bool, error)
	notifyConfirm   func(ctx context.Context, summary, body string) (bool, error)
	notify          func(ctx context.Context, summary, body string, critical bool) error
	openHostFile    func(path string) (io.ReadCloser, int64, error)
	// resolveHostPath y openResolvedFile son para la lista del portapapeles:
	// se confirma la ruta efectiva y se lee ese mismo archivo, sin enlaces.
	resolveHostPath  func(path string) (string, error)
	openResolvedFile func(path string) (io.ReadCloser, int64, error)
	// getwd es la carpeta actual del host (receive).
	getwd func() (string, error)
	// createReceiveTemp crea el temporal de una recepción en dir.
	createReceiveTemp func(dir string) (receiveTemp, error)
	// sleep espera d (la espera corta de view).
	sleep func(d time.Duration)
	// userHome es el home del usuario en el host (descargas).
	userHome func() (string, error)
	// Abrir en el escritorio del host (receive --open).
	desktopOpen        func(ctx context.Context, path string) error
	desktopOpenAsText  func(ctx context.Context, path string) error
	desktopOpenAsImage func(ctx context.Context, path string) error
	desktopShowFolder  func(ctx context.Context, dir string) error
	notifyChoose       func(ctx context.Context, summary, body string, critical bool, actions []clipboard.Action) (string, error)
	// worktreeTab dice si el comando lo lanzó un atajo desde el tab de un
	// worktree enfocado en la ventana de kitty de ws (ADR-0046).
	worktreeTab func(ctx context.Context, ws string) bool
}

// inWorktreeTab es worktreeTab, o false sin ella.
func (d sendDeps) inWorktreeTab(ctx context.Context, ws string) bool {
	return d.worktreeTab != nil && d.worktreeTab(ctx, ws)
}

// Send envía archivos, o el portapapeles del host, a inbox/ del workspace y
// deja sus rutas en la sesión (ADR-0028). Con --notify, el resultado y los
// errores se muestran también como notificación.
func Send(ctx context.Context, opts SendOptions) (SendResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return SendResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return sendAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultSendDeps())
}

func sendAt(ctx context.Context, catalogDir, localFile string, opts SendOptions, deps sendDeps) (SendResult, error) {
	res, err := sendRun(ctx, catalogDir, localFile, opts, deps)
	err = preferTransport(err)
	if opts.Notify && !res.Skipped {
		notifySend(ctx, deps, res, err)
	}
	return res, err
}

// notifySend muestra el resumen o el error; si no hay notify-send, nada.
func notifySend(ctx context.Context, deps sendDeps, res SendResult, err error) {
	if deps.notify == nil {
		return
	}
	if err != nil {
		code := "error"
		if e, ok := AsError(err); ok {
			code = e.Code
		}
		_ = deps.notify(ctx, "yoby send: "+code, err.Error(), true)
		return
	}
	body := strings.Join(res.Paths, "\n")
	switch res.Delivery {
	case DeliverySession:
		body += "\nEn la sesión."
	case DeliveryClipboard:
		body += "\nEn el portapapeles."
	}
	_ = deps.notify(ctx, "yoby send · "+res.Workspace, body, false)
}

func sendRun(ctx context.Context, catalogDir, localFile string, opts SendOptions, deps sendDeps) (SendResult, error) {
	// 1. El workspace: el de la ventana activa, el de --workspace o el de
	// YOBY_WORKSPACE. Una ventana de lane o YOBY_LANE hacen ambiguo el
	// destino de las rutas.
	ambiguous := deps.getenv("YOBY_LANE") != ""
	name := opts.Workspace
	if opts.ActiveWindow {
		w, err := deps.activeWindow(ctx)
		if err != nil {
			return SendResult{}, WrapError(CategoryGeneral, "window.unavailable", err.Error(), err)
		}
		id, secondary, ok := terminal.ParseWindow(w.Class, w.Title)
		if !ok {
			return SendResult{Skipped: true}, nil
		}
		// Una ventana de lane o YOBY_LANE: basta cualquiera de las dos.
		name, ambiguous = id.String(), ambiguous || secondary
	} else {
		var err error
		if name, err = workspaceFromEnv(name, deps.getenv); err != nil {
			return SendResult{}, err
		}
	}

	cat, wsID, resolved, err := resolveTransferTarget(catalogDir, localFile, name)
	if err != nil {
		return SendResult{}, err
	}
	// El tab de un worktree enfocado cuenta como una ventana de lane.
	ambiguous = ambiguous || !opts.NoDeliver && deps.inWorktreeTab(ctx, wsID.String())

	// 2. Lo que se envía, todo validado antes de conectarse: los archivos
	// indicados o el portapapeles, con la confirmación de una lista antes de
	// tomar la exclusión.
	var cb sendClipboard
	var items []sendItem
	switch {
	case opts.Confirmed != nil:
		items, err = openClipboardFiles(deps, opts.Confirmed)
	case len(opts.Files) > 0:
		items, err = openSendFiles(deps.openHostFile, opts.Files, opts.Files)
	default:
		cb, items, err = clipboardItems(ctx, deps, opts.ImageOnly)
	}
	defer closeItems(items)
	if err != nil {
		return SendResult{}, err
	}

	// 3. Bajo la exclusión, el contenedor listo y el envío.
	s, err := openTransferSession(ctx, deps.open, cat, wsID, resolved, true)
	if err != nil {
		return SendResult{}, err
	}
	defer s.Close()

	req := sendRequest{Root: s.rootDir, Workspace: wsID.String()}
	sources := make([]io.Reader, len(items))
	for i, it := range items {
		req.Files = append(req.Files, sendFile{Name: it.name, Size: it.size})
		sources[i] = it.r
	}
	sent, err := s.port.SendFiles(ctx, req, sources)
	if err != nil {
		return SendResult{}, err
	}
	res := SendResult{Workspace: wsID.String()}
	for i, n := range sent.Names {
		p := interaction.InboxPath(n)
		// Una sola ruta por contenido, en lo que se informa y se pega.
		if !slices.Contains(res.Paths, p) {
			res.Paths = append(res.Paths, p)
		}
		reused := i < len(sent.Reused) && sent.Reused[i]
		res.Files = append(res.Files, SentFile{Source: items[i].source, Path: p, Size: items[i].size, Reused: reused})
	}

	if opts.NoDeliver {
		res.Delivery = DeliveryNone
		return res, nil
	}

	// 4. Las rutas: en la sesión si es inequívoca; si no, al portapapeles.
	// Un corte de la conexión al pegarlas se informa como corte, aunque los
	// archivos ya estén en inbox/.
	res.Delivery, err = deliverPaths(ctx, deps, s, cb, res.Paths, ambiguous)
	if err != nil {
		return res, WrapError(CategoryGeneral, "target.ssh_failed",
			fmt.Sprintf("los archivos ya están en inbox/ (%s), pero se cortó la conexión al pegar las rutas: %v",
				strings.Join(res.Paths, " "), err), err)
	}
	return res, nil
}

// sendItem es un archivo a enviar.
type sendItem struct {
	source string
	name   string
	size   int64
	r      io.Reader
	closer io.Closer
}

func closeItems(items []sendItem) {
	for _, it := range items {
		if it.closer != nil {
			_ = it.closer.Close()
		}
	}
}

// openSendFiles abre los archivos del host. Uno que falta o que no es un
// archivo regular falla con send.invalid_file antes de enviar nada.
func openSendFiles(open func(string) (io.ReadCloser, int64, error), paths, sources []string) ([]sendItem, error) {
	var items []sendItem
	for i, p := range paths {
		f, size, err := open(p)
		if err != nil {
			closeItems(items)
			msg := fmt.Sprintf("%s no se puede enviar: %v", sources[i], err)
			switch {
			case errors.Is(err, local.ErrNotRegular):
				msg = fmt.Sprintf("%s no es un archivo regular: yoby send no envía carpetas", sources[i])
			case errors.Is(err, fs.ErrNotExist):
				msg = fmt.Sprintf("%s no existe", sources[i])
			}
			return nil, WrapError(CategoryGeneral, "send.invalid_file", msg, err)
		}
		items = append(items, sendItem{source: sources[i], name: filepath.Base(sources[i]), size: size, r: f, closer: f})
	}
	return items, nil
}

// clipboardChoice lee del portapapeles del host qué se enviaría, con los
// tipos que ofrece.
func clipboardChoice(ctx context.Context, deps sendDeps) (sendClipboard, []string, interaction.Choice, error) {
	fail := func(err error) (sendClipboard, []string, interaction.Choice, error) {
		return nil, nil, interaction.Choice{}, WrapError(CategoryGeneral, "clipboard.unavailable", err.Error(), err)
	}
	cb, err := deps.openClipboard()
	if err != nil {
		return fail(err)
	}
	types, err := cb.Types(ctx)
	if err != nil {
		return fail(err)
	}
	var uriList []byte
	if interaction.HasURIList(types) {
		if uriList, err = cb.Read(ctx, interaction.URIListType); err != nil {
			return fail(err)
		}
	}
	return cb, types, interaction.Choose(types, uriList), nil
}

// resolveClipboardFiles da la ruta efectiva de cada archivo de una lista del
// portapapeles. La lista puede venir del workspace (un enlace plantado en
// inbox/, por ejemplo): se confirma la ruta efectiva y se lee ese archivo.
func resolveClipboardFiles(deps sendDeps, listed []string) ([]ClipboardFile, error) {
	var files []ClipboardFile
	for _, p := range listed {
		real, err := deps.resolveHostPath(p)
		if err != nil {
			msg := fmt.Sprintf("%s no se puede enviar: %v", interaction.DisplayPath(p), err)
			if errors.Is(err, fs.ErrNotExist) {
				msg = fmt.Sprintf("%s no existe", interaction.DisplayPath(p))
			}
			return nil, WrapError(CategoryGeneral, "send.invalid_file", msg, err)
		}
		files = append(files, ClipboardFile{Listed: p, Real: real})
	}
	return files, nil
}

// openClipboardFiles abre los archivos confirmados de una lista: cada ruta
// real, sin seguir enlaces, con el nombre que tenía en la lista.
func openClipboardFiles(deps sendDeps, files []ClipboardFile) ([]sendItem, error) {
	var real, shown []string
	for _, f := range files {
		real, shown = append(real, f.Real), append(shown, f.Display())
	}
	items, err := openSendFiles(deps.openResolvedFile, real, shown)
	for i := range items {
		items[i].name = filepath.Base(files[i].Listed)
	}
	return items, err
}

// clipboardItems lee el portapapeles del host: los archivos de una lista,
// después de que el usuario los confirme, o la imagen. Con imageOnly, solo
// una imagen: cualquier otra cosa es clipboard.changed.
func clipboardItems(ctx context.Context, deps sendDeps, imageOnly bool) (sendClipboard, []sendItem, error) {
	cb, types, choice, err := clipboardChoice(ctx, deps)
	if err != nil {
		return nil, nil, err
	}
	if imageOnly && choice.Kind != interaction.ChoiceImage {
		return nil, nil, NewError(CategoryGeneral, "clipboard.changed", "el portapapeles cambió y ya no tiene una imagen: no se envió nada")
	}
	switch choice.Kind {
	case interaction.ChoiceFiles:
		files, err := resolveClipboardFiles(deps, choice.Files)
		if err != nil {
			return nil, nil, err
		}
		shown := make([]string, len(files))
		for i, f := range files {
			shown[i] = f.Display()
		}
		if err := confirmFiles(ctx, deps, shown); err != nil {
			return nil, nil, err
		}
		items, err := openClipboardFiles(deps, files)
		return cb, items, err
	case interaction.ChoiceImage:
		data, err := cb.Read(ctx, choice.ImageType)
		if err != nil {
			return nil, nil, WrapError(CategoryGeneral, "clipboard.unavailable", err.Error(), err)
		}
		if len(data) == 0 {
			return nil, nil, NewError(CategoryGeneral, "clipboard.empty", "la imagen del portapapeles está vacía")
		}
		name := interaction.ClipboardImageName(deps.now(), choice.ImageType)
		return cb, []sendItem{{source: "portapapeles (" + choice.ImageType + ")", name: name, size: int64(len(data)), r: bytes.NewReader(data)}}, nil
	}
	msg := "el portapapeles no tiene archivos copiados ni una imagen"
	if slices.ContainsFunc(types, func(t string) bool { return strings.HasPrefix(t, "text/") }) {
		msg = "el portapapeles solo tiene texto: yoby send envía imágenes o archivos copiados; el texto se pega con el atajo de pegar de la terminal"
	}
	return nil, nil, NewError(CategoryGeneral, "clipboard.empty", msg)
}

// confirmFiles pide al usuario, en el host, que confirme las rutas reales de
// una lista del portapapeles: en la terminal si la hay y, si no, con una
// notificación con botones.
func confirmFiles(ctx context.Context, deps sendDeps, files []string) error {
	list := interaction.EscapeMarkup(strings.Join(files, "\n"))
	var ok bool
	var err error
	if deps.interactive() {
		ok, err = deps.terminalConfirm("yoby send va a enviar estos archivos del portapapeles:\n  " +
			strings.Join(files, "\n  ") + "\n¿Enviarlos? [s/N] ")
	} else {
		ok, err = deps.notifyConfirm(ctx, "yoby send: ¿enviar estos archivos?", list)
		if errors.Is(err, clipboard.ErrNoConfirmation) {
			return WrapError(CategoryGeneral, "send.confirmation_unavailable",
				"no hay forma de confirmar los archivos del portapapeles (ni terminal ni notificaciones con botones); envíalos con `yoby send <archivo>`", err)
		}
	}
	if err != nil {
		return WrapError(CategoryGeneral, "send.confirmation_unavailable", fmt.Sprintf("no se pudo confirmar el envío: %v", err), err)
	}
	if !ok {
		return NewError(CategoryGeneral, "send.cancelled", "envío cancelado: no se envió ningún archivo")
	}
	return nil
}

// deliverPaths deja las rutas en el panel con foco de la sesión si existe,
// tiene un único cliente y el destino no es ambiguo; si no, en el
// portapapeles del host, y sin portapapeles solo se informan.
func deliverPaths(ctx context.Context, deps sendDeps, s *transferSession, cb sendClipboard, paths []string, ambiguous bool) (string, error) {
	text := interaction.PathsText(paths)
	if !ambiguous {
		pasted, err := writeToSession(ctx, s, text)
		if err != nil {
			return "", err
		}
		if pasted {
			return DeliverySession, nil
		}
	}
	if cb == nil {
		if opened, err := deps.openClipboard(); err == nil {
			cb = opened
		}
	}
	if cb != nil && cb.CanWrite() && cb.WriteText(ctx, strings.TrimSuffix(text, " ")) == nil {
		return DeliveryClipboard, nil
	}
	return DeliveryNone, nil
}

// writeToSession pega text en el panel con foco de la sesión de zellij del
// workspace, sin Enter, solo si tiene exactamente un cliente conectado: sin
// cliente, zellij pierde el texto. `action paste` lo entrega como un pegado
// (bracketed paste si el programa lo pidió), así que un programa que
// reconoce rutas pegadas, como un agente de código, las trata igual que si
// el usuario las hubiera pegado.
// Un corte de la conexión con el target se devuelve como error; cualquier
// otro fallo (la sesión no existe, por ejemplo) es false.
func writeToSession(ctx context.Context, s *transferSession, text string) (bool, error) {
	user, env, args := workspace.SessionAction(s.wsID, s.ownZellijConfig, "list-clients")
	out, err := s.port.DockerExec(ctx, s.container.ID, user, "", env, args...)
	if t := findTransport(err); t != nil {
		return false, t
	}
	panes := workspace.SessionFocusedPanes(out)
	// Se pega en el panel con foco del único cliente, con --pane-id: sin él,
	// zellij no siempre elige ese panel (con un cliente conectado desde el
	// host, el texto no llegaba). Un plugin con foco no recibe rutas.
	if err != nil || len(panes) != 1 || !strings.HasPrefix(panes[0], "terminal_") {
		return false, nil
	}
	user, env, args = workspace.SessionAction(s.wsID, s.ownZellijConfig, "paste", "--pane-id", panes[0], "--", text)
	_, err = s.port.DockerExec(ctx, s.container.ID, user, "", env, args...)
	if t := findTransport(err); t != nil {
		return false, t
	}
	return err == nil, nil
}
