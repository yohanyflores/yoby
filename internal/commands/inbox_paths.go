package commands

import (
	"context"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/target"
)

// InboxCopyOptions agrupa los parámetros de InboxCopyPath.
type InboxCopyOptions struct {
	Workspace string
	// File es el archivo, tal como lo dio InboxList.
	File InboxFile
	// Host pide su ruta en este host, y no la del contenedor.
	Host bool
}

// InboxCopyResult es la ruta de un archivo de inbox/ y qué pasó con ella.
type InboxCopyResult struct {
	Path string
	// Copied dice si quedó en el portapapeles del host: sin uno, la ruta solo
	// se informa.
	Copied bool
	// Received dice si el archivo se trajo a la carpeta de descargas.
	Received bool
}

// InboxCopyPath deja en el portapapeles del host la ruta de un archivo de
// inbox/ (ADR-0048): la del contenedor o, con Host, la de este host. En un
// target local es la del archivo en inbox/, sin copiarlo; en uno remoto lo
// trae como `yoby receive --downloads`. Un nombre con caracteres de control
// da inbox.unsafe_name, sin traer ni copiar nada. Lo usa la TUI; el CLI no lo
// expone.
func InboxCopyPath(ctx context.Context, opts InboxCopyOptions) (InboxCopyResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return InboxCopyResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return inboxCopyPathAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultSendDeps())
}

func inboxCopyPathAt(ctx context.Context, catalogDir, localFile string, opts InboxCopyOptions, deps sendDeps) (_ InboxCopyResult, err error) {
	defer func() { err = preferTransport(err) }()
	if !copyableName(opts.File.Name) {
		return InboxCopyResult{}, NewError(CategoryGeneral, "inbox.unsafe_name",
			"el nombre "+interaction.DisplayPath(opts.File.Name)+" tiene caracteres de control: pegar su ruta en una terminal podría ejecutar algo, así que no se copió")
	}
	res := InboxCopyResult{Path: interaction.InboxPath(opts.File.Name)}
	if opts.Host {
		if res, err = inboxHostPath(ctx, catalogDir, localFile, opts, deps); err != nil {
			return InboxCopyResult{}, err
		}
	}
	if cb, cerr := deps.openClipboard(); cerr == nil && cb.CanWrite() {
		res.Copied = cb.WriteText(ctx, res.Path) == nil
	}
	return res, nil
}

// inboxHostPath es la ruta del archivo en este host: la de inbox/ en un
// target local, si sigue siendo el que se listó, o dónde quedó al traerlo de
// uno remoto.
func inboxHostPath(ctx context.Context, catalogDir, localFile string, opts InboxCopyOptions, deps sendDeps) (InboxCopyResult, error) {
	_, wsID, resolved, err := resolveTransferTarget(catalogDir, localFile, opts.Workspace)
	if err != nil {
		return InboxCopyResult{}, err
	}
	if resolved.Kind == target.KindRemote {
		got, err := receiveAt(ctx, catalogDir, localFile,
			ReceiveOptions{Workspace: opts.Workspace, Path: interaction.InboxPath(opts.File.Name), Downloads: true, Inbox: &opts.File}, deps)
		return InboxCopyResult{Path: got.Path, Received: true}, err
	}
	port, resolved, err := connectAnyTarget(ctx, resolved, deps.open.localTarget())
	if err != nil {
		return InboxCopyResult{}, err
	}
	defer port.Close()
	if err := checkInboxFile(port, resolved.RootDir, wsID, opts.File); err != nil {
		return InboxCopyResult{}, err
	}
	return InboxCopyResult{Path: filepath.Join(resolved.WorkspaceDir(wsID), "inbox", opts.File.Name)}, nil
}

// copyableName dice si la ruta de un archivo con ese nombre se puede dejar en
// el portapapeles: pegada en una shell, un salto de línea ejecutaría lo que
// sigue.
func copyableName(name string) bool {
	return utf8.ValidString(name) && !strings.ContainsFunc(name, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp)
	})
}
