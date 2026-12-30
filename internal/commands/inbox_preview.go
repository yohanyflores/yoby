package commands

import (
	"context"
	"errors"
	"image"
	"slices"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/svg"
)

// Clases de una vista previa.
const (
	PreviewImage = "image"
	PreviewText  = "text"
	PreviewOther = "other"
)

// InboxPreviewResult es lo que se muestra de un archivo de inbox/, sin nada
// que la terminal interprete (ADR-0048).
type InboxPreviewResult struct {
	Kind string
	// Type es el tipo reconocido por el contenido («imagen PNG»), o vacío.
	Type string
	Size int64
	// Image es la imagen decodificada (PreviewImage), y Width y Height, su
	// tamaño original, o 0 en un SVG, que no tiene uno en píxeles.
	Image         image.Image
	Width, Height int
	// Lines son las primeras líneas (PreviewText), y More dice si sigue.
	Lines []string
	More  bool
	// Reason dice por qué no se dibuja una imagen reconocida. Un SVG que no
	// se dibuja se muestra como texto.
	Reason string
}

// InboxPreview lee el comienzo de file, tal como lo dio InboxList, y deja
// listo lo que se muestra de él. No necesita el contenedor ni toma la
// exclusión. Si el archivo ya no es el que se listó, da inbox.changed. Lo
// usa la TUI; el CLI no lo expone.
func InboxPreview(ctx context.Context, workspace string, file InboxFile) (InboxPreviewResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return InboxPreviewResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return inboxPreviewAt(ctx, paths.CatalogDir, paths.LocalFile, workspace, file, defaultInboxDeps())
}

func inboxPreviewAt(ctx context.Context, catalogDir, localFile, workspace string, file InboxFile, deps inboxDeps) (_ InboxPreviewResult, err error) {
	defer func() { err = preferTransport(err) }()
	t, closeTarget, err := connectInbox(ctx, catalogDir, localFile, workspace, deps)
	if err != nil {
		return InboxPreviewResult{}, err
	}
	defer closeTarget()
	head, err := t.port.ReadInbox(ctx, t.root, t.ws, file.entry(), interaction.PreviewHead)
	if err != nil {
		return InboxPreviewResult{}, err
	}
	res := InboxPreviewResult{Kind: PreviewOther, Type: interaction.TypeName(head), Size: file.Size}
	more := file.Size > int64(len(head))
	isSVG := false
	if !interaction.DrawableImage(head) {
		if lines, cut, ok := interaction.PreviewText(head, more); ok {
			res.Kind, res.Type, res.Lines, res.More = PreviewText, "", lines, cut
			isSVG = interaction.IsSVG(head)
		}
		if !isSVG {
			return res, nil
		}
	}
	if file.Size > interaction.MaxPreviewImage {
		res.Reason = "no se dibuja: pesa más de 10 MiB"
		return res, nil
	}
	data := head
	if more {
		if data, err = t.port.ReadInbox(ctx, t.root, t.ws, file.entry(), interaction.MaxPreviewImage); err != nil {
			return InboxPreviewResult{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return InboxPreviewResult{}, err
	}
	if isSVG {
		return previewSVG(ctx, res, data, deps.drawSVG)
	}
	img, size, err := interaction.DecodePreview(data)
	switch {
	case errors.Is(err, interaction.ErrImageTooBig):
		res.Reason = "no se dibuja: tiene más de 40 megapíxeles"
	case err != nil:
		res.Reason = "no se dibuja: está dañada o es de una variante que yoby no lee"
	default:
		res.Kind, res.Image = PreviewImage, img
	}
	res.Width, res.Height = size.X, size.Y
	return res, nil
}

// previewSVG dibuja data, un SVG del que res ya tiene sus primeras líneas. Si
// no se puede, quedan esas, con la razón.
func previewSVG(ctx context.Context, res InboxPreviewResult, data []byte, draw func(context.Context, []byte, int) ([]byte, error)) (InboxPreviewResult, error) {
	out, err := draw(ctx, data, interaction.PreviewSVGSide)
	if ctx.Err() != nil {
		return InboxPreviewResult{}, ctx.Err()
	}
	var img image.Image
	if err == nil {
		img, _, err = interaction.DecodePreview(out)
	}
	switch {
	case errors.Is(err, svg.ErrUnavailable):
		res.Reason = "no se dibuja: falta rsvg-convert en este host"
	case err != nil:
		res.Reason = "no se dibuja: rsvg-convert no pudo con él"
	default:
		res.Kind, res.Type, res.Image = PreviewImage, interaction.SVGTypeName, img
		res.Lines, res.More = nil, false
	}
	return res, nil
}

// checkInboxFile comprueba que file sigue en inbox/, y si no, da
// inbox.changed.
func checkInboxFile(port targetPort, rootDir string, wsID catalog.ID, file InboxFile) error {
	entries, err := port.ListInbox(rootDir, wsID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(entries, file.sameEntry) {
		return NewError(CategoryGeneral, "inbox.changed", interaction.DisplayPath(file.Name)+" cambió desde que se listó inbox/")
	}
	return nil
}

// SameFile dice si o es el mismo archivo de inbox/ que f: el mismo nombre,
// tamaño, fecha e identidad.
func (f InboxFile) SameFile(o InboxFile) bool { return f.sameEntry(o.entry()) }
