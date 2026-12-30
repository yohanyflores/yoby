package commands

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// ViewOptions agrupa los parámetros de
// `yoby view [--workspace <ws>] [--in <lugar>] [--from-clipboard] [--notify] <ruta>[:<línea>[:<columna>]]`.
type ViewOptions struct {
	Workspace string
	Path      string
	// In es el lugar pedido con --in; vacío, el configurado.
	In string
	// FromClipboard toma la ruta del portapapeles del host.
	FromClipboard bool
	// Notify muestra el resultado y los errores como notificación.
	Notify bool
}

// ViewResult es el resultado de `yoby view`.
type ViewResult struct {
	Workspace string `json:"workspace"`
	Path      string `json:"path"`
	Line      int    `json:"line,omitempty"`
	In        string `json:"in"`
	// Pane es el panel nuevo (`terminal_<n>`) o la pestaña nueva (su id).
	Pane string `json:"pane"`
}

func (r ViewResult) Text() string {
	where := map[string]string{"floating": "un panel flotante", "right": "un panel a la derecha",
		"down": "un panel abajo", "tab": "una pestaña nueva"}[r.In]
	loc := r.Path
	if r.Line > 0 {
		loc += ":" + strconv.Itoa(r.Line)
	}
	return fmt.Sprintf("Abierto %s en %s de %s", interaction.DisplayPath(loc), where, r.Workspace)
}

// viewSettle es la espera corta y fija antes de comprobar que el panel nuevo
// sigue vivo: cubre un editor que termina enseguida (diseño, decisión 3).
const viewSettle = 600 * time.Millisecond

// viewEditorScript toma la primera palabra del editor del entorno de mise
// del workspace e imprime `ok <editor>` si es un ejecutable, o
// `missing <editor>` si no. Termina bien en los dos casos: en remoto, la
// salida de un comando que falla no vuelve.
const viewEditorScript = `e=${VISUAL:-${EDITOR:-nvim}}; set -- $e; ` +
	`if command -v "$1" >/dev/null 2>&1; then printf 'ok %s\n' "$1"; else printf 'missing %s\n' "$1"; fi`

// viewOpenScript abre el editor en la carpeta del archivo ($3), en la línea
// $1 del archivo $2. Las capas de mise vienen siempre de /workspace.
const viewOpenScript = `cd "$3" || exit 1; exec ${VISUAL:-${EDITOR:-nvim}} "+$1" "$2"`

// viewMise es el comienzo del comando con el entorno de mise del workspace.
var viewMise = []string{"mise", "--cd", workspace.LayersWorkDir, "exec", "--", "sh", "-c"}

// View abre una ruta del workspace con el editor, en un panel nuevo de su
// sesión de zellij (ADR-0031).
func View(ctx context.Context, opts ViewOptions) (ViewResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ViewResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return viewAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultSendDeps())
}

func viewAt(ctx context.Context, catalogDir, localFile string, opts ViewOptions, deps sendDeps) (ViewResult, error) {
	res, err := viewRun(ctx, catalogDir, localFile, opts, deps)
	err = preferTransport(err)
	if !opts.Notify {
		return res, err
	}
	if e, ok := AsError(err); ok && e.Code == "view.binary" && res.Path != "" {
		notifyBinary(ctx, catalogDir, localFile, deps, res)
		return res, err
	}
	if err != nil {
		notifyError(ctx, deps, "view", noticeWorkspace(res.Workspace, opts.Workspace, deps), err)
	} else {
		notifyViewed(ctx, deps, res)
	}
	return res, err
}

// actionDownloadOpen es el botón de un view.binary.
const actionDownloadOpen = "download"

// notifyBinary avisa que res.Path es binario y ofrece «Descargar y abrir»:
// al elegirlo, lo trae como `receive --downloads --open --notify`, que
// muestra su propio resultado. Corre después de soltar la exclusión del
// workspace. Sin botones, solo avisa.
func notifyBinary(ctx context.Context, catalogDir, localFile string, deps sendDeps, res ViewResult) {
	summary := "No se abre en el editor · " + res.Workspace
	body := interaction.EscapeMarkup(interaction.DisplayPath(path.Base(res.Path)) + " es un archivo binario. Puedes descargarlo y abrirlo en el host.")
	chosen, err := deps.notifyChoose(ctx, summary, body, false,
		[]clipboard.Action{{ID: actionDownloadOpen, Label: "Descargar y abrir"}})
	if err != nil {
		if errors.Is(err, clipboard.ErrNoConfirmation) && deps.notify != nil {
			_ = deps.notify(ctx, summary, body, false)
		}
		return
	}
	if chosen == actionDownloadOpen {
		_, _ = receiveAt(ctx, catalogDir, localFile, ReceiveOptions{
			Workspace: res.Workspace, Path: res.Path, Downloads: true, Open: true, Notify: true,
		}, deps)
	}
}

func viewRun(ctx context.Context, catalogDir, localFile string, opts ViewOptions, deps sendDeps) (ViewResult, error) {
	if deps.getenv("YOBY_LANE") != "" {
		return ViewResult{}, NewError(CategoryGeneral, "view.lane_unsupported",
			"yoby view no abre rutas en la sesión de una lane")
	}
	var in config.OpenIn
	if opts.In != "" {
		parsed, err := config.ParseOpenIn(opts.In)
		if err != nil {
			return ViewResult{}, NewError(CategoryUsage, "usage.invalid_flag", "--in: "+err.Error())
		}
		in = parsed
	}
	raw := opts.Path
	if opts.FromClipboard {
		text, err := clipboardPointed(ctx, deps.openClipboard)
		if err != nil {
			return ViewResult{}, err
		}
		raw = text
	}
	name, err := workspaceFromEnv(opts.Workspace, deps.getenv)
	if err != nil {
		return ViewResult{}, err
	}
	cat, wsID, resolved, localCfg, err := resolveTransferTargetLocal(catalogDir, localFile, name)
	if err != nil {
		return ViewResult{}, err
	}
	if deps.inWorktreeTab(ctx, wsID.String()) {
		return ViewResult{}, NewError(CategoryGeneral, "view.lane_unsupported",
			"yoby view no abre rutas desde el tab de un worktree")
	}
	res := ViewResult{Workspace: wsID.String()}
	if in == "" {
		in, _ = localCfg.Interaction.OpenInFor(wsID.String())
	}
	res.In = string(in)

	s, err := openTransferSession(ctx, deps.open, cat, wsID, resolved, false)
	if err != nil {
		return res, err
	}
	defer s.Close()

	focus, err := observeFocus(ctx, s)
	if err != nil {
		return res, err
	}
	switch {
	case focus.Clients == 0:
		return res, NewError(CategoryGeneral, "view.no_client",
			fmt.Sprintf("no hay ninguna ventana conectada a la sesión de %s: ábrela con `yoby attach %s`", wsID, wsID))
	case focus.Clients > 1:
		return res, NewError(CategoryGeneral, "view.no_client",
			fmt.Sprintf("hay %d ventanas conectadas a la sesión de %s y yoby no sabe en cuál abrir: deja una sola", focus.Clients, wsID))
	case focus.Pane == "":
		return res, NewError(CategoryGeneral, "view.no_client",
			fmt.Sprintf("el panel con foco en la sesión de %s no es una terminal: pasa el foco a una y vuelve a intentarlo", wsID))
	}
	file, err := resolvePointed(ctx, s, workspaceRepos(cat, wsID), raw, focus.Cwd, opts.FromClipboard)
	if err != nil {
		return res, err
	}
	res.Path, res.Line = file.Path, file.Line
	if file.Binary {
		return res, NewError(CategoryGeneral, "view.binary",
			fmt.Sprintf("el archivo %s es binario y no se abre en el editor: tráelo al host con `yoby receive --downloads --open` y su ruta", interaction.DisplayPath(file.Path)))
	}

	// El editor, en el entorno de mise del workspace, antes de crear nada.
	editorArgs := append(append([]string{}, viewMise...), viewEditorScript)
	out, err := s.port.DockerExec(ctx, s.container.ID, workspace.ContainerRemoteUser, "", nil, editorArgs...)
	if t := findTransport(err); t != nil {
		return res, t
	}
	if err != nil {
		return res, WrapError(CategoryGeneral, "view.failed",
			fmt.Sprintf("no se pudo comprobar el editor en el entorno de mise del workspace: %v", err), err)
	}
	if status, editor, _ := strings.Cut(lastLine(out), " "); status != "ok" {
		if editor == "" {
			editor = "el editor"
		}
		return res, NewError(CategoryGeneral, "view.failed",
			fmt.Sprintf("el editor %s no está instalado en el workspace: revisa VISUAL o EDITOR en su configuración de mise", interaction.DisplayPath(editor)))
	}

	line := file.Line
	if line <= 0 {
		line = 1
	}
	command := append(append([]string{}, viewMise...), viewOpenScript, "sh", strconv.Itoa(line), file.Path, path.Dir(file.Path))
	var action []string
	switch in {
	case config.OpenFloating:
		action = []string{"new-pane", "--floating", "--name=" + path.Base(file.Path), "--close-on-exit", "--"}
	case config.OpenRight, config.OpenDown:
		action = []string{"new-pane", "--direction", string(in), "--name=" + path.Base(file.Path), "--close-on-exit", "--"}
	case config.OpenTab:
		action = []string{"new-tab", "--name=" + path.Base(file.Path), "--close-on-exit", "--"}
	}
	out, err = sessionAction(ctx, s, append(action, command...)...)
	if t := findTransport(err); t != nil {
		return res, t
	}
	if err != nil {
		return res, WrapError(CategoryGeneral, "view.failed", fmt.Sprintf("zellij no abrió el editor: %v", err), err)
	}
	created := lastLine(out)
	paneID, isPane := terminalPaneID(created)
	tabID, tabErr := strconv.Atoi(created)
	if (in == config.OpenTab && tabErr != nil) || (in != config.OpenTab && !isPane) {
		return res, NewError(CategoryGeneral, "view.failed",
			fmt.Sprintf("zellij no informó el panel nuevo (respondió %q)", created))
	}
	res.Pane = created

	// El panel o la pestaña siguen vivos tras la espera.
	deps.sleep(viewSettle)
	panes, err := listSessionPanes(ctx, s)
	if err != nil {
		return res, err
	}
	alive := false
	for _, p := range panes {
		if p.IsPlugin || p.Exited {
			continue
		}
		if (in == config.OpenTab && p.TabID == tabID) || (in != config.OpenTab && p.ID == paneID) {
			alive = true
		}
	}
	if !alive {
		return res, NewError(CategoryGeneral, "view.failed",
			"el editor se cerró apenas se abrió: revisa VISUAL o EDITOR en la configuración de mise del workspace")
	}
	return res, nil
}

// lastLine es la última línea no vacía de out.
func lastLine(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// notifyResult muestra el resultado de un comando de rutas como
// notificación (--notify): el texto del resultado o el error, con el marcado
// escapado.
