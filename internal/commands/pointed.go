package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// Rutas señaladas (ADR-0031): se resuelven en el contenedor, siempre por el
// puerto del target, para `view` y para `receive --from-pane` o
// `--from-clipboard`.

// sessionFocus es lo que se observa del foco de la sesión de zellij.
type sessionFocus struct {
	// Clients es cuántos clientes hay conectados (0 si la sesión no existe).
	Clients int
	// Pane es el panel `terminal_<n>` con foco del único cliente, o "".
	Pane string
	// Cwd es la carpeta de ese panel (`pane_cwd`), o "" si no se conoce.
	Cwd string
}

// zellijPane es una entrada de `zellij action list-panes -a -j`.
type zellijPane struct {
	ID       int    `json:"id"`
	IsPlugin bool   `json:"is_plugin"`
	Exited   bool   `json:"exited"`
	TabID    int    `json:"tab_id"`
	PaneCwd  string `json:"pane_cwd"`
}

// parseZellijPanes lee la salida de `list-panes -a -j`.
func parseZellijPanes(out string) ([]zellijPane, error) {
	var panes []zellijPane
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &panes); err != nil {
		return nil, fmt.Errorf("salida de zellij list-panes inválida: %w", err)
	}
	return panes, nil
}

// terminalPaneID devuelve n de un `terminal_<n>`.
func terminalPaneID(pane string) (int, bool) {
	rest, ok := strings.CutPrefix(pane, "terminal_")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	return n, err == nil && n >= 0
}

// sessionAction corre `zellij --session <ws> action …` en el contenedor.
func sessionAction(ctx context.Context, s *transferSession, action ...string) (string, error) {
	user, env, args := workspace.SessionAction(s.wsID, s.ownZellijConfig, action...)
	return s.port.DockerExec(ctx, s.container.ID, user, "", env, args...)
}

// listSessionPanes corre `list-panes -a -j`. Un corte de la conexión es un
// error; cualquier otro fallo, una lista vacía.
func listSessionPanes(ctx context.Context, s *transferSession) ([]zellijPane, error) {
	out, err := sessionAction(ctx, s, "list-panes", "-a", "-j")
	if t := findTransport(err); t != nil {
		return nil, t
	}
	if err != nil {
		return nil, nil
	}
	panes, err := parseZellijPanes(out)
	if err != nil {
		return nil, nil
	}
	return panes, nil
}

// observeFocus lee los clientes de la sesión y, con uno solo en un panel de
// terminal, la carpeta de ese panel: la entrada de list-panes con su id que
// no es un plugin. Un corte de la conexión es un error; una sesión que no
// existe, ningún cliente.
func observeFocus(ctx context.Context, s *transferSession) (sessionFocus, error) {
	out, err := sessionAction(ctx, s, "list-clients")
	if t := findTransport(err); t != nil {
		return sessionFocus{}, t
	}
	if err != nil {
		return sessionFocus{}, nil
	}
	panes := workspace.SessionFocusedPanes(out)
	focus := sessionFocus{Clients: len(panes)}
	if len(panes) != 1 {
		return focus, nil
	}
	n, ok := terminalPaneID(panes[0])
	if !ok {
		return focus, nil
	}
	focus.Pane = panes[0]
	all, err := listSessionPanes(ctx, s)
	if err != nil {
		return sessionFocus{}, err
	}
	for _, p := range all {
		if p.ID == n && !p.IsPlugin && strings.HasPrefix(p.PaneCwd, "/") {
			focus.Cwd = p.PaneCwd
		}
	}
	return focus, nil
}

// workspaceRepos son los nombres de los repositorios del workspace en el
// catálogo, montados en /workspace/repositories/<nombre>.
func workspaceRepos(cat catalog.Catalog, wsID catalog.ID) []string {
	ws, ok := cat.Workspaces()[wsID]
	if !ok {
		return nil
	}
	var names []string
	for _, r := range cat.Projects()[ws.Project()].Repositories() {
		names = append(names, r.Name())
	}
	return names
}

// pointedFile es una ruta señalada ya resuelta en el contenedor.
type pointedFile struct {
	// Path es la ruta absoluta del archivo en el contenedor.
	Path string
	// Line es la línea del sufijo, o 0.
	Line int
	// Binary dice si tiene un byte nulo al principio.
	Binary bool
}

// pointedCheckScript recibe rutas como argumentos y, por cada una, imprime
// una línea: `-` si no es un archivo regular legible para el usuario del
// contenedor (siguiendo enlaces: solo alcanza lo que el contenedor ya ve);
// si lo es, `b` si sus primeros bytes tienen un byte nulo y `f` si no. Las
// rutas nunca van dentro del script.
const pointedCheckScript = `for f in "$@"; do ` +
	`if [ -f "$f" ] && [ -r "$f" ]; then ` +
	`a=$(head -c 8000 -- "$f" | wc -c); b=$(head -c 8000 -- "$f" | tr -d '\000' | wc -c); ` +
	`if [ "$a" -eq "$b" ]; then echo f; else echo b; fi; ` +
	`else echo -; fi; done`

// pointedStatus es lo que el script dice de una ruta.
type pointedStatus struct {
	regular, binary bool
}

// checkPointed comprueba en una sola llamada de docker exec, como el usuario
// del contenedor, cada ruta de paths.
func checkPointed(ctx context.Context, s *transferSession, paths []string) (map[string]pointedStatus, error) {
	out := map[string]pointedStatus{}
	if len(paths) == 0 {
		return out, nil
	}
	args := append([]string{"sh", "-c", pointedCheckScript, "sh"}, paths...)
	res, err := s.port.DockerExec(ctx, s.container.ID, workspace.ContainerRemoteUser, interaction.ContainerWorkDir, nil, args...)
	if err != nil {
		if t := findTransport(err); t != nil {
			return nil, t
		}
		return nil, WrapError(CategoryGeneral, "path.check_failed",
			fmt.Sprintf("no se pudieron comprobar las rutas en el contenedor: %v", err), err)
	}
	lines := strings.Fields(res)
	if len(lines) != len(paths) {
		return nil, NewError(CategoryGeneral, "path.check_failed",
			fmt.Sprintf("respuesta inesperada al comprobar las rutas en el contenedor: %d líneas para %d rutas", len(lines), len(paths)))
	}
	for i, p := range paths {
		switch lines[i] {
		case "f":
			out[p] = pointedStatus{regular: true}
		case "b":
			out[p] = pointedStatus{regular: true, binary: true}
		}
	}
	return out, nil
}

// pickCandidate elige entre los candidatos de una lectura: el primero gana
// si es regular; si no, el único regular de los repositorios. Devuelve los
// regulares de los repositorios si hay más de uno.
func pickCandidate(c interaction.Candidates, status map[string]pointedStatus) (string, []string) {
	if c.First != "" && status[c.First].regular {
		return c.First, nil
	}
	var found []string
	for _, r := range c.Repos {
		if status[r].regular && !slices.Contains(found, r) {
			found = append(found, r)
		}
	}
	if len(found) == 1 {
		return found[0], nil
	}
	return "", found
}

// resolvePointed resuelve raw en el contenedor (ADR-0031): primero el nombre
// completo y, si no se encuentra, el nombre sin el sufijo de línea. paneCwd
// es la carpeta del panel con foco, o "" para saltarla. Con copied (raw viene
// del portapapeles), los errores no repiten lo copiado.
func resolvePointed(ctx context.Context, s *transferSession, repos []string, raw, paneCwd string, copied bool) (pointedFile, error) {
	p, err := interaction.ParsePointed(raw)
	if err != nil {
		return pointedFile{}, NewError(CategoryGeneral, "path.invalid", "la ruta está vacía o tiene un byte nulo")
	}
	readings := []struct {
		path string
		line int
	}{{p.Full, 0}}
	if p.HasSuffix() {
		readings = append(readings, struct {
			path string
			line int
		}{p.Path, p.Line})
	}
	cands := make([]interaction.Candidates, len(readings))
	var all []string
	for i, r := range readings {
		cands[i] = interaction.PointedCandidates(r.path, paneCwd, repos)
		for _, c := range cands[i].All() {
			if !slices.Contains(all, c) {
				all = append(all, c)
			}
		}
	}
	status, err := checkPointed(ctx, s, all)
	if err != nil {
		return pointedFile{}, err
	}
	for i, r := range readings {
		chosen, ambiguous := pickCandidate(cands[i], status)
		if chosen != "" {
			return pointedFile{Path: chosen, Line: r.line, Binary: status[chosen].binary}, nil
		}
		if len(ambiguous) > 1 && copied {
			return pointedFile{}, NewError(CategoryGeneral, "path.ambiguous",
				fmt.Sprintf("la ruta copiada está en %d repositorios: cópiala con su repositorio", len(ambiguous)))
		}
		if len(ambiguous) > 1 {
			shown := make([]string, len(ambiguous))
			for j, a := range ambiguous {
				shown[j] = interaction.DisplayPath(a)
			}
			return pointedFile{}, NewError(CategoryGeneral, "path.ambiguous",
				fmt.Sprintf("la ruta %s está en más de un repositorio (%s): señálala con su repositorio", interaction.DisplayPath(r.path), strings.Join(shown, ", ")))
		}
	}
	shown := interaction.DisplayPath(raw)
	if copied {
		shown = "copiada"
	}
	return pointedFile{}, NewError(CategoryGeneral, "path.not_found",
		fmt.Sprintf("la ruta %s no está en la carpeta del panel ni en los repositorios del workspace", shown))
}

// clipboardTextTypes son los tipos de texto del portapapeles, en orden de
// preferencia (Wayland y X11).
var clipboardTextTypes = []string{"text/plain;charset=utf-8", "text/plain", "UTF8_STRING", "STRING", "TEXT"}

// clipboardPointed lee la ruta señalada del portapapeles del host y valida
// su forma antes de leer el catálogo o conectarse (ADR-0031). El error
// nunca repite el texto.
func clipboardPointed(ctx context.Context, open func() (sendClipboard, error)) (string, error) {
	cb, err := open()
	if err != nil {
		return "", WrapError(CategoryGeneral, "clipboard.unavailable", err.Error(), err)
	}
	types, err := cb.Types(ctx)
	if err != nil {
		return "", WrapError(CategoryGeneral, "clipboard.unavailable", err.Error(), err)
	}
	mime := ""
	for _, want := range clipboardTextTypes {
		if slices.Contains(types, want) {
			mime = want
			break
		}
	}
	if mime == "" {
		return "", NewError(CategoryGeneral, "clipboard.empty", "el portapapeles no tiene texto: copia una ruta antes de usar el atajo")
	}
	data, err := cb.Read(ctx, mime)
	if err != nil {
		return "", WrapError(CategoryGeneral, "clipboard.unavailable", err.Error(), err)
	}
	if len(data) == 0 {
		return "", NewError(CategoryGeneral, "clipboard.empty", "el portapapeles está vacío: copia una ruta antes de usar el atajo")
	}
	if len(data) > interaction.MaxPointedBytes+2 {
		return "", NewError(CategoryGeneral, "path.invalid", interaction.ErrInvalidPointed.Error())
	}
	text, err := interaction.ClipboardPath(string(data))
	if err != nil {
		return "", NewError(CategoryGeneral, "path.invalid", interaction.ErrInvalidPointed.Error())
	}
	return text, nil
}
