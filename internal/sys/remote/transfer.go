package remote

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Transferencias de archivos con la copia de yoby del target (ADR-0028): un
// `ssh` propio que ejecuta un subcomando oculto, con los datos por la entrada
// y la salida estándar. La línea de comandos remota no lleva datos del
// usuario: solo la copia y el nombre fijo del subcomando.

// TransferArgs son los argumentos de `ssh` de una transferencia: una conexión
// propia, sin terminal, sin la maestra ni el agente, que ejecuta la copia de
// yoby (copyPath) con subcommand. Un 255 de la copia sale como 1
// (serverScript), así que un 255 de `ssh` es de SSH. Con batch, ssh no
// pregunta nada (ADR-0038).
func TransferArgs(alias, copyPath, subcommand string, batch bool) ([]string, error) {
	cmd, err := RemoteCommand(serverScript, copyPath, subcommand)
	if err != nil {
		return nil, err
	}
	args := []string{"-T", "-a", "-o", "ControlPath=none"}
	if batch {
		args = append(args, "-o", "BatchMode=yes")
	}
	return append(args, "--", alias, cmd), nil
}

// Transfer es una transferencia en curso.
type Transfer struct {
	alias string
	proc  Proc
	out   *bufio.Reader
}

// StartTransfer arranca la transferencia con runner; batch es el de
// TransferArgs.
func StartTransfer(ctx context.Context, runner Runner, alias, copyPath, subcommand string, batch bool) (*Transfer, error) {
	args, err := TransferArgs(alias, copyPath, subcommand, batch)
	if err != nil {
		return nil, err
	}
	proc, err := runner.Start(ctx, args)
	if err != nil {
		return nil, &Error{Kind: ErrSSHFailed, Message: fmt.Sprintf("falló la conexión SSH con el target %s", alias), Err: err}
	}
	return &Transfer{alias: alias, proc: proc}, nil
}

// Stdin es la entrada del subcomando.
func (t *Transfer) Stdin() io.WriteCloser { return t.proc.Stdin() }

// Output espera la marca, descartando el ruido previo de la shell de login,
// y devuelve el lector de lo que sigue. Es el mismo lector que buscó la
// marca: lo que quedó en su búfer no se pierde.
func (t *Transfer) Output() (*bufio.Reader, error) {
	if t.out != nil {
		return t.out, nil
	}
	br := bufio.NewReaderSize(t.proc.Stdout(), 64*1024)
	if err := SkipToMarker(br, MaxNoise); err != nil {
		return nil, err
	}
	t.out = br
	return br, nil
}

// Finish cierra la entrada, descarta lo que quede de la salida y espera el
// final del ssh. Devuelve su código de salida.
func (t *Transfer) Finish() (int, error) {
	_ = t.proc.Stdin().Close()
	_, _ = io.Copy(io.Discard, t.proc.Stdout())
	return t.proc.Wait()
}

// Kill termina el ssh sin esperar su salida.
func (t *Transfer) Kill() { t.proc.Kill() }

// SSHFailed es el error de un corte de la transferencia, con lo que SSH
// escribió en su salida de errores.
func (t *Transfer) SSHFailed(err error) *Error {
	return &Error{Kind: ErrSSHFailed, Message: fmt.Sprintf("falló la conexión SSH con el target %s", t.alias),
		Diagnostic: t.proc.Stderr(), Err: err}
}

// Flujo por trozos: cada trozo lleva 4 bytes de tamaño y sus bytes; un trozo
// de tamaño 0 termina el flujo. No tiene tope de tamaño total.

// MaxChunk es el tope de un trozo.
const MaxChunk = 1 << 20

// ChunkWriter escribe un flujo por trozos en w. Close escribe el trozo
// final, sin cerrar w.
type ChunkWriter struct {
	w io.Writer
}

// NewChunkWriter devuelve un escritor de trozos sobre w.
func NewChunkWriter(w io.Writer) *ChunkWriter { return &ChunkWriter{w: w} }

func (c *ChunkWriter) Write(p []byte) (int, error) {
	written := 0
	for len(p) > 0 {
		n := min(len(p), MaxChunk)
		var hdr [4]byte
		binary.BigEndian.PutUint32(hdr[:], uint32(n))
		if _, err := c.w.Write(hdr[:]); err != nil {
			return written, fmt.Errorf("%w: %v", ErrTransport, err)
		}
		if _, err := c.w.Write(p[:n]); err != nil {
			return written, fmt.Errorf("%w: %v", ErrTransport, err)
		}
		written += n
		p = p[n:]
	}
	return written, nil
}

// Close termina el flujo.
func (c *ChunkWriter) Close() error {
	if _, err := c.w.Write([]byte{0, 0, 0, 0}); err != nil {
		return fmt.Errorf("%w: %v", ErrTransport, err)
	}
	return nil
}

// ChunkReader lee un flujo por trozos de r hasta el trozo final: después
// devuelve io.EOF y deja r justo detrás. Si r termina antes, ErrTransport.
type ChunkReader struct {
	r    io.Reader
	left uint32
	done bool
}

// NewChunkReader devuelve un lector de trozos sobre r.
func NewChunkReader(r io.Reader) *ChunkReader { return &ChunkReader{r: r} }

func (c *ChunkReader) Read(p []byte) (int, error) {
	if c.done {
		return 0, io.EOF
	}
	if c.left == 0 {
		var hdr [4]byte
		if _, err := io.ReadFull(c.r, hdr[:]); err != nil {
			return 0, fmt.Errorf("%w: el flujo se cortó: %v", ErrTransport, err)
		}
		c.left = binary.BigEndian.Uint32(hdr[:])
		if c.left == 0 {
			c.done = true
			return 0, io.EOF
		}
		if c.left > MaxChunk {
			return 0, fmt.Errorf("%w: un trozo de %d bytes supera el tope de %d", ErrProtocol, c.left, MaxChunk)
		}
	}
	if uint32(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= uint32(n)
	if err != nil {
		if errors.Is(err, io.EOF) && c.left > 0 {
			return n, fmt.Errorf("%w: el flujo se cortó a mitad de un trozo", ErrTransport)
		}
		if !errors.Is(err, io.EOF) {
			return n, fmt.Errorf("%w: %v", ErrTransport, err)
		}
	}
	return n, nil
}

// Drain lee y descarta lo que quede del flujo, hasta el trozo final.
func (c *ChunkReader) Drain() error {
	_, err := io.Copy(io.Discard, c)
	return err
}
