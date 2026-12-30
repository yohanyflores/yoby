package remote

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testServeSubcommand = "__target-serve-test"

// TestMain hace del binario de test la copia de yoby: ejecutado con
// testServeSubcommand atiende el protocolo con un eco.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == testServeSubcommand {
		self, _ := os.Executable()
		fp, err := FileFingerprint(self)
		if err != nil {
			os.Exit(2)
		}
		home, _ := os.UserHomeDir()
		hello := Hello{Fingerprint: fp, OS: runtime.GOOS, Arch: runtime.GOARCH, Home: home, UID: os.Getuid(), GID: os.Getgid()}
		err = Serve(context.Background(), os.Stdin, os.Stdout, hello, func(_ context.Context, op string, args json.RawMessage) (any, any) {
			return map[string]string{"op": op, "args": string(args)}, nil
		})
		if err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeSSH ejecuta la línea remota con una shell de login local y un home de
// target propio, como la recibiría sshd.
type fakeSSH struct {
	t     *testing.T
	home  string
	shell []string // shell de login con sus opciones, sin -c
	bin   string   // carpeta con el uname falso
	env   []string

	mu             sync.Mutex
	calls          [][]string
	noise          string
	fail255        bool
	truncateUpload int
	beforeUpload   func()
}

func newFakeSSH(t *testing.T, home string) *fakeSSH {
	t.Helper()
	bin := t.TempDir()
	uname := "#!/bin/sh\ncase \"$1\" in -s) echo \"$FAKE_UNAME_S\";; -m) echo \"$FAKE_UNAME_M\";; esac\n"
	if err := os.WriteFile(filepath.Join(bin, "uname"), []byte(uname), 0o755); err != nil {
		t.Fatal(err)
	}
	machine := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	return &fakeSSH{t: t, home: home, shell: []string{"sh"}, bin: bin,
		env: []string{"FAKE_UNAME_S=Linux", "FAKE_UNAME_M=" + machine}}
}

func (f *fakeSSH) command(ctx context.Context, args []string) (*exec.Cmd, string) {
	f.t.Helper()
	f.mu.Lock()
	f.calls = append(f.calls, append([]string(nil), args...))
	f.mu.Unlock()
	if len(args) < 3 || args[len(args)-3] != "--" {
		f.t.Fatalf("falta -- antes del alias: %q", args)
	}
	line := args[len(args)-1]
	argv := append(append([]string(nil), f.shell[1:]...), "-c", line)
	cmd := exec.CommandContext(ctx, f.shell[0], argv...)
	cmd.Env = append([]string{"HOME=" + f.home, "PATH=" + f.bin + ":" + os.Getenv("PATH")}, f.env...)
	return cmd, line
}

func kindOf(line string) string {
	switch {
	case strings.Contains(line, "uname -s"):
		return "sondeo"
	case strings.Contains(line, "set -C"):
		return "subida"
	}
	return "servidor"
}

func (f *fakeSSH) kinds() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		out = append(out, kindOf(c[len(c)-1]))
	}
	return out
}

func (f *fakeSSH) Run(ctx context.Context, args []string, stdin io.Reader) (Result, error) {
	cmd, line := f.command(ctx, args)
	if f.fail255 {
		return Result{Code: 255, Stderr: "ssh: connect to host srv port 22: Connection refused\n"}, nil
	}
	if kindOf(line) == "subida" {
		if f.beforeUpload != nil {
			f.beforeUpload()
		}
		if f.truncateUpload > 0 {
			stdin = io.LimitReader(stdin, int64(f.truncateUpload))
			f.truncateUpload = 0
		}
	}
	cmd.Stdin = stdin
	var out, errOut strings.Builder
	out.WriteString(f.noise)
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	err := cmd.Run()
	res := Result{Stdout: []byte(out.String()), Stderr: errOut.String()}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.Code = exitErr.ExitCode()
		err = nil
	}
	return res, err
}

func (f *fakeSSH) Start(ctx context.Context, args []string) (Proc, error) {
	cmd, _ := f.command(ctx, args)
	return StartProc(cmd)
}

type fixture struct {
	ssh    *fakeSSH
	home   string
	binary string
	fp     string
	opts   Options
}

func (fx fixture) copyPath() string {
	return filepath.Join(fx.home, ".cache", "yoby", "bin", "yoby-"+fx.fp)
}

func newFixture(t *testing.T, home string) fixture {
	t.Helper()
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fp, err := FileFingerprint(binary)
	if err != nil {
		t.Fatal(err)
	}
	ssh := newFakeSSH(t, home)
	return fixture{ssh: ssh, home: home, binary: binary, fp: fp, opts: Options{
		Alias:      "srv",
		Binary:     binary,
		Subcommand: testServeSubcommand,
		ExpandRoot: func(h string) string { return h + "/yoby" },
		Runner:     ssh,
	}}
}

func connectOK(t *testing.T, fx fixture) *Conn {
	t.Helper()
	conn, err := Connect(context.Background(), fx.opts)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	var out map[string]string
	if err := conn.Client.Call(context.Background(), "eco", map[string]int{"n": 1}, &out); err != nil || out["op"] != "eco" {
		t.Fatalf("eco = %v, %v", out, err)
	}
	if conn.Client.Hello().Fingerprint != fx.fp || conn.Copy != fx.copyPath() || conn.Home != fx.home || conn.Root != fx.home+"/yoby" {
		t.Fatalf("conexión = %+v, saludo %+v", conn, conn.Client.Hello())
	}
	return conn
}

func requireKind(t *testing.T, err, kind error) {
	t.Helper()
	if !errors.Is(err, kind) {
		t.Fatalf("error = %v, esperaba %v", err, kind)
	}
}

func TestConnectArgs(t *testing.T) {
	fx := newFixture(t, filepath.Join(t.TempDir(), "home"))
	fx.opts.Alias = "-oProxyCommand=algo"
	fx.opts.ControlPath = "/tmp/yoby-1000/ssh/%C"
	connectOK(t, fx)
	want := []string{"-a", "-T", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3", "-o", "ControlMaster=auto", "-o", "ControlPersist=30", "-o", "ControlPath=/tmp/yoby-1000/ssh/%C", "--", "-oProxyCommand=algo"}
	probe, _ := RemoteCommand(probeScript, fx.fp)
	upload, _ := RemoteCommand(uploadScript, fx.copyPath(), sizeOf(t, fx.binary))
	server, _ := RemoteCommand(serverScript, fx.copyPath(), testServeSubcommand)
	calls := fx.ssh.calls
	if len(calls) != 3 {
		t.Fatalf("llamadas = %d, esperaba sondeo, subida y servidor", len(calls))
	}
	for i, line := range []string{probe, upload, server} {
		got := strings.Join(calls[i], "\x00")
		if exp := strings.Join(append(append([]string(nil), want...), line), "\x00"); got != exp {
			t.Errorf("llamada %d:\n got  %q\n want %q", i, calls[i], append(want, line))
		}
	}
	// Con un plazo de conexión, lo lleva cada ssh, y nada más: el contexto no
	// tiene plazo, así que una subida lenta no se corta.
	fx = newFixture(t, filepath.Join(t.TempDir(), "home"))
	fx.opts.ConnectTimeout = 10 * time.Second
	connectOK(t, fx)
	if len(fx.ssh.calls) != 3 {
		t.Fatalf("llamadas con plazo = %d", len(fx.ssh.calls))
	}
	for i, call := range fx.ssh.calls {
		if n := len(call); n < 5 || strings.Join(call[n-5:n-2], " ") != "-o ConnectTimeout=10 --" {
			t.Errorf("llamada %d sin el plazo: %q", i, call)
		}
	}
	// Sin preguntas (ADR-0038): cada ssh lleva BatchMode, y nada más cambia.
	fx = newFixture(t, filepath.Join(t.TempDir(), "home"))
	fx.opts.ControlPath = "/tmp/yoby-1000/ssh/%C"
	fx.opts.BatchMode = true
	connectOK(t, fx)
	batch := append(slices.Clone(want[:len(want)-2]), "-o", "BatchMode=yes", "--", fx.opts.Alias)
	upload, _ = RemoteCommand(uploadScript, fx.copyPath(), sizeOf(t, fx.binary))
	server, _ = RemoteCommand(serverScript, fx.copyPath(), testServeSubcommand)
	for i, line := range []string{probe, upload, server} {
		got := strings.Join(fx.ssh.calls[i], "\x00")
		if exp := strings.Join(append(slices.Clone(batch), line), "\x00"); got != exp {
			t.Errorf("llamada %d con la marca:\n got  %q\n want %q", i, fx.ssh.calls[i], append(batch, line))
		}
	}
	// Con su propia línea de opciones (la publicación), no se repite.
	o := Options{Alias: "srv", BatchMode: true, connArgs: []string{"-o", "BatchMode=yes"}}
	if got := o.args("cmd"); strings.Join(got, " ") != "-o BatchMode=yes -- srv cmd" {
		t.Errorf("publicación = %q", got)
	}
	// Sin ControlPath no hay conexión maestra.
	if got := BaseArgs(""); strings.Join(got, " ") != "-a -T -o ServerAliveInterval=15 -o ServerAliveCountMax=3" {
		t.Errorf("BaseArgs sin maestra = %q", got)
	}
}

func sizeOf(t *testing.T, file string) string {
	t.Helper()
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	return strconv.FormatInt(info.Size(), 10)
}

func TestConnectUploadsOnceAndReuses(t *testing.T) {
	fx := newFixture(t, filepath.Join(t.TempDir(), "mi home"))
	connectOK(t, fx)
	info, err := os.Lstat(fx.copyPath())
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o500 {
		t.Fatalf("copia: %v, %v", info, err)
	}
	entries, _ := os.ReadDir(filepath.Dir(fx.copyPath()))
	if len(entries) != 1 {
		t.Fatalf("quedaron temporales en la caché: %v", entries)
	}
	if got := strings.Join(fx.ssh.kinds(), ","); got != "sondeo,subida,servidor" {
		t.Fatalf("primera conexión: %s", got)
	}
	fx.ssh.calls = nil
	connectOK(t, fx)
	if got := strings.Join(fx.ssh.kinds(), ","); got != "sondeo,servidor" {
		t.Fatalf("copia ya subida: %s", got)
	}
}

func TestConnectUploadRace(t *testing.T) {
	fx := newFixture(t, filepath.Join(t.TempDir(), "home"))
	fx.ssh.beforeUpload = func() {
		// Otro proceso publica la misma copia entre el sondeo y la subida.
		data, err := os.ReadFile(fx.binary)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(fx.copyPath()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fx.copyPath(), data, 0o500); err != nil {
			t.Fatal(err)
		}
	}
	connectOK(t, fx)
	entries, _ := os.ReadDir(filepath.Dir(fx.copyPath()))
	if len(entries) != 1 {
		t.Fatalf("quedaron temporales: %v", entries)
	}
}

func TestConnectCutUpload(t *testing.T) {
	fx := newFixture(t, filepath.Join(t.TempDir(), "home"))
	fx.ssh.truncateUpload = 1000
	_, err := Connect(context.Background(), fx.opts)
	requireKind(t, err, ErrSSHFailed)
	if _, serr := os.Lstat(fx.copyPath()); !errors.Is(serr, os.ErrNotExist) {
		t.Fatalf("una subida cortada se publicó: %v", serr)
	}
	entries, _ := os.ReadDir(filepath.Dir(fx.copyPath()))
	if len(entries) != 0 {
		t.Fatalf("quedaron temporales: %v", entries)
	}
	connectOK(t, fx) // el reintento la completa
}

func placeCopy(t *testing.T, fx fixture, write func(path string)) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(fx.copyPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	write(fx.copyPath())
}

func TestConnectUnusableCopy(t *testing.T) {
	cases := map[string]func(t *testing.T, fx fixture, witness string){
		"enlace": func(t *testing.T, fx fixture, witness string) {
			script := filepath.Join(t.TempDir(), "testigo")
			writeExec(t, script, "#!/bin/sh\ntouch "+witness+"\n")
			placeCopy(t, fx, func(p string) {
				if err := os.Symlink(script, p); err != nil {
					t.Fatal(err)
				}
			})
		},
		"otro contenido": func(t *testing.T, fx fixture, _ string) {
			data, err := os.ReadFile(fx.binary)
			if err != nil {
				t.Fatal(err)
			}
			placeCopy(t, fx, func(p string) {
				if err := os.WriteFile(p, append(data, "más"...), 0o500); err != nil {
					t.Fatal(err)
				}
			})
		},
		"termina sin marca": func(t *testing.T, fx fixture, _ string) {
			placeCopy(t, fx, func(p string) { writeExec(t, p, "#!/bin/sh\nexit 0\n") })
		},
		"termina con 255": func(t *testing.T, fx fixture, _ string) {
			placeCopy(t, fx, func(p string) { writeExec(t, p, "#!/bin/sh\nexit 255\n") })
		},
		"carpeta": func(t *testing.T, fx fixture, _ string) {
			placeCopy(t, fx, func(p string) {
				if err := os.Mkdir(p, 0o700); err != nil {
					t.Fatal(err)
				}
			})
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t, filepath.Join(t.TempDir(), "home"))
			witness := filepath.Join(t.TempDir(), "ejecutado")
			setup(t, fx, witness)
			_, err := Connect(context.Background(), fx.opts)
			requireKind(t, err, ErrBinaryMismatch)
			if errors.Is(err, ErrSSHFailed) {
				t.Fatalf("no debe ser un fallo de SSH: %v", err)
			}
			if !strings.Contains(err.Error(), fx.copyPath()) {
				t.Fatalf("el mensaje no indica la ruta: %v", err)
			}
			if _, serr := os.Stat(witness); serr == nil {
				t.Fatal("se ejecutó el testigo")
			}
			want := map[string]string{"enlace": "no es un archivo regular", "carpeta": "no es un archivo regular",
				"otro contenido": "no coincide", "termina sin marca": "sin responder", "termina con 255": "código 1"}[name]
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("esperaba %q en %v", want, err)
			}
		})
	}
}

func writeExec(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestConnectPlatform(t *testing.T) {
	machine := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	other := map[string]string{"amd64": "aarch64", "arm64": "x86_64"}[runtime.GOARCH]
	otherGo := map[string]string{"amd64": "arm64", "arm64": "amd64"}[runtime.GOARCH]
	for name, c := range map[string]struct{ s, m, want string }{
		"otra arquitectura":                   {"Linux", other, "linux/" + otherGo},
		"otro sistema con la misma arquitec.": {"Darwin", machine, "darwin/" + runtime.GOARCH},
	} {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t, filepath.Join(t.TempDir(), "home"))
			fx.ssh.env = []string{"FAKE_UNAME_S=" + c.s, "FAKE_UNAME_M=" + c.m}
			_, err := Connect(context.Background(), fx.opts)
			requireKind(t, err, ErrArchUnsupported)
			if !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), runtime.GOOS+"/"+runtime.GOARCH) {
				t.Fatalf("el mensaje no nombra las dos plataformas: %v", err)
			}
			if _, serr := os.Stat(filepath.Join(fx.home, ".cache")); !errors.Is(serr, os.ErrNotExist) {
				t.Fatal("se creó algo en el target")
			}
		})
	}
}

func TestConnectHomeCharacters(t *testing.T) {
	for name, dir := range map[string]string{
		"comilla simple":  "ho'me",
		"barra invertida": `ho\me`,
		"salto de línea":  "ho\nme",
	} {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t, filepath.Join(t.TempDir(), dir))
			_, err := Connect(context.Background(), fx.opts)
			requireKind(t, err, ErrArchUnsupported)
			if got := strings.Join(fx.ssh.kinds(), ","); got != "sondeo" {
				t.Fatalf("después del rechazo hubo %s", got)
			}
		})
	}
}

func TestConnectRootConflict(t *testing.T) {
	for name, c := range map[string]struct {
		root     func(home string) string
		conflict bool
	}{
		"igual a la caché":      {func(h string) string { return h + "/.cache/yoby" }, true},
		"igual con barra final": {func(h string) string { return h + "/.cache/yoby/" }, true},
		"el home":               {func(h string) string { return h }, true},
		"ancestro":              {func(h string) string { return h + "/.cache" }, true},
		"dentro (bin)":          {func(h string) string { return h + "/.cache/yoby/bin/x" }, true},
		"dentro (log)":          {func(h string) string { return h + "/.cache/yoby/log" }, true},
		"dentro sin limpiar":    {func(h string) string { return h + "/datos/../.cache/yoby/raiz" }, true},
		"vecina con prefijo":    {func(h string) string { return h + "/.cache/yoby2" }, false},
	} {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t, filepath.Join(t.TempDir(), "home"))
			fx.opts.ExpandRoot = c.root
			// Una copia que es un enlace: root_conflict va antes que binary_mismatch.
			placeCopy(t, fx, func(p string) {
				if err := os.Symlink("/bin/true", p); err != nil {
					t.Fatal(err)
				}
			})
			_, err := Connect(context.Background(), fx.opts)
			if !c.conflict {
				requireKind(t, err, ErrBinaryMismatch)
				return
			}
			requireKind(t, err, ErrRootConflict)
			if !strings.Contains(err.Error(), filepath.Join(fx.home, ".cache", "yoby")) {
				t.Fatalf("el mensaje no nombra la caché: %v", err)
			}
		})
	}
}

func TestConnectNoiseAndSSHFailure(t *testing.T) {
	fx := newFixture(t, filepath.Join(t.TempDir(), "home"))
	fx.ssh.noise = "Bienvenido a srv\nÚltimo acceso: ayer\n"
	connectOK(t, fx)

	fx = newFixture(t, filepath.Join(t.TempDir(), "home"))
	fx.ssh.fail255 = true
	_, err := Connect(context.Background(), fx.opts)
	requireKind(t, err, ErrSSHFailed)
	if !strings.Contains(err.Error(), "srv") || !strings.Contains(err.Error(), "Connection refused") {
		t.Fatalf("falta el alias o el diagnóstico: %v", err)
	}
}

// La línea remota llega igual con la shell de login sh, bash, zsh o fish,
// con espacios y metacaracteres en el home.
func TestConnectLoginShells(t *testing.T) {
	shells := map[string][]string{
		"sh":   {"sh"},
		"bash": {"bash", "--norc", "--noprofile"},
		"zsh":  {"zsh", "-f"},
		"fish": {"fish", "--no-config"},
	}
	for name, shell := range shells {
		t.Run(name, func(t *testing.T) {
			if _, err := exec.LookPath(shell[0]); err != nil {
				t.Skipf("%s no está instalada", shell[0])
			}
			home := filepath.Join(t.TempDir(), "h o$HOME;*&|\"`(x)#~!{a,b}%")
			fx := newFixture(t, home)
			fx.ssh.shell = shell
			connectOK(t, fx)
			if _, err := os.Lstat(fx.copyPath()); err != nil {
				t.Fatalf("la copia no quedó en la ruta exacta: %v", err)
			}
		})
	}
}

func TestRemoteCommandRejectsNonLiterals(t *testing.T) {
	for _, s := range []string{"a'b", `a\b`, "a\nb", "a\tb", "a\x7fb"} {
		if _, err := RemoteCommand(serverScript, s); err == nil {
			t.Errorf("%q debía rechazarse", s)
		}
	}
	for _, script := range []string{probeScript, uploadScript, serverScript} {
		if !literalInShells(script) {
			t.Errorf("un script fijo no es literal: %q", script)
		}
	}
}

// La huella se calcula una vez, también con conexiones a la vez, y de nuevo
// solo si el binario se reemplaza.
func TestFingerprintCache(t *testing.T) {
	file := filepath.Join(t.TempDir(), "yoby")
	write := func(content string) {
		t.Helper()
		// Como un instalador: otro archivo toma el nombre.
		if err := os.WriteFile(file+".new", []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(file+".new", file); err != nil {
			t.Fatal(err)
		}
	}
	write("uno")
	var hashed atomic.Int32
	c := fingerprintCache{hash: func(f string) (string, error) { hashed.Add(1); return FileFingerprint(f) }}
	check := func(times int32) {
		t.Helper()
		want, err := FileFingerprint(file)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				if got, err := c.of(file); err != nil || got != want {
					t.Errorf("huella = %s, %v; quiero %s", got, err, want)
				}
			})
		}
		wg.Wait()
		if n := hashed.Load(); n != times {
			t.Fatalf("se calculó %d veces, quiero %d", n, times)
		}
	}
	check(1)
	check(1)
	old, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	write("dos")
	if err := os.Chtimes(file, old.ModTime(), old.ModTime()); err != nil {
		t.Fatal(err)
	}
	check(2)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if _, err := c.of(file); err == nil {
		t.Fatal("dio la huella de un binario que ya no está")
	}
}
