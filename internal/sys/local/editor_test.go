package local

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeEditor deja en un PATH aislado un editor que anota sus argumentos.
func fakeEditor(t *testing.T, name string) (record string) {
	t.Helper()
	bin := t.TempDir()
	record = filepath.Join(t.TempDir(), "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + record + "\n"
	if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	return record
}

func TestEditorName(t *testing.T) {
	for _, c := range []struct {
		visual, editor, want string
	}{
		{"", "", "nvim"},
		{"", "micro", "micro"},
		{"code --wait", "micro", "code"},
	} {
		t.Setenv("VISUAL", c.visual)
		t.Setenv("EDITOR", c.editor)
		if got := EditorName(); got != c.want {
			t.Errorf("VISUAL=%q EDITOR=%q: %q", c.visual, c.editor, got)
		}
	}
}

func TestRunEditor(t *testing.T) {
	record := fakeEditor(t, "fake-ed")
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "fake-ed --wait")
	if err := RunEditor(context.Background(), "/tmp/x/mise.toml"); err != nil {
		t.Fatalf("RunEditor: %v", err)
	}
	data, _ := os.ReadFile(record)
	if got := strings.Split(strings.TrimSpace(string(data)), "\n"); !slices.Equal(got, []string{"--wait", "/tmp/x/mise.toml"}) {
		t.Errorf("argumentos = %q", got)
	}
	// Un argumento entre comillas queda junto, y la ruta con espacios también.
	t.Setenv("EDITOR", `fake-ed -c "set number"`)
	if err := RunEditor(context.Background(), "/tmp/con espacio/mise.toml"); err != nil {
		t.Fatalf("RunEditor: %v", err)
	}
	data, _ = os.ReadFile(record)
	if got := strings.Split(strings.TrimSpace(string(data)), "\n"); !slices.Equal(got, []string{"-c", "set number", "/tmp/con espacio/mise.toml"}) {
		t.Errorf("argumentos = %q", got)
	}
}

func TestRunEditorMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("VISUAL", "no-existe")
	err := RunEditor(context.Background(), "x")
	if !errors.Is(err, ErrEditorMissing) || !strings.Contains(err.Error(), "no-existe") {
		t.Fatalf("error = %v", err)
	}
}

func TestReadKey(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	_, _ = w.Write([]byte("d"))
	if k := ReadKey(context.Background(), r); k != 'd' {
		t.Errorf("tecla = %q", k)
	}
	w.Close()
	if k := ReadKey(context.Background(), r); k != 0 {
		t.Errorf("con la entrada cerrada = %q", k)
	}
}

// Cancelar no deja un lector pendiente que se coma la tecla siguiente.
func TestReadKeyCancelled(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if k := ReadKey(ctx, r); k != 0 {
		t.Fatalf("cancelado = %q", k)
	}
	_, _ = w.Write([]byte("abc"))
	if k := ReadKey(context.Background(), r); k != 'a' {
		t.Fatalf("la tecla siguiente = %q", k)
	}
}
