package commands

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/sys/svg"
	"github.com/yohanyflores/yoby/internal/target"
)

// inboxCmdFixture es api-fix (o api-remoto) con inbox/ y los bordes de
// `inbox` falsos.
type inboxCmdFixture struct {
	sf          *sendFixture
	deps        inboxDeps
	inbox       string
	ws          string
	interactive bool
	answer      bool
	prompts     []string
	// beforeConfirm corre al preguntar, entre elegir y borrar.
	beforeConfirm func()
	// ctx es el contexto de los comandos (por defecto, Background).
	ctx context.Context
}

func newInboxCmdFixture(t *testing.T, remote bool) *inboxCmdFixture {
	t.Helper()
	sf := newSendFixture(t)
	f := &inboxCmdFixture{sf: sf, inbox: sf.inbox, ws: "api-fix", ctx: context.Background()}
	if remote {
		f.inbox, f.ws = remoteSendFixture(t, sf), "api-remoto"
	}
	// Ni Docker ni el contenedor: list y clean no los necesitan.
	sf.deps.open.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
		return nil, errors.New("inbox no debe consultar los contenedores")
	}
	f.deps = inboxDeps{
		drawSVG:     func(context.Context, []byte, int) ([]byte, error) { return nil, svg.ErrUnavailable },
		open:        sf.deps.open,
		connect:     connectAnyTarget,
		getenv:      func(k string) string { return sf.env[k] },
		now:         time.Now,
		interactive: func() bool { return f.interactive },
		terminalConfirm: func(prompt string) (bool, error) {
			f.prompts = append(f.prompts, prompt)
			if f.beforeConfirm != nil {
				f.beforeConfirm()
			}
			return f.answer, nil
		},
	}
	return f
}

func (f *inboxCmdFixture) list(opts InboxOptions) (InboxListResult, error) {
	return inboxListAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, opts, f.deps)
}

func (f *inboxCmdFixture) clean(opts InboxOptions) (InboxCleanResult, error) {
	return inboxCleanAt(f.ctx, f.sf.fx.catalogDir, f.sf.fx.localFile, opts, f.deps)
}

// put deja en inbox/ un archivo con fecha de modificación de hace age.
func (f *inboxCmdFixture) put(t *testing.T, name, content string, age time.Duration) {
	t.Helper()
	p := filepath.Join(f.inbox, name)
	writeFixture(t, p, content, 0o644)
	when := time.Now().Add(-age)
	if err := os.Chtimes(p, when, when); err != nil {
		t.Fatal(err)
	}
}

func (f *inboxCmdFixture) names(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(f.inbox)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func fileNames(files []InboxFile) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Name)
	}
	return out
}

const day = 24 * time.Hour

func bothInboxFixtures(t *testing.T, fn func(t *testing.T, f *inboxCmdFixture)) {
	for _, remote := range []bool{false, true} {
		name := "local"
		if remote {
			name = "remoto"
		}
		t.Run(name, func(t *testing.T) { fn(t, newInboxCmdFixture(t, remote)) })
	}
}

func TestInboxWorkspace(t *testing.T) {
	t.Run("Sin workspace", func(t *testing.T) {
		f := newInboxCmdFixture(t, false)
		_, err := f.list(InboxOptions{})
		requireCode(t, err, "workspace.not_specified", CategoryGeneral)
		_, err = f.clean(InboxOptions{Yes: true})
		requireCode(t, err, "workspace.not_specified", CategoryGeneral)
	})
	t.Run("Workspace por la ventana", func(t *testing.T) {
		f := newInboxCmdFixture(t, false)
		f.put(t, "foto.png", "PNG", 0)
		f.sf.env["YOBY_WORKSPACE"] = "api-fix"
		res, err := f.list(InboxOptions{})
		if err != nil || res.Workspace != "api-fix" || !slices.Equal(fileNames(res.Files), []string{"foto.png"}) {
			t.Fatalf("res = %+v, err = %v", res, err)
		}
	})
	// El contenedor detenido o ausente: el fixture falla toda consulta a
	// los contenedores.
	bothInboxFixtures(t, func(t *testing.T, f *inboxCmdFixture) {
		t.Run("Contenedor detenido", func(t *testing.T) {
			f.put(t, "vieja.png", "x", 10*day)
			if _, err := f.list(InboxOptions{Workspace: f.ws}); err != nil {
				t.Fatal(err)
			}
			if _, err := f.clean(InboxOptions{Workspace: f.ws, Yes: true}); err != nil {
				t.Fatal(err)
			}
		})
		t.Run("Sin carpeta inbox", func(t *testing.T) {
			if err := os.RemoveAll(f.inbox); err != nil {
				t.Fatal(err)
			}
			res, err := f.list(InboxOptions{Workspace: f.ws})
			if err != nil || res.Files == nil || len(res.Files) != 0 {
				t.Fatalf("res = %+v, err = %v", res, err)
			}
			cres, err := f.clean(InboxOptions{Workspace: f.ws, All: true, Yes: true})
			if err != nil || len(cres.Files) != 0 {
				t.Fatalf("clean = %+v, err = %v", cres, err)
			}
		})
	})
}

func TestInboxList(t *testing.T) {
	bothInboxFixtures(t, func(t *testing.T, f *inboxCmdFixture) {
		f.put(t, "notas.txt", "hola", 2*day)
		f.put(t, "foto.png", "PNG", time.Hour)
		f.put(t, "a\nb.png", "nl", 3*day)
		if err := os.Mkdir(filepath.Join(f.inbox, "tmp"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/etc/passwd", filepath.Join(f.inbox, "enlace")); err != nil {
			t.Fatal(err)
		}
		res, err := f.list(InboxOptions{Workspace: f.ws})
		if err != nil {
			t.Fatal(err)
		}
		// Del más nuevo al más viejo, sin la carpeta ni el enlace.
		if !slices.Equal(fileNames(res.Files), []string{"foto.png", "notas.txt", "a\nb.png"}) {
			t.Fatalf("files = %q", fileNames(res.Files))
		}
		if res.Files[0].Path != "/workspace/inbox/foto.png" || res.Files[0].Size != 3 || res.Files[0].ModTime.IsZero() {
			t.Fatalf("foto.png = %+v", res.Files[0])
		}
		// --json: el nombre real.
		raw, _ := json.Marshal(res)
		if !strings.Contains(string(raw), `"name":"a\nb.png"`) || !strings.Contains(string(raw), `"path":"/workspace/inbox/a\nb.png"`) {
			t.Fatalf("json = %s", raw)
		}
		// Texto: el salto escapado, en una sola línea.
		text := res.Text()
		if !strings.Contains(text, `"/workspace/inbox/a\nb.png"`) || strings.Count(text, "\n") != 4 {
			t.Fatalf("texto:\n%s", text)
		}
	})
}

// list no toma la exclusión: funciona con otro comando en curso; clean
// falla con workspace.busy sin borrar nada.
func TestInboxOtroComandoEnCurso(t *testing.T) {
	f := newInboxCmdFixture(t, false)
	f.put(t, "vieja.png", "x", 10*day)
	release, err := f.sf.deps.open.localTarget().LockWorkspace(testProject)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := f.list(InboxOptions{Workspace: f.ws}); err != nil {
		t.Fatalf("list con otro comando en curso: %v", err)
	}
	_, err = f.clean(InboxOptions{Workspace: f.ws, All: true, Yes: true})
	requireCode(t, err, "workspace.busy", CategoryGeneral)
	if !slices.Equal(f.names(t), []string{"vieja.png"}) {
		t.Fatalf("se borró: %v", f.names(t))
	}
}

func TestInboxClean(t *testing.T) {
	t.Run("Plazo inválido", func(t *testing.T) {
		f := newInboxCmdFixture(t, false)
		f.put(t, "vieja.png", "x", 10*day)
		for _, opts := range []InboxOptions{
			{Workspace: f.ws, OlderThan: "7x", Yes: true},
			{Workspace: f.ws, OlderThan: "0d", Yes: true},
			{Workspace: f.ws, OlderThan: "-1h", Yes: true},
			{Workspace: f.ws, OlderThan: "1d", All: true, Yes: true},
		} {
			_, err := f.clean(opts)
			requireCode(t, err, "cli.usage", CategoryUsage)
		}
		if !slices.Equal(f.names(t), []string{"vieja.png"}) {
			t.Fatalf("se borró: %v", f.names(t))
		}
	})

	bothInboxFixtures(t, func(t *testing.T, f *inboxCmdFixture) {
		t.Run("Plazo por defecto", func(t *testing.T) {
			f.put(t, "vieja.png", "viejo", 10*day)
			f.put(t, "nueva.png", "nuevo", 0)
			res, err := f.clean(InboxOptions{Workspace: f.ws, Yes: true})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(fileNames(res.Files), []string{"vieja.png"}) || !res.Files[0].Removed || res.Files[0].Status != InboxRemoved || !res.Confirmed {
				t.Fatalf("res = %+v", res)
			}
			if !slices.Equal(f.names(t), []string{"nueva.png"}) {
				t.Fatalf("inbox = %v", f.names(t))
			}
		})
		t.Run("--older-than", func(t *testing.T) {
			f.put(t, "hora.png", "x", 3*time.Hour)
			f.put(t, "minuto.png", "x", time.Minute)
			if _, err := f.clean(InboxOptions{Workspace: f.ws, OlderThan: "2h", Yes: true}); err != nil {
				t.Fatal(err)
			}
			if slices.Contains(f.names(t), "hora.png") || !slices.Contains(f.names(t), "minuto.png") {
				t.Fatalf("inbox = %v", f.names(t))
			}
		})
		t.Run("Todo, con un enlace plantado y una carpeta", func(t *testing.T) {
			outside := filepath.Join(t.TempDir(), "secreto")
			writeFixture(t, outside, "del target", 0o644)
			if err := os.Symlink(outside, filepath.Join(f.inbox, "datos")); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(f.inbox, "carpeta"), 0o755); err != nil {
				t.Fatal(err)
			}
			f.put(t, "otra.png", "x", 0)
			if _, err := f.clean(InboxOptions{Workspace: f.ws, All: true, Yes: true}); err != nil {
				t.Fatal(err)
			}
			if got := f.names(t); !slices.Equal(got, []string{"carpeta", "datos"}) {
				t.Fatalf("inbox = %v", got)
			}
			if data, _ := os.ReadFile(outside); string(data) != "del target" {
				t.Fatalf("el destino del enlace cambió: %q", data)
			}
		})
	})
}

func TestInboxConfirmacion(t *testing.T) {
	bothInboxFixtures(t, func(t *testing.T, f *inboxCmdFixture) {
		f.put(t, "vieja.png", "viejo", 10*day)
		f.put(t, "a\nb.png", "nl", 10*day)

		t.Run("Sin confirmar, con --json y terminal", func(t *testing.T) {
			f.interactive = true
			res, err := f.clean(InboxOptions{Workspace: f.ws, JSON: true})
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Files) != 2 || res.Confirmed || len(f.prompts) != 0 {
				t.Fatalf("res = %+v, preguntas = %d", res, len(f.prompts))
			}
			for _, file := range res.Files {
				if file.Removed || file.Status != InboxPending {
					t.Fatalf("marcado como borrado: %+v", file)
				}
			}
			raw, _ := json.Marshal(res)
			if !strings.Contains(string(raw), `"removed":false`) {
				t.Fatalf("json = %s", raw)
			}
			if len(f.names(t)) != 2 {
				t.Fatalf("inbox cambió: %v", f.names(t))
			}
		})
		t.Run("Sin terminal y sin --yes", func(t *testing.T) {
			f.interactive = false
			res, err := f.clean(InboxOptions{Workspace: f.ws})
			if err != nil || res.Confirmed || len(f.prompts) != 0 || len(f.names(t)) != 2 {
				t.Fatalf("res = %+v, err = %v", res, err)
			}
			if !strings.Contains(res.Text(), "No se borró nada") {
				t.Fatalf("texto:\n%s", res.Text())
			}
		})
		t.Run("El usuario no confirma", func(t *testing.T) {
			f.interactive, f.answer = true, false
			_, err := f.clean(InboxOptions{Workspace: f.ws})
			requireCode(t, err, "inbox.cancelled", CategoryGeneral)
			if len(f.names(t)) != 2 {
				t.Fatalf("inbox cambió: %v", f.names(t))
			}
			// La pregunta: los nombres escapados y el total.
			prompt := f.prompts[len(f.prompts)-1]
			if !strings.Contains(prompt, `"/workspace/inbox/a\nb.png"`) || !strings.Contains(prompt, "/workspace/inbox/vieja.png") ||
				!strings.Contains(prompt, "Total: 7 B") || strings.Count(prompt, "\n") != 3 {
				t.Fatalf("pregunta:\n%s", prompt)
			}
		})
		t.Run("El usuario confirma", func(t *testing.T) {
			f.interactive, f.answer = true, true
			res, err := f.clean(InboxOptions{Workspace: f.ws})
			if err != nil || !res.Confirmed || len(f.names(t)) != 0 {
				t.Fatalf("res = %+v, err = %v, inbox = %v", res, err, f.names(t))
			}
		})
	})
}

// Un archivo reemplazado entre la elección y el borrado se omite.
func TestInboxArchivoReemplazado(t *testing.T) {
	bothInboxFixtures(t, func(t *testing.T, f *inboxCmdFixture) {
		f.put(t, "vieja.png", "viejo", 10*day)
		f.interactive, f.answer = true, true
		f.beforeConfirm = func() {
			writeFixture(t, filepath.Join(f.inbox, "otro"), "del contenedor", 0o644)
			if err := os.Rename(filepath.Join(f.inbox, "otro"), filepath.Join(f.inbox, "vieja.png")); err != nil {
				t.Fatal(err)
			}
		}
		res, err := f.clean(InboxOptions{Workspace: f.ws})
		if err != nil {
			t.Fatal(err)
		}
		if res.Files[0].Status != InboxSkipped || res.Files[0].Removed {
			t.Fatalf("res = %+v", res)
		}
		if data, _ := os.ReadFile(filepath.Join(f.inbox, "vieja.png")); string(data) != "del contenedor" {
			t.Fatalf("se tocó el reemplazo: %q", data)
		}
	})
}

// partialPort borra de a una entrada por el puerto real: antes de skipName
// la reemplaza por renombrado, y alrededor de failName deja inbox/ sin
// permiso de escritura, así que su unlinkat falla de verdad.
type partialPort struct {
	targetPort
	t        *testing.T
	inbox    string
	skipName string
	failName string
}

func (p partialPort) RemoveInbox(rootDir string, wsID catalog.ID, entries []inboxEntry) ([]removeOutcome, error) {
	var out []removeOutcome
	for _, e := range entries {
		if e.Name == p.skipName {
			writeFixture(p.t, filepath.Join(p.inbox, "otro"), "del contenedor", 0o644)
			if err := os.Rename(filepath.Join(p.inbox, "otro"), filepath.Join(p.inbox, e.Name)); err != nil {
				p.t.Fatal(err)
			}
		}
		if e.Name == p.failName {
			if err := os.Chmod(p.inbox, 0o555); err != nil {
				p.t.Fatal(err)
			}
		}
		o, err := p.targetPort.RemoveInbox(rootDir, wsID, []inboxEntry{e})
		if e.Name == p.failName {
			_ = os.Chmod(p.inbox, 0o755)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, o...)
	}
	return out, nil
}

// Borrado, omitido y fallido juntos, y reintentar después.
func TestInboxBorradoParcial(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root borra sin permiso de escritura")
	}
	bothInboxFixtures(t, func(t *testing.T, f *inboxCmdFixture) {
		f.put(t, "a.png", "a", 10*day)
		f.put(t, "b\nc.png", "b", 11*day)
		f.put(t, "d.png", "d", 12*day)
		f.deps.connect = func(ctx context.Context, r target.Resolved, lt localTarget) (targetPort, target.Resolved, error) {
			port, r, err := connectAnyTarget(ctx, r, lt)
			if err != nil {
				return nil, r, err
			}
			return partialPort{targetPort: port, t: t, inbox: f.inbox, skipName: "d.png", failName: "b\nc.png"}, r, nil
		}
		_, err := f.clean(InboxOptions{Workspace: f.ws, Yes: true})
		requireCode(t, err, "inbox.clean_failed", CategoryGeneral)
		e, _ := AsError(err)
		details, ok := e.Details.(InboxCleanDetails)
		if !ok || !slices.Equal(details.Removed, []string{"a.png"}) || !slices.Equal(details.Skipped, []string{"d.png"}) ||
			len(details.Failed) != 1 || details.Failed[0].Name != "b\nc.png" || details.Failed[0].Reason == "" {
			t.Fatalf("details = %#v", e.Details)
		}
		// En el mensaje, el nombre escapado y en una línea.
		if !strings.Contains(e.Message, `"b\nc.png"`) || strings.Contains(e.Message, "b\nc.png") ||
			!strings.Contains(e.Message, "Borrados: a.png") || !strings.Contains(e.Message, "Omitidos") {
			t.Fatalf("mensaje:\n%s", e.Message)
		}
		// --json: los nombres reales en error.details.
		raw, _ := json.Marshal(ErrorEnvelope{Error: e})
		if !strings.Contains(string(raw), `"name":"b\nc.png"`) {
			t.Fatalf("json = %s", raw)
		}
		if got := f.names(t); !slices.Equal(got, []string{"b\nc.png", "d.png"}) {
			t.Fatalf("inbox = %q", got)
		}
		// Reintentar, ya sin fallos: borra lo que queda viejo.
		f.deps.connect = connectAnyTarget
		res, err := f.clean(InboxOptions{Workspace: f.ws, Yes: true})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(fileNames(res.Files), []string{"b\nc.png"}) || !res.Files[0].Removed {
			t.Fatalf("reintento = %+v", res)
		}
	})
}

// project es el proyecto de Compose del workspace del fixture: el que toma
// la exclusión.
func (f *inboxCmdFixture) project() string {
	if f.ws == "api-remoto" {
		return "yoby-1000-api-remoto"
	}
	return testProject
}

// La exclusión se toma antes de listar y se mantiene durante la pregunta
// hasta terminar de borrar; al volver, se suelta.
func TestInboxExclusionDuranteLaPregunta(t *testing.T) {
	bothInboxFixtures(t, func(t *testing.T, f *inboxCmdFixture) {
		f.put(t, "vieja.png", "x", 10*day)
		f.interactive, f.answer = true, true
		var busyErr error
		f.beforeConfirm = func() {
			release, err := f.sf.deps.open.localTarget().LockWorkspace(f.project())
			if err == nil {
				release()
			}
			busyErr = err
		}
		if _, err := f.clean(InboxOptions{Workspace: f.ws}); err != nil {
			t.Fatal(err)
		}
		requireCode(t, busyErr, "workspace.busy", CategoryGeneral)
		release, err := f.sf.deps.open.localTarget().LockWorkspace(f.project())
		if err != nil {
			t.Fatalf("la exclusión no se soltó: %v", err)
		}
		release()
	})
}

// El plazo por defecto es de 7 días exactos: se borra lo anterior al corte y
// se conserva lo que está justo en el corte o después.
func TestInboxPlazoPorDefectoEnElCorte(t *testing.T) {
	f := newInboxCmdFixture(t, false)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.Local)
	f.deps.now = func() time.Time { return now }
	at := func(name string, mod time.Time) {
		p := filepath.Join(f.inbox, name)
		writeFixture(t, p, "x", 0o644)
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	cut := now.Add(-7 * day)
	at("antes.png", cut.Add(-time.Second))
	at("justo.png", cut)
	at("despues.png", cut.Add(time.Second))
	at("ayer.png", now.Add(-day))
	res, err := f.clean(InboxOptions{Workspace: f.ws, Yes: true})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(fileNames(res.Files), []string{"antes.png"}) {
		t.Fatalf("elegidos = %v", fileNames(res.Files))
	}
	if got := f.names(t); !slices.Equal(got, []string{"ayer.png", "despues.png", "justo.png"}) {
		t.Fatalf("inbox = %v", got)
	}
}

// Ctrl+C mientras se espera la respuesta: el comando vuelve sin más entrada
// con inbox.cancelled, conserva los archivos y suelta la exclusión; una
// respuesta que llega después no borra nada.
func TestInboxCorteDuranteLaPregunta(t *testing.T) {
	bothInboxFixtures(t, func(t *testing.T, f *inboxCmdFixture) {
		f.put(t, "vieja.png", "x", 10*day)
		ctx, cancel := context.WithCancel(context.Background())
		f.ctx = ctx
		f.interactive = true
		asked := make(chan struct{})
		late := make(chan struct{})
		f.deps.terminalConfirm = func(string) (bool, error) {
			close(asked)
			<-late // la lectura sigue bloqueada después del corte
			return true, nil
		}
		defer close(late)
		errc := make(chan error, 1)
		go func() {
			_, err := f.clean(InboxOptions{Workspace: f.ws})
			errc <- err
		}()
		<-asked
		cancel()
		select {
		case err := <-errc:
			requireCode(t, err, "inbox.cancelled", CategoryGeneral)
		case <-time.After(5 * time.Second):
			t.Fatal("el comando siguió esperando la respuesta después del corte")
		}
		if !slices.Equal(f.names(t), []string{"vieja.png"}) {
			t.Fatalf("se borró: %v", f.names(t))
		}
		release, err := f.sf.deps.open.localTarget().LockWorkspace(f.project())
		if err != nil {
			t.Fatalf("la exclusión no se soltó: %v", err)
		}
		release()
	})

	// Un contexto ya cancelado al llegar al borrado (con --yes no hay
	// pregunta): no se borra nada.
	t.Run("corte antes de borrar con --yes", func(t *testing.T) {
		f := newInboxCmdFixture(t, false)
		f.put(t, "vieja.png", "x", 10*day)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		f.ctx = ctx
		_, err := f.clean(InboxOptions{Workspace: f.ws, Yes: true})
		requireCode(t, err, "inbox.cancelled", CategoryGeneral)
		if !slices.Equal(f.names(t), []string{"vieja.png"}) {
			t.Fatalf("se borró: %v", f.names(t))
		}
	})

	// Un corte justo al confirmar: tampoco se borra.
	t.Run("corte con la respuesta ya dada", func(t *testing.T) {
		f := newInboxCmdFixture(t, false)
		f.put(t, "vieja.png", "x", 10*day)
		ctx, cancel := context.WithCancel(context.Background())
		f.ctx = ctx
		f.interactive = true
		f.deps.terminalConfirm = func(string) (bool, error) { cancel(); return true, nil }
		_, err := f.clean(InboxOptions{Workspace: f.ws})
		requireCode(t, err, "inbox.cancelled", CategoryGeneral)
		if !slices.Equal(f.names(t), []string{"vieja.png"}) {
			t.Fatalf("se borró: %v", f.names(t))
		}
	})
}

// Files: clean borra solo la selección que se vio, con su identidad.
func TestInboxCleanSelection(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root borra sin permiso de escritura")
	}
	bothInboxFixtures(t, func(t *testing.T, f *inboxCmdFixture) {
		seen := func(names ...string) []InboxFile {
			t.Helper()
			res, err := f.list(InboxOptions{Workspace: f.ws})
			if err != nil {
				t.Fatal(err)
			}
			var out []InboxFile
			for _, file := range res.Files {
				if slices.Contains(names, file.Name) {
					out = append(out, file)
				}
			}
			return out
		}
		clean := func(files []InboxFile) (InboxCleanResult, error) {
			return f.clean(InboxOptions{Workspace: f.ws, Yes: true, Files: files})
		}

		t.Run("Llegó otro archivo", func(t *testing.T) {
			f.put(t, "a.png", "a", day)
			f.put(t, "b.png", "b", 0)
			files := seen("a.png", "b.png")
			f.put(t, "c.png", "c", 10*day)
			res, err := clean(files)
			if err != nil || !res.Confirmed || len(res.Files) != 2 || !res.Files[0].Removed || !res.Files[1].Removed {
				t.Fatalf("res = %+v, err = %v", res, err)
			}
			if got := f.names(t); !slices.Equal(got, []string{"c.png"}) {
				t.Fatalf("inbox = %v", got)
			}
			// JSON: la identidad no sale.
			raw, _ := json.Marshal(res)
			if strings.Contains(string(raw), "dev") || strings.Contains(string(raw), "ino") {
				t.Fatalf("json = %s", raw)
			}
			_ = os.Remove(filepath.Join(f.inbox, "c.png"))
		})

		t.Run("Reemplazado con el mismo nombre, tamaño y fecha", func(t *testing.T) {
			f.put(t, "datos.csv", "uno", 10*day)
			files := seen("datos.csv")
			writeFixture(t, filepath.Join(f.inbox, "otro"), "dos", 0o644)
			if err := os.Chtimes(filepath.Join(f.inbox, "otro"), files[0].ModTime, files[0].ModTime); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(filepath.Join(f.inbox, "otro"), filepath.Join(f.inbox, "datos.csv")); err != nil {
				t.Fatal(err)
			}
			if again := seen("datos.csv"); again[0].Size != files[0].Size || !again[0].ModTime.Equal(files[0].ModTime) {
				t.Fatalf("el reemplazo no imita al original: %+v", again)
			}
			res, err := clean(files)
			if err != nil || len(res.Files) != 1 || res.Files[0].Status != InboxSkipped || res.Files[0].Reason != "ya no es el mismo archivo" {
				t.Fatalf("res = %+v, err = %v", res, err)
			}
			if data, _ := os.ReadFile(filepath.Join(f.inbox, "datos.csv")); string(data) != "dos" {
				t.Fatalf("se tocó el reemplazo: %q", data)
			}
			_ = os.Remove(filepath.Join(f.inbox, "datos.csv"))
		})

		t.Run("Uno que cruzó el plazo no se suma", func(t *testing.T) {
			f.put(t, "vieja.png", "v", 10*day)
			f.put(t, "casi.png", "c", 7*day-time.Minute)
			files := seen("vieja.png")
			f.deps.now = func() time.Time { return time.Now().Add(day) }
			defer func() { f.deps.now = time.Now }()
			if _, err := clean(files); err != nil {
				t.Fatal(err)
			}
			if got := f.names(t); !slices.Equal(got, []string{"casi.png"}) {
				t.Fatalf("inbox = %v", got)
			}
			_ = os.Remove(filepath.Join(f.inbox, "casi.png"))
		})

		t.Run("Selección vacía", func(t *testing.T) {
			f.put(t, "vieja.png", "v", 10*day)
			res, err := clean([]InboxFile{})
			if err != nil || len(res.Files) != 0 || res.Confirmed {
				t.Fatalf("res = %+v, err = %v", res, err)
			}
			if got := f.names(t); !slices.Equal(got, []string{"vieja.png"}) {
				t.Fatalf("inbox = %v", got)
			}
			_ = os.Remove(filepath.Join(f.inbox, "vieja.png"))
		})

		t.Run("Fallo parcial", func(t *testing.T) {
			f.put(t, "a.png", "a", 0)
			f.put(t, "b.png", "b", 0)
			f.put(t, "d.png", "d", 0)
			files := seen("a.png", "b.png", "d.png")
			f.deps.connect = func(ctx context.Context, r target.Resolved, lt localTarget) (targetPort, target.Resolved, error) {
				port, r, err := connectAnyTarget(ctx, r, lt)
				if err != nil {
					return nil, r, err
				}
				return partialPort{targetPort: port, t: t, inbox: f.inbox, skipName: "d.png", failName: "b.png"}, r, nil
			}
			defer func() { f.deps.connect = connectAnyTarget }()
			res, err := clean(files)
			requireCode(t, err, "inbox.clean_failed", CategoryGeneral)
			status := map[string]InboxFile{}
			for _, file := range res.Files {
				status[file.Name] = file
			}
			if !status["a.png"].Removed || status["b.png"].Status != InboxFailed || status["b.png"].Reason == "" ||
				status["d.png"].Status != InboxSkipped || status["d.png"].Reason != "ya no es el mismo archivo" {
				t.Fatalf("res = %+v", res)
			}
		})
	})
}
