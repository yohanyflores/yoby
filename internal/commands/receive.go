package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"path/filepath"

	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// ReceiveOptions agrupa los parámetros de
// `yoby receive [--workspace <ws>] <ruta> [<destino>]`.
type ReceiveOptions struct {
	Workspace   string
	Path        string
	Destination string
}

// ReceiveResult es el resultado de `yoby receive`.
type ReceiveResult struct {
	Workspace string `json:"workspace"`
	Source    string `json:"source"`
	Path      string `json:"path"`
	Size      int64  `json:"size"`
}

func (r ReceiveResult) Text() string {
	return fmt.Sprintf("Recibido %s (%s) desde %s:%s", r.Path, humanSize(r.Size), r.Workspace, r.Source)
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
	return ReceiveResult{Workspace: wsID.String(), Source: source, Path: final, Size: size}, nil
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
