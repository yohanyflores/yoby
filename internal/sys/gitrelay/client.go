package gitrelay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/yohanyflores/yoby/internal/sys/git"
)

// Client se comunica con un servidor del relevo por tuberías (stdin/stdout) e
// implementa git.Runner.
type Client struct {
	in         io.Reader
	out        io.WriteCloser
	extraClose func() error

	mu           sync.Mutex
	closeMu      sync.Mutex
	outCloseOnce sync.Once
	outCloseErr  error
	closed       bool
}

var (
	_ git.Runner       = (*Client)(nil)
	_ git.StderrRunner = (*Client)(nil)
)

// Dial abre una sesión cliente sobre in (stdout del servidor) y out (stdin del
// servidor) y realiza el saludo inicial. Si el saludo falla, cierra out y
// devuelve un error envuelto en git.ErrRelay.
func Dial(ctx context.Context, in io.Reader, out io.WriteCloser, hello HelloConfig, extraClose func() error) (*Client, error) {
	c := &Client{
		in:         in,
		out:        out,
		extraClose: extraClose,
	}
	ver := hello.Version
	if ver == 0 {
		ver = ProtocolVersion
	}
	resp, err := c.call(ctx, Request{
		Op:         OpHello,
		Version:    ver,
		Identity:   hello.Identity,
		MountPaths: hello.MountPaths,
	})
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	if !resp.OK {
		_ = c.Close()
		return nil, fmt.Errorf("%w: saludo rechazado: %s", git.ErrRelay, resp.Error)
	}
	if resp.Version != ProtocolVersion {
		_ = c.Close()
		return nil, fmt.Errorf("%w: versión de protocolo inesperada del servidor: %d", git.ErrRelay, resp.Version)
	}
	return c, nil
}

func (c *Client) closeOut() error {
	c.outCloseOnce.Do(func() {
		if c.out != nil {
			c.outCloseErr = c.out.Close()
		}
	})
	return c.outCloseErr
}

// Close cierra stdin del relevo (provocando EOF y terminación limpia en el servidor)
// y ejecuta la limpieza adicional de la sesión si existe.
func (c *Client) Close() error {
	c.closeMu.Lock()
	if c.closed {
		c.closeMu.Unlock()
		return nil
	}
	c.closed = true
	c.closeMu.Unlock()

	var firstErr error
	if err := c.closeOut(); err != nil {
		firstErr = err
	}
	if c.extraClose != nil {
		if err := c.extraClose(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (c *Client) call(ctx context.Context, req Request) (Response, error) {
	if err := ctx.Err(); err != nil {
		return Response{}, fmt.Errorf("operación interrumpida: %w", err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return Response{}, fmt.Errorf("operación interrumpida: %w", err)
	}

	c.closeMu.Lock()
	alreadyClosed := c.closed
	c.closeMu.Unlock()
	if alreadyClosed {
		return Response{}, fmt.Errorf("%w: sesión cerrada", git.ErrRelay)
	}

	// Si el contexto se cancela mientras esperamos al relevo, cerrar stdin para
	// destrabar la lectura y terminar el proceso remoto.
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = c.closeOut()
		case <-done:
		}
	}()

	if err := writeFrame(c.out, req); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Response{}, fmt.Errorf("operación interrumpida: %w", ctxErr)
		}
		if errors.Is(err, git.ErrRelay) {
			return Response{}, fmt.Errorf("enviar %s: %w", req.Op, err)
		}
		return Response{}, fmt.Errorf("%w: enviar %s: %v", git.ErrRelay, req.Op, err)
	}

	raw, err := readFrame(c.in)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Response{}, fmt.Errorf("operación interrumpida: %w", ctxErr)
		}
		if errors.Is(err, git.ErrRelay) {
			return Response{}, err
		}
		return Response{}, fmt.Errorf("%w: leer respuesta de %s: %v", git.ErrRelay, req.Op, err)
	}

	var resp Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		return Response{}, fmt.Errorf("%w: decodificar respuesta de %s: %v", git.ErrRelay, req.Op, err)
	}
	return resp, nil
}

// Run ejecuta una invocación puntual de git en el servidor del relevo.
func (c *Client) Run(ctx context.Context, opts git.RunOptions) (string, error) {
	stdout, _, err := c.RunStderr(ctx, opts)
	return stdout, err
}

// RunStderr es Run con la salida de errores de git, también si terminó con 0:
// ahí avisa de lo que no pudo leer.
func (c *Client) RunStderr(ctx context.Context, opts git.RunOptions) (string, string, error) {
	resp, err := c.call(ctx, Request{
		Op:       OpGit,
		Dir:      []byte(opts.Dir),
		Args:     stringsToBytesSlice(opts.Args),
		ExtraEnv: opts.ExtraEnv,
		Stdin:    opts.Stdin,
	})
	if err != nil {
		return "", "", err
	}
	if !resp.OK {
		return "", "", mapRemoteError(resp, opts.Dir)
	}
	stdout := string(resp.Stdout)
	stderr := string(resp.Stderr)
	if resp.HasExit && resp.ExitCode != 0 {
		detail := strings.TrimSpace(stderr)
		if detail == "" {
			detail = strings.TrimSpace(stdout)
		}
		detail = git.RedactCredentials(detail)
		return stdout, "", &git.ExitError{Code: resp.ExitCode, Detail: detail}
	}
	return stdout, git.RedactCredentials(stderr), nil
}

// StartProc inicia un proceso interactivo de git en el servidor del relevo.
func (c *Client) StartProc(ctx context.Context, opts git.ProcOptions) (git.Proc, error) {
	resp, err := c.call(ctx, Request{
		Op:       OpProcStart,
		Dir:      []byte(opts.Dir),
		Args:     stringsToBytesSlice(opts.Args),
		ExtraEnv: opts.ExtraEnv,
	})
	if err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, mapRemoteError(resp, opts.Dir)
	}
	if resp.ProcID == 0 {
		return nil, fmt.Errorf("%w: proc.start no devolvió proc_id", git.ErrRelay)
	}
	return &relayProc{client: c, id: resp.ProcID}, nil
}

// CallFileOp invoca una operación sobre archivos por su nombre en el servidor del relevo.
func (c *Client) CallFileOp(ctx context.Context, op string, handle uint64, params any, out any) (uint64, error) {
	var rawParams json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return 0, fmt.Errorf("%w: serializar parámetros de %s: %v", git.ErrRelay, op, err)
		}
		rawParams = b
	}
	resp, err := c.call(ctx, Request{
		Op:     op,
		Handle: handle,
		Params: rawParams,
	})
	if err != nil {
		return 0, err
	}
	if !resp.OK {
		return 0, mapRemoteError(resp, "")
	}
	if out != nil && len(resp.Result) > 0 {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			return 0, fmt.Errorf("%w: decodificar resultado de %s: %v", git.ErrRelay, op, err)
		}
	}
	return resp.Handle, nil
}

// ReleaseWorktreeHandle libera un handle retenido en el servidor del relevo.
func (c *Client) ReleaseWorktreeHandle(ctx context.Context, handle uint64) error {
	resp, err := c.call(ctx, Request{
		Op:     OpWorktreeRelease,
		Handle: handle,
	})
	if err != nil {
		return err
	}
	if !resp.OK {
		return mapRemoteError(resp, "")
	}
	return nil
}

type remoteWrappedError struct {
	msg   string
	cause error
}

func (e *remoteWrappedError) Error() string { return e.msg }
func (e *remoteWrappedError) Unwrap() error { return e.cause }

func mapRemoteError(resp Response, dir string) error {
	switch resp.ErrorKind {
	case ErrorKindDirMissing:
		targetDir := dir
		if targetDir == "" {
			targetDir = resp.Error
		}
		return &git.DirNotFoundError{Dir: targetDir}
	case ErrorKindIncompatible:
		return fmt.Errorf("%w: %s", git.ErrIncompatible, resp.Error)
	case ErrorKindExit:
		exitErr := &git.ExitError{
			Code:   resp.ExitCode,
			Detail: string(resp.Stderr),
		}
		if resp.Error != "" && resp.Error != exitErr.Error() {
			return &remoteWrappedError{msg: resp.Error, cause: exitErr}
		}
		return exitErr
	case ErrorKindOpError:
		return errors.New(resp.Error)
	default:
		if resp.Error != "" && strings.Contains(resp.Error, git.ErrRelay.Error()) {
			return &remoteWrappedError{msg: resp.Error, cause: git.ErrRelay}
		}
		return fmt.Errorf("%w: %s", git.ErrRelay, resp.Error)
	}
}

type relayProc struct {
	client *Client
	id     uint64
}

func (p *relayProc) Write(ctx context.Context, data []byte) error {
	resp, err := p.client.call(ctx, Request{
		Op:     OpProcWrite,
		ProcID: p.id,
		Data:   data,
	})
	if err != nil {
		return err
	}
	if !resp.OK {
		return mapRemoteError(resp, "")
	}
	return nil
}

func (p *relayProc) Read(ctx context.Context) ([]byte, error) {
	resp, err := p.client.call(ctx, Request{
		Op:     OpProcRead,
		ProcID: p.id,
	})
	if err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, mapRemoteError(resp, "")
	}
	if resp.EOF {
		if len(resp.Data) > 0 {
			return resp.Data, io.EOF
		}
		return nil, io.EOF
	}
	return resp.Data, nil
}

func (p *relayProc) CloseStdin(ctx context.Context) error {
	resp, err := p.client.call(ctx, Request{
		Op:     OpProcCloseStdin,
		ProcID: p.id,
	})
	if err != nil {
		return err
	}
	if !resp.OK {
		return mapRemoteError(resp, "")
	}
	return nil
}

func (p *relayProc) Wait(ctx context.Context) (git.ProcWaitResult, error) {
	resp, err := p.client.call(ctx, Request{
		Op:     OpProcWait,
		ProcID: p.id,
	})
	if err != nil {
		return git.ProcWaitResult{}, err
	}
	if !resp.OK {
		return git.ProcWaitResult{}, mapRemoteError(resp, "")
	}
	res := git.ProcWaitResult{
		Stdout: string(resp.Stdout),
		Stderr: string(resp.Stderr),
	}
	if resp.HasExit && resp.ExitCode != 0 {
		detail := git.RedactCredentials(strings.TrimSpace(res.Stderr))
		return res, &git.ExitError{Code: resp.ExitCode, Detail: detail}
	}
	return res, nil
}

func (p *relayProc) Kill(ctx context.Context) error {
	resp, err := p.client.call(ctx, Request{
		Op:     OpProcKill,
		ProcID: p.id,
	})
	if err != nil {
		return err
	}
	if !resp.OK {
		return mapRemoteError(resp, "")
	}
	return nil
}
