package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
)

// padTo completa head con líneas de comentario de Git hasta size bytes.
func padTo(head string, size int) string {
	var b strings.Builder
	b.WriteString(head)
	for b.Len() < size {
		line := "# relleno para llegar al tope de lectura\n"
		if rest := size - b.Len(); rest < len(line) {
			line = strings.Repeat("#", rest-1) + "\n"
			if rest == 1 {
				line = "\n"
			}
		}
		b.WriteString(line)
	}
	return b.String()
}

// Las lecturas de `.git/config` y de `gitdir` se acotan: hasta el tope se
// leen enteras; un byte más hace fallar sin truncar (ADR-0021).
func TestObserveWorkspaceReposFormatCapsReads(t *testing.T) {
	ws, _ := catalog.ParseID("api-fix")
	write := func(t *testing.T, p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	relCfg := "[core]\n\trepositoryformatversion = 1\n[extensions]\n\trelativeWorktrees = true\n"
	// El tope de los metadatos de Git va fijo aquí (1 MiB), no como la
	// constante de producción, para que cambiarla haga fallar el test (B3-B2).
	const capBytes = 1 << 20

	t.Run(".git/config justo en el tope se lee entera", func(t *testing.T) {
		root := t.TempDir()
		cfg := padTo(relCfg, capBytes)
		if len(cfg) != capBytes {
			t.Fatalf("relleno de %d bytes", len(cfg))
		}
		write(t, filepath.Join(root, "workspaces", "api-fix", "repositories", "api", ".git", "config"), cfg)
		got, err := ObserveWorkspaceReposFormat(root, ws)
		if err != nil || !got.UsesRelativeWorktrees {
			t.Fatalf("got %+v, %v", got, err)
		}
	})

	t.Run(".git/config de un byte más falla sin truncar", func(t *testing.T) {
		root := t.TempDir()
		write(t, filepath.Join(root, "workspaces", "api-fix", "repositories", "api", ".git", "config"), padTo(relCfg, capBytes+1))
		got, err := ObserveWorkspaceReposFormat(root, ws)
		if !errors.Is(err, ErrCheckoutTooLarge) {
			t.Fatalf("esperaba ErrCheckoutTooLarge, obtuvo %+v, %v", got, err)
		}
		if !strings.Contains(err.Error(), filepath.Join("api", ".git", "config")) {
			t.Errorf("el error debía nombrar el archivo: %v", err)
		}
	})

	t.Run("gitdir de un registro más grande que el tope falla", func(t *testing.T) {
		root := t.TempDir()
		wsDir := filepath.Join(root, "workspaces", "api-fix")
		write(t, filepath.Join(wsDir, "repositories", "api", ".git", "config"), "[core]\n\trepositoryformatversion = 0\n")
		write(t, filepath.Join(wsDir, "repositories", "api", ".git", "worktrees", "api-1", "gitdir"),
			"../../../../../lanes/fix-login/api/.git"+strings.Repeat("/", capBytes))
		if _, err := ObserveWorkspaceReposFormat(root, ws); !errors.Is(err, ErrCheckoutTooLarge) {
			t.Fatalf("esperaba ErrCheckoutTooLarge, obtuvo %v", err)
		}
	})
}
