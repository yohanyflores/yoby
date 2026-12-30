package cli_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// zellijPaneInfo son los campos de `zellij action list-panes -a -j` que usa
// la prueba de view.
type zellijPaneInfo struct {
	ID         int    `json:"id"`
	IsPlugin   bool   `json:"is_plugin"`
	IsFocused  bool   `json:"is_focused"`
	IsFloating bool   `json:"is_floating"`
	Exited     bool   `json:"exited"`
	PaneX      int    `json:"pane_x"`
	PaneY      int    `json:"pane_y"`
	TabID      int    `json:"tab_id"`
	TabName    string `json:"tab_name"`
	Title      string `json:"title"`
	PaneCwd    string `json:"pane_cwd"`
}

func (p zellijPaneInfo) name() string { return fmt.Sprintf("terminal_%d", p.ID) }

// runIntegrationViewPTY prueba `yoby view` y `yoby receive --from-pane` contra
// zellij real (ADR-0031), en la imagen local y sin perfil, con la
// ventana del workspace conectada bajo un PTY y una sesión de dos paneles:
// cada lugar abre nvim en el archivo y la línea, partiendo el panel con foco;
// un editor que no existe o que termina enseguida falla con view.failed sin
// dejar paneles; EDITOR de mise elige el editor y la carpeta es la del
// archivo; el historial de un panel se abre con ese mismo editor (ADR-0034); y
// una ruta relativa de receive se resuelve en la carpeta del panel.
func runIntegrationViewPTY(t *testing.T, binPath, wsName, projName string) {
	t.Helper()

	workDir := t.TempDir()
	xdgDir := filepath.Join(workDir, "xdg")
	homeDir := filepath.Join(workDir, "home")
	runDir := filepath.Join(workDir, "run")
	cacheDir := filepath.Join(workDir, "cache")
	recvDir := filepath.Join(workDir, "recibidos")
	for _, d := range []string{xdgDir, homeDir, runDir, cacheDir, recvDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeLocalExperienceChannel(xdgDir); err != nil {
		t.Fatal(err)
	}
	shortBase, err := os.MkdirTemp("", "yb-view-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortBase) })
	shortRoot := filepath.Join(shortBase, "r")

	gitCfgPath := filepath.Join(workDir, "gitconfig")
	if err := os.WriteFile(gitCfgPath, []byte("[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// PATH aislado, sin kitty ni ghostty ni herramientas del escritorio.
	pathVal, err := buildIsolatedPath(filepath.Join(workDir, "bin"), isolatedPathOpts{
		yobyBin:       binPath,
		extraBinaries: []string{"docker"},
	})
	if err != nil {
		t.Fatalf("buildIsolatedPath: %v", err)
	}
	baseEnv := []string{
		"PATH=" + pathVal,
		"HOME=" + homeDir,
		"XDG_CONFIG_HOME=" + xdgDir,
		"XDG_CACHE_HOME=" + cacheDir,
		"XDG_RUNTIME_DIR=" + runDir,
		"GIT_CONFIG_GLOBAL=" + gitCfgPath,
		"GIT_CONFIG_NOSYSTEM=1",
		"TERM=xterm-256color",
	}
	runYoby := func(args ...string) {
		t.Helper()
		cmd := exec.Command(binPath, args...)
		cmd.Env = baseEnv
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("yoby %v falló: %v\n%s", args, err, out)
		}
	}
	// yobyJSON corre yoby con --json y devuelve su salida decodificada y si
	// terminó bien.
	yobyJSON := func(args ...string) (map[string]any, bool, string) {
		t.Helper()
		cmd := exec.Command(binPath, append(args, "--json")...)
		cmd.Env = baseEnv
		out, err := cmd.Output()
		var v map[string]any
		if jerr := json.Unmarshal(out, &v); jerr != nil {
			t.Fatalf("yoby %v: salida que no es JSON (%v): %s", args, err, out)
		}
		return v, err == nil, string(out)
	}
	errCode := func(v map[string]any) string {
		e, _ := v["error"].(map[string]any)
		c, _ := e["code"].(string)
		return c
	}

	t.Cleanup(func() { cleanupWorkspace(wsName) })
	runYoby("init")
	runYoby("identity", "add", "cliente")
	runYoby("project", "create", projName, "--identity", "cliente")
	runYoby("target", "add", "laptop", "--this-machine", "--root", shortRoot)
	wsFile := filepath.Join(xdgDir, "yoby", "catalog", "workspaces", wsName+".toml")
	if err := os.WriteFile(wsFile, []byte(fmt.Sprintf("id = %q\nproject = %q\ntarget = \"laptop\"\nidentity = \"cliente\"\n", wsName, projName)), 0o644); err != nil {
		t.Fatal(err)
	}

	runPTYDetach(t, binPath, []string{"open", wsName, "--here"}, baseEnv)
	cid := wsContainerID(t, wsName)

	inContainer := func(script string, args ...string) string {
		t.Helper()
		out, err := exec.Command("docker", append([]string{"exec", "-u", "yoby", cid, "sh", "-c", script, "sh"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker exec %q: %v\n%s", script, err, out)
		}
		return string(out)
	}
	zj := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("docker", append([]string{"exec", "-u", "yoby", cid, "zellij", "--session", wsName, "action"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("zellij action %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	panes := func() []zellijPaneInfo {
		t.Helper()
		var all []zellijPaneInfo
		if err := json.Unmarshal([]byte(zj("list-panes", "-a", "-j")), &all); err != nil {
			t.Fatalf("list-panes: %v", err)
		}
		var out []zellijPaneInfo
		for _, p := range all {
			if !p.IsPlugin && !p.Exited {
				out = append(out, p)
			}
		}
		return out
	}
	paneByName := func(name string) (zellijPaneInfo, bool) {
		for _, p := range panes() {
			if p.name() == name {
				return p, true
			}
		}
		return zellijPaneInfo{}, false
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(250 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("timeout esperando: %s\npaneles: %+v", what, panes())
	}
	// procArgs devuelve los argumentos de los procesos llamados name.
	procArgs := func(name string) string {
		return inContainer(`pgrep -a -x "$1" || true`, name)
	}
	// La capa de mise del proyecto está montada en solo lectura: el
	// EDITOR se escribe en su origen, en el host.
	miseSrc, err := exec.Command("docker", "inspect", "-f",
		`{{range .Mounts}}{{if eq .Destination "/workspace/.mise"}}{{.Source}}{{end}}{{end}}`, cid).Output()
	if err != nil || strings.TrimSpace(string(miseSrc)) == "" {
		t.Fatalf("origen de /workspace/.mise: %v (%q)", err, miseSrc)
	}
	miseConfig := filepath.Join(strings.TrimSpace(string(miseSrc)), "config.toml")
	origMise, origErr := os.ReadFile(miseConfig)
	setEditor := func(editor string) {
		t.Helper()
		var err error
		switch {
		case editor != "":
			err = os.WriteFile(miseConfig, append(append([]byte{}, origMise...), []byte(fmt.Sprintf("\n[env]\nEDITOR = %q\n", editor))...), 0o644)
		case origErr == nil:
			err = os.WriteFile(miseConfig, origMise, 0o644)
		default:
			err = os.Remove(miseConfig)
		}
		if err != nil {
			t.Fatalf("EDITOR en la capa de mise: %v", err)
		}
	}

	inContainer(`seq 1 200 | sed 's/^/linea-/' > /workspace/repositories/notas.txt
mkdir -p /tmp/fuera && printf 'solo-fuera\n' > /tmp/fuera/dato.txt
printf 'informe\n' > /tmp/informe.txt`)

	runPTYWhileAttached(t, binPath, []string{"attach", wsName}, baseEnv, "/workspace/repositories", func(master *os.File) {
		// Una sesión con dos paneles: el nuevo, a la derecha, queda con foco.
		orig := strings.TrimSpace(zj("new-pane", "--direction", "right", "--cwd", "/workspace/repositories"))
		waitFor("el segundo panel con foco", func() bool {
			p, ok := paneByName(orig)
			return ok && p.IsFocused
		})

		closePane := func(name, proc string) {
			t.Helper()
			zj("close-pane", "--pane-id", name)
			waitFor("cerrar "+name, func() bool {
				_, alive := paneByName(name)
				return !alive && strings.TrimSpace(procArgs(proc)) == ""
			})
			waitFor("el foco vuelve al panel original", func() bool {
				p, ok := paneByName(orig)
				if ok && !p.IsFocused {
					zj("focus-pane-id", orig)
				}
				return ok && p.IsFocused
			})
		}

		for _, in := range []string{"floating", "right", "down", "tab"} {
			existing := map[string]bool{}
			for _, p := range panes() {
				existing[p.name()] = true
			}
			before := len(existing)
			v, ok, out := yobyJSON("view", "--workspace", wsName, "--in", in, "notas.txt:42")
			if !ok {
				t.Fatalf("view --in %s: %s", in, out)
			}
			var created zellijPaneInfo
			waitFor("el panel de view --in "+in, func() bool {
				for _, p := range panes() {
					if !existing[p.name()] && p.PaneCwd == "/workspace/repositories" && strings.Contains(procArgs("nvim"), "notas.txt") && len(panes()) == before+1 {
						if in == "tab" || p.name() == v["pane"] {
							created = p
							return true
						}
					}
				}
				return false
			})
			args := procArgs("nvim")
			if !strings.Contains(args, "nvim +42 /workspace/repositories/notas.txt") {
				t.Fatalf("view --in %s: nvim con otros argumentos: %q", in, args)
			}
			// nvim puede estar en marcha y no haber dibujado todavía.
			waitFor("la línea 42 en el panel de view --in "+in, func() bool {
				return strings.Contains(inContainer(`zellij --session "$1" action dump-screen --pane-id "$2"`, wsName, created.name()), "linea-42")
			})
			// El título del panel es el nombre del archivo, no el comando.
			if in != "tab" && created.Title != "notas.txt" {
				t.Fatalf("view --in %s: título del panel %q", in, created.Title)
			}
			o, alive := paneByName(orig)
			if !alive {
				t.Fatalf("view --in %s: el panel original ya no está", in)
			}
			switch in {
			case "floating":
				if !created.IsFloating {
					t.Fatalf("floating: el panel no flota: %+v", created)
				}
			case "right":
				if created.IsFloating || created.PaneY != o.PaneY || created.PaneX <= o.PaneX {
					t.Fatalf("right: no partió el panel con foco a lo ancho: nuevo %+v, original %+v", created, o)
				}
			case "down":
				if created.IsFloating || created.PaneX != o.PaneX || created.PaneY <= o.PaneY {
					t.Fatalf("down: no partió el panel con foco a lo alto: nuevo %+v, original %+v", created, o)
				}
			case "tab":
				if created.TabID == o.TabID || created.TabName != "notas.txt" || fmt.Sprint(created.TabID) != v["pane"] {
					t.Fatalf("tab: pestaña %q (%d), resultado %v, original en %d", created.TabName, created.TabID, v["pane"], o.TabID)
				}
			}
			closePane(created.name(), "nvim")
		}

		// El historial del panel (`Ctrl s` y `e`) se abre con el editor del
		// workspace, aunque el servidor de zellij corra sin mise activado
		// (ADR-0034). Al salir, vuelve el panel original.
		editScrollback := func(proc string) {
			t.Helper()
			for _, key := range []string{"\x13", "e"} {
				if _, err := master.Write([]byte(key)); err != nil {
					t.Fatalf("escribir en el panel: %v", err)
				}
				time.Sleep(500 * time.Millisecond)
			}
			waitFor("el historial del panel en "+proc, func() bool { return strings.Contains(procArgs(proc), ".dump") })
			inContainer(`pkill -x "$1"`, proc)
			waitFor("el panel original tras cerrar "+proc, func() bool {
				p, ok := paneByName(orig)
				return ok && p.IsFocused && strings.TrimSpace(procArgs(proc)) == ""
			})
		}
		editScrollback("nvim")

		// Sin editor en las capas, git usa el de la imagen, con y sin mise.
		for _, script := range []string{`git var GIT_EDITOR`, `mise --cd /workspace exec -- git var GIT_EDITOR`} {
			if got := strings.TrimSpace(inContainer(script)); got != "yoby-editor" {
				t.Fatalf("editor de git con %q: %q", script, got)
			}
		}

		setEditor("micro")
		editScrollback("micro")

		// Una capa que declara el propio yoby-editor no lo hace llamarse sin
		// fin: abre nvim.
		for _, self := range []string{"yoby-editor", "/usr/local/bin/yoby-editor"} {
			setEditor(self)
			if got := inContainer(`timeout 15 yoby-editor --version`); !strings.HasPrefix(got, "NVIM ") {
				t.Fatalf("yoby-editor con EDITOR=%s: %q", self, got)
			}
		}

		// Una ruta relativa se abre desde la carpeta de origen.
		setEditor("cat")
		if got := inContainer(`cd /tmp/fuera && yoby-editor dato.txt`); got != "solo-fuera\n" {
			t.Fatalf("yoby-editor con ruta relativa: %q", got)
		}

		// Un editor que no existe: view.failed antes de crear un panel.
		setEditor("editor-no-instalado")
		before := len(panes())
		v, ok, out := yobyJSON("view", "--workspace", wsName, "--in", "right", "notas.txt")
		if ok || errCode(v) != "view.failed" || !strings.Contains(out, "editor-no-instalado") {
			t.Fatalf("editor que no existe: %s", out)
		}
		if n := len(panes()); n != before {
			t.Fatalf("editor que no existe: %d paneles, antes %d", n, before)
		}

		// Un editor que termina enseguida: el control posterior lo detecta,
		// en un panel y en una pestaña, y no quedan paneles nuevos.
		setEditor("/bin/false")
		for _, in := range []string{"right", "tab"} {
			v, ok, out := yobyJSON("view", "--workspace", wsName, "--in", in, "notas.txt")
			if ok || errCode(v) != "view.failed" {
				t.Fatalf("/bin/false en %s: %s", in, out)
			}
			waitFor("sin paneles nuevos tras /bin/false en "+in, func() bool { return len(panes()) == before })
		}

		// EDITOR=micro de mise: abre micro, no nvim, en la carpeta del archivo.
		setEditor("micro")
		v, ok, out = yobyJSON("view", "--workspace", wsName, "--in", "floating", "/tmp/informe.txt")
		if !ok {
			t.Fatalf("view con micro: %s", out)
		}
		waitFor("micro abierto", func() bool { return strings.Contains(procArgs("micro"), "/tmp/informe.txt") })
		if strings.TrimSpace(procArgs("nvim")) != "" {
			t.Fatalf("con EDITOR=micro se abrió nvim: %s", procArgs("nvim"))
		}
		if cwd := strings.TrimSpace(inContainer(`readlink "/proc/$(pgrep -x micro | head -n1)/cwd"`)); cwd != "/tmp" {
			t.Fatalf("micro corre en %q, se esperaba /tmp", cwd)
		}
		closePane(fmt.Sprint(v["pane"]), "micro")
		setEditor("")

		// receive --from-pane: el archivo solo está en la carpeta del panel
		// con foco, fuera de los repositorios.
		if _, err := master.Write([]byte("cd /tmp/fuera\r")); err != nil {
			t.Fatalf("escribir en el panel: %v", err)
		}
		waitFor("el panel en /tmp/fuera", func() bool {
			p, ok := paneByName(orig)
			return ok && p.PaneCwd == "/tmp/fuera"
		})
		v, ok, out = yobyJSON("receive", "--from-pane", "--workspace", wsName, "dato.txt", recvDir)
		if !ok {
			t.Fatalf("receive --from-pane: %s", out)
		}
		data, err := os.ReadFile(filepath.Join(recvDir, "dato.txt"))
		if err != nil || string(data) != "solo-fuera\n" {
			t.Fatalf("receive --from-pane: %q, %v (%v)", data, err, v)
		}
	})

	checkInboxFromTUI(t, binPath, wsName, baseEnv, inContainer, zj)

	_ = exec.Command("docker", "exec", "-u", "yoby", cid, "zellij", "kill-session", wsName).Run()
}

// checkInboxFromTUI prueba lo que la TUI hace con el inbox (ADR-0048): subir
// con una sesión conectada no escribe nada en ella, a diferencia de `yoby
// send`, y la vista previa funciona con el workspace apagado.
func checkInboxFromTUI(t *testing.T, binPath, wsName string, env []string, inContainer func(string, ...string) string, zj func(...string) string) {
	t.Helper()
	tool, _ := inboxTool(t, env)
	captura := writeTestPNG(t, "captura.png", 30, 20)
	inContainer(`printf '\033[31mrojo\nfin\n' > /workspace/inbox/log.txt`)
	runPTYWhileAttached(t, binPath, []string{"attach", wsName}, env, "/workspace/repositories", func(*os.File) {
		screens := func() string {
			var all []zellijPaneInfo
			if err := json.Unmarshal([]byte(zj("list-panes", "-a", "-j")), &all); err != nil {
				t.Fatalf("list-panes: %v", err)
			}
			var b strings.Builder
			for _, p := range all {
				if !p.IsPlugin && !p.Exited {
					b.WriteString(zj("dump-screen", "--pane-id", p.name()))
				}
			}
			return b.String()
		}
		checkInboxUpload(t, tool, wsName, captura)
		time.Sleep(time.Second)
		if s := screens(); strings.Contains(s, "captura.png") {
			t.Fatalf("subir escribió en la sesión:\n%s", s)
		}
		// El mismo control, con `yoby send`, sí ve la ruta.
		cmd := exec.Command(binPath, "send", "--workspace", wsName, "--json", captura)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), `"delivery":"session"`) {
			t.Fatalf("yoby send: %v\n%s", err, out)
		}
		for deadline := time.Now().Add(10 * time.Second); !strings.Contains(screens(), "captura.png"); time.Sleep(250 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("yoby send no escribió en la sesión:\n%s", screens())
			}
		}
	})
	cmd := exec.Command(binPath, "workspace", "stop", wsName, "--json")
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("workspace stop: %v\n%s", err, out)
	}
	checkInboxPreviewStopped(t, tool, wsName, "captura.png", "log.txt")
}
