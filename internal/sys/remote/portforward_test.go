package remote

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestPortForwardArgs(t *testing.T) {
	got := PortForwardArgs("-oProxyCommand=algo", []PortForward{
		{Local: 5174, Host: netip.MustParseAddr("172.23.0.2"), Port: 5173},
		{Local: 8000, Host: netip.MustParseAddr("172.23.0.2"), Port: 8000},
		{Local: 9000, Host: netip.MustParseAddr("fd00::2"), Port: 9000},
	})
	want := []string{"-N", "-a",
		"-o", "ControlPath=none",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "ServerAliveInterval=15",
		"-o", "ServerAliveCountMax=3",
		"-L", "127.0.0.1:5174:172.23.0.2:5173",
		"-L", "127.0.0.1:8000:172.23.0.2:8000",
		"-L", "127.0.0.1:9000:[fd00::2]:9000",
		// El alias va al final, después de --: nunca se lee como opción.
		"--", "-oProxyCommand=algo"}
	if !slices.Equal(got, want) {
		t.Fatalf("argumentos:\n got  %q\n want %q", got, want)
	}
}

func TestStartPortForwardFailure(t *testing.T) {
	r := &scriptRunner{script: "echo 'bind [127.0.0.1]:5173: Address already in use' >&2; exit 255"}
	f, err := StartPortForward(r, "srv", []PortForward{{Local: 5173, Host: netip.MustParseAddr("172.23.0.2"), Port: 5173}})
	if err != nil {
		t.Fatal(err)
	}
	waitDone(t, f)
	if !slices.Contains(r.args, "127.0.0.1:5173:172.23.0.2:5173") {
		t.Fatalf("argumentos: %q", r.args)
	}
	fail := f.Failure()
	var e *Error
	if !errors.As(fail, &e) || e.Kind != ErrSSHFailed || !strings.Contains(e.Message, "reenvío de puertos") ||
		!strings.Contains(e.Message, "255") || !strings.Contains(e.Diagnostic, "Address already in use") {
		t.Fatalf("Failure = %#v", fail)
	}
}

func TestStartPortForwardClose(t *testing.T) {
	r := &scriptRunner{script: "sleep 30"}
	f, err := StartPortForward(r, "srv", nil)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if f.Failure() != nil {
		t.Fatalf("cerrado por Close no es un fallo: %v", f.Failure())
	}
}
