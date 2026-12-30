package gitrelay

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/sys/git"
)

func startInProcessRelay(t *testing.T, hello HelloConfig, cfg ServerConfig) (*Client, <-chan error) {
	t.Helper()
	srvInR, srvInW := io.Pipe()
	srvOutR, srvOutW := io.Pipe()

	srvDone := make(chan error, 1)
	go func() {
		err := Serve(context.Background(), srvInR, srvOutW, cfg)
		_ = srvOutW.Close()
		_ = srvInR.Close()
		srvDone <- err
	}()

	client, err := Dial(context.Background(), srvOutR, srvInW, hello, func() error {
		_ = srvOutR.Close()
		return nil
	})
	if err != nil {
		_ = srvInW.Close()
		_ = srvOutR.Close()
		<-srvDone
		t.Fatalf("Dial falló: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Close()
		select {
		case <-srvDone:
		case <-time.After(3 * time.Second):
			t.Errorf("el servidor del relevo no terminó tras Close")
		}
	})
	return client, srvDone
}

func initTestRepo(t *testing.T) (repo string, c1 string, c2 string) {
	t.Helper()
	repo = t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = []string{
			"PATH=" + os.Getenv("PATH"),
			"HOME=" + repo,
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=Seed",
			"GIT_AUTHOR_EMAIL=seed@example.test",
			"GIT_COMMITTER_NAME=Seed",
			"GIT_COMMITTER_EMAIL=seed@example.test",
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v falló: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "a.txt")
	run("commit", "-m", "c1")
	c1 = run("rev-parse", "HEAD")

	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("commit", "-am", "c2")
	c2 = run("rev-parse", "HEAD")
	return repo, c1, c2
}

func TestArgsWithSpacesQuotesAndNULAreNotInterpreted(t *testing.T) {
	repo, _, _ := initTestRepo(t)
	client, _ := startInProcessRelay(t, HelloConfig{}, ServerConfig{})
	ctx := context.Background()

	marker := filepath.Join(t.TempDir(), "should-not-exist")
	trickyVal := `espacio 'comilla simple' "comilla doble" $(touch ` + marker + `) ; touch ` + marker

	if _, err := client.Run(ctx, git.RunOptions{
		Dir:  repo,
		Args: []string{"config", "--local", "yoby.tricky", trickyVal},
	}); err != nil {
		t.Fatalf("git config con caracteres especiales falló: %v", err)
	}

	got, err := client.Run(ctx, git.RunOptions{
		Dir:  repo,
		Args: []string{"config", "--local", "--get", "yoby.tricky"},
	})
	if err != nil {
		t.Fatalf("git config --get falló: %v", err)
	}
	if strings.TrimSuffix(got, "\n") != trickyVal {
		t.Fatalf("valor guardado = %q, esperaba %q", got, trickyVal)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("se interpretó shell sobre el argumento: %s existe", marker)
	}

	// Un argumento con byte NUL debe ser rechazado limpiamente sin truncarse ni tumbar la sesión.
	if _, err := client.Run(ctx, git.RunOptions{
		Dir:  repo,
		Args: []string{"config", "--local", "yoby.nul", "prefijo\x00sufijo"},
	}); err == nil {
		t.Fatal("esperaba rechazo para argumento con byte NUL")
	}
	if _, err := client.Run(ctx, git.RunOptions{
		Dir:  repo,
		Args: []string{"config", "--local", "--get", "yoby.nul"},
	}); err == nil {
		t.Fatal("no debía haberse guardado una clave truncada antes del NUL")
	}
	// La sesión sigue operativa después del rechazo.
	if out, err := client.Run(ctx, git.RunOptions{Dir: repo, Args: []string{"rev-parse", "--is-inside-work-tree"}}); err != nil || strings.TrimSpace(out) != "true" {
		t.Fatalf("la sesión debía seguir viva tras rechazar NUL: out=%q err=%v", out, err)
	}
}

func TestOversizedFrameRejected(t *testing.T) {
	// 1. El servidor rechaza un marco con tamaño > MaxFrameSize (64 MiB) sin asignarlo.
	var inBuf bytes.Buffer
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], MaxFrameSize+1)
	inBuf.Write(hdr[:])

	var outBuf bytes.Buffer
	err := Serve(context.Background(), &inBuf, &outBuf, ServerConfig{})
	if !errors.Is(err, ErrFrameTooLarge) || !errors.Is(err, git.ErrRelay) {
		t.Fatalf("Serve con marco >64MiB = %v, esperaba ErrFrameTooLarge/ErrRelay", err)
	}

	// El servidor responde un marco de error de protocolo antes de cerrar.
	raw, rErr := readFrame(&outBuf)
	if rErr != nil {
		t.Fatalf("esperaba respuesta de error de protocolo del servidor: %v", rErr)
	}
	var resp Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("unmarshal respuesta: %v", err)
	}
	if resp.OK || resp.ErrorKind != ErrorKindProtocol {
		t.Fatalf("respuesta inesperada: %+v", resp)
	}

	// 2. readFrame rechaza también tamaño 0 y > MaxFrameSize en el lado cliente.
	var zeroBuf bytes.Buffer
	zeroBuf.Write([]byte{0, 0, 0, 0})
	if _, err := readFrame(&zeroBuf); !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("readFrame(0) = %v, esperaba ErrFrameTooLarge", err)
	}

	// 3. B1-M4: writeRawFrame rechaza tamaño > MaxFrameSize sin escribir nada.
	var oversizedOut bytes.Buffer
	if err := writeRawFrame(&oversizedOut, make([]byte, MaxFrameSize+1)); !errors.Is(err, ErrFrameTooLarge) || !errors.Is(err, git.ErrRelay) {
		t.Fatalf("writeRawFrame(MaxFrameSize+1) = %v, esperaba ErrFrameTooLarge/ErrRelay", err)
	}
	if oversizedOut.Len() != 0 {
		t.Fatalf("writeRawFrame escribió %d bytes pese a superar el tope", oversizedOut.Len())
	}

	// 4. B1-M4: un Run con stdin demasiado grande devuelve git.ErrRelay.
	client, _ := startInProcessRelay(t, HelloConfig{}, ServerConfig{})
	bigStdin := make([]byte, MaxFrameSize) // en base64 supera 64 MiB
	_, runErr := client.Run(context.Background(), git.RunOptions{
		Dir:   "/",
		Args:  []string{"hash-object", "--stdin"},
		Stdin: bigStdin,
	})
	if !errors.Is(runErr, git.ErrRelay) || !errors.Is(runErr, ErrFrameTooLarge) {
		t.Fatalf("Run con stdin demasiado grande = %v, esperaba ErrRelay/ErrFrameTooLarge", runErr)
	}
}

func TestProtocolVersionMismatchRejected(t *testing.T) {
	srvInR, srvInW := io.Pipe()
	srvOutR, srvOutW := io.Pipe()

	srvDone := make(chan error, 1)
	go func() {
		err := Serve(context.Background(), srvInR, srvOutW, ServerConfig{})
		_ = srvOutW.Close()
		_ = srvInR.Close()
		srvDone <- err
	}()

	_, err := Dial(context.Background(), srvOutR, srvInW, HelloConfig{Version: ProtocolVersion + 1}, nil)
	if !errors.Is(err, git.ErrRelay) {
		t.Fatalf("Dial con versión incompatible = %v, esperaba git.ErrRelay", err)
	}
	if !strings.Contains(err.Error(), "versión") {
		t.Errorf("el error debía mencionar la versión incompatible: %v", err)
	}
	_ = srvOutR.Close()
	if srvErr := <-srvDone; !errors.Is(srvErr, git.ErrRelay) {
		t.Fatalf("Serve con versión incompatible = %v, esperaba git.ErrRelay", srvErr)
	}
}

func TestStdinNonZeroExitAndMissingDir(t *testing.T) {
	repo, _, _ := initTestRepo(t)
	client, _ := startInProcessRelay(t, HelloConfig{}, ServerConfig{})
	ctx := context.Background()

	// 1. Stdin: git hash-object --stdin produce el OID esperado.
	wantCmd := exec.Command("git", "hash-object", "--stdin")
	wantCmd.Dir = repo
	wantCmd.Stdin = strings.NewReader("contenido por stdin\n")
	wantBytes, err := wantCmd.Output()
	if err != nil {
		t.Fatalf("git hash-object control: %v", err)
	}
	got, err := client.Run(ctx, git.RunOptions{
		Dir:   repo,
		Args:  []string{"hash-object", "--stdin"},
		Stdin: []byte("contenido por stdin\n"),
	})
	if err != nil {
		t.Fatalf("Run con stdin falló: %v", err)
	}
	if strings.TrimSpace(got) != strings.TrimSpace(string(wantBytes)) {
		t.Fatalf("hash-object = %q, esperaba %q", strings.TrimSpace(got), strings.TrimSpace(string(wantBytes)))
	}

	// 2. Código de salida distinto de cero: devuelve *git.ExitError y NO ErrRelay.
	_, err = client.Run(ctx, git.RunOptions{
		Dir:  repo,
		Args: []string{"config", "--local", "--get", "clave.que.no.existe"},
	})
	if err == nil {
		t.Fatal("esperaba error por clave inexistente")
	}
	if errors.Is(err, git.ErrRelay) {
		t.Fatalf("código de salida != 0 no debe ser ErrRelay: %v", err)
	}
	var exitErr *git.ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != 1 {
		t.Fatalf("esperaba *git.ExitError{Code: 1}, obtuvo %T (%v)", err, err)
	}

	// 3. Directorio ausente: error propio de directorio ausente, NO ErrRelay.
	missing := filepath.Join(t.TempDir(), "no-existe")
	_, err = client.Run(ctx, git.RunOptions{
		Dir:  missing,
		Args: []string{"status"},
	})
	if !errors.Is(err, git.ErrDirNotFound) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("directorio ausente = %v, esperaba ErrDirNotFound/os.ErrNotExist", err)
	}
	if errors.Is(err, git.ErrRelay) {
		t.Fatalf("directorio ausente no debe ser ErrRelay: %v", err)
	}
}

// ADR-0033: Git termina con 0 aunque no pueda leer una referencia o una
// carpeta, y solo lo dice en la salida de errores.
func TestRunStderrReturnsWarningsOfSuccessfulGit(t *testing.T) {
	repo, _, _ := initTestRepo(t)
	client, _ := startInProcessRelay(t, HelloConfig{}, ServerConfig{})
	ctx := context.Background()

	opts := git.RunOptions{Dir: repo, Args: []string{"for-each-ref", "refs/heads/"}}
	if _, stderr, err := client.RunStderr(ctx, opts); err != nil || stderr != "" {
		t.Fatalf("repositorio sano: stderr %q, %v", stderr, err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "refs", "heads", "rota"), []byte("basura\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, err := client.RunStderr(ctx, opts)
	if err != nil || !strings.Contains(stdout, "refs/heads/main") || !strings.Contains(stderr, "refs/heads/rota") {
		t.Fatalf("rama dañada: stdout %q, stderr %q, %v", stdout, stderr, err)
	}
	if got, err := client.Run(ctx, opts); err != nil || got != stdout {
		t.Fatalf("Run = %q, %v; esperaba la misma salida", got, err)
	}
}

func TestUpdateRefStdinFullCycleWithInterleavedGitOp(t *testing.T) {
	repo, c1, c2 := initTestRepo(t)
	client, _ := startInProcessRelay(t, HelloConfig{}, ServerConfig{})
	ctx := git.WithRunner(context.Background(), client)

	// 1. Ciclo abort mediante VerifyHeadLocked (start, verify, prepare, git en medio, abort, close_stdin, wait).
	interleavedRan := false
	ref, sym, err := git.VerifyHeadLocked(ctx, repo, c2, func(checkCtx context.Context) error {
		// Otra operación git mientras update-ref --stdin está abierto en prepare.
		oid, rErr := git.ResolveCommit(checkCtx, repo, "HEAD")
		if rErr != nil {
			return rErr
		}
		if oid != c2 {
			t.Errorf("HEAD durante prepare = %q, esperaba %q", oid, c2)
		}
		interleavedRan = true
		return nil
	})
	if err != nil {
		t.Fatalf("VerifyHeadLocked vía relevo falló: %v", err)
	}
	if !sym || ref != "refs/heads/main" || !interleavedRan {
		t.Fatalf("VerifyHeadLocked = (%q, %v, interleaved=%v)", ref, sym, interleavedRan)
	}

	// 2. Ciclo commit mediante UpdateRefCASIfHead (retroceder refs/heads/main de c2 a c1 con git en medio).
	interleavedCommit := false
	if err := git.UpdateRefCASIfHead(ctx, repo, "refs/heads/main", c1, c2, func(checkCtx context.Context) error {
		oid, rErr := git.ResolveCommit(checkCtx, repo, "refs/heads/main")
		if rErr != nil {
			return rErr
		}
		if oid != c2 {
			t.Errorf("ref antes de commit = %q, esperaba %q", oid, c2)
		}
		interleavedCommit = true
		return nil
	}); err != nil {
		t.Fatalf("UpdateRefCASIfHead vía relevo falló: %v", err)
	}
	if !interleavedCommit {
		t.Fatal("no se ejecutó la operación git intermedia en UpdateRefCASIfHead")
	}
	gotOID, err := git.ResolveCommit(ctx, repo, "refs/heads/main")
	if err != nil || gotOID != c1 {
		t.Fatalf("refs/heads/main tras commit = (%q, %v), esperaba %q", gotOID, err, c1)
	}

	// 3. Ciclo directo proc.* con fallo (oldOID incorrecto) devolviendo stdout, stderr y ExitError.
	proc, err := client.StartProc(context.Background(), git.ProcOptions{
		Dir:  repo,
		Args: []string{"update-ref", "--no-deref", "--stdin"},
	})
	if err != nil {
		t.Fatalf("StartProc falló: %v", err)
	}
	if err := proc.Write(context.Background(), []byte("start\nupdate refs/heads/main "+c2+" "+c2+"\nprepare\n")); err != nil {
		t.Fatalf("proc.Write falló: %v", err)
	}
	if err := proc.CloseStdin(context.Background()); err != nil {
		t.Fatalf("proc.CloseStdin falló: %v", err)
	}
	waitRes, waitErr := proc.Wait(context.Background())
	var exitErr *git.ExitError
	if !errors.As(waitErr, &exitErr) || exitErr.Code == 0 {
		t.Fatalf("Wait tras CAS inválido = (res=%+v, err=%v), esperaba *git.ExitError != 0", waitRes, waitErr)
	}
	if strings.TrimSpace(waitRes.Stderr) == "" {
		t.Errorf("esperaba detalle en stderr al fallar update-ref, obtuvo vacío")
	}
}

func TestEOFKillsBusyChildProcessGroup(t *testing.T) {
	srvInR, srvInW := io.Pipe()
	srvOutR, srvOutW := io.Pipe()

	srvDone := make(chan error, 1)
	go func() {
		err := Serve(context.Background(), srvInR, srvOutW, ServerConfig{})
		_ = srvOutW.Close()
		_ = srvInR.Close()
		srvDone <- err
	}()

	client, err := Dial(context.Background(), srvOutR, srvInW, HelloConfig{}, nil)
	if err != nil {
		t.Fatalf("Dial falló: %v", err)
	}

	// Arrancar un hijo ocupado (`sleep 30`) vía alias de git que imprime su propio PID y hace exec sleep 30.
	proc, err := client.StartProc(context.Background(), git.ProcOptions{
		Dir:  "/",
		Args: []string{"-c", "alias.nap=!sh -c 'echo $$; exec sleep 30' _", "nap"},
	})
	if err != nil {
		t.Fatalf("StartProc(sleep) falló: %v", err)
	}

	var pidBuf bytes.Buffer
	for !bytes.Contains(pidBuf.Bytes(), []byte("\n")) {
		chunk, rErr := proc.Read(context.Background())
		pidBuf.Write(chunk)
		if rErr != nil {
			t.Fatalf("leyendo PID del hijo sleep: %v (buf=%q)", rErr, pidBuf.String())
		}
	}
	childPID, err := strconv.Atoi(strings.TrimSpace(pidBuf.String()))
	if err != nil || childPID <= 0 {
		t.Fatalf("PID inválido %q: %v", pidBuf.String(), err)
	}
	if err := syscall.Kill(childPID, 0); err != nil {
		t.Fatalf("el hijo sleep %d debía estar vivo antes de EOF: %v", childPID, err)
	}

	// Cerrar stdin del servidor (EOF): debe matar inmediatamente el grupo de procesos del hijo y salir.
	_ = srvInW.Close()

	select {
	case <-srvDone:
	case <-time.After(3 * time.Second):
		_ = syscall.Kill(childPID, syscall.SIGKILL)
		t.Fatal("Serve no terminó a tiempo tras EOF con hijo sleep activo")
	}
	_ = srvOutR.Close()

	// Confirmar que el hijo murió (ESRCH).
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(childPID, 0); errors.Is(err, syscall.ESRCH) {
			goto testBlockedRun
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = syscall.Kill(childPID, syscall.SIGKILL)
	t.Fatalf("el proceso hijo sleep %d siguió vivo tras EOF del relevo", childPID)

testBlockedRun:
	// B1-M3: un `git` bloqueado directamente en el bucle principal (`client.Run`)
	// también debe morir al llegar EOF y dejar que `Serve` vuelva.
	t.Run("git bloqueado en el bucle principal muere con EOF", func(t *testing.T) {
		inR, inW := io.Pipe()
		outR, outW := io.Pipe()

		done := make(chan error, 1)
		go func() {
			err := Serve(context.Background(), inR, outW, ServerConfig{})
			_ = outW.Close()
			_ = inR.Close()
			done <- err
		}()

		cli, err := Dial(context.Background(), outR, inW, HelloConfig{}, nil)
		if err != nil {
			t.Fatalf("Dial falló: %v", err)
		}

		pidFile := filepath.Join(t.TempDir(), "blocked.pid")
		runDone := make(chan error, 1)
		go func() {
			_, rErr := cli.Run(context.Background(), git.RunOptions{
				Dir:  "/",
				Args: []string{"-c", fmt.Sprintf("alias.nap=!sh -c 'echo $$ > %q; exec sleep 30' _", pidFile), "nap"},
			})
			runDone <- rErr
		}()

		// Esperar a que el hijo haya arrancado y escrito su PID.
		var blockedPID int
		waitStart := time.Now().Add(3 * time.Second)
		for time.Now().Before(waitStart) {
			if raw, rErr := os.ReadFile(pidFile); rErr == nil {
				if p, pErr := strconv.Atoi(strings.TrimSpace(string(raw))); pErr == nil && p > 0 {
					blockedPID = p
					break
				}
			}
			time.Sleep(15 * time.Millisecond)
		}
		if blockedPID == 0 {
			_ = inW.Close()
			_ = outR.Close()
			t.Fatal("el hijo sleep en client.Run no llegó a escribir su PID")
		}
		if err := syscall.Kill(blockedPID, 0); err != nil {
			_ = inW.Close()
			_ = outR.Close()
			t.Fatalf("el hijo sleep %d debía estar vivo antes de EOF: %v", blockedPID, err)
		}

		// Cerrar stdin mientras el bucle principal espera a cmd.Wait().
		_ = inW.Close()

		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = syscall.Kill(blockedPID, syscall.SIGKILL)
			t.Fatal("Serve no volvió a tiempo tras EOF con client.Run bloqueado")
		}
		_ = outR.Close()

		select {
		case rErr := <-runDone:
			if !errors.Is(rErr, git.ErrRelay) {
				t.Errorf("client.Run tras EOF = %v, esperaba git.ErrRelay", rErr)
			}
		case <-time.After(2 * time.Second):
			t.Error("client.Run no desbloqueó tras EOF")
		}

		deadDeadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadDeadline) {
			if err := syscall.Kill(blockedPID, 0); errors.Is(err, syscall.ESRCH) {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		_ = syscall.Kill(blockedPID, syscall.SIGKILL)
		t.Fatalf("el proceso hijo %d de client.Run siguió vivo tras EOF", blockedPID)
	})
}

type trackedHandle struct {
	released atomic.Bool
}

func (h *trackedHandle) Release() error {
	h.released.Store(true)
	return nil
}

func TestHandleReleasedExplicitlyAndOnSessionClose(t *testing.T) {
	h1 := &trackedHandle{}
	h2 := &trackedHandle{}
	var count atomic.Int32

	srvInR, srvInW := io.Pipe()
	srvOutR, srvOutW := io.Pipe()

	srvDone := make(chan error, 1)
	go func() {
		err := Serve(context.Background(), srvInR, srvOutW, ServerConfig{
			FileOps: map[string]FileOpHandler{
				"test.pin": func(_ context.Context, reg *HandleRegistry, _ uint64, _ json.RawMessage) (any, uint64, error) {
					n := count.Add(1)
					if n == 1 {
						return map[string]int{"n": 1}, reg.Register(h1), nil
					}
					return map[string]int{"n": 2}, reg.Register(h2), nil
				},
			},
		})
		_ = srvOutW.Close()
		_ = srvInR.Close()
		srvDone <- err
	}()

	client, err := Dial(context.Background(), srvOutR, srvInW, HelloConfig{}, func() error {
		_ = srvOutR.Close()
		return nil
	})
	if err != nil {
		t.Fatalf("Dial falló: %v", err)
	}

	id1, err := client.CallFileOp(context.Background(), "test.pin", 0, nil, nil)
	if err != nil || id1 == 0 {
		t.Fatalf("test.pin #1 = (%d, %v)", id1, err)
	}
	id2, err := client.CallFileOp(context.Background(), "test.pin", 0, nil, nil)
	if err != nil || id2 == 0 || id2 == id1 {
		t.Fatalf("test.pin #2 = (%d, %v)", id2, err)
	}

	// Liberación explícita de h1 con worktree.release.
	if err := client.ReleaseWorktreeHandle(context.Background(), id1); err != nil {
		t.Fatalf("ReleaseWorktreeHandle(h1) falló: %v", err)
	}
	if !h1.released.Load() {
		t.Fatal("h1 no se liberó con worktree.release")
	}
	if h2.released.Load() {
		t.Fatal("h2 no debía liberarse todavía")
	}

	// Cerrar sesión sin liberar h2: el servidor debe liberarlo al terminar.
	_ = client.Close()
	select {
	case <-srvDone:
	case <-time.After(3 * time.Second):
		t.Fatal("Serve no terminó al cerrar la sesión")
	}
	if !h2.released.Load() {
		t.Fatal("h2 no se liberó al cerrar la sesión del relevo")
	}
}

func TestIdentitySpecialCharsLocalPrecedenceAndHomeCleanup(t *testing.T) {
	// Valores con ], " y saltos de línea guardados tal cual por `git config --file`.
	specialName := "Ana ] \"B\"\nsegunda línea"
	specialAuthor := "Autor ] \"X\"\notra línea"

	srvInR, srvInW := io.Pipe()
	srvOutR, srvOutW := io.Pipe()
	srvDone := make(chan error, 1)
	go func() {
		err := Serve(context.Background(), srvInR, srvOutW, ServerConfig{})
		_ = srvOutW.Close()
		_ = srvInR.Close()
		srvDone <- err
	}()

	client, err := Dial(context.Background(), srvOutR, srvInW, HelloConfig{
		Identity: Identity{
			UserName:       specialName,
			UserEmail:      "global@example.test",
			AuthorName:     specialAuthor,
			AuthorEmail:    "author-global@example.test",
			CommitterName:  "Committer Global",
			CommitterEmail: "committer@example.test",
		},
	}, func() error {
		_ = srvOutR.Close()
		return nil
	})
	if err != nil {
		t.Fatalf("Dial falló: %v", err)
	}

	ctx := context.Background()

	// Comprobar user.useConfigOnly=true y valores con caracteres especiales tal cual.
	if got, err := client.Run(ctx, git.RunOptions{Dir: "/", Args: []string{"config", "--global", "--get", "user.useConfigOnly"}}); err != nil || strings.TrimSpace(got) != "true" {
		t.Fatalf("user.useConfigOnly = (%q, %v), esperaba true", got, err)
	}
	if got, err := client.Run(ctx, git.RunOptions{Dir: "/", Args: []string{"config", "--global", "--get", "user.name"}}); err != nil || strings.TrimSuffix(got, "\n") != specialName {
		t.Fatalf("user.name = (%q, %v), esperaba %q", got, err, specialName)
	}
	if got, err := client.Run(ctx, git.RunOptions{Dir: "/", Args: []string{"config", "--global", "--get", "author.name"}}); err != nil || strings.TrimSuffix(got, "\n") != specialAuthor {
		t.Fatalf("author.name = (%q, %v), esperaba %q", got, err, specialAuthor)
	}

	// Descubrir el HOME creado por el relevo y confirmar que está en /tmp con permisos 0700.
	originOut, err := client.Run(ctx, git.RunOptions{Dir: "/", Args: []string{"config", "--global", "--show-origin", "--get", "user.email"}})
	if err != nil {
		t.Fatalf("config --show-origin: %v", err)
	}
	originFile, _, ok := strings.Cut(originOut, "\t")
	if !ok {
		t.Fatalf("salida inesperada de --show-origin: %q", originOut)
	}
	cfgPath := strings.TrimPrefix(originFile, "file:")
	relayHome := filepath.Dir(cfgPath)
	wantPrefix := filepath.Join(os.TempDir(), ".yoby-relay-home-")
	if !strings.HasPrefix(relayHome, wantPrefix) {
		t.Fatalf("relay HOME inesperado: %q (esperaba prefijo %q)", relayHome, wantPrefix)
	}
	info, err := os.Stat(relayHome)
	if err != nil {
		t.Fatalf("os.Stat(relayHome): %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf("permisos de relay HOME = %#o, esperaba 0700", perm)
	}

	// La identidad local del repo tiene precedencia sobre la global del relevo.
	repo, _, _ := initTestRepo(t)
	if _, err := client.Run(ctx, git.RunOptions{Dir: repo, Args: []string{"config", "--local", "user.name", "Local User"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Run(ctx, git.RunOptions{Dir: repo, Args: []string{"config", "--local", "user.email", "local@example.test"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Run(ctx, git.RunOptions{Dir: repo, Args: []string{"config", "--local", "author.name", "Local Author"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Run(ctx, git.RunOptions{Dir: repo, Args: []string{"config", "--local", "author.email", "local-author@example.test"}}); err != nil {
		t.Fatal(err)
	}
	identOut, err := client.Run(ctx, git.RunOptions{Dir: repo, Args: []string{"var", "GIT_AUTHOR_IDENT"}})
	if err != nil {
		t.Fatalf("git var GIT_AUTHOR_IDENT: %v", err)
	}
	if !strings.HasPrefix(identOut, "Local Author <local-author@example.test>") {
		t.Fatalf("GIT_AUTHOR_IDENT = %q, esperaba precedencia local", identOut)
	}

	// Al cerrar la sesión (EOF), el HOME temporal se borra.
	_ = client.Close()
	select {
	case <-srvDone:
	case <-time.After(3 * time.Second):
		t.Fatal("Serve no terminó al cerrar sesión")
	}
	if _, err := os.Stat(relayHome); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("HOME temporal %s no fue borrado al salir (stat=%v)", relayHome, err)
	}
}

func TestHelloRejectsSymlinkedMountPath(t *testing.T) {
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(base, "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}

	// Ruta montada que pasa por un enlace: rechazada en el saludo con git.ErrRelay nombrando la ruta.
	srvInR, srvInW := io.Pipe()
	srvOutR, srvOutW := io.Pipe()
	srvDone := make(chan error, 1)
	go func() {
		err := Serve(context.Background(), srvInR, srvOutW, ServerConfig{})
		_ = srvOutW.Close()
		_ = srvInR.Close()
		srvDone <- err
	}()

	_, err := Dial(context.Background(), srvOutR, srvInW, HelloConfig{
		MountPaths: []string{linkDir},
	}, nil)
	if !errors.Is(err, git.ErrRelay) {
		t.Fatalf("Dial con ruta montada enlazada = %v, esperaba git.ErrRelay", err)
	}
	if !strings.Contains(err.Error(), linkDir) {
		t.Errorf("el error debía nombrar la ruta %q: %v", linkDir, err)
	}
	_ = srvOutR.Close()
	<-srvDone

	// Ruta resuelta sin enlaces: aceptada.
	resolvedReal, err := filepath.EvalSymlinks(realDir)
	if err != nil {
		t.Fatal(err)
	}
	client, _ := startInProcessRelay(t, HelloConfig{MountPaths: []string{resolvedReal}}, ServerConfig{})
	if _, err := client.Run(context.Background(), git.RunOptions{Dir: resolvedReal, Args: []string{"--version"}}); err != nil {
		t.Fatalf("Run tras saludo válido falló: %v", err)
	}
}

func TestErrRelayWhenServerDiesMidSession(t *testing.T) {
	repo, _, _ := initTestRepo(t)
	srvInR, srvInW := io.Pipe()
	srvOutR, srvOutW := io.Pipe()

	srvCtx, cancelSrv := context.WithCancel(context.Background())
	srvDone := make(chan error, 1)
	go func() {
		err := Serve(srvCtx, srvInR, srvOutW, ServerConfig{})
		_ = srvOutW.Close()
		_ = srvInR.Close()
		srvDone <- err
	}()

	client, err := Dial(context.Background(), srvOutR, srvInW, HelloConfig{}, func() error {
		_ = srvOutR.Close()
		return nil
	})
	if err != nil {
		t.Fatalf("Dial falló: %v", err)
	}
	defer func() { _ = client.Close() }()

	// Confirmar que funciona antes de matar el servidor.
	ctx := git.WithRunner(context.Background(), client)
	if _, err := git.ResolveCommit(ctx, repo, "HEAD"); err != nil {
		t.Fatalf("ResolveCommit inicial falló: %v", err)
	}

	// Simular la muerte súbita del contenedor cerrando los extremos del servidor.
	cancelSrv()
	_ = srvOutW.Close()
	_ = srvInR.Close()
	<-srvDone

	if _, err := git.ResolveCommit(ctx, repo, "HEAD"); !errors.Is(err, git.ErrRelay) {
		t.Fatalf("ResolveCommit tras muerte del servidor = %v, esperaba git.ErrRelay", err)
	}
	if _, err := client.StartProc(context.Background(), git.ProcOptions{Dir: repo, Args: []string{"update-ref", "--stdin"}}); !errors.Is(err, git.ErrRelay) {
		t.Fatalf("StartProc tras muerte del servidor = %v, esperaba git.ErrRelay", err)
	}
	if _, err := client.CallFileOp(context.Background(), "test.op", 0, nil, nil); !errors.Is(err, git.ErrRelay) {
		t.Fatalf("CallFileOp tras muerte del servidor = %v, esperaba git.ErrRelay", err)
	}
}

func TestRelayRepoFileOpsRoundTrip(t *testing.T) {
	repo, headOID, _ := initTestRepo(t)
	if resolved, err := filepath.EvalSymlinks(repo); err == nil {
		repo = filepath.Clean(resolved)
	}
	client, _ := startInProcessRelay(t, HelloConfig{
		Identity: Identity{
			UserName:  "Relay Test",
			UserEmail: "relay@example.test",
		},
	}, ServerConfig{})
	ctx := git.WithRunner(context.Background(), client)

	repoID, gitID, err := git.VerifyRepoCheckoutIdentity(ctx, repo, "", "")
	if err != nil {
		t.Fatalf("VerifyRepoCheckoutIdentity vía relevo: %v", err)
	}
	if _, _, err := git.StatCheckoutPair(ctx, repo, repoID, gitID); err != nil {
		t.Fatalf("StatCheckoutPair vía relevo: %v", err)
	}

	hash, exists, err := git.ReadIndexHash(ctx, repo)
	if err != nil || !exists || hash == "" {
		t.Fatalf("ReadIndexHash vía relevo = (%q, %v, %v)", hash, exists, err)
	}
	treeOID, err := git.WriteIndexTree(ctx, repo)
	if err != nil || treeOID == "" {
		t.Fatalf("WriteIndexTree vía relevo = (%q, %v)", treeOID, err)
	}
	allowed, err := git.AllowedGitDirs(ctx, repo)
	if err != nil || len(allowed) == 0 {
		t.Fatalf("AllowedGitDirs vía relevo = (%v, %v)", allowed, err)
	}
	st, err := git.InspectWorktreeStatus(ctx, repo)
	if err != nil || len(st.InProgressOps) != 0 {
		t.Fatalf("InspectWorktreeStatus vía relevo = (%+v, %v)", st, err)
	}

	wtBase := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(wtBase); err == nil {
		wtBase = filepath.Clean(resolved)
	}
	wtDir := filepath.Join(wtBase, "wt-relay")
	if err := git.WorktreeAdd(ctx, git.WorktreeAddOptions{
		RepoDir:      repo,
		WorktreeDir:  wtDir,
		Branch:       "lane/relay",
		CreateBranch: true,
		StartCommit:  headOID,
	}); err != nil {
		t.Fatalf("WorktreeAdd vía relevo: %v", err)
	}
	existsPath, err := git.PathExistsLstat(ctx, wtDir)
	if err != nil || !existsPath {
		t.Fatalf("PathExistsLstat vía relevo = (%v, %v)", existsPath, err)
	}
	missing, err := git.WorktreeCheckoutMissing(ctx, repo, wtDir)
	if err != nil || missing {
		t.Fatalf("WorktreeCheckoutMissing vía relevo = (%v, %v)", missing, err)
	}
	handle, err := git.PinWorktreeIdentity(ctx, repo, wtDir)
	if err != nil || handle == 0 {
		t.Fatalf("PinWorktreeIdentity vía relevo = (%d, %v)", handle, err)
	}
	if err := git.UndoWorktreeAdd(ctx, git.UndoWorktreeAddOptions{
		RepoDir:      repo,
		WorktreeDir:  wtDir,
		Branch:       "lane/relay",
		DeleteBranch: true,
		ExpectedOID:  headOID,
		PinHandle:    handle,
	}); err != nil {
		t.Fatalf("UndoWorktreeAdd vía relevo: %v", err)
	}
	if err := git.ReleaseWorktreePin(ctx, handle); err != nil {
		t.Fatalf("ReleaseWorktreePin vía relevo: %v", err)
	}
	existsAfter, err := git.PathExistsLstat(ctx, wtDir)
	if err != nil || existsAfter {
		t.Fatalf("wtDir debía haber sido retirado, PathExistsLstat = (%v, %v)", existsAfter, err)
	}
}

func TestNonUTF8BytesRoundTripThroughRelay(t *testing.T) {
	// B1-A1: nombres no UTF-8 (\xe9) sobreviven el ciclo ls-files -z ->
	// update-index --index-info, además de Dir, Args y Stderr.
	base := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(base); err == nil {
		base = filepath.Clean(resolved)
	}
	repoDir := filepath.Join(base, "repo-\xe9")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	client, _ := startInProcessRelay(t, HelloConfig{
		Identity: Identity{UserName: "Latin1 Test", UserEmail: "latin1@example.test"},
	}, ServerConfig{})
	ctx := context.Background()

	if _, err := client.Run(ctx, git.RunOptions{Dir: repoDir, Args: []string{"init", "-b", "main"}}); err != nil {
		t.Fatalf("git init en repoDir no UTF-8: %v", err)
	}
	fileName := "caf\xe9.txt"
	if err := os.WriteFile(filepath.Join(repoDir, fileName), []byte("contenido\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Run(ctx, git.RunOptions{Dir: repoDir, Args: []string{"add", "--", fileName}}); err != nil {
		t.Fatalf("git add %q: %v", fileName, err)
	}
	if _, err := client.Run(ctx, git.RunOptions{Dir: repoDir, Args: []string{"commit", "-m", "add latin1"}}); err != nil {
		t.Fatalf("git commit: %v", err)
	}

	// Ciclo ls-files -s -z -> rm --cached -> update-index -z --index-info por el relevo.
	prevIndex, err := client.Run(ctx, git.RunOptions{
		Dir:  repoDir,
		Args: []string{"ls-files", "-s", "-z", "--full-name", "--", fileName},
	})
	if err != nil {
		t.Fatalf("git ls-files -z: %v", err)
	}
	if !strings.Contains(prevIndex, "\t"+fileName+"\x00") {
		t.Fatalf("ls-files corrompió el nombre no UTF-8: %x", []byte(prevIndex))
	}
	if strings.Contains(prevIndex, "\ufffd") {
		t.Fatalf("ls-files devolvió U+FFFD: %q", prevIndex)
	}

	if _, err := client.Run(ctx, git.RunOptions{
		Dir:  repoDir,
		Args: []string{"rm", "--cached", "--quiet", "--", fileName},
	}); err != nil {
		t.Fatalf("git rm --cached: %v", err)
	}
	if _, err := client.Run(ctx, git.RunOptions{
		Dir:   repoDir,
		Args:  []string{"update-index", "-z", "--index-info"},
		Stdin: []byte(prevIndex),
	}); err != nil {
		t.Fatalf("git update-index --index-info: %v", err)
	}

	afterIndex, err := client.Run(ctx, git.RunOptions{
		Dir:  repoDir,
		Args: []string{"ls-files", "-s", "-z", "--full-name"},
	})
	if err != nil {
		t.Fatalf("git ls-files tras restaurar: %v", err)
	}
	if afterIndex != prevIndex {
		t.Fatalf("el índice restaurado difiere:\nobtuvo: %x\nquería: %x", []byte(afterIndex), []byte(prevIndex))
	}

	// También Stderr preserva bytes no UTF-8 (sin sustituirlos por U+FFFD).
	_, err = client.Run(ctx, git.RunOptions{
		Dir:  repoDir,
		Args: []string{"show", "no-existe-\xe9"},
	})
	var exitErr *git.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("esperaba *git.ExitError, obtuvo: %v", err)
	}
	if !strings.Contains(exitErr.Detail, "no-existe-\xe9") {
		t.Fatalf("stderr no preservó el byte \\xe9: %x", []byte(exitErr.Detail))
	}
}

func TestFileOpErrorPreservesRelayAndExitError(t *testing.T) {
	// B1-M1: ErrRelay y *git.ExitError devueltos por FileOpHandler sobreviven al viaje.
	client, _ := startInProcessRelay(t, HelloConfig{}, ServerConfig{
		FileOps: map[string]FileOpHandler{
			"test.relay_err": func(_ context.Context, _ *HandleRegistry, _ uint64, _ json.RawMessage) (any, uint64, error) {
				return nil, 0, fmt.Errorf("fallo interno: %w", git.ErrRelay)
			},
			"test.exit_err": func(_ context.Context, _ *HandleRegistry, _ uint64, _ json.RawMessage) (any, uint64, error) {
				return nil, 0, fmt.Errorf("git interno: %w", &git.ExitError{Code: 128, Detail: "bad object"})
			},
		},
	})
	ctx := context.Background()

	_, err := client.CallFileOp(ctx, "test.relay_err", 0, nil, nil)
	if !errors.Is(err, git.ErrRelay) {
		t.Fatalf("test.relay_err = %v, esperaba errors.Is(err, git.ErrRelay)", err)
	}

	_, err = client.CallFileOp(ctx, "test.exit_err", 0, nil, nil)
	var exitErr *git.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("test.exit_err = %v, esperaba *git.ExitError", err)
	}
	if exitErr.Code != 128 || exitErr.Detail != "bad object" {
		t.Fatalf("ExitError = %+v, quería Code=128 Detail=%q", exitErr, "bad object")
	}
	if !strings.Contains(err.Error(), "git interno") {
		t.Errorf("debía preservar contexto del error: %q", err.Error())
	}
}

func TestOversizedResponseReturnsOpErrorAndKeepsSessionAlive(t *testing.T) {
	// B1-M2: una respuesta > 64 MiB responde un error de operación sin cerrar
	// la sesión ni matar un `update-ref --stdin` abierto.
	repo, firstOID, secondOID := initTestRepo(t)
	client, _ := startInProcessRelay(t, HelloConfig{}, ServerConfig{
		FileOps: map[string]FileOpHandler{
			"test.huge_resp": func(_ context.Context, _ *HandleRegistry, _ uint64, _ json.RawMessage) (any, uint64, error) {
				// 49 MiB crudos en JSON base64 superan 64 MiB.
				return map[string][]byte{"blob": make([]byte, 49*1024*1024)}, 0, nil
			},
		},
	})
	ctx := context.Background()

	// Abrir update-ref --stdin y dejar la transacción iniciada antes del fallo por tamaño.
	proc, err := client.StartProc(ctx, git.ProcOptions{
		Dir:  repo,
		Args: []string{"update-ref", "--stdin"},
	})
	if err != nil {
		t.Fatalf("StartProc(update-ref): %v", err)
	}
	if err := proc.Write(ctx, []byte(fmt.Sprintf("start\nupdate refs/heads/main %s %s\n", firstOID, secondOID))); err != nil {
		t.Fatalf("proc.Write(start): %v", err)
	}
	var started bytes.Buffer
	for !bytes.Contains(started.Bytes(), []byte("start: ok\n")) {
		chunk, rErr := proc.Read(ctx)
		started.Write(chunk)
		if rErr != nil {
			t.Fatalf("leyendo start: ok: %v", rErr)
		}
	}

	// Disparar la respuesta gigante: debe devolver ErrRelay (ErrorKindProtocol) sin cerrar la sesión (B1-M2 + B1-B9).
	_, hugeErr := client.CallFileOp(ctx, "test.huge_resp", 0, nil, nil)
	if hugeErr == nil {
		t.Fatal("esperaba error por respuesta superior a 64 MiB")
	}
	if !errors.Is(hugeErr, git.ErrRelay) {
		t.Fatalf("una respuesta gigante debe devolver git.ErrRelay sin cerrar la sesión: %v", hugeErr)
	}

	// La sesión y la transacción `update-ref --stdin` siguen vivas y completan bien.
	if err := proc.Write(ctx, []byte("prepare\n")); err != nil {
		t.Fatalf("proc.Write(prepare) tras respuesta gigante: %v", err)
	}
	var prep bytes.Buffer
	for !bytes.Contains(prep.Bytes(), []byte("prepare: ok\n")) {
		chunk, rErr := proc.Read(ctx)
		prep.Write(chunk)
		if rErr != nil {
			t.Fatalf("leyendo prepare: ok tras respuesta gigante: %v", rErr)
		}
	}
	if err := proc.Write(ctx, []byte("commit\n")); err != nil {
		t.Fatalf("proc.Write(commit): %v", err)
	}
	if err := proc.CloseStdin(ctx); err != nil {
		t.Fatalf("proc.CloseStdin: %v", err)
	}
	if _, err := proc.Wait(ctx); err != nil {
		t.Fatalf("proc.Wait tras respuesta gigante: %v", err)
	}
	gotHead, err := git.ResolveCommit(git.WithRunner(ctx, client), repo, "refs/heads/main")
	if err != nil || gotHead != firstOID {
		t.Fatalf("refs/heads/main = (%q, %v), quería %q", gotHead, err, firstOID)
	}
}

func TestHelloRejectsRelativeMountPathAndProtectsChildEnv(t *testing.T) {
	// B1-B8 (1): rutas relativas en MountPaths del saludo se rechazan.
	srvInR, srvInW := io.Pipe()
	srvOutR, srvOutW := io.Pipe()
	srvDone := make(chan error, 1)
	go func() {
		err := Serve(context.Background(), srvInR, srvOutW, ServerConfig{})
		_ = srvOutW.Close()
		_ = srvInR.Close()
		srvDone <- err
	}()
	_, err := Dial(context.Background(), srvOutR, srvInW, HelloConfig{
		MountPaths: []string{"relative/repos"},
	}, nil)
	if !errors.Is(err, git.ErrRelay) {
		t.Fatalf("Dial con ruta relativa = %v, esperaba git.ErrRelay", err)
	}
	_ = srvOutR.Close()
	<-srvDone

	// B1-B8 (2): ExtraEnv no puede sobrescribir HOME, XDG_CONFIG_HOME, PATH ni GIT_CONFIG_NOSYSTEM.
	client, _ := startInProcessRelay(t, HelloConfig{
		Identity: Identity{UserName: "Safe", UserEmail: "safe@example.test"},
	}, ServerConfig{})
	ctx := context.Background()

	out, err := client.Run(ctx, git.RunOptions{
		Dir:  "/",
		Args: []string{"-c", "alias.env=!sh -c 'printf \"%s\\n%s\\n%s\\n%s\\n\" \"$HOME\" \"$XDG_CONFIG_HOME\" \"$GIT_CONFIG_NOSYSTEM\" \"$PATH\"'", "env"},
		ExtraEnv: map[string]string{
			"HOME":                "/evil-home",
			"XDG_CONFIG_HOME":     "/evil-xdg",
			"PATH":                "/evil-path",
			"GIT_CONFIG_NOSYSTEM": "0",
			"GIT_INDEX_FILE":      "/tmp/custom-index",
		},
	})
	if err != nil {
		t.Fatalf("Run env check: %v", err)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("esperaba 4 líneas de entorno, obtuvo %q", out)
	}
	if lines[0] == "/evil-home" || !strings.Contains(lines[0], ".yoby-relay-home-") {
		t.Errorf("HOME fue pisado por ExtraEnv: %q", lines[0])
	}
	if lines[1] == "/evil-xdg" || !strings.HasPrefix(lines[1], lines[0]) {
		t.Errorf("XDG_CONFIG_HOME fue pisado por ExtraEnv: %q", lines[1])
	}
	if lines[2] != "1" {
		t.Errorf("GIT_CONFIG_NOSYSTEM fue pisado por ExtraEnv: %q", lines[2])
	}
	if lines[3] == "/evil-path" || lines[3] == "" {
		t.Errorf("PATH fue pisado por ExtraEnv: %q", lines[3])
	}
}

// Los pasos de los worktrees de yoby (ADR-0046) por el relevo: la marca de
// la rama, el recuento de lo que solo está en ella, el borrado de la rama en
// su commit esperado y el retiro de la marca.
func TestRelayWorktreeMarksAndBranch(t *testing.T) {
	repo, headOID, _ := initTestRepo(t)
	if resolved, err := filepath.EvalSymlinks(repo); err == nil {
		repo = filepath.Clean(resolved)
	}
	client, _ := startInProcessRelay(t, HelloConfig{
		Identity: Identity{UserName: "Relay Test", UserEmail: "relay@example.test"},
	}, ServerConfig{})
	ctx := git.WithRunner(context.Background(), client)

	if _, err := client.Run(ctx, git.RunOptions{Dir: repo, Args: []string{"branch", "fix-login", headOID}}); err != nil {
		t.Fatal(err)
	}
	if err := git.WriteWorktreeMark(ctx, repo, "fix-login", "fix-login"); err != nil {
		t.Fatalf("WriteWorktreeMark vía relevo: %v", err)
	}
	marks, err := git.ListAllWorktreeMarks(ctx, repo)
	if err != nil || len(marks) != 1 || marks["fix-login"] != "fix-login" {
		t.Fatalf("ListAllWorktreeMarks vía relevo = %v, %v", marks, err)
	}
	if n, err := git.CountOnlyOnBranch(ctx, repo, "fix-login"); err != nil || n != 0 {
		t.Fatalf("CountOnlyOnBranch sin commits propios = %d, %v", n, err)
	}
	ops, err := git.InProgressOps(ctx, repo)
	if err != nil || len(ops) != 0 {
		t.Fatalf("InProgressOps vía relevo = %v, %v", ops, err)
	}
	// Otro commit esperado: la rama no se borra.
	if err := git.DeleteBranchAt(ctx, repo, "fix-login", strings.Repeat("0", len(headOID))); err == nil {
		t.Fatal("DeleteBranchAt con otro commit esperado no falló")
	}
	if err := git.DeleteBranchAt(ctx, repo, "fix-login", headOID); err != nil {
		t.Fatalf("DeleteBranchAt vía relevo: %v", err)
	}
	if err := git.UnsetWorktreeMark(ctx, repo, "fix-login"); err != nil {
		t.Fatalf("UnsetWorktreeMark vía relevo: %v", err)
	}
	if marks, err := git.ListAllWorktreeMarks(ctx, repo); err != nil || len(marks) != 0 {
		t.Fatalf("quedaron marcas: %v, %v", marks, err)
	}
}
