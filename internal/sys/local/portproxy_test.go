package local

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"
)

// echoServer escucha en 127.0.0.1 y, por cada conexión, responde
// `<prefix><línea>` a cada línea; al cerrarse la escritura del cliente,
// escribe `<prefix>fin` y cierra.
func echoServer(t *testing.T, prefix string) netip.AddrPort {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						_, _ = io.WriteString(c, prefix+"fin\n")
						return
					}
					_, _ = io.WriteString(c, prefix+line)
				}
			}()
		}
	}()
	return netip.MustParseAddrPort(ln.Addr().String())
}

func startProxy(t *testing.T, target netip.AddrPort) (*PortProxy, uint16) {
	t.Helper()
	ln, err := ListenLoopback(0)
	if err != nil {
		t.Fatal(err)
	}
	p := NewPortProxy(ln, target, 2*time.Second)
	go p.Serve()
	t.Cleanup(func() { _ = p.Close() })
	port, _ := strconv.Atoi(strings.TrimPrefix(ln.Addr().String(), "127.0.0.1:"))
	return p, uint16(port)
}

func dial(t *testing.T, port uint16) *net.TCPConn {
	t.Helper()
	c, err := net.DialTimeout("tcp4", "127.0.0.1:"+strconv.Itoa(int(port)), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	return c.(*net.TCPConn)
}

func readLine(t *testing.T, r *bufio.Reader) string {
	t.Helper()
	line, err := r.ReadString('\n')
	if err != nil {
		t.Fatalf("leer: %v (leído %q)", err, line)
	}
	return line
}

func TestPortProxyBothWaysAndHalfClose(t *testing.T) {
	_, port := startProxy(t, echoServer(t, "a:"))
	c := dial(t, port)
	defer c.Close()
	r := bufio.NewReader(c)
	for _, msg := range []string{"hola\n", "otra\n"} {
		if _, err := io.WriteString(c, msg); err != nil {
			t.Fatal(err)
		}
		if got := readLine(t, r); got != "a:"+msg {
			t.Fatalf("= %q", got)
		}
	}
	// Cerrar la escritura del cliente llega al servidor como EOF, y su
	// respuesta posterior todavía vuelve: cada mitad se cierra por separado.
	if err := c.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if got := readLine(t, r); got != "a:fin\n" {
		t.Fatalf("después de cerrar la escritura = %q", got)
	}
	if _, err := r.ReadByte(); err != io.EOF {
		t.Fatalf("esperaba EOF cuando el servidor cierra, obtuvo %v", err)
	}
}

func TestPortProxySetTarget(t *testing.T) {
	p, port := startProxy(t, echoServer(t, "a:"))
	old := dial(t, port)
	defer old.Close()
	oldR := bufio.NewReader(old)
	_, _ = io.WriteString(old, "x\n")
	if got := readLine(t, oldR); got != "a:x\n" {
		t.Fatalf("= %q", got)
	}

	b := echoServer(t, "b:")
	p.SetTarget(b)
	if p.Target() != b {
		t.Fatalf("Target = %v", p.Target())
	}
	// El listener sigue abierto, y la conexión nueva va al destino nuevo.
	c := dial(t, port)
	defer c.Close()
	r := bufio.NewReader(c)
	_, _ = io.WriteString(c, "y\n")
	if got := readLine(t, r); got != "b:y\n" {
		t.Fatalf("conexión nueva = %q; esperaba el destino nuevo", got)
	}
	// La conexión ya abierta sigue con su destino.
	_, _ = io.WriteString(old, "z\n")
	if got := readLine(t, oldR); got != "a:z\n" {
		t.Fatalf("conexión vieja = %q", got)
	}
}

func TestPortProxyCloseEndsOpenConnections(t *testing.T) {
	p, port := startProxy(t, echoServer(t, "a:"))
	c := dial(t, port)
	defer c.Close()
	r := bufio.NewReader(c)
	_, _ = io.WriteString(c, "x\n")
	readLine(t, r)

	done := make(chan struct{})
	go func() { _ = p.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close no terminó con una conexión abierta")
	}
	if _, err := r.ReadByte(); err == nil {
		t.Fatal("la conexión abierta debería cerrarse con el proxy")
	}
	if ProbeLoopback(context.Background(), port, time.Second) {
		t.Fatal("el puerto debería quedar libre")
	}
	if err := p.Close(); err != nil {
		t.Fatalf("un segundo Close = %v", err)
	}
}

func TestPortProxyUnreachableTarget(t *testing.T) {
	// Un destino que no escucha: la conexión del cliente se cierra, el proxy
	// sigue aceptando.
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := netip.MustParseAddrPort(ln.Addr().String())
	_ = ln.Close()
	p, port := startProxy(t, dead)
	c := dial(t, port)
	if _, err := bufio.NewReader(c).ReadByte(); err == nil {
		t.Fatal("esperaba el cierre de la conexión")
	}
	_ = c.Close()
	p.SetTarget(echoServer(t, "a:"))
	c = dial(t, port)
	defer c.Close()
	_, _ = io.WriteString(c, "x\n")
	if got := readLine(t, bufio.NewReader(c)); got != "a:x\n" {
		t.Fatalf("= %q", got)
	}
}

func TestListenLoopbackOnlyOnLoopback(t *testing.T) {
	ln, err := ListenLoopback(0)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	addr := netip.MustParseAddrPort(ln.Addr().String())
	if addr.Addr() != netip.MustParseAddr("127.0.0.1") {
		t.Fatalf("escucha en %v", addr)
	}
	// En Linux, 127.0.0.2 también llega a lo: un listener en todas las
	// interfaces la aceptaría.
	if c, err := net.DialTimeout("tcp4", "127.0.0.2:"+strconv.Itoa(int(addr.Port())), time.Second); err == nil {
		_ = c.Close()
		t.Fatal("el puerto local no debería escuchar fuera de 127.0.0.1")
	}

	// Ocupado: la prueba de un puerto libre falla.
	if ln2, err := ListenLoopback(addr.Port()); err == nil {
		_ = ln2.Close()
		t.Fatal("un puerto ocupado debería fallar")
	}
	if !ProbeLoopback(context.Background(), addr.Port(), time.Second) {
		t.Fatal("ProbeLoopback debería aceptar un puerto que escucha")
	}
}
