package commands

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/sys/svg"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// DefaultInboxAge es el plazo por defecto de `yoby inbox clean`.
const DefaultInboxAge = 7 * 24 * time.Hour

// InboxOptions agrupa los parámetros de `yoby inbox list [<ws>]` y
// `yoby inbox clean [<ws>] [--older-than <n>d|h|m] [--all] [--yes]`.
type InboxOptions struct {
	Workspace string
	// OlderThan es el plazo de --older-than, sin leer; vacío es el de por
	// defecto.
	OlderThan string
	All       bool
	Yes       bool
	// JSON dice si la salida es --json: sin --yes, solo se informa.
	JSON bool
	// Files, si no es nil, es la selección que se borra, tal como la dio
	// InboxList: en vez de elegir por plazo, clean borra solo esos archivos y
	// solo si siguen siendo los mismos (nombre, tamaño, fecha e identidad). Una
	// lista vacía no borra nada. Lo usa el manager; el CLI no lo expone.
	Files []InboxFile
}

// Estados de un archivo de `yoby inbox clean`.
const (
	// InboxPending: se borraría, pero no se confirmó.
	InboxPending = "pending"
	InboxRemoved = removeRemoved
	// InboxSkipped: ya no era el elegido o ya no estaba.
	InboxSkipped = removeSkipped
	InboxFailed  = removeFailed
)

// InboxFile es un archivo de inbox/: su ruta en el contenedor y su nombre
// reales, su tamaño y su fecha de modificación. En `clean`, además, qué
// pasó con él.
type InboxFile struct {
	Path    string    `json:"path"`
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
	// Removed dice si `clean` lo borró.
	Removed bool   `json:"removed"`
	Status  string `json:"status,omitempty"`
	Reason  string `json:"reason,omitempty"`
	// dev e ino son la identidad del archivo cuando se listó; no salen en
	// --json.
	dev, ino uint64
}

// ID identifica el archivo que se listó: otro con el mismo nombre, tamaño y
// fecha da otro.
func (f InboxFile) ID() string {
	return fmt.Sprintf("%d-%d-%d-%d-%s", f.dev, f.ino, f.Size, f.ModTime.UnixNano(), f.Name)
}

// InboxDisplayName muestra el nombre de un archivo de inbox/ en una línea, con
// los caracteres de control escapados.
func InboxDisplayName(name string) string { return interaction.DisplayPath(name) }

// InboxContainerPath es la ruta en el contenedor de un archivo de inbox/.
func InboxContainerPath(name string) string { return interaction.InboxPath(name) }

// DisplayText es un texto ajeno (de un repositorio, por ejemplo) listo para
// mostrar: entre comillas y escapado si tiene caracteres de control.
func DisplayText(s string) string { return interaction.DisplayPath(s) }

// DisplayLines es la salida de un programa lista para mostrar: conserva sus
// líneas y escapa los demás caracteres de control.
func DisplayLines(s string) string { return interaction.DisplayLines(s) }

// inboxNotSame es el motivo de un archivo omitido de una selección.
const inboxNotSame = "ya no es el mismo archivo"

// InboxListResult es el resultado de `yoby inbox list`.
type InboxListResult struct {
	Workspace string      `json:"workspace"`
	Files     []InboxFile `json:"files"`
}

func (r InboxListResult) Text() string {
	if len(r.Files) == 0 {
		return fmt.Sprintf("inbox/ de %s está vacía.", r.Workspace)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "inbox/ de %s:\n", r.Workspace)
	for _, f := range r.Files {
		fmt.Fprintf(&b, "  %s  %s  %s\n", interaction.DisplayPath(f.Path), humanSize(f.Size), f.ModTime.Local().Format("2006-01-02 15:04"))
	}
	return b.String()
}

// InboxCleanResult es el resultado de `yoby inbox clean`.
type InboxCleanResult struct {
	Workspace string      `json:"workspace"`
	Files     []InboxFile `json:"files"`
	// Total es la suma de los tamaños de los archivos elegidos.
	Total int64 `json:"total"`
	// Confirmed dice si se intentó borrar (con --yes o confirmado en la
	// terminal); si no, la salida solo informa qué se borraría.
	Confirmed bool `json:"confirmed"`
}

func (r InboxCleanResult) Text() string {
	if len(r.Files) == 0 {
		return fmt.Sprintf("Nada que borrar en inbox/ de %s.", r.Workspace)
	}
	var b strings.Builder
	if r.Confirmed {
		fmt.Fprintf(&b, "inbox/ de %s:\n", r.Workspace)
	} else {
		fmt.Fprintf(&b, "Se borrarían de inbox/ de %s (%s):\n", r.Workspace, humanSize(r.Total))
	}
	for _, f := range r.Files {
		line := fmt.Sprintf("  %s (%s)", interaction.DisplayPath(f.Path), humanSize(f.Size))
		switch f.Status {
		case InboxRemoved:
			line += " borrado"
		case InboxSkipped:
			line += " omitido: " + inboxNotSame
		}
		b.WriteString(line + "\n")
	}
	if !r.Confirmed {
		b.WriteString("No se borró nada: repite con --yes para borrarlos.")
	}
	return b.String()
}

// inboxDeps son los bordes de `inbox`, para probarlo sin terminal.
type inboxDeps struct {
	open openDeps
	// connect se conecta con el target del workspace (connectAnyTarget).
	connect         func(ctx context.Context, resolved target.Resolved, t localTarget) (targetPort, target.Resolved, error)
	getenv          func(string) string
	now             func() time.Time
	interactive     func() bool
	terminalConfirm func(prompt string) (bool, error)
	// drawSVG dibuja un SVG ajeno como PNG (svg.UntrustedToPNG).
	drawSVG func(ctx context.Context, data []byte, size int) ([]byte, error)
}

func defaultInboxDeps() inboxDeps {
	return inboxDeps{
		open:        defaultOpenDeps(),
		connect:     connectAnyTarget,
		getenv:      os.Getenv,
		now:         time.Now,
		interactive: clipboard.InteractiveTerminal,
		terminalConfirm: func(prompt string) (bool, error) {
			return clipboard.TerminalConfirm(os.Stdin, os.Stderr, prompt)
		},
		drawSVG: svg.UntrustedToPNG,
	}
}

// InboxList lista los archivos de inbox/ del workspace, del más nuevo al más
// viejo (ADR-0029). No necesita el contenedor ni toma la exclusión.
func InboxList(ctx context.Context, opts InboxOptions) (InboxListResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return InboxListResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return inboxListAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultInboxDeps())
}

// InboxClean borra de inbox/ del workspace los archivos viejos, o todos,
// después de confirmar (ADR-0029). Toma la exclusión del workspace.
func InboxClean(ctx context.Context, opts InboxOptions) (InboxCleanResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return InboxCleanResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return inboxCleanAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultInboxDeps())
}

// inboxWorkspace es el workspace de `inbox`: el del argumento o, si no se
// indica, el de YOBY_WORKSPACE.
func inboxWorkspace(name string, getenv func(string) string) (string, error) {
	if name != "" {
		return name, nil
	}
	if ws := getenv("YOBY_WORKSPACE"); ws != "" {
		return ws, nil
	}
	return "", NewError(CategoryGeneral, "workspace.not_specified",
		"indica el workspace como argumento, o ejecuta el comando desde la ventana del workspace (YOBY_WORKSPACE)")
}

// inboxTarget es el target conectado de un comando de `inbox`.
type inboxTarget struct {
	port targetPort
	ws   catalog.ID
	root string
}

// connectInbox resuelve el workspace y se conecta con su target, sin
// Docker ni el contenedor.
func connectInbox(ctx context.Context, catalogDir, localFile, name string, deps inboxDeps) (inboxTarget, func(), error) {
	name, err := inboxWorkspace(name, deps.getenv)
	if err != nil {
		return inboxTarget{}, nil, err
	}
	_, wsID, resolved, err := resolveTransferTarget(catalogDir, localFile, name)
	if err != nil {
		return inboxTarget{}, nil, err
	}
	port, resolved, err := deps.connect(ctx, resolved, deps.open.localTarget())
	if err != nil {
		return inboxTarget{}, nil, err
	}
	return inboxTarget{port: port, ws: wsID, root: resolved.RootDir}, func() { _ = port.Close() }, nil
}

// listInbox lista inbox/ por el puerto, del más nuevo al más viejo.
func listInbox(t inboxTarget) ([]inboxEntry, error) {
	entries, err := t.port.ListInbox(t.root, t.ws)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(entries, func(a, b inboxEntry) int {
		if c := b.ModTime.Compare(a.ModTime); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	return entries, nil
}

func inboxFileOf(e inboxEntry) InboxFile {
	return InboxFile{Path: interaction.InboxPath(e.Name), Name: e.Name, Size: e.Size, ModTime: e.ModTime, dev: e.Dev, ino: e.Ino}
}

// entry es la entrada de inbox/ que se vio al listar f.
func (f InboxFile) entry() inboxEntry {
	return inboxEntry{Name: f.Name, Size: f.Size, ModTime: f.ModTime, Dev: f.dev, Ino: f.ino}
}

// sameEntry dice si e es el archivo que se vio al listar f.
func (f InboxFile) sameEntry(e inboxEntry) bool {
	return f.Name == e.Name && f.Size == e.Size && f.ModTime.Equal(e.ModTime) && f.dev == e.Dev && f.ino == e.Ino
}

// selectSeen cruza una selección con lo que hay ahora en inbox/: los que siguen
// siendo los mismos se borran con la identidad de la lista que se vio, y los
// demás quedan omitidos.
func selectSeen(entries []inboxEntry, seen []InboxFile) (chosen []inboxEntry, files []InboxFile) {
	files = []InboxFile{}
	for _, f := range seen {
		i := slices.IndexFunc(entries, func(e inboxEntry) bool { return e.Name == f.Name })
		f.Status, f.Reason, f.Removed = InboxPending, "", false
		if i < 0 || !f.sameEntry(entries[i]) {
			f.Status, f.Reason = InboxSkipped, inboxNotSame
		} else {
			chosen = append(chosen, f.entry())
		}
		files = append(files, f)
	}
	return chosen, files
}

func inboxListAt(ctx context.Context, catalogDir, localFile string, opts InboxOptions, deps inboxDeps) (_ InboxListResult, err error) {
	defer func() { err = preferTransport(err) }()
	t, closeTarget, err := connectInbox(ctx, catalogDir, localFile, opts.Workspace, deps)
	if err != nil {
		return InboxListResult{}, err
	}
	defer closeTarget()
	entries, err := listInbox(t)
	if err != nil {
		return InboxListResult{}, err
	}
	res := InboxListResult{Workspace: t.ws.String(), Files: []InboxFile{}}
	for _, e := range entries {
		res.Files = append(res.Files, inboxFileOf(e))
	}
	return res, nil
}

func inboxCleanAt(ctx context.Context, catalogDir, localFile string, opts InboxOptions, deps inboxDeps) (_ InboxCleanResult, err error) {
	defer func() { err = preferTransport(err) }()
	// El plazo se lee antes de conectarse: un error de uso no toca nada.
	age := DefaultInboxAge
	if opts.All && opts.OlderThan != "" {
		return InboxCleanResult{}, NewError(CategoryUsage, "cli.usage", "--older-than y --all no se pueden usar juntos")
	}
	if opts.OlderThan != "" {
		if age, err = interaction.ParseAge(opts.OlderThan); err != nil {
			return InboxCleanResult{}, WrapError(CategoryUsage, "cli.usage", fmt.Sprintf("--older-than: %v", err), err)
		}
	}

	t, closeTarget, err := connectInbox(ctx, catalogDir, localFile, opts.Workspace, deps)
	if err != nil {
		return InboxCleanResult{}, err
	}
	defer closeTarget()
	wsID := t.ws
	// La exclusión, desde antes de listar hasta terminar de borrar.
	release, err := t.port.LockWorkspace(workspace.ComposeProjectName(t.port.Info().UID, wsID))
	if err != nil {
		return InboxCleanResult{}, err
	}
	defer release()

	entries, err := listInbox(t)
	if err != nil {
		return InboxCleanResult{}, err
	}
	res := InboxCleanResult{Workspace: wsID.String(), Files: []InboxFile{}}
	var chosen []inboxEntry
	if opts.Files != nil {
		chosen, res.Files = selectSeen(entries, opts.Files)
	} else {
		chosen = interaction.SelectOld(entries, func(e inboxEntry) time.Time { return e.ModTime }, deps.now().Add(-age), opts.All)
		for _, e := range chosen {
			f := inboxFileOf(e)
			f.Status = InboxPending
			res.Files = append(res.Files, f)
		}
	}
	for _, e := range chosen {
		res.Total += e.Size
	}
	if len(res.Files) == 0 {
		return res, nil
	}

	if !opts.Yes {
		if opts.JSON || !deps.interactive() {
			return res, nil
		}
		ok, err := confirmWithContext(ctx, deps.terminalConfirm, cleanPrompt(res))
		if err != nil {
			return InboxCleanResult{}, WrapError(CategoryGeneral, "inbox.cancelled", fmt.Sprintf("no se pudo confirmar la limpieza: %v", err), err)
		}
		if !ok {
			return InboxCleanResult{}, NewError(CategoryGeneral, "inbox.cancelled", "limpieza cancelada: no se borró ningún archivo")
		}
	}
	// Un corte (Ctrl+C) antes de borrar no borra nada.
	if err := ctx.Err(); err != nil {
		return InboxCleanResult{}, WrapError(CategoryGeneral, "inbox.cancelled", "limpieza cancelada: no se borró ningún archivo", err)
	}

	res.Confirmed = true
	var outcomes []removeOutcome
	if len(chosen) > 0 {
		if outcomes, err = t.port.RemoveInbox(t.root, wsID, chosen); err != nil {
			return InboxCleanResult{}, err
		}
	}
	// Por nombre: con una selección, no todos los elegidos llegan a borrarse.
	for i := range res.Files {
		f := &res.Files[i]
		if f.Status != InboxPending {
			continue
		}
		f.Status = InboxSkipped
		if j := slices.IndexFunc(outcomes, func(o removeOutcome) bool { return o.Name == f.Name }); j >= 0 {
			f.Status, f.Reason = outcomes[j].Status, outcomes[j].Reason
		}
		f.Removed = f.Status == removeRemoved
		if opts.Files != nil && f.Status == InboxSkipped && f.Reason == "" {
			f.Reason = inboxNotSame
		}
	}
	if err := cleanFailure(res); err != nil {
		return res, err
	}
	return res, nil
}

// confirmWithContext pregunta con confirm sin quedar atado a la lectura: si
// el contexto se cancela (Ctrl+C) mientras se espera la respuesta, devuelve
// su error enseguida y la exclusión se suelta al volver. La lectura que
// queda pendiente termina con el proceso.
func confirmWithContext(ctx context.Context, confirm func(string) (bool, error), prompt string) (bool, error) {
	return askWithContext(ctx, confirm, prompt)
}

// askWithContext es confirmWithContext para cualquier respuesta.
func askWithContext[T any](ctx context.Context, ask func(string) (T, error), prompt string) (T, error) {
	type answer struct {
		value T
		err   error
	}
	ch := make(chan answer, 1)
	go func() {
		value, err := ask(prompt)
		ch <- answer{value, err}
	}()
	select {
	case <-ctx.Done():
		var none T
		return none, ctx.Err()
	case a := <-ch:
		return a.value, a.err
	}
}

// cleanPrompt es la pregunta de la confirmación: los archivos, con los
// nombres escapados, y su tamaño total.
func cleanPrompt(res InboxCleanResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "yoby inbox clean va a borrar de inbox/ de %s:\n", res.Workspace)
	for _, f := range res.Files {
		fmt.Fprintf(&b, "  %s (%s)\n", interaction.DisplayPath(f.Path), humanSize(f.Size))
	}
	fmt.Fprintf(&b, "Total: %s. ¿Borrarlos? [s/N] ", humanSize(res.Total))
	return b.String()
}

// InboxCleanDetails son los tres grupos de un borrado parcial, con los
// nombres reales.
type InboxCleanDetails struct {
	Removed []string            `json:"removed"`
	Skipped []string            `json:"skipped"`
	Failed  []InboxCleanFailure `json:"failed"`
}

// InboxCleanFailure es un archivo que no se pudo borrar y por qué.
type InboxCleanFailure struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// cleanFailure devuelve inbox.clean_failed si algún archivo no se pudo
// borrar, con los tres grupos en los detalles y los nombres escapados en el
// mensaje.
func cleanFailure(res InboxCleanResult) error {
	details := InboxCleanDetails{Removed: []string{}, Skipped: []string{}, Failed: []InboxCleanFailure{}}
	var removed, skipped, failed []string
	for _, f := range res.Files {
		shown := interaction.DisplayPath(f.Name)
		switch f.Status {
		case InboxRemoved:
			details.Removed = append(details.Removed, f.Name)
			removed = append(removed, shown)
		case InboxSkipped:
			details.Skipped = append(details.Skipped, f.Name)
			skipped = append(skipped, shown)
		case InboxFailed:
			details.Failed = append(details.Failed, InboxCleanFailure{Name: f.Name, Reason: f.Reason})
			failed = append(failed, shown+": "+interaction.DisplayPath(f.Reason))
		}
	}
	if len(failed) == 0 {
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "no se pudieron borrar %d archivos de inbox/ de %s:\n  %s", len(failed), res.Workspace, strings.Join(failed, "\n  "))
	if len(removed) > 0 {
		fmt.Fprintf(&b, "\nBorrados: %s", strings.Join(removed, ", "))
	}
	if len(skipped) > 0 {
		fmt.Fprintf(&b, "\nOmitidos (ya no eran el mismo archivo): %s", strings.Join(skipped, ", "))
	}
	b.WriteString("\nRepite el comando para reintentar los que quedan.")
	return NewError(CategoryGeneral, "inbox.clean_failed", b.String()).WithDetails(details)
}
