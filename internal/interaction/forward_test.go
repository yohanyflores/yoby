package interaction

import (
	"errors"
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

func TestParsePortSpec(t *testing.T) {
	ok := map[string]PortSpec{
		"5173":       {Port: 5173},
		"1":          {Port: 1},
		"65535":      {Port: 65535},
		"5173:15173": {Port: 5173, Local: 15173, LocalGiven: true},
		"80:8080":    {Port: 80, Local: 8080, LocalGiven: true},
		// Un servicio (ADR-0049); su nombre empieza con una letra.
		"postgres:5432":      {Service: "postgres", Port: 5432},
		"mi-pg-2:5432:15432": {Service: "mi-pg-2", Port: 5432, Local: 15432, LocalGiven: true},
	}
	for in, want := range ok {
		got, err := ParsePortSpec(in)
		if err != nil || got != want {
			t.Errorf("ParsePortSpec(%q) = %+v, %v; quería %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"0", "70000", "65536", "abc", "", "5173:", ":5173", "5173:0", "5173:abc", "+80", "-1", " 80", "80 ", "5173:1:2", "000080",
		"postgres", "postgres:", "postgres:x", "postgres:5432:", "postgres:0", "Postgres:5432", "mi_pg:5432", "-pg:5432", "pg-:5432"} {
		if _, err := ParsePortSpec(in); !errors.Is(err, ErrInvalidPort) {
			t.Errorf("ParsePortSpec(%q) = %v; quería ErrInvalidPort", in, err)
		}
	}
}

// freeSet es una prueba de puertos que da libre todo lo que no está en busy
// y recuerda lo que tomó.
type freeSet struct {
	busy  map[uint16]bool
	taken []uint16
}

func (f *freeSet) try(p uint16) bool {
	if f.busy[p] {
		return false
	}
	f.busy[p] = true
	f.taken = append(f.taken, p)
	return true
}

func newFreeSet(busy ...uint16) *freeSet {
	f := &freeSet{busy: map[uint16]bool{}}
	for _, p := range busy {
		f.busy[p] = true
	}
	return f
}

func specs(t *testing.T, args ...string) []PortSpec {
	t.Helper()
	var out []PortSpec
	for _, a := range args {
		s, err := ParsePortSpec(a)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func TestChooseLocalPorts(t *testing.T) {
	cases := []struct {
		name string
		args []string
		busy []uint16
		want []uint16
	}{
		{"el mismo", []string{"5173"}, nil, []uint16{5173}},
		{"el siguiente libre", []string{"5173"}, []uint16{5173}, []uint16{5174}},
		{"salta varios ocupados", []string{"5173"}, []uint16{5173, 5174, 5175}, []uint16{5176}},
		{"privilegiado", []string{"80"}, nil, []uint16{1024}},
		{"privilegiado con 1024 ocupado", []string{"80"}, []uint16{1024}, []uint16{1025}},
		{"alto libre", []string{"50000"}, nil, []uint16{50000}},
		{"indicado antes que automático", []string{"5173", "8000:5174"}, []uint16{5173}, []uint16{5175, 5174}},
		{"indicado antes, otro orden", []string{"8000:5174", "5173"}, []uint16{5173}, []uint16{5174, 5175}},
		{"dos automáticos no chocan", []string{"5173", "5173"}, nil, []uint16{5173, 5174}},
		{"automático salta uno indicado", []string{"5173", "8000:5173"}, nil, []uint16{5174, 5173}},
		{"indicado privilegiado", []string{"8000:80"}, nil, []uint16{80}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ChooseLocalPorts(specs(t, c.args...), newFreeSet(c.busy...).try)
			if err != nil || !reflect.DeepEqual(got, c.want) {
				t.Fatalf("= %v, %v; quería %v", got, err, c.want)
			}
		})
	}

	t.Run("alto ocupado sin lugar", func(t *testing.T) {
		_, err := ChooseLocalPorts(specs(t, "50000"), newFreeSet(50000).try)
		var e *NoFreePortError
		if !errors.As(err, &e) || e.Port != 50000 {
			t.Fatalf("= %v; quería NoFreePortError del 50000", err)
		}
	})
	t.Run("el último del rango", func(t *testing.T) {
		got, err := ChooseLocalPorts(specs(t, "49150"), newFreeSet(49150).try)
		if err != nil || got[0] != 49151 {
			t.Fatalf("= %v, %v", got, err)
		}
		if _, err := ChooseLocalPorts(specs(t, "49151"), newFreeSet(49151).try); err == nil {
			t.Fatal("49151 ocupado debería fallar: no hay lugar arriba")
		}
	})
	t.Run("indicado y ocupado", func(t *testing.T) {
		f := newFreeSet(15173)
		_, err := ChooseLocalPorts(specs(t, "5173:15173"), f.try)
		var e *PortBusyError
		if !errors.As(err, &e) || e.Local != 15173 {
			t.Fatalf("= %v; quería PortBusyError del 15173", err)
		}
	})
	t.Run("indicado dos veces", func(t *testing.T) {
		_, err := ChooseLocalPorts(specs(t, "5173:6000", "8000:6000"), newFreeSet().try)
		var e *PortBusyError
		if !errors.As(err, &e) || e.Local != 6000 {
			t.Fatalf("= %v; quería PortBusyError del 6000", err)
		}
	})
	t.Run("indicado ocupado antes de probar automáticos", func(t *testing.T) {
		f := newFreeSet(6000)
		_, _ = ChooseLocalPorts(specs(t, "5173", "8000:6000"), f.try)
		if len(f.taken) != 0 {
			t.Fatalf("tomó %v antes de fallar por el indicado", f.taken)
		}
	})
}

// Muestras reales tomadas en la tarea 1.2 (imagen de experiencia, compose).
const sampleTCP = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0200007F:2328 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 77799848 1 0000000000000000 100 0 0 10 0
   1: 00000000:1F40 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 77798860 1 0000000000000000 100 0 0 10 0
   2: 0B00007F:9AC7 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 77800558 1 0000000000000000 100 0 0 10 0
   3: 0100007F:1435 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 77801690 1 0000000000000000 100 0 0 10 0
   4: 020017AC:1435 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 77808967 1 0000000000000000 100 0 0 10 0
   5: 0100007F:1435 0100007F:C350 01 00000000:00000000 00:00000000 00000000  1000        0 77808999 1 0000000000000000 20 4 30 10 -1
`

const sampleTCP6 = `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:1B58 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 77800673 1 0000000000000000 100 0 0 10 0
   1: 00000000000000000000000000000000:1B59 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 77800674 1 0000000000000000 100 0 0 10 0
   2: 00000000000000000000000001000000:1436 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 77801699 1 0000000000000000 100 0 0 10 0
   3: 0000000000000000FFFF00000100007F:1B5A 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 77805278 1 0000000000000000 100 0 0 10 0
   4: 00000000000000000000000001000000:1436 00000000000000000000000001000000:D431 06 00000000:00000000 03:00000F9F 00000000     0        0 0 3 0000000000000000
`

func addr(s string) netip.Addr { return netip.MustParseAddr(s) }

func TestParseProcNetTCP(t *testing.T) {
	got, err := ParseProcNetTCP(sampleTCP)
	if err != nil {
		t.Fatal(err)
	}
	want := []Listener{
		{addr("127.0.0.2"), 9000},
		{addr("0.0.0.0"), 8000},
		{addr("127.0.0.11"), 39623},
		{addr("127.0.0.1"), 5173},
		{addr("172.23.0.2"), 5173},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tcp = %v; quería %v", got, want)
	}
	got, err = ParseProcNetTCP(sampleTCP6)
	if err != nil {
		t.Fatal(err)
	}
	want = []Listener{
		{addr("::"), 7000},
		{addr("::"), 7001},
		{addr("::1"), 5174},
		{addr("127.0.0.1"), 7002},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tcp6 = %v; quería %v", got, want)
	}
	if _, err := ParseProcNetTCP("   0: XYZ:1435 00000000:0000 0A\n"); err == nil {
		t.Fatal("una dirección ilegible debería fallar")
	}
	if got, err := ParseProcNetTCP(""); err != nil || len(got) != 0 {
		t.Fatalf("vacío = %v, %v", got, err)
	}
}

const containerIP = "172.23.0.2"

func observation(bridges string) string {
	return "@@yoby tcp\n" + sampleTCP + "@@yoby tcp6\n" + sampleTCP6 + "@@yoby bridges\n" + bridges + "@@yoby socat yes\n"
}

func TestParsePortObservation(t *testing.T) {
	out := observation(
		"45 45 socat TCP-LISTEN:5173,bind=172.23.0.2,fork,reuseaddr TCP:127.0.0.1:5173 \n" +
			"46 45 socat TCP-LISTEN:5173,bind=172.23.0.2,fork,reuseaddr TCP:127.0.0.1:5173 \n" +
			"50 50 socat TCP-LISTEN:5174,bind=172.23.0.2,fork,reuseaddr TCP6:[::1]:5174 \n" +
			"60 60 socat TCP-LISTEN:7,bind=172.23.0.2,fork STDIO \n" +
			"61 61 socat TCP-LISTEN:7,fork TCP:127.0.0.1:7 \n" +
			"70 70 socat TCP6-LISTEN:8,bind=[fd00::2],fork,reuseaddr TCP6:[::1]:8 \n" +
			// socat del usuario, líderes de su grupo, que no son la firma de
			// yoby: bind en loopback, otro destino, otro puerto, otras
			// opciones o un destino que no es loopback.
			"80 80 socat TCP-LISTEN:5173,bind=127.0.0.1,fork,reuseaddr TCP:127.0.0.1:3000 \n" +
			"81 81 socat TCP-LISTEN:5175,bind=172.23.0.2,fork,reuseaddr TCP:127.0.0.1:3000 \n" +
			"82 82 socat TCP-LISTEN:5176,bind=172.23.0.2,fork TCP:127.0.0.1:5176 \n" +
			"83 83 socat TCP-LISTEN:5177,bind=172.23.0.2,fork,reuseaddr TCP:10.0.0.5:5177 \n" +
			"84 84 socat TCP-LISTEN:5178,bind=0.0.0.0,fork,reuseaddr TCP:127.0.0.1:5178 \n")
	obs, err := ParsePortObservation(out)
	if err != nil {
		t.Fatal(err)
	}
	if !obs.Socat {
		t.Fatal("socat debería estar")
	}
	want := []Bridge{
		{PID: 45, Port: 5173, Bind: addr(containerIP), Target: addr("127.0.0.1")},
		{PID: 50, Port: 5174, Bind: addr(containerIP), Target: addr("::1")},
		{PID: 70, Port: 8, Bind: addr("fd00::2"), Target: addr("::1")},
	}
	if !reflect.DeepEqual(obs.Bridges, want) {
		t.Fatalf("puentes = %+v; quería %+v", obs.Bridges, want)
	}
	if len(obs.Listeners) != 9 {
		t.Fatalf("escuchas = %v", obs.Listeners)
	}

	noSocat := strings.Replace(observation(""), "socat yes", "socat no", 1)
	if obs, err := ParsePortObservation(noSocat); err != nil || obs.Socat {
		t.Fatalf("sin socat = %+v, %v", obs, err)
	}
	for _, bad := range []string{"", "algo raro\n", "@@yoby tcp\n" + sampleTCP} {
		if _, err := ParsePortObservation(bad); !errors.Is(err, ErrObservation) {
			t.Errorf("ParsePortObservation(%q) = %v; quería ErrObservation", bad, err)
		}
	}
}

// obsOf arma una observación con estas escuchas y puentes.
func obsOf(listeners []Listener, bridges ...Bridge) PortObservation {
	return PortObservation{Listeners: listeners, Bridges: bridges, Socat: true}
}

func TestScopes(t *testing.T) {
	ip := addr(containerIP)
	obs, err := ParsePortObservation(observation("45 45 socat TCP-LISTEN:5173,bind=172.23.0.2,fork,reuseaddr TCP:127.0.0.1:5173 \n"))
	if err != nil {
		t.Fatal(err)
	}
	got := Scopes(obs, ip)
	want := []PortScope{
		{Port: 5173, Scope: ScopeLocalhost, Target: addr("127.0.0.1")},
		{Port: 5174, Scope: ScopeLocalhost, Target: addr("::1")},
		{Port: 7000, Scope: ScopeAll},
		{Port: 7001, Scope: ScopeAll},
		{Port: 7002, Scope: ScopeLocalhost, Target: addr("127.0.0.1")},
		{Port: 8000, Scope: ScopeAll},
		{Port: 9000, Scope: ScopeOther},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("alcances =\n%+v\nquería\n%+v", got, want)
	}

	cases := []struct {
		name string
		ls   []Listener
		want PortScope
	}{
		{"la IP del contenedor", []Listener{{ip, 3000}}, PortScope{Port: 3000, Scope: ScopeContainer}},
		{"127.0.0.2 es otra dirección", []Listener{{addr("127.0.0.2"), 3000}}, PortScope{Port: 3000, Scope: ScopeOther}},
		{"IP de otra red", []Listener{{addr("10.9.0.4"), 3000}}, PortScope{Port: 3000, Scope: ScopeOther}},
		{"no escucha", nil, PortScope{Port: 3000}},
		{"v4 y v6 de loopback prefiere v4", []Listener{{addr("::1"), 3000}, {addr("127.0.0.1"), 3000}}, PortScope{Port: 3000, Scope: ScopeLocalhost, Target: addr("127.0.0.1")}},
		{"todas gana a loopback", []Listener{{addr("127.0.0.1"), 3000}, {addr("::"), 3000}}, PortScope{Port: 3000, Scope: ScopeAll}},
		{"el DNS de Docker no cuenta", []Listener{{addr("127.0.0.11"), 3000}}, PortScope{Port: 3000}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ScopeOf(obsOf(c.ls), ip, 3000); got != c.want {
				t.Fatalf("= %+v; quería %+v", got, c.want)
			}
		})
	}
	if s := Scopes(obsOf([]Listener{{addr("127.0.0.11"), 39623}}), ip); len(s) != 0 {
		t.Fatalf("el DNS de Docker no se lista: %v", s)
	}
}

func TestPlanBridge(t *testing.T) {
	ip := addr(containerIP)
	v4, v6 := addr("127.0.0.1"), addr("::1")
	bridgeTo := func(pid int, target netip.Addr) Bridge {
		return Bridge{PID: pid, Port: 5173, Bind: ip, Target: target}
	}
	listenBridge := Listener{ip, 5173}

	cases := []struct {
		name string
		obs  PortObservation
		own  int
		want BridgePlan
	}{
		{"arrancar", obsOf([]Listener{{v4, 5173}}), 0, BridgePlan{Start: true, Target: v4}},
		{"arrancar hacia ::1", obsOf([]Listener{{v6, 5173}}), 0, BridgePlan{Start: true, Target: v6}},
		{"conservar el propio", obsOf([]Listener{{v4, 5173}, listenBridge}, bridgeTo(45, v4)), 45, BridgePlan{Keep: 45}},
		{"cambiar de 127.0.0.1 a [::1]", obsOf([]Listener{{v6, 5173}, listenBridge}, bridgeTo(45, v4)), 45, BridgePlan{Stop: []Bridge{bridgeTo(45, v4)}, Start: true, Target: v6}},
		{"quitar si la app ya no escucha", obsOf([]Listener{listenBridge}, bridgeTo(45, v4)), 45, BridgePlan{Stop: []Bridge{bridgeTo(45, v4)}}},
		{"quitar si la app pasa a todas las interfaces", obsOf([]Listener{{addr("0.0.0.0"), 5173}}, bridgeTo(45, v4)), 45, BridgePlan{Stop: []Bridge{bridgeTo(45, v4)}}},
		{"sin puente si escucha en todas", obsOf([]Listener{{addr("::"), 5173}}), 0, BridgePlan{}},
		{"no escucha", obsOf(nil), 0, BridgePlan{}},
		{"otra dirección", obsOf([]Listener{{addr("127.0.0.2"), 5173}}), 0, BridgePlan{}},
		{"el propio murió", obsOf([]Listener{{v4, 5173}}), 45, BridgePlan{Start: true, Target: v4}},
		{"ajeno con el mismo destino no se reutiliza", obsOf([]Listener{{v4, 5173}, listenBridge}, bridgeTo(45, v4)), 0, BridgePlan{Stop: []Bridge{bridgeTo(45, v4)}, Start: true, Target: v4}},
		{"otro puerto no se toca", obsOf([]Listener{{v4, 5173}}, Bridge{PID: 9, Port: 8000, Bind: ip, Target: v4}), 0, BridgePlan{Start: true, Target: v4}},
		{"propio con un bind viejo", obsOf([]Listener{{v4, 5173}}, Bridge{PID: 45, Port: 5173, Bind: addr("172.23.0.9"), Target: v4}), 45, BridgePlan{Stop: []Bridge{{PID: 45, Port: 5173, Bind: addr("172.23.0.9"), Target: v4}}, Start: true, Target: v4}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ps := ScopeOf(c.obs, ip, 5173)
			if got := PlanBridge(ps, c.obs.Bridges, c.own, ip); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("= %+v; quería %+v (alcance %+v)", got, c.want, ps)
			}
		})
	}

	// Al empezar, sin estado previo: un puente huérfano en la IP del
	// contenedor junto a la app en [::1]. Su escucha se descuenta, la app
	// cuenta como solo localhost, el huérfano se detiene y se arranca uno
	// hacia [::1].
	t.Run("huérfano al empezar con la app en [::1]", func(t *testing.T) {
		obs := obsOf([]Listener{listenBridge, {v6, 5173}}, bridgeTo(77, v4))
		ps := ScopeOf(obs, ip, 5173)
		if ps.Scope != ScopeLocalhost || ps.Target != v6 {
			t.Fatalf("alcance = %+v; quería solo localhost hacia ::1", ps)
		}
		want := BridgePlan{Stop: []Bridge{bridgeTo(77, v4)}, Start: true, Target: v6}
		if got := PlanBridge(ps, obs.Bridges, 0, ip); !reflect.DeepEqual(got, want) {
			t.Fatalf("= %+v; quería %+v", got, want)
		}
	})
}

func TestBridgeListening(t *testing.T) {
	ip := addr(containerIP)
	v4 := addr("127.0.0.1")
	b := Bridge{PID: 45, Port: 5173, Bind: ip, Target: v4}
	if !BridgeListening(obsOf([]Listener{{ip, 5173}}, b), b) {
		t.Fatal("el puente arrancado escucha")
	}
	if BridgeListening(obsOf(nil, b), b) {
		t.Fatal("sin escucha no está listo")
	}
	if BridgeListening(obsOf([]Listener{{ip, 5173}}, Bridge{PID: 45, Port: 5173, Bind: ip, Target: addr("::1")}), b) {
		t.Fatal("otro destino no está listo")
	}
	if BridgeListening(obsOf([]Listener{{ip, 5173}}), b) {
		t.Fatal("una escucha sin puente (otro proceso) no está lista")
	}
	// Un puente anterior que no murió sigue escuchando: no confirma el
	// arrancado (otro PID).
	old := Bridge{PID: 101, Port: 5173, Bind: ip, Target: v4}
	if BridgeListening(obsOf([]Listener{{ip, 5173}}, old), Bridge{PID: 999, Port: 5173, Bind: ip, Target: v4}) {
		t.Fatal("el puente viejo no confirma el arrancado")
	}
}

func TestSocatArgs(t *testing.T) {
	ip := addr(containerIP)
	if got, want := SocatArgs(5173, ip, addr("127.0.0.1")), []string{"socat", "TCP-LISTEN:5173,bind=172.23.0.2,fork,reuseaddr", "TCP:127.0.0.1:5173"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("= %q", got)
	}
	if got, want := SocatArgs(5174, ip, addr("::1")), []string{"socat", "TCP-LISTEN:5174,bind=172.23.0.2,fork,reuseaddr", "TCP6:[::1]:5174"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("= %q", got)
	}
	if got := SocatArgs(8, addr("fd00::2"), addr("::1")); got[1] != "TCP6-LISTEN:8,bind=[fd00::2],fork,reuseaddr" {
		t.Fatalf("= %q", got)
	}
	// Lo que se arranca se reconoce como puente, con su destino.
	for _, target := range []netip.Addr{addr("127.0.0.1"), addr("::1")} {
		args := SocatArgs(5173, ip, target)
		b, ok := parseBridge(9, args)
		if !ok || b != (Bridge{PID: 9, Port: 5173, Bind: ip, Target: target}) {
			t.Fatalf("parseBridge(%q) = %+v, %v", args, b, ok)
		}
	}

	start := StartBridgeArgs(5173, ip, addr("127.0.0.1"))
	if start[0] != "sh" || start[1] != "-c" || start[3] != "sh" || !reflect.DeepEqual(start[4:], SocatArgs(5173, ip, addr("127.0.0.1"))) {
		t.Fatalf("StartBridgeArgs = %q", start)
	}
	if !strings.Contains(start[2], `setsid "$@"`) || strings.Contains(start[2], "5173") {
		t.Fatalf("el guion de arranque debe recibir los datos como posicionales: %q", start[2])
	}
	stop := StopBridgesArgs([]Bridge{{PID: 45, Port: 5173, Bind: ip, Target: addr("127.0.0.1")}, {PID: 50, Port: 5174, Bind: ip, Target: addr("::1")}})
	if !reflect.DeepEqual(stop[3:], []string{"sh",
		"45", "socat TCP-LISTEN:5173,bind=172.23.0.2,fork,reuseaddr TCP:127.0.0.1:5173",
		"50", "socat TCP-LISTEN:5174,bind=172.23.0.2,fork,reuseaddr TCP6:[::1]:5174"}) {
		t.Fatalf("StopBridgesArgs = %q", stop)
	}
	if !strings.Contains(stop[2], `kill -TERM -"$p"`) || strings.Contains(stop[2], "-- -") {
		t.Fatalf("la detención debe usar kill -TERM -<pgid>, que funciona en dash: %q", stop[2])
	}
}
