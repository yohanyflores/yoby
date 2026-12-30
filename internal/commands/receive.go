package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"strings"

	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/sys/desktop"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// ReceiveOptions agrupa los parámetros de
// `yoby receive [--workspace <ws>] [--clipboard] [--from-pane | --from-clipboard] [--downloads] [--open] [--notify] <ruta> [<destino>]`.
type ReceiveOptions struct {
	Workspace   string
	Path        string
	Destination string
	// Clipboard deja además el archivo en el portapapeles del host
	// (ADR-0029).
	Clipboard bool
	// FromPane trata Path como una ruta señalada (ADR-0031).
	FromPane bool
	// FromClipboard toma la ruta señalada del portapapeles del host.
	FromClipboard bool
	// Downloads guarda en la carpeta de descargas del workspace, con un
	// nombre libre.
	Downloads bool
	// Open abre lo recibido en el host, según su tipo.
	Open bool
	// Notify muestra el resultado y los errores como notificación.
	Notify bool
	// Kept, si no es nil, recibe la ruta de un archivo que no se abre, antes
	// de esperar la respuesta a la notificación con botones. Lo usa la TUI; el
	// CLI no lo expone.
	Kept func(path string)
	// Inbox, si no es nil, es el archivo de inbox/ que está en Path, tal como
	// lo dio InboxList: si ya es otro, da inbox.changed sin traer nada. Lo usa
	// la TUI; el CLI no lo expone.
	Inbox *InboxFile
}

// ReceiveResult es el resultado de `yoby receive`.
type ReceiveResult struct {
	Workspace string `json:"workspace"`
	Source    string `json:"source"`
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	// ClipboardType es el tipo con que quedó en el portapapeles: el de la
	// imagen, o text/uri-list para cualquier otro archivo.
	ClipboardType string `json:"clipboard_type,omitempty"`
	// Open dice cómo se abrió en el host con --open: viewer, text, image o
	// none.
	Open string `json:"open,omitempty"`

	// offered dice si ya se mostró la notificación con botones de un tipo
	// que no se abre: con --notify, no se repite el resultado.
	offered bool
}

func (r ReceiveResult) Text() string {
	text := fmt.Sprintf("Recibido %s (%s) desde %s:%s", interaction.DisplayPath(r.Path), humanSize(r.Size), r.Workspace, interaction.DisplayPath(r.Source))
	if r.ClipboardType != "" {
		text += fmt.Sprintf("\nEn el portapapeles del host como %s.", r.ClipboardType)
	}
	switch interaction.OpenKind(r.Open) {
	case interaction.OpenViewer:
		text += "\nAbierto con su visor."
	case interaction.OpenText:
		text += "\nAbierto como texto."
	case interaction.OpenImage:
		text += "\nAbierto con la aplicación de imágenes."
	case interaction.OpenNone:
		text += "\nNo se abrió: no es de un tipo que yoby abra directo."
	}
	return text
}

// Receive trae al host un archivo regular del contenedor del workspace, sin
// reemplazar ninguno (ADR-0028, ADR-0031).
func Receive(ctx context.Context, opts ReceiveOptions) (ReceiveResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ReceiveResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return receiveAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultSendDeps())
}

func receiveAt(ctx context.Context, catalogDir, localFile string, opts ReceiveOptions, deps sendDeps) (ReceiveResult, error) {
	res, err := receiveRun(ctx, catalogDir, localFile, opts, deps)
	err = preferTransport(err)
	// Con --open, un tipo que no se abre ya mostró su notificación.
	if opts.Notify && !(err == nil && res.offered) {
		if err != nil {
			notifyReceiveError(ctx, deps, noticeWorkspace(res.Workspace, opts.Workspace, deps), res, err)
		} else {
			notifyReceived(ctx, deps, res)
		}
	}
	return res, err
}

func receiveRun(ctx context.Context, catalogDir, localFile string, opts ReceiveOptions, deps sendDeps) (_ ReceiveResult, err error) {
	if opts.Downloads && opts.Destination != "" {
		return ReceiveResult{}, NewError(CategoryUsage, "usage.invalid_flag", "<destino> no se puede usar con --downloads")
	}
	raw := opts.Path
	if opts.FromClipboard {
		if raw, err = clipboardPointed(ctx, deps.openClipboard); err != nil {
			return ReceiveResult{}, err
		}
	}
	pointed := opts.FromPane || opts.FromClipboard
	name, err := workspaceFromEnv(opts.Workspace, deps.getenv)
	if err != nil {
		return ReceiveResult{}, err
	}
	cat, wsID, resolved, localCfg, err := resolveTransferTargetLocal(catalogDir, localFile, name)
	if err != nil {
		return ReceiveResult{}, err
	}
	res := ReceiveResult{Workspace: wsID.String()}
	// Desde el tab de un worktree, una relativa podría ser de la copia
	// principal: se pide la absoluta, sin buscarla (ADR-0046).
	worktreeTab := pointed && deps.inWorktreeTab(ctx, wsID.String())
	if worktreeTab && !strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "~") {
		return res, NewError(CategoryGeneral, "path.ambiguous", fmt.Sprintf(
			"desde el tab de un worktree, la ruta %s puede ser de la copia principal: señala o copia la ruta absoluta (/workspace/worktrees/…)",
			interaction.DisplayPath(raw)))
	}

	// La carpeta de descargas, o el destino sin flags antes de conectarse.
	var dir, file, downloads string
	switch {
	case opts.Downloads:
		if downloads, err = downloadsDir(deps, localCfg, wsID.String()); err != nil {
			return res, err
		}
	case !pointed:
		source := interaction.ContainerPath(raw)
		if dir, file, err = checkedDestination(deps, opts.Destination, path.Base(source)); err != nil {
			return res, err
		}
	}

	// Lo que se comprobó en inbox/ del target es lo que se lee del contenedor
	// solo si es la misma carpeta.
	s, err := openTransferSession(ctx, deps.open, cat, wsID, resolved, opts.Inbox != nil)
	if err != nil {
		return res, err
	}
	defer s.Close()

	if opts.Inbox != nil {
		if err := checkInboxFile(s.port, s.rootDir, wsID, *opts.Inbox); err != nil {
			return res, err
		}
	}
	source := interaction.ContainerPath(raw)
	if pointed {
		cwd := ""
		if deps.getenv("YOBY_LANE") == "" && !worktreeTab {
			focus, err := observeFocus(ctx, s)
			if err != nil {
				return res, err
			}
			cwd = focus.Cwd
		}
		f, err := resolvePointed(ctx, s, workspaceRepos(cat, wsID), raw, cwd, opts.FromClipboard)
		if err != nil {
			return res, err
		}
		source = f.Path
		if !opts.Downloads {
			if dir, file, err = checkedDestination(deps, opts.Destination, path.Base(source)); err != nil {
				return res, err
			}
		}
	}
	res.Source = source
	if opts.Downloads {
		dir, file = downloads, path.Base(source)
		if err := local.EnsureHostDir(dir); err != nil {
			return res, WrapError(CategoryGeneral, "receive.invalid_destination",
				fmt.Sprintf("no se pudo crear la carpeta de descargas %s: %v", interaction.DisplayPath(dir), err), err)
		}
	}

	temp, err := deps.createReceiveTemp(dir)
	if err != nil {
		return res, WrapError(CategoryGeneral, "receive.invalid_destination",
			fmt.Sprintf("no se pudo escribir en %s: %v", dir, err), err)
	}
	err = s.port.ReceiveFile(ctx, receiveRequest{Container: s.container.ID, User: workspace.ContainerRemoteUser, Path: source},
		func(n int64) (io.Writer, error) { res.Size = n; return destWriter{w: temp, dir: dir}, nil })
	if err != nil {
		_ = temp.Discard()
		return res, err
	}
	if opts.Downloads {
		base := file
		file, err = temp.PublishFree(func(n int) string { return interaction.FreeName(base, n) }, interaction.MaxSuffix)
	} else {
		err = temp.Publish(file)
	}
	if err != nil {
		final := filepath.Join(dir, file)
		if errors.Is(err, fs.ErrExist) {
			return res, WrapError(CategoryGeneral, "receive.exists",
				fmt.Sprintf("el archivo %s ya existe: yoby receive no reemplaza archivos", interaction.DisplayPath(final)), err)
		}
		return res, WrapError(CategoryGeneral, "receive.invalid_destination",
			fmt.Sprintf("no se pudo guardar el archivo en %s: %v", interaction.DisplayPath(dir), publishCause(err)), err)
	}
	res.Path = filepath.Join(dir, file)
	if opts.Clipboard {
		if res.ClipboardType, err = copyReceived(ctx, deps, res.Path); err != nil {
			return res, err
		}
	}

	// Abrir en el host va sin la exclusión, también si falla: la
	// notificación con botones espera al usuario.
	s.Close()
	if opts.Open {
		if choose := deps.notifyChoose; opts.Kept != nil {
			deps.notifyChoose = func(ctx context.Context, summary, body string, critical bool, actions []clipboard.Action) (string, error) {
				opts.Kept(res.Path)
				return choose(ctx, summary, body, critical, actions)
			}
		}
		kind, offered, err := openReceived(ctx, deps, res.Workspace, res.Path)
		res.Open, res.offered = string(kind), offered
		if err != nil {
			return res, err
		}
	}
	return res, nil
}

// checkedDestination es receiveDestination más el control de destino
// ocupado.
func checkedDestination(deps sendDeps, dest, base string) (string, string, error) {
	dir, file, err := receiveDestination(deps, dest, base)
	if err != nil {
		return "", "", err
	}
	final := filepath.Join(dir, file)
	if exists, err := local.HostPathExists(final); err != nil || exists {
		if err != nil {
			return "", "", WrapError(CategoryGeneral, "receive.invalid_destination", err.Error(), err)
		}
		return "", "", NewError(CategoryGeneral, "receive.exists",
			fmt.Sprintf("el archivo %s ya existe: yoby receive no reemplaza archivos", interaction.DisplayPath(final)))
	}
	return dir, file, nil
}

// downloadsDir es la carpeta de descargas efectiva del workspace ws
// (ADR-0031).
func downloadsDir(deps sendDeps, localCfg config.LocalConfig, ws string) (string, error) {
	home, err := deps.userHome()
	if err != nil {
		return "", WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	dir, _, err := localCfg.Interaction.DownloadsFor(ws, home, func() (string, error) { return config.DefaultDownloadsRoot(home) })
	if err != nil {
		return "", WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return dir, nil
}

// Botones de la notificación de un tipo que no se abre.
const (
	actionOpenText   = "text"
	actionShowFolder = "folder"
)

// openReceived abre en el host el archivo ya publicado en final, según su
// tipo (ADR-0031): con su visor, como texto, o no se abre y una notificación
// ofrece abrirlo como texto o mostrar la carpeta.
func openReceived(ctx context.Context, deps sendDeps, ws, final string) (_ interaction.OpenKind, offered bool, _ error) {
	fail := func(kind interaction.OpenKind, err error) (interaction.OpenKind, error) {
		return kind, WrapError(CategoryGeneral, "open.failed",
			fmt.Sprintf("el archivo quedó en %s, pero no se pudo abrir: %v", interaction.DisplayPath(final), err), err)
	}
	f, _, err := deps.openHostFile(final)
	if err != nil {
		kind, err := fail("", err)
		return kind, false, err
	}
	header := make([]byte, interaction.OpenHeaderSize)
	n, err := io.ReadFull(f, header)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		f.Close()
		kind, err := fail("", err)
		return kind, false, err
	}
	header = header[:n]
	var text interaction.TextChecker
	_, _ = text.Write(header)
	_, err = io.Copy(&text, f)
	f.Close()
	if err != nil {
		kind, err := fail("", err)
		return kind, false, err
	}
	kind := interaction.HostOpenKind(header, filepath.Base(final), text.Valid())
	switch kind {
	case interaction.OpenViewer:
		if err := deps.desktopOpen(ctx, final); err != nil {
			kind, err := fail(kind, err)
			return kind, false, err
		}
	case interaction.OpenText:
		if err := deps.desktopOpenAsText(ctx, final); err != nil {
			kind, err := fail(kind, err)
			return kind, false, err
		}
	case interaction.OpenImage:
		err := deps.desktopOpenAsImage(ctx, final)
		if errors.Is(err, desktop.ErrNoImageApp) {
			// Sin una aplicación de imágenes que no sea un navegador, el
			// SVG es un tipo que no se abre.
			kind, err := offerOpenChoices(ctx, deps, ws, final, fail)
			return kind, true, err
		}
		if err != nil {
			kind, err := fail(kind, err)
			return kind, false, err
		}
	default:
		kind, err := offerOpenChoices(ctx, deps, ws, final, fail)
		return kind, true, err
	}
	return kind, false, nil
}

// offerOpenChoices avisa que final quedó descargado sin abrirse y ofrece
// abrirlo como texto o mostrar su carpeta. Sin botones, solo avisa. Devuelve
// OpenText si se abrió como texto, y OpenNone si no.
func offerOpenChoices(ctx context.Context, deps sendDeps, ws, final string, fail func(interaction.OpenKind, error) (interaction.OpenKind, error)) (interaction.OpenKind, error) {
	kind := interaction.OpenNone
	summary := withWorkspace("Descargado sin abrir", ws)
	body := interaction.EscapeMarkup(fmt.Sprintf("%s quedó en %s. yoby no abre solo este tipo de archivo: elige qué hacer.",
		interaction.DisplayPath(filepath.Base(final)), homeShort(interaction.DisplayPath(filepath.Dir(final)), noticeHome(deps))))
	chosen, err := deps.notifyChoose(ctx, summary, body, false,
		[]clipboard.Action{{ID: actionOpenText, Label: "Abrir como texto"}, {ID: actionShowFolder, Label: "Mostrar carpeta"}})
	if err != nil {
		if errors.Is(err, clipboard.ErrNoConfirmation) {
			_ = deps.notify(ctx, summary, body, false)
		}
		return kind, nil
	}
	switch chosen {
	case actionOpenText:
		if err := deps.desktopOpenAsText(ctx, final); err != nil {
			return fail(kind, err)
		}
		kind = interaction.OpenText
	case actionShowFolder:
		if err := deps.desktopShowFolder(ctx, filepath.Dir(final)); err != nil {
			return fail(kind, err)
		}
	}
	return kind, nil
}

// copyReceived deja en el portapapeles del host el archivo ya guardado en
// final: una imagen reconocida por su contenido, con sus bytes y su tipo;
// otro archivo, como una text/uri-list con su ruta (ADR-0029). Devuelve el
// tipo. Cualquier fallo es clipboard.unavailable y dice dónde quedó el
// archivo.
func copyReceived(ctx context.Context, deps sendDeps, final string) (string, error) {
	fail := func(err error) (string, error) {
		return "", WrapError(CategoryGeneral, "clipboard.unavailable",
			fmt.Sprintf("el archivo quedó en %s, pero no se pudo dejar en el portapapeles: %v", interaction.DisplayPath(final), err), err)
	}
	cb, err := deps.openClipboard()
	if err != nil {
		return fail(err)
	}
	if !cb.CanWrite() {
		return fail(errors.New("no hay wl-copy ni xclip para escribirlo"))
	}
	f, _, err := deps.openHostFile(final)
	if err != nil {
		return fail(err)
	}
	defer f.Close()
	header := make([]byte, interaction.ImageHeaderSize)
	n, err := io.ReadFull(f, header)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return fail(err)
	}
	header = header[:n]
	if mime := interaction.ClipboardImageType(header); mime != "" {
		if err := cb.WriteData(ctx, mime, io.MultiReader(bytes.NewReader(header), f)); err != nil {
			return fail(err)
		}
		return mime, nil
	}
	if err := cb.WriteData(ctx, interaction.URIListType, strings.NewReader(interaction.FileURIList([]string{final}))); err != nil {
		return fail(err)
	}
	return interaction.URIListType, nil
}

// receiveDestination devuelve la carpeta y el nombre del archivo final: sin
// destino, la carpeta actual con el nombre del archivo del contenedor; en una
// carpeta, dentro; si no, ese archivo.
func receiveDestination(deps sendDeps, dest, base string) (string, string, error) {
	if base == "/" || base == "." || base == ".." {
		return "", "", NewError(CategoryGeneral, "receive.invalid_file", "la ruta del contenedor no nombra un archivo")
	}
	if dest == "" {
		dest = "."
	}
	if !filepath.IsAbs(dest) {
		wd, err := deps.getwd()
		if err != nil {
			return "", "", WrapError(CategoryGeneral, "receive.invalid_destination", err.Error(), err)
		}
		dest = filepath.Join(wd, dest)
	}
	isDir, err := local.StatHostDir(dest)
	if err != nil {
		return "", "", WrapError(CategoryGeneral, "receive.invalid_destination", err.Error(), err)
	}
	if isDir {
		return dest, base, nil
	}
	dir := filepath.Dir(dest)
	if ok, _ := local.StatHostDir(dir); !ok {
		return "", "", NewError(CategoryGeneral, "receive.invalid_destination",
			fmt.Sprintf("la carpeta %s no existe", interaction.DisplayPath(dir)))
	}
	return dir, filepath.Base(dest), nil
}

// destWriter tipa los fallos de escritura del destino en el host (disco
// lleno, por ejemplo) como receive.invalid_destination: son del host, no un
// corte de la conexión ni un error del contenedor.
type destWriter struct {
	w   io.Writer
	dir string
}

func (d destWriter) Write(p []byte) (int, error) {
	n, err := d.w.Write(p)
	if err != nil {
		return n, WrapError(CategoryGeneral, "receive.invalid_destination",
			fmt.Sprintf("no se pudo escribir en %s: %v", interaction.DisplayPath(d.dir), err), err)
	}
	return n, nil
}

// receiveTemp es el temporal de una recepción en el host
// (local.ReceiveFile).
type receiveTemp interface {
	io.Writer
	Publish(name string) error
	// PublishFree publica con el primer nombre libre de candidate(0…max) y
	// devuelve el elegido.
	PublishFree(candidate func(n int) string, max int) (string, error)
	Discard() error
}

// publishCause es la causa más interna de un error al publicar (un errno),
// sin la ruta, que puede tener caracteres de control.
func publishCause(err error) error {
	for u := errors.Unwrap(err); u != nil; u = errors.Unwrap(err) {
		err = u
	}
	return err
}
