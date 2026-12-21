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
}

func newInboxCmdFixture(t *testing.T, remote bool) *inboxCmdFixture {
	t.Helper()
	sf := newSendFixture(t)
	f := &inboxCmdFixture{sf: sf, inbox: sf.inbox, ws: "api-fix"}
	if remote {
		f.inbox, f.ws = remoteSendFixture(t, sf), "api-remoto"
	}
	// Ni Docker ni el contenedor: list y clean no los necesitan.
	sf.deps.open.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
		return nil, errors.New("inbox no debe consultar los contenedores")
	}
	f.deps = inboxDeps{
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
	return inboxCleanAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, opts, f.deps)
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
