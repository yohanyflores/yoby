// Package remote es el transporte entre yoby en el host y la copia de yoby en
// un target remoto (ADR-0023): mensajes con tamaño y JSON por la entrada y la
// salida de una conexión SSH, con una marca de inicio y un saludo. Solo mueve
// mensajes con nombre: no conoce los tipos de dominio ni ejecuta planes.
package remote

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

const (
	// ProtocolVersion es la versión del protocolo; el saludo la informa y el
	// cliente rechaza otra.
	ProtocolVersion = 1
	// MaxFrameSize es el tope de un mensaje (64 MiB).
	MaxFrameSize = 64 * 1024 * 1024
	// MaxNoise es cuánto descarta el cliente antes de la marca: la shell de
	// login puede escribir algo antes del servidor.
	MaxNoise = 64 * 1024
)

// Marker es la marca que escribe el servidor, y el sondeo, antes de su
// salida. No lleva comillas ni caracteres especiales de ninguna shell.
const Marker = "@@yoby-remote-7f3a9c@@\n"

var (
	// ErrTransport indica que se cortó la conexión con el target: la entrada
	// terminó, o falló una lectura o una escritura.
	ErrTransport = errors.New("se cortó la conexión con el target")
	// ErrProtocol indica una respuesta que no sigue el protocolo: sin marca
	// dentro del tope, un mensaje demasiado grande u otra versión.
	ErrProtocol = errors.New("el target no respondió con el protocolo de yoby")
	// ErrNoMarker indica que la salida terminó antes de la marca: el proceso
	// del target no llegó a hablar.
	ErrNoMarker = errors.New("el target terminó sin escribir la marca de inicio")
)

// Hello es el saludo del servidor: versión, huella de su ejecutable e
// identidad del usuario del target.
type Hello struct {
	Protocol    int    `json:"protocol"`
	Fingerprint string `json:"fingerprint"`
	OS          string `json:"os"`
	Arch        string `json:"arch"`
	UID         int    `json:"uid"`
	GID         int    `json:"gid"`
	Home        string `json:"home"`
	TempDir     string `json:"temp_dir"`
}

// Request es un pedido del cliente: una operación con nombre y sus
// argumentos en JSON.
type Request struct {
	ID   uint64          `json:"id"`
	Op   string          `json:"op"`
	Args json.RawMessage `json:"args,omitempty"`
}

// Response responde al pedido ID: un resultado o un error, ambos en JSON.
type Response struct {
	ID     uint64          `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
}

// CallError es el error de una operación que el servidor sí respondió: su
// contenido lo interpreta quien llama.
type CallError struct {
	Payload json.RawMessage
}

func (e *CallError) Error() string { return "la operación falló en el target: " + string(e.Payload) }

// WriteFrame escribe v como un mensaje: 4 bytes de tamaño y el JSON.
func WriteFrame(w io.Writer, v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("serializar el mensaje: %w", err)
	}
	if len(payload) > MaxFrameSize {
		return fmt.Errorf("%w: un mensaje de %d bytes supera el tope de %d", ErrProtocol, len(payload), MaxFrameSize)
	}
	buf := make([]byte, 4+len(payload))
	binary.BigEndian.PutUint32(buf, uint32(len(payload)))
	copy(buf[4:], payload)
	if _, err := w.Write(buf); err != nil {
		return fmt.Errorf("%w: %v", ErrTransport, err)
	}
	return nil
}

// ReadFrame lee un mensaje. Al terminar la entrada antes del mensaje devuelve
// io.EOF; a mitad, ErrTransport.
func ReadFrame(r io.Reader) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, io.EOF
		}
		return nil, fmt.Errorf("%w: %v", ErrTransport, err)
	}
	size := binary.BigEndian.Uint32(hdr[:])
	if size == 0 || size > MaxFrameSize {
		return nil, fmt.Errorf("%w: mensaje de %d bytes (tope %d)", ErrProtocol, size, MaxFrameSize)
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, fmt.Errorf("%w: mensaje cortado: %v", ErrTransport, err)
	}
	return payload, nil
}

// SkipToMarker descarta lo que llega antes de Marker, hasta limit bytes. Si
// la entrada termina antes, ErrNoMarker; si pasa el tope, ErrProtocol.
func SkipToMarker(r *bufio.Reader, limit int) error {
	marker := []byte(Marker)
	window := make([]byte, 0, len(marker))
	for count := 0; ; count++ {
		b, err := r.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return ErrNoMarker
			}
			return fmt.Errorf("%w: %v", ErrTransport, err)
		}
		if len(window) == len(marker) {
			copy(window, window[1:])
			window = window[:len(marker)-1]
		}
		window = append(window, b)
		if count >= limit+len(marker) {
			return fmt.Errorf("%w: no apareció la marca de inicio en los primeros %d bytes", ErrProtocol, limit)
		}
		if bytes.Equal(window, marker) {
			return nil
		}
	}
}

// Client habla con un servidor por una conexión: un pedido a la vez.
type Client struct {
	r     *bufio.Reader
	w     io.Writer
	hello Hello

	mu     sync.Mutex
	nextID uint64
	broken error
}

// NewClient espera la marca y el saludo del servidor y comprueba la versión
// del protocolo. La huella la comprueba quien arranca la conexión.
func NewClient(r io.Reader, w io.Writer) (*Client, error) {
	br := bufio.NewReader(r)
	if err := SkipToMarker(br, MaxNoise); err != nil {
		return nil, err
	}
	payload, err := ReadFrame(br)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%w: terminó antes del saludo", ErrTransport)
		}
		return nil, err
	}
	var hello Hello
	if err := json.Unmarshal(payload, &hello); err != nil {
		return nil, fmt.Errorf("%w: saludo inválido: %v", ErrProtocol, err)
	}
	if hello.Protocol != ProtocolVersion {
		return nil, fmt.Errorf("%w: versión de protocolo %d, se esperaba %d", ErrProtocol, hello.Protocol, ProtocolVersion)
	}
	return &Client{r: br, w: w, hello: hello}, nil
}

// Hello devuelve el saludo del servidor.
func (c *Client) Hello() Hello { return c.hello }

// Call envía la operación op con args y decodifica el resultado en result
// (si no es nil). Un error de la operación vuelve como *CallError; un corte,
// como ErrTransport, y después de un corte toda llamada falla igual. Si ctx
// termina mientras espera, devuelve el error de ctx y la conexión queda rota:
// quien llama la cierra.
func (c *Client) Call(ctx context.Context, op string, args, result any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.broken != nil {
		return c.broken
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return fmt.Errorf("serializar los argumentos de %s: %w", op, err)
	}
	c.nextID++
	id := c.nextID
	if err := WriteFrame(c.w, Request{ID: id, Op: op, Args: raw}); err != nil {
		c.broken = err
		return err
	}
	type reply struct {
		resp Response
		err  error
	}
	done := make(chan reply, 1)
	go func() {
		payload, err := ReadFrame(c.r)
		if errors.Is(err, io.EOF) {
			err = fmt.Errorf("%w: el target cerró la conexión", ErrTransport)
		}
		var resp Response
		if err == nil {
			if jerr := json.Unmarshal(payload, &resp); jerr != nil {
				err = fmt.Errorf("%w: respuesta inválida: %v", ErrProtocol, jerr)
			}
		}
		done <- reply{resp, err}
	}()
	var got reply
	select {
	case got = <-done:
	case <-ctx.Done():
		c.broken = fmt.Errorf("%w: se canceló %s", ErrTransport, op)
		return ctx.Err()
	}
	if got.err != nil {
		c.broken = got.err
		return got.err
	}
	if got.resp.ID != id {
		c.broken = fmt.Errorf("%w: respuesta %d para el pedido %d", ErrProtocol, got.resp.ID, id)
		return c.broken
	}
	if len(got.resp.Error) > 0 {
		return &CallError{Payload: got.resp.Error}
	}
	if result != nil && len(got.resp.Result) > 0 {
		if err := json.Unmarshal(got.resp.Result, result); err != nil {
			return fmt.Errorf("%w: resultado de %s inválido: %v", ErrProtocol, op, err)
		}
	}
	return nil
}

// Handler atiende una operación. Devuelve el resultado o, si falló, el
// contenido del error que recibirá el cliente.
type Handler func(ctx context.Context, op string, args json.RawMessage) (result any, errPayload any)

// Serve escribe la marca y el saludo, y atiende pedidos hasta que termina la
// entrada. Al terminar la entrada, o al fallar una lectura o una escritura,
// cancela el contexto de la operación en curso y vuelve. Devuelve nil si la
// entrada terminó entre pedidos.
func Serve(ctx context.Context, r io.Reader, w io.Writer, hello Hello, handle Handler) error {
	return ServeNotifying(ctx, r, w, hello, handle, nil)
}

// ServeNotifying es Serve, y además llama a undelivered (si no es nil)
// cuando la respuesta de un pedido ya atendido no llega a escribirse: la
// entrada terminó durante la operación o falló la escritura. Así el
// servidor puede dejar constancia de un fallo que el cliente no verá.
func ServeNotifying(ctx context.Context, r io.Reader, w io.Writer, hello Hello, handle Handler, undelivered func()) error {
	notify := func() {
		if undelivered != nil {
			undelivered()
		}
	}
	hello.Protocol = ProtocolVersion
	if _, err := io.WriteString(w, Marker); err != nil {
		return fmt.Errorf("%w: %v", ErrTransport, err)
	}
	if err := WriteFrame(w, hello); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// El lector corre aparte para notar el fin de la entrada mientras se
	// atiende un pedido: entonces cancela la operación en curso.
	frames := make(chan []byte)
	readFailed := make(chan struct{})
	var readErr error
	go func() {
		for {
			payload, err := ReadFrame(r)
			if err != nil {
				readErr = err
				close(readFailed)
				cancel()
				return
			}
			select {
			case frames <- payload:
			case <-ctx.Done():
				return
			}
		}
	}()
	for {
		var payload []byte
		select {
		case payload = <-frames:
		case <-readFailed:
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			return readErr
		case <-ctx.Done():
			select {
			case <-readFailed:
				if errors.Is(readErr, io.EOF) {
					return nil
				}
				return readErr
			default:
				return ctx.Err()
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		var req Request
		if err := json.Unmarshal(payload, &req); err != nil {
			return fmt.Errorf("%w: pedido inválido: %v", ErrProtocol, err)
		}
		result, errPayload := handle(ctx, req.Op, req.Args)
		// Si la entrada terminó durante la operación, no se responde: el
		// cliente ve el corte, que tiene prioridad sobre el resultado.
		select {
		case <-readFailed:
			notify()
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			return readErr
		default:
		}
		resp := Response{ID: req.ID}
		if errPayload != nil {
			raw, err := json.Marshal(errPayload)
			if err != nil {
				notify()
				return fmt.Errorf("serializar el error de %s: %w", req.Op, err)
			}
			resp.Error = raw
		} else if result != nil {
			raw, err := json.Marshal(result)
			if err != nil {
				notify()
				return fmt.Errorf("serializar el resultado de %s: %w", req.Op, err)
			}
			resp.Result = raw
		}
		if err := WriteFrame(w, resp); err != nil {
			notify()
			return err
		}
	}
}
