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
	"net"
	"net/http"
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
	wsClonTmp := runPrefix + "-clontmp"
	wsRec := runPrefix + "-rec"
	wsPTY := runPrefix + "-pty"
	wsCapas := runPrefix + "-capas"
	wsCapas2 := runPrefix + "-capas2"
	wsExp := runPrefix + "-exp"
	wsUpgrade := runPrefix + "-upgrade"
	wsStay := runPrefix + "-stay"
	wsAgentes := runPrefix + "-agentes"
	wsImport := runPrefix + "-import"
	wsLanes := runPrefix + "-lanes"
	wsLanePTY := runPrefix + "-lanepty"
	wsZellij := runPrefix + "-zellij"
	wsEnv := runPrefix + "-entorno"
	wsEnv2 := runPrefix + "-entorno2"
	wsEnv3 := runPrefix + "-entorno3"
	wsSend := runPrefix + "-send"
	wsView := runPrefix + "-view"
	wsForward := runPrefix + "-fwd"
	wsDelete := runPrefix + "-del"
	wsWorktrees := runPrefix + "-wt"
	wsWorktreePTY := runPrefix + "-wtpty"
	wsTasks := runPrefix + "-task"
	wsServices := runPrefix + "-svc"
	wsServices2 := runPrefix + "-svc2"
	wsTunnels := runPrefix + "-tun"
	allTestWS := []string{wsServices, wsServices2, wsTunnels, wsTasks, wsOpen, wsAjeno, wsClon, wsClonTmp, wsRec, wsPTY, wsCapas, wsCapas2, wsExp, wsUpgrade, wsStay, wsAgentes, wsImport, wsLanes, wsLanePTY, wsZellij, wsEnv, wsEnv2, wsEnv3, wsSend, wsView, wsForward, wsDelete, wsWorktrees, wsWorktreePTY}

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

				// Raíz bajo /tmp, sea cual sea TMPDIR: en el contenedor, /tmp es un
				// tmpfs y el montaje del workspace queda encima (open-clonado).
				tmpBase, err := os.MkdirTemp("/tmp", "yb-ct-*")
				if err != nil {
					return err
				}
				env.Defer(func() { _ = os.RemoveAll(tmpBase) })

				gitCfgPath := filepath.Join(env.WorkDir, "gitconfig")
				gitCfg := "[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"
				if err := os.WriteFile(gitCfgPath, []byte(gitCfg), 0o600); err != nil {
					return err
				}

				isolatedBinDir := filepath.Join(env.WorkDir, "bin")
				pathVal, err := buildIsolatedPath(isolatedBinDir, isolatedPathOpts{
					yobyBin:       binPath,
					extraBinaries: []string{"docker", "bash", "stat", "id", "wc", "readlink", "find", "seq", "sleep", "head", "sed", "grep"},
				})
				if err != nil {
					return err
				}

				// Limpiar al terminar los workspaces de este script.
				var trackedWS []string
				env.Values["trackedWS"] = &trackedWS
				var variantBase string
				env.Values["variantBase"] = &variantBase
				env.Values["testAgent"] = &testAgent{}
				var held []net.Conn
				env.Values["heldConns"] = &held
				env.Defer(func() {
					for _, c := range held {
						_ = c.Close()
					}
				})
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
						"GIT_CONFIG_GLOBAL", "GIT_CONFIG_NOSYSTEM", "PATH",
						// Ni las ventanas del escritorio del usuario (ADR-0041, ADR-0045).
						"HYPRLAND_INSTANCE_SIGNATURE":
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
					"YOBY_TEST_TMP_ROOT="+filepath.Join(tmpBase, "r"),
					"YOBY_MOD_ROOT="+modRoot,
					"YOBY_BUILD_SCRIPT="+buildScript,
					"IT_RUN_PREFIX="+runPrefix,
					"YOBY_HOST_UID="+strconv.Itoa(os.Getuid()),
					"IT_PROJ="+projName,
					"IT_WS_OPEN="+wsOpen,
					"IT_WS_AJENO="+wsAjeno,
					"IT_WS_CLON="+wsClon,
					"IT_WS_CLON_TMP="+wsClonTmp,
					"IT_WS_REC="+wsRec,
					"IT_WS_CAPAS="+wsCapas,
					"IT_WS_CAPAS2="+wsCapas2,
					"IT_WS_EXP="+wsExp,
					"IT_WS_UPGRADE="+wsUpgrade,
					"IT_WS_STAY="+wsStay,
					"IT_WS_AGENTES="+wsAgentes,
					"IT_WS_IMPORT="+wsImport,
					"IT_WS_LANES="+wsLanes,
					"IT_WS_ENV="+wsEnv,
					"IT_WS_ENV2="+wsEnv2,
					"IT_WS_ENV3="+wsEnv3,
					"IT_WS_SEND="+wsSend,
					"IT_WS_FWD="+wsForward,
					"IT_WS_DEL="+wsDelete,
					"IT_WS_WT="+wsWorktrees,
					"IT_WS_TASK="+wsTasks,
					"IT_WS_SVC="+wsServices,
					"IT_WS_SVC2="+wsServices2,
					"IT_WS_TUN="+wsTunnels,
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
				"testagent":           cmdTestAgent,
				"snapdir":             cmdSnapDir,
				"legacycontainer":     cmdLegacyContainer,
				"checkrunning":        cmdCheckRunning,
				"checknostart":        cmdCheckNoStart,
				"freeport":            cmdFreePort,
				"httpget":             cmdHTTPGet,
				"holdconn":            cmdHoldConn,
				"checkclosed":         cmdCheckClosed,
				"bastion":             cmdBastion,
			},
		})
	})

	t.Run("pty_here_and_attach_detach", func(t *testing.T) {
		serialMu.Lock()
		defer serialMu.Unlock()
		runIntegrationOpenHereAndAttachPTY(t, binPath, wsPTY, projName)
	})

	t.Run("pty_lane_session_and_attach", func(t *testing.T) {
		serialMu.Lock()
		defer serialMu.Unlock()
		runIntegrationLanePTY(t, binPath, wsLanePTY, projName)
	})

	t.Run("pty_worktree_session", func(t *testing.T) {
		serialMu.Lock()
		defer serialMu.Unlock()
		runIntegrationWorktreePTY(t, binPath, wsWorktreePTY, projName)
	})

	t.Run("pty_profile_zellij_config", func(t *testing.T) {
		serialMu.Lock()
		defer serialMu.Unlock()
		runIntegrationProfileZellijPTY(t, binPath, modRoot, wsZellij, projName)
	})

	t.Run("pty_view_and_receive_from_pane", func(t *testing.T) {
		serialMu.Lock()
		defer serialMu.Unlock()
		runIntegrationViewPTY(t, binPath, wsView, projName)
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
		out, err = exec.Command("docker", "volume", "ls", "-q", "--filter", "label=com.docker.compose.project="+composeProject(ws)).Output()
		if err != nil {
			t.Errorf("docker volume ls para %s: %v", ws, err)
		} else if ids := strings.Fields(string(out)); len(ids) > 0 {
			t.Errorf("quedaron volúmenes del proyecto %s: %v", composeProject(ws), ids)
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
	_ = exec.Command("docker", "compose", "-p", composeProject(ws), "down", "--remove-orphans", "--volumes", "--timeout", "1").Run()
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

// bastionScript deja un sshd en marcha en una Alpine: solo entra la llave de
// PUB, y solo para reenviar.
const bastionScript = `command -v sshd >/dev/null || apk add --no-cache openssh-server >/dev/null || exit 1
adduser -D deploy 2>/dev/null; passwd -u deploy >/dev/null 2>&1
mkdir -p /home/deploy/.ssh && printf 'restrict,port-forwarding %s\n' "$PUB" > /home/deploy/.ssh/authorized_keys
chown -R deploy /home/deploy/.ssh && chmod 700 /home/deploy/.ssh && chmod 600 /home/deploy/.ssh/authorized_keys
printf '%s\n' "$HOSTKEY" > /etc/ssh/bastion && chmod 600 /etc/ssh/bastion
exec "$(command -v sshd)" -D -e -p 2222 -h /etc/ssh/bastion -o AllowTcpForwarding=yes -o PasswordAuthentication=no`

// cmdBastion arranca un bastión de prueba en la red de un workspace, con el
// nombre `bastion` y el puerto 2222: `bastion start <ws> <llave pública>
// <llave de host>`, y `bastion cut|back <ws>` para cortarlo y volver.
func cmdBastion(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) < 2 {
		ts.Fatalf("uso: bastion start <ws> <pub> <llave de host> | bastion cut|back <ws>")
	}
	name := args[1] + "-bastion"
	docker := func(args ...string) string {
		out, err := exec.Command("docker", args...).CombinedOutput()
		if err != nil {
			ts.Fatalf("docker %s: %v\n%s", args[0], err, out)
		}
		return string(out)
	}
	switch args[0] {
	case "cut":
		docker("stop", "--time", "0", name)
		return
	case "back":
		docker("start", name)
	case "start":
		// Antes que la red, que se quita con el workspace.
		ts.Defer(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
		docker("run", "-d", "--name", name, "--network", composeProject(args[1])+"_default", "--network-alias", "bastion",
			"-e", "PUB="+strings.TrimSpace(ts.ReadFile(args[2])), "-e", "HOSTKEY="+ts.ReadFile(args[3]),
			"--entrypoint", "sh", "alpine:3", "-c", bastionScript)
	default:
		ts.Fatalf("bastion: %q desconocido", args[0])
	}
	for range 300 {
		if exec.Command("docker", "exec", name, "nc", "-z", "127.0.0.1", "2222").Run() == nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	ts.Fatalf("el bastión no quedó en marcha:\n%s", docker("logs", name))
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
	if neg || len(args) < 2 || len(args) > 3 {
		ts.Fatalf("uso: experiencevariant <herramienta> <archivo-id> [--no-relative-worktrees]")
	}
	noRelative := false
	if len(args) == 3 {
		if args[2] != "--no-relative-worktrees" {
			ts.Fatalf("opción desconocida en experiencevariant: %s", args[2])
		}
		noRelative = true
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
	commitArgs := []string{"commit", "--change", "LABEL " + experience.ToolsLabel + "=" + tools,
		"--change", "LABEL yoby.test.rebuilt=" + prefix}
	if noRelative {
		commitArgs = append(commitArgs, "--change", "LABEL "+experience.RelativeWorktreesLabel+"=")
	}
	commitArgs = append(commitArgs, container, integrationExperienceRef)
	out, err = exec.Command("docker", commitArgs...).CombinedOutput()
	if err != nil {
		ts.Fatalf("crear la variante %s: %v\n%s", tool, err, out)
	}
	if err := os.WriteFile(ts.MkAbs(args[1]), []byte(strings.TrimSpace(string(out))+"\n"), 0o600); err != nil {
		ts.Fatalf("guardar el ID de la variante: %v", err)
	}
}

// cmdCheckMounts comprueba que el contenedor tenga exactamente los montajes
// del workspace, de las capas de mise, de los agentes y de la identidad de
// git, cada uno con su origen y su modo (escribible o de solo lectura). La
// identidad es `cliente` salvo que se indique. Cada `<nivel>=<ruta>` agrega
// una carpeta persistente del perfil, relativa al home (ADR-0026 y
// ADR-0032).
func cmdCheckMounts(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) < 1 {
		ts.Fatalf("uso: checkmounts <ws> [identidad] [user=<ruta>|identity=<ruta>|workspace=<ruta> ...]")
	}
	ws := args[0]
	identity := "cliente"
	rest := args[1:]
	if len(rest) > 0 && !strings.Contains(rest[0], "=") {
		identity = rest[0]
		rest = rest[1:]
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
		"/workspace/repositories": {filepath.Join(wsDir, "repositories"), true},
		"/workspace/lanes":        {filepath.Join(wsDir, "lanes"), true},
		"/workspace/worktrees":    {filepath.Join(wsDir, "worktrees"), true},
		"/workspace/inbox":        {filepath.Join(wsDir, "inbox"), true},
		"/workspace/sandbox":      {filepath.Join(wsDir, "sandbox"), true},
		"/persistent/state":       {filepath.Join(wsDir, "state"), true},
		// El agente SSH, fuera de la carpeta del perfil y en solo lectura (ADR-0022).
		"/run/yoby/agent":              {filepath.Join(root, "user", "ssh-agents", identity), false},
		"/home/yoby/.local/share/mise": {filepath.Join(root, "user", "mise"), true},
		"/workspace/.mise":             {filepath.Join(wsDir, "mise"), false},
		"/home/yoby/.config/mise":      {filepath.Join(root, "user", "profile"), false},
		// Agentes de código (ADR-0015): las instalaciones en solo lectura y la
		// sesión del perfil del workspace, escribible.
		"/home/yoby/.local/share/yoby/agents": {filepath.Join(root, "user", "agents"), false},
		"/persistent/identities/" + identity:  {filepath.Join(root, "user", "identities", identity), true},
		// La identidad de git del workspace, en solo lectura (ADR-0027).
		"/etc/yoby/git": {filepath.Join(wsDir, "git"), false},
		// Las claves de los servidores Git, igual (ADR-0035).
		"/etc/ssh/ssh_config.d": {filepath.Join(wsDir, "ssh"), false},
	}
	for _, p := range rest {
		level, rel, _ := strings.Cut(p, "=")
		switch level {
		case "user":
			want["/home/yoby/"+rel] = mount{filepath.Join(root, "user", "home", rel), true}
		case "identity":
			want["/home/yoby/"+rel] = mount{filepath.Join(root, "user", "identity-home", identity, rel), true}
		case "workspace":
			want["/home/yoby/"+rel] = mount{filepath.Join(wsDir, "home", rel), true}
		default:
			ts.Fatalf("checkmounts: carpeta persistente %q sin nivel user, identity o workspace", p)
		}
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

// cmdFreePort deja en la variable args[0] un puerto libre de 127.0.0.1.
func cmdFreePort(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("uso: freeport <variable>")
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		ts.Fatalf("freeport: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	ts.Setenv(args[0], strconv.Itoa(port))
}

// cmdHTTPGet pide http://127.0.0.1:<puerto>/ hasta recibir un 200, con un
// plazo de 30 s, y escribe el cuerpo en la salida del guion (sin curl en el
// PATH aislado).
func cmdHTTPGet(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("uso: httpget <puerto>")
	}
	url := "http://127.0.0.1:" + args[0] + "/"
	client := &http.Client{Timeout: 3 * time.Second}
	deadline := time.Now().Add(30 * time.Second)
	var last string
	for time.Now().Before(deadline) {
		resp, err := client.Get(url)
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				_, _ = ts.Stdout().Write(body)
				return
			}
			last = resp.Status
		} else {
			last = err.Error()
		}
		time.Sleep(200 * time.Millisecond)
	}
	ts.Fatalf("httpget %s: sin respuesta 200 en 30 s (%s)", url, last)
}

// cmdHoldConn abre una conexión TCP a 127.0.0.1:<puerto> y la deja abierta
// hasta checkclosed o el final del guion.
func cmdHoldConn(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("uso: holdconn <puerto>")
	}
	c, err := net.DialTimeout("tcp4", "127.0.0.1:"+args[0], 5*time.Second)
	if err != nil {
		ts.Fatalf("holdconn: %v", err)
	}
	held := ts.Value("heldConns").(*[]net.Conn)
	*held = append(*held, c)
}

// cmdCheckClosed comprueba que el otro extremo cerró las conexiones de
// holdconn.
func cmdCheckClosed(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 0 {
		ts.Fatalf("uso: checkclosed")
	}
	held := ts.Value("heldConns").(*[]net.Conn)
	if len(*held) == 0 {
		ts.Fatalf("checkclosed: no hay conexiones abiertas con holdconn")
	}
	for _, c := range *held {
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		buf := make([]byte, 1)
		_, err := c.Read(buf)
		var ne net.Error
		if err == nil || (errors.As(err, &ne) && ne.Timeout()) {
			ts.Fatalf("checkclosed: la conexión a %s sigue abierta (%v)", c.RemoteAddr(), err)
		}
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

	// 4. Escenario «Con la ventana conectada» (ADR-0028): con un único
	// cliente conectado, `yoby send` pega la ruta en el panel con foco, sin
	// ejecutarla; la shell no la corre ni muestra un error.
	photo := filepath.Join(workDir, "foto con espacio.png")
	if err := os.WriteFile(photo, []byte("PNG"), 0o600); err != nil {
		t.Fatal(err)
	}
	runPTYWhileAttached(t, binPath, []string{"attach", wsName}, baseEnv, "/workspace/repositories", func(*os.File) {
		cmd := exec.Command(binPath, "send", "--workspace", wsName, "--json", photo)
		cmd.Env = baseEnv
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), `"delivery":"session"`) {
			t.Fatalf("yoby send con la ventana conectada: err=%v\n%s", err, out)
		}
		// dump-screen recorta el espacio final del pegado.
		screen := zellijScreen(t, newCID, wsName, "❯ /workspace/inbox/foto-con-espacio.png")
		for _, bad := range []string{"Permission denied", "No such file", "command not found", "Unknown command"} {
			if strings.Contains(screen, bad) {
				t.Fatalf("la shell ejecutó la ruta (%q):\n%s", bad, screen)
			}
		}
	})

	// 5. Cerrar la ventana en vez de desconectarse: el cliente de zellij que
	// abrió `docker exec` no queda colgado en el contenedor (cortar el
	// cliente de docker no mata el proceso de adentro).
	runPTYHangup(t, binPath, []string{"attach", wsName}, baseEnv, "/workspace/repositories")
	waitZellijClients(t, newCID, wsName, 0)
	assertZellijSession(t, newCID, wsName, "tras cerrar la terminal de attach")

	// Limpieza explícita de la sesión con kill-session.
	_ = exec.Command("docker", "exec", "-u", "yoby", newCID, "zellij", "kill-session", wsName).Run()
}

// waitZellijClients espera a que la sesión tenga want clientes conectados
// (`zellij action list-clients`, sin la fila de encabezado).
func waitZellijClients(t *testing.T, cid, ws string, want int) {
	t.Helper()
	var out []byte
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
		var err error
		out, err = exec.Command("docker", "exec", "-u", "yoby", cid, "zellij", "--session", ws, "action", "list-clients").CombinedOutput()
		if err != nil {
			t.Fatalf("list-clients en %s: %v\n%s", cid, err, out)
		}
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		if len(lines)-1 == want {
			return
		}
	}
	t.Fatalf("la sesión %s no quedó con %d clientes:\n%s", ws, want, out)
}

// runPTYHangup conecta args bajo un PTY, espera a que la sesión esté lista y
// cierra el maestro, como al cerrar la ventana de la terminal: el kernel le
// manda SIGHUP a yoby, que es el líder de la sesión.
func runPTYHangup(t *testing.T, bin string, args []string, env []string, readyMarker string) {
	t.Helper()
	master, slave := openLinuxPTY(t)
	cmd := exec.Command(bin, args...)
	cmd.Env = env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		_ = master.Close()
		t.Fatalf("iniciar %v bajo PTY: %v", args, err)
	}
	_ = slave.Close()

	var mu sync.Mutex
	var captured bytes.Buffer
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 4096)
		for {
			n, err := master.Read(buf)
			mu.Lock()
			captured.Write(buf[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	snapshot := func() string { mu.Lock(); defer mu.Unlock(); return captured.String() }
	for deadline := time.Now().Add(90 * time.Second); ; time.Sleep(150 * time.Millisecond) {
		if s := snapshot(); strings.Contains(s, "Zellij (") && strings.Contains(s, readyMarker) {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			_ = master.Close()
			t.Fatalf("timeout esperando el arranque de zellij en %v\nsalida:\n%s", args, snapshot())
		}
	}
	time.Sleep(800 * time.Millisecond)
	_ = master.Close()

	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	select {
	case <-waitCh:
	case <-time.After(30 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("yoby %v no terminó al cerrar la terminal", args)
	}
}

// zellijScreen espera a que el panel con foco de la sesión muestre want y
// devuelve su contenido (`zellij action dump-screen`).
func zellijScreen(t *testing.T, cid, ws, want string) string {
	t.Helper()
	var screen string
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
		out, err := exec.Command("docker", "exec", "-u", "yoby", cid, "sh", "-c",
			`zellij --session "$1" action dump-screen --path /tmp/yoby-screen.txt && cat /tmp/yoby-screen.txt`, "sh", ws).CombinedOutput()
		if err != nil {
			t.Fatalf("dump-screen en %s: %v\n%s", cid, err, out)
		}
		screen = string(out)
		if strings.Contains(screen, want) {
			return screen
		}
	}
	t.Fatalf("el panel no muestra %q:\n%s", want, screen)
	return ""
}

// runIntegrationProfileZellijPTY prueba la «Configuración de zellij del perfil»
// (spec experiencia, ADR-0025) bajo un PTY real: el perfil despliega su
// config.kdl como plantilla de mise, con default_shell "fish" y el tema tomado
// de sus [vars]. La configuración parte de la de la imagen, así que conserva
// el atajo de desconexión (Ctrl+o d) y no abre el asistente. Después, el mismo
// perfil sin la entrada vuelve a bash en una sesión nueva, aunque el archivo
// siga en el home del contenedor.
func runIntegrationProfileZellijPTY(t *testing.T, binPath, modRoot, wsName, projName string) {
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
	// La imagen local trae fish en el PATH del sistema; la publicada todavía no.
	if err := writeLocalExperienceChannel(xdgDir); err != nil {
		t.Fatal(err)
	}
	shortBase, err := os.MkdirTemp("", "yb-zj-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortBase) })
	shortRoot := filepath.Join(shortBase, "r")
	gitCfgPath := filepath.Join(workDir, "gitconfig")
	if err := os.WriteFile(gitCfgPath, []byte("[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}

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
	catDir := filepath.Join(xdgDir, "yoby", "catalog")
	writeFile := func(rel, body string) {
		t.Helper()
		p := filepath.Join(catDir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("workspaces/"+wsName+".toml",
		fmt.Sprintf("id = %q\nproject = %q\ntarget = \"laptop\"\nidentity = \"cliente\"\n", wsName, projName))

	imageCfg, err := os.ReadFile(filepath.Join(modRoot, "experience", "zellij", "config.kdl"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(imageCfg, []byte("\ndefault_shell \"bash\"\n")) {
		t.Fatal("la configuración de zellij de la imagen ya no fija default_shell \"bash\"")
	}
	profileCfg := bytes.Replace(imageCfg, []byte("\ndefault_shell \"bash\"\n"), []byte("\ndefault_shell \"fish\"\n"), 1)
	profileCfg = append(profileCfg, []byte("\ntheme \"{{ vars.zellij_theme }}\"\n")...)
	writeFile("profile/zellij/config.kdl", string(profileCfg))
	writeFile("profile/config.toml", "[vars]\nzellij_theme = \"dracula\"\n\n"+
		"[dotfiles.\"~/.config/zellij/config.kdl\"]\nsource = \"zellij/config.kdl\"\nmode = \"template\"\n")
	runYoby("catalog", "validate")

	// La herramienta de mise que se busca en el PATH del panel, y el archivo
	// donde el panel la anota (en /workspace/sandbox, que el usuario escribe).
	const panelOut = "/workspace/sandbox/panel-rg.txt"
	typeCheck := "command -v rg > " + panelOut + "\r"

	// 1. Con la configuración del perfil: open --here crea la sesión con fish.
	runPTYTypeAndDetach(t, binPath, []string{"open", wsName, "--here"}, baseEnv, "/workspace/repositories", typeCheck)
	cid := wsContainerID(t, wsName)
	assertZellijSession(t, cid, wsName, "con la configuración del perfil")

	out, err := exec.Command("docker", "exec", "-u", "yoby", cid, "cat", "/home/yoby/.config/zellij/config.kdl").CombinedOutput()
	if err != nil {
		t.Fatalf("leer el config.kdl generado: %v\n%s", err, out)
	}
	if !bytes.Contains(out, []byte("\ntheme \"dracula\"\n")) || bytes.Contains(out, []byte("{{")) {
		t.Fatalf("el config.kdl generado debía tener el tema de [vars] ya reemplazado:\n%s", out)
	}
	if shells := zellijPaneShells(t, cid); !slices.Contains(shells, "fish") || slices.Contains(shells, "bash") {
		t.Fatalf("los paneles debían correr fish; corren %v", shells)
	}
	out, err = exec.Command("docker", "exec", "-u", "yoby", cid, "cat", panelOut).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "/mise/installs/ripgrep/") {
		t.Fatalf("rg (capa de mise) debía estar en el PATH del panel de fish: %v\n%s", err, out)
	}

	// 2. El mismo perfil sin la entrada: el home conserva el archivo, pero una
	// sesión nueva vuelve a la configuración de la imagen, con bash.
	removeZellijSession(t, cid, wsName)
	writeFile("profile/config.toml", "[vars]\nzellij_theme = \"dracula\"\n")
	runPTYDetach(t, binPath, []string{"attach", wsName}, baseEnv)
	if err := exec.Command("docker", "exec", "-u", "yoby", cid, "test", "-f", "/home/yoby/.config/zellij/config.kdl").Run(); err != nil {
		t.Fatalf("el config.kdl del open anterior debía seguir en el home: %v", err)
	}
	if shells := zellijPaneShells(t, cid); !slices.Contains(shells, "bash") || slices.Contains(shells, "fish") {
		t.Fatalf("sin la entrada, los paneles debían correr bash; corren %v", shells)
	}
	_ = exec.Command("docker", "exec", "-u", "yoby", cid, "zellij", "kill-session", wsName).Run()
}

// removeZellijSession termina la sesión ws y borra su caché, y espera a que
// zellij list-sessions ya no la muestre, ni viva ni para resucitar: el attach
// siguiente crea una sesión nueva, no reconecta ni resucita la anterior.
func removeZellijSession(t *testing.T, cid, ws string) {
	t.Helper()
	zellij := func(args ...string) (string, error) {
		out, err := exec.Command("docker", append([]string{"exec", "-u", "yoby", cid, "zellij"}, args...)...).CombinedOutput()
		return string(out), err
	}
	// kill-session falla si la sesión ya no está viva, y delete-session si no
	// queda caché: lo que importa es el estado final, que se comprueba abajo.
	_, _ = zellij("kill-session", ws)
	deadline := time.Now().Add(15 * time.Second)
	for {
		_, _ = zellij("delete-session", "--force", ws)
		out, err := zellij("list-sessions", "--no-formatting")
		// Sin sesiones, list-sessions termina con error y lo dice; cualquier
		// otro error no confirma la ausencia.
		if err != nil && !strings.Contains(out, "No active zellij sessions found") {
			t.Fatalf("zellij list-sessions en %s: %v\n%s", cid, err, out)
		}
		present := false
		for _, line := range strings.Split(out, "\n") {
			if f := strings.Fields(line); len(f) > 0 && f[0] == ws {
				present = true
			}
		}
		if !present {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("la sesión %s seguía en zellij list-sessions tras borrarla:\n%s", ws, out)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// zellijPaneShells devuelve el nombre de los procesos hijos directos de los
// servidores de zellij del contenedor: las shells de los paneles.
func zellijPaneShells(t *testing.T, cid string) []string {
	t.Helper()
	out, err := exec.Command("docker", "exec", "-u", "yoby", cid, "sh", "-c",
		`for p in $(pgrep -x zellij); do ps -o comm= --ppid "$p"; done`).CombinedOutput()
	if err != nil {
		t.Fatalf("listar los procesos de los paneles: %v\n%s", err, out)
	}
	return strings.Fields(string(out))
}

// runIntegrationLanePTY verifica sesiones reales de zellij 0.46.1 para lanes
// bajo PTY (sin abrir terminales del escritorio): `lane open --here`,
// `attach --lane`, fallo sin resucitar tras muerte de sesión con caché y
// reapertura limpia con `--resume` tras cerrar con el contenedor apagado.
func runIntegrationLanePTY(t *testing.T, binPath, wsName, projName string) {
	work := t.TempDir()
	xdgDir := filepath.Join(work, "xdg")
	homeDir := filepath.Join(work, "home")
	runDir := filepath.Join(work, "run")
	cacheDir := filepath.Join(work, "cache")
	for _, d := range []string{xdgDir, homeDir, runDir, cacheDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeLocalExperienceChannel(xdgDir); err != nil {
		t.Fatal(err)
	}
	shortBase, err := os.MkdirTemp("", "yb-lpty-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortBase) })
	shortRoot := filepath.Join(shortBase, "r")

	gitCfgPath := filepath.Join(work, "gitconfig")
	gitCfg := "[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"
	if err := os.WriteFile(gitCfgPath, []byte(gitCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	isolatedBinDir := filepath.Join(work, "bin")
	pathVal, err := buildIsolatedPath(isolatedBinDir, isolatedPathOpts{
		yobyBin:       binPath,
		extraBinaries: []string{"docker", "bash"},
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

	// Crear un repo local y una llave dummy para clonar con workspace create.
	repoSrc := filepath.Join(work, "src-api")
	if err := os.MkdirAll(repoSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"commit", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repoSrc
		cmd.Env = baseEnv
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	keyPath := filepath.Join(work, "cliente_key")
	if out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-N", "", "-f", keyPath).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}

	runYoby := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(binPath, args...)
		cmd.Env = baseEnv
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("yoby %v falló: %v\n%s", args, err, out)
		}
		return string(out)
	}
	t.Cleanup(func() { cleanupWorkspace(wsName) })

	runYoby("init")
	runYoby("identity", "add", "cliente", "--key", keyPath)
	runYoby("project", "create", projName, "--identity", "cliente", "--repo", repoSrc)
	runYoby("target", "add", "laptop", "--this-machine", "--root", shortRoot)
	runYoby("workspace", "create", wsName, "--project", projName)

	// 1. Abrir la lane con --here bajo PTY y desconectar con Ctrl+o d.
	runPTYDetachExpecting(t, binPath, []string{"lane", "open", wsName, "fix-pty", "--here"}, baseEnv, "src-api")

	cid := wsContainerID(t, wsName)
	sockOut, err := exec.Command("docker", "exec", "-u", "yoby", cid, "cat", "/home/yoby/.local/state/yoby/lanes/fix-pty.sockdir").CombinedOutput()
	if err != nil {
		t.Fatalf("leer sockdir de fix-pty: %v\n%s", err, sockOut)
	}
	sockDir := strings.TrimSpace(string(sockOut))
	if !strings.HasPrefix(sockDir, "/tmp/yl/") {
		t.Fatalf("sockDir inesperado: %q", sockDir)
	}
	listOut, err := exec.Command("docker", "exec", "-u", "yoby", "-e", "ZELLIJ_SOCKET_DIR="+sockDir, cid,
		"zellij", "list-sessions", "--no-formatting").CombinedOutput()
	if err != nil || !strings.Contains(string(listOut), "lane--fix-pty") || strings.Contains(string(listOut), "(EXITED") {
		t.Fatalf("la sesión lane--fix-pty debe seguir viva: err=%v out=%q", err, string(listOut))
	}
	assertZellijCwd(t, cid, "/workspace/lanes/fix-pty/src-api")

	// 2. Reconectar con `yoby attach <ws> --lane fix-pty` bajo PTY y desconectar.
	runPTYDetachExpecting(t, binPath, []string{"attach", wsName, "--lane", "fix-pty"}, baseEnv, "src-api")

	// 2b. Carrera posterior a la validación (tanto en `attach --lane` como en `lane open --here`):
	// un wrapper de docker intercepta únicamente el `docker exec -it ... zellij attach --index 0`
	// final y mata/reemplaza la sesión justo antes de ejecutar el docker real.
	realDocker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatalf("LookPath(docker): %v", err)
	}
	raceBinDir := filepath.Join(work, "race-bin")
	racePath, err := buildIsolatedPath(raceBinDir, isolatedPathOpts{
		yobyBin:       binPath,
		extraBinaries: []string{"docker", "bash"},
	})
	if err != nil {
		t.Fatalf("buildIsolatedPath(race): %v", err)
	}
	raceWrapper := fmt.Sprintf(`#!/bin/sh
if [ -n "$YOBY_RACE_TRIGGER" ] && [ -f "$YOBY_RACE_TRIGGER" ] && [ "$1" = "exec" ] && [ "$2" = "-it" ]; then
  case " $* " in
    *" zellij attach --index 0 "*)
      rm -f "$YOBY_RACE_TRIGGER"
      sock=""
      for a in "$@"; do
        case "$a" in
          ZELLIJ_SOCKET_DIR=*) sock="${a#ZELLIJ_SOCKET_DIR=}" ;;
        esac
      done
      if [ -z "$sock" ] || [ -z "$YOBY_RACE_CID" ]; then
        printf 'falta sock (%%s) o cid (%%s)\n' "$sock" "$YOBY_RACE_CID" > "$YOBY_RACE_ERR"
        exit 1
      fi
      kill_out=$(%q exec -u yoby -e "ZELLIJ_SOCKET_DIR=$sock" "$YOBY_RACE_CID" zellij kill-session lane--fix-pty 2>&1)
      kill_rc=$?
      if [ "$kill_rc" -ne 0 ]; then
        printf 'kill-session falló (rc=%%d) en %%s: %%s\n' "$kill_rc" "$sock" "$kill_out" > "$YOBY_RACE_ERR"
        exit 1
      fi
      stopped=0
      i=0
      while [ "$i" -lt 80 ]; do
        out=$(%q exec -u yoby -e "ZELLIJ_SOCKET_DIR=$sock" "$YOBY_RACE_CID" zellij list-sessions --no-formatting 2>&1)
        rc=$?
        if [ "$rc" -eq 0 ]; then
          found_live=0
          found_exited=0
          old_ifs=$IFS
          IFS='
'
          for l in $out; do
            first=$(IFS=$old_ifs; set -- $l; printf '%%s' "$1")
            if [ "$first" = "lane--fix-pty" ]; then
              case "$l" in
                *"(EXITED"*) found_exited=1 ;;
                *) found_live=1 ;;
              esac
            fi
          done
          IFS=$old_ifs
          if [ "$found_live" -eq 0 ]; then
            stopped=1
            break
          fi
          sleep 0.05
        elif [ "$rc" -eq 1 ]; then
          trimmed=$(printf '%%s' "$out" | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//')
          if [ "$trimmed" = "No active zellij sessions found." ]; then
            stopped=1
            break
          fi
          printf 'list-sessions falló (rc=%%d) en %%s: %%s\n' "$rc" "$sock" "$out" > "$YOBY_RACE_ERR"
          exit 1
        else
          printf 'list-sessions falló inesperadamente (rc=%%d) en %%s: %%s\n' "$rc" "$sock" "$out" > "$YOBY_RACE_ERR"
          exit 1
        fi
        i=$((i + 1))
      done
      if [ "$stopped" -ne 1 ]; then
        printf 'la sesión no terminó antes del exec en %%s: %%s\n' "$sock" "$out" > "$YOBY_RACE_ERR"
        exit 1
      fi
      ;;
  esac
fi
exec %q "$@"
`, realDocker, realDocker, realDocker)
	if err := os.Remove(filepath.Join(raceBinDir, "docker")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(raceBinDir, "docker"), []byte(raceWrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	assertLaneSessionNotAlive := func(label, sDir string) {
		t.Helper()
		out, listErr := exec.Command("docker", "exec", "-u", "yoby", "-e", "ZELLIJ_SOCKET_DIR="+sDir, cid,
			"zellij", "list-sessions", "--no-formatting").CombinedOutput()
		text := string(out)
		if listErr != nil {
			var exitErr *exec.ExitError
			trimmed := strings.TrimSpace(text)
			if !errors.As(listErr, &exitErr) || exitErr.ExitCode() != 1 ||
				trimmed != "No active zellij sessions found." {
				t.Fatalf("%s: fallo observando zellij en %s: %v\n%s", label, sDir, listErr, text)
			}
			return
		}
		for _, rawLine := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
			line := strings.TrimSpace(rawLine)
			fields := strings.Fields(line)
			if len(fields) > 0 && fields[0] == "lane--fix-pty" && !strings.Contains(line, "(EXITED") {
				t.Fatalf("%s resucitó la sesión en %s (línea=%q):\n%s", label, sDir, line, text)
			}
		}
	}
	wantSuggestion := fmt.Sprintf("yoby lane open %s fix-pty", wsName)
	runWithPostValidationRace := func(label string, args []string, curSock string) {
		t.Helper()
		trigger := filepath.Join(work, "race-"+label+".flag")
		errFile := filepath.Join(work, "race-"+label+".err")
		if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		raceEnv := make([]string, 0, len(baseEnv)+3)
		for _, kv := range baseEnv {
			if strings.HasPrefix(kv, "PATH=") {
				raceEnv = append(raceEnv, "PATH="+racePath)
			} else {
				raceEnv = append(raceEnv, kv)
			}
		}
		raceEnv = append(raceEnv, "YOBY_RACE_TRIGGER="+trigger, "YOBY_RACE_CID="+cid, "YOBY_RACE_ERR="+errFile)
		exitCode, out, err := runPTYExpectFailure(t, binPath, args, raceEnv)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if errData, readErr := os.ReadFile(errFile); readErr == nil {
			t.Fatalf("%s: el wrapper reportó error al matar/confirmar cierre de sesión: %s", label, strings.TrimSpace(string(errData)))
		}
		if _, err := os.Stat(trigger); !os.IsNotExist(err) {
			t.Fatalf("%s: el wrapper no interceptó el docker exec -it final", label)
		}
		if exitCode != 1 {
			t.Fatalf("%s: código de salida = %d, esperaba 1\nsalida:\n%s", label, exitCode, out)
		}
		if !strings.Contains(out, wantSuggestion) {
			t.Fatalf("%s: la salida no sugiere %q:\n%s", label, wantSuggestion, out)
		}
		assertLaneSessionNotAlive(label, curSock)
	}
	// Carrera en `attach --lane`: la sesión está viva en el preflight y muere justo antes del exec -it.
	runWithPostValidationRace("attach-race", []string{"attach", wsName, "--lane", "fix-pty"}, sockDir)

	// Reabrir sesión viva (lane open --here) con carrera justo antes del exec -it final:
	// debe preparar una sesión nueva y luego fallar al morir justo antes del attach --index 0.
	runWithPostValidationRace("open-here-race", []string{"lane", "open", wsName, "fix-pty", "--here"}, sockDir)
	sockAfterRace, err := exec.Command("docker", "exec", "-u", "yoby", cid, "cat", "/home/yoby/.local/state/yoby/lanes/fix-pty.sockdir").CombinedOutput()
	if err != nil {
		t.Fatalf("leer sockdir tras open-here-race: %v\n%s", err, sockAfterRace)
	}
	sockDir = strings.TrimSpace(string(sockAfterRace))
	if !strings.HasPrefix(sockDir, "/tmp/yl/") {
		t.Fatalf("sockDir tras open-here-race inesperado: %q", sockDir)
	}
	// Confirmar que la sesión nueva tampoco fue resucitada tras morir en la carrera.
	assertLaneSessionNotAlive("open-here-race-new", sockDir)

	// 3. Con la sesión ya muerta en caché antes del preflight, `attach --lane` también
	// debe fallar con código 1, sugerir `lane open` y no resucitarla.
	exitCode, out, err := runPTYExpectFailure(t, binPath, []string{"attach", wsName, "--lane", "fix-pty"}, baseEnv)
	if err != nil {
		t.Fatal(err)
	}
	if exitCode != 1 || !strings.Contains(out, wantSuggestion) {
		t.Fatalf("attach --lane con sesión en caché: exit=%d, esperaba 1 y sugerencia %q:\n%s", exitCode, wantSuggestion, out)
	}
	assertLaneSessionNotAlive("attach-cached", sockDir)

	// 4. Detener el contenedor, cerrar la lane con contenedor apagado y reabrirla con --resume --here.
	if out, err := exec.Command("docker", "stop", "-t", "1", cid).CombinedOutput(); err != nil {
		t.Fatalf("docker stop: %v\n%s", err, out)
	}
	runYoby("lane", "close", wsName, "fix-pty")
	runPTYDetachExpecting(t, binPath, []string{"lane", "open", wsName, "fix-pty", "--resume", "--here"}, baseEnv, "src-api")
	assertZellijCwd(t, cid, "/workspace/lanes/fix-pty/src-api")

	// 4a. Pi A2 con Docker y zellij reales: si el directorio de referencias no se
	// puede atravesar (chmod 0000), `lane close` DEBE fallar con lane.session_failed
	// y conservar tanto la sesión viva como el worktree.
	if out, err := exec.Command("docker", "exec", "-u", "yoby", cid, "chmod", "0000", "/home/yoby/.local/state/yoby/lanes").CombinedOutput(); err != nil {
		t.Fatalf("chmod 0000 lanes state: %v\n%s", err, out)
	}
	closeNoSearchCmd := exec.Command(binPath, "lane", "close", wsName, "fix-pty", "--json")
	closeNoSearchCmd.Env = baseEnv
	closeNoSearchOut, closeNoSearchErr := closeNoSearchCmd.CombinedOutput()
	if out, err := exec.Command("docker", "exec", "-u", "yoby", cid, "chmod", "0700", "/home/yoby/.local/state/yoby/lanes").CombinedOutput(); err != nil {
		t.Fatalf("chmod 0700 lanes state (tras 0000): %v\n%s", err, out)
	}
	if closeNoSearchErr == nil || !strings.Contains(string(closeNoSearchOut), `"code":"lane.session_failed"`) {
		t.Fatalf("lane close con directorio 0000 debía fallar con lane.session_failed: err=%v\n%s", closeNoSearchErr, string(closeNoSearchOut))
	}
	if _, statErr := os.Stat(filepath.Join(shortRoot, "workspaces", wsName, "lanes", "fix-pty", "src-api")); statErr != nil {
		t.Fatalf("el worktree debía conservarse cuando no se pudo observar la sesión: %v", statErr)
	}
	// La sesión debe seguir viva tras el rechazo.
	sockResumedOut, err := exec.Command("docker", "exec", "-u", "yoby", cid, "cat", "/home/yoby/.local/state/yoby/lanes/fix-pty.sockdir").CombinedOutput()
	if err != nil {
		t.Fatalf("leer sockdir tras 0000: %v\n%s", err, sockResumedOut)
	}
	sockResumed := strings.TrimSpace(string(sockResumedOut))
	liveAfterNoSearch, err := exec.Command("docker", "exec", "-u", "yoby", "-e", "ZELLIJ_SOCKET_DIR="+sockResumed, cid,
		"zellij", "list-sessions", "--no-formatting").CombinedOutput()
	if err != nil || !strings.Contains(string(liveAfterNoSearch), "lane--fix-pty") || strings.Contains(string(liveAfterNoSearch), "(EXITED") {
		t.Fatalf("la sesión debía seguir viva tras el fallo de observación (0000): err=%v out=%q", err, string(liveAfterNoSearch))
	}

	// 4a2. Pi Media 1b: truncar `.sockdir` a 0 bytes con sesión viva -> `lane close`
	// debe fallar con lane.session_failed y conservar sesión y checkout.
	if out, err := exec.Command("docker", "exec", "-u", "yoby", cid, "sh", "-c", `: > /home/yoby/.local/state/yoby/lanes/fix-pty.sockdir`).CombinedOutput(); err != nil {
		t.Fatalf("truncar sockdir: %v\n%s", err, out)
	}
	closeEmptyRefCmd := exec.Command(binPath, "lane", "close", wsName, "fix-pty", "--json")
	closeEmptyRefCmd.Env = baseEnv
	closeEmptyRefOut, closeEmptyRefErr := closeEmptyRefCmd.CombinedOutput()
	// Restaurar referencia para el paso 4b siguiente.
	if out, err := exec.Command("docker", "exec", "-u", "yoby", cid, "sh", "-c", `printf '%s\n' "$1" > /home/yoby/.local/state/yoby/lanes/fix-pty.sockdir`, "sh", sockResumed).CombinedOutput(); err != nil {
		t.Fatalf("restaurar sockdir: %v\n%s", err, out)
	}
	if closeEmptyRefErr == nil || !strings.Contains(string(closeEmptyRefOut), `"code":"lane.session_failed"`) {
		t.Fatalf("lane close con .sockdir vacío debía fallar con lane.session_failed: err=%v\n%s", closeEmptyRefErr, string(closeEmptyRefOut))
	}
	if _, statErr := os.Stat(filepath.Join(shortRoot, "workspaces", wsName, "lanes", "fix-pty", "src-api")); statErr != nil {
		t.Fatalf("el worktree debía conservarse tras .sockdir vacío: %v", statErr)
	}

	// 4b. R7 con Docker y zellij reales: si el directorio de referencias no admite
	// escritura, `lane close --json` detiene zellij, falla al borrar la referencia,
	// informa session_stopped=true y pending_worktrees y conserva el checkout.
	if out, err := exec.Command("docker", "exec", "-u", "yoby", cid, "chmod", "0500", "/home/yoby/.local/state/yoby/lanes").CombinedOutput(); err != nil {
		t.Fatalf("chmod 0500 lanes state: %v\n%s", err, out)
	}
	closeFailCmd := exec.Command(binPath, "lane", "close", wsName, "fix-pty", "--json")
	closeFailCmd.Env = baseEnv
	closeFailOut, closeFailErr := closeFailCmd.CombinedOutput()
	// Restaurar permisos de inmediato para que la limpieza posterior funcione.
	if out, err := exec.Command("docker", "exec", "-u", "yoby", cid, "chmod", "0700", "/home/yoby/.local/state/yoby/lanes").CombinedOutput(); err != nil {
		t.Fatalf("chmod 0700 lanes state: %v\n%s", err, out)
	}
	if closeFailErr == nil {
		t.Fatalf("lane close con referencia no borrable debía fallar, pero salió con 0:\n%s", string(closeFailOut))
	}
	closeFailText := string(closeFailOut)
	if !strings.Contains(closeFailText, `"code":"lane.session_failed"`) ||
		!strings.Contains(closeFailText, `"session_stopped":true`) ||
		!strings.Contains(closeFailText, `"pending_worktrees"`) {
		t.Fatalf("lane close tras fallo de limpieza no reportó estado parcial esperado:\n%s", closeFailText)
	}
	if _, statErr := os.Stat(filepath.Join(shortRoot, "workspaces", wsName, "lanes", "fix-pty", "src-api")); statErr != nil {
		t.Fatalf("el worktree debía conservarse tras el fallo de limpieza de referencia: %v", statErr)
	}

	// 5. Cerrar la lane con contenedor en marcha y comprobar limpieza.
	runYoby("lane", "close", wsName, "fix-pty")
}

func runPTYExpectFailure(t *testing.T, binPath string, args, env []string) (int, string, error) {
	t.Helper()
	master, slave := openLinuxPTY(t)
	defer func() { _ = master.Close() }()

	cmd := exec.Command(binPath, args...)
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
		return 0, "", fmt.Errorf("iniciar %v bajo PTY: %w", args, err)
	}
	_ = slave.Close()

	var mu sync.Mutex
	var buf bytes.Buffer
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		tmp := make([]byte, 4096)
		for {
			n, err := master.Read(tmp)
			if n > 0 {
				mu.Lock()
				buf.Write(tmp[:n])
				mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()
	select {
	case err := <-done:
		_ = master.Close()
		<-readDone
		mu.Lock()
		out := buf.String()
		mu.Unlock()
		if err == nil {
			return 0, out, fmt.Errorf("yoby %v debía fallar, pero salió con 0:\n%s", args, out)
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode(), out, nil
		}
		return -1, out, fmt.Errorf("yoby %v falló sin ExitError: %w\n%s", args, err, out)
	case <-time.After(90 * time.Second):
		_ = cmd.Process.Kill()
		_ = master.Close()
		<-readDone
		mu.Lock()
		out := buf.String()
		mu.Unlock()
		return -1, out, fmt.Errorf("yoby %v no terminó a tiempo:\n%s", args, out)
	}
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
	runPTYDetachExpecting(t, bin, args, env, "/workspace/repositories")
}

func runPTYDetachExpecting(t *testing.T, bin string, args []string, env []string, readyMarker string) {
	t.Helper()
	runPTYTypeAndDetach(t, bin, args, env, readyMarker, "")
}

// runPTYTypeAndDetach es como runPTYDetachExpecting, pero antes de desconectar
// escribe input en el panel de la sesión (si no está vacío), como si lo
// tecleara el usuario.
func runPTYTypeAndDetach(t *testing.T, bin string, args []string, env []string, readyMarker, input string) {
	t.Helper()
	runPTYWhileAttached(t, bin, args, env, readyMarker, func(master *os.File) {
		if input == "" {
			return
		}
		if _, err := master.Write([]byte(input)); err != nil {
			t.Fatalf("escribir en el panel: %v", err)
		}
		time.Sleep(1500 * time.Millisecond)
	})
}

// runPTYWhileAttached conecta args bajo un PTY, espera a que la sesión esté
// lista, corre during con la terminal todavía conectada y después se
// desconecta con Ctrl+o d.
func runPTYWhileAttached(t *testing.T, bin string, args []string, env []string, readyMarker string, during func(master *os.File)) {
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
		if strings.Contains(snap, "Zellij (") && strings.Contains(snap, readyMarker) {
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
	during(master)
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
	case <-time.After(90 * time.Second):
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

// testAgent es el ssh-agent de prueba que publica `testagent` en la carpeta
// del agente del perfil, como lo hace yoby.
type testAgent struct {
	cmd *exec.Cmd
	dir string
}

func (a *testAgent) stop() {
	if a.cmd == nil {
		return
	}
	_ = a.cmd.Process.Kill()
	_ = a.cmd.Wait()
	_ = os.Remove(filepath.Join(a.dir, "agent.sock"))
	_ = os.Remove(filepath.Join(a.dir, "agent-local.sock"))
	a.cmd = nil
}

// cmdTestAgent arranca (`start <carpeta> <llave>`) un ssh-agent de prueba en
// <carpeta>/agent-local.sock, con el enlace relativo agent.sock y la llave
// cargada, o lo detiene (`stop`) y borra sus archivos.
func cmdTestAgent(ts *testscript.TestScript, neg bool, args []string) {
	state := ts.Value("testAgent").(*testAgent)
	switch {
	case !neg && len(args) == 3 && args[0] == "start":
		if state.cmd != nil {
			ts.Fatalf("el agente de prueba ya está en marcha")
		}
		dir, key := args[1], ts.MkAbs(args[2])
		if err := os.MkdirAll(dir, 0o700); err != nil {
			ts.Fatalf("crear la carpeta del agente: %v", err)
		}
		sock := filepath.Join(dir, "agent-local.sock")
		cmd := exec.Command("ssh-agent", "-D", "-a", sock)
		if err := cmd.Start(); err != nil {
			ts.Fatalf("arrancar ssh-agent: %v", err)
		}
		state.cmd, state.dir = cmd, dir
		ts.Defer(state.stop)
		deadline := time.Now().Add(5 * time.Second)
		for {
			if info, err := os.Lstat(sock); err == nil && info.Mode()&os.ModeSocket != 0 {
				break
			}
			if time.Now().After(deadline) {
				ts.Fatalf("ssh-agent no creó %s", sock)
			}
			time.Sleep(20 * time.Millisecond)
		}
		link := filepath.Join(dir, "agent.sock")
		if err := os.Symlink("agent-local.sock", link); err != nil {
			ts.Fatalf("enlazar agent.sock: %v", err)
		}
		add := exec.Command("ssh-add", key)
		add.Env = append(os.Environ(), "SSH_AUTH_SOCK="+link, "SSH_ASKPASS_REQUIRE=never")
		add.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if out, err := add.CombinedOutput(); err != nil {
			ts.Fatalf("ssh-add %s: %v\n%s", key, err, out)
		}
	case !neg && len(args) == 1 && args[0] == "stop":
		state.stop()
	default:
		ts.Fatalf("uso: testagent start <carpeta> <llave> | testagent stop")
	}
}

// cmdSnapDir guarda en <archivo> el estado de <carpeta>: cada entrada, en
// orden, con su tipo y su contenido o el destino de su enlace.
func cmdSnapDir(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 2 {
		ts.Fatalf("uso: snapdir <carpeta> <archivo>")
	}
	root := ts.MkAbs(args[0])
	var lines []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		info, err := d.Info()
		if err != nil {
			return err
		}
		mode := info.Mode()
		switch {
		case mode&os.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			lines = append(lines, fmt.Sprintf("%s enlace -> %s", rel, target))
		case mode.IsDir():
			lines = append(lines, fmt.Sprintf("%s carpeta %o", rel, mode.Perm()))
		case mode.IsRegular():
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			lines = append(lines, fmt.Sprintf("%s archivo %o %q", rel, mode.Perm(), data))
		default:
			lines = append(lines, fmt.Sprintf("%s %s", rel, mode.Type()))
		}
		return nil
	})
	if err != nil {
		ts.Fatalf("recorrer %s: %v", root, err)
	}
	if err := os.WriteFile(ts.MkAbs(args[1]), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		ts.Fatalf("guardar el estado de %s: %v", root, err)
	}
}

// cmdLegacyContainer reemplaza el contenedor del workspace por uno con los
// montajes de antes del ADR-0022: la carpeta del agente SSH en
// user/identities/<perfil>/agent/, con escritura y dentro de la del perfil.
// Guarda en <archivo-desde> el momento anterior a crearlo, para docker events.
func cmdLegacyContainer(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 2 {
		ts.Fatalf("uso: legacycontainer <ws> <archivo-desde>")
	}
	ws := args[0]
	root := ts.Getenv("YOBY_TEST_ROOT")
	dir := filepath.Join(root, "workspaces", ws, ".yoby")
	data, err := os.ReadFile(filepath.Join(dir, "compose.json"))
	if err != nil {
		ts.Fatalf("leer compose.json: %v", err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		ts.Fatalf("parsear compose.json: %v", err)
	}
	oldAgentDir := filepath.Join(root, "user", "identities", "cliente", "agent")
	found := 0
	for _, svc := range cfg["services"].(map[string]any) {
		for _, v := range svc.(map[string]any)["volumes"].([]any) {
			vol := v.(map[string]any)
			if vol["target"] == "/run/yoby/agent" {
				vol["source"] = strings.ReplaceAll(oldAgentDir, "$", "$$")
				delete(vol, "read_only")
				found++
			}
		}
	}
	if found != 1 {
		ts.Fatalf("esperaba un montaje de /run/yoby/agent, encontró %d", found)
	}
	legacy, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		ts.Fatalf("%v", err)
	}
	legacyPath := ts.MkAbs("legacy-compose.json")
	if err := os.WriteFile(legacyPath, legacy, 0o644); err != nil {
		ts.Fatalf("escribir la configuración anterior: %v", err)
	}
	if err := os.MkdirAll(oldAgentDir, 0o700); err != nil {
		ts.Fatalf("crear la carpeta vieja del agente: %v", err)
	}
	since := time.Now().Add(-time.Second)
	if err := os.WriteFile(ts.MkAbs(args[1]), []byte(fmt.Sprintf("%d.%09d\n", since.Unix(), since.Nanosecond())), 0o644); err != nil {
		ts.Fatalf("%v", err)
	}
	project := "yoby-" + strconv.Itoa(os.Getuid()) + "-" + ws
	if out, err := exec.Command("docker", "compose", "-p", project, "-f", legacyPath,
		"--env-file", filepath.Join(dir, "compose.env"), "--project-directory", dir,
		"up", "-d", "--wait", "--force-recreate").CombinedOutput(); err != nil {
		ts.Fatalf("crear el contenedor con los montajes anteriores: %v\n%s", err, out)
	}
}

// cmdCheckRunning comprueba que el contenedor del workspace esté en marcha
// (o, negado, detenido).
func cmdCheckRunning(ts *testscript.TestScript, neg bool, args []string) {
	if len(args) != 1 {
		ts.Fatalf("uso: [!] checkrunning <ws>")
	}
	cid := findSingleWSContainer(ts, args[0])
	out, err := exec.Command("docker", "inspect", "--format", "{{.State.Running}}", cid).CombinedOutput()
	if err != nil {
		ts.Fatalf("docker inspect %s: %v\n%s", cid, err, out)
	}
	if running := strings.TrimSpace(string(out)) == "true"; running == neg {
		ts.Fatalf("el contenedor %s: en marcha = %v, negación = %v", cid, running, neg)
	}
}

// cmdCheckNoStart comprueba con docker events, ordenados por TimeNano, que el
// contenedor guardado en <archivo-cid> arrancó una sola vez antes de detenerse
// y que después fue eliminado sin volver a arrancar.
func cmdCheckNoStart(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 2 {
		ts.Fatalf("uso: checknostart <archivo-cid> <archivo-desde>")
	}
	read := func(name string) string {
		data, err := os.ReadFile(ts.MkAbs(name))
		if err != nil {
			ts.Fatalf("leer %s: %v", name, err)
		}
		return strings.TrimSpace(string(data))
	}
	cid, since := read(args[0]), read(args[1])
	now := time.Now()
	out, err := exec.Command("docker", "events",
		"--since", since, "--until", fmt.Sprintf("%d.%09d", now.Unix(), now.Nanosecond()),
		"--filter", "type=container", "--filter", "container="+cid,
		"--format", "{{.TimeNano}} {{.Action}}").CombinedOutput()
	if err != nil {
		ts.Fatalf("docker events: %v\n%s", err, out)
	}
	type event struct {
		nano   int64
		action string
	}
	var events []event
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		nanoText, action, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		nano, err := strconv.ParseInt(nanoText, 10, 64)
		if err != nil {
			ts.Fatalf("evento sin TimeNano: %q", line)
		}
		switch action {
		case "start", "die", "destroy":
			events = append(events, event{nano, action})
		}
	}
	slices.SortStableFunc(events, func(a, b event) int {
		switch {
		case a.nano < b.nano:
			return -1
		case a.nano > b.nano:
			return 1
		}
		return 0
	})
	var actions []string
	for _, e := range events {
		actions = append(actions, e.action)
	}
	ts.Logf("eventos de %s: %v", cid, actions)
	starts, firstDie := 0, -1
	for i, a := range actions {
		switch a {
		case "start":
			starts++
			if firstDie >= 0 {
				ts.Fatalf("el contenedor %s volvió a arrancar después de detenerse: %v", cid, actions)
			}
		case "die":
			if firstDie < 0 {
				firstDie = i
			}
		}
	}
	if starts != 1 || firstDie < 0 || len(actions) == 0 || actions[len(actions)-1] != "destroy" {
		ts.Fatalf("esperaba un start, un die y al final un destroy para %s, obtuvo %v", cid, actions)
	}
}

// runIntegrationWorktreePTY prueba `attach --worktree` con Docker real
// (ADR-0046): la sesión propia del worktree se crea en su carpeta, sobrevive a
// la desconexión, se reutiliza al volver, y `worktree delete` la termina sin
// tocar la sesión del workspace.
func runIntegrationWorktreePTY(t *testing.T, binPath, wsName, projName string) {
	work := t.TempDir()
	xdgDir := filepath.Join(work, "xdg")
	homeDir := filepath.Join(work, "home")
	runDir := filepath.Join(work, "run")
	cacheDir := filepath.Join(work, "cache")
	for _, d := range []string{xdgDir, homeDir, runDir, cacheDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeLocalExperienceChannel(xdgDir); err != nil {
		t.Fatal(err)
	}
	shortBase, err := os.MkdirTemp("", "yb-wpty-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortBase) })
	shortRoot := filepath.Join(shortBase, "r")
	gitCfgPath := filepath.Join(work, "gitconfig")
	gitCfg := "[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"
	if err := os.WriteFile(gitCfgPath, []byte(gitCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	pathVal, err := buildIsolatedPath(filepath.Join(work, "bin"), isolatedPathOpts{
		yobyBin:       binPath,
		extraBinaries: []string{"docker", "bash"},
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
	repoSrc := filepath.Join(work, "src-api")
	if err := os.MkdirAll(repoSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-b", "main"}, {"commit", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repoSrc
		cmd.Env = baseEnv
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	keyPath := filepath.Join(work, "cliente_key")
	if out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-N", "", "-f", keyPath).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	runYoby := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(binPath, args...)
		cmd.Env = baseEnv
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("yoby %v falló: %v\n%s", args, err, out)
		}
		return string(out)
	}
	t.Cleanup(func() { cleanupWorkspace(wsName) })

	runYoby("init")
	runYoby("identity", "add", "cliente", "--key", keyPath)
	runYoby("project", "create", projName, "--identity", "cliente", "--repo", repoSrc)
	runYoby("target", "add", "laptop", "--this-machine", "--root", shortRoot)
	runYoby("workspace", "create", wsName, "--project", projName)

	// La sesión del workspace, y después la del worktree, en su carpeta.
	runPTYDetachExpecting(t, binPath, []string{"open", wsName, "--here"}, baseEnv, "src-api")
	runYoby("worktree", "create", wsName, "fix-pty")
	runPTYDetachExpecting(t, binPath, []string{"attach", wsName, "--worktree", "fix-pty"}, baseEnv, "src-api")

	cid := wsContainerID(t, wsName)
	const stateFile = "/home/yoby/.local/state/yoby/worktrees/fix-pty.sockdir"
	sessions := func() string {
		t.Helper()
		out, err := exec.Command("docker", "exec", "-u", "yoby", cid, "sh", "-c",
			`ZELLIJ_SOCKET_DIR="$(cat `+stateFile+`)" zellij list-sessions --no-formatting`).CombinedOutput()
		if err != nil {
			t.Fatalf("listar las sesiones del worktree: %v\n%s", err, out)
		}
		return string(out)
	}
	if out := sessions(); !strings.Contains(out, "worktree--fix-pty") || strings.Contains(out, "(EXITED") {
		t.Fatalf("la sesión worktree--fix-pty debe seguir viva: %q", out)
	}
	// Los procesos de la sesión del worktree corren en su carpeta.
	const cwdScript = `for d in /proc/[0-9]*; do
  [ "$d" = "/proc/$$" ] && continue
  { tr '\0' '\n' < "$d/environ"; } 2>/dev/null | grep -qx 'ZELLIJ_SESSION_NAME=worktree--fix-pty' && readlink "$d/cwd"
done; true`
	out, err := exec.Command("docker", "exec", "-u", "yoby", cid, "sh", "-c", cwdScript).CombinedOutput()
	cwds := strings.Fields(string(out))
	if err != nil || len(cwds) == 0 {
		t.Fatalf("procesos de la sesión del worktree: %v %q", err, out)
	}
	for _, cwd := range cwds {
		if cwd != "/workspace/worktrees/fix-pty/src-api" {
			t.Fatalf("la sesión del worktree corre en %q (todas: %v)", cwd, cwds)
		}
	}
	if list := runYoby("worktree", "list", wsName, "--json"); !strings.Contains(list, `"session":"alive"`) {
		t.Fatalf("worktree list: %s", list)
	}

	// Volver a conectarse reutiliza la misma sesión: una nueva tendría otra
	// carpeta de sockets aleatoria en su referencia.
	ref := func() string {
		t.Helper()
		out, err := exec.Command("docker", "exec", "-u", "yoby", cid, "cat", stateFile).CombinedOutput()
		if err != nil {
			t.Fatalf("leer la referencia de la sesión: %v\n%s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	before := ref()
	runPTYDetachExpecting(t, binPath, []string{"attach", wsName, "--worktree", "fix-pty"}, baseEnv, "src-api")
	if after := ref(); after != before {
		t.Fatalf("la sesión cambió al reconectar: %q → %q", before, after)
	}
	if out := sessions(); !strings.Contains(out, "worktree--fix-pty") || strings.Contains(out, "(EXITED") {
		t.Fatalf("la sesión worktree--fix-pty debe seguir viva: %q", out)
	}

	// Borrar el worktree termina su sesión; la del workspace sigue viva.
	runYoby("worktree", "delete", wsName, "fix-pty", "--yes")
	if out, err := exec.Command("docker", "exec", "-u", "yoby", cid, "test", "-e", stateFile).CombinedOutput(); err == nil {
		t.Fatalf("quedó la referencia de la sesión del worktree: %s", out)
	}
	out, err = exec.Command("docker", "exec", "-u", "yoby", cid, "sh", "-c", cwdScript).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "" {
		t.Fatalf("quedaron procesos de la sesión del worktree: %v %q", err, out)
	}
	ws, err := exec.Command("docker", "exec", "-u", "yoby", cid, "zellij", "list-sessions", "--no-formatting").CombinedOutput()
	if err != nil || !strings.Contains(string(ws), wsName) || strings.Contains(string(ws), "(EXITED") {
		t.Fatalf("la sesión del workspace debía seguir viva: %v %q", err, ws)
	}
}
