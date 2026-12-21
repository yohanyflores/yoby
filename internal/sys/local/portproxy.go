package local

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

// Reenvío de puertos del host (ADR-0030): la prueba de un puerto libre en
// 127.0.0.1, la comprobación de que uno acepta conexiones y el proxy TCP del
// target local.

// ListenLoopback escucha en 127.0.0.1:port. Es la prueba de un puerto libre:
// quien llama se queda con el listener (el proxy local) o lo cierra para que
// lo tome `ssh`.
func ListenLoopback(port uint16) (net.Listener, error) {
	return net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port))))
}

// ProbeLoopback dice si 127.0.0.1:port acepta una conexión TCP antes de
// timeout. La conexión se cierra enseguida.
func ProbeLoopback(ctx context.Context, port uint16, timeout time.Duration) bool {
	d := net.Dialer{Timeout: timeout}
	c, err := d.DialContext(ctx, "tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port))))
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// PortProxy reenvía cada conexión de un listener del host a un destino que
// puede cambiar sin cerrar el listener: las conexiones nuevas van siempre al
// destino vigente.
type PortProxy struct {
	ln          net.Listener
	dialTimeout time.Duration

	mu     sync.Mutex
	target netip.AddrPort
	conns  map[net.Conn]struct{}
	closed bool
	wg     sync.WaitGroup
}

// NewPortProxy arma el proxy sobre ln hacia target. No acepta conexiones
// hasta Serve.
func NewPortProxy(ln net.Listener, target netip.AddrPort, dialTimeout time.Duration) *PortProxy {
	return &PortProxy{ln: ln, target: target, dialTimeout: dialTimeout, conns: map[net.Conn]struct{}{}}
}

// SetTarget cambia el destino de las conexiones nuevas.
func (p *PortProxy) SetTarget(target netip.AddrPort) {
	p.mu.Lock()
	p.target = target
	p.mu.Unlock()
}

// Target devuelve el destino vigente.
func (p *PortProxy) Target() netip.AddrPort {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.target
}

// Serve acepta conexiones hasta Close.
func (p *PortProxy) Serve() {
	for {
		c, err := p.ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			p.mu.Lock()
			closed := p.closed
			p.mu.Unlock()
			if closed {
				return
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		if !p.track(c, true) {
			_ = c.Close()
			return
		}
		go func() {
			defer p.wg.Done()
			defer p.untrack(c)
			p.handle(c)
		}()
	}
}

// track registra una conexión abierta; false si el proxy ya se cerró. Con
// served, cuenta además la conexión del cliente para que Close la espere: se
// cuenta bajo el candado, así que nunca después de que Close empezó a esperar.
func (p *PortProxy) track(c net.Conn, served bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return false
	}
	p.conns[c] = struct{}{}
	if served {
		p.wg.Add(1)
	}
	return true
}

func (p *PortProxy) untrack(c net.Conn) {
	p.mu.Lock()
	delete(p.conns, c)
	p.mu.Unlock()
	_ = c.Close()
}

// handle abre el destino vigente y copia en los dos sentidos, cerrando cada
// mitad por separado.
func (p *PortProxy) handle(client net.Conn) {
	upstream, err := net.DialTimeout("tcp", p.Target().String(), p.dialTimeout)
	if err != nil {
		return
	}
	if !p.track(upstream, false) {
		_ = upstream.Close()
		return
	}
	defer p.untrack(upstream)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); copyHalf(upstream, client) }()
	go func() { defer wg.Done(); copyHalf(client, upstream) }()
	wg.Wait()
}

// copyHalf copia de src a dst y, al terminar src, cierra la escritura de dst
// sin cerrar su lectura.
func copyHalf(dst, src net.Conn) {
	_, _ = io.Copy(dst, src)
	if cw, ok := dst.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	} else {
		_ = dst.Close()
	}
}

// Close deja de aceptar, cierra las conexiones abiertas y espera a que
// terminen. Se puede llamar más de una vez.
func (p *PortProxy) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	err := p.ln.Close()
	for c := range p.conns {
		_ = c.Close()
	}
	p.mu.Unlock()
	p.wg.Wait()
	return err
}
