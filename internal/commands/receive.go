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
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// ReceiveOptions agrupa los parámetros de
// `yoby receive [--workspace <ws>] [--clipboard] <ruta> [<destino>]`.
type ReceiveOptions struct {
	Workspace   string
	Path        string
	Destination string
	// Clipboard deja además el archivo en el portapapeles del host
	// (ADR-0029).
	Clipboard bool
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
}

func (r ReceiveResult) Text() string {
	text := fmt.Sprintf("Recibido %s (%s) desde %s:%s", r.Path, humanSize(r.Size), r.Workspace, r.Source)
	if r.ClipboardType != "" {
		text += fmt.Sprintf("\nEn el portapapeles del host como %s.", r.ClipboardType)
	}
	return text
}

// Receive trae al host un archivo regular del contenedor del workspace, sin
// reemplazar ninguno (ADR-0028).
func Receive(ctx context.Context, opts ReceiveOptions) (ReceiveResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ReceiveResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return receiveAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultSendDeps())
}

func receiveAt(ctx context.Context, catalogDir, localFile string, opts ReceiveOptions, deps sendDeps) (_ ReceiveResult, err error) {
	defer func() { err = preferTransport(err) }()
	name, err := workspaceFromEnv(opts.Workspace, deps.getenv)
	if err != nil {
		return ReceiveResult{}, err
	}
	cat, wsID, resolved, err := resolveTransferTarget(catalogDir, localFile, name)
	if err != nil {
		return ReceiveResult{}, err
	}

	// El destino en el host, antes de conectarse.
	source := interaction.ContainerPath(opts.Path)
	dir, file, err := receiveDestination(deps, opts.Destination, path.Base(source))
	if err != nil {
		return ReceiveResult{}, err
	}
	final := filepath.Join(dir, file)
	if exists, err := local.HostPathExists(final); err != nil || exists {
		if err != nil {
			return ReceiveResult{}, WrapError(CategoryGeneral, "receive.invalid_destination", err.Error(), err)
		}
		return ReceiveResult{}, NewError(CategoryGeneral, "receive.exists",
			fmt.Sprintf("%s ya existe: yoby receive no reemplaza archivos", final))
	}

	s, err := openTransferSession(ctx, deps.open, cat, wsID, resolved, false)
	if err != nil {
		return ReceiveResult{}, err
	}
	defer s.Close()

	temp, err := deps.createReceiveTemp(dir)
	if err != nil {
		return ReceiveResult{}, WrapError(CategoryGeneral, "receive.invalid_destination",
			fmt.Sprintf("no se pudo escribir en %s: %v", dir, err), err)
	}
	var size int64
	err = s.port.ReceiveFile(ctx, receiveRequest{Container: s.container.ID, User: workspace.ContainerRemoteUser, Path: source},
		func(n int64) (io.Writer, error) { size = n; return destWriter{w: temp, dir: dir}, nil })
	if err != nil {
		_ = temp.Discard()
		return ReceiveResult{}, err
	}
	if err := temp.Publish(file); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return ReceiveResult{}, WrapError(CategoryGeneral, "receive.exists",
				fmt.Sprintf("%s ya existe: yoby receive no reemplaza archivos", final), err)
		}
		return ReceiveResult{}, WrapError(CategoryGeneral, "receive.invalid_destination", err.Error(), err)
	}
	res := ReceiveResult{Workspace: wsID.String(), Source: source, Path: final, Size: size}
	if opts.Clipboard {
		if res.ClipboardType, err = copyReceived(ctx, deps, final); err != nil {
			return res, err
		}
	}
	return res, nil
}

// copyReceived deja en el portapapeles del host el archivo ya guardado en
// final: una imagen reconocida por su contenido, con sus bytes y su tipo;
// otro archivo, como una text/uri-list con su ruta (ADR-0029). Devuelve el
// tipo. Cualquier fallo es clipboard.unavailable y dice dónde quedó el
// archivo.
func copyReceived(ctx context.Context, deps sendDeps, final string) (string, error) {
	fail := func(err error) (string, error) {
		return "", WrapError(CategoryGeneral, "clipboard.unavailable",
			fmt.Sprintf("el archivo quedó en %s, pero no se pudo dejar en el portapapeles: %v", final, err), err)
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
			fmt.Sprintf("la carpeta %s no existe", dir))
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
			fmt.Sprintf("no se pudo escribir en %s: %v", d.dir, err), err)
	}
	return n, nil
}

// receiveTemp es el temporal de una recepción en el host
// (local.ReceiveFile).
type receiveTemp interface {
	io.Writer
	Publish(name string) error
	Discard() error
}
