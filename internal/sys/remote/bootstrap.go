package remote

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Errores del arranque. La capa de comandos los traduce a los códigos
// target.ssh_failed, target.arch_unsupported, target.root_conflict y
// target.binary_mismatch.
var (
	ErrSSHFailed       = errors.New("falló la conexión SSH con el target")
	ErrArchUnsupported = errors.New("plataforma del target no soportada")
	ErrRootConflict    = errors.New("la raíz de yoby se cruza con la caché del binario")
	ErrBinaryMismatch  = errors.New("la copia de yoby en el target no sirve")
)

// Error es un fallo del arranque: su clase (uno de los Err de arriba), el
// mensaje para el usuario y lo que SSH escribió en su salida de errores.
type Error struct {
	Kind       error
	Message    string
	Diagnostic string
	Err        error
}

func (e *Error) Error() string {
	msg := e.Message
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	if d := strings.TrimSpace(e.Diagnostic); d != "" {
		msg += "\n" + d
	}
	return msg
}

func (e *Error) Unwrap() []error {
	if e.Err == nil {
		return []error{e.Kind}
	}
	return []error{e.Kind, e.Err}
}

// Result es lo que dejó una ejecución corta de ssh.
type Result struct {
	Stdout []byte
	Stderr string
	Code   int
}

// Proc es una ejecución larga de ssh: el servidor del protocolo.
type Proc interface {
	Stdin() io.WriteCloser
	Stdout() io.Reader
	// Wait espera a que termine y devuelve su código de salida. Se llama
	// después de leer la salida hasta el final.
	Wait() (int, error)
	// Stderr es lo que lleva escrito en su salida de errores (acotado).
	Stderr() string
	// Terminate pide terminar (SIGTERM); Kill lo termina sin más.
	Terminate()
	Kill()
}

// Runner ejecuta ssh con los argumentos dados. Los tests lo reemplazan.
type Runner interface {
	Run(ctx context.Context, args []string, stdin io.Reader) (Result, error)
	Start(ctx context.Context, args []string) (Proc, error)
}

const (
	// maxCapture acota lo que se guarda de la salida de un ssh corto y de su
	// salida de errores.
	maxCapture = MaxNoise + 64*1024
	// waitDelay acota la espera de las tuberías después de que ssh termina
	// (por ejemplo, si un proceso hijo las heredó).
	waitDelay = 5 * time.Second
	// controlPersist es cuánto sigue viva la conexión maestra sin uso.
	controlPersist = "30"
)

// ExecRunner ejecuta el ssh del sistema.
type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, args []string, stdin io.Reader) (Result, error) {
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Stdin = stdin
	out := &capBuffer{max: maxCapture}
	errOut := &capBuffer{max: maxCapture}
	cmd.Stdout = out
	cmd.Stderr = errOut
	cmd.WaitDelay = waitDelay
	err := cmd.Run()
	res := Result{Stdout: out.Bytes(), Stderr: errOut.String()}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return res, nil
	case ctx.Err() != nil:
		return res, ctx.Err()
	case errors.As(err, &exitErr) && exitErr.ExitCode() >= 0:
		res.Code = exitErr.ExitCode()
		return res, nil
	}
	return res, err
}

func (ExecRunner) Start(ctx context.Context, args []string) (Proc, error) {
	return StartProc(exec.CommandContext(ctx, "ssh", args...))
}

// StartProc arranca cmd con tuberías en la entrada y la salida, y la salida
// de errores acotada.
func StartProc(cmd *exec.Cmd) (Proc, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	p := &execProc{cmd: cmd, stdin: stdin, stdout: stdout, stderr: &capBuffer{max: maxCapture}}
	cmd.Stderr = p.stderr
	cmd.WaitDelay = waitDelay
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return p, nil
}

type execProc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.Reader
	stderr *capBuffer
}

func (p *execProc) Stdin() io.WriteCloser { return p.stdin }
func (p *execProc) Stdout() io.Reader     { return p.stdout }
func (p *execProc) Stderr() string        { return p.stderr.String() }
func (p *execProc) Terminate()            { _ = p.cmd.Process.Signal(syscall.SIGTERM) }
func (p *execProc) Kill()                 { _ = p.cmd.Process.Kill() }

func (p *execProc) Wait() (int, error) {
	err := p.cmd.Wait()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() >= 0 {
		return exitErr.ExitCode(), nil
	}
	if err != nil {
		return -1, err
	}
	return 0, nil
}

// capBuffer guarda hasta max bytes y descarta el resto.
type capBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (b *capBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := b.max - b.buf.Len(); room > 0 {
		if len(p) > room {
			b.buf.Write(p[:room])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *capBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf.Bytes()...)
}

func (b *capBuffer) String() string { return string(b.Bytes()) }

// Scripts fijos de sh. No llevan comillas simples ni barras invertidas: van
// entre comillas simples en la línea remota, que es literal en sh, bash, zsh
// y fish. Los datos van como argumentos posicionales.
var (
	// probeScript imprime la marca, la plataforma, el estado de la copia
	// ($1 es su huella) y, al final, el home.
	probeScript = "echo " + strings.TrimSuffix(Marker, "\n") + `; uname -s; uname -m; ` +
		`c=$HOME/.cache/yoby/bin/yoby-$1; ` +
		`if [ -L "$c" ]; then echo link; elif [ -f "$c" ]; then echo regular; elif [ -e "$c" ]; then echo other; else echo missing; fi; ` +
		`printf %s "$HOME"`
	// uploadScript copia la entrada a un temporal junto a la copia ($1),
	// comprueba el tamaño ($2), le da 0500 y lo publica sin reemplazar.
	uploadScript = `umask 077; d=${1%/*}; mkdir -p "$d" || exit 1; t=$d/.subida.$$; rm -f "$t"; ` +
		`set -C; cat > "$t" || { rm -f "$t"; exit 1; }; set +C; ` +
		`n=$(wc -c < "$t"); if [ $((n)) -ne $2 ]; then rm -f "$t"; exit ` + strconv.Itoa(exitShortUpload) + `; fi; ` +
		`chmod 0500 "$t" || { rm -f "$t"; exit 1; }; ` +
		`if [ -e "$1" ] || [ -L "$1" ]; then rm -f "$t"; exit 0; fi; ` +
		`ln "$t" "$1" 2>/dev/null; rm -f "$t"; exit 0`
	// serverScript ejecuta la copia ($1) con el resto de los argumentos, si
	// es un archivo regular y no un enlace. Un 255 de la copia sale como 1.
	serverScript = `c=$1; shift; ` +
		`if [ ! -e "$c" ] && [ ! -L "$c" ]; then exit ` + strconv.Itoa(exitCopyMissing) + `; fi; ` +
		`if [ -L "$c" ] || [ ! -f "$c" ]; then exit ` + strconv.Itoa(exitCopyNotRegular) + `; fi; ` +
		`"$c" "$@"; s=$?; if [ $s -eq 255 ]; then exit 1; fi; exit $s`
)

// Códigos de salida de los scripts, distintos de 255.
const (
	exitCopyNotRegular = 3
	exitCopyMissing    = 4
	exitShortUpload    = 5
)

// RemoteCommand arma la línea que recibe la shell de login del target:
// `sh -c '<script>' sh '<arg>'...`. Falla si algo no es literal entre
// comillas simples en las cuatro shells.
func RemoteCommand(script string, args ...string) (string, error) {
	var b strings.Builder
	b.WriteString("sh -c ")
	q, err := singleQuote(script)
	if err != nil {
		return "", err
	}
	b.WriteString(q)
	b.WriteString(" sh")
	for _, a := range args {
		q, err := singleQuote(a)
		if err != nil {
			return "", err
		}
		b.WriteString(" ")
		b.WriteString(q)
	}
	return b.String(), nil
}

func singleQuote(s string) (string, error) {
	if !literalInShells(s) {
		return "", fmt.Errorf("%q tiene comillas simples, barras invertidas o caracteres de control", s)
	}
	return "'" + s + "'", nil
}

// literalInShells dice si s, entre comillas simples, es literal en sh, bash,
// zsh y fish.
func literalInShells(s string) bool {
	for _, r := range s {
		if r == '\'' || r == '\\' || r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// Options configura el arranque de una conexión con un target.
type Options struct {
	Alias string
	// Binary es el ejecutable que se sube; Fingerprint, su SHA-256 en hex
	// (si falta, se calcula).
	Binary      string
	Fingerprint string
	// Subcommand es el subcomando oculto del servidor.
	Subcommand string
	// ExpandRoot devuelve la raíz de yoby expandida con el home del target.
	ExpandRoot func(home string) string
	// ControlPath es el socket de la conexión maestra; vacío, sin maestra.
	ControlPath string
	// HostOS y HostArch son la plataforma del host (por defecto, la de
	// este proceso).
	HostOS, HostArch string
	// ConnectTimeout, si no es 0, acota solo el establecimiento de cada
	// conexión (`ssh -o ConnectTimeout`): una subida lenta no se corta.
	ConnectTimeout time.Duration
	// BatchMode hace que ssh no pregunte nada (`-o BatchMode=yes`): una
	// contraseña, una passphrase o una huella nueva son un fallo de la
	// conexión (ADR-0038).
	BatchMode bool
	Runner    Runner

	// connArgs, si no es nil, reemplaza las opciones de la conexión
	// (BaseArgs): la publicación del agente.
	connArgs []string
}

// Conn es una conexión con el servidor de un target.
type Conn struct {
	Client *Client
	// Home es el home del usuario del target; Root, la raíz expandida;
	// Copy, la ruta de la copia del binario.
	Home, Root, Copy string

	proc Proc
	once sync.Once
	err  error
}

// Diagnostic devuelve lo que SSH lleva escrito en su salida de errores.
func (c *Conn) Diagnostic() string { return c.proc.Stderr() }

// Kill mata el proceso de ssh de la conexión sin esperar: una llamada en
// curso vuelve con un corte. Se puede llamar desde otra goroutine; después
// hay que llamar a Close.
func (c *Conn) Kill() { c.proc.Kill() }

// Close cierra la entrada del servidor y espera a que termine.
func (c *Conn) Close() error {
	c.once.Do(func() {
		_ = c.proc.Stdin().Close()
		_, _ = io.Copy(io.Discard, c.proc.Stdout())
		_, c.err = c.proc.Wait()
	})
	return c.err
}

// BaseArgs son las opciones de toda conexión del protocolo: sin reenviar el
// agente del usuario, sin terminal y, si hay, con la conexión maestra.
func BaseArgs(controlPath string) []string {
	// Con keepalives, una conexión muerta (también la maestra, que las toma
	// al crearse) termina en menos de un minuto en vez de quedar sin
	// responder.
	args := []string{"-a", "-T", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3"}
	if controlPath != "" {
		args = append(args, "-o", "ControlMaster=auto", "-o", "ControlPersist="+controlPersist, "-o", "ControlPath="+controlPath)
	}
	return args
}

func (o Options) args(remoteCmd string) []string {
	args := slices.Clone(o.connArgs)
	if args == nil {
		args = BaseArgs(o.ControlPath)
	}
	if o.ConnectTimeout > 0 {
		args = append(args, "-o", "ConnectTimeout="+strconv.Itoa(int(o.ConnectTimeout/time.Second)))
	}
	if o.BatchMode && !slices.Contains(args, "BatchMode=yes") {
		args = append(args, "-o", "BatchMode=yes")
	}
	return append(args, "--", o.Alias, remoteCmd)
}

func (o Options) fail(kind error, diag string, err error, format string, a ...any) *Error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, a...), Diagnostic: diag, Err: err}
}

func (o Options) sshFailed(diag string, err error) *Error {
	return o.fail(ErrSSHFailed, diag, err, "falló la conexión SSH con el target %s", o.Alias)
}

// Connect sondea el target, comprueba la plataforma, el home y la raíz,
// sube la copia si falta y arranca el servidor (design.md decisión 5).
func Connect(ctx context.Context, o Options) (*Conn, error) {
	if o.HostOS == "" {
		o.HostOS = runtime.GOOS
	}
	if o.HostArch == "" {
		o.HostArch = runtime.GOARCH
	}
	if o.Fingerprint == "" {
		fp, err := binaryFingerprint.of(o.Binary)
		if err != nil {
			return nil, err
		}
		o.Fingerprint = fp
	}
	if !isHex(o.Fingerprint) {
		return nil, fmt.Errorf("huella inválida: %q", o.Fingerprint)
	}

	probe, err := o.probe(ctx)
	if err != nil {
		return nil, err
	}
	if probe.os != o.HostOS || probe.arch != o.HostArch {
		return nil, o.fail(ErrArchUnsupported, "", nil, "el target %s es %s/%s y el host es %s/%s",
			o.Alias, probe.os, probe.arch, o.HostOS, o.HostArch)
	}
	home := probe.home
	if !path.IsAbs(home) || !literalInShells(home) {
		return nil, o.fail(ErrArchUnsupported, "", nil,
			"el home del usuario de %s (%q) no es una ruta absoluta o tiene comillas simples, barras invertidas o caracteres de control, que yoby no admite", o.Alias, home)
	}
	cache := path.Join(home, ".cache", "yoby")
	root := path.Clean(o.ExpandRoot(home))
	if overlaps(root, cache) {
		return nil, o.fail(ErrRootConflict, "", nil,
			"la raíz de yoby %s de %s se cruza con la caché del binario %s; usa otra raíz", root, o.Alias, cache)
	}
	copyPath := path.Join(cache, "bin", "yoby-"+o.Fingerprint)
	switch probe.copyState {
	case "regular":
	case "missing":
		if err := o.upload(ctx, copyPath); err != nil {
			return nil, err
		}
	default:
		return nil, o.notRegular(copyPath)
	}
	conn, code, err := o.serve(ctx, copyPath)
	if code == exitCopyMissing {
		// Otro proceso la borró entre el sondeo y el arranque: se sube una vez.
		if err := o.upload(ctx, copyPath); err != nil {
			return nil, err
		}
		conn, _, err = o.serve(ctx, copyPath)
	}
	if err != nil {
		return nil, err
	}
	conn.Home, conn.Root, conn.Copy = home, root, copyPath
	return conn, nil
}

func (o Options) notRegular(copyPath string) *Error {
	return o.fail(ErrBinaryMismatch, "", nil,
		"la copia de yoby %s en %s no es un archivo regular; bórrala y vuelve a intentarlo", copyPath, o.Alias)
}

type probeResult struct {
	os, arch, copyState, home string
}

func (o Options) probe(ctx context.Context) (probeResult, error) {
	cmd, err := RemoteCommand(probeScript, o.Fingerprint)
	if err != nil {
		return probeResult{}, err
	}
	res, err := o.Runner.Run(ctx, o.args(cmd), nil)
	if err != nil {
		if ctx.Err() != nil {
			return probeResult{}, ctx.Err()
		}
		return probeResult{}, o.sshFailed(res.Stderr, err)
	}
	if res.Code == 255 {
		return probeResult{}, o.sshFailed(res.Stderr, nil)
	}
	r := bufio.NewReader(bytes.NewReader(res.Stdout))
	if err := SkipToMarker(r, MaxNoise); err != nil {
		return probeResult{}, o.sshFailed(res.Stderr, fmt.Errorf("el sondeo no respondió (código %d): %w", res.Code, err))
	}
	rest, _ := io.ReadAll(r)
	parts := strings.SplitN(string(rest), "\n", 4)
	if res.Code != 0 || len(parts) != 4 {
		return probeResult{}, o.sshFailed(res.Stderr, fmt.Errorf("respuesta inesperada del sondeo (código %d)", res.Code))
	}
	goos, goarch := platform(parts[0], parts[1])
	return probeResult{os: goos, arch: goarch, copyState: strings.TrimSpace(parts[2]), home: parts[3]}, nil
}

// platform traduce la salida de uname a los nombres de Go.
func platform(kernel, machine string) (string, string) {
	goos := strings.ToLower(strings.TrimSpace(kernel))
	arch := strings.TrimSpace(machine)
	switch arch {
	case "x86_64", "amd64":
		arch = "amd64"
	case "aarch64", "arm64":
		arch = "arm64"
	case "i386", "i686":
		arch = "386"
	case "armv7l", "armv6l":
		arch = "arm"
	}
	return goos, arch
}

// overlaps dice si a y b son la misma carpeta o una contiene a la otra,
// comparando componentes (una vecina con un prefijo común no cuenta).
func overlaps(a, b string) bool {
	within := func(inner, outer string) bool {
		return inner == outer || outer == "/" || strings.HasPrefix(inner, outer+"/")
	}
	return within(a, b) || within(b, a)
}

func (o Options) upload(ctx context.Context, copyPath string) error {
	f, err := os.Open(o.Binary)
	if err != nil {
		return fmt.Errorf("no se pudo leer el binario de yoby %s: %w", o.Binary, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("no se pudo leer el binario de yoby %s: %w", o.Binary, err)
	}
	cmd, err := RemoteCommand(uploadScript, copyPath, strconv.FormatInt(info.Size(), 10))
	if err != nil {
		return err
	}
	res, err := o.Runner.Run(ctx, o.args(cmd), f)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return o.sshFailed(res.Stderr, err)
	}
	switch res.Code {
	case 0:
		return nil
	case exitShortUpload:
		return o.sshFailed(res.Stderr, fmt.Errorf("la subida de %s quedó incompleta", copyPath))
	default:
		return o.sshFailed(res.Stderr, fmt.Errorf("no se pudo subir la copia de yoby a %s (código %d)", copyPath, res.Code))
	}
}

// serve arranca el servidor y espera la marca y el saludo. Si el proceso
// termina antes, devuelve también su código de salida.
func (o Options) serve(ctx context.Context, copyPath string) (*Conn, int, error) {
	cmd, err := RemoteCommand(serverScript, copyPath, o.Subcommand)
	if err != nil {
		return nil, 0, err
	}
	proc, err := o.Runner.Start(ctx, o.args(cmd))
	if err != nil {
		return nil, 0, o.sshFailed("", err)
	}
	client, err := NewClient(proc.Stdout(), proc.Stdin())
	if err == nil {
		if fp := client.Hello().Fingerprint; fp != o.Fingerprint {
			_ = proc.Stdin().Close()
			proc.Kill()
			_, _ = proc.Wait()
			return nil, 0, o.fail(ErrBinaryMismatch, "", nil,
				"la copia de yoby %s en %s no coincide con el binario del host; bórrala y vuelve a intentarlo", copyPath, o.Alias)
		}
		return &Conn{Client: client, proc: proc}, 0, nil
	}
	_ = proc.Stdin().Close()
	_, _ = io.Copy(io.Discard, proc.Stdout())
	code, werr := proc.Wait()
	if ctx.Err() != nil {
		return nil, code, ctx.Err()
	}
	switch {
	case werr != nil || code == 255:
		return nil, code, o.sshFailed(proc.Stderr(), werr)
	case code == exitCopyMissing:
		return nil, code, o.fail(ErrBinaryMismatch, proc.Stderr(), nil,
			"la copia de yoby %s no está en %s", copyPath, o.Alias)
	case code == exitCopyNotRegular:
		return nil, code, o.notRegular(copyPath)
	}
	return nil, code, o.fail(ErrBinaryMismatch, proc.Stderr(), err,
		"la copia de yoby %s en %s terminó sin responder (código %d); bórrala y vuelve a intentarlo", copyPath, o.Alias, code)
}

// binaryFingerprint guarda la huella del binario de este proceso: leer sus
// decenas de MB en cada conexión gasta CPU sin parar en un control abierto, que
// se conecta cada pocos segundos.
var binaryFingerprint = fingerprintCache{hash: FileFingerprint}

// fingerprintCache es la última huella calculada. Vale mientras el archivo sea
// el mismo: si se reemplaza (una versión nueva de yoby), se vuelve a calcular.
type fingerprintCache struct {
	hash func(file string) (string, error)

	mu   sync.Mutex
	file string
	stat fileStat
	fp   string
}

// fileStat dice si un archivo es el mismo y sin cambios.
type fileStat struct {
	dev, ino     uint64
	size         int64
	mtime, ctime syscall.Timespec
}

func (c *fingerprintCache) of(file string) (string, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(file, &st); err != nil {
		return "", fmt.Errorf("no se pudo leer el binario de yoby %s: %w", file, err)
	}
	now := fileStat{dev: uint64(st.Dev), ino: st.Ino, size: st.Size, mtime: st.Mtim, ctime: st.Ctim}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fp != "" && c.file == file && c.stat == now {
		return c.fp, nil
	}
	fp, err := c.hash(file)
	if err != nil {
		return "", err
	}
	c.file, c.stat, c.fp = file, now, fp
	return fp, nil
}

// FileFingerprint devuelve el SHA-256 en hex del archivo.
func FileFingerprint(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", fmt.Errorf("no se pudo leer el binario de yoby %s: %w", file, err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("no se pudo leer el binario de yoby %s: %w", file, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func isHex(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
