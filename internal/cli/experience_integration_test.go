package cli_test

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// IDs del usuario `yoby` en la imagen de experiencia (experience/Dockerfile).
const (
	experienceImageUID = 1000
	experienceImageGID = 1000
	adjustedID         = 1234
)

// TestIntegrationExperienceUID prueba el entrypoint de la imagen de experiencia
// (ADR-0013): con YOBY_UID y YOBY_GID ajusta el usuario `yoby`, le da la
// propiedad del home y de los padres de los puntos de montaje, y no cambia el
// dueño de ninguna carpeta montada ni de lo que tiene dentro, tampoco de una
// montada bajo el home.
//
// Construye la imagen con una referencia propia de la ejecución (no toca
// localhost/yoby/experience:dev) y borra sus contenedores y esa referencia al
// terminar.
func TestIntegrationExperienceUID(t *testing.T) {
	if os.Getenv("YOBY_INTEGRATION") != "1" {
		t.Skip("test de integración omitido (define YOBY_INTEGRATION=1 para ejecutarlo)")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("test de integración omitido: docker no está en el PATH")
	}
	if out, err := exec.Command("docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		t.Skipf("test de integración omitido: el daemon de Docker no responde: %v (%s)", err, strings.TrimSpace(string(out)))
	}

	run := randomRunPrefix()
	image := "localhost/yoby/experience-it:" + run
	label := "yoby.test=" + run

	buildCmd := exec.Command("docker", "build", "-q", "-t", image, "--label", label,
		filepath.Join(findModuleRoot(t), "experience"))
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("docker build de la imagen de experiencia falló: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		if out, err := exec.Command("docker", "image", "rm", image).CombinedOutput(); err != nil {
			t.Logf("no se pudo borrar %s: %v (%s)", image, err, strings.TrimSpace(string(out)))
		}
	})

	cases := []struct {
		name     string
		uid, gid int
		env      bool
	}{
		{name: "sin-variables", uid: experienceImageUID, gid: experienceImageGID, env: false},
		{name: "solo-uid", uid: adjustedID, gid: experienceImageGID, env: true},
		{name: "solo-gid", uid: experienceImageUID, gid: adjustedID, env: true},
		{name: "uid-y-gid", uid: adjustedID, gid: adjustedID, env: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runExperienceUIDCase(t, image, label, run+"-"+tc.name, tc.uid, tc.gid, tc.env)
		})
	}

	t.Run("reintento-tras-corte", func(t *testing.T) {
		runExperienceInterruptedCase(t, image, label, run+"-corte")
	})

	t.Run("worktrees-relativos", func(t *testing.T) {
		runExperienceRelativeWorktreesCase(t, image, label, run+"-lanes")
	})
}

// runExperienceInterruptedCase corta el primer arranque a mitad del ajuste (un
// `find` falso que falla la primera vez, como un contenedor detenido durante el
// recorrido) y comprueba que el siguiente arranque termina el ajuste en vez de
// dar por buenos los IDs: el contenedor no puede quedar listo con el home y los
// padres de los montajes todavía con los IDs de la imagen.
func runExperienceInterruptedCase(t *testing.T, image, label, name string) {
	fakeBin := t.TempDir()
	script := "#!/bin/sh\nif [ ! -e /opt/fakefind/cortado ]; then : > /opt/fakefind/cortado; exit 1; fi\nexec /usr/bin/find \"$@\"\n"
	if err := os.WriteFile(filepath.Join(fakeBin, "find"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	// El marcador lo crea root en el contenedor; abrir la carpeta para que el
	// usuario del host pueda borrarlo al limpiar.
	if err := os.Chmod(fakeBin, 0o777); err != nil {
		t.Fatal(err)
	}

	want := fmt.Sprintf("%d:%d", adjustedID, adjustedID)
	out, err := exec.Command("docker", "create", "--init", "--name", name, "--label", label,
		"-e", fmt.Sprintf("YOBY_UID=%d", adjustedID), "-e", fmt.Sprintf("YOBY_GID=%d", adjustedID),
		"-e", "PATH=/opt/fakefind:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"--mount", "type=bind,src="+fakeBin+",dst=/opt/fakefind",
		image).CombinedOutput()
	if err != nil {
		t.Fatalf("docker create falló: %v\n%s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })

	// Primer arranque: el entrypoint falla en el recorrido y el contenedor termina.
	if out, err := exec.Command("docker", "start", "-a", name).CombinedOutput(); err == nil {
		t.Fatalf("el primer arranque debía fallar en el recorrido; terminó bien:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(fakeBin, "cortado")); err != nil {
		t.Fatalf("el find falso no llegó a correr: %v", err)
	}

	// Segundo arranque: el ajuste debe completarse.
	if out, err := exec.Command("docker", "start", name).CombinedOutput(); err != nil {
		t.Fatalf("docker start falló: %v\n%s", err, out)
	}
	waitExperienceReady(t, name)
	if got := dockerExec(t, name, "yoby", `printf '%s:%s' "$(id -u)" "$(id -g)"`); got != want {
		t.Errorf("id de yoby = %s, se esperaba %s", got, want)
	}
	out2 := dockerExec(t, name, "root", `stat -c '%u:%g %n' "$@"`, "/home/yoby", "/home/yoby/.bashrc", "/workspace", "/workspace/lanes", "/persistent/state", "/run/yoby/agent")
	for _, line := range strings.Split(out2, "\n") {
		if owner, path, _ := strings.Cut(line, " "); owner != want {
			t.Errorf("tras el reintento, dueño de %s = %s, se esperaba %s", path, owner, want)
		}
	}
}

func runExperienceUIDCase(t *testing.T, image, label, name string, uid, gid int, withEnv bool) {
	// Carpetas montadas con los IDs anteriores (los de la imagen), que es el caso
	// en que un recorrido sin poda les cambiaría el dueño: sandbox fuera del home
	// y mise bajo el home, cada una con un archivo y un subdirectorio.
	sandbox := t.TempDir()
	mise := t.TempDir()
	inbox := t.TempDir()
	for _, dir := range []string{sandbox, mise} {
		if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, f := range []string{"archivo", filepath.Join("sub", "anidado")} {
			if err := os.WriteFile(filepath.Join(dir, f), []byte("x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	// inbox es escribible por cualquiera, para que `yoby` cree un archivo y se
	// vea su dueño en el target sin necesitar otro usuario en el host.
	if err := os.Chmod(inbox, 0o777); err != nil {
		t.Fatal(err)
	}
	imageOwner := fmt.Sprintf("%d:%d", experienceImageUID, experienceImageGID)
	if os.Getuid() != experienceImageUID || os.Getgid() != experienceImageGID {
		hostOwner := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
		for _, dir := range []string{sandbox, mise} {
			dockerChown(t, image, dir, imageOwner)
			t.Cleanup(func() { dockerChown(t, image, dir, hostOwner) })
		}
	}
	before := map[string]map[string]string{"sandbox": ownersTree(t, sandbox), "mise": ownersTree(t, mise)}

	args := []string{"run", "-d", "--init", "--name", name, "--label", label,
		"--mount", "type=bind,src=" + sandbox + ",dst=/workspace/sandbox",
		"--mount", "type=bind,src=" + mise + ",dst=/home/yoby/.local/share/mise",
		"--mount", "type=bind,src=" + inbox + ",dst=/workspace/inbox",
	}
	if withEnv {
		args = append(args, "-e", fmt.Sprintf("YOBY_UID=%d", uid), "-e", fmt.Sprintf("YOBY_GID=%d", gid))
	}
	args = append(args, image)
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		t.Fatalf("docker run falló: %v\n%s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
	waitExperienceReady(t, name)

	want := fmt.Sprintf("%d:%d", uid, gid)

	// El usuario del workspace tiene esos IDs, y su HOME es el de siempre.
	got := dockerExec(t, name, "yoby", `printf '%s:%s %s' "$(id -u)" "$(id -g)" "$HOME"`)
	if got != want+" /home/yoby" {
		t.Errorf("id y HOME de yoby = %q, se esperaba %q", got, want+" /home/yoby")
	}

	// El home y los padres de los puntos de montaje le pertenecen, también
	// las cuatro bases de las carpetas persistentes (ADR-0026).
	owned := []string{
		"/home/yoby", "/home/yoby/.bashrc", "/home/yoby/.local", "/home/yoby/.local/share",
		"/home/yoby/.config", "/home/yoby/.local/state", "/home/yoby/.cache",
		"/home/yoby/.local/share/yoby/agents", "/home/yoby/.config/mise",
		"/workspace", "/workspace/.mise", "/workspace/repositories", "/workspace/lanes",
		"/persistent", "/persistent/state", "/persistent/identities",
		"/run/yoby", "/run/yoby/agent", "/opt/yoby", "/opt/yoby/bin",
	}
	out := dockerExec(t, name, "root", `stat -c '%u:%g %n' "$@"`, owned...)
	for _, line := range strings.Split(out, "\n") {
		owner, path, _ := strings.Cut(line, " ")
		if owner != want {
			t.Errorf("dueño de %s = %s, se esperaba %s", path, owner, want)
		}
	}

	// El punto de montaje de la identidad de git existe sin montarlo, y git
	// no da avisos con el include ausente (ADR-0027).
	if got := dockerExec(t, name, "yoby", `test -d /etc/yoby/git && git init -q /tmp/r && git -C /tmp/r status 2>&1 >/dev/null`); got != "" {
		t.Errorf("git escribió en la salida de error sin la identidad montada: %q", got)
	}

	// Ninguna carpeta montada ni lo que tiene dentro cambió de dueño.
	after := map[string]map[string]string{"sandbox": ownersTree(t, sandbox), "mise": ownersTree(t, mise)}
	for mount, owners := range before {
		for path, owner := range owners {
			if after[mount][path] != owner {
				t.Errorf("%s/%s cambió de dueño: %s → %s", mount, path, owner, after[mount][path])
			}
		}
	}

	// Un archivo creado por `yoby` en una carpeta montada pertenece, en el
	// target, a esos IDs.
	dockerExec(t, name, "yoby", "touch /workspace/inbox/creado")
	var st syscall.Stat_t
	if err := syscall.Stat(filepath.Join(inbox, "creado"), &st); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%d:%d", st.Uid, st.Gid); got != want {
		t.Errorf("dueño en el target del archivo creado = %s, se esperaba %s", got, want)
	}
}

func runExperienceRelativeWorktreesCase(t *testing.T, image, label, name string) {
	// Comprueba la etiqueta declarada sin arrancar la imagen.
	out, err := exec.Command("docker", "image", "inspect", "--format",
		`{{index .Config.Labels "dev.yoby.experience.relative-worktrees"}}`, image).CombinedOutput()
	if err != nil {
		t.Fatalf("docker image inspect falló: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != "true" {
		t.Fatalf("etiqueta dev.yoby.experience.relative-worktrees = %q, se esperaba \"true\"", got)
	}

	// Verifica /workspace/lanes, git >= 2.48 y el alta/lectura de un worktree relativo.
	script := `set -euo pipefail
test -d /workspace/lanes
ver=$(git --version)
[[ "$ver" =~ ^git\ version\ ([0-9]+)\.([0-9]+) ]]
major="${BASH_REMATCH[1]}"
minor="${BASH_REMATCH[2]}"
(( major > 2 || (major == 2 && minor >= 48) ))
git init -q /workspace/repositories/demo
git -C /workspace/repositories/demo -c user.name=yoby -c user.email=yoby@example.test commit --allow-empty -q -m init
git -C /workspace/repositories/demo config worktree.useRelativePaths true
mkdir -p /workspace/lanes/fix-demo
git -C /workspace/repositories/demo worktree add -q -b lane/fix-demo /workspace/lanes/fix-demo/demo
test "$(git -C /workspace/repositories/demo config --get extensions.relativeWorktrees)" = "true"
gitdir=$(cat /workspace/lanes/fix-demo/demo/.git)
[[ "$gitdir" == "gitdir: ../../../repositories/demo/.git/worktrees/demo" ]]
test "$(git -C /workspace/lanes/fix-demo/demo rev-parse --is-inside-work-tree)" = "true"
git -C /workspace/repositories/demo worktree list --porcelain | grep -q "^worktree /workspace/lanes/fix-demo/demo$"
`
	runOut, err := exec.Command("docker", "run", "--rm", "--name", name, "--label", label,
		"--user", "yoby", "--entrypoint", "bash", image, "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("verificación de worktrees relativos en la imagen falló: %v\n%s", err, runOut)
	}
}

// waitExperienceReady espera a que el entrypoint cree /run/yoby/ready.
func waitExperienceReady(t *testing.T, name string) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if exec.Command("docker", "exec", name, "test", "-f", "/run/yoby/ready").Run() == nil {
			return
		}
		state, _ := exec.Command("docker", "inspect", "-f", "{{.State.Status}}", name).Output()
		if s := strings.TrimSpace(string(state)); s != "running" && s != "created" {
			logs, _ := exec.Command("docker", "logs", name).CombinedOutput()
			t.Fatalf("el contenedor terminó (%s) antes de estar listo:\n%s", s, logs)
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("el entrypoint no creó /run/yoby/ready a tiempo")
}

func dockerExec(t *testing.T, name, user, script string, args ...string) string {
	t.Helper()
	cmdArgs := append([]string{"exec", "--user", user, name, "sh", "-c", script, "sh"}, args...)
	out, err := exec.Command("docker", cmdArgs...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker exec %q falló: %v\n%s", script, err, out)
	}
	return strings.TrimSpace(string(out))
}

// dockerChown cambia el dueño de dir y su contenido desde un contenedor como
// root, para simular carpetas con los IDs de la imagen sin privilegios en el host.
func dockerChown(t *testing.T, image, dir, owner string) {
	t.Helper()
	out, err := exec.Command("docker", "run", "--rm", "--user", "root", "--entrypoint", "chown",
		"--mount", "type=bind,src="+dir+",dst=/m", image, "-R", owner, "/m").CombinedOutput()
	if err != nil {
		t.Fatalf("chown %s de %s falló: %v\n%s", owner, dir, err, out)
	}
}

// ownersTree devuelve el dueño (uid:gid) de dir y de todo lo que contiene.
func ownersTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	owners := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		var st syscall.Stat_t
		if err := syscall.Lstat(path, &st); err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		owners[rel] = strconv.FormatUint(uint64(st.Uid), 10) + ":" + strconv.FormatUint(uint64(st.Gid), 10)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return owners
}
