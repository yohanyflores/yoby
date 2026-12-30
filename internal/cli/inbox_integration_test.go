package cli_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// inboxTool compila testdata/inboxtool y devuelve cómo correrlo con env: lo
// que la TUI hace con el inbox, sin su pantalla.
func inboxTool(t *testing.T, env []string) (run func(args ...string) (map[string]any, bool), bin string) {
	t.Helper()
	bin = filepath.Join(t.TempDir(), "inboxtool")
	build := exec.Command("go", "build", "-o", bin, "./internal/cli/testdata/inboxtool")
	build.Dir = findModuleRoot(t)
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compilar inboxtool: %v\n%s", err, out)
	}
	return func(args ...string) (map[string]any, bool) {
		t.Helper()
		cmd := exec.Command(bin, append([]string{"inbox-tui"}, args...)...)
		cmd.Env = env
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		var v map[string]any
		if jerr := json.Unmarshal(out, &v); jerr != nil {
			t.Fatalf("inboxtool %v: salida que no es JSON (%v): %s%s", args, err, out, stderr.String())
		}
		return v, err == nil
	}, bin
}

// writeTestPNG escribe una imagen de w×h píxeles y devuelve su ruta.
func writeTestPNG(t *testing.T, name string, w, h int) string {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(file, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// checkInboxUpload sube file como la TUI y comprueba que quedó en inbox/ sin
// entregar la ruta en ningún lado.
func checkInboxUpload(t *testing.T, tool func(args ...string) (map[string]any, bool), ws, file string) {
	t.Helper()
	v, ok := tool("send", ws, file)
	paths, _ := v["paths"].([]any)
	if delivery, _ := v["delivery"].(string); !ok || len(paths) != 1 || paths[0] != "/workspace/inbox/"+filepath.Base(file) || delivery != "" && delivery != "none" {
		t.Fatalf("subir %s: %v", file, v)
	}
}

// checkInboxPreviewStopped comprueba, con el workspace apagado, que se ven la
// imagen y el texto, y que subir falla sin tocar nada.
func checkInboxPreviewStopped(t *testing.T, tool func(args ...string) (map[string]any, bool), ws, img, text string) {
	t.Helper()
	if v, ok := tool("preview", ws, img); !ok || v["kind"] != "image" || v["type"] != "imagen PNG" || v["width"] != 30.0 || v["height"] != 20.0 || v["drawn"] != true {
		t.Fatalf("vista previa de %s: %v", img, v)
	}
	v, ok := tool("preview", ws, text)
	if lines, _ := v["lines"].([]any); !ok || v["kind"] != "text" || len(lines) != 2 || lines[0] != `\x1b[31mrojo` || lines[1] != "fin" {
		t.Fatalf("vista previa de %s: %v", text, v)
	}
	if v, ok := tool("send", ws, writeTestPNG(t, "tarde.png", 3, 3)); ok || v["code"] != "workspace.not_running" {
		t.Fatalf("subir con el workspace apagado: %v", v)
	}
}
