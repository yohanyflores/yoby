package cli_test

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/rogpeppe/go-internal/testscript"
)

const (
	integrationExperienceRef = "localhost/yoby/experience:dev"
	derivedImagePrefix       = "vsc-yoby-"
)

// TestIntegrationOpen prueba de punta a punta `yoby open` y `yoby attach` contra
// Docker real.
//
// AVISO (I1): esta suite reconstruye y reetiqueta temporalmente la imagen local
// `localhost/yoby/experience:dev` en el daemon de Docker del host. Usa nombres
// únicos por ejecución (`it<aleatorio>-*`) para workspace y proyecto, comprueba
// antes de empezar que no chocan con contenedores existentes del usuario y limpia
// al terminar sus contenedores y sus imágenes derivadas `vsc-yoby-*`.
func TestIntegrationOpen(t *testing.T) {
	if os.Getenv("YOBY_INTEGRATION") != "1" {
		t.Skip("test de integración omitido (define YOBY_INTEGRATION=1 para ejecutarlo; nota: reconstruye localhost/yoby/experience:dev)")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("test de integración omitido: docker no está en el PATH")
	}
	if out, err := exec.Command("docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		t.Skipf("test de integración omitido: el daemon de Docker no responde: %v (%s)", err, strings.TrimSpace(string(out)))
	}

	t.Log("nota: TestIntegrationOpen reconstruye y reetiqueta la imagen local " + integrationExperienceRef)

	runPrefix := randomRunPrefix()
	projName := runPrefix + "-api"
	wsOpen := runPrefix + "-fix"
	wsAjeno := runPrefix + "-ajeno"
	wsClon := runPrefix + "-clon"
	wsRec := runPrefix + "-rec"
	wsPTY := runPrefix + "-pty"
	allTestWS := []string{wsOpen, wsAjeno, wsClon, wsRec, wsPTY}

	// Guarda previa (I1): fallar antes de crear nada si ya existe algún contenedor
	// del usuario actual con uno de los nombres de workspace del test.
	assertNoConflictingWSContainers(t, allTestWS)

	modRoot := findModuleRoot(t)
	buildScript := filepath.Join(modRoot, "experience", "build.sh")

	// Construir la imagen de experiencia una vez al inicio.
	if out, err := exec.Command(buildScript).CombinedOutput(); err != nil {
		t.Fatalf("experience/build.sh falló: %v\n%s", err, out)
	}

	binDir := t.TempDir()
	binPath := filepath.Join(binDir, "yoby")
	buildCmd := exec.Command("go", "build", "-o", binPath, "./cmd/yoby")
	buildCmd.Dir = modRoot
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("falló la compilación del binario yoby: %v\n%s", err, out)
	}

	// Caché de descargas compartida entre los subtests (reutiliza YOBY_INTEGRATION_CACHE si existe).
	sharedCacheHome := prepareSharedCacheHome(t)

	// Serializar los scripts de integración porque varios prueban cambios sobre la
	// referencia fija localhost/yoby/experience:dev (imagen ausente / reconstruida).
	var serialMu sync.Mutex

	t.Run("scripts", func(t *testing.T) {
		testscript.Run(t, testscript.Params{
			Dir: "testdata/integration-open",
			Setup: func(env *testscript.Env) error {
				serialMu.Lock()
				env.Defer(func() { serialMu.Unlock() })

				xdgDir := filepath.Join(env.WorkDir, "xdg")
				homeDir := filepath.Join(env.WorkDir, "home")
				runDir := filepath.Join(env.WorkDir, "run")
				for _, d := range []string{xdgDir, homeDir, runDir} {
					if err := os.MkdirAll(d, 0o700); err != nil {
						return err
					}
				}

				// Directorio corto en /tmp para respetar el límite de 107 bytes de los sockets Unix.
				shortBase, err := os.MkdirTemp("", "yb-io-*")
				if err != nil {
					return err
				}
				env.Defer(func() { _ = os.RemoveAll(shortBase) })
				shortRoot := filepath.Join(shortBase, "r")

				gitCfgPath := filepath.Join(env.WorkDir, "gitconfig")
				gitCfg := "[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"
				if err := os.WriteFile(gitCfgPath, []byte(gitCfg), 0o600); err != nil {
					return err
				}

				isolatedBinDir := filepath.Join(env.WorkDir, "bin")
				pathVal, err := buildIsolatedPath(isolatedBinDir, isolatedPathOpts{
					yobyBin:       binPath,
					extraBinaries: []string{"docker", "bash", "stat", "id", "wc"},
				})
				if err != nil {
					return err
				}

				// Limpiar al terminar cualquier contenedor e imagen derivada vsc-yoby-* creados por este script.
				var trackedWS []string
				var trackedImgs []string
				env.Values["trackedWS"] = &trackedWS
				env.Values["trackedImgs"] = &trackedImgs
				env.Defer(func() {
					for _, ws := range trackedWS {
						cleanupContainersByWorkspace(ws)
					}
					for _, img := range trackedImgs {
						removeDerivedImageRef(img)
					}
				})

				filtered := make([]string, 0, len(env.Vars)+20)
				for _, kv := range env.Vars {
					k, _, _ := strings.Cut(kv, "=")
					switch k {
					case "GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "EMAIL",
						"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR", "HOME",
						"GIT_CONFIG_GLOBAL", "GIT_CONFIG_NOSYSTEM", "PATH":
						continue
					default:
						filtered = append(filtered, kv)
					}
				}

				filtered = append(filtered,
					"PATH="+pathVal,
					"YOBY_ISOLATED_BIN="+isolatedBinDir,
					"HOME="+homeDir,
					"XDG_CONFIG_HOME="+xdgDir,
					"XDG_CACHE_HOME="+sharedCacheHome,
					"XDG_RUNTIME_DIR="+runDir,
					"GIT_CONFIG_GLOBAL="+gitCfgPath,
					"GIT_CONFIG_NOSYSTEM=1",
					"YOBY_TEST_ROOT="+shortRoot,
					"YOBY_MOD_ROOT="+modRoot,
					"YOBY_BUILD_SCRIPT="+buildScript,
					"YOBY_HOST_UID="+strconv.Itoa(os.Getuid()),
					"IT_PROJ="+projName,
					"IT_WS_OPEN="+wsOpen,
					"IT_WS_AJENO="+wsAjeno,
					"IT_WS_CLON="+wsClon,
					"IT_WS_REC="+wsRec,
				)
				env.Vars = filtered
				return nil
			},
			Cmds: map[string]func(ts *testscript.TestScript, neg bool, args []string){
				"exitcode":            cmdExitCode,
				"faketerm":            cmdFakeTerm,
				"trackws":             cmdTrackWS,
				"poisondevcontainer":  cmdPoisonDevcontainer,
				"hideexperience":      cmdHideExperience,
				"restoreexperience":   cmdRestoreExperience,
				"rebuildchangedimage": cmdRebuildChangedImage,
				"checkmounts":         cmdCheckMounts,
				"checkrestart":        cmdCheckRestart,
				"checkhistsize":       cmdCheckHistSize,
				"checkcid":            cmdCheckCID,
				"savecid":             cmdSaveCID,
				"stopws":              cmdStopWS,
				"dexec":               cmdDockerExecWS,
				"dcexec":              cmdDevcontainerExecWS,
				"livehistoryrecreate": cmdLiveHistoryRecreate,
				"waitfile":            cmdWaitFile,
			},
		})
	})

	t.Run("pty_here_and_attach_detach", func(t *testing.T) {
		serialMu.Lock()
		defer serialMu.Unlock()
		runIntegrationOpenHereAndAttachPTY(t, binPath, sharedCacheHome, wsPTY, projName)
	})
}

func randomRunPrefix() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("it%x", time.Now().UnixNano()&0xffffffff)
	}
	return "it" + hex.EncodeToString(b[:])
}

func assertNoConflictingWSContainers(t *testing.T, testWS []string) {
	t.Helper()
	out, err := exec.Command("docker", "ps", "-a",
		"--filter", fmt.Sprintf("label=yoby.owner=%d", os.Getuid()),
		"--format", `{{.ID}} {{.Label "yoby.workspace"}}`,
	).CombinedOutput()
	if err != nil {
		t.Fatalf("comprobar contenedores existentes del usuario falló: %v\n%s", err, out)
	}
	conflicts := findConflictingWorkspaceContainers(string(out), testWS)
	if len(conflicts) > 0 {
		t.Fatalf("existen contenedores del usuario que coinciden con los nombres del test (%s); detente para no tocar workspaces reales", strings.Join(conflicts, ", "))
	}
}

func findConflictingWorkspaceContainers(dockerPSLines string, testWS []string) []string {
	wanted := make(map[string]bool, len(testWS))
	for _, ws := range testWS {
		wanted[ws] = true
	}
	var conflicts []string
	for _, line := range strings.Split(dockerPSLines, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		cid, ws := fields[0], fields[1]
		if wanted[ws] {
			conflicts = append(conflicts, fmt.Sprintf("%s (workspace=%s)", cid, ws))
		}
	}
	return conflicts
}

func prepareSharedCacheHome(t *testing.T) string {
	t.Helper()
	cacheHome := t.TempDir()
	downloadsDir := filepath.Join(cacheHome, "yoby", "downloads")
	if err := os.MkdirAll(downloadsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	if ext := strings.TrimSpace(os.Getenv("YOBY_INTEGRATION_CACHE")); ext != "" {
		if entries, err := os.ReadDir(ext); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				_ = os.Symlink(filepath.Join(ext, e.Name()), filepath.Join(downloadsDir, e.Name()))
			}
		}
	} else {
		// Si ya existen descargas previas en ~/.cache/yoby/downloads, reutilizarlas por symlink
		// para evitar descargar ~50 MB en cada corrida local.
		if home, err := os.UserHomeDir(); err == nil {
			userCache := filepath.Join(home, ".cache", "yoby", "downloads")
			if entries, err := os.ReadDir(userCache); err == nil {
				for _, e := range entries {
					if e.IsDir() {
						continue
					}
					_ = os.Symlink(filepath.Join(userCache, e.Name()), filepath.Join(downloadsDir, e.Name()))
				}
			}
		}
	}
	return cacheHome
}

func cleanupContainersByWorkspace(ws string) {
	out, err := exec.Command("docker", "ps", "-a", "-q",
		"--filter", "label=yoby.workspace="+ws,
		"--filter", fmt.Sprintf("label=yoby.owner=%d", os.Getuid()),
	).Output()
	if err != nil {
		return
	}
	ids := strings.Fields(string(out))
	var derivedImages []string
	for _, id := range ids {
		if img := inspectContainerImageID(id); img != "" {
			derivedImages = append(derivedImages, img)
		}
	}
	for _, id := range ids {
		_ = exec.Command("docker", "rm", "-f", id).Run()
	}
	for _, img := range derivedImages {
		removeDerivedImageRef(img)
	}
}

func inspectContainerImageID(containerID string) string {
	out, err := exec.Command("docker", "inspect", "--format", "{{.Image}}", containerID).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// removeDerivedImageRef borra únicamente tags de imágenes derivadas que empiezan
// con `vsc-yoby-` (nunca borra localhost/yoby/experience:dev ni otras imágenes).
func removeDerivedImageRef(imageID string) {
	if imageID == "" {
		return
	}
	out, err := exec.Command("docker", "image", "inspect", "--format", "{{json .RepoTags}}", imageID).Output()
	if err != nil {
		return
	}
	var tags []string
	if err := json.Unmarshal(bytes.TrimSpace(out), &tags); err != nil {
		return
	}
	for _, tag := range derivedTagsToRemove(tags) {
		_ = exec.Command("docker", "rmi", tag).Run()
	}
}

func derivedTagsToRemove(repoTags []string) []string {
	var removable []string
	for _, tag := range repoTags {
		if strings.HasPrefix(tag, derivedImagePrefix) {
			removable = append(removable, tag)
		}
	}
	return removable
}

func findSingleWSContainer(ts *testscript.TestScript, ws string) string {
	out, err := exec.Command("docker", "ps", "-a", "-q", "--no-trunc",
		"--filter", "label=yoby.workspace="+ws,
		"--filter", fmt.Sprintf("label=yoby.owner=%d", os.Getuid()),
	).CombinedOutput()
	if err != nil {
		ts.Fatalf("docker ps para %s: %v\n%s", ws, err, out)
	}
	ids := strings.Fields(string(out))
	if len(ids) != 1 {
		ts.Fatalf("esperaba exactamente 1 contenedor para %s, obtuvo %d: %v", ws, len(ids), ids)
	}
	return ids[0]
}

func cmdTrackWS(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("uso: trackws <ws>")
	}
	list := ts.Value("trackedWS").(*[]string)
	*list = append(*list, args[0])
}

func cmdPoisonDevcontainer(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("uso: poisondevcontainer <archivo-marca>")
	}
	binDir := ts.Getenv("YOBY_ISOLATED_BIN")
	script := fmt.Sprintf("#!/bin/sh\necho POISONED > %q\nexit 99\n", args[0])
	if err := os.WriteFile(filepath.Join(binDir, "devcontainer"), []byte(script), 0o755); err != nil {
		ts.Fatalf("escribir devcontainer trampa: %v", err)
	}
}

func cmdHideExperience(ts *testscript.TestScript, neg bool, args []string) {
	if neg {
		ts.Fatalf("hideexperience no admite negación")
	}
	const backupTag = "localhost/yoby/experience:test-backup"
	if out, err := exec.Command("docker", "tag", integrationExperienceRef, backupTag).CombinedOutput(); err != nil {
		ts.Fatalf("docker tag backup: %v\n%s", err, out)
	}
	ts.Defer(func() {
		if exec.Command("docker", "image", "inspect", integrationExperienceRef).Run() != nil {
			_ = exec.Command("docker", "tag", backupTag, integrationExperienceRef).Run()
		}
		_ = exec.Command("docker", "rmi", backupTag).Run()
	})
	if out, err := exec.Command("docker", "rmi", integrationExperienceRef).CombinedOutput(); err != nil {
		ts.Fatalf("docker rmi experiencia: %v\n%s", err, out)
	}
}

func cmdRestoreExperience(ts *testscript.TestScript, neg bool, args []string) {
	if neg {
		ts.Fatalf("restoreexperience no admite negación")
	}
	buildScript := ts.Getenv("YOBY_BUILD_SCRIPT")
	if out, err := exec.Command(buildScript).CombinedOutput(); err != nil {
		ts.Fatalf("experience/build.sh falló: %v\n%s", err, out)
	}
}

func cmdRebuildChangedImage(ts *testscript.TestScript, neg bool, args []string) {
	if neg {
		ts.Fatalf("rebuildchangedimage no admite negación")
	}
	// Construir una variante en el mismo tag localhost/yoby/experience:dev modificando
	// una copia de las fuentes de experience/, y restaurar la imagen original al terminar.
	modRoot := ts.Getenv("YOBY_MOD_ROOT")
	buildScript := ts.Getenv("YOBY_BUILD_SCRIPT")
	ts.Defer(func() {
		_ = exec.Command(buildScript).Run()
	})

	ctxCopy := filepath.Join(ts.Getenv("WORK"), "exp-changed")
	if err := os.MkdirAll(filepath.Join(ctxCopy, "zellij"), 0o755); err != nil {
		ts.Fatalf("mkdir ctxCopy: %v", err)
	}
	dfBytes, err := os.ReadFile(filepath.Join(modRoot, "experience", "Dockerfile"))
	if err != nil {
		ts.Fatalf("leer Dockerfile: %v", err)
	}
	cfgBytes, err := os.ReadFile(filepath.Join(modRoot, "experience", "zellij", "config.kdl"))
	if err != nil {
		ts.Fatalf("leer config.kdl: %v", err)
	}
	changedDF := string(dfBytes) + "\nLABEL yoby.test.rebuilt=\"1\"\n"
	if err := os.WriteFile(filepath.Join(ctxCopy, "Dockerfile"), []byte(changedDF), 0o644); err != nil {
		ts.Fatalf("escribir Dockerfile modificado: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ctxCopy, "zellij", "config.kdl"), cfgBytes, 0o644); err != nil {
		ts.Fatalf("escribir config.kdl: %v", err)
	}
	if out, err := exec.Command("docker", "build", "-t", integrationExperienceRef, ctxCopy).CombinedOutput(); err != nil {
		ts.Fatalf("docker build imagen modificada falló: %v\n%s", err, out)
	}
}

func cmdCheckMounts(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("uso: checkmounts <ws>")
	}
	ws := args[0]
	cid := findSingleWSContainer(ts, ws)
	out, err := exec.Command("docker", "inspect", "--format", "{{json .Mounts}}", cid).CombinedOutput()
	if err != nil {
		ts.Fatalf("docker inspect mounts: %v\n%s", err, out)
	}
	var mounts []struct {
		Type        string `json:"Type"`
		Source      string `json:"Source"`
		Destination string `json:"Destination"`
	}
	if err := json.Unmarshal(out, &mounts); err != nil {
		ts.Fatalf("parsear mounts: %v (%s)", err, string(out))
	}
	want := map[string]bool{
		"/workspace/repositories": true,
		"/workspace/inbox":        true,
		"/workspace/sandbox":      true,
		"/persistent/state":       true,
		"/run/yoby/agent":         true,
	}
	if len(mounts) != len(want) {
		ts.Fatalf("esperaba exactamente %d montajes, obtuvo %d: %+v", len(want), len(mounts), mounts)
	}
	for _, m := range mounts {
		if m.Type != "bind" {
			ts.Fatalf("montaje %s tiene tipo %q, esperaba bind", m.Destination, m.Type)
		}
		if !want[m.Destination] {
			ts.Fatalf("montaje inesperado: %+v", m)
		}
		delete(want, m.Destination)
	}
	if len(want) != 0 {
		ts.Fatalf("faltan montajes esperados: %v", want)
	}
}

func cmdCheckRestart(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("uso: checkrestart <ws>")
	}
	cid := findSingleWSContainer(ts, args[0])
	out, err := exec.Command("docker", "inspect", "--format", "{{.HostConfig.RestartPolicy.Name}}", cid).CombinedOutput()
	if err != nil {
		ts.Fatalf("docker inspect restart: %v\n%s", err, out)
	}
	policy := strings.TrimSpace(string(out))
	if policy != "" && policy != "no" {
		ts.Fatalf("política de reinicio = %q, esperaba vacío o \"no\"", policy)
	}
}

func cmdCheckHistSize(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 3 {
		ts.Fatalf("uso: checkhistsize <ws> <want-histsize> <want-histfilesize>")
	}
	cid := findSingleWSContainer(ts, args[0])
	cmd := exec.Command("docker", "exec", "-i", "-u", "yoby", cid, "bash", "-i")
	cmd.Stdin = strings.NewReader("echo \"HISTSIZE=$HISTSIZE HISTFILESIZE=$HISTFILESIZE\"\nexit\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		ts.Fatalf("leer HISTSIZE/HISTFILESIZE en bash -i: %v\n%s", err, out)
	}
	want := fmt.Sprintf("HISTSIZE=%s HISTFILESIZE=%s", args[1], args[2])
	if !strings.Contains(string(out), want) {
		ts.Fatalf("bash -i no informó %q:\n%s", want, string(out))
	}
}

func cmdSaveCID(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 2 {
		ts.Fatalf("uso: savecid <ws> <archivo>")
	}
	cid := findSingleWSContainer(ts, args[0])
	if img := inspectContainerImageID(cid); img != "" {
		list := ts.Value("trackedImgs").(*[]string)
		*list = append(*list, img)
	}
	if err := os.WriteFile(ts.MkAbs(args[1]), []byte(cid+"\n"), 0o644); err != nil {
		ts.Fatalf("guardar cid: %v", err)
	}
}

func cmdCheckCID(ts *testscript.TestScript, neg bool, args []string) {
	if len(args) != 2 {
		ts.Fatalf("uso: [!] checkcid <ws> <archivo>")
	}
	cid := findSingleWSContainer(ts, args[0])
	wantBytes, err := os.ReadFile(ts.MkAbs(args[1]))
	if err != nil {
		ts.Fatalf("leer cid guardado: %v", err)
	}
	want := strings.TrimSpace(string(wantBytes))
	same := cid == want
	if !neg && !same {
		ts.Fatalf("containerId = %q, esperaba el mismo %q", cid, want)
	}
	if neg && same {
		ts.Fatalf("containerId no cambió (%q), esperaba un contenedor nuevo", cid)
	}
}

func cmdStopWS(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("uso: stopws <ws>")
	}
	cid := findSingleWSContainer(ts, args[0])
	if out, err := exec.Command("docker", "stop", cid).CombinedOutput(); err != nil {
		ts.Fatalf("docker stop %s: %v\n%s", cid, err, out)
	}
}

func cmdDockerExecWS(ts *testscript.TestScript, neg bool, args []string) {
	if len(args) < 2 {
		ts.Fatalf("uso: dexec <ws> <cmd> [args...]")
	}
	cid := findSingleWSContainer(ts, args[0])
	dockerArgs := append([]string{"exec", "-u", "yoby", cid}, args[1:]...)
	err := ts.Exec("docker", dockerArgs...)
	if neg {
		if err == nil {
			ts.Fatalf("esperaba fallo de docker %v", dockerArgs)
		}
		return
	}
	if err != nil {
		ts.Fatalf("docker %v falló: %v", dockerArgs, err)
	}
}

func cmdDevcontainerExecWS(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) < 3 {
		ts.Fatalf("uso: dcexec <ws> <project> <cmd> [args...]")
	}
	ws := args[0]
	proj := args[1]
	root := ts.Getenv("YOBY_TEST_ROOT")
	rtDir := filepath.Join(root, "user", "runtime")

	nodeMatches, _ := filepath.Glob(filepath.Join(rtDir, "node-*", "bin", "node"))
	cliMatches, _ := filepath.Glob(filepath.Join(rtDir, "devcontainer-cli-*", "package", "devcontainer.js"))
	if len(nodeMatches) == 0 || len(cliMatches) == 0 {
		ts.Fatalf("no se encontró runtime instalado en %s", rtDir)
	}
	wsDir := filepath.Join(root, "workspaces", ws)
	dcArgs := []string{
		cliMatches[0],
		"exec",
		"--workspace-folder", filepath.Join(wsDir, ".yoby"),
		"--override-config", filepath.Join(wsDir, ".yoby", "devcontainer.json"),
		"--id-label", "yoby.workspace=" + ws,
		"--id-label", "yoby.project=" + proj,
		"--id-label", "yoby.owner=" + ts.Getenv("YOBY_HOST_UID"),
	}
	dcArgs = append(dcArgs, args[2:]...)
	if err := ts.Exec(nodeMatches[0], dcArgs...); err != nil {
		ts.Fatalf("devcontainer exec falló: %v", err)
	}
}

// cmdLiveHistoryRecreate ejecuta una bash interactiva viva dentro del contenedor,
// le envía un comando único sin cerrarla y, mientras sigue abierta, ejecuta
// `yoby open <ws> --recreate --json`, comprobando después que el comando sobrevivió
// en el historial del contenedor nuevo.
func cmdLiveHistoryRecreate(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 2 {
		ts.Fatalf("uso: livehistoryrecreate <ws> <comando-marca>")
	}
	ws := args[0]
	marker := args[1]
	cid := findSingleWSContainer(ts, ws)

	bashCmd := exec.Command("docker", "exec", "-i", "-u", "yoby", cid, "bash", "-i")
	stdin, err := bashCmd.StdinPipe()
	if err != nil {
		ts.Fatalf("StdinPipe: %v", err)
	}
	var outBuf bytes.Buffer
	bashCmd.Stdout = &outBuf
	bashCmd.Stderr = &outBuf
	if err := bashCmd.Start(); err != nil {
		ts.Fatalf("iniciar bash -i: %v", err)
	}
	defer func() {
		_ = stdin.Close()
		if bashCmd.Process != nil {
			_ = bashCmd.Process.Kill()
		}
		_ = bashCmd.Wait()
	}()

	// Enviar el comando marca a la shell viva sin cerrarla (queda esperando más entrada).
	if _, err := io.WriteString(stdin, "echo "+marker+"\n"); err != nil {
		ts.Fatalf("escribir comando en bash -i: %v", err)
	}
	// Esperar a que PROMPT_COMMAND='history -a' haya volcado el comando en state/bash_history.
	histPath := filepath.Join(ts.Getenv("YOBY_TEST_ROOT"), "workspaces", ws, "state", "bash_history")
	deadline := time.Now().Add(5 * time.Second)
	flushed := false
	for time.Now().Before(deadline) {
		if data, readErr := os.ReadFile(histPath); readErr == nil && strings.Contains(string(data), marker) {
			flushed = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !flushed {
		ts.Fatalf("el comando %q no llegó a %s antes de recrear (salida bash: %s)", marker, histPath, outBuf.String())
	}

	// Sin cerrar bash -i, recrear el contenedor.
	if err := ts.Exec("yoby", "open", ws, "--recreate", "--json"); err != nil {
		ts.Fatalf("yoby open --recreate falló mientras bash -i seguía viva: %v", err)
	}

	// Comprobar en el contenedor nuevo que el comando aparece en el historial de la shell.
	newCID := findSingleWSContainer(ts, ws)
	if newCID == cid {
		ts.Fatalf("esperaba contenedor nuevo tras --recreate, sigue siendo %s", cid)
	}
	// En bash, `-c` no carga HISTFILE aunque se pase `-i`; alimentamos `history` por stdin a `bash -i`.
	histCmd := exec.Command("docker", "exec", "-i", "-u", "yoby", newCID, "bash", "-i")
	histCmd.Stdin = strings.NewReader("history\nexit\n")
	histOut, err := histCmd.CombinedOutput()
	if err != nil {
		ts.Fatalf("leer history en contenedor nuevo: %v\n%s", err, histOut)
	}
	if !strings.Contains(string(histOut), marker) {
		ts.Fatalf("el historial del contenedor nuevo no contiene %q:\n%s", marker, string(histOut))
	}
}

func cmdWaitFile(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("uso: waitfile <ruta>")
	}
	path := ts.MkAbs(args[0])
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if info, err := os.Stat(path); err == nil && info.Size() > 0 {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	ts.Fatalf("timeout esperando contenido en %s", path)
}

// runIntegrationOpenHereAndAttachPTY prueba los escenarios "Sin terminal gráfica"
// y "Desconectarse" bajo un PTY real de Linux, sin kitty ni ghostty en el PATH aislado,
// desconectando con Ctrl+o d (\x0fd) y comprobando que la sesión sigue viva en zellij list-sessions.
func runIntegrationOpenHereAndAttachPTY(t *testing.T, binPath, sharedCacheHome, wsName, projName string) {
	t.Helper()

	workDir := t.TempDir()
	xdgDir := filepath.Join(workDir, "xdg")
	homeDir := filepath.Join(workDir, "home")
	runDir := filepath.Join(workDir, "run")
	for _, d := range []string{xdgDir, homeDir, runDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	shortBase, err := os.MkdirTemp("", "yb-pty-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortBase) })
	shortRoot := filepath.Join(shortBase, "r")

	gitCfgPath := filepath.Join(workDir, "gitconfig")
	gitCfg := "[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"
	if err := os.WriteFile(gitCfgPath, []byte(gitCfg), 0o600); err != nil {
		t.Fatal(err)
	}

	// PATH aislado SIN kitty ni ghostty (solo binarios permitidos + docker + yoby).
	isolatedBinDir := filepath.Join(workDir, "bin")
	pathVal, err := buildIsolatedPath(isolatedBinDir, isolatedPathOpts{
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
		"XDG_CACHE_HOME=" + sharedCacheHome,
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

	t.Cleanup(func() { cleanupContainersByWorkspace(wsName) })

	runYoby("init")
	runYoby("identity", "add", "cliente")
	runYoby("project", "create", projName, "--identity", "cliente")
	runYoby("target", "add", "laptop", "--this-machine", "--root", shortRoot)
	wsFile := filepath.Join(xdgDir, "yoby", "catalog", "workspaces", wsName+".toml")
	wsBody := fmt.Sprintf("id = %q\nproject = %q\ntarget = \"laptop\"\nidentity = \"cliente\"\n", wsName, projName)
	if err := os.WriteFile(wsFile, []byte(wsBody), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Escenario "Sin terminal gráfica": `yoby open <ws> --here` bajo PTY,
	// sin kitty ni ghostty en PATH aislado; desconectar con Ctrl+o + d (\x0fd).
	runPTYDetach(t, binPath, []string{"open", wsName, "--here"}, baseEnv)

	cidOut, err := exec.Command("docker", "ps", "-a", "-q", "--no-trunc",
		"--filter", "label=yoby.workspace="+wsName,
		"--filter", fmt.Sprintf("label=yoby.owner=%d", os.Getuid()),
	).Output()
	if err != nil {
		t.Fatalf("docker ps: %v", err)
	}
	cid := strings.TrimSpace(string(cidOut))
	if cid == "" {
		t.Fatal("el contenedor no quedó creado/en marcha tras yoby open --here")
	}

	// Comprobar que la sesión de zellij sigue viva tras desconectar.
	sessOut, err := exec.Command("docker", "exec", "-u", "yoby", cid, "zellij", "list-sessions", "--no-formatting").CombinedOutput()
	if err != nil || !strings.Contains(string(sessOut), wsName) {
		t.Fatalf("tras desconectar de --here, zellij list-sessions debía mostrar %q: err=%v out=%q", wsName, err, string(sessOut))
	}

	// 2. Escenario "Desconectarse" en `yoby attach <ws>`: reconectar y volver a desconectar con \x0fd.
	runPTYDetach(t, binPath, []string{"attach", wsName}, baseEnv)

	sessOut2, err := exec.Command("docker", "exec", "-u", "yoby", cid, "zellij", "list-sessions", "--no-formatting").CombinedOutput()
	if err != nil || !strings.Contains(string(sessOut2), wsName) {
		t.Fatalf("tras desconectar de attach, zellij list-sessions debía seguir mostrando %q: err=%v out=%q", wsName, err, string(sessOut2))
	}

	// Limpieza explícita de la sesión con kill-session.
	_ = exec.Command("docker", "exec", "-u", "yoby", cid, "zellij", "kill-session", wsName).Run()
}

func openLinuxPTY(t *testing.T) (master, slave *os.File) {
	t.Helper()
	ptmx, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("abrir /dev/ptmx: %v", err)
	}
	var unlock int32
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); errno != 0 {
		_ = ptmx.Close()
		t.Fatalf("TIOCSPTLCK: %v", errno)
	}
	var ptn uint32
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), syscall.TIOCGPTN, uintptr(unsafe.Pointer(&ptn))); errno != 0 {
		_ = ptmx.Close()
		t.Fatalf("TIOCGPTN: %v", errno)
	}
	ptsPath := fmt.Sprintf("/dev/pts/%d", ptn)
	pts, err := os.OpenFile(ptsPath, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		_ = ptmx.Close()
		t.Fatalf("abrir %s: %v", ptsPath, err)
	}
	// Fijar tamaño de ventana estándar (24x80) para zellij.
	ws := struct {
		Row    uint16
		Col    uint16
		Xpixel uint16
		Ypixel uint16
	}{Row: 24, Col: 80}
	_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), syscall.TIOCSWINSZ, uintptr(unsafe.Pointer(&ws)))
	return ptmx, pts
}

func runPTYDetach(t *testing.T, bin string, args []string, env []string) {
	t.Helper()
	master, slave := openLinuxPTY(t)
	defer func() { _ = master.Close() }()

	cmd := exec.Command(bin, args...)
	cmd.Env = env
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
	}

	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		t.Fatalf("iniciar %v bajo PTY: %v", args, err)
	}
	_ = slave.Close()

	// Leer continuamente del maestro del PTY para que zellij no se bloquee al pintar la TUI.
	var mu sync.Mutex
	var captured bytes.Buffer
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 4096)
		for {
			n, err := master.Read(buf)
			if n > 0 {
				mu.Lock()
				captured.Write(buf[:n])
				mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	// Esperar a que zellij y la shell del panel hayan terminado de arrancar.
	started := false
	startDeadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(startDeadline) {
		select {
		case err := <-waitCh:
			mu.Lock()
			out := captured.String()
			mu.Unlock()
			t.Fatalf("comando %v terminó prematuramente antes de enviar detach: err=%v\nsalida:\n%s", args, err, out)
		default:
		}
		mu.Lock()
		snap := captured.String()
		mu.Unlock()
		if strings.Contains(snap, "Zellij (") && strings.Contains(snap, "yoby@") {
			started = true
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !started {
		_ = cmd.Process.Kill()
		mu.Lock()
		out := captured.String()
		mu.Unlock()
		t.Fatalf("timeout esperando el arranque de zellij en %v antes de enviar detach\nsalida:\n%s", args, out)
	}

	// Dar un margen breve a que zellij quede leyendo teclas, luego enviar Ctrl+o y 'd'.
	time.Sleep(800 * time.Millisecond)
	if _, err := master.Write([]byte{0x0f}); err != nil {
		t.Fatalf("escribir Ctrl+o al PTY: %v", err)
	}
	time.Sleep(350 * time.Millisecond)
	if _, err := master.Write([]byte("d")); err != nil {
		t.Fatalf("escribir 'd' al PTY: %v", err)
	}

	select {
	case err := <-waitCh:
		if err != nil {
			mu.Lock()
			out := captured.String()
			mu.Unlock()
			t.Fatalf("comando %v debía terminar con código 0 al desconectarse, obtuvo: %v\nsalida:\n%s", args, err, out)
		}
	case <-time.After(15 * time.Second):
		_ = cmd.Process.Kill()
		mu.Lock()
		out := captured.String()
		mu.Unlock()
		t.Fatalf("timeout esperando a que %v terminara tras enviar detach (\\x0fd)\nsalida:\n%s", args, out)
	}
	_ = master.Close()
	<-readDone
}

func TestIntegrationGuardsAndDerivedImageFilter(t *testing.T) {
	t.Run("guarda detecta colisión con contenedores del usuario y acepta nombres distintos", func(t *testing.T) {
		ps := "aaa111 api-fix\nbbb222 itdeadbeef-fix\n"
		conflicts := findConflictingWorkspaceContainers(ps, []string{"itdeadbeef-fix", "itdeadbeef-rec"})
		if len(conflicts) != 1 || !strings.Contains(conflicts[0], "itdeadbeef-fix") {
			t.Fatalf("conflictos = %v, esperaba coincidencia con itdeadbeef-fix", conflicts)
		}
		none := findConflictingWorkspaceContainers(ps, []string{"it11223344-fix"})
		if len(none) != 0 {
			t.Fatalf("no debía reportar conflictos, obtuvo %v", none)
		}
	})

	t.Run("filtro de imágenes derivadas solo selecciona vsc-yoby-* y nunca la experiencia", func(t *testing.T) {
		got := derivedTagsToRemove([]string{
			"localhost/yoby/experience:dev",
			"vsc-yoby-123456-uid:latest",
			"debian:trixie-slim",
		})
		if len(got) != 1 || got[0] != "vsc-yoby-123456-uid:latest" {
			t.Fatalf("derivedTagsToRemove = %v, esperaba solo vsc-yoby-123456-uid:latest", got)
		}
	})
}
