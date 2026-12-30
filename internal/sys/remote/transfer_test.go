package remote

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"strings"
	"testing"
)

// Los argumentos no llevan nombres ni rutas del usuario: solo la copia y el
// subcomando fijo, con una conexión propia sin terminal.
func TestTransferArgs(t *testing.T) {
	args, err := TransferArgs("srv", "/home/u/.cache/yoby/bin/yoby-abc", "__target-send", false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"-T", "-a", "-o", "ControlPath=none", "--", "srv"}
	if len(args) != len(want)+1 {
		t.Fatalf("args = %q", args)
	}
	for i, w := range want {
		if args[i] != w {
			t.Fatalf("args[%d] = %q, se esperaba %q", i, args[i], w)
		}
	}
	cmd := args[len(args)-1]
	if !strings.HasSuffix(cmd, " sh '/home/u/.cache/yoby/bin/yoby-abc' '__target-send'") {
		t.Fatalf("línea remota: %q", cmd)
	}
	if _, err := TransferArgs("srv", "/tmp/co'pia", "__target-send", false); err == nil {
		t.Fatal("aceptó una copia con comillas")
	}
	// Con batch, ssh no pregunta nada: la opción va antes de `--`.
	args, err = TransferArgs("srv", "/c/yoby", "__target-send", true)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(args[:len(args)-1], " "); got != "-T -a -o ControlPath=none -o BatchMode=yes -- srv" {
		t.Fatalf("con batch: %q", got)
	}
	// La salida de un servicio va por el mismo camino (ADR-0049).
	args, err = TransferArgs("srv", "/c/yoby", "__target-logs", false)
	if err != nil || !strings.HasSuffix(args[len(args)-1], " sh '/c/yoby' '__target-logs'") {
		t.Fatalf("salida de un servicio: %q, %v", args, err)
	}
}

func TestChunkRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	cw := NewChunkWriter(&buf)
	for _, part := range []string{"hola ", "", "mundo"} {
		if _, err := cw.Write([]byte(part)); err != nil {
			t.Fatal(err)
		}
	}
	if err := cw.Close(); err != nil {
		t.Fatal(err)
	}
	buf.WriteString("resto")
	br := bufio.NewReader(&buf)
	got, err := io.ReadAll(NewChunkReader(br))
	if err != nil || string(got) != "hola mundo" {
		t.Fatalf("got %q, err %v", got, err)
	}
	rest, _ := io.ReadAll(br)
	if string(rest) != "resto" {
		t.Fatalf("el lector no quedó justo detrás del flujo: %q", rest)
	}
}

// Un flujo de más de 64 MiB (el tope de un mensaje) pasa entero.
func TestChunkMasDe64MiB(t *testing.T) {
	const size = 70 << 20
	pr, pw := io.Pipe()
	sent := sha256.New()
	go func() {
		cw := NewChunkWriter(pw)
		block := make([]byte, 3<<20+7)
		for i := range block {
			block[i] = byte(i * 31)
		}
		left := size
		for left > 0 {
			n := min(left, len(block))
			_, _ = cw.Write(block[:n])
			sent.Write(block[:n])
			left -= n
		}
		_ = cw.Close()
		_ = pw.Close()
	}()
	got := sha256.New()
	n, err := io.Copy(got, NewChunkReader(bufio.NewReader(pr)))
	if err != nil || n != size {
		t.Fatalf("n = %d, err = %v", n, err)
	}
	if !bytes.Equal(got.Sum(nil), sent.Sum(nil)) {
		t.Fatal("el contenido no coincide")
	}
}

func TestChunkCortado(t *testing.T) {
	var buf bytes.Buffer
	cw := NewChunkWriter(&buf)
	_, _ = cw.Write([]byte("incompleto"))
	data := buf.Bytes()[:buf.Len()-3]
	if _, err := io.ReadAll(NewChunkReader(bytes.NewReader(data))); !errors.Is(err, ErrTransport) {
		t.Fatalf("corte a mitad de un trozo: %v", err)
	}
	if _, err := io.ReadAll(NewChunkReader(bytes.NewReader(buf.Bytes()))); !errors.Is(err, ErrTransport) {
		t.Fatalf("sin trozo final: %v", err)
	}
	if _, err := io.ReadAll(NewChunkReader(bytes.NewReader([]byte{0xff, 0, 0, 1}))); !errors.Is(err, ErrProtocol) {
		t.Fatalf("trozo enorme: %v", err)
	}
}

// fakeTransferRunner arranca un "ssh" en memoria: la salida es noise, la
// marca y out, y la entrada queda en in.
type fakeTransferRunner struct {
	args  []string
	noise string
	out   []byte
	in    bytes.Buffer
	code  int
}

func (f *fakeTransferRunner) Run(context.Context, []string, io.Reader) (Result, error) {
	return Result{}, errors.New("no se usa")
}

func (f *fakeTransferRunner) Start(_ context.Context, args []string) (Proc, error) {
	f.args = args
	return &fakeTransferProc{f: f, out: bytes.NewReader(append([]byte(f.noise+Marker), f.out...))}, nil
}

type fakeTransferProc struct {
	f   *fakeTransferRunner
	out io.Reader
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

func (p *fakeTransferProc) Stdin() io.WriteCloser { return nopWriteCloser{&p.f.in} }
func (p *fakeTransferProc) Stdout() io.Reader     { return p.out }
func (p *fakeTransferProc) Wait() (int, error)    { return p.f.code, nil }
func (p *fakeTransferProc) Stderr() string        { return "ssh: connection reset" }
func (p *fakeTransferProc) Terminate()            {}
func (p *fakeTransferProc) Kill()                 {}

// Output descarta el ruido de la shell de login y lo que sigue a la marca
// queda en el mismo lector.
func TestTransferOutputConRuido(t *testing.T) {
	var payload bytes.Buffer
	if err := WriteFrame(&payload, map[string]int{"size": 4}); err != nil {
		t.Fatal(err)
	}
	cw := NewChunkWriter(&payload)
	_, _ = cw.Write([]byte("DATA"))
	_ = cw.Close()
	r := &fakeTransferRunner{noise: "Bienvenido a srv\nÚltimo acceso: ayer\n", out: payload.Bytes()}
	tr, err := StartTransfer(context.Background(), r, "srv", "/c/yoby", "__target-receive", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Stdin().Write([]byte("pedido")); err != nil {
		t.Fatal(err)
	}
	br, err := tr.Output()
	if err != nil {
		t.Fatal(err)
	}
	frame, err := ReadFrame(br)
	if err != nil || string(frame) != `{"size":4}` {
		t.Fatalf("frame = %q, err = %v", frame, err)
	}
	data, err := io.ReadAll(NewChunkReader(br))
	if err != nil || string(data) != "DATA" {
		t.Fatalf("data = %q, err = %v", data, err)
	}
	if code, err := tr.Finish(); err != nil || code != 0 {
		t.Fatalf("code = %d, err = %v", code, err)
	}
	if r.in.String() != "pedido" {
		t.Fatalf("entrada = %q", r.in.String())
	}
	if e := tr.SSHFailed(errors.New("x")); !errors.Is(e, ErrSSHFailed) || e.Diagnostic == "" {
		t.Fatalf("SSHFailed = %#v", e)
	}
}
