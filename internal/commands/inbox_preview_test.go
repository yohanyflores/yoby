package commands

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color/palette"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/image/bmp"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/target"
)

// readCountPort anota los topes con los que se lee inbox/.
type readCountPort struct {
	targetPort
	limits *[]int
}

func (p readCountPort) ReadInbox(ctx context.Context, rootDir string, wsID catalog.ID, entry inboxEntry, limit int) ([]byte, error) {
	*p.limits = append(*p.limits, limit)
	return p.targetPort.ReadInbox(ctx, rootDir, wsID, entry, limit)
}

// preview lista el inbox y da la vista previa de name, con los topes leídos.
func (f *inboxCmdFixture) preview(t *testing.T, name string) (InboxPreviewResult, []int, error) {
	t.Helper()
	var limits []int
	deps := f.deps
	deps.connect = func(ctx context.Context, resolved target.Resolved, lt localTarget) (targetPort, target.Resolved, error) {
		port, resolved, err := f.deps.connect(ctx, resolved, lt)
		return readCountPort{port, &limits}, resolved, err
	}
	res, err := inboxPreviewAt(f.ctx, f.sf.fx.catalogDir, f.sf.fx.localFile, f.ws, f.file(t, name), deps)
	return res, limits, err
}

// file es la entrada name, como la da InboxList.
func (f *inboxCmdFixture) file(t *testing.T, name string) InboxFile {
	t.Helper()
	list, err := f.list(InboxOptions{Workspace: f.ws})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list.Files, func(g InboxFile) bool { return g.Name == name })
	if i < 0 {
		t.Fatalf("no está %q en %v", name, fileNames(list.Files))
	}
	return list.Files[i]
}

// encoded es una imagen de 40x20 en el formato pedido.
func encoded(t *testing.T, format string) string {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, 40, 20), palette.Plan9)
	var buf bytes.Buffer
	var err error
	switch format {
	case "png":
		err = png.Encode(&buf, img)
	case "jpeg":
		err = jpeg.Encode(&buf, img, nil)
	case "bmp":
		err = bmp.Encode(&buf, img)
	case "gif":
		err = gif.Encode(&buf, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// webp1x1 es un WebP sin pérdida de un píxel; x/image no los escribe.
const webp1x1 = "\x52\x49\x46\x46\x1c\x00\x00\x00\x57\x45\x42\x50\x56\x50\x38\x4c\x0f\x00\x00\x00\x2f\x00\x00\x00\x00\x07\x10\xfd\x8f\xfe\x07\x22\xa2\xff\x01\x00"

// pngHeader es un PNG cuyo encabezado dice w×h, sin píxeles.
func pngHeader(w, h uint32) string {
	ihdr := binary.BigEndian.AppendUint32([]byte("IHDR"), w)
	ihdr = binary.BigEndian.AppendUint32(ihdr, h)
	ihdr = append(ihdr, 8, 2, 0, 0, 0)
	out := binary.BigEndian.AppendUint32([]byte("\x89PNG\r\n\x1a\n"), 13)
	out = append(out, ihdr...)
	return string(binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(ihdr)))
}

func TestInboxPreview(t *testing.T) {
	head := []int{interaction.PreviewHead}
	both := []int{interaction.PreviewHead, interaction.MaxPreviewImage}
	pad := strings.Repeat("\x00", interaction.PreviewHead)
	svg := "<svg xmlns=\"http://www.w3.org/2000/svg\"/>"
	// 64 KiB menos un byte, y un carácter de dos bytes partido por el tope.
	split := strings.Repeat("a", interaction.PreviewHead-1) + "ñ fin"
	cases := map[string]struct {
		content  string
		size     int64 // si no es 0, el archivo crece hasta ahí
		kind     string
		typ      string
		w        int
		lines    []string
		more     bool
		reason   string
		limits   []int
		firstLen int
	}{
		"foto.png":      {content: encoded(t, "png"), kind: PreviewImage, typ: "imagen PNG", w: 40, limits: head},
		"foto.jpg":      {content: encoded(t, "jpeg"), kind: PreviewImage, typ: "imagen JPEG", w: 40, limits: head},
		"foto.gif":      {content: encoded(t, "gif"), kind: PreviewImage, typ: "imagen GIF", w: 40, limits: head},
		"larga.png":     {content: encoded(t, "png") + pad, kind: PreviewImage, typ: "imagen PNG", w: 40, limits: both},
		"sin-ext":       {content: encoded(t, "png"), kind: PreviewImage, typ: "imagen PNG", w: 40, limits: head},
		"dibujo.svg":    {content: svg, kind: PreviewText, lines: []string{svg}, reason: "falta rsvg-convert", limits: head},
		"log.txt":       {content: "\x1b[31mrojo\n\x1b]0;titulo\x07", kind: PreviewText, lines: []string{`\x1b[31mrojo`, `\x1b]0;titulo\x07`}, limits: head},
		"a\nb.txt":      {content: "hola", kind: PreviewText, lines: []string{"hola"}, limits: head},
		"vacio.txt":     {content: "", kind: PreviewText, lines: []string{}, limits: head},
		"partido.txt":   {content: split, kind: PreviewText, more: true, limits: head, firstLen: 1000 + len("…")},
		"datos.bin":     {content: "\x00\x01\x02", kind: PreviewOther, limits: head},
		"informe.pdf":   {content: "%PDF-1.7\n", kind: PreviewOther, typ: "PDF", limits: head},
		"foto.webp":     {content: webp1x1, kind: PreviewImage, typ: "imagen WebP", w: 1, limits: head},
		"rota.webp":     {content: "RIFF\x00\x00\x00\x00WEBPVP8 ", kind: PreviewOther, typ: "imagen WebP", reason: "dañada", limits: head},
		"foto.bmp":      {content: encoded(t, "bmp"), kind: PreviewImage, typ: "imagen BMP", w: 40, limits: head},
		"rota.png":      {content: encoded(t, "png")[:60], kind: PreviewOther, typ: "imagen PNG", reason: "dañada", limits: head},
		"mapa.png":      {content: encoded(t, "png"), size: 25 << 20, kind: PreviewOther, typ: "imagen PNG", reason: "10 MiB", limits: head},
		"gigante.png":   {content: pngHeader(10_000, 4_001), kind: PreviewOther, typ: "imagen PNG", w: 10_000, reason: "40 megapíxeles", limits: head},
		"imposible.gif": {content: "GIF89a", kind: PreviewOther, typ: "imagen GIF", reason: "dañada", limits: head},
	}
	bothInboxFixtures(t, func(t *testing.T, f *inboxCmdFixture) {
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				f.put(t, name, c.content, day)
				size := int64(len(c.content))
				if c.size > 0 {
					size = c.size
					if err := os.Truncate(filepath.Join(f.inbox, name), size); err != nil {
						t.Fatal(err)
					}
				}
				res, limits, err := f.preview(t, name)
				if err != nil {
					t.Fatal(err)
				}
				if res.Kind != c.kind || res.Type != c.typ || res.Size != size || res.Width != c.w || res.More != c.more {
					t.Fatalf("res = %+v", res)
				}
				if c.firstLen > 0 {
					if len(res.Lines) != 1 || len(res.Lines[0]) != c.firstLen {
						t.Fatalf("líneas = %d", len(res.Lines))
					}
				} else if !slices.Equal(res.Lines, c.lines) {
					t.Fatalf("líneas = %q", res.Lines)
				}
				if (res.Image != nil) != (c.kind == PreviewImage) {
					t.Fatalf("imagen = %v", res.Image)
				}
				if c.reason == "" != (res.Reason == "") || !strings.Contains(res.Reason, c.reason) {
					t.Fatalf("razón = %q", res.Reason)
				}
				if !slices.Equal(limits, c.limits) {
					t.Fatalf("lecturas = %v, quiero %v", limits, c.limits)
				}
			})
		}
	})
}

// Un SVG se dibuja entero, y si no se puede, quedan sus primeras líneas.
func TestInboxPreviewSVG(t *testing.T) {
	const doc = "<svg xmlns=\"http://www.w3.org/2000/svg\">\n</svg>"
	bothInboxFixtures(t, func(t *testing.T, f *inboxCmdFixture) {
		var got string
		out, fail := encoded(t, "png"), error(nil)
		f.deps.drawSVG = func(_ context.Context, data []byte, size int) ([]byte, error) {
			got = string(data)
			if size != interaction.PreviewSVGSide {
				t.Errorf("lado = %d", size)
			}
			return []byte(out), fail
		}
		long := doc + strings.Repeat("\n", interaction.PreviewHead)
		f.put(t, "largo.svg", long, day)
		res, limits, err := f.preview(t, "largo.svg")
		if err != nil || res.Kind != PreviewImage || res.Type != "imagen SVG" || res.Image == nil || res.Width != 0 || res.Lines != nil || res.More || res.Reason != "" {
			t.Fatalf("res = %+v, %v", res, err)
		}
		if got != long || !slices.Equal(limits, []int{interaction.PreviewHead, interaction.MaxPreviewImage}) {
			t.Fatalf("se dibujaron %d bytes, lecturas = %v", len(got), limits)
		}

		text := func(name, reason string) {
			t.Helper()
			res, _, err := f.preview(t, name)
			if err != nil || res.Kind != PreviewText || res.Image != nil || len(res.Lines) == 0 || !strings.Contains(res.Reason, reason) {
				t.Fatalf("res = %+v, %v", res, err)
			}
		}
		f.put(t, "roto.svg", doc, day)
		fail = errors.New("roto")
		text("roto.svg", "no pudo con él")
		out, fail = "no es una imagen", nil
		text("roto.svg", "no pudo con él")

		got = ""
		f.put(t, "enorme.svg", doc+strings.Repeat("\n", interaction.MaxPreviewImage), day)
		text("enorme.svg", "10 MiB")
		if got != "" {
			t.Fatal("dibujó uno de más de 10 MiB")
		}

		ctx, cancel := context.WithCancel(context.Background())
		f.ctx, f.deps.drawSVG = ctx, func(context.Context, []byte, int) ([]byte, error) { cancel(); return nil, errors.New("cortado") }
		file := f.file(t, "roto.svg")
		if _, err := inboxPreviewAt(ctx, f.sf.fx.catalogDir, f.sf.fx.localFile, f.ws, file, f.deps); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelada: %v", err)
		}
	})
}

// Un archivo reemplazado después de listarse no se muestra, y otro comando en
// curso no la frena.
func TestInboxPreviewCambiadoYOcupado(t *testing.T) {
	bothInboxFixtures(t, func(t *testing.T, f *inboxCmdFixture) {
		f.put(t, "nota.txt", "hola", day)
		file := f.file(t, "nota.txt")
		release, err := f.sf.deps.open.localTarget().LockWorkspace(f.project())
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		if _, _, err := f.preview(t, "nota.txt"); err != nil {
			t.Fatal(err)
		}
		f.put(t, "nota.txt", "otra", 0)
		_, err = inboxPreviewAt(f.ctx, f.sf.fx.catalogDir, f.sf.fx.localFile, f.ws, file, f.deps)
		requireCode(t, err, "inbox.changed", CategoryGeneral)
		if !f.file(t, "nota.txt").SameFile(f.file(t, "nota.txt")) || f.file(t, "nota.txt").SameFile(file) {
			t.Fatal("SameFile no distingue el archivo reemplazado")
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		f.ctx = ctx
		if _, _, err := f.preview(t, "nota.txt"); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelada: %v", err)
		}
	})
}
