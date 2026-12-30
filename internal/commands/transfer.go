package commands

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/sys/desktop"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/sys/remote"
	"github.com/yohanyflores/yoby/internal/terminal"
)

// Transferencias de archivos entre el host y el workspace (ADR-0028). En un
// target local corren en el mismo proceso; en uno remoto, por un `ssh` propio
// que ejecuta un subcomando oculto de la copia de yoby, con el pedido y los
// bytes por la entrada y la salida estándar.

const (
	// TargetSendHiddenSubcommand escribe archivos en inbox/ de un workspace.
	TargetSendHiddenSubcommand = "__target-send"
	// TargetReceiveHiddenSubcommand lee un archivo del contenedor.
	TargetReceiveHiddenSubcommand = "__target-receive"
)

// sendRequest pide escribir archivos en inbox/ del workspace: los nombres
// propuestos y sus tamaños. Los bytes siguen al pedido.
type sendRequest struct {
	Root      string     `json:"root"`
	Workspace string     `json:"workspace"`
	Files     []sendFile `json:"files"`
}

type sendFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// sendResult son los nombres finales en inbox/, en el orden del pedido, y
// si cada uno se reusó porque su contenido ya estaba (ADR-0029).
type sendResult struct {
	Names  []string `json:"names"`
	Reused []bool   `json:"reused,omitempty"`
}

// receiveRequest pide leer, como user, la ruta path del contenedor.
type receiveRequest struct {
	Container string `json:"container"`
	User      string `json:"user"`
	Path      string `json:"path"`
}

// receiveHeader precede a los bytes de una recepción.
type receiveHeader struct {
	Size int64 `json:"size"`
}

// transferReply es un mensaje de respuesta de una transferencia: un
// resultado o un error tipado.
type transferReply struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  *wireError      `json:"error,omitempty"`
}

// discardRepeated descarta la copia nueva de un contenido que ya estaba en
// inbox/. Es una variable para que las pruebas simulen un descarte fallido.
var discardRepeated = func(f *local.InboxFile) error { return f.Abort() }

// writeInbox escribe en inbox/ del workspace los archivos de req, en orden:
// open(i) da los bytes del archivo i. Cada nombre se limpia otra vez y se
// crea sin reemplazar ni seguir enlaces. Un contenido que ya está en inbox/,
// o que ya apareció en el envío, reusa ese archivo y descarta la copia nueva
// (ADR-0029). Si algo falla, borra lo que creó, también lo que otras
// entradas reusaron, y nunca lo que ya estaba.
func writeInbox(ctx context.Context, req sendRequest, open func(i int) io.Reader) (sendResult, error) {
	wsID, err := catalog.ParseID(req.Workspace)
	if err != nil {
		return sendResult{}, NewError(CategoryUsage, "send.failed", fmt.Sprintf("workspace inválido %q", req.Workspace))
	}
	inbox, err := local.OpenInbox(req.Root, "workspaces/"+wsID.String())
	if err != nil {
		return sendResult{}, WrapError(CategoryGeneral, "send.failed",
			fmt.Sprintf("no se pudo abrir inbox/ de %s: %v", wsID, err), err)
	}
	defer inbox.Close()

	var created []*local.InboxFile
	fail := func(err error) (sendResult, error) {
		for _, f := range created {
			_ = f.Abort()
		}
		return sendResult{}, err
	}
	names := make([]string, 0, len(req.Files))
	reused := make([]bool, 0, len(req.Files))
	// chosen es el nombre elegido para cada contenido del envío.
	chosen := map[[sha256.Size]byte]string{}
	for i, file := range req.Files {
		base := interaction.SanitizeName(file.Name)
		f, err := inbox.Create(func(n int) string { return interaction.CandidateName(base, n) }, interaction.MaxSuffix)
		if err != nil {
			return fail(WrapError(CategoryGeneral, "send.failed", fmt.Sprintf("no se pudo crear %s en inbox/: %v", base, err), err))
		}
		created = append(created, f)
		h := sha256.New()
		n, err := io.Copy(io.MultiWriter(f, h), ctxReader{ctx: ctx, r: open(i)})
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			if ctx.Err() != nil {
				return fail(ctx.Err())
			}
			if t := findTransport(err); t != nil {
				return fail(t)
			}
			return fail(WrapError(CategoryGeneral, "send.failed", fmt.Sprintf("no se pudo copiar %s: %v", file.Name, err), err))
		}
		if n != file.Size {
			return fail(NewError(CategoryGeneral, "send.failed",
				fmt.Sprintf("%s cambió durante el envío: se esperaban %d bytes y llegaron %d", file.Name, file.Size, n)))
		}
		if err := f.Commit(); err != nil {
			return fail(WrapError(CategoryGeneral, "send.failed", err.Error(), err))
		}
		sum := [sha256.Size]byte(h.Sum(nil))
		same, ok := chosen[sum]
		if !ok {
			same, err = inbox.FindSame(n, sum, base, f.ID(), interaction.ReusableName)
			if err != nil {
				return fail(WrapError(CategoryGeneral, "send.failed", fmt.Sprintf("no se pudo comparar %s con inbox/: %v", file.Name, err), err))
			}
		}
		if same == "" {
			chosen[sum] = f.Name
			names = append(names, f.Name)
			reused = append(reused, false)
			continue
		}
		// Repetido: la copia nueva sigue contando como creada hasta que se
		// descarta bien.
		if err := discardRepeated(f); err != nil {
			return fail(WrapError(CategoryGeneral, "send.failed",
				fmt.Sprintf("no se pudo descartar la copia repetida de %s: %v", file.Name, err), err))
		}
		created = created[:len(created)-1]
		chosen[sum] = same
		names = append(names, same)
		reused = append(reused, true)
	}
	// Una cancelación antes de terminar el lote no deja nada en inbox/.
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	return sendResult{Names: names, Reused: reused}, nil
}

// ctxReader corta una copia en cuanto se cancela el contexto.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// Códigos de salida del script que comprueba la ruta de una recepción.
const (
	receiveExitNotRegular = 3
	receiveExitUnreadable = 4
)

// receiveStatScript comprueba en el contenedor que $1 sea un archivo regular
// legible (siguiendo enlaces: solo alcanza lo que el contenedor ya ve) e
// imprime su tamaño.
var receiveStatScript = `if [ ! -f "$1" ]; then exit ` + strconv.Itoa(receiveExitNotRegular) + `; fi; ` +
	`if [ ! -r "$1" ]; then exit ` + strconv.Itoa(receiveExitUnreadable) + `; fi; ` +
	`exec stat -L -c %s -- "$1"`

// containerReader son las dos lecturas de una recepción en el target.
type containerReader struct {
	exec   func(ctx context.Context, container, user, workDir string, env map[string]string, args ...string) (string, error)
	stream func(ctx context.Context, container, user, workDir string, env map[string]string, stdout io.Writer, args ...string) error
}

// readContainerFile lee, como req.User, el archivo req.Path del contenedor:
// primero su tipo y su tamaño, que pasa a begin, y después sus bytes, en
// flujo, al escritor que begin devuelve. Falla si llegan menos o más bytes.
func readContainerFile(ctx context.Context, r containerReader, req receiveRequest, begin func(size int64) (io.Writer, error)) error {
	out, err := r.exec(ctx, req.Container, req.User, interaction.ContainerWorkDir, nil, "sh", "-c", receiveStatScript, "sh", req.Path)
	if err != nil {
		var ce *local.CommandError
		if errors.As(err, &ce) {
			switch ce.ExitCode {
			case receiveExitNotRegular:
				return NewError(CategoryGeneral, "receive.invalid_file",
					fmt.Sprintf("la ruta %s no existe en el contenedor o no es un archivo regular", interaction.DisplayPath(req.Path)))
			case receiveExitUnreadable:
				return NewError(CategoryGeneral, "receive.invalid_file",
					fmt.Sprintf("el usuario del contenedor no puede leer %s", interaction.DisplayPath(req.Path)))
			}
		}
		return mapReceiveDockerError(err, req.Path)
	}
	size, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil || size < 0 {
		return NewError(CategoryGeneral, "receive.failed", fmt.Sprintf("no se pudo leer el tamaño de %s: %q", interaction.DisplayPath(req.Path), strings.TrimSpace(out)))
	}
	w, err := begin(size)
	if err != nil {
		return err
	}
	counter := &countWriter{w: w}
	if err := r.stream(ctx, req.Container, req.User, interaction.ContainerWorkDir, nil, counter, "cat", "--", req.Path); err != nil {
		if t := findTransport(err); t != nil {
			return t
		}
		if counter.err != nil {
			return counter.err
		}
		return mapReceiveDockerError(err, req.Path)
	}
	if counter.n != size {
		return NewError(CategoryGeneral, "receive.size_mismatch",
			fmt.Sprintf("el archivo %s cambió durante la lectura: se esperaban %d bytes y llegaron %d", interaction.DisplayPath(req.Path), size, counter.n))
	}
	return nil
}

func mapReceiveDockerError(err error, path string) error {
	if errors.Is(err, local.ErrDockerUnavailable) {
		return mapContainerLookupError(err)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return WrapError(CategoryGeneral, "receive.failed", fmt.Sprintf("no se pudo leer %s del contenedor: %v", interaction.DisplayPath(path), err), err)
}

// countWriter cuenta lo escrito y recuerda el error del escritor de abajo.
type countWriter struct {
	w   io.Writer
	n   int64
	err error
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	if err != nil && c.err == nil {
		c.err = err
	}
	return n, err
}

// writeReply escribe un mensaje de respuesta con result o con err.
func writeReply(w io.Writer, result any, err error) error {
	var reply transferReply
	if err != nil {
		reply.Error = encodeWireError(err)
	} else if result != nil {
		raw, merr := json.Marshal(result)
		if merr != nil {
			reply.Error = encodeWireError(merr)
		} else {
			reply.Result = raw
		}
	}
	return remote.WriteFrame(w, reply)
}

// readReply lee un mensaje de respuesta: decodifica result o devuelve el
// error tipado. Un mensaje que falta o no se entiende es un error del
// transporte (remote.ErrTransport o remote.ErrProtocol).
func readReply(r io.Reader, result any) (transportErr, opErr error) {
	payload, err := remote.ReadFrame(r)
	if err != nil {
		if errors.Is(err, io.EOF) {
			err = fmt.Errorf("%w: la copia del target terminó sin responder", remote.ErrTransport)
		}
		return err, nil
	}
	var reply transferReply
	if err := json.Unmarshal(payload, &reply); err != nil {
		return fmt.Errorf("%w: respuesta inválida: %v", remote.ErrProtocol, err), nil
	}
	if reply.Error != nil {
		return nil, decodeWireError(reply.Error)
	}
	if result != nil && len(reply.Result) > 0 {
		if err := json.Unmarshal(reply.Result, result); err != nil {
			return fmt.Errorf("%w: resultado inválido: %v", remote.ErrProtocol, err), nil
		}
	}
	return nil, nil
}

// TargetSend atiende `__target-send` en esta máquina: escribe la marca, lee
// el pedido y los bytes de in, y responde con los nombres finales o el error.
func TargetSend(ctx context.Context, in io.Reader, out io.Writer) error {
	return serveTargetSend(ctx, in, out)
}

func serveTargetSend(ctx context.Context, in io.Reader, out io.Writer) error {
	if _, err := io.WriteString(out, remote.Marker); err != nil {
		return err
	}
	br := bufio.NewReaderSize(in, 64*1024)
	var req sendRequest
	if err := readRequest(br, &req); err != nil {
		return writeReply(out, nil, err)
	}
	res, err := writeInbox(ctx, req, func(int) io.Reader { return remote.NewChunkReader(br) })
	return writeReply(out, res, err)
}

// TargetReceive atiende `__target-receive` en esta máquina: escribe la
// marca, lee el pedido de in y responde con el encabezado, los bytes en
// trozos y un mensaje final.
func TargetReceive(ctx context.Context, in io.Reader, out io.Writer) error {
	d := defaultOpenDeps()
	return serveTargetReceive(ctx, containerReader{exec: d.dockerExec, stream: d.dockerExecStream}, in, out)
}

func serveTargetReceive(ctx context.Context, r containerReader, in io.Reader, out io.Writer) error {
	if _, err := io.WriteString(out, remote.Marker); err != nil {
		return err
	}
	var req receiveRequest
	if err := readRequest(bufio.NewReader(in), &req); err != nil {
		return writeReply(out, nil, err)
	}
	var cw *remote.ChunkWriter
	err := readContainerFile(ctx, r, req, func(size int64) (io.Writer, error) {
		if err := writeReply(out, receiveHeader{Size: size}, nil); err != nil {
			return nil, err
		}
		cw = remote.NewChunkWriter(out)
		return cw, nil
	})
	if cw == nil {
		// Falló antes de los bytes: el error va en lugar del encabezado.
		return writeReply(out, nil, err)
	}
	if cerr := cw.Close(); cerr != nil {
		return cerr
	}
	return writeReply(out, nil, err)
}

func readRequest(r io.Reader, v any) error {
	payload, err := remote.ReadFrame(r)
	if err != nil {
		return WrapError(CategoryUsage, "target.transfer_invalid", fmt.Sprintf("no llegó el pedido: %v", err), err)
	}
	if err := json.Unmarshal(payload, v); err != nil {
		return WrapError(CategoryUsage, "target.transfer_invalid", fmt.Sprintf("pedido inválido: %v", err), err)
	}
	return nil
}

// --- Lado del host de un target remoto ---

// SendFiles envía los archivos por un `ssh` propio a `__target-send`.
func (t *remoteTarget) SendFiles(ctx context.Context, req sendRequest, sources []io.Reader) (sendResult, error) {
	tr, err := remote.StartTransfer(ctx, t.transferRunner(), t.alias, t.copyPath, TargetSendHiddenSubcommand, local.PromptsDisabled(ctx))
	if err != nil {
		return sendResult{}, t.sshFailed(err)
	}
	// El escritor corre aparte: si la copia del target falla y responde
	// antes de leerlo todo, la respuesta se lee igual.
	writeErr := make(chan error, 1)
	go func() {
		writeErr <- writeSendStream(tr.Stdin(), req, sources)
		_ = tr.Stdin().Close()
	}()
	var res sendResult
	transportErr, opErr := t.readTransferReply(tr, &res)
	if transportErr != nil {
		// Sin respuesta legible (ruido sin marca, por ejemplo), nadie va a
		// leer lo que falta escribir: cortar antes de esperar al escritor.
		tr.Kill()
	}
	werr := <-writeErr
	code, waitErr := tr.Finish()
	return res, t.transferOutcome(ctx, tr, code, waitErr, transportErr, opErr, werr)
}

// writeSendStream escribe el pedido y los bytes de cada archivo en trozos.
// Un archivo que se acorta mientras se lee es un error local
// (send.failed); uno de escritura, del transporte.
func writeSendStream(w io.Writer, req sendRequest, sources []io.Reader) error {
	if err := remote.WriteFrame(w, req); err != nil {
		return err
	}
	for i, src := range sources {
		cw := remote.NewChunkWriter(w)
		n, err := io.Copy(cw, &sourceReader{r: io.LimitReader(src, req.Files[i].Size)})
		if err != nil {
			var se *sourceError
			if errors.As(err, &se) {
				return WrapError(CategoryGeneral, "send.failed", fmt.Sprintf("no se pudo leer %s: %v", req.Files[i].Name, se.err), se.err)
			}
			return err
		}
		if n != req.Files[i].Size {
			return NewError(CategoryGeneral, "send.failed",
				fmt.Sprintf("%s cambió durante el envío: se esperaban %d bytes y se leyeron %d", req.Files[i].Name, req.Files[i].Size, n))
		}
		if err := cw.Close(); err != nil {
			return err
		}
	}
	return nil
}

// sourceReader marca los errores de lectura del archivo de origen.
type sourceReader struct{ r io.Reader }

type sourceError struct{ err error }

func (e *sourceError) Error() string { return e.err.Error() }

func (s *sourceReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		return n, &sourceError{err}
	}
	return n, err
}

// ReceiveFile recibe un archivo por un `ssh` propio desde `__target-receive`.
func (t *remoteTarget) ReceiveFile(ctx context.Context, req receiveRequest, begin func(size int64) (io.Writer, error)) error {
	tr, err := remote.StartTransfer(ctx, t.transferRunner(), t.alias, t.copyPath, TargetReceiveHiddenSubcommand, local.PromptsDisabled(ctx))
	if err != nil {
		return t.sshFailed(err)
	}
	// El pedido se escribe aparte, para no depender del búfer de la tubería
	// mientras la copia escribe la marca.
	writeErr := make(chan error, 1)
	go func() {
		writeErr <- remote.WriteFrame(tr.Stdin(), req)
		_ = tr.Stdin().Close()
	}()

	var transportErr, opErr, localErr error
	var header receiveHeader
	transportErr, opErr = t.readTransferReply(tr, &header)
	if transportErr == nil && opErr == nil {
		transportErr, opErr, localErr = t.readReceiveBody(tr, header, begin)
	}
	if localErr != nil || transportErr != nil {
		// No descargar el resto: el destino ya no lo recibe, o la respuesta
		// no se entiende y nadie va a leer el pedido.
		tr.Kill()
	}
	code, waitErr := tr.Finish()
	werr := <-writeErr
	if localErr != nil && code != 255 {
		// La terminación por el Kill de arriba (una señal) no es un corte;
		// un 255 de ssh sí lo es, y conserva su prioridad.
		waitErr, code = nil, 0
	}
	if werr != nil && transportErr == nil && opErr == nil && localErr == nil {
		transportErr = werr
	}
	return t.transferOutcome(ctx, tr, code, waitErr, transportErr, opErr, localErr)
}

// readReceiveBody copia los bytes que siguen al encabezado y lee el mensaje
// final. Un error del escritor del host es local.
func (t *remoteTarget) readReceiveBody(tr *remote.Transfer, header receiveHeader, begin func(size int64) (io.Writer, error)) (transportErr, opErr, localErr error) {
	br, err := tr.Output()
	if err != nil {
		return err, nil, nil
	}
	w, err := begin(header.Size)
	if err != nil {
		return nil, nil, err
	}
	counter := &countWriter{w: w}
	if _, err := io.Copy(counter, remote.NewChunkReader(br)); err != nil {
		if counter.err != nil {
			return nil, nil, counter.err
		}
		return err, nil, nil
	}
	if transportErr, opErr = readReply(br, nil); transportErr != nil || opErr != nil {
		return transportErr, opErr, nil
	}
	if counter.n != header.Size {
		return nil, NewError(CategoryGeneral, "receive.size_mismatch",
			fmt.Sprintf("se esperaban %d bytes y llegaron %d", header.Size, counter.n)), nil
	}
	return nil, nil, nil
}

func (t *remoteTarget) readTransferReply(tr *remote.Transfer, result any) (transportErr, opErr error) {
	br, err := tr.Output()
	if err != nil {
		return err, nil
	}
	return readReply(br, result)
}

// transferOutcome decide el error de una transferencia remota: la
// cancelación; después, un corte de SSH (un 255, o una respuesta que falta
// o no se entiende), que tiene prioridad sobre cualquier otro error salvo un
// error tipado del host (su archivo cambió o no pudo escribir el destino);
// después ese error del host, y por último el error tipado de la copia del
// target.
func (t *remoteTarget) transferOutcome(ctx context.Context, tr *remote.Transfer, code int, waitErr, transportErr, opErr, localErr error) error {
	if ctx.Err() != nil && (transportErr != nil || waitErr != nil || code != 0 || localErr != nil) {
		return ctx.Err()
	}
	var hostErr *Error
	typedLocal := errors.As(localErr, &hostErr) && findTransport(localErr) == nil
	if code == 255 || waitErr != nil || transportErr != nil {
		if typedLocal && code != 255 && waitErr == nil {
			return localErr
		}
		cause := transportErr
		if cause == nil {
			cause = waitErr
		}
		if cause == nil {
			cause = fmt.Errorf("ssh terminó con código %d", code)
		}
		return t.transferSSHFailed(tr, cause)
	}
	if typedLocal {
		return localErr
	}
	if opErr != nil {
		return opErr
	}
	if localErr != nil {
		return t.transferSSHFailed(tr, localErr)
	}
	if code != 0 {
		return t.transferSSHFailed(tr, fmt.Errorf("la copia del target terminó con código %d", code))
	}
	return nil
}

func (t *remoteTarget) transferSSHFailed(tr *remote.Transfer, cause error) error {
	e := tr.SSHFailed(cause)
	msg := fmt.Sprintf("falló la conexión SSH con el target %s: %v", t.alias, cause)
	if e.Diagnostic != "" {
		msg += "\n" + strings.TrimSpace(e.Diagnostic)
	}
	return WrapError(CategoryGeneral, "target.ssh_failed", msg, e)
}

// transferRunner es el que ejecuta el ssh de las transferencias.
func (t *remoteTarget) transferRunner() remote.Runner {
	if t.runner == nil {
		return remote.ExecRunner{}
	}
	return t.runner
}

// --- Target local: en el mismo proceso ---

// SendFiles escribe los archivos en inbox/ en este proceso.
func (t localTarget) SendFiles(ctx context.Context, req sendRequest, sources []io.Reader) (sendResult, error) {
	return writeInbox(ctx, req, func(i int) io.Reader {
		return &sourceReader{r: io.LimitReader(sources[i], req.Files[i].Size)}
	})
}

// ReceiveFile lee el archivo del contenedor en este proceso.
func (t localTarget) ReceiveFile(ctx context.Context, req receiveRequest, begin func(size int64) (io.Writer, error)) error {
	if t.dockerExec == nil || t.dockerExecStream == nil {
		return errNoDockerExec
	}
	return readContainerFile(ctx, containerReader{exec: t.dockerExec, stream: t.dockerExecStream}, req, begin)
}

// --- Bordes del host por defecto de send y receive ---

func defaultSendDeps() sendDeps {
	open := defaultOpenDeps()
	return sendDeps{
		worktreeTab: func(ctx context.Context, ws string) bool {
			return focusedWorktreeTab(ctx, ws, os.Getenv, os.Getppid(), open.detectTerminals, local.KittyActiveTabVars)
		},
		open:   open,
		getenv: os.Getenv,
		now:    time.Now,
		openClipboard: func() (sendClipboard, error) {
			cb, err := clipboard.Open()
			if err != nil {
				return nil, err
			}
			return cb, nil
		},
		activeWindow: clipboard.ActiveWindow,
		interactive:  clipboard.InteractiveTerminal,
		terminalConfirm: func(prompt string) (bool, error) {
			return clipboard.TerminalConfirm(os.Stdin, os.Stderr, prompt)
		},
		notifyConfirm: clipboard.NotifyConfirm,
		notify:        clipboard.Notify,
		openHostFile: func(path string) (io.ReadCloser, int64, error) {
			return local.OpenHostFile(path)
		},
		resolveHostPath: local.ResolveHostPath,
		openResolvedFile: func(path string) (io.ReadCloser, int64, error) {
			return local.OpenResolvedHostFile(path)
		},
		getwd: os.Getwd,
		createReceiveTemp: func(dir string) (receiveTemp, error) {
			return local.CreateReceiveTemp(dir)
		},
		sleep:              time.Sleep,
		userHome:           os.UserHomeDir,
		desktopOpen:        desktop.Open,
		desktopOpenAsText:  desktop.OpenAsText,
		desktopOpenAsImage: desktop.OpenAsImage,
		desktopShowFolder:  desktop.ShowFolder,
		notifyChoose:       clipboard.NotifyChoose,
	}
}

// focusedWorktreeTab dice si el proceso lo lanzó un atajo de la ventana de
// kitty de ws con el tab de un worktree enfocado. El atajo es un hijo directo
// del kitty de la ventana, así que su socket es `<ws>-<ppid>.sock` en la
// carpeta de los sockets. Sin ese socket, no viene de un atajo. Si el socket
// está pero no se puede leer el tab, cuenta como el de un worktree: nunca se
// escribe en la sesión principal por error (ADR-0046).
func focusedWorktreeTab(ctx context.Context, ws string, getenv func(string) string, ppid int,
	detect func() local.InstalledTerminals, tabVars func(ctx context.Context, binary, socket string) (map[string]string, error)) bool {
	dir := terminal.KittySocketDir(getenv("XDG_RUNTIME_DIR"))
	if dir == "" {
		return false
	}
	socket := filepath.Join(dir, fmt.Sprintf("%s-%d.sock", ws, ppid))
	if info, err := os.Lstat(socket); err != nil || info.Mode()&os.ModeSocket == 0 {
		return false
	}
	kitty := detect().KittyPath
	if kitty == "" {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	vars, err := tabVars(ctx, kitty, socket)
	if err != nil {
		return true
	}
	return vars[terminal.WorktreeTabVar] != ""
}
