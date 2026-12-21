package commands

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yohanyflores/yoby/internal/interaction"
)

// Las notificaciones de `view` y `receive` (ADR-0031) son para una persona
// que acaba de pulsar un atajo: el título dice qué pasó y en qué workspace;
// el cuerpo, qué archivo, dónde quedó y qué hacer, en lenguaje llano. Sin
// códigos de error, tipos MIME ni rutas largas: el home se abrevia con `~`.
// Todo lo que viene del contenedor se muestra con DisplayPath y el cuerpo
// entero se escapa con EscapeMarkup.

// notifyTitles son, por comando, el título al terminar bien y con un error.
var notifyTitles = map[string][2]string{
	"view":    {"Abierto en el editor", "No se pudo abrir"},
	"receive": {"Traído al host", "No se pudo traer"},
}

// withWorkspace agrega el workspace al título, si se conoce.
func withWorkspace(title, ws string) string {
	if ws == "" {
		return title
	}
	return title + " · " + ws
}

// noticeHome es el home del host para abreviar rutas, o "" si no se sabe.
func noticeHome(deps sendDeps) string {
	if deps.userHome == nil {
		return ""
	}
	home, err := deps.userHome()
	if err != nil {
		return ""
	}
	return home
}

// homeShort abrevia con `~` el home al comienzo de cada ruta dentro de s:
// donde empieza s o tras un espacio, comillas o paréntesis. Una aparición en
// medio de otra ruta (`/backup/home/ana/x`) queda igual.
func homeShort(s, home string) string {
	home = strings.TrimSuffix(home, "/")
	if home == "" {
		return s
	}
	prefix := home + "/"
	var b strings.Builder
	for {
		i := strings.Index(s, prefix)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		before, _ := utf8.DecodeLastRuneInString(s[:i])
		if i == 0 || strings.ContainsRune(" \t\"'(«", before) {
			b.WriteString("~/")
		} else {
			b.WriteString(prefix)
		}
		s = s[i+len(prefix):]
	}
}

// sentence pone en mayúscula la primera letra de msg, si su primera palabra
// es solo de letras, y le agrega un punto final si no termina en un signo.
// Los mensajes de error que llegan a una notificación empiezan con prosa
// («la ruta …», «el archivo …»), nunca con un nombre del usuario: así la
// mayúscula no cambia un nombre.
func sentence(msg string) string {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return msg
	}
	first, _, _ := strings.Cut(msg, " ")
	if first != "" && strings.IndexFunc(first, func(r rune) bool { return !unicode.IsLetter(r) }) < 0 {
		r, size := utf8.DecodeRuneInString(msg)
		msg = string(unicode.ToUpper(r)) + msg[size:]
	}
	if !strings.HasSuffix(msg, ".") && !strings.HasSuffix(msg, "?") && !strings.HasSuffix(msg, "!") {
		msg += "."
	}
	return msg
}

// notifyError muestra el error de cmd (view o receive) como notificación.
func notifyError(ctx context.Context, deps sendDeps, cmd, ws string, err error) {
	if deps.notify == nil {
		return
	}
	body := interaction.EscapeMarkup(sentence(homeShort(err.Error(), noticeHome(deps))))
	_ = deps.notify(ctx, withWorkspace(notifyTitles[cmd][1], ws), body, true)
}

// noticeWorkspace es el workspace del título: el resuelto o, si el comando
// falló antes de resolverlo, el de --workspace o YOBY_WORKSPACE, sin leer el
// catálogo.
func noticeWorkspace(resolved, flag string, deps sendDeps) string {
	if resolved != "" {
		return resolved
	}
	if flag != "" || deps.getenv == nil {
		return flag
	}
	return deps.getenv("YOBY_WORKSPACE")
}

// notifyReceiveError muestra un error de receive. Si el archivo ya quedó
// guardado y falló abrirlo o copiarlo, el título lo dice: el archivo no se
// perdió.
func notifyReceiveError(ctx context.Context, deps sendDeps, ws string, res ReceiveResult, err error) {
	if deps.notify == nil {
		return
	}
	title := notifyTitles["receive"][1]
	if e, ok := AsError(err); ok && res.Path != "" {
		switch e.Code {
		case "open.failed":
			title = "Descargado sin abrir"
		case "clipboard.unavailable":
			title = "Descargado sin copiar"
		}
	}
	body := interaction.EscapeMarkup(sentence(homeShort(err.Error(), noticeHome(deps))))
	_ = deps.notify(ctx, withWorkspace(title, ws), body, true)
}

// notifyReceived muestra el resultado de receive como notificación.
func notifyReceived(ctx context.Context, deps sendDeps, res ReceiveResult) {
	if deps.notify == nil {
		return
	}
	summary, body := receiveNotice(res, noticeHome(deps))
	_ = deps.notify(ctx, summary, body, false)
}

// receiveNotice es el título y el cuerpo de un receive que terminó bien.
func receiveNotice(res ReceiveResult, home string) (summary, body string) {
	title := notifyTitles["receive"][0]
	text := fmt.Sprintf("%s (%s) quedó en %s.", interaction.DisplayPath(filepath.Base(res.Path)), humanSize(res.Size),
		homeShort(interaction.DisplayPath(filepath.Dir(res.Path)), home))
	if res.ClipboardType != "" {
		title = "Copiado al portapapeles"
		if strings.HasPrefix(res.ClipboardType, "image/") {
			text += " Puedes pegarlo como imagen."
		} else {
			text += " Puedes pegarlo en el gestor de archivos."
		}
	}
	if opened, ok := openedWith[interaction.OpenKind(res.Open)]; ok {
		title = "Abierto en el host"
		text += " Se abrió " + opened + "."
	}
	return withWorkspace(title, res.Workspace), interaction.EscapeMarkup(text)
}

// openedWith dice, por cómo se abrió, con qué.
var openedWith = map[interaction.OpenKind]string{
	interaction.OpenViewer: "con su visor",
	interaction.OpenText:   "con el editor de texto",
	interaction.OpenImage:  "con la aplicación de imágenes",
}

// notifyViewed muestra el resultado de view como notificación.
func notifyViewed(ctx context.Context, deps sendDeps, res ViewResult) {
	if deps.notify == nil {
		return
	}
	summary, body := viewNotice(res)
	_ = deps.notify(ctx, summary, body, false)
}

// viewNotice es el título y el cuerpo de un view que terminó bien.
func viewNotice(res ViewResult) (summary, body string) {
	where := map[string]string{"floating": "en un panel flotante", "right": "en un panel a la derecha",
		"down": "en un panel abajo", "tab": "en una pestaña nueva"}[res.In]
	text := interaction.DisplayPath(path.Base(res.Path))
	if res.Line > 1 {
		text += fmt.Sprintf(", en la línea %d,", res.Line)
	}
	text += " " + where + "."
	return withWorkspace(notifyTitles["view"][0], res.Workspace), interaction.EscapeMarkup(text)
}
