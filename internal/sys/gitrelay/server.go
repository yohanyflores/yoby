package gitrelay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/yohanyflores/yoby/internal/sys/git"
)

// ServerConfig permite configurar operaciones sobre archivos adicionales (por
// ejemplo en pruebas) y opciones del servidor del relevo.
type ServerConfig struct {
	// FileOps registra manejadores adicionales de operaciones sobre archivos por nombre.
	FileOps map[string]FileOpHandler
}

type relayServer struct {
	homeDir string
	handles *HandleRegistry
	fileOps map[string]FileOpHandler

	childMu    sync.Mutex
	closing    bool
	childPGIDs map[int]struct{}

	procMu   sync.Mutex
	nextProc uint64
	procs    map[uint64]*serverProc
}

type serverProc struct {
	cmd    *exec.Cmd
	pgid   int
	stdin  io.WriteCloser
	stdout io.ReadCloser
	stderr *bytes.Buffer

	closeMu     sync.Mutex
	stdinClosed bool

	waitOnce sync.Once
	waitRes  git.ProcWaitResult
	exitCode int
	hasExit  bool
	waitErr  error
}

// Serve atiende una sesión completa del relevo leyendo mensajes con marco desde
// in y escribiendo respuestas en out.
//
// Una gorutina dedicada lee continuamente in: al recibir EOF o un error de
// lectura/marco, mata los grupos de procesos de todos los hijos activos con
// SIGKILL, libera todos los handles abiertos, borra el HOME temporal en /tmp y
// termina.
func Serve(ctx context.Context, in io.Reader, out io.Writer, cfg ServerConfig) error {
	serverCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	s := &relayServer{
		handles:    newHandleRegistry(),
		fileOps:    make(map[string]FileOpHandler, len(cfg.FileOps)+12),
		childPGIDs: make(map[int]struct{}),
		procs:      make(map[uint64]*serverProc),
	}
	s.registerBuiltinFileOps()
	for name, fn := range cfg.FileOps {
		s.fileOps[name] = fn
	}

	defer func() {
		s.killAllChildren()
		s.reapRemainingProcs()
		s.handles.ReleaseAll()
		if s.homeDir != "" {
			_ = os.RemoveAll(s.homeDir)
		}
	}()

	type incomingFrame struct {
		payload []byte
		err     error
	}
	framesCh := make(chan incomingFrame, 1)

	// Gorutina dedicada a stdin: detecta EOF o marcos inválidos de inmediato y
	// mata todos los grupos de hijos activos aunque haya una operación en curso.
	go func() {
		defer close(framesCh)
		for {
			payload, err := readFrame(in)
			if err != nil {
				if !errors.Is(err, io.EOF) {
					select {
					case framesCh <- incomingFrame{err: err}:
					case <-serverCtx.Done():
					}
				}
				s.killAllChildren()
				cancel()
				return
			}
			select {
			case framesCh <- incomingFrame{payload: payload}:
			case <-serverCtx.Done():
				return
			}
		}
	}()

	// Si el contexto padre se cancela, matar también todos los hijos.
	go func() {
		<-serverCtx.Done()
		s.killAllChildren()
	}()

	// 1. Primer mensaje obligatorio: saludo ("hello").
	first, ok := <-framesCh
	if !ok {
		return nil
	}
	if first.err != nil {
		_ = writeFrame(out, Response{
			OK:        false,
			ErrorKind: ErrorKindProtocol,
			Error:     first.err.Error(),
		})
		return first.err
	}
	var helloReq Request
	if err := json.Unmarshal(first.payload, &helloReq); err != nil {
		_ = writeFrame(out, Response{
			OK:        false,
			ErrorKind: ErrorKindProtocol,
			Error:     fmt.Sprintf("JSON inválido en saludo: %v", err),
		})
		return fmt.Errorf("%w: JSON inválido en saludo: %v", git.ErrRelay, err)
	}
	if helloReq.Op != OpHello {
		msg := fmt.Sprintf("se esperaba operación %q, recibido %q", OpHello, helloReq.Op)
		_ = writeFrame(out, Response{OK: false, ErrorKind: ErrorKindProtocol, Error: msg})
		return fmt.Errorf("%w: %s", git.ErrRelay, msg)
	}

	helloResp, helloErr := s.handleHello(serverCtx, helloReq)
	if wErr := writeFrame(out, helloResp); wErr != nil {
		return wErr
	}
	if helloErr != nil {
		return helloErr
	}

	// 2. Bucle principal de atención de solicitudes.
	for frame := range framesCh {
		if frame.err != nil {
			_ = writeFrame(out, Response{
				OK:        false,
				ErrorKind: ErrorKindProtocol,
				Error:     frame.err.Error(),
			})
			return frame.err
		}
		var req Request
		if err := json.Unmarshal(frame.payload, &req); err != nil {
			_ = writeFrame(out, Response{
				OK:        false,
				ErrorKind: ErrorKindProtocol,
				Error:     fmt.Sprintf("JSON inválido: %v", err),
			})
			return fmt.Errorf("%w: JSON inválido: %v", git.ErrRelay, err)
		}

		resp := s.dispatch(serverCtx, req)
		if serverCtx.Err() != nil {
			return nil
		}
		if err := writeResponseFrame(out, req.Op, resp); err != nil {
			return err
		}
	}
	return nil
}

func writeResponseFrame(w io.Writer, op string, resp Response) error {
	payload, err := json.Marshal(resp)
	if err != nil {
		return writeFrame(w, Response{
			OK:        false,
			ErrorKind: ErrorKindOpError,
			Error:     fmt.Sprintf("serializar respuesta de %s: %v", op, err),
		})
	}
	if len(payload) > MaxFrameSize {
		return writeFrame(w, Response{
			OK:        false,
			ErrorKind: ErrorKindProtocol,
			Error:     fmt.Sprintf("la respuesta de %s (%d bytes) supera el límite de %d bytes", op, len(payload), MaxFrameSize),
		})
	}
	return writeRawFrame(w, payload)
}

func (s *relayServer) handleHello(ctx context.Context, req Request) (Response, error) {
	if req.Version != ProtocolVersion {
		msg := fmt.Sprintf("versión de protocolo incompatible: cliente=%d, servidor=%d", req.Version, ProtocolVersion)
		return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: msg}, fmt.Errorf("%w: %s", git.ErrRelay, msg)
	}

	// Comprobar que dentro del contenedor cada ruta montada es absoluta y coincide con su EvalSymlinks.
	for _, raw := range req.MountPaths {
		if strings.TrimSpace(raw) == "" || !filepath.IsAbs(raw) {
			msg := fmt.Sprintf("ruta montada %q en el saludo debe ser absoluta", raw)
			return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: msg}, fmt.Errorf("%w: %s", git.ErrRelay, msg)
		}
		cleanP := filepath.Clean(raw)
		resolved, err := filepath.EvalSymlinks(cleanP)
		if err != nil {
			msg := fmt.Sprintf("ruta montada %s inaccesible en el relevo: %v", cleanP, err)
			return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: msg}, fmt.Errorf("%w: %s", git.ErrRelay, msg)
		}
		resolved = filepath.Clean(resolved)
		if resolved != cleanP {
			msg := fmt.Sprintf("la ruta montada %s pasa por un enlace en el relevo (%s)", cleanP, resolved)
			return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: msg}, fmt.Errorf("%w: %s", git.ErrRelay, msg)
		}
	}

	homeDir, err := os.MkdirTemp("", ".yoby-relay-home-*")
	if err != nil {
		msg := fmt.Sprintf("crear HOME temporal del relevo: %v", err)
		return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: msg}, fmt.Errorf("%w: %s", git.ErrRelay, msg)
	}
	if err := os.Chmod(homeDir, 0o700); err != nil {
		_ = os.RemoveAll(homeDir)
		msg := fmt.Sprintf("fijar permisos de HOME temporal: %v", err)
		return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: msg}, fmt.Errorf("%w: %s", git.ErrRelay, msg)
	}
	s.homeDir = homeDir

	if err := s.writeGlobalGitConfig(ctx, req.Identity); err != nil {
		msg := fmt.Sprintf("escribir configuración global del relevo: %v", err)
		return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: msg}, fmt.Errorf("%w: %s", git.ErrRelay, msg)
	}

	return Response{OK: true, Version: ProtocolVersion}, nil
}

func (s *relayServer) writeGlobalGitConfig(ctx context.Context, id Identity) error {
	cfgPath := filepath.Join(s.homeDir, ".gitconfig")
	entries := [][2]string{
		{"user.useConfigOnly", "true"},
	}
	add := func(key, val string) {
		if val != "" {
			entries = append(entries, [2]string{key, val})
		}
	}
	add("user.name", id.UserName)
	add("user.email", id.UserEmail)
	add("author.name", id.AuthorName)
	add("author.email", id.AuthorEmail)
	add("committer.name", id.CommitterName)
	add("committer.email", id.CommitterEmail)

	for _, kv := range entries {
		if strings.ContainsRune(kv[1], 0) {
			return fmt.Errorf("valor de %s contiene byte NUL", kv[0])
		}
		resp := s.execGit(ctx, Request{
			Dir:  []byte("/"),
			Args: stringsToBytesSlice([]string{"config", "--file", cfgPath, "--", kv[0], kv[1]}),
		})
		if !resp.OK || (resp.HasExit && resp.ExitCode != 0) {
			return fmt.Errorf("git config %s falló (exit=%d): %s %s", kv[0], resp.ExitCode, strings.TrimSpace(string(resp.Stderr)), resp.Error)
		}
	}
	return nil
}

func (s *relayServer) dispatch(ctx context.Context, req Request) Response {
	switch req.Op {
	case OpGit:
		return s.execGit(ctx, req)
	case OpProcStart:
		return s.handleProcStart(ctx, req)
	case OpProcWrite:
		return s.handleProcWrite(req)
	case OpProcRead:
		return s.handleProcRead(req)
	case OpProcCloseStdin:
		return s.handleProcCloseStdin(req)
	case OpProcWait:
		return s.handleProcWait(req)
	case OpProcKill:
		return s.handleProcKill(req)
	case OpWorktreeRelease:
		return s.handleWorktreeRelease(req)
	default:
		if handler, ok := s.fileOps[req.Op]; ok {
			return s.handleFileOp(ctx, handler, req)
		}
		return Response{
			OK:        false,
			ErrorKind: ErrorKindProtocol,
			Error:     fmt.Sprintf("operación desconocida: %q", req.Op),
		}
	}
}

func hasNULArg(args [][]byte) bool {
	for _, a := range args {
		if bytes.IndexByte(a, 0) >= 0 {
			return true
		}
	}
	return false
}

func isDirMissingErr(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

var protectedChildEnvKeys = map[string]bool{
	"HOME":                true,
	"XDG_CONFIG_HOME":     true,
	"PATH":                true,
	"GIT_CONFIG_NOSYSTEM": true,
}

func (s *relayServer) childEnv(extra map[string]string) []string {
	overrides := map[string]string{
		"HOME":                s.homeDir,
		"XDG_CONFIG_HOME":     filepath.Join(s.homeDir, ".config"),
		"GIT_CONFIG_NOSYSTEM": "1",
		"LC_ALL":              "C",
		"GIT_TERMINAL_PROMPT": "0",
		"SSH_ASKPASS_REQUIRE": "never",
	}
	for k, v := range extra {
		if protectedChildEnvKeys[k] {
			continue
		}
		overrides[k] = v
	}
	base := os.Environ()
	out := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		// En pruebas en proceso (o testscripts) el entorno padre puede traer
		// variables GIT_* o EMAIL del host que nunca existen dentro del contenedor.
		if strings.HasPrefix(key, "GIT_") || key == "EMAIL" {
			continue
		}
		if _, skip := overrides[key]; skip {
			continue
		}
		out = append(out, entry)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

func (s *relayServer) startTracked(cmd *exec.Cmd) (int, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	s.childMu.Lock()
	if s.closing {
		s.childMu.Unlock()
		return 0, context.Canceled
	}
	if err := cmd.Start(); err != nil {
		s.childMu.Unlock()
		return 0, err
	}
	pgid := cmd.Process.Pid
	s.childPGIDs[pgid] = struct{}{}
	s.childMu.Unlock()
	return pgid, nil
}

func (s *relayServer) untrackChild(pgid int) {
	s.childMu.Lock()
	delete(s.childPGIDs, pgid)
	s.childMu.Unlock()
}

func (s *relayServer) killAllChildren() {
	s.childMu.Lock()
	s.closing = true
	pgids := make([]int, 0, len(s.childPGIDs))
	for pgid := range s.childPGIDs {
		pgids = append(pgids, pgid)
	}
	s.childMu.Unlock()

	for _, pgid := range pgids {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
	}
}

func (s *relayServer) execGit(ctx context.Context, req Request) Response {
	if hasNULArg(req.Args) || bytes.IndexByte(req.Dir, 0) >= 0 {
		return Response{
			OK:        false,
			ErrorKind: ErrorKindOpError,
			Error:     "argumento o directorio inválido: contiene byte NUL",
		}
	}
	dir := string(req.Dir)
	if dir != "" {
		info, err := os.Stat(dir)
		if err != nil {
			if isDirMissingErr(err) {
				return Response{
					OK:        false,
					ErrorKind: ErrorKindDirMissing,
					Error:     fmt.Sprintf("directorio ausente: %s", dir),
				}
			}
			return Response{
				OK:        false,
				ErrorKind: ErrorKindOpError,
				Error:     fmt.Sprintf("comprobar directorio %s: %v", dir, err),
			}
		}
		if !info.IsDir() {
			return Response{
				OK:        false,
				ErrorKind: ErrorKindDirMissing,
				Error:     fmt.Sprintf("no es un directorio: %s", dir),
			}
		}
	} else {
		dir = "/"
	}

	cmd := exec.Command("git", bytesSliceToStrings(req.Args)...)
	cmd.Dir = dir
	cmd.Env = s.childEnv(req.ExtraEnv)
	if len(req.Stdin) > 0 {
		cmd.Stdin = bytes.NewReader(req.Stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	pgid, err := s.startTracked(cmd)
	if err != nil {
		if isDirMissingErr(err) {
			return Response{
				OK:        false,
				ErrorKind: ErrorKindDirMissing,
				Error:     fmt.Sprintf("directorio ausente: %s", dir),
			}
		}
		return Response{
			OK:        false,
			ErrorKind: ErrorKindProtocol,
			Error:     fmt.Sprintf("iniciar git: %v", err),
		}
	}

	waitErr := cmd.Wait()
	s.untrackChild(pgid)

	if ctx.Err() != nil {
		return Response{
			OK:        false,
			ErrorKind: ErrorKindProtocol,
			Error:     ctx.Err().Error(),
		}
	}
	if waitErr != nil {
		var execErr *exec.ExitError
		if errors.As(waitErr, &execErr) {
			return Response{
				OK:       true,
				Stdout:   stdout.Bytes(),
				Stderr:   stderr.Bytes(),
				ExitCode: execErr.ExitCode(),
				HasExit:  true,
			}
		}
		return Response{
			OK:        false,
			ErrorKind: ErrorKindProtocol,
			Error:     fmt.Sprintf("esperar git: %v", waitErr),
		}
	}

	return Response{
		OK:       true,
		Stdout:   stdout.Bytes(),
		Stderr:   stderr.Bytes(),
		ExitCode: 0,
	}
}

func (s *relayServer) handleProcStart(_ context.Context, req Request) Response {
	if hasNULArg(req.Args) || bytes.IndexByte(req.Dir, 0) >= 0 {
		return Response{
			OK:        false,
			ErrorKind: ErrorKindOpError,
			Error:     "argumento o directorio inválido: contiene byte NUL",
		}
	}
	dir := string(req.Dir)
	if dir != "" {
		info, err := os.Stat(dir)
		if err != nil {
			if isDirMissingErr(err) {
				return Response{
					OK:        false,
					ErrorKind: ErrorKindDirMissing,
					Error:     fmt.Sprintf("directorio ausente: %s", dir),
				}
			}
			return Response{
				OK:        false,
				ErrorKind: ErrorKindOpError,
				Error:     fmt.Sprintf("comprobar directorio %s: %v", dir, err),
			}
		}
		if !info.IsDir() {
			return Response{
				OK:        false,
				ErrorKind: ErrorKindDirMissing,
				Error:     fmt.Sprintf("no es un directorio: %s", dir),
			}
		}
	} else {
		dir = "/"
	}

	cmd := exec.Command("git", bytesSliceToStrings(req.Args)...)
	cmd.Dir = dir
	cmd.Env = s.childEnv(req.ExtraEnv)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: fmt.Sprintf("abrir stdin: %v", err)}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: fmt.Sprintf("abrir stdout: %v", err)}
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	pgid, err := s.startTracked(cmd)
	if err != nil {
		_ = stdin.Close()
		if isDirMissingErr(err) {
			return Response{OK: false, ErrorKind: ErrorKindDirMissing, Error: fmt.Sprintf("directorio ausente: %s", dir)}
		}
		return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: fmt.Sprintf("iniciar proceso git: %v", err)}
	}

	s.procMu.Lock()
	s.nextProc++
	id := s.nextProc
	s.procs[id] = &serverProc{
		cmd:    cmd,
		pgid:   pgid,
		stdin:  stdin,
		stdout: stdout,
		stderr: &stderr,
	}
	s.procMu.Unlock()

	return Response{OK: true, ProcID: id}
}

func (s *relayServer) lookupProc(id uint64) (*serverProc, bool) {
	s.procMu.Lock()
	p, ok := s.procs[id]
	s.procMu.Unlock()
	return p, ok
}

func (s *relayServer) handleProcWrite(req Request) Response {
	p, ok := s.lookupProc(req.ProcID)
	if !ok {
		return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: fmt.Sprintf("proceso desconocido %d", req.ProcID)}
	}
	if _, err := p.stdin.Write(req.Data); err != nil {
		return Response{OK: false, ErrorKind: ErrorKindOpError, Error: err.Error()}
	}
	return Response{OK: true}
}

func (s *relayServer) handleProcRead(req Request) Response {
	p, ok := s.lookupProc(req.ProcID)
	if !ok {
		return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: fmt.Sprintf("proceso desconocido %d", req.ProcID)}
	}
	buf := make([]byte, 4096)
	n, err := p.stdout.Read(buf)
	if errors.Is(err, io.EOF) {
		return Response{OK: true, Data: buf[:n], EOF: true}
	}
	if err != nil {
		return Response{OK: false, ErrorKind: ErrorKindOpError, Error: err.Error()}
	}
	return Response{OK: true, Data: buf[:n]}
}

func (s *relayServer) handleProcCloseStdin(req Request) Response {
	p, ok := s.lookupProc(req.ProcID)
	if !ok {
		return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: fmt.Sprintf("proceso desconocido %d", req.ProcID)}
	}
	p.closeMu.Lock()
	already := p.stdinClosed
	p.stdinClosed = true
	p.closeMu.Unlock()
	if !already {
		if err := p.stdin.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			return Response{OK: false, ErrorKind: ErrorKindOpError, Error: err.Error()}
		}
	}
	return Response{OK: true}
}

func (s *relayServer) waitServerProc(p *serverProc) {
	p.waitOnce.Do(func() {
		rem, _ := io.ReadAll(p.stdout)
		err := p.cmd.Wait()
		s.untrackChild(p.pgid)
		p.waitRes = git.ProcWaitResult{
			Stdout: string(rem),
			Stderr: p.stderr.String(),
		}
		if err != nil {
			var execErr *exec.ExitError
			if errors.As(err, &execErr) {
				p.exitCode = execErr.ExitCode()
				p.hasExit = true
				return
			}
			p.waitErr = err
		}
	})
}

func (s *relayServer) handleProcWait(req Request) Response {
	s.procMu.Lock()
	p, ok := s.procs[req.ProcID]
	if ok {
		delete(s.procs, req.ProcID)
	}
	s.procMu.Unlock()
	if !ok {
		return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: fmt.Sprintf("proceso desconocido %d", req.ProcID)}
	}
	s.waitServerProc(p)
	if p.waitErr != nil {
		return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: p.waitErr.Error()}
	}
	return Response{
		OK:       true,
		Stdout:   []byte(p.waitRes.Stdout),
		Stderr:   []byte(p.waitRes.Stderr),
		ExitCode: p.exitCode,
		HasExit:  p.hasExit,
	}
}

func (s *relayServer) handleProcKill(req Request) Response {
	p, ok := s.lookupProc(req.ProcID)
	if !ok {
		return Response{OK: true}
	}
	_ = syscall.Kill(-p.pgid, syscall.SIGKILL)
	return Response{OK: true}
}

func (s *relayServer) reapRemainingProcs() {
	s.procMu.Lock()
	remaining := make([]*serverProc, 0, len(s.procs))
	for id, p := range s.procs {
		remaining = append(remaining, p)
		delete(s.procs, id)
	}
	s.procMu.Unlock()

	for _, p := range remaining {
		_ = syscall.Kill(-p.pgid, syscall.SIGKILL)
		p.closeMu.Lock()
		if !p.stdinClosed {
			p.stdinClosed = true
			_ = p.stdin.Close()
		}
		p.closeMu.Unlock()
		s.waitServerProc(p)
	}
}

func (s *relayServer) handleWorktreeRelease(req Request) Response {
	if req.Handle == 0 {
		return Response{OK: false, ErrorKind: ErrorKindOpError, Error: "handle inválido: 0"}
	}
	found, err := s.handles.Release(req.Handle)
	if err != nil {
		return Response{OK: false, ErrorKind: ErrorKindOpError, Error: err.Error()}
	}
	if !found {
		return Response{OK: false, ErrorKind: ErrorKindOpError, Error: fmt.Sprintf("handle desconocido: %d", req.Handle)}
	}
	return Response{OK: true}
}

func (s *relayServer) handleFileOp(ctx context.Context, handler FileOpHandler, req Request) Response {
	res, newHandle, err := handler(ctx, s.handles, req.Handle, req.Params)
	if err != nil {
		if errors.Is(err, git.ErrRelay) {
			return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: err.Error()}
		}
		if errors.Is(err, git.ErrDirNotFound) {
			errMsg := err.Error()
			var dirErr *git.DirNotFoundError
			if errors.As(err, &dirErr) && dirErr.Dir != "" {
				errMsg = dirErr.Dir
			}
			return Response{OK: false, ErrorKind: ErrorKindDirMissing, Error: errMsg}
		}
		if errors.Is(err, git.ErrIncompatible) {
			return Response{OK: false, ErrorKind: ErrorKindIncompatible, Error: err.Error()}
		}
		var exitErr *git.ExitError
		if errors.As(err, &exitErr) {
			return Response{
				OK:        false,
				ErrorKind: ErrorKindExit,
				ExitCode:  exitErr.Code,
				HasExit:   true,
				Stderr:    []byte(exitErr.Detail),
				Error:     err.Error(),
			}
		}
		return Response{OK: false, ErrorKind: ErrorKindOpError, Error: err.Error()}
	}
	var raw json.RawMessage
	if res != nil {
		b, mErr := json.Marshal(res)
		if mErr != nil {
			return Response{OK: false, ErrorKind: ErrorKindProtocol, Error: fmt.Sprintf("serializar resultado de %s: %v", req.Op, mErr)}
		}
		raw = b
	}
	return Response{
		OK:     true,
		Handle: newHandle,
		Result: raw,
	}
}
