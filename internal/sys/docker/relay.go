package docker

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// RelayBinaryMountPath es la ruta fija donde se monta el binario de yoby en
	// solo lectura dentro del contenedor desechable del relevo (ADR-0021).
	RelayBinaryMountPath = "/opt/yoby/yoby-relay"

	// RelayHiddenSubcommand es el subcomando interno oculto que arranca el
	// servidor del relevo por stdin/stdout.
	RelayHiddenSubcommand = "__git-relay"

	// Etiquetas de identificación y limpieza del contenedor del relevo.
	LabelRelay          = "yoby.relay"
	LabelRelayRoot      = "yoby.root"
	LabelRelayWorkspace = "yoby.workspace"
	LabelRelayPID       = "yoby.pid"
	LabelRelayPIDStart  = "yoby.pid_start"
	LabelRelayPIDNS     = "yoby.pid_ns"
)

var forbiddenRelayWorkspaceRoots = []string{
	"/proc",
	"/sys",
	"/dev",
	"/opt/yoby",
}

// RelayRunOptions agrupa los parámetros para lanzar un contenedor desechable de
// relevo Git (`docker run -i --rm ...`).
type RelayRunOptions struct {
	Image           string
	Workspace       string
	WorkspaceDir    string
	RootHash        string
	UID             int
	GID             int
	RepositoriesDir string // vacío si repositories/ no existe y no debe montarse
	LanesDir        string // vacío si lanes/ no existe y no debe montarse
	WorktreesDir    string // vacío si worktrees/ no existe y no debe montarse (ADR-0046)
	ReadOnly        bool   // monta repositories/, lanes/ y worktrees/ en solo lectura (ADR-0033)
	BinaryPath      string
	PID             int
	PIDStart        string
	PIDNS           string
	ContainerName   string // opcional; si está vacío se genera yoby-relay-<ws>-<aleatorio>
	Subcommand      string // opcional; por defecto RelayHiddenSubcommand
}

// RelayFilter filtra contenedores de relevo en `docker ps`.
type RelayFilter struct {
	RootHash  string
	Workspace string
	PIDNS     string
}

// RelayContainerInfo resume las etiquetas de un contenedor de relevo observado
// mediante `docker ps`.
type RelayContainerInfo struct {
	ID        string
	Relay     string
	RootHash  string
	Workspace string
	PID       string
	PIDStart  string
	PIDNS     string
}

// RelayRootHash devuelve el hash SHA-256 hexadecimal de la raíz de yoby ya
// resuelta, usado en la etiqueta `yoby.root`.
func RelayRootHash(resolvedRoot string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(resolvedRoot)))
	return hex.EncodeToString(sum[:])
}

// ValidateRelayWorkspacePath rechaza rutas de workspace inválidas o ubicadas
// bajo `/proc`, `/sys`, `/dev` u `/opt/yoby` (ADR-0021).
func ValidateRelayWorkspacePath(p string) error {
	if strings.TrimSpace(p) == "" {
		return errors.New("la ruta del workspace para el relevo no puede estar vacía")
	}
	if strings.ContainsAny(p, "\x00\r\n") {
		return fmt.Errorf("la ruta del workspace %q contiene caracteres inválidos", p)
	}
	clean := filepath.Clean(p)
	if !filepath.IsAbs(clean) {
		return fmt.Errorf("la ruta del workspace %q debe ser absoluta", p)
	}
	if clean == "/" {
		return errors.New("la ruta del workspace no puede ser /")
	}
	for _, root := range forbiddenRelayWorkspaceRoots {
		if clean == root || strings.HasPrefix(clean, root+"/") {
			return fmt.Errorf("la ruta de workspace %q no puede quedar bajo %s", clean, root)
		}
	}
	return nil
}

// FormatBindMount formatea un valor de `--mount` de Docker usando encoding/csv
// para escapar de forma exacta comas, espacios y comillas.
func FormatBindMount(src, dst string, readonly bool) (string, error) {
	if strings.TrimSpace(src) == "" || strings.TrimSpace(dst) == "" {
		return "", errors.New("src y dst de --mount son obligatorios")
	}
	if strings.ContainsAny(src, "\x00\r\n") || strings.ContainsAny(dst, "\x00\r\n") {
		return "", errors.New("src y dst de --mount no pueden contener saltos de línea ni NUL")
	}
	fields := []string{
		"type=bind",
		"src=" + src,
		"dst=" + dst,
	}
	if readonly {
		fields = append(fields, "readonly")
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(fields); err != nil {
		return "", err
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// ParseProcStatStartTime extrae el campo 22 (`starttime`) del contenido de
// `/proc/<pid>/stat`, contando después del último `)` para tolerar nombres de
// proceso que contienen `)` y espacios.
func ParseProcStatStartTime(statContent string) (string, error) {
	idx := strings.LastIndexByte(statContent, ')')
	if idx < 0 {
		return "", errors.New("formato inválido de /proc/<pid>/stat: falta ')'")
	}
	fields := strings.Fields(statContent[idx+1:])
	// Después de comm (campo 2), fields[0] es state (campo 3), por lo que
	// starttime (campo 22) es fields[19].
	const startTimeIndex = 19
	if len(fields) <= startTimeIndex {
		return "", fmt.Errorf("formato inválido de /proc/<pid>/stat: solo %d campos tras ')'", len(fields))
	}
	start := fields[startTimeIndex]
	if _, err := strconv.ParseUint(start, 10, 64); err != nil {
		return "", fmt.Errorf("campo starttime inválido %q en /proc/<pid>/stat: %w", start, err)
	}
	return start, nil
}

// ReadProcPIDStartTime lee el instante de arranque (campo 22) de `/proc/<pid>/stat`.
func ReadProcPIDStartTime(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("PID inválido: %d", pid)
	}
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return "", err
	}
	return ParseProcStatStartTime(string(raw))
}

// ReadSelfPIDNamespace devuelve el inodo del espacio de PID actual (`/proc/self/ns/pid`).
func ReadSelfPIDNamespace() (string, error) {
	var st syscall.Stat_t
	if err := syscall.Stat("/proc/self/ns/pid", &st); err != nil {
		return "", fmt.Errorf("leer /proc/self/ns/pid: %w", err)
	}
	return strconv.FormatUint(st.Ino, 10), nil
}

// RelayLabels construye el mapa completo de etiquetas del contenedor del relevo.
func RelayLabels(opts RelayRunOptions) map[string]string {
	return map[string]string{
		LabelRelay:          "1",
		LabelRelayRoot:      opts.RootHash,
		LabelRelayWorkspace: opts.Workspace,
		LabelRelayPID:       strconv.Itoa(opts.PID),
		LabelRelayPIDStart:  opts.PIDStart,
		LabelRelayPIDNS:     opts.PIDNS,
	}
}

func randomRelaySuffix() string {
	return strings.ToLower(rand.Text()[:12])
}

// RelayRunArgs valida opts y construye los argumentos exactos de
// `docker run -i --rm ...` para el relevo Git (ADR-0021).
func RelayRunArgs(opts RelayRunOptions) ([]string, error) {
	if strings.TrimSpace(opts.Image) == "" {
		return nil, errors.New("docker relay: la imagen es obligatoria")
	}
	if strings.TrimSpace(opts.Workspace) == "" {
		return nil, errors.New("docker relay: el nombre del workspace es obligatorio")
	}
	if strings.TrimSpace(opts.RootHash) == "" {
		return nil, errors.New("docker relay: el hash de la raíz (yoby.root) es obligatorio")
	}
	if opts.UID < 0 || opts.GID < 0 {
		return nil, fmt.Errorf("docker relay: UID/GID inválidos (%d:%d)", opts.UID, opts.GID)
	}
	if opts.PID <= 0 {
		return nil, fmt.Errorf("docker relay: PID inválido (%d)", opts.PID)
	}
	if strings.TrimSpace(opts.PIDStart) == "" || strings.TrimSpace(opts.PIDNS) == "" {
		return nil, errors.New("docker relay: pid_start y pid_ns son obligatorios")
	}
	if strings.TrimSpace(opts.BinaryPath) == "" || !filepath.IsAbs(opts.BinaryPath) {
		return nil, fmt.Errorf("docker relay: la ruta del binario %q debe ser absoluta", opts.BinaryPath)
	}
	if opts.WorkspaceDir != "" {
		if err := ValidateRelayWorkspacePath(opts.WorkspaceDir); err != nil {
			return nil, err
		}
	}
	if opts.RepositoriesDir != "" {
		if err := ValidateRelayWorkspacePath(opts.RepositoriesDir); err != nil {
			return nil, err
		}
	}
	if opts.LanesDir != "" {
		if err := ValidateRelayWorkspacePath(opts.LanesDir); err != nil {
			return nil, err
		}
	}
	if opts.WorktreesDir != "" {
		if err := ValidateRelayWorkspacePath(opts.WorktreesDir); err != nil {
			return nil, err
		}
	}

	name := opts.ContainerName
	if strings.TrimSpace(name) == "" {
		name = "yoby-relay-" + opts.Workspace + "-" + randomRelaySuffix()
	}
	subcmd := opts.Subcommand
	if strings.TrimSpace(subcmd) == "" {
		subcmd = RelayHiddenSubcommand
	}

	args := []string{
		"run",
		"-i",
		"--rm",
		"--pull", "never",
		"--init",
		"--network", "none",
		"--user", fmt.Sprintf("%d:%d", opts.UID, opts.GID),
		"--read-only",
		"--tmpfs", "/tmp",
		"--cap-drop", "ALL",
		"--security-opt", "no-new-privileges",
	}

	if opts.RepositoriesDir != "" {
		cleanRepos := filepath.Clean(opts.RepositoriesDir)
		spec, err := FormatBindMount(cleanRepos, cleanRepos, opts.ReadOnly)
		if err != nil {
			return nil, fmt.Errorf("docker relay: montar repositories: %w", err)
		}
		args = append(args, "--mount", spec)
	}
	if opts.LanesDir != "" {
		cleanLanes := filepath.Clean(opts.LanesDir)
		spec, err := FormatBindMount(cleanLanes, cleanLanes, opts.ReadOnly)
		if err != nil {
			return nil, fmt.Errorf("docker relay: montar lanes: %w", err)
		}
		args = append(args, "--mount", spec)
	}
	if opts.WorktreesDir != "" {
		cleanWorktrees := filepath.Clean(opts.WorktreesDir)
		spec, err := FormatBindMount(cleanWorktrees, cleanWorktrees, opts.ReadOnly)
		if err != nil {
			return nil, fmt.Errorf("docker relay: montar worktrees: %w", err)
		}
		args = append(args, "--mount", spec)
	}

	binSpec, err := FormatBindMount(filepath.Clean(opts.BinaryPath), RelayBinaryMountPath, true)
	if err != nil {
		return nil, fmt.Errorf("docker relay: montar binario del relevo: %w", err)
	}
	args = append(args,
		"--mount", binSpec,
		"-e", "GIT_CONFIG_NOSYSTEM=1",
		"-e", "LC_ALL=C",
		"-e", "GIT_TERMINAL_PROMPT=0",
		"-e", "TMPDIR=/tmp",
	)

	labels := RelayLabels(opts)
	for _, k := range slices.Sorted(maps.Keys(labels)) {
		args = append(args, "--label", k+"="+labels[k])
	}

	args = append(args,
		"--name", name,
		"--entrypoint", RelayBinaryMountPath,
		opts.Image,
		subcmd,
	)
	return args, nil
}

// relayForceRemoveTimeout es el plazo para retirar con `docker rm -f` un
// contenedor del relevo que no terminó tras cerrar stdin y matar el cliente.
var relayForceRemoveTimeout = 5 * time.Second

// RelayProcess representa un contenedor desechable del relevo en ejecución con
// stdin/stdout conectados para el protocolo de gitrelay.
type RelayProcess struct {
	cmd           *exec.Cmd
	startCtx      context.Context
	stdin         io.WriteCloser
	stdout        io.ReadCloser
	stderr        *lockedBuffer
	containerName string

	waitOnce sync.Once
	waitErr  error
}

// StartRelay inicia el contenedor desechable del relevo con `docker run -i --rm`.
// El proceso se arranca con `exec.Command` y `Setsid: true`, desacoplado de la
// cancelación de ctx y de las señales de terminal (Ctrl-C), de modo que las
// fases con `context.WithoutCancel` pueden terminar y la vida del relevo acaba
// solo mediante Stop/Close (EOF) o Kill.
func StartRelay(ctx context.Context, opts RelayRunOptions) (*RelayProcess, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("docker run relevo: %w", err)
	}
	if _, err := exec.LookPath("docker"); err != nil {
		return nil, fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	if strings.TrimSpace(opts.ContainerName) == "" && strings.TrimSpace(opts.Workspace) != "" {
		opts.ContainerName = "yoby-relay-" + opts.Workspace + "-" + randomRelaySuffix()
	}
	args, err := RelayRunArgs(opts)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command("docker", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("docker run relevo: crear stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("docker run relevo: crear stdout pipe: %w", err)
	}
	stderr := &lockedBuffer{}
	cmd.Stderr = stderr

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("docker run relevo: iniciar proceso: %w", err)
	}

	return &RelayProcess{
		cmd:           cmd,
		startCtx:      ctx,
		stdin:         stdin,
		stdout:        stdout,
		stderr:        stderr,
		containerName: opts.ContainerName,
	}, nil
}

func (p *RelayProcess) Stdin() io.WriteCloser { return p.stdin }
func (p *RelayProcess) Stdout() io.ReadCloser { return p.stdout }
func (p *RelayProcess) Stderr() string        { return p.stderr.String() }
func (p *RelayProcess) ContainerName() string { return p.containerName }

// Wait espera de forma idempotente a que termine el proceso `docker run`.
func (p *RelayProcess) Wait() error {
	p.waitOnce.Do(func() {
		p.waitErr = p.cmd.Wait()
	})
	return p.waitErr
}

// Kill mata el proceso cliente `docker run` si sigue en marcha.
func (p *RelayProcess) Kill() error {
	if p.cmd != nil && p.cmd.Process != nil {
		return p.cmd.Process.Kill()
	}
	return nil
}

// Stop cierra stdin y espera con plazo a que el relevo termine limpiamente;
// si excede el plazo, mata el proceso cliente y retira el contenedor con
// `docker rm -f` para no dejarlo vivo.
func (p *RelayProcess) Stop(grace time.Duration) error {
	_ = p.stdin.Close()
	if grace <= 0 {
		grace = 5 * time.Second
	}
	done := make(chan error, 1)
	go func() {
		done <- p.Wait()
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(grace):
		_ = p.Kill()
		waitErr := <-done
		if strings.TrimSpace(p.containerName) != "" {
			baseCtx := p.startCtx
			if baseCtx == nil {
				baseCtx = context.Background()
			}
			rmCtx, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), relayForceRemoveTimeout)
			defer cancel()
			if rmErr := RemoveRelayContainer(rmCtx, p.containerName); rmErr != nil {
				return errors.Join(waitErr, rmErr)
			}
		}
		return waitErr
	}
}

// ClassifyFailure inspecciona stderr del proceso `docker run` (y consulta al
// daemon si es ambiguo) para distinguir ErrUnavailable (`docker.unavailable`)
// de un fallo propio del relevo (`cause`).
func (p *RelayProcess) ClassifyFailure(ctx context.Context, cause error) error {
	_ = p.Stop(2 * time.Second)
	rawStderr := p.Stderr()
	detail := strings.TrimSpace(rawStderr)
	if ctx.Err() != nil {
		return fmt.Errorf("relevo Git: %w", ctx.Err())
	}
	if looksLikeDaemonError(rawStderr) {
		return fmt.Errorf("%w: %s", ErrUnavailable, detail)
	}
	if probeErr := probeDaemon(ctx); probeErr != nil {
		if errors.Is(probeErr, ErrUnavailable) {
			if cause != nil {
				return fmt.Errorf("%w: %w", probeErr, cause)
			}
			return probeErr
		}
		return probeErr
	}
	if cause == nil {
		if detail != "" {
			return fmt.Errorf("relevo Git falló: %s", detail)
		}
		return errors.New("relevo Git falló")
	}
	if detail != "" && !strings.Contains(cause.Error(), detail) {
		return fmt.Errorf("%w (%s)", cause, detail)
	}
	return cause
}

// ProbeDaemonUnavailable consulta al daemon con un plazo propio y devuelve un
// error que envuelve ErrUnavailable si no responde, o nil si el daemon sigue
// disponible (o la consulta agotó su plazo).
func ProbeDaemonUnavailable(ctx context.Context) error {
	return probeDaemon(ctx)
}

const relayPSFormat = `{{.ID}}	{{.Label "yoby.relay"}}	{{.Label "yoby.root"}}	{{.Label "yoby.workspace"}}	{{.Label "yoby.pid"}}	{{.Label "yoby.pid_start"}}	{{.Label "yoby.pid_ns"}}`

// ListRelayContainers lista los contenedores de relevo que coinciden con filter
// usando `docker ps -a --no-trunc`.
func ListRelayContainers(ctx context.Context, filter RelayFilter) ([]RelayContainerInfo, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return nil, fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	args := []string{
		"ps", "-a", "--no-trunc",
		"--format", relayPSFormat,
		"--filter", fmt.Sprintf("label=%s=1", LabelRelay),
	}
	if filter.RootHash != "" {
		args = append(args, "--filter", fmt.Sprintf("label=%s=%s", LabelRelayRoot, filter.RootHash))
	}
	if filter.Workspace != "" {
		args = append(args, "--filter", fmt.Sprintf("label=%s=%s", LabelRelayWorkspace, filter.Workspace))
	}
	if filter.PIDNS != "" {
		args = append(args, "--filter", fmt.Sprintf("label=%s=%s", LabelRelayPIDNS, filter.PIDNS))
	}

	stdout, stderr, err := runDocker(ctx, args...)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("docker ps relevos: %w", ctx.Err())
		}
		if looksLikeDaemonError(stderr) {
			return nil, fmt.Errorf("%w: %s", ErrUnavailable, strings.TrimSpace(stderr))
		}
		failure := fmt.Errorf("docker ps relevos: %w: %s", err, strings.TrimSpace(stderr))
		if probeErr := probeDaemon(ctx); probeErr != nil {
			if errors.Is(probeErr, ErrUnavailable) {
				return nil, fmt.Errorf("%w\n%v", probeErr, failure)
			}
			return nil, fmt.Errorf("docker ps relevos: %w", probeErr)
		}
		return nil, failure
	}

	var out []RelayContainerInfo
	for _, line := range strings.Split(strings.ReplaceAll(stdout, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 7 {
			return nil, fmt.Errorf("salida inesperada de docker ps para relevos: %q", line)
		}
		id := strings.TrimSpace(parts[0])
		if id == "" {
			continue
		}
		out = append(out, RelayContainerInfo{
			ID:        id,
			Relay:     strings.TrimSpace(parts[1]),
			RootHash:  strings.TrimSpace(parts[2]),
			Workspace: strings.TrimSpace(parts[3]),
			PID:       strings.TrimSpace(parts[4]),
			PIDStart:  strings.TrimSpace(parts[5]),
			PIDNS:     strings.TrimSpace(parts[6]),
		})
	}
	return out, nil
}

// isIgnorableRelayRemoveError reconoce los errores esperables al borrar un
// contenedor efímero con `--rm` (`No such container` y `removal … in progress`).
func isIgnorableRelayRemoveError(stderr string) bool {
	msg, ok := daemonMessage(stderr)
	if !ok {
		return false
	}
	if msg == "no such container" || strings.HasPrefix(msg, "no such container:") {
		return true
	}
	return strings.Contains(msg, "removal") && strings.Contains(msg, "in progress")
}

// RemoveRelayContainer elimina un contenedor de relevo huérfano con
// `docker rm -f -- <id>`, ignorando `No such container` y
// `removal … in progress` (ADR-0021).
func RemoveRelayContainer(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("docker rm relevo: ID de contenedor vacío")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		return fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	_, stderr, err := runDocker(ctx, "rm", "-f", "--", id)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return fmt.Errorf("docker rm -f %s: %w", id, ctx.Err())
	}
	if isIgnorableRelayRemoveError(stderr) {
		return nil
	}
	if looksLikeDaemonError(stderr) {
		return fmt.Errorf("%w: %s", ErrUnavailable, strings.TrimSpace(stderr))
	}
	failure := fmt.Errorf("docker rm -f %s: %w: %s", id, err, strings.TrimSpace(stderr))
	if probeErr := probeDaemon(ctx); probeErr != nil {
		if errors.Is(probeErr, ErrUnavailable) {
			return fmt.Errorf("%w\n%v", probeErr, failure)
		}
		return fmt.Errorf("docker rm -f %s: %w", id, probeErr)
	}
	return failure
}
