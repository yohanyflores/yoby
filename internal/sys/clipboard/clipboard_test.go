package clipboard

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeBin escribe en dir un ejecutable de sh que anota sus argumentos (uno
// por línea, tras una línea `--- <nombre>`) en $FAKE_LOG y después corre
// body. Usa solo órdenes internas de sh: el PATH de la prueba es aislado.
func fakeBin(t *testing.T, dir, name, body string) {
	t.Helper()
	script := "#!/bin/sh\nprintf -- '--- %s\\n' " + name + " >> \"$FAKE_LOG\"\nfor a in \"$@\"; do printf '%s\\n' \"$a\" >> \"$FAKE_LOG\"; done\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// isolated deja un PATH con solo dir y el registro en $FAKE_LOG, y borra
// las variables del escritorio.
func isolated(t *testing.T) (dir, log string) {
	t.Helper()
	dir = t.TempDir()
	log = filepath.Join(t.TempDir(), "log")
	t.Setenv("PATH", dir)
	t.Setenv("FAKE_LOG", log)
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", "")
	t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", "")
	return dir, log
}

// calls devuelve, por binario, los argumentos de cada llamada.
func calls(t *testing.T, log string) map[string][][]string {
	t.Helper()
	data, err := os.ReadFile(log)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	out := map[string][][]string{}
	var name string
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if n, ok := strings.CutPrefix(line, "--- "); ok {
			name = n
			out[name] = append(out[name], []string{})
			continue
		}
		last := len(out[name]) - 1
		out[name][last] = append(out[name][last], line)
	}
	return out
}

func TestOpenElige(t *testing.T) {
	t.Run("sin escritorio", func(t *testing.T) {
		dir, _ := isolated(t)
		fakeBin(t, dir, "wl-paste", "")
		fakeBin(t, dir, "xclip", "")
		if _, err := Open(); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("Wayland sin wl-paste usa xclip con DISPLAY", func(t *testing.T) {
		dir, _ := isolated(t)
		fakeBin(t, dir, "xclip", "")
		t.Setenv("WAYLAND_DISPLAY", "wayland-1")
		t.Setenv("DISPLAY", ":0")
		c, err := Open()
		if err != nil || c.Backend != X11 {
			t.Fatalf("c = %+v, err = %v", c, err)
		}
	})
	t.Run("Wayland", func(t *testing.T) {
		dir, _ := isolated(t)
		fakeBin(t, dir, "wl-paste", "")
		fakeBin(t, dir, "xclip", "")
		t.Setenv("WAYLAND_DISPLAY", "wayland-1")
		t.Setenv("DISPLAY", ":0")
		c, err := Open()
		if err != nil || c.Backend != Wayland || c.CanWrite() {
			t.Fatalf("c = %+v, err = %v (sin wl-copy no se puede escribir)", c, err)
		}
	})
	t.Run("DISPLAY sin xclip", func(t *testing.T) {
		_, _ = isolated(t)
		t.Setenv("DISPLAY", ":0")
		if _, err := Open(); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestWayland(t *testing.T) {
	dir, log := isolated(t)
	t.Setenv("WAYLAND_DISPLAY", "wayland-1")
	fakeBin(t, dir, "wl-paste", `case "$1" in
--list-types) printf 'image/png\ntext/uri-list\n' ;;
*) printf 'PNGDATA' ;;
esac`)
	fakeBin(t, dir, "wl-copy", `while IFS= read -r l || [ -n "$l" ]; do printf 'stdin=%s\n' "$l" >> "$FAKE_LOG"; done`)
	c, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	types, err := c.Types(ctx)
	if err != nil || !slices.Equal(types, []string{"image/png", "text/uri-list"}) {
		t.Fatalf("types = %q, err = %v", types, err)
	}
	data, err := c.Read(ctx, "image/png")
	if err != nil || string(data) != "PNGDATA" {
		t.Fatalf("data = %q, err = %v", data, err)
	}
	if err := c.WriteText(ctx, "/workspace/inbox/a.png "); err != nil {
		t.Fatal(err)
	}
	got := calls(t, log)
	if want := [][]string{{"--list-types"}, {"--no-newline", "--type", "image/png"}}; !equalCalls(got["wl-paste"], want) {
		t.Errorf("wl-paste: %q", got["wl-paste"])
	}
	if want := [][]string{{"--type", "text/plain;charset=utf-8", "stdin=/workspace/inbox/a.png "}}; !equalCalls(got["wl-copy"], want) {
		t.Errorf("wl-copy: %q", got["wl-copy"])
	}
}

func TestX11UsaLaSeleccionClipboard(t *testing.T) {
	dir, log := isolated(t)
	t.Setenv("DISPLAY", ":0")
	fakeBin(t, dir, "xclip", `case "$4" in
TARGETS) printf 'TARGETS\nimage/png\n' ;;
image/png) printf 'PNG' ;;
esac
if [ "$3" = "-i" ]; then while IFS= read -r l || [ -n "$l" ]; do printf 'stdin=%s\n' "$l" >> "$FAKE_LOG"; done; fi`)
	c, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if types, err := c.Types(ctx); err != nil || !slices.Equal(types, []string{"TARGETS", "image/png"}) {
		t.Fatalf("types = %q, err = %v", types, err)
	}
	if data, err := c.Read(ctx, "image/png"); err != nil || string(data) != "PNG" {
		t.Fatalf("data = %q, err = %v", data, err)
	}
	if err := c.WriteText(ctx, "x "); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"-selection", "clipboard", "-t", "TARGETS", "-o"},
		{"-selection", "clipboard", "-t", "image/png", "-o"},
		{"-selection", "clipboard", "-i", "stdin=x "},
	}
	if got := calls(t, log)["xclip"]; !equalCalls(got, want) {
		t.Fatalf("xclip: %q", got)
	}
}

func TestPortapapelesVacio(t *testing.T) {
	dir, _ := isolated(t)
	t.Setenv("WAYLAND_DISPLAY", "wayland-1")
	fakeBin(t, dir, "wl-paste", `echo "Nothing is copied" >&2; exit 1`)
	c, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	types, err := c.Types(context.Background())
	if err != nil || len(types) != 0 {
		t.Fatalf("types = %q, err = %v", types, err)
	}
}

// WriteText no se cuelga si wl-copy deja un hijo en segundo plano con la
// salida heredada.
func TestWriteTextNoEsperaAlHijo(t *testing.T) {
	dir, _ := isolated(t)
	t.Setenv("WAYLAND_DISPLAY", "wayland-1")
	fakeBin(t, dir, "wl-paste", "")
	// El hijo duerme con la salida estándar heredada (sleep es interno de
	// algunos sh; si no, un bucle con read sobre una tubería vacía).
	fakeBin(t, dir, "wl-copy", `while IFS= read -r l; do :; done; ( exec 0</dev/null; i=0; while [ $i -lt 3000000 ]; do i=$((i+1)); done ) &`)
	c, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := c.WriteText(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("WriteText esperó al hijo: %v", d)
	}
}

func TestNotify(t *testing.T) {
	t.Run("sin notify-send", func(t *testing.T) {
		_, _ = isolated(t)
		if err := Notify(context.Background(), "a", "b", false); !errors.Is(err, ErrNoNotifier) {
			t.Fatalf("err = %v", err)
		}
		if _, err := NotifyConfirm(context.Background(), "a", "b"); !errors.Is(err, ErrNoConfirmation) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("aviso", func(t *testing.T) {
		dir, log := isolated(t)
		fakeBin(t, dir, "notify-send", "")
		if err := Notify(context.Background(), "yoby send", "-x rutas", true); err != nil {
			t.Fatal(err)
		}
		want := [][]string{{"--app-name=yoby", "--urgency=critical", "--", "yoby send", "-x rutas"}}
		if got := calls(t, log)["notify-send"]; !equalCalls(got, want) {
			t.Fatalf("notify-send: %q", got)
		}
	})
	for _, c := range []struct {
		name, body string
		want       bool
		err        error
	}{
		{"Enviar", "printf 'send\\n'", true, nil},
		{"Cancelar", "printf 'cancel\\n'", false, nil},
		{"cerrada", "", false, nil},
		{"sin botones", "echo 'no actions' >&2; exit 1", false, ErrNoConfirmation},
	} {
		t.Run("confirmación "+c.name, func(t *testing.T) {
			dir, log := isolated(t)
			fakeBin(t, dir, "notify-send", c.body)
			ok, err := NotifyConfirm(context.Background(), "¿Enviar?", "/home/u/a.pdf")
			if ok != c.want || !errors.Is(err, c.err) {
				t.Fatalf("ok = %v, err = %v", ok, err)
			}
			args := calls(t, log)["notify-send"][0]
			for _, a := range []string{"--action=send=Enviar", "--action=cancel=Cancelar", "--wait"} {
				if !slices.Contains(args, a) {
					t.Errorf("falta %s en %q", a, args)
				}
			}
		})
	}
}

func TestTerminalConfirm(t *testing.T) {
	for in, want := range map[string]bool{"s\n": true, "Sí\n": true, "yes": true, "\n": false, "n\n": false, "": false, "enviar\n": false} {
		var out strings.Builder
		got, err := TerminalConfirm(strings.NewReader(in), &out, "¿Enviar? [s/N] ")
		if err != nil || got != want {
			t.Errorf("%q: got %v, err %v", in, got, err)
		}
		if out.String() != "¿Enviar? [s/N] " {
			t.Errorf("prompt: %q", out.String())
		}
	}
}

// La línea vuelve tal cual, y el fin de la entrada se distingue de una
// respuesta: quien exige un nombre exacto no puede aceptar uno a medias.
func TestTerminalAsk(t *testing.T) {
	for in, want := range map[string]struct {
		line string
		err  error
	}{
		"api-fix\n":   {"api-fix", nil},
		"api-fix\r\n": {"api-fix", nil},
		" api-fix \n": {" api-fix ", nil},
		"\n":          {"", nil},
		"api-fix":     {"api-fix", io.EOF},
		"":            {"", io.EOF},
	} {
		got, err := TerminalAsk(strings.NewReader(in), io.Discard, "? ")
		if got != want.line || !errors.Is(err, want.err) {
			t.Errorf("%q: %q, %v; esperaba %q, %v", in, got, err, want.line, want.err)
		}
	}
}

func TestActiveWindow(t *testing.T) {
	t.Run("sin Hyprland", func(t *testing.T) {
		dir, _ := isolated(t)
		fakeBin(t, dir, "hyprctl", "")
		if _, err := ActiveWindow(context.Background()); !errors.Is(err, ErrWindowUnavailable) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("sin hyprctl", func(t *testing.T) {
		_, _ = isolated(t)
		t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", "x")
		if _, err := ActiveWindow(context.Background()); !errors.Is(err, ErrWindowUnavailable) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("ventana", func(t *testing.T) {
		dir, log := isolated(t)
		t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", "x")
		fakeBin(t, dir, "hyprctl", `printf '{"address":"0x1","class":"dev.yoby.ws-api-fix","title":"yoby · api-fix","pid":3}\n'`)
		w, err := ActiveWindow(context.Background())
		if err != nil || w.Class != "dev.yoby.ws-api-fix" || w.Title != "yoby · api-fix" {
			t.Fatalf("w = %+v, err = %v", w, err)
		}
		if got := calls(t, log)["hyprctl"]; !equalCalls(got, [][]string{{"activewindow", "-j"}}) {
			t.Fatalf("hyprctl: %q", got)
		}
	})
	t.Run("sin ventana activa", func(t *testing.T) {
		dir, _ := isolated(t)
		t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", "x")
		fakeBin(t, dir, "hyprctl", `printf '{}\n'`)
		w, err := ActiveWindow(context.Background())
		if err != nil || w.Class != "" {
			t.Fatalf("w = %+v, err = %v", w, err)
		}
	})
}

func equalCalls(got, want [][]string) bool {
	return slices.EqualFunc(got, want, func(a, b []string) bool { return slices.Equal(a, b) })
}

func TestSoloWlCopy(t *testing.T) {
	dir, log := isolated(t)
	// Solo internos de sh: el PATH es aislado.
	fakeBin(t, dir, "wl-copy", `while IFS= read -r l || [ -n "$l" ]; do printf 'leido:%s\n' "$l" >> "$FAKE_LOG"; done`)
	t.Setenv("WAYLAND_DISPLAY", "wayland-1")
	c, err := Open()
	if err != nil || !c.CanWrite() {
		t.Fatalf("c = %+v, err = %v: con wl-copy se pueden dejar las rutas", c, err)
	}
	if err := c.WriteText(context.Background(), "/workspace/inbox/foto.png"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(log); !strings.Contains(string(data), "leido:/workspace/inbox/foto.png") {
		t.Fatalf("wl-copy no recibió el texto: %q", data)
	}
	if _, err := c.Types(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Types sin wl-paste: err = %v", err)
	}
	if _, err := c.Read(context.Background(), "image/png"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Read sin wl-paste: err = %v", err)
	}
}

// Sin conexión con el servidor gráfico, el portapapeles no está disponible:
// no es lo mismo que no tener nada copiado.
func TestServidorGraficoInaccesible(t *testing.T) {
	t.Run("xclip", func(t *testing.T) {
		dir, _ := isolated(t)
		fakeBin(t, dir, "xclip", `echo "Error: Can't open display: :0" >&2; exit 1`)
		t.Setenv("DISPLAY", ":0")
		c, err := Open()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Types(context.Background()); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("wl-paste", func(t *testing.T) {
		dir, _ := isolated(t)
		fakeBin(t, dir, "wl-paste", `echo "Failed to connect to a Wayland server: No such file or directory" >&2; exit 1`)
		t.Setenv("WAYLAND_DISPLAY", "wayland-9")
		c, err := Open()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Types(context.Background()); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v", err)
		}
	})
	// xclip 0.13 y el de Fedora (con el parche que nombra al propietario)
	// avisan distinto que no hay nada copiado.
	for _, msg := range []string{"Error: target TARGETS not available", "xclip: Error: There is no owner for the CLIPBOARD selection"} {
		t.Run("xclip sin selección: "+msg, func(t *testing.T) {
			dir, _ := isolated(t)
			fakeBin(t, dir, "xclip", `echo "`+msg+`" >&2; exit 1`)
			t.Setenv("DISPLAY", ":0")
			c, _ := Open()
			if types, err := c.Types(context.Background()); err != nil || len(types) != 0 {
				t.Fatalf("types = %q, err = %v", types, err)
			}
		})
	}
}

func TestWaylandSinSeat(t *testing.T) {
	dir, _ := isolated(t)
	fakeBin(t, dir, "wl-paste", `echo "The compositor does not seem to implement seat" >&2; exit 1`)
	t.Setenv("WAYLAND_DISPLAY", "wayland-1")
	c, _ := Open()
	if _, err := c.Types(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v: solo «nada copiado» es vacío", err)
	}
}

// gStrcompress imita lo que hace notify-send con el cuerpo (g_strcompress):
// interpreta los escapes de C.
func gStrcompress(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch c := s[i]; {
		case c >= '0' && c <= '7':
			v, n := 0, 0
			for n < 3 && i < len(s) && s[i] >= '0' && s[i] <= '7' {
				v = v*8 + int(s[i]-'0')
				i++
				n++
			}
			i--
			b.WriteByte(byte(v))
		case c == 'n':
			b.WriteByte('\n')
		case c == 't':
			b.WriteByte('\t')
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// Lo que muestra el notificador es exactamente el cuerpo pedido, aunque un
// nombre tenga `\000` o `\n` literales.
func TestNotifyCuerpoConBarras(t *testing.T) {
	dir, log := isolated(t)
	fakeBin(t, dir, "notify-send", `printf 'send\n'`)
	body := `inbox/foto.png\000 → /home/u/privado.txt` + "\n" + `otro\nnombre`
	if ok, err := NotifyConfirm(context.Background(), "yoby send", body); err != nil || !ok {
		t.Fatalf("ok = %v, err = %v", ok, err)
	}
	if err := Notify(context.Background(), "yoby send", body, false); err != nil {
		t.Fatal(err)
	}
	got := calls(t, log)["notify-send"]
	if len(got) != 2 {
		t.Fatalf("llamadas = %q", got)
	}
	for _, call := range got {
		// El registro es una línea por argumento: el cuerpo, con su salto de
		// línea real, ocupa las dos últimas.
		arg := strings.Join(call[len(call)-2:], "\n")
		if shown := gStrcompress(arg); shown != body {
			t.Fatalf("el notificador mostraría %q, se pidió %q", shown, body)
		}
	}
}

// TestMain hace del binario de pruebas un escritor falso: con
// YOBY_FAKE_COPY_OUT, copia su entrada a ese archivo y sale, con error si
// hay YOBY_FAKE_COPY_FAIL. El script falso de sh solo hace `exec` (interno)
// de este binario, así que se comprueban los bytes exactos, incluidos NUL.
func TestMain(m *testing.M) {
	if out := os.Getenv("YOBY_FAKE_COPY_OUT"); out != "" {
		data, _ := io.ReadAll(os.Stdin)
		_ = os.WriteFile(out, data, 0o644)
		if os.Getenv("YOBY_FAKE_COPY_FAIL") != "" {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// byteWriter instala un escritor falso que guarda lo recibido y devuelve la
// ruta donde lo guarda.
func byteWriter(t *testing.T, dir, name string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "recibido")
	t.Setenv("YOBY_FAKE_COPY_OUT", out)
	t.Setenv("FAKE_SELF", self)
	fakeBin(t, dir, name, `exec "$FAKE_SELF"`)
	return out
}

func TestWriteData(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\xff\n\n\x00fin")

	t.Run("wayland recibe los bytes completos con su tipo", func(t *testing.T) {
		dir, log := isolated(t)
		t.Setenv("WAYLAND_DISPLAY", "wayland-1")
		fakeBin(t, dir, "wl-paste", "")
		out := byteWriter(t, dir, "wl-copy")
		c, err := Open()
		if err != nil {
			t.Fatal(err)
		}
		if err := c.WriteData(context.Background(), "image/png", bytes.NewReader(png)); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(out); !bytes.Equal(got, png) {
			t.Fatalf("bytes recibidos = %q", got)
		}
		if got := calls(t, log)["wl-copy"]; !equalCalls(got, [][]string{{"--type", "image/png"}}) {
			t.Fatalf("argumentos = %q", got)
		}
	})

	t.Run("x11 usa xclip con la selección CLIPBOARD", func(t *testing.T) {
		dir, log := isolated(t)
		t.Setenv("DISPLAY", ":0")
		out := byteWriter(t, dir, "xclip")
		c, err := Open()
		if err != nil {
			t.Fatal(err)
		}
		list := "file:///home/u/a.pdf\r\n"
		if err := c.WriteData(context.Background(), "text/uri-list", strings.NewReader(list)); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(out); string(got) != list {
			t.Fatalf("bytes recibidos = %q", got)
		}
		if got := calls(t, log)["xclip"]; !equalCalls(got, [][]string{{"-selection", "clipboard", "-t", "text/uri-list", "-i"}}) {
			t.Fatalf("argumentos = %q", got)
		}
	})

	t.Run("solo wl-copy", func(t *testing.T) {
		dir, _ := isolated(t)
		t.Setenv("WAYLAND_DISPLAY", "wayland-1")
		out := byteWriter(t, dir, "wl-copy")
		c, err := Open()
		if err != nil {
			t.Fatal(err)
		}
		if err := c.WriteData(context.Background(), "image/png", bytes.NewReader(png)); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(out); !bytes.Equal(got, png) {
			t.Fatalf("bytes recibidos = %q", got)
		}
	})

	t.Run("un escritor que sale con error devuelve el error", func(t *testing.T) {
		dir, _ := isolated(t)
		t.Setenv("WAYLAND_DISPLAY", "wayland-1")
		byteWriter(t, dir, "wl-copy")
		t.Setenv("YOBY_FAKE_COPY_FAIL", "1")
		c, err := Open()
		if err != nil {
			t.Fatal(err)
		}
		if err := c.WriteData(context.Background(), "image/png", bytes.NewReader(png)); err == nil {
			t.Fatal("se esperaba un error")
		}
	})

	t.Run("sin escritor", func(t *testing.T) {
		c := &Clipboard{Backend: Wayland}
		if err := c.WriteData(context.Background(), "image/png", bytes.NewReader(png)); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("no espera al hijo que queda en segundo plano", func(t *testing.T) {
		dir, _ := isolated(t)
		t.Setenv("WAYLAND_DISPLAY", "wayland-1")
		fakeBin(t, dir, "wl-copy", `while IFS= read -r l; do :; done; ( exec 0</dev/null; i=0; while [ $i -lt 3000000 ]; do i=$((i+1)); done ) &`)
		c, err := Open()
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if err := c.WriteData(context.Background(), "text/uri-list", strings.NewReader("file:///a\r\n")); err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); d > 2*time.Second {
			t.Fatalf("WriteData esperó al hijo: %v", d)
		}
	})
}

func TestNotifyChoose(t *testing.T) {
	actions := []Action{{ID: "text", Label: "Abrir como texto"}, {ID: "folder", Label: "Mostrar carpeta"}}
	for _, c := range []struct {
		name, body, want string
		err              error
	}{
		{"acción elegida", "printf 'folder\\n'", "folder", nil},
		{"cerrada", "", "", nil},
		{"respuesta desconocida", "printf 'otra\\n'", "", nil},
		{"sin botones", "echo 'no actions' >&2; exit 1", "", ErrNoConfirmation},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, log := isolated(t)
			fakeBin(t, dir, "notify-send", c.body)
			got, err := NotifyChoose(context.Background(), "yoby receive", "a &amp; b", false, actions)
			if got != c.want || !errors.Is(err, c.err) {
				t.Fatalf("got %q, err %v", got, err)
			}
			want := [][]string{{"--app-name=yoby", "--action=text=Abrir como texto", "--action=folder=Mostrar carpeta", "--wait", "--", "yoby receive", "a &amp; b"}}
			if args := calls(t, log)["notify-send"]; !equalCalls(args, want) {
				t.Fatalf("notify-send: %q", args)
			}
		})
	}
	t.Run("sin notify-send", func(t *testing.T) {
		_, _ = isolated(t)
		if _, err := NotifyChoose(context.Background(), "a", "b", false, actions); !errors.Is(err, ErrNoConfirmation) {
			t.Fatalf("err = %v", err)
		}
	})
}
