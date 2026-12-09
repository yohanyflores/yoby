package cli_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/yohanyflores/yoby/internal/agent"
	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

const integrationExperienceRef = "localhost/yoby/experience:dev"
const integrationExperienceLock = "/tmp/yoby-integration-dev.lock"

// integrationMinTempBytes es el espacio libre que pide la suite en TMPDIR: los
// cinco agentes, su Node, el Node 18 de un proyecto, una actualización y la
// instalación con otro UID ocupan unos 4 GB.
const integrationMinTempBytes = 5 << 30

// requireIntegrationTempSpace falla antes de construir nada si TMPDIR no tiene
// espacio para la suite. Un /tmp en tmpfs de 8 GB se llena a mitad de
// agentes.txtar con "No space left on device"; se corre con TMPDIR=/var/tmp,
// una ruta corta en disco (los sockets necesitan rutas de 108 bytes o menos).
func requireIntegrationTempSpace(t *testing.T) {
	t.Helper()
	dir := os.TempDir()
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		t.Fatalf("no se pudo medir el espacio libre de %s: %v", dir, err)
	}
	if free := uint64(st.Bavail) * uint64(st.Bsize); free < integrationMinTempBytes {
		t.Fatalf("%s tiene %.1f GB libres y la integración necesita unos %d GB; córrela con TMPDIR=/var/tmp u otra carpeta corta en disco",
			dir, float64(free)/(1<<30), integrationMinTempBytes>>30)
	}
}

// TestIntegrationOpen prueba de punta a punta `yoby open` y `yoby attach` contra
// Docker real.
//
// AVISO (I1): esta suite reconstruye y reetiqueta temporalmente la imagen local
// `localhost/yoby/experience:dev` en el daemon de Docker del host. Usa nombres
// únicos por ejecución (`it<aleatorio>-*`) para workspace y proyecto, comprueba
// antes de empezar que no chocan con contenedores existentes del usuario y, al
// terminar, quita sus proyectos de compose (contenedores y red) y comprueba que
// no quedó nada.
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

	requireIntegrationTempSpace(t)

	runPrefix := randomRunPrefix()
	projName := runPrefix + "-api"
	wsOpen := runPrefix + "-fix"
	wsAjeno := runPrefix + "-ajeno"
	wsClon := runPrefix + "-clon"
	wsRec := runPrefix + "-rec"
	wsPTY := runPrefix + "-pty"
	wsCapas := runPrefix + "-capas"
	wsCapas2 := runPrefix + "-capas2"
	wsExp := runPrefix + "-exp"
	wsUpgrade := runPrefix + "-upgrade"
	wsStay := runPrefix + "-stay"
	wsAgentes := runPrefix + "-agentes"
	wsImport := runPrefix + "-import"
	allTestWS := []string{wsOpen, wsAjeno, wsClon, wsRec, wsPTY, wsCapas, wsCapas2, wsExp, wsUpgrade, wsStay, wsAgentes, wsImport}

	// Guarda previa (I1): fallar antes de crear nada si ya existe algún contenedor
	// del usuario actual con uno de los nombres de workspace del test.
	assertNoConflictingWSContainers(t, allTestWS)

	modRoot := findModuleRoot(t)
	buildScript := filepath.Join(modRoot, "experience", "build.sh")
	preserveIntegrationExperience(t, runPrefix)
	t.Cleanup(func() {
		out, err := exec.Command("docker", "image", "ls", "--no-trunc", "--format", "{{.ID}}",
			"--filter", "label=yoby.test.rebuilt="+runPrefix).CombinedOutput()
		if err != nil {
			t.Errorf("buscar las variantes de experiencia de la prueba: %v\n%s", err, out)
			return
		}
		for _, id := range strings.Fields(string(out)) {
			if out, err := exec.Command("docker", "image", "rm", "--no-prune", id).CombinedOutput(); err != nil {
				t.Errorf("quitar la variante de experiencia %s: %v\n%s", id, err, out)
			}
		}
	})

	// Construir la imagen de experiencia una vez al inicio.
	if out, err := exec.Command(buildScript).CombinedOutput(); err != nil {
		t.Fatalf("experience/build.sh falló: %v\n%s", err, out)
	}
	// Reconstruir sin cambios conserva el ID de la imagen.
	firstID := imageID(t, integrationExperienceRef)
	if out, err := exec.Command(buildScript).CombinedOutput(); err != nil {
		t.Fatalf("experience/build.sh falló al reconstruir: %v\n%s", err, out)
	}
	if again := imageID(t, integrationExperienceRef); again != firstID {
		t.Fatalf("reconstruir la imagen sin cambios cambió su ID: %s → %s", firstID, again)
	}

	binDir := t.TempDir()
	binPath := filepath.Join(binDir, "yoby")
	buildCmd := exec.Command("go", "build", "-o", binPath, "./cmd/yoby")
	buildCmd.Dir = modRoot
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("falló la compilación del binario yoby: %v\n%s", err, out)
	}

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
				cacheDir := filepath.Join(env.WorkDir, "cache")
				for _, d := range []string{xdgDir, homeDir, runDir, cacheDir} {
					if err := os.MkdirAll(d, 0o700); err != nil {
						return err
					}
				}
				if err := writeLocalExperienceChannel(xdgDir); err != nil {
					return err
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
					extraBinaries: []string{"docker", "bash", "stat", "id", "wc", "readlink"},
				})
				if err != nil {
					return err
				}

				// Limpiar al terminar los workspaces de este script.
				var trackedWS []string
				env.Values["trackedWS"] = &trackedWS
				var variantBase string
				env.Values["variantBase"] = &variantBase
				env.Defer(func() {
					for _, ws := range trackedWS {
						cleanupWorkspace(ws)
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
					"XDG_CACHE_HOME="+cacheDir,
					"XDG_RUNTIME_DIR="+runDir,
					"GIT_CONFIG_GLOBAL="+gitCfgPath,
					"GIT_CONFIG_NOSYSTEM=1",
					"YOBY_TEST_ROOT="+shortRoot,
					"YOBY_MOD_ROOT="+modRoot,
					"YOBY_BUILD_SCRIPT="+buildScript,
					"IT_RUN_PREFIX="+runPrefix,
					"YOBY_HOST_UID="+strconv.Itoa(os.Getuid()),
					"IT_PROJ="+projName,
					"IT_WS_OPEN="+wsOpen,
					"IT_WS_AJENO="+wsAjeno,
					"IT_WS_CLON="+wsClon,
					"IT_WS_REC="+wsRec,
					"IT_WS_CAPAS="+wsCapas,
					"IT_WS_CAPAS2="+wsCapas2,
					"IT_WS_EXP="+wsExp,
					"IT_WS_UPGRADE="+wsUpgrade,
					"IT_WS_STAY="+wsStay,
					"IT_WS_AGENTES="+wsAgentes,
					"IT_WS_IMPORT="+wsImport,
				)
				env.Vars = filtered
				return nil
			},
			Cmds: map[string]func(ts *testscript.TestScript, neg bool, args []string){
				"exitcode":            cmdExitCode,
				"faketerm":            cmdFakeTerm,
				"trackws":             cmdTrackWS,
				"hideexperience":      cmdHideExperience,
				"restoreexperience":   cmdRestoreExperience,
				"rebuildchangedimage": cmdRebuildChangedImage,
				"experiencevariant":   cmdExperienceVariant,
				"legacyworkspace":     cmdLegacyWorkspace,
				"checkworkspaceimage": cmdCheckWorkspaceImage,
				"checkmounts":         cmdCheckMounts,
				"checkrestart":        cmdCheckRestart,
				"checkhistsize":       cmdCheckHistSize,
				"checkcid":            cmdCheckCID,
				"savecid":             cmdSaveCID,
				"stopws":              cmdStopWS,
				"dexec":               cmdDockerExecWS,
				"dexecw":              cmdDockerExecWSIn,
				"livehistoryrecreate": cmdLiveHistoryRecreate,
				"waitfile":            cmdWaitFile,
				"saveimages":          cmdSaveImages,
				"checkimages":         cmdCheckImages,
				"checkproject":        cmdCheckProject,
				"checkservices":       cmdCheckServices,
				"installas":           cmdInstallAs,
			},
		})
	})

	t.Run("pty_here_and_attach_detach", func(t *testing.T) {
		serialMu.Lock()
		defer serialMu.Unlock()
		runIntegrationOpenHereAndAttachPTY(t, binPath, wsPTY, projName)
	})

	// t.Run espera a los scripts paralelos y a sus limpiezas: no debe quedar
	// nada del test en Docker.
	assertNoLeftovers(t, allTestWS)
}

// preserveIntegrationExperience guarda :dev antes de que la suite la mueva.
// Las limpiezas de testing corren en orden inverso: restaura antes de soltar el
// candado, también si un subtest o la primera construcción fallan.
func preserveIntegrationExperience(t *testing.T, runPrefix string) {
	t.Helper()
	fd, err := syscall.Open(integrationExperienceLock, syscall.O_CREAT|syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		t.Fatalf("abrir el candado de integración: %v", err)
	}
	t.Cleanup(func() { _ = syscall.Close(fd) })
	for {
		err = syscall.Flock(fd, syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		t.Fatalf("tomar el candado de integración: %v", err)
	}

	ctx := context.Background()
	original, err := local.DockerInspectImageID(ctx, integrationExperienceRef)
	if errors.Is(err, local.ErrDockerImageMissing) {
		t.Cleanup(func() {
			_, err := local.DockerInspectImageID(ctx, integrationExperienceRef)
			switch {
			case errors.Is(err, local.ErrDockerImageMissing):
			case err != nil:
				t.Errorf("comprobar la etiqueta :dev tras la suite: %v", err)
			default:
				if out, err := exec.Command("docker", "image", "rm", "--no-prune", integrationExperienceRef).CombinedOutput(); err != nil {
					t.Errorf("quitar la etiqueta :dev creada por la suite: %v\n%s", err, out)
				}
			}
		})
		return
	}
	if err != nil {
		t.Fatalf("guardar el ID original de :dev: %v", err)
	}
	backup := "localhost/yoby/experience:" + runPrefix + "-original"
	if out, err := exec.Command("docker", "tag", original, backup).CombinedOutput(); err != nil {
		t.Fatalf("guardar la imagen original con %s: %v\n%s", backup, err, out)
	}
	t.Cleanup(func() {
		if out, err := exec.Command("docker", "tag", backup, integrationExperienceRef).CombinedOutput(); err != nil {
			t.Errorf("restaurar :dev desde %s: %v\n%s", backup, err, out)
			return
		}
		if restored, err := local.DockerInspectImageID(ctx, integrationExperienceRef); err != nil || restored != original {
			t.Errorf("la etiqueta :dev quedó en %q, se esperaba %q: %v", restored, original, err)
			return
		}
		if out, err := exec.Command("docker", "image", "rm", "--no-prune", backup).CombinedOutput(); err != nil {
			t.Errorf("quitar la etiqueta temporal %s: %v\n%s", backup, err, out)
		}
	})
}

// composeProject es el nombre del proyecto de compose de un workspace del test
// (`yoby-<UID>-<ws>`, ADR-0013).
func composeProject(ws string) string {
	return fmt.Sprintf("yoby-%d-%s", os.Getuid(), ws)
}

// assertNoLeftovers comprueba que no quedaron contenedores de los workspaces
// del test ni redes de sus proyectos.
func assertNoLeftovers(t *testing.T, testWS []string) {
	t.Helper()
	for _, ws := range testWS {
		out, err := exec.Command("docker", "ps", "-a", "-q", "--filter", "label=yoby.workspace="+ws).Output()
		if err != nil {
			t.Errorf("docker ps para %s: %v", ws, err)
		} else if ids := strings.Fields(string(out)); len(ids) > 0 {
			t.Errorf("quedaron contenedores del workspace %s: %v", ws, ids)
		}
		out, err = exec.Command("docker", "network", "ls", "-q", "--filter", "label=com.docker.compose.project="+composeProject(ws)).Output()
		if err != nil {
			t.Errorf("docker network ls para %s: %v", ws, err)
		} else if ids := strings.Fields(string(out)); len(ids) > 0 {
			t.Errorf("quedaron redes del proyecto %s: %v", composeProject(ws), ids)
		}
	}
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

// cleanupWorkspace quita el proyecto de compose de un workspace del test (sus
// contenedores y su red) y, por si acaso, cualquier otro contenedor del usuario
// con la etiqueta del workspace.
func cleanupWorkspace(ws string) {
	_ = exec.Command("docker", "compose", "-p", composeProject(ws), "down", "--remove-orphans", "--timeout", "1").Run()
	out, err := exec.Command("docker", "ps", "-a", "-q",
		"--filter", "label=yoby.workspace="+ws,
		"--filter", fmt.Sprintf("label=yoby.owner=%d", os.Getuid()),
	).Output()
	if err != nil {
		return
	}
	for _, id := range strings.Fields(string(out)) {
		_ = exec.Command("docker", "rm", "-f", id).Run()
	}
	_ = exec.Command("docker", "network", "rm", composeProject(ws)+"_default").Run()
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

func cmdHideExperience(ts *testscript.TestScript, neg bool, args []string) {
	if neg {
		ts.Fatalf("hideexperience no admite negación")
	}
	backupTag := "localhost/yoby/experience:" + ts.Getenv("IT_RUN_PREFIX") + "-hidden"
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

	// Copiar todo el contexto de la experiencia (Dockerfile, entrypoint y
	// configuración de zellij) y cambiar solo el Dockerfile.
	ctxCopy := filepath.Join(ts.Getenv("WORK"), "exp-changed")
	if out, err := exec.Command("cp", "-r", filepath.Join(modRoot, "experience"), ctxCopy).CombinedOutput(); err != nil {
		ts.Fatalf("copiar experience/: %v\n%s", err, out)
	}
	dfPath := filepath.Join(ctxCopy, "Dockerfile")
	dfBytes, err := os.ReadFile(dfPath)
	if err != nil {
		ts.Fatalf("leer Dockerfile: %v", err)
	}
	changedDF := string(dfBytes) + "\nLABEL yoby.test.rebuilt=" + strconv.Quote(ts.Getenv("IT_RUN_PREFIX")) + "\n"
	if err := os.WriteFile(dfPath, []byte(changedDF), 0o644); err != nil {
		ts.Fatalf("escribir Dockerfile modificado: %v", err)
	}
	if out, err := exec.Command("docker", "build", "--provenance=false", "-t", integrationExperienceRef, ctxCopy).CombinedOutput(); err != nil {
		ts.Fatalf("docker build imagen modificada falló: %v\n%s", err, out)
	}
}

// cmdLegacyWorkspace recrea un workspace de la prueba con la referencia y el
// hash que escribía yoby antes del registro de experiencias.
func cmdLegacyWorkspace(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("uso: legacyworkspace <ws>")
	}
	ws := args[0]
	dir := filepath.Join(ts.Getenv("YOBY_TEST_ROOT"), "workspaces", ws, ".yoby")
	path := filepath.Join(dir, "compose.json")
	data, err := os.ReadFile(path)
	if err != nil {
		ts.Fatalf("leer compose.json: %v", err)
	}
	imageField := regexp.MustCompile(`"image": "[^"]+"`)
	hashField := regexp.MustCompile(`"yoby.config": "[0-9a-f]{64}"`)
	if len(imageField.FindAll(data, -1)) != 1 || len(hashField.FindAll(data, -1)) != 1 {
		ts.Fatalf("no se encontró una sola referencia de imagen y un solo hash en %s", path)
	}
	data = imageField.ReplaceAll(data, []byte(`"image": "`+integrationExperienceRef+`"`))
	unlabeled := bytes.Replace(data, append(bytes.Clone(hashField.Find(data)), ','), nil, 1)
	var compact bytes.Buffer
	if err := json.Compact(&compact, unlabeled); err != nil {
		ts.Fatalf("serializar la configuración anterior: %v", err)
	}
	legacy := sha256.Sum256(compact.Bytes())
	data = hashField.ReplaceAll(data, []byte(fmt.Sprintf(`"yoby.config": "%x"`, legacy)))
	if err := os.WriteFile(path, data, 0o644); err != nil {
		ts.Fatalf("escribir la configuración anterior: %v", err)
	}
	project := "yoby-" + strconv.Itoa(os.Getuid()) + "-" + ws
	if out, err := exec.Command("docker", "compose", "-p", project, "-f", path,
		"--env-file", filepath.Join(dir, "compose.env"), "--project-directory", dir,
		"up", "-d", "--wait", "--force-recreate").CombinedOutput(); err != nil {
		ts.Fatalf("recrear el contenedor anterior al registro: %v\n%s", err, out)
	}
	if err := os.Remove(filepath.Join(dir, "experience.json")); err != nil {
		ts.Fatalf("quitar el registro del workspace de la prueba: %v", err)
	}
}

func cmdCheckWorkspaceImage(ts *testscript.TestScript, neg bool, args []string) {
	if len(args) != 2 {
		ts.Fatalf("uso: checkworkspaceimage <ws> <ref>")
	}
	cid := findSingleWSContainer(ts, args[0])
	target, err := local.DockerInspectImageID(context.Background(), args[1])
	if err != nil {
		ts.Fatalf("buscar la imagen %s: %v", args[1], err)
	}
	out, err := exec.Command("docker", "inspect", "--format", "{{.Image}}", cid).Output()
	if err != nil {
		ts.Fatalf("buscar la imagen del contenedor %s: %v", cid, err)
	}
	actual := strings.TrimSpace(string(out))
	if (actual == target) == neg {
		ts.Fatalf("el contenedor %s usa %q; referencia %s = %q, negación = %t", cid, actual, args[1], target, neg)
	}
}

// cmdExperienceVariant deriva una imagen con una herramienta propia por prueba
// y le mueve la etiqueta :dev. Guarda el ID para seguir la imagen sin etiqueta.
func cmdExperienceVariant(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 2 {
		ts.Fatalf("uso: experiencevariant <herramienta> <archivo-id>")
	}
	tool, err := catalog.ParseID(args[0])
	if err != nil {
		ts.Fatalf("nombre de herramienta de prueba: %v", err)
	}
	prefix := ts.Getenv("IT_RUN_PREFIX")
	base := ts.Value("variantBase").(*string)
	if *base == "" {
		tag := "localhost/yoby/experience:" + prefix + "-variant-base"
		if out, err := exec.Command("docker", "tag", integrationExperienceRef, tag).CombinedOutput(); err != nil {
			ts.Fatalf("guardar la base de las variantes: %v\n%s", err, out)
		}
		*base = tag
		ts.Defer(func() {
			if out, err := exec.Command("docker", "tag", tag, integrationExperienceRef).CombinedOutput(); err != nil {
				ts.Fatalf("restaurar la base de las variantes: %v\n%s", err, out)
			}
			if out, err := exec.Command("docker", "image", "rm", "--no-prune", tag).CombinedOutput(); err != nil {
				ts.Fatalf("quitar la etiqueta de la base: %v\n%s", err, out)
			}
		})
	}
	info, err := local.DockerInspectImage(context.Background(), *base)
	if err != nil {
		ts.Fatalf("leer las herramientas de la base: %v", err)
	}
	tools := strings.Join(append(experience.Tools(info.Labels), tool.String()), ",")
	out, err := exec.Command("docker", "create", "--pull", "never", "--", *base).CombinedOutput()
	if err != nil {
		ts.Fatalf("crear el contenedor para la variante: %v\n%s", err, out)
	}
	container := strings.TrimSpace(string(out))
	defer func() {
		if out, err := exec.Command("docker", "rm", "--force", "--volumes", container).CombinedOutput(); err != nil {
			ts.Fatalf("quitar el contenedor para la variante: %v\n%s", err, out)
		}
	}()
	file := ts.MkAbs(tool.String())
	script := "#!/bin/sh\necho " + tool.String() + "\n"
	if err := os.WriteFile(file, []byte(script), 0o755); err != nil {
		ts.Fatalf("guardar la herramienta de prueba: %v", err)
	}
	if out, err := exec.Command("docker", "cp", file, container+":/usr/local/bin/"+tool.String()).CombinedOutput(); err != nil {
		ts.Fatalf("copiar la herramienta de prueba: %v\n%s", err, out)
	}
	out, err = exec.Command("docker", "commit", "--change", "LABEL "+experience.ToolsLabel+"="+tools,
		"--change", "LABEL yoby.test.rebuilt="+prefix, container, integrationExperienceRef).CombinedOutput()
	if err != nil {
		ts.Fatalf("crear la variante %s: %v\n%s", tool, err, out)
	}
	if err := os.WriteFile(ts.MkAbs(args[1]), []byte(strings.TrimSpace(string(out))+"\n"), 0o600); err != nil {
		ts.Fatalf("guardar el ID de la variante: %v", err)
	}
}

// cmdCheckMounts comprueba que el contenedor tenga exactamente los montajes
// del workspace, de las capas de mise y de los agentes, cada uno con su origen y su modo
// (escribible o de solo lectura). La identidad es `cliente` salvo que se indique.
func cmdCheckMounts(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) < 1 || len(args) > 2 {
		ts.Fatalf("uso: checkmounts <ws> [identidad]")
	}
	ws := args[0]
	identity := "cliente"
	if len(args) == 2 {
		identity = args[1]
	}
	root := ts.Getenv("YOBY_TEST_ROOT")
	wsDir := filepath.Join(root, "workspaces", ws)
	cid := findSingleWSContainer(ts, ws)
	out, err := exec.Command("docker", "inspect", "--format", "{{json .Mounts}}", cid).CombinedOutput()
	if err != nil {
		ts.Fatalf("docker inspect mounts: %v\n%s", err, out)
	}
	var mounts []struct {
		Type        string `json:"Type"`
		Source      string `json:"Source"`
		Destination string `json:"Destination"`
		RW          bool   `json:"RW"`
	}
	if err := json.Unmarshal(out, &mounts); err != nil {
		ts.Fatalf("parsear mounts: %v (%s)", err, string(out))
	}
	type mount struct {
		source string
		rw     bool
	}
	want := map[string]mount{
		"/workspace/repositories":      {filepath.Join(wsDir, "repositories"), true},
		"/workspace/inbox":             {filepath.Join(wsDir, "inbox"), true},
		"/workspace/sandbox":           {filepath.Join(wsDir, "sandbox"), true},
		"/persistent/state":            {filepath.Join(wsDir, "state"), true},
		"/run/yoby/agent":              {filepath.Join(root, "user", "identities", identity, "agent"), true},
		"/home/yoby/.local/share/mise": {filepath.Join(root, "user", "mise"), true},
		"/workspace/.mise":             {filepath.Join(wsDir, "mise"), false},
		"/home/yoby/.config/mise":      {filepath.Join(root, "user", "profile"), false},
		// Agentes de código (ADR-0015): las instalaciones en solo lectura y la
		// sesión del perfil del workspace, escribible.
		"/home/yoby/.local/share/yoby/agents": {filepath.Join(root, "user", "agents"), false},
		"/persistent/identities/" + identity:  {filepath.Join(root, "user", "identities", identity), true},
	}
	if len(mounts) != len(want) {
		ts.Fatalf("esperaba exactamente %d montajes, obtuvo %d: %+v", len(want), len(mounts), mounts)
	}
	for _, m := range mounts {
		if m.Type != "bind" {
			ts.Fatalf("montaje %s tiene tipo %q, esperaba bind", m.Destination, m.Type)
		}
		w, ok := want[m.Destination]
		if !ok {
			ts.Fatalf("montaje inesperado: %+v", m)
		}
		if m.Source != w.source || m.RW != w.rw {
			ts.Fatalf("montaje %s: origen %s (escribible %v), esperaba %s (escribible %v)", m.Destination, m.Source, m.RW, w.source, w.rw)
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

// cmdDockerExecWSIn es como dexec, pero en la carpeta indicada (`docker exec
// -w`): una shell interactiva activa mise según la carpeta en que arranca.
func cmdDockerExecWSIn(ts *testscript.TestScript, neg bool, args []string) {
	if len(args) < 3 {
		ts.Fatalf("uso: dexecw <ws> <carpeta> <cmd> [args...]")
	}
	cid := findSingleWSContainer(ts, args[0])
	dockerArgs := append([]string{"exec", "-u", "yoby", "-w", args[1], cid}, args[2:]...)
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
	stopBash := sync.OnceFunc(func() {
		_ = stdin.Close()
		if bashCmd.Process != nil {
			_ = bashCmd.Process.Kill()
		}
		_ = bashCmd.Wait()
	})
	defer stopBash()

	// Enviar el comando marca a la shell viva sin cerrarla (queda esperando más entrada).
	if _, err := io.WriteString(stdin, "echo "+marker+"\n"); err != nil {
		ts.Fatalf("escribir comando en bash -i: %v", err)
	}
	// Bajo carga, el arranque interactivo de bash puede tardar varios segundos.
	// Esperar a que PROMPT_COMMAND haya volcado el comando, con la shell viva.
	histPath := filepath.Join(ts.Getenv("YOBY_TEST_ROOT"), "workspaces", ws, "state", "bash_history")
	deadline := time.Now().Add(45 * time.Second)
	flushed := false
	for time.Now().Before(deadline) {
		if data, readErr := os.ReadFile(histPath); readErr == nil && strings.Contains(string(data), marker) {
			flushed = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !flushed {
		stopBash()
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

// listImages devuelve las imágenes locales ("<ID> <repo>:<tag>"), ordenadas.
func listImages(ts *testscript.TestScript) []string {
	out, err := exec.Command("docker", "image", "ls", "--no-trunc", "--format", "{{.ID}} {{.Repository}}:{{.Tag}}").CombinedOutput()
	if err != nil {
		ts.Fatalf("docker image ls: %v\n%s", err, out)
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	slices.Sort(lines)
	return lines
}

func cmdSaveImages(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("uso: saveimages <archivo>")
	}
	data := strings.Join(listImages(ts), "\n") + "\n"
	if err := os.WriteFile(ts.MkAbs(args[0]), []byte(data), 0o644); err != nil {
		ts.Fatalf("guardar imágenes: %v", err)
	}
}

// cmdCheckImages comprueba que la lista de imágenes es la misma que la guardada
// (escenario "Imágenes después de abrir": yoby no crea imágenes por workspace).
func cmdCheckImages(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("uso: checkimages <archivo>")
	}
	saved, err := os.ReadFile(ts.MkAbs(args[0]))
	if err != nil {
		ts.Fatalf("leer imágenes guardadas: %v", err)
	}
	got := strings.Join(listImages(ts), "\n") + "\n"
	if got != string(saved) {
		ts.Fatalf("la lista de imágenes cambió:\nantes:\n%s\ndespués:\n%s", saved, got)
	}
}

// cmdCheckProject comprueba que `docker compose ls` muestra el proyecto del
// workspace en marcha, que su contenedor pertenece a ese proyecto y que usa la
// imagen de experiencia.
func cmdCheckProject(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("uso: checkproject <ws>")
	}
	project := composeProject(args[0])
	out, err := exec.Command("docker", "compose", "ls", "--format", "json").CombinedOutput()
	if err != nil {
		ts.Fatalf("docker compose ls: %v\n%s", err, out)
	}
	var projects []struct {
		Name   string `json:"Name"`
		Status string `json:"Status"`
	}
	if err := json.Unmarshal(out, &projects); err != nil {
		ts.Fatalf("parsear docker compose ls: %v (%s)", err, out)
	}
	found := false
	for _, p := range projects {
		if p.Name == project {
			found = true
			if !strings.HasPrefix(p.Status, "running") {
				ts.Fatalf("el proyecto %s no está en marcha: %q", project, p.Status)
			}
		}
	}
	if !found {
		ts.Fatalf("docker compose ls no muestra el proyecto %s:\n%s", project, out)
	}

	cid := findSingleWSContainer(ts, args[0])
	out, err = exec.Command("docker", "inspect", "--format", `{{index .Config.Labels "com.docker.compose.project"}} {{.Image}}`, cid).CombinedOutput()
	if err != nil {
		ts.Fatalf("docker inspect %s: %v\n%s", cid, err, out)
	}
	fields := strings.Fields(string(out))
	if len(fields) != 2 || fields[0] != project {
		ts.Fatalf("el contenedor %s debía pertenecer a %s; obtuvo %q", cid, project, out)
	}
	expID, err := exec.Command("docker", "image", "inspect", "--format", "{{.Id}}", integrationExperienceRef).Output()
	if err != nil {
		ts.Fatalf("docker image inspect %s: %v", integrationExperienceRef, err)
	}
	if fields[1] != strings.TrimSpace(string(expID)) {
		ts.Fatalf("el contenedor usa la imagen %s y no la de experiencia (%s)", fields[1], strings.TrimSpace(string(expID)))
	}
}

// cmdCheckServices comprueba que el proyecto de compose del workspace solo tiene
// el servicio `workspace` (escenario "Repositorio con su propio compose").
func cmdCheckServices(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("uso: checkservices <ws>")
	}
	project := composeProject(args[0])
	out, err := exec.Command("docker", "ps", "-a",
		"--filter", "label=com.docker.compose.project="+project,
		"--format", `{{.Label "com.docker.compose.service"}}`,
	).CombinedOutput()
	if err != nil {
		ts.Fatalf("docker ps del proyecto %s: %v\n%s", project, err, out)
	}
	if services := strings.Fields(string(out)); !slices.Equal(services, []string{"workspace"}) {
		ts.Fatalf("el proyecto %s debía tener solo el servicio workspace; tiene %v", project, services)
	}
}

// runIntegrationOpenHereAndAttachPTY prueba los escenarios "Sin terminal gráfica",
// "Directorio inicial", "Desconectarse" y "Recrear y conectarse" bajo un PTY real
// de Linux, sin kitty ni ghostty en el PATH aislado, desconectando con Ctrl+o d
// (\x0fd) y comprobando que la sesión sigue viva en zellij list-sessions.
func runIntegrationOpenHereAndAttachPTY(t *testing.T, binPath, wsName, projName string) {
	t.Helper()

	workDir := t.TempDir()
	xdgDir := filepath.Join(workDir, "xdg")
	homeDir := filepath.Join(workDir, "home")
	runDir := filepath.Join(workDir, "run")
	cacheDir := filepath.Join(workDir, "cache")
	for _, d := range []string{xdgDir, homeDir, runDir, cacheDir} {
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

	t.Cleanup(func() { cleanupWorkspace(wsName) })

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

	cid := wsContainerID(t, wsName)

	// Comprobar que la sesión de zellij sigue viva tras desconectar.
	assertZellijSession(t, cid, wsName, "tras desconectar de --here")

	// Escenario "Directorio inicial": el proyecto no tiene repositorios, así que
	// la sesión arranca en /workspace/repositories.
	assertZellijCwd(t, cid, "/workspace/repositories")

	// 2. Escenario "Desconectarse" en `yoby attach <ws>`: reconectar y volver a desconectar con \x0fd.
	runPTYDetach(t, binPath, []string{"attach", wsName}, baseEnv)

	assertZellijSession(t, cid, wsName, "tras desconectar de attach")

	// 3. Escenario "Recrear y conectarse": con el contenedor en marcha,
	// `yoby open <ws> --here --recreate` conecta la terminal a la sesión del
	// contenedor nuevo. El anterior ya no existe, y la sesión viva está en el nuevo.
	runPTYDetach(t, binPath, []string{"open", wsName, "--here", "--recreate"}, baseEnv)
	newCID := wsContainerID(t, wsName)
	if newCID == cid {
		t.Fatalf("--recreate debía crear un contenedor nuevo; sigue siendo %s", cid)
	}
	assertZellijSession(t, newCID, wsName, "tras --here --recreate")
	assertZellijCwd(t, newCID, "/workspace/repositories")

	// Limpieza explícita de la sesión con kill-session.
	_ = exec.Command("docker", "exec", "-u", "yoby", newCID, "zellij", "kill-session", wsName).Run()
}

// wsContainerID devuelve el ID del único contenedor del workspace.
func wsContainerID(t *testing.T, ws string) string {
	t.Helper()
	out, err := exec.Command("docker", "ps", "-a", "-q", "--no-trunc",
		"--filter", "label=yoby.workspace="+ws,
		"--filter", fmt.Sprintf("label=yoby.owner=%d", os.Getuid()),
	).Output()
	if err != nil {
		t.Fatalf("docker ps: %v", err)
	}
	ids := strings.Fields(string(out))
	if len(ids) != 1 {
		t.Fatalf("esperaba exactamente 1 contenedor para %s, obtuvo %v", ws, ids)
	}
	return ids[0]
}

// assertZellijSession comprueba que la sesión de zellij del workspace sigue viva
// en el contenedor.
func assertZellijSession(t *testing.T, cid, ws, when string) {
	t.Helper()
	out, err := exec.Command("docker", "exec", "-u", "yoby", cid, "zellij", "list-sessions", "--no-formatting").CombinedOutput()
	if err != nil || !strings.Contains(string(out), ws) {
		t.Fatalf("%s, zellij list-sessions debía mostrar %q en %s: err=%v out=%q", when, ws, cid, err, string(out))
	}
}

// assertZellijCwd comprueba que los procesos de zellij del contenedor (el
// servidor de la sesión) corren en want: la carpeta donde arranca la sesión.
func assertZellijCwd(t *testing.T, cid, want string) {
	t.Helper()
	const script = `for d in /proc/[0-9]*; do
  [ "$d" = "/proc/$$" ] && continue
  case "$(tr '\0' ' ' < "$d/cmdline" 2>/dev/null)" in
    zellij*|*/zellij*) readlink "$d/cwd" ;;
  esac
done`
	out, err := exec.Command("docker", "exec", "-u", "yoby", cid, "sh", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("leer la carpeta de zellij en %s: %v\n%s", cid, err, out)
	}
	cwds := strings.Fields(string(out))
	if len(cwds) == 0 {
		t.Fatalf("no se encontró ningún proceso de zellij en %s", cid)
	}
	for _, cwd := range cwds {
		if cwd != want {
			t.Fatalf("la sesión de zellij corre en %q, esperaba %q (todas: %v)", cwd, want, cwds)
		}
	}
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
		// El prompt depende de la shell de la experiencia (starship desde el
		// contrato 3): la carpeta del panel aparece con cualquiera.
		if strings.Contains(snap, "Zellij (") && strings.Contains(snap, "/workspace/repositories") {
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

func TestIntegrationGuards(t *testing.T) {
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
}

// imageID devuelve el ID local de una imagen.
func imageID(t *testing.T, ref string) string {
	t.Helper()
	out, err := exec.Command("docker", "image", "inspect", "--format", "{{.Id}}", ref).Output()
	if err != nil {
		t.Fatalf("docker image inspect %s: %v", ref, err)
	}
	return strings.TrimSpace(string(out))
}

// cmdInstallAs instala agentes incorporados con un UID distinto del usuario
// (spec agentes, "Instalación aislada del host": "con el UID del usuario del
// target, cualquiera sea"), con los mismos planes que `yoby agent install`, en
// una raíz temporal. Las carpetas se crean con 0777 para que ese UID escriba, y
// al terminar se borran desde un contenedor como root. Escribe "<agente>
// <versión>" por cada uno.
func cmdInstallAs(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) < 2 {
		ts.Fatalf("uso: installas <uid> <agente>...")
	}
	uid, err := strconv.Atoi(args[0])
	if err != nil {
		ts.Fatalf("uid inválido %q", args[0])
	}
	base := filepath.Join(ts.Getenv("WORK"), "uid-"+args[0])
	ts.Defer(func() {
		_ = exec.Command("docker", "run", "--rm", "--pull", "never", "--user", "0:0", "--entrypoint", "rm",
			"-v", base+":/d", integrationExperienceRef, "-rf", "/d/user").Run()
		_ = os.RemoveAll(base)
	})
	l := agent.NewLayout(base)
	open := func(dir string) {
		if err := os.MkdirAll(dir, 0o777); err != nil {
			ts.Fatalf("mkdir %s: %v", dir, err)
		}
		if err := os.Chmod(dir, 0o777); err != nil {
			ts.Fatalf("chmod %s: %v", dir, err)
		}
	}
	runner := agent.Runner{Image: integrationExperienceRef, UID: uid, GID: uid}
	apply := func(p plan.Plan) {
		if err := local.NewExecutor().Apply(context.Background(), p); err != nil {
			var cmdErr *local.CommandError
			if errors.As(err, &cmdErr) {
				ts.Fatalf("%v\n%s", err, cmdErr.Output)
			}
			ts.Fatalf("%v", err)
		}
	}
	defs := agent.Definitions(catalog.Catalog{})
	var selected []agent.Definition
	for _, id := range args[1:] {
		d, ok := agent.Find(defs, id)
		if !ok {
			ts.Fatalf("agente desconocido %q", id)
		}
		selected = append(selected, d)
	}
	if agent.NodeRequirement(selected) != "" {
		open(l.NodeRelease(1))
		apply(agent.PlanNodeRelease(l, 1, runner))
		v, err := agent.ReadNodeVersion(l, 1)
		if err != nil {
			ts.Fatalf("%v", err)
		}
		p, _ := agent.PlanNodeActivate(l, 1, v, agent.Installation{})
		apply(p)
	}
	for _, d := range selected {
		open(l.ReleaseDir(d.ID, 1))
		apply(agent.PlanRelease(l, d, 1, runner, d.Node != ""))
		v, err := agent.ReadVersionOutput(l, d.ID, 1)
		if err != nil || v == agent.UnknownVersion {
			ts.Fatalf("%s con el UID %d: versión %q, %v", d.ID, uid, v, err)
		}
		fmt.Fprintf(ts.Stdout(), "%s %s\n", d.ID, v)
	}
}
