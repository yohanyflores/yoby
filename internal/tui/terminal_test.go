package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/charmbracelet/x/ansi"

	"github.com/yohanyflores/yoby/internal/commands"
)

// Estos tests corren el manager de verdad, en una pseudo-terminal que es la
// terminal de control de un proceso hijo: el mismo binario de tests, que
// entra por TestTerminalChild. Así Ctrl+C es SIGINT, como en una terminal.

const (
	childEnv   = "YOBY_TUI_CHILD"
	summaryEnv = "YOBY_TUI_SUMMARY"
	answerEnv  = "YOBY_TUI_ANSWER"
)

// summary es lo que el hijo cuenta al terminar, y lo que anota mientras.
type summary struct {
	Events   []string `json:"events"`
	Selected string   `json:"selected"`
	State    string   `json:"state"`
	Failure  string   `json:"failure"`
	Canceled bool     `json:"canceled"`
	Err      string   `json:"err"`
}

// childLog anota eventos del hijo en un archivo, línea por línea, para que
// el test los vea mientras corre.
type childLog struct {
	mu   sync.Mutex
	path string
}

func (l *childLog) note(event string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := os.OpenFile(l.path+".events", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, event)
}

// ask pregunta como ssh-add: un proceso hijo que lee de la terminal y
// muere con el Ctrl+C. Guarda la respuesta en el archivo de answerEnv.
func ask(ctx context.Context, prompt string) error {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", `printf '%s' "$1" >&2; IFS= read -r x || exit 1; printf '%s' "$x" > "$2"`, "sh", prompt, os.Getenv(answerEnv))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stderr, os.Stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// childCommands son los casos de uso del hijo: un workspace api en laptop.
func childCommands(scenario string, log *childLog) Commands {
	item := commands.WorkspaceListItem{
		Workspace: "api", Project: "pagos", Target: "laptop", Identity: "trabajo",
		State: commands.WorkspaceUnchecked, LastOpened: hoursAgo(1),
	}
	var mu sync.Mutex
	state := commands.WorkspaceStopped
	return Commands{
		Projects: func(context.Context) (commands.ProjectListResult, error) {
			return commands.ProjectListResult{Projects: []commands.ProjectListItem{{ID: "pagos", Icon: "shapes"}}}, nil
		},
		Workspaces: func(ctx context.Context, opts commands.WorkspaceListOptions) (commands.WorkspaceListResult, error) {
			it := item
			if opts.NoState {
				return commands.WorkspaceListResult{Workspaces: []commands.WorkspaceListItem{it}}, nil
			}
			marked := commands.PromptsDisabled(ctx)
			log.note(fmt.Sprintf("query marked=%v", marked))
			if scenario == "ssh" && marked {
				it.State = commands.WorkspaceUnknown
				return commands.WorkspaceListResult{
					Workspaces:   []commands.WorkspaceListItem{it},
					TargetErrors: []commands.WorkspaceListTargetError{{Target: "laptop", Code: "target.ssh_failed", Message: "Permission denied (publickey,password)"}},
				}, nil
			}
			if scenario == "ssh" {
				if err := ask(ctx, "yoby@laptop's password: "); err != nil {
					return commands.WorkspaceListResult{}, err
				}
				mu.Lock()
				state = commands.WorkspaceRunning
				mu.Unlock()
			}
			mu.Lock()
			it.State = state
			mu.Unlock()
			return commands.WorkspaceListResult{Workspaces: []commands.WorkspaceListItem{it}}, nil
		},
		Open: func(ctx context.Context, opts commands.OpenOptions) (commands.OpenResult, error) {
			marked := commands.PromptsDisabled(ctx)
			log.note(fmt.Sprintf("open marked=%v", marked))
			switch {
			case scenario == "signal":
				<-ctx.Done()
				// Deshacer lo empezado lleva su tiempo.
				time.Sleep(300 * time.Millisecond)
				log.note("open undone")
				return commands.OpenResult{}, ctx.Err()
			case marked:
				return commands.OpenResult{}, &commands.Error{Code: "identity.passphrase_required", Message: "la llave pide su passphrase"}
			}
			if err := ask(ctx, "Enter passphrase for /home/yoby/.ssh/id_ed25519: "); err != nil {
				return commands.OpenResult{}, err
			}
			fmt.Fprintln(opts.Progress, "Identity added")
			mu.Lock()
			state = commands.WorkspaceRunning
			mu.Unlock()
			return commands.OpenResult{Workspace: "api"}, nil
		},
		Stop: func(context.Context, commands.WorkspaceStopOptions) (commands.WorkspaceStopResult, error) {
			return commands.WorkspaceStopResult{}, errors.New("no se usa")
		},
		Icon: func(context.Context, string, int) commands.IconResult {
			if strings.HasPrefix(scenario, "icons") {
				return commands.IconResult{Image: testIcon(), Color: "#89B4FA"}
			}
			return commands.IconResult{Color: "#89B4FA"}
		},
		Filter:     func() []string { return nil },
		SaveFilter: func([]string) error { return nil },
		Now:        func() time.Time { return now },
	}
}

// TestTerminalChild es el hijo: solo corre dentro de los tests de abajo.
func TestTerminalChild(t *testing.T) {
	scenario := os.Getenv(childEnv)
	if scenario == "" {
		t.Skip("solo como proceso hijo de los tests de la terminal")
	}
	log := &childLog{path: os.Getenv(summaryEnv)}
	m := newModel(context.Background(), childCommands(scenario, log))
	err := runModel(m, os.Stdin, os.Stdout)
	log.note("exit")
	s := summary{Selected: m.selected}
	if err != nil {
		s.Err = err.Error()
	}
	if e := m.entries["api"]; e != nil {
		s.State = e.state
		if e.failure != nil {
			s.Failure, s.Canceled = e.failure.code, e.failure.cancelled
		}
	}
	data, _ := json.Marshal(s)
	if err := os.WriteFile(log.path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// pty es una pseudo-terminal con lo que se va escribiendo en ella.
type pty struct {
	t      *testing.T
	master *os.File
	slave  *os.File
	mu     sync.Mutex
	out    bytes.Buffer
}

func openPTY(t *testing.T, cols, rows int) *pty {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skipf("sin pseudo-terminales: %v", err)
	}
	var unlock int32
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); errno != 0 {
		t.Fatalf("TIOCSPTLCK: %v", errno)
	}
	var n uint32
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), syscall.TIOCGPTN, uintptr(unsafe.Pointer(&n))); errno != 0 {
		t.Fatalf("TIOCGPTN: %v", errno)
	}
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("abrir la pseudo-terminal: %v", err)
	}
	ws := struct{ rows, cols, x, y uint16 }{uint16(rows), uint16(cols), 0, 0}
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, slave.Fd(), syscall.TIOCSWINSZ, uintptr(unsafe.Pointer(&ws))); errno != 0 {
		t.Fatalf("TIOCSWINSZ: %v", errno)
	}
	p := &pty{t: t, master: master, slave: slave}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := master.Read(buf)
			p.mu.Lock()
			p.out.Write(buf[:n])
			p.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		_ = slave.Close()
		_ = master.Close()
	})
	return p
}

func (p *pty) termios() syscall.Termios {
	p.t.Helper()
	var tio syscall.Termios
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, p.slave.Fd(), syscall.TCGETS, uintptr(unsafe.Pointer(&tio))); errno != 0 {
		p.t.Fatalf("TCGETS: %v", errno)
	}
	return tio
}

func (p *pty) raw() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.String()
}

// mark es hasta dónde se leyó: waitFor busca después de él.
func (p *pty) mark() int { return len(p.raw()) }

// waitFor espera que aparezca text, sin colores, después de from; devuelve
// dónde empieza en lo escrito.
func (p *pty) waitFor(from int, text string) int {
	p.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		raw := p.raw()[from:]
		if i := strings.Index(ansi.Strip(raw), text); i >= 0 {
			// La posición en lo escrito, con colores: la del primer prefijo
			// que ya lo contiene.
			for j := range len(raw) + 1 {
				if strings.Contains(ansi.Strip(raw[:j]), text) {
					return from + j
				}
			}
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("no apareció %q; la pantalla dice:\n%s", text, ansi.Strip(p.raw()[from:]))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (p *pty) write(s string) {
	p.t.Helper()
	if _, err := p.master.Write([]byte(s)); err != nil {
		p.t.Fatalf("escribir en la terminal: %v", err)
	}
}

// child es el manager corriendo en la pseudo-terminal.
type child struct {
	t       *testing.T
	p       *pty
	cmd     *exec.Cmd
	summary string
	answer  string
	done    chan error
	before  syscall.Termios
}

func startChild(t *testing.T, scenario string) *child {
	t.Helper()
	if testing.Short() {
		t.Skip("abre una pseudo-terminal")
	}
	p := openPTY(t, 120, 36)
	dir := t.TempDir()
	c := &child{t: t, p: p, summary: filepath.Join(dir, "summary.json"), answer: filepath.Join(dir, "answer"), done: make(chan error, 1)}
	c.before = p.termios()
	c.cmd = exec.Command(os.Args[0], "-test.run=^TestTerminalChild$", "-test.timeout=60s")
	// Sin multiplexores, y kitty solo si el escenario lo pide.
	term := "xterm-256color"
	if strings.HasPrefix(scenario, "icons") {
		term = "xterm-kitty"
	}
	for _, kv := range os.Environ() {
		switch k, _, _ := strings.Cut(kv, "="); k {
		case "TMUX", "STY", "ZELLIJ", "TERM", "TERM_PROGRAM", "LC_TERMINAL", "COLORTERM":
		default:
			c.cmd.Env = append(c.cmd.Env, kv)
		}
	}
	if scenario == "icons-zellij" {
		c.cmd.Env = append(c.cmd.Env, "ZELLIJ=0")
	}
	c.cmd.Env = append(c.cmd.Env, childEnv+"="+scenario, summaryEnv+"="+c.summary, answerEnv+"="+c.answer, "TERM="+term, "COLORTERM=truecolor")
	c.cmd.Stdin, c.cmd.Stdout, c.cmd.Stderr = p.slave, p.slave, p.slave
	c.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := c.cmd.Start(); err != nil {
		t.Fatalf("lanzar el manager: %v", err)
	}
	go func() { c.done <- c.cmd.Wait() }()
	t.Cleanup(func() {
		if c.cmd.ProcessState == nil {
			_ = c.cmd.Process.Kill()
			<-c.done
		}
	})
	return c
}

// wait espera que el hijo termine bien y devuelve lo que contó.
func (c *child) wait() summary {
	c.t.Helper()
	select {
	case err := <-c.done:
		if err != nil {
			c.t.Fatalf("el manager terminó mal: %v\n%s", err, ansi.Strip(c.p.raw()))
		}
	case <-time.After(20 * time.Second):
		c.t.Fatalf("el manager no terminó; la pantalla dice:\n%s", ansi.Strip(c.p.raw()))
	}
	data, err := os.ReadFile(c.summary)
	if err != nil {
		c.t.Fatalf("el manager no dejó su resumen: %v", err)
	}
	var s summary
	if err := json.Unmarshal(data, &s); err != nil {
		c.t.Fatal(err)
	}
	events, _ := os.ReadFile(c.summary + ".events")
	s.Events = strings.Split(strings.TrimSpace(string(events)), "\n")
	return s
}

func (c *child) alive() bool {
	return c.cmd.ProcessState == nil && c.cmd.Process.Signal(syscall.Signal(0)) == nil
}

// restored comprueba que la terminal quedó como estaba: el mismo modo y
// fuera de la pantalla alterna.
func (c *child) restored() {
	c.t.Helper()
	after := c.p.termios()
	if after.Lflag != c.before.Lflag || after.Iflag != c.before.Iflag || after.Oflag != c.before.Oflag {
		c.t.Errorf("la terminal no quedó como estaba: lflag %#x → %#x, iflag %#x → %#x", c.before.Lflag, after.Lflag, c.before.Iflag, after.Iflag)
	}
	// Lo último que escribió el hijo puede no haberse leído todavía.
	deadline := time.Now().Add(3 * time.Second)
	for {
		raw := c.p.raw()
		if strings.LastIndex(raw, "\x1b[?1049l") > strings.LastIndex(raw, "\x1b[?1049h") {
			return
		}
		if time.Now().After(deadline) {
			c.t.Error("al salir quedó en la pantalla alterna")
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ceded comprueba que, cuando aparece la pregunta en at, el manager ya
// dejó la pantalla alterna.
func (c *child) ceded(at int) {
	c.t.Helper()
	raw := c.p.raw()[:at]
	if strings.LastIndex(raw, "\x1b[?1049l") < strings.LastIndex(raw, "\x1b[?1049h") {
		c.t.Fatalf("la pregunta apareció encima del manager:\n%q", raw[max(0, len(raw)-400):])
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Llave con passphrase: la terminal muestra la pregunta sin restos del
// manager, y al responderla se abre api y vuelve el manager con api elegido.
func TestTerminalPassphraseAnswered(t *testing.T) {
	c := startChild(t, "passphrase")
	c.p.waitFor(0, "vista previa")
	from := c.p.mark()
	c.p.write("\r")
	at := c.p.waitFor(from, "Enter passphrase for")
	c.ceded(at)
	c.p.write("secreto\r")
	back := c.p.waitFor(at, "en marcha")
	if !strings.Contains(c.p.raw()[at:back], "\x1b[?1049h") {
		t.Fatal("el manager no volvió a la pantalla alterna")
	}
	c.p.write("q")
	s := c.wait()
	if s.State != commands.WorkspaceRunning || s.Selected != "api" || s.Failure != "" {
		t.Fatalf("resumen = %+v", s)
	}
	if !contains(s.Events, "open marked=true") || !contains(s.Events, "open marked=false") {
		t.Fatalf("eventos = %v: quiero la apertura sin preguntas y la repetida con la terminal", s.Events)
	}
	if got, _ := os.ReadFile(c.answer); string(got) != "secreto" {
		t.Fatalf("la pregunta recibió %q", got)
	}
	c.restored()
}

// Pregunta cancelada: Ctrl+C vuelve al manager, api no se abrió, y su
// vista previa lo dice.
func TestTerminalPassphraseCanceled(t *testing.T) {
	c := startChild(t, "passphrase")
	c.p.waitFor(0, "vista previa")
	from := c.p.mark()
	c.p.write("\r")
	at := c.p.waitFor(from, "Enter passphrase for")
	c.p.write("\x03")
	c.p.waitFor(at, "Se canceló la apertura")
	if !c.alive() {
		t.Fatal("Ctrl+C terminó el manager")
	}
	c.p.write("q")
	s := c.wait()
	if s.State == commands.WorkspaceRunning || !s.Canceled || s.Selected != "api" {
		t.Fatalf("resumen = %+v", s)
	}
	c.restored()
}

// t: la consulta que falló por SSH se repite con la terminal cedida.
func TestTerminalRetryTarget(t *testing.T) {
	c := startChild(t, "ssh")
	from := c.p.waitFor(0, "conecta en la terminal")
	c.p.write("t")
	at := c.p.waitFor(from, "password:")
	c.ceded(at)
	c.p.write("clave\r")
	c.p.waitFor(at, "en marcha")
	c.p.write("q")
	s := c.wait()
	if s.State != commands.WorkspaceRunning {
		t.Fatalf("resumen = %+v", s)
	}
	if !contains(s.Events, "query marked=false") {
		t.Fatalf("eventos = %v: quiero la consulta con la terminal", s.Events)
	}
	c.restored()
}

// SIGTERM y SIGHUP con una apertura en curso: se cancela, se espera a que
// se deshaga, y el manager sale.
func TestTerminalSignalsCancelAndWait(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			c := startChild(t, "signal")
			c.p.waitFor(0, "vista previa")
			from := c.p.mark()
			c.p.write("\r")
			c.p.waitFor(from, "abriéndose")
			if err := c.cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			s := c.wait()
			undone, exit := -1, -1
			for i, e := range s.Events {
				switch e {
				case "open undone":
					undone = i
				case "exit":
					exit = i
				}
			}
			if undone < 0 || exit < undone {
				t.Fatalf("eventos = %v: quiero que la apertura se deshaga antes de salir", s.Events)
			}
			if !s.Canceled {
				t.Fatalf("resumen = %+v", s)
			}
			if sig == syscall.SIGTERM {
				c.restored()
			}
		})
	}
}

// En una terminal, `yoby` sin argumentos abre el manager: el binario de
// verdad, con un HOME vacío, dice que falta el catálogo y sale con q.
func TestTerminalYobyWithoutArguments(t *testing.T) {
	if testing.Short() {
		t.Skip("compila yoby")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "yoby")
	build := exec.Command("go", "build", "-o", bin, "../../cmd/yoby")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compilar yoby: %v\n%s", err, out)
	}
	p := openPTY(t, 100, 30)
	before := p.termios()
	home := filepath.Join(dir, "home")
	cmd := exec.Command(bin)
	cmd.Env = []string{
		"HOME=" + home, "PATH=/usr/bin:/bin", "TERM=xterm-256color",
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"XDG_STATE_HOME=" + filepath.Join(home, ".local", "state"),
		"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"),
		"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = p.slave, p.slave, p.slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			<-done
		}
	})
	p.waitFor(0, "No hay catálogo")
	p.waitFor(0, "yoby init")
	p.write("q")
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("yoby terminó mal: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("yoby no terminó con q:\n%s", ansi.Strip(p.raw()))
	}
	after := p.termios()
	if after.Lflag != before.Lflag || after.Iflag != before.Iflag {
		t.Errorf("la terminal no quedó como estaba")
	}
	if _, err := os.Stat(filepath.Join(home, ".config")); err == nil {
		t.Errorf("el manager creó configuración sin que se la pida")
	}
}
