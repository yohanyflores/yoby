package tui

import (
	"context"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Run abre el manager en la terminal y vuelve cuando se cierra.
func Run(ctx context.Context) error {
	return run(ctx, DefaultCommands(), os.Stdin, os.Stdout)
}

func run(parent context.Context, cmds Commands, in io.Reader, out io.Writer) error {
	// Las señales del proceso no cancelan el manager (ADR-0038): las maneja
	// él, en runModel.
	return runModel(newModel(context.WithoutCancel(parent), cmds), in, out)
}

// runModel corre m en la terminal; cuando vuelve, ya no hay nada en curso.
func runModel(m *model, in io.Reader, out io.Writer) error {
	opts := []tea.ProgramOption{tea.WithoutSignalHandler(), tea.WithInput(in), tea.WithOutput(out)}
	// Dentro de zellij, bloques de color: zellij responde que admite las
	// imágenes de kitty, pero no las dibuja bien. Bubble Tea solo reconoce
	// tmux y screen.
	if os.Getenv("ZELLIJ") != "" {
		opts = append(opts, tea.WithImageProtocol(tea.ImageProtocolHalfBlocks))
	}
	p := tea.NewProgram(m, opts...)
	m.send = p.Send

	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case s := <-sigs:
				// Con la terminal cedida, Ctrl+C cancela solo lo que
				// preguntaba.
				if s == os.Interrupt {
					if ok, act := m.ceding.interrupt(); ok {
						// La acción cuenta como cancelada aunque la
						// pregunta haya muerto antes por el mismo Ctrl+C.
						if act != nil {
							go p.Send(interruptedMsg{act: act})
						}
						continue
					}
				}
				// Lo demás cancela todo lo que está en curso; el manager
				// sale cuando se deshizo.
				m.ceding.interrupt()
				m.cancel()
				go p.Send(shutdownMsg{})
			}
		}
	}()

	_, err := p.Run()
	// Si la terminal se fue antes, lo que estaba en curso termina igual.
	m.cancel()
	m.inflight.close()
	return err
}

// cededGrace es cuánto después de devolver la terminal un Ctrl+C todavía es
// del comando que la tenía: el mismo Ctrl+C mata la pregunta y llega al
// manager como señal, y la pregunta puede terminar antes de que la señal se
// atienda.
const cededGrace = 2 * time.Second

// ceding es el comando que tiene la terminal cedida, si hay uno.
type ceding struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	// act es la acción que la tiene, o la tuvo por última vez; nil si es
	// una consulta.
	act *action
	// ended es cuándo la devolvió la última.
	ended time.Time
}

// set anota quién tiene la terminal; con cancel nil, que la devolvió.
func (c *ceding) set(cancel context.CancelFunc, act *action) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if cancel == nil {
		if c.cancel != nil {
			c.ended = time.Now()
		}
	} else {
		c.act = act
	}
	c.cancel = cancel
}

// interrupt cancela el comando con la terminal cedida y dice si había uno,
// o si acaba de devolverla, con su acción.
func (c *ceding) interrupt() (bool, *action) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel == nil {
		if !c.ended.IsZero() && time.Since(c.ended) < cededGrace {
			return true, c.act
		}
		return false, nil
	}
	c.cancel()
	return true, c.act
}

// inflight cuenta los comandos en curso, para esperarlos al salir.
type inflight struct {
	mu     sync.Mutex
	n      int
	closed bool
	idle   *sync.Cond
}

// start anota un comando que empieza; false si el manager ya salió.
func (f *inflight) start() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return false
	}
	f.n++
	return true
}

func (f *inflight) end() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n--
	if f.idle != nil {
		f.idle.Broadcast()
	}
}

// close no deja empezar ninguno más y espera a los que están en curso.
func (f *inflight) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	if f.idle == nil {
		f.idle = sync.NewCond(&f.mu)
	}
	for f.n > 0 {
		f.idle.Wait()
	}
}
