package remote

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

// pipePair conecta un cliente y un servidor en el mismo proceso.
type pipePair struct {
	clientR *io.PipeReader // el cliente lee lo que escribe el servidor
	serverW *io.PipeWriter
	serverR *io.PipeReader // el servidor lee lo que escribe el cliente
	clientW *io.PipeWriter
}

func newPipePair() pipePair {
	cr, sw := io.Pipe()
	sr, cw := io.Pipe()
	return pipePair{clientR: cr, serverW: sw, serverR: sr, clientW: cw}
}

var testHello = Hello{Fingerprint: "abc", OS: "linux", Arch: "amd64", UID: 1000, GID: 1000, Home: "/home/bea", TempDir: "/tmp"}

func startServer(t *testing.T, p pipePair, handle Handler) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		err := Serve(context.Background(), p.serverR, p.serverW, testHello, handle)
		_ = p.serverW.Close()
		done <- err
	}()
	return done
}

func TestCallRoundTrip(t *testing.T) {
	p := newPipePair()
	done := startServer(t, p, func(ctx context.Context, op string, args json.RawMessage) (any, any) {
		switch op {
		case "eco":
			var in map[string]string
			_ = json.Unmarshal(args, &in)
			return map[string]string{"dijo": in["texto"]}, nil
		case "falla":
			return nil, map[string]string{"clase": "no_existe"}
		}
		return nil, map[string]string{"clase": "desconocida"}
	})
	c, err := NewClient(p.clientR, p.clientW)
	if err != nil {
		t.Fatal(err)
	}
	h := c.Hello()
	if h.Protocol != ProtocolVersion || h.Home != "/home/bea" || h.UID != 1000 || h.Fingerprint != "abc" {
		t.Fatalf("saludo = %+v", h)
	}
	var out map[string]string
	if err := c.Call(context.Background(), "eco", map[string]string{"texto": "hola"}, &out); err != nil || out["dijo"] != "hola" {
		t.Fatalf("eco = %v, %v", out, err)
	}
	err = c.Call(context.Background(), "falla", nil, nil)
	var callErr *CallError
	if !errors.As(err, &callErr) || !strings.Contains(string(callErr.Payload), "no_existe") {
		t.Fatalf("falla = %v", err)
	}
	// La conexión sigue sirviendo después de un error de la operación.
	if err := c.Call(context.Background(), "eco", map[string]string{"texto": "otra"}, &out); err != nil || out["dijo"] != "otra" {
		t.Fatalf("eco después del error = %v, %v", out, err)
	}
	// Cierre por EOF: el servidor termina sin error.
	_ = p.clientW.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve al cerrar la entrada = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("el servidor no terminó al cerrar la entrada")
	}
}

// El fin de la entrada cancela la operación en curso.
func TestEOFCancelsRunningOperation(t *testing.T) {
	p := newPipePair()
	started := make(chan struct{})
	canceled := make(chan struct{})
	done := startServer(t, p, func(ctx context.Context, op string, args json.RawMessage) (any, any) {
		close(started)
		<-ctx.Done()
		close(canceled)
		return nil, map[string]string{"clase": "cancelada"}
	})
	c, err := NewClient(p.clientR, p.clientW)
	if err != nil {
		t.Fatal(err)
	}
	callDone := make(chan error, 1)
	go func() { callDone <- c.Call(context.Background(), "espera", nil, nil) }()
	<-started
	_ = p.clientW.Close()
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("la operación no se canceló al terminar la entrada")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("el servidor no terminó")
	}
	if err := <-callDone; !errors.Is(err, ErrTransport) {
		t.Fatalf("la llamada cortada = %v, esperaba ErrTransport", err)
	}
	// Después de un corte, toda llamada falla con ErrTransport.
	if err := c.Call(context.Background(), "x", nil, nil); !errors.Is(err, ErrTransport) {
		t.Fatalf("llamada después del corte = %v", err)
	}
}

func TestNoiseBeforeMarker(t *testing.T) {
	hello, _ := json.Marshal(Hello{Protocol: ProtocolVersion, Home: "/h"})
	frame := func() []byte {
		var b bytes.Buffer
		_ = binary.Write(&b, binary.BigEndian, uint32(len(hello)))
		b.Write(hello)
		return b.Bytes()
	}
	t.Run("ruido dentro del tope", func(t *testing.T) {
		noise := strings.Repeat("Bienvenido a srv\n@@yoby-remote@@ parcial\n", 100)
		in := append([]byte(noise+Marker), frame()...)
		c, err := NewClient(bytes.NewReader(in), io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if c.Hello().Home != "/h" {
			t.Fatalf("saludo = %+v", c.Hello())
		}
	})
	t.Run("marca justo en el tope", func(t *testing.T) {
		in := append([]byte(strings.Repeat("x", MaxNoise)+Marker), frame()...)
		if _, err := NewClient(bytes.NewReader(in), io.Discard); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("ruido fuera del tope", func(t *testing.T) {
		in := append([]byte(strings.Repeat("x", MaxNoise+1)+Marker), frame()...)
		if _, err := NewClient(bytes.NewReader(in), io.Discard); !errors.Is(err, ErrProtocol) {
			t.Fatalf("NewClient = %v, esperaba ErrProtocol", err)
		}
	})
	t.Run("termina sin marca", func(t *testing.T) {
		if _, err := NewClient(strings.NewReader("bash: yoby: no se encontró\n"), io.Discard); !errors.Is(err, ErrNoMarker) {
			t.Fatalf("NewClient = %v, esperaba ErrNoMarker", err)
		}
	})
	t.Run("SkipToMarker deja el lector después de la marca", func(t *testing.T) {
		r := bufio.NewReader(strings.NewReader("ruido" + Marker + "resto"))
		if err := SkipToMarker(r, 100); err != nil {
			t.Fatal(err)
		}
		rest, _ := io.ReadAll(r)
		if string(rest) != "resto" {
			t.Fatalf("resto = %q", rest)
		}
	})
}

func TestOtherProtocolVersion(t *testing.T) {
	hello, _ := json.Marshal(Hello{Protocol: ProtocolVersion + 1})
	var b bytes.Buffer
	b.WriteString(Marker)
	_ = binary.Write(&b, binary.BigEndian, uint32(len(hello)))
	b.Write(hello)
	if _, err := NewClient(&b, io.Discard); !errors.Is(err, ErrProtocol) || !strings.Contains(err.Error(), "versión de protocolo") {
		t.Fatalf("NewClient = %v, esperaba ErrProtocol por la versión", err)
	}
}

func TestFrameTooLarge(t *testing.T) {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint32(MaxFrameSize+1))
	if _, err := ReadFrame(&b); !errors.Is(err, ErrProtocol) {
		t.Fatalf("ReadFrame = %v, esperaba ErrProtocol", err)
	}
	var zero bytes.Buffer
	_ = binary.Write(&zero, binary.BigEndian, uint32(0))
	if _, err := ReadFrame(&zero); !errors.Is(err, ErrProtocol) {
		t.Fatalf("ReadFrame de tamaño cero = %v", err)
	}
	big := strings.Repeat("a", MaxFrameSize)
	if err := WriteFrame(io.Discard, big); !errors.Is(err, ErrProtocol) {
		t.Fatalf("WriteFrame demasiado grande = %v", err)
	}
}

// Un servidor que muere a mitad de un mensaje deja un corte, no una
// respuesta.
func TestServerDiesMidMessage(t *testing.T) {
	p := newPipePair()
	go func() {
		_, _ = io.WriteString(p.serverW, Marker)
		_ = WriteFrame(p.serverW, Hello{Protocol: ProtocolVersion})
		// Lee el pedido y responde con un mensaje cortado.
		_, _ = ReadFrame(p.serverR)
		var hdr [4]byte
		binary.BigEndian.PutUint32(hdr[:], 100)
		_, _ = p.serverW.Write(hdr[:])
		_, _ = p.serverW.Write([]byte(`{"id":1,"res`))
		_ = p.serverW.Close()
	}()
	c, err := NewClient(p.clientR, p.clientW)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Call(context.Background(), "x", nil, nil); !errors.Is(err, ErrTransport) {
		t.Fatalf("Call = %v, esperaba ErrTransport", err)
	}
	// Antes del saludo, también.
	cr, sw := io.Pipe()
	go func() {
		_, _ = io.WriteString(sw, Marker)
		_, _ = sw.Write([]byte{0, 0, 0, 50, '{'})
		_ = sw.Close()
	}()
	if _, err := NewClient(cr, io.Discard); !errors.Is(err, ErrTransport) {
		t.Fatalf("NewClient con el saludo cortado = %v", err)
	}
}

// Cancelar el contexto de una llamada en curso deja la conexión rota.
func TestCallCanceled(t *testing.T) {
	p := newPipePair()
	release := make(chan struct{})
	startServer(t, p, func(ctx context.Context, op string, args json.RawMessage) (any, any) {
		<-release
		return nil, nil
	})
	defer close(release)
	c, err := NewClient(p.clientR, p.clientW)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := c.Call(ctx, "lenta", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Call = %v", err)
	}
	if err := c.Call(context.Background(), "otra", nil, nil); !errors.Is(err, ErrTransport) {
		t.Fatalf("llamada después de cancelar = %v", err)
	}
}
