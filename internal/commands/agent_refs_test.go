package commands

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// refChildEnv hace que el binario de prueba tome una referencia al agente de
// YOBY_TEST_REF_DIR y quede esperando.
const refChildEnv = "YOBY_TEST_REF_CHILD"

func runRefChild() int {
	a := newLocalAgent(local.NewExecutor(), os.Getenv("YOBY_TEST_LOCK_BASE"), os.Getenv("YOBY_TEST_REF_DIR"), local.AgentIsReady)
	if _, err := a.hold(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println("listo")
	time.Sleep(time.Minute)
	return 0
}

// countingAgent es un agente falso en la máquina actual que cuenta cuántas
// veces se detiene. Su socket existe para que haya algo que detener.
type countingAgent struct {
	agentPlace
	mu    sync.Mutex
	stops int
}

func (c *countingAgent) Apply(_ context.Context, p plan.Plan) error {
	if hasStep(p, plan.KindAgentStop) {
		c.mu.Lock()
		c.stops++
		c.mu.Unlock()
	}
	return nil
}

func (c *countingAgent) stopped() int { c.mu.Lock(); defer c.mu.Unlock(); return c.stops }

func newCountingAgent(t *testing.T) *countingAgent {
	t.Helper()
	dir := t.TempDir()
	c := &countingAgent{}
	c.agentPlace = newLocalAgent(c, filepath.Join(t.TempDir(), "locks"), dir, func(context.Context, string) (bool, error) { return true, nil })
	writeFixture(t, c.socket(), "", 0o600)
	return c
}

func mustHold(t *testing.T, a agentPlace) *agentRef {
	t.Helper()
	ref, err := a.hold(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func setHandoffTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	prev := handoffTimeout
	handoffTimeout = d
	t.Cleanup(func() { handoffTimeout = prev })
}

// Diseño, decisión 3: la última referencia detiene el agente, y ninguna otra.
func TestAgentReferences(t *testing.T) {
	ctx := context.Background()

	t.Run("dos ventanas, se cierra una", func(t *testing.T) {
		a := newCountingAgent(t)
		first, second := mustHold(t, a.agentPlace), mustHold(t, a.agentPlace)
		if !first.alone || second.alone {
			t.Errorf("solo la primera estaba sola: %v, %v", first.alone, second.alone)
		}
		if err := first.release(ctx, true); err != nil {
			t.Fatal(err)
		}
		if a.stopped() != 0 {
			t.Fatal("cerrar una no detiene el agente de la otra")
		}
		if err := second.release(ctx, true); err != nil {
			t.Fatal(err)
		}
		if err := second.release(ctx, true); err != nil || a.stopped() != 1 {
			t.Fatalf("la última lo detiene una vez: %d, %v", a.stopped(), err)
		}
	})

	t.Run("dos que cierran juntas lo detienen una sola vez", func(t *testing.T) {
		for range 100 {
			a := newCountingAgent(t)
			refs := []*agentRef{mustHold(t, a.agentPlace), mustHold(t, a.agentPlace)}
			start := make(chan struct{})
			var wg sync.WaitGroup
			for _, ref := range refs {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					if err := ref.release(ctx, true); err != nil {
						t.Error(err)
					}
				}()
			}
			close(start)
			wg.Wait()
			if n := a.stopped(); n != 1 {
				t.Fatalf("detenido %d veces", n)
			}
		}
	})

	t.Run("soltar sin detener deja el agente", func(t *testing.T) {
		a := newCountingAgent(t)
		if err := mustHold(t, a.agentPlace).release(ctx, false); err != nil || a.stopped() != 0 {
			t.Fatalf("detenido %d veces, %v", a.stopped(), err)
		}
	})

	t.Run("una referencia nueva espera a que la última termine de detenerlo", func(t *testing.T) {
		a := newCountingAgent(t)
		ref := mustHold(t, a.agentPlace)
		// Con el candado del agente tomado, la última queda detenida ahí.
		unlock, err := a.lock(ctx)
		if err != nil {
			t.Fatal(err)
		}
		released := make(chan error, 1)
		go func() { released <- ref.release(ctx, true) }()
		waitFor(t, "la última referencia quede deteniendo el agente", func() bool {
			f, err := os.OpenFile(sharedLockPath(a.lockBase, a.dir, agentRefsName), os.O_RDWR, 0)
			if err != nil {
				return false
			}
			defer f.Close()
			return tryFlock(f, syscall.LOCK_SH) != nil
		})
		short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
		if _, err := a.hold(short); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("debía esperar: %v", err)
		}
		unlock()
		if err := <-released; err != nil || a.stopped() != 1 {
			t.Fatalf("detenido %d veces, %v", a.stopped(), err)
		}
		if ref := mustHold(t, a.agentPlace); !ref.alone {
			t.Error("la nueva empieza sola")
		}
	})

	t.Run("un proceso muerto suelta su referencia", func(t *testing.T) {
		a := newCountingAgent(t)
		mine := mustHold(t, a.agentPlace)
		cmd := exec.Command(os.Args[0], "-test.run=^$")
		cmd.Env = append(os.Environ(), refChildEnv+"=1", "YOBY_TEST_LOCK_BASE="+a.lockBase, "YOBY_TEST_REF_DIR="+a.dir)
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "listo\n" {
			t.Fatalf("el proceso no tomó su referencia: %q, %v", line, err)
		}
		if err := mine.release(ctx, true); err != nil || a.stopped() != 0 {
			t.Fatalf("el otro proceso todavía lo sostiene: %d, %v", a.stopped(), err)
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if ref := mustHold(t, a.agentPlace); !ref.alone {
			t.Error("el proceso muerto no debía sostener nada")
		}
	})

	// Orden workspace → referencias → agente: quien detiene el agente ya tiene
	// las referencias en exclusiva, y quien espera el candado del agente nunca
	// las pide después.
	t.Run("la detención toma las referencias antes que el candado del agente", func(t *testing.T) {
		a := newCountingAgent(t)
		ref := mustHold(t, a.agentPlace)
		held := false
		c := &orderApplier{check: func() {
			f, err := os.OpenFile(sharedLockPath(a.lockBase, a.dir, agentRefsName), os.O_RDWR, 0)
			if err != nil {
				t.Error(err)
				return
			}
			defer f.Close()
			held = tryFlock(f, syscall.LOCK_SH) != nil
			short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
			defer cancel()
			if release, err := a.lock(short); err == nil {
				release()
				t.Error("el candado del agente debía estar tomado al detenerlo")
			}
		}}
		ref.place.applier = c
		if err := ref.release(ctx, true); err != nil || !held {
			t.Fatalf("referencias en exclusiva = %v, %v", held, err)
		}
	})
}

// orderApplier corre check al aplicar.
type orderApplier struct{ check func() }

func (o *orderApplier) Apply(context.Context, plan.Plan) error { o.check(); return nil }

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("se agotó el plazo esperando que %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAgentHandoff(t *testing.T) {
	ctx := context.Background()

	t.Run("confirmado: la ventana queda sosteniendo el agente", func(t *testing.T) {
		a := newCountingAgent(t)
		open := mustHold(t, a.agentPlace)
		mark := randomSuffix()
		if !handoffMark.MatchString(mark) {
			t.Fatalf("marca inesperada %q", mark)
		}
		window := make(chan *agentWindow, 1)
		go func() {
			time.Sleep(50 * time.Millisecond)
			window <- beginAgentWindow(ctx, a.agentPlace, mark)
		}()
		if !a.awaitHandoff(ctx, mark) {
			t.Fatal("la ventana confirmó")
		}
		if err := open.release(ctx, true); err != nil || a.stopped() != 0 {
			t.Fatalf("el agente es ahora de la ventana: %d, %v", a.stopped(), err)
		}
		if _, err := os.Lstat(a.handoffPath(mark)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("no debía quedar el archivo del traspaso: %v", err)
		}
		(<-window).end()
		if a.stopped() != 1 {
			t.Error("al cerrar la ventana, el agente se detiene")
		}
	})

	t.Run("plazo vencido", func(t *testing.T) {
		setHandoffTimeout(t, 50*time.Millisecond)
		a := newCountingAgent(t)
		open := mustHold(t, a.agentPlace)
		if a.awaitHandoff(ctx, randomSuffix()) {
			t.Fatal("nadie confirmó")
		}
		if err := open.release(ctx, true); err != nil || a.stopped() != 1 {
			t.Fatalf("sin otras ventanas, el agente se detiene: %d, %v", a.stopped(), err)
		}
	})

	t.Run("una marca que no es de open no toca nada", func(t *testing.T) {
		a := newCountingAgent(t)
		w := beginAgentWindow(ctx, a.agentPlace, "../../fuera")
		defer w.end()
		if w.holdErr != nil || w.ref == nil {
			t.Fatalf("la ventana toma su referencia igual: %v", w.holdErr)
		}
		if _, err := os.Lstat(a.handoffPath("../../fuera")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("no debía escribir fuera de los candados: %v", err)
		}
	})
}
