package commands

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
)

func mustID(t *testing.T, s string) catalog.ID {
	t.Helper()
	id, err := catalog.ParseID(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestHostStateOpened(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state", "yoby")
	when := time.Date(2026, 12, 23, 10, 30, 0, 123, time.FixedZone("x", -3*3600))
	s := hostState{dir: dir, now: func() time.Time { return when }}
	api := mustID(t, "api-fix")

	// Sin carpeta: vacío, sin error.
	if got := s.lastOpened(api); !got.IsZero() {
		t.Fatalf("sin carpeta = %v", got)
	}
	if err := s.forgetOpened(api); err != nil {
		t.Fatalf("quitar lo que no existe: %v", err)
	}

	got, err := s.recordOpened(api)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(when) || got.Location() != time.UTC {
		t.Errorf("anotada = %v", got)
	}
	if read := s.lastOpened(api); !read.Equal(when) {
		t.Errorf("leída = %v", read)
	}
	info, err := os.Stat(filepath.Join(dir, "opened"))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("carpeta = %v, %v", info, err)
	}
	// La escritura es de una vez: no deja archivos temporales.
	entries, _ := os.ReadDir(filepath.Join(dir, "opened"))
	if len(entries) != 1 || entries[0].Name() != "api-fix" {
		t.Errorf("archivos = %v", entries)
	}
	// Otro workspace no la ve.
	if other := s.lastOpened(mustID(t, "web")); !other.IsZero() {
		t.Errorf("web = %v", other)
	}

	if err := s.forgetOpened(api); err != nil {
		t.Fatal(err)
	}
	if read := s.lastOpened(api); !read.IsZero() {
		t.Errorf("después de quitarla = %v", read)
	}
}

func TestHostStateDamagedAndUnwritable(t *testing.T) {
	dir := t.TempDir()
	s := hostState{dir: dir}
	api := mustID(t, "api-fix")
	writeFixture(t, filepath.Join(dir, "opened", "api-fix"), "ayer\n", 0o600)
	writeFixture(t, filepath.Join(dir, "manager.json"), "{\"labels\": [", 0o600)
	if got := s.lastOpened(api); !got.IsZero() {
		t.Errorf("dañada = %v", got)
	}
	if got := s.managerFilter(); got != nil {
		t.Errorf("filtro dañado = %q", got)
	}
	for _, bad := range []string{`{"labels":[null]}`, `{"labels":["acme",""]}`} {
		writeFixture(t, filepath.Join(dir, "manager.json"), bad, 0o600)
		if got := s.managerFilter(); got != nil {
			t.Errorf("filtro %s = %q", bad, got)
		}
	}

	if os.Getuid() == 0 {
		t.Skip("root escribe en una carpeta sin permiso")
	}
	if err := os.Chmod(filepath.Join(dir, "opened"), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "opened"), 0o700) })
	if _, err := s.recordOpened(api); err == nil {
		t.Error("anotar en una carpeta sin permiso debía fallar")
	}
	if err := s.forgetOpened(api); err == nil {
		t.Error("quitar en una carpeta sin permiso debía fallar")
	}
	if got := s.lastOpened(api); !got.IsZero() {
		t.Errorf("un fallo no debía cambiar lo leído: %v", got)
	}
}

func TestHostStateFilter(t *testing.T) {
	s := hostState{dir: filepath.Join(t.TempDir(), "yoby")}
	if got := s.managerFilter(); got != nil {
		t.Fatalf("sin archivo = %q", got)
	}
	if err := s.saveManagerFilter([]string{"acme", "globex"}); err != nil {
		t.Fatal(err)
	}
	if got := s.managerFilter(); !slices.Equal(got, []string{"acme", "globex"}) {
		t.Errorf("filtro = %q", got)
	}
	if err := s.saveManagerFilter(nil); err != nil {
		t.Fatal(err)
	}
	if got := s.managerFilter(); len(got) != 0 {
		t.Errorf("sin filtro = %q", got)
	}
}

func TestHostStateDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	s := defaultHostState()
	if want := filepath.Join(home, ".local", "state", "yoby"); s.dir != want || s.err != nil {
		t.Errorf("sin XDG_STATE_HOME = %q, %v", s.dir, s.err)
	}
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "st"))
	if s := defaultHostState(); s.dir != filepath.Join(home, "st", "yoby") {
		t.Errorf("con XDG_STATE_HOME = %q", s.dir)
	}
	// Sin carpeta resuelta: se lee vacío y escribir dice por qué.
	none := hostState{}
	if !none.lastOpened(mustID(t, "api")).IsZero() || none.managerFilter() != nil {
		t.Error("sin carpeta debía leerse vacío")
	}
	if _, err := none.recordOpened(mustID(t, "api")); err == nil {
		t.Error("sin carpeta debía fallar al escribir")
	}

	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "st"))
	if err := SaveManagerFilter([]string{"acme"}); err != nil {
		t.Fatal(err)
	}
	if got := ManagerFilter(); !slices.Equal(got, []string{"acme"}) {
		t.Errorf("ManagerFilter = %q", got)
	}
}
