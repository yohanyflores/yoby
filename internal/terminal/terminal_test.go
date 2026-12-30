package terminal

import (
	"errors"
	"maps"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/plan"
)

func mustID(t *testing.T, raw string) catalog.ID {
	t.Helper()
	id, err := catalog.ParseID(raw)
	if err != nil {
		t.Fatalf("ParseID(%q): %v", raw, err)
	}
	return id
}

func TestChoose(t *testing.T) {
	t.Run("terminal declarada e instalada (ghostty con ambas instaladas)", func(t *testing.T) {
		got, err := Choose(config.TerminalGhostty, Installed{
			KittyPath:   "/fake/kitty",
			GhosttyPath: "/fake/ghostty",
		})
		if err != nil {
			t.Fatalf("Choose falló: %v", err)
		}
		if got.Name != config.TerminalGhostty || got.BinaryPath != "/fake/ghostty" {
			t.Fatalf("Choice = %+v, esperaba ghostty", got)
		}
	})

	t.Run("terminal declarada sin instalar da NotFoundError", func(t *testing.T) {
		_, err := Choose(config.TerminalKitty, Installed{GhosttyPath: "/fake/ghostty"})
		if err == nil {
			t.Fatal("esperaba error cuando la terminal declarada no está instalada")
		}
		var nf *NotFoundError
		if !errors.As(err, &nf) || nf.Terminal != config.TerminalKitty {
			t.Fatalf("esperaba *NotFoundError(kitty), obtuvo %T: %v", err, err)
		}
		if !strings.Contains(err.Error(), "kitty") {
			t.Errorf("el mensaje %q debe mencionar kitty", err.Error())
		}
	})

	t.Run("sin declarar y solo una instalada usa esa", func(t *testing.T) {
		gotK, err := Choose("", Installed{KittyPath: "/fake/kitty"})
		if err != nil || gotK.Name != config.TerminalKitty {
			t.Fatalf("solo kitty: got=%+v err=%v", gotK, err)
		}
		gotG, err := Choose("", Installed{GhosttyPath: "/fake/ghostty"})
		if err != nil || gotG.Name != config.TerminalGhostty {
			t.Fatalf("solo ghostty: got=%+v err=%v", gotG, err)
		}
	})

	t.Run("sin declarar y ambas instaladas da NotConfiguredError sugiriendo local.toml", func(t *testing.T) {
		_, err := Choose("", Installed{KittyPath: "/fake/kitty", GhosttyPath: "/fake/ghostty"})
		if err == nil {
			t.Fatal("esperaba error cuando ambas terminales están instaladas")
		}
		var nc *NotConfiguredError
		if !errors.As(err, &nc) || !nc.BothInstalled {
			t.Fatalf("esperaba *NotConfiguredError{BothInstalled:true}, obtuvo %#v", err)
		}
		for _, want := range []string{"kitty", "ghostty", "local.toml"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("mensaje %q debe sugerir %q", err.Error(), want)
			}
		}
	})

	t.Run("sin declarar y ninguna instalada da NotConfiguredError", func(t *testing.T) {
		_, err := Choose("", Installed{})
		if err == nil {
			t.Fatal("esperaba error cuando no hay ninguna terminal instalada")
		}
		var nc *NotConfiguredError
		if !errors.As(err, &nc) || nc.BothInstalled {
			t.Fatalf("esperaba *NotConfiguredError{BothInstalled:false}, obtuvo %#v", err)
		}
	})
}

func TestWindowIdentityAndPlanLaunch(t *testing.T) {
	t.Run("identidad de la ventana para kitty y ghostty", func(t *testing.T) {
		wsID := mustID(t, "api-fix")
		if got := WindowClass(wsID); got != "dev.yoby.ws-api-fix" {
			t.Errorf("WindowClass = %q, esperaba dev.yoby.ws-api-fix", got)
		}
		if got := WindowTitle(wsID); got != "yoby · api-fix" {
			t.Errorf("WindowTitle = %q, esperaba 'yoby · api-fix'", got)
		}

		pKitty := PlanLaunch(Choice{Name: config.TerminalKitty, BinaryPath: "/fake/kitty"}, wsID, "/abs/yoby", nil, "")
		if len(pKitty.Steps) != 1 {
			t.Fatalf("esperaba 1 paso, obtuvo %d", len(pKitty.Steps))
		}
		stepK, ok := pKitty.Steps[0].(plan.TerminalLaunchStep)
		if !ok {
			t.Fatalf("esperaba TerminalLaunchStep, obtuvo %T", pKitty.Steps[0])
		}
		// La clase y el título van en la sesión, no en la línea: así no los
		// heredan las ventanas nuevas del mismo kitty (ADR-0041).
		wantArgsK := []string{"--session", "-",
			"-o", "clipboard_control=write-clipboard write-primary",
			"-o", "map ctrl+alt+v launch --type=background '/abs/yoby' send --notify"}
		wantSessionK := "os_window_class dev.yoby.ws-api-fix\nos_window_title yoby · api-fix\nlaunch '/abs/yoby' 'attach' 'api-fix'\n"
		if stepK.Binary != "/fake/kitty" || !slices.Equal(stepK.Args, wantArgsK) || stepK.Stdin != wantSessionK || stepK.Env["YOBY_WORKSPACE"] != "api-fix" {
			t.Fatalf("paso kitty inesperado: %+v", stepK)
		}

		pGhostty := PlanLaunch(Choice{Name: config.TerminalGhostty, BinaryPath: "/fake/ghostty"}, wsID, "/abs/yoby", nil, "")
		stepG := pGhostty.Steps[0].(plan.TerminalLaunchStep)
		wantArgsG := []string{"--class=dev.yoby.ws-api-fix", "--title=yoby · api-fix",
			"--clipboard-write=allow", "--clipboard-read=deny", "-e", "/abs/yoby", "attach", "api-fix"}
		if stepG.Binary != "/fake/ghostty" || !slices.Equal(stepG.Args, wantArgsG) || stepG.Stdin != "" || stepG.Env["YOBY_WORKSPACE"] != "api-fix" {
			t.Fatalf("paso ghostty inesperado: %+v", stepG)
		}
	})

	// ADR-0035: la ventana que lanza open recibe la marca del traspaso, y los
	// demás argumentos no cambian.
	t.Run("marca del traspaso del agente para kitty y ghostty", func(t *testing.T) {
		wsID := mustID(t, "api-fix")
		const mark = "0123456789abcdef"
		ghostty := Choice{Name: config.TerminalGhostty, BinaryPath: "/fake/ghostty"}
		plain := PlanLaunch(ghostty, wsID, "/abs/yoby", defaultPathKeys(), "").Steps[0].(plan.TerminalLaunchStep)
		marked := PlanLaunch(ghostty, wsID, "/abs/yoby", defaultPathKeys(), mark).Steps[0].(plan.TerminalLaunchStep)
		want := append(slices.Clone(plain.Args), "--agent-handoff", mark)
		if !slices.Equal(marked.Args, want) {
			t.Errorf("ghostty: argumentos = %q\nesperados %q", marked.Args, want)
		}
		if n := len(want); !slices.Equal(want[n-5:n-2], []string{"/abs/yoby", "attach", "api-fix"}) {
			t.Errorf("ghostty: la marca debía ir en el comando attach: %q", want)
		}

		// En kitty, en el comando de la sesión.
		kitty := Choice{Name: config.TerminalKitty, BinaryPath: "/fake/kitty"}
		plain = PlanLaunch(kitty, wsID, "/abs/yoby", defaultPathKeys(), "").Steps[0].(plan.TerminalLaunchStep)
		marked = PlanLaunch(kitty, wsID, "/abs/yoby", defaultPathKeys(), mark).Steps[0].(plan.TerminalLaunchStep)
		if !slices.Equal(marked.Args, plain.Args) {
			t.Errorf("kitty: la marca no debía cambiar los argumentos: %q", marked.Args)
		}
		if wantLine := "launch '/abs/yoby' 'attach' 'api-fix' '--agent-handoff' '" + mark + "'\n"; !strings.HasSuffix(marked.Stdin, wantLine) {
			t.Errorf("kitty: sesión = %q, esperaba que terminara en %q", marked.Stdin, wantLine)
		}
	})

	t.Run("workspace cuyo identificador empieza por un dígito produce un ID GTK válido", func(t *testing.T) {
		wsID := mustID(t, "42-api")
		class := WindowClass(wsID)
		if class != "dev.yoby.ws-42-api" {
			t.Fatalf("WindowClass = %q, esperaba dev.yoby.ws-42-api", class)
		}
		segments := strings.Split(class, ".")
		if len(segments) < 2 {
			t.Fatalf("el ID GTK %q debe tener al menos un punto", class)
		}
		for _, seg := range segments {
			if seg == "" || (seg[0] >= '0' && seg[0] <= '9') {
				t.Errorf("segmento GTK inválido %q en %q", seg, class)
			}
		}
	})

	t.Run("identidad gráfica de una lane para kitty y ghostty", func(t *testing.T) {
		wsID := mustID(t, "api-fix")
		laneID := mustID(t, "fix-login")
		if got := LaneWindowTitle(wsID, laneID); got != "yoby · api-fix · fix-login" {
			t.Errorf("LaneWindowTitle = %q", got)
		}

		pKitty := PlanLaneLaunch(Choice{Name: config.TerminalKitty, BinaryPath: "/fake/kitty"}, wsID, laneID, "/abs/yoby")
		stepK := pKitty.Steps[0].(plan.TerminalLaunchStep)
		wantArgsK := []string{"--session", "-",
			"-o", "clipboard_control=write-clipboard write-primary",
			"-o", "map ctrl+alt+v launch --type=background '/abs/yoby' send --notify"}
		wantSessionK := "os_window_class dev.yoby.ws-api-fix\nos_window_title yoby · api-fix · fix-login\nlaunch '/abs/yoby' 'attach' 'api-fix' '--lane' 'fix-login'\n"
		if stepK.Binary != "/fake/kitty" || !slices.Equal(stepK.Args, wantArgsK) || stepK.Stdin != wantSessionK || stepK.Env["YOBY_WORKSPACE"] != "api-fix" || stepK.Env["YOBY_LANE"] != "fix-login" {
			t.Fatalf("paso kitty lane inesperado: %+v", stepK)
		}

		pGhostty := PlanLaneLaunch(Choice{Name: config.TerminalGhostty, BinaryPath: "/fake/ghostty"}, wsID, laneID, "/abs/yoby")
		stepG := pGhostty.Steps[0].(plan.TerminalLaunchStep)
		wantArgsG := []string{"--class=dev.yoby.ws-api-fix", "--title=yoby · api-fix · fix-login",
			"--clipboard-write=allow", "--clipboard-read=deny", "-e", "/abs/yoby", "attach", "api-fix", "--lane", "fix-login"}
		if stepG.Binary != "/fake/ghostty" || !slices.Equal(stepG.Args, wantArgsG) || stepG.Env["YOBY_WORKSPACE"] != "api-fix" || stepG.Env["YOBY_LANE"] != "fix-login" {
			t.Fatalf("paso ghostty lane inesperado: %+v", stepG)
		}
	})
}

func TestPlanForwardLaunch(t *testing.T) {
	wsID := mustID(t, "api-fix")
	ports := []string{"5173", "8000:8080"}
	if got := ForwardWindowTitle(wsID, ports); got != "yoby · api-fix · reenvío 5173 8000:8080" {
		t.Errorf("ForwardWindowTitle = %q", got)
	}

	stepK := PlanForwardLaunch(Choice{Name: config.TerminalKitty, BinaryPath: "/fake/kitty"}, wsID, ports, "/abs/yoby", false).Steps[0].(plan.TerminalLaunchStep)
	// Sin los atajos de rutas: solo el envío del portapapeles.
	wantArgsK := []string{"--session", "-",
		"-o", "clipboard_control=write-clipboard write-primary",
		"-o", "map ctrl+alt+v launch --type=background '/abs/yoby' send --notify"}
	wantSessionK := "os_window_class dev.yoby.ws-api-fix\nos_window_title yoby · api-fix · reenvío 5173 8000:8080\n" +
		"launch '/abs/yoby' 'forward' '--workspace' 'api-fix' '--keep' '5173' '8000:8080'\n"
	wantEnv := map[string]string{"YOBY_WORKSPACE": "api-fix"}
	if stepK.Binary != "/fake/kitty" || !slices.Equal(stepK.Args, wantArgsK) || stepK.Stdin != wantSessionK || !maps.Equal(stepK.Env, wantEnv) {
		t.Fatalf("paso kitty inesperado: %+v", stepK)
	}

	stepG := PlanForwardLaunch(Choice{Name: config.TerminalGhostty, BinaryPath: "/fake/ghostty"}, wsID, ports, "/abs/yoby", false).Steps[0].(plan.TerminalLaunchStep)
	wantArgsG := []string{"--class=dev.yoby.ws-api-fix", "--title=yoby · api-fix · reenvío 5173 8000:8080",
		"--clipboard-write=allow", "--clipboard-read=deny", "-e", "/abs/yoby", "forward", "--workspace", "api-fix", "--keep", "5173", "8000:8080"}
	if stepG.Binary != "/fake/ghostty" || !slices.Equal(stepG.Args, wantArgsG) || !maps.Equal(stepG.Env, wantEnv) {
		t.Fatalf("paso ghostty inesperado: %+v", stepG)
	}
}

func TestKittyShortcutQuotesThePath(t *testing.T) {
	wsID := mustID(t, "api-fix")
	p := PlanLaunch(Choice{Name: config.TerminalKitty, BinaryPath: "/fake/kitty"}, wsID, "/home/a b/it's/yoby", nil, "")
	step := p.Steps[0].(plan.TerminalLaunchStep)
	want := `map ctrl+alt+v launch --type=background '/home/a b/it'"'"'s/yoby' send --notify`
	if !slices.Contains(step.Args, want) {
		t.Fatalf("args = %q, esperaba %q", step.Args, want)
	}
	// Y en el comando de la sesión.
	if wantLine := `launch '/home/a b/it'"'"'s/yoby' 'attach' 'api-fix'`; !strings.Contains(step.Stdin, wantLine) {
		t.Fatalf("sesión = %q, esperaba %q", step.Stdin, wantLine)
	}
}

func TestParseWindow(t *testing.T) {
	cases := []struct {
		class, title  string
		ws            string
		secondary, ok bool
	}{
		{"dev.yoby.ws-api-fix", "yoby · api-fix", "api-fix", false, true},
		{"dev.yoby.ws-api-fix", "yoby · api-fix · ui", "api-fix", true, true},
		// Un programa del workspace puede cambiar el título: sin el título
		// principal se trata como lane (las rutas van al portapapeles).
		{"dev.yoby.ws-api-fix", "vim", "api-fix", true, true},
		// La ventana de un reenvío es secundaria.
		{"dev.yoby.ws-api-fix", "yoby · api-fix · reenvío 5173", "api-fix", true, true},
		{"kitty", "yoby · api-fix", "", false, false},
		{"dev.yoby.ws-", "x", "", false, false},
		{"dev.yoby.ws-API", "x", "", false, false},
	}
	for _, c := range cases {
		ws, secondary, ok := ParseWindow(c.class, c.title)
		if ok != c.ok || (ok && (ws.String() != c.ws || secondary != c.secondary)) {
			t.Errorf("ParseWindow(%q, %q) = %v, %v, %v", c.class, c.title, ws, secondary, ok)
		}
	}
}

// defaultPathKeys son los atajos por defecto, resueltos.
func defaultPathKeys() map[config.KeyAction]config.KittyKey {
	var i config.Interaction
	out := map[config.KeyAction]config.KittyKey{}
	for _, a := range config.KeyActions {
		out[a] = i.Key(a)
	}
	return out
}

// mapLines devuelve las líneas `map …` de los atajos de rutas (sin ctrl+alt+v).
func mapLines(args []string) []string {
	var out []string
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-o" && strings.HasPrefix(args[i+1], "map ") && !strings.HasPrefix(args[i+1], "map ctrl+alt+v ") {
			out = append(out, args[i+1])
		}
	}
	return out
}

// shellSplit parte una línea como lo hace kitty (shlex, POSIX): comillas
// simples literales, dobles con escapes de \, y \ fuera de comillas.
func shellSplit(t *testing.T, line string) []string {
	t.Helper()
	var out []string
	var cur strings.Builder
	inWord := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == ' ' || c == '\t':
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		case c == '\'':
			j := strings.IndexByte(line[i+1:], '\'')
			if j < 0 {
				t.Fatalf("comilla simple sin cerrar: %q", line)
			}
			cur.WriteString(line[i+1 : i+1+j])
			i += j + 1
			inWord = true
		case c == '"':
			i++
			for ; i < len(line) && line[i] != '"'; i++ {
				if line[i] == '\\' && i+1 < len(line) {
					i++
				}
				cur.WriteByte(line[i])
			}
			inWord = true
		case c == '\\' && i+1 < len(line):
			i++
			cur.WriteByte(line[i])
			inWord = true
		default:
			cur.WriteByte(c)
			inWord = true
		}
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out
}

func TestHintsRegex(t *testing.T) {
	re := regexp.MustCompile(HintsRegex)
	line := "Edité internal/x.go:12 y generé /workspace/out.png, además de ./a.txt y README.md. Fin."
	got := re.FindAllString(line, -1)
	want := []string{"internal/x.go:12", "/workspace/out.png", "./a.txt", "README.md"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, se esperaba %q", got, want)
	}
	for _, s := range []string{"x.go:12:3", "out/herramienta", "~/notas.txt"} {
		if m := re.FindString("ver " + s + " ahora"); m != s {
			t.Errorf("%q: encontró %q", s, m)
		}
	}
	for _, bad := range []string{"$(id)", "a b", "'x'"} {
		for _, m := range re.FindAllString(bad, -1) {
			if strings.ContainsAny(m, "$ '\"") {
				t.Errorf("%q: el match %q tiene caracteres inseguros", bad, m)
			}
		}
	}
}

func TestKittyPathKeys(t *testing.T) {
	wsID := mustID(t, "api-fix")
	launch := func(yoby string, keys map[config.KeyAction]config.KittyKey) []string {
		p := PlanLaunch(Choice{Name: config.TerminalKitty, BinaryPath: "/fake/kitty"}, wsID, yoby, keys, "")
		return p.Steps[0].(plan.TerminalLaunchStep).Args
	}

	t.Run("las diez por defecto", func(t *testing.T) {
		args := launch("/usr/local/bin/yoby", defaultPathKeys())
		lines := mapLines(args)
		if len(lines) != 10 {
			t.Fatalf("%d líneas: %q", len(lines), lines)
		}
		hints := "kitten hints --type=regex --regex " + kittyQuote(HintsRegex) + " --program "
		want := map[string]string{
			"ctrl+alt+o":       hints + "'launch --type=background /usr/local/bin/yoby view --notify --'",
			"ctrl+alt+f":       hints + "'launch --type=background /usr/local/bin/yoby view --in floating --notify --'",
			"ctrl+alt+right":   hints + "'launch --type=background /usr/local/bin/yoby view --in right --notify --'",
			"ctrl+alt+down":    hints + "'launch --type=background /usr/local/bin/yoby view --in down --notify --'",
			"ctrl+alt+t":       hints + "'launch --type=background /usr/local/bin/yoby view --in tab --notify --'",
			"ctrl+alt+d":       hints + "'launch --type=background /usr/local/bin/yoby receive --from-pane --downloads --open --notify --'",
			"ctrl+alt+c":       hints + "'launch --type=background /usr/local/bin/yoby receive --from-pane --downloads --clipboard --notify --'",
			"ctrl+alt+shift+o": "launch --type=background /usr/local/bin/yoby view --from-clipboard --notify",
			"ctrl+alt+shift+d": "launch --type=background /usr/local/bin/yoby receive --from-clipboard --downloads --open --notify",
			"ctrl+alt+shift+c": "launch --type=background /usr/local/bin/yoby receive --from-clipboard --downloads --clipboard --notify",
		}
		for _, l := range lines {
			rest := strings.TrimPrefix(l, "map ")
			key, action, _ := strings.Cut(rest, " ")
			if want[key] != action {
				t.Errorf("%s:\n got  %s\n want %s", key, action, want[key])
			}
		}
		// El resto de la ventana sigue igual: ctrl+alt+v, y el comando en la
		// sesión (ADR-0041).
		if !slices.Contains(args, "map ctrl+alt+v launch --type=background '/usr/local/bin/yoby' send --notify") ||
			!slices.Equal(args[:2], []string{"--session", "-"}) {
			t.Fatalf("args %q", args)
		}
	})

	t.Run("atajo cambiado y desactivado", func(t *testing.T) {
		keys := defaultPathKeys()
		keys[config.KeyView] = "ctrl+alt+e"
		keys[config.KeyViewTab] = ""
		lines := mapLines(launch("/usr/bin/yoby", keys))
		joined := strings.Join(lines, "\n")
		if len(lines) != 9 || !strings.Contains(joined, "map ctrl+alt+e kitten hints") ||
			strings.Contains(joined, "map ctrl+alt+o ") || strings.Contains(joined, "--in tab") {
			t.Fatalf("líneas: %q", lines)
		}
	})

	t.Run("binario inseguro: sin atajos de rutas", func(t *testing.T) {
		for _, yoby := range []string{"/home/ana/mis bin/yoby", "/home/it's/yoby", "/home/$USER/yoby", `/home/a"b/yoby`} {
			args := launch(yoby, defaultPathKeys())
			if lines := mapLines(args); len(lines) != 0 {
				t.Fatalf("%q: %q", yoby, lines)
			}
			if !slices.Contains(args, "map ctrl+alt+v launch --type=background "+kittyQuote(yoby)+" send --notify") {
				t.Fatalf("%q: cambió el resto de la ventana: %q", yoby, args)
			}
		}
	})

	t.Run("argv tras las dos lecturas de kitty", func(t *testing.T) {
		lines := mapLines(launch("/opt/yoby-1.2/bin/yoby", defaultPathKeys()))
		var line string
		for _, l := range lines {
			if strings.HasPrefix(l, "map ctrl+alt+d ") {
				line = l
			}
		}
		words := shellSplit(t, strings.TrimPrefix(line, "map "))
		if !slices.Equal(words[:5], []string{"ctrl+alt+d", "kitten", "hints", "--type=regex", "--regex"}) || words[5] != HintsRegex || words[6] != "--program" || len(words) != 8 {
			t.Fatalf("primera lectura: %q", words)
		}
		// kitty agrega la ruta elegida como último argumento del programa.
		argv := append(shellSplit(t, words[7]), "-x/a b.png")
		want := []string{"launch", "--type=background", "/opt/yoby-1.2/bin/yoby", "receive", "--from-pane", "--downloads", "--open", "--notify", "--", "-x/a b.png"}
		if !slices.Equal(argv, want) {
			t.Fatalf("argv %q", argv)
		}
	})

	t.Run("ghostty no recibe atajos de rutas", func(t *testing.T) {
		p := PlanLaunch(Choice{Name: config.TerminalGhostty, BinaryPath: "/fake/ghostty"}, wsID, "/usr/bin/yoby", defaultPathKeys(), "")
		for _, a := range p.Steps[0].(plan.TerminalLaunchStep).Args {
			if strings.Contains(a, "map ") || strings.Contains(a, "hints") {
				t.Fatalf("ghostty con atajos: %q", a)
			}
		}
	})
}

func TestMainWindow(t *testing.T) {
	mig := mustID(t, "mig")
	windows := []Window{
		{Address: "0x1", Class: "dev.yoby.ws-mig-remoto", Title: "yoby · mig-remoto", FocusHistoryID: 0},
		{Address: "0x2", Class: "dev.yoby.ws-mig", Title: "yoby · mig · fix", FocusHistoryID: 1},
		{Address: "0x3", Class: "dev.yobydev.project.mig", Title: "yoby · mig", FocusHistoryID: 2},
		{Address: "0x4", Class: "kitty", Title: "yoby · mig", FocusHistoryID: 3},
		{Address: "0x8", Class: "dev.yoby.ws-mig", Title: "yoby · mig · reenvío 5173", FocusHistoryID: 0},
	}
	t.Run("solo de lane, de reenvío, de otro workspace o de otro programa", func(t *testing.T) {
		if w, ok := MainWindow(mig, windows); ok {
			t.Fatalf("no debería encontrar ventana, encontró %+v", w)
		}
	})
	t.Run("la usada más recientemente", func(t *testing.T) {
		all := append(slices.Clone(windows),
			Window{Address: "0x5", Class: "dev.yoby.ws-mig", Title: "yoby · mig", FocusHistoryID: 7},
			Window{Address: "0x6", Class: "dev.yoby.ws-mig", Title: "yoby · mig", FocusHistoryID: 4},
			Window{Address: "0x7", Class: "dev.yoby.ws-mig", Title: "yoby · mig", FocusHistoryID: 9},
		)
		w, ok := MainWindow(mig, all)
		if !ok || w.Address != "0x6" {
			t.Fatalf("MainWindow = %+v, %v; esperaba 0x6", w, ok)
		}
		p := PlanFocus(w)
		if len(p.Steps) != 1 || p.Steps[0] != (plan.WindowFocusStep{Address: "0x6"}) {
			t.Fatalf("PlanFocus = %#v", p.Steps)
		}
	})
}

func TestPlanDesktopEntry(t *testing.T) {
	ws := mustID(t, "api-fix")
	p, err := PlanDesktopEntry(ws, "<svg/>", "/home/ana/.local/bin/yoby", "/home/ana/.local/share")
	if err != nil {
		t.Fatal(err)
	}
	want := []plan.Step{
		plan.RemoveStep{Path: "/home/ana/.local/share/yoby/icons/dev.yoby.ws-api-fix.svg"},
		plan.RemoveStep{Path: "/home/ana/.local/share/yoby/icons/dev.yoby.ws-api-fix", Recursive: true},
		plan.MkdirStep{Path: "/home/ana/.local/share/yoby/icons", Perm: 0o755},
		plan.MkdirStep{Path: "/home/ana/.local/share/yoby/icons/dev.yoby.ws-api-fix", Perm: 0o755},
		plan.WriteFileStep{Path: "/home/ana/.local/share/yoby/icons/dev.yoby.ws-api-fix/d4dc56669143034f.svg", Content: "<svg/>", Perm: 0o644, Atomic: true},
		plan.MkdirStep{Path: "/home/ana/.local/share/applications", Perm: 0o755},
		plan.WriteFileStep{Path: "/home/ana/.local/share/applications/dev.yoby.ws-api-fix.desktop", Perm: 0o644, Atomic: true, Content: "[Desktop Entry]\n" +
			"Type=Application\n" +
			"Name=yoby · api-fix\n" +
			"NoDisplay=true\n" +
			"StartupWMClass=dev.yoby.ws-api-fix\n" +
			"Icon=/home/ana/.local/share/yoby/icons/dev.yoby.ws-api-fix/d4dc56669143034f.svg\n" +
			"Exec=/home/ana/.local/bin/yoby open api-fix\n"},
	}
	if !slices.Equal(p.Steps, want) {
		t.Fatalf("plan:\n%#v", p.Steps)
	}

	t.Run("otro ícono, otra ruta", func(t *testing.T) {
		other, err := PlanDesktopEntry(ws, "<svg id=\"x\"/>", "/home/ana/.local/bin/yoby", "/home/ana/.local/share")
		if err != nil {
			t.Fatal(err)
		}
		a, b := p.Steps[4].(plan.WriteFileStep).Path, other.Steps[4].(plan.WriteFileStep).Path
		if a == b || filepath.Dir(a) != filepath.Dir(b) {
			t.Fatalf("rutas %q y %q", a, b)
		}
	})

	t.Run("binario con una ruta insegura", func(t *testing.T) {
		p, err := PlanDesktopEntry(ws, "<svg/>", "/home/ana/mis bin/yoby", "/d")
		if err != nil {
			t.Fatal(err)
		}
		if c := p.Steps[len(p.Steps)-1].(plan.WriteFileStep).Content; !strings.Contains(c, "\nExec=yoby open api-fix\n") {
			t.Fatalf("Exec:\n%s", c)
		}
	})

	t.Run("carpeta de datos que no sirve", func(t *testing.T) {
		for _, dir := range []string{"", "relativa", "/d\n[Desktop Entry]", `/d\x`, "/d\x7f"} {
			if _, err := PlanDesktopEntry(ws, "<svg/>", "/bin/yoby", dir); err == nil {
				t.Errorf("%q: debería fallar", dir)
			}
			if _, err := PlanRemoveDesktopEntry(ws, dir); err == nil {
				t.Errorf("%q: el retiro debería fallar", dir)
			}
		}
	})

	t.Run("retiro", func(t *testing.T) {
		p, err := PlanRemoveDesktopEntry(ws, "/home/ana/.local/share")
		if err != nil {
			t.Fatal(err)
		}
		want := []plan.Step{
			plan.RemoveStep{Path: "/home/ana/.local/share/applications/dev.yoby.ws-api-fix.desktop"},
			plan.RemoveStep{Path: "/home/ana/.local/share/yoby/icons/dev.yoby.ws-api-fix", Recursive: true},
			plan.RemoveStep{Path: "/home/ana/.local/share/yoby/icons/dev.yoby.ws-api-fix.svg"},
		}
		if !slices.Equal(p.Steps, want) {
			t.Fatalf("plan:\n%#v", p.Steps)
		}
	})
}

// La ventana de kitty abre su control remoto en un socket propio, con el PID
// en el nombre; ghostty no, y sin carpeta tampoco (ADR-0043).
func TestPlanLaunchWithSocket(t *testing.T) {
	wsID := mustID(t, "api-fix")
	kitty := Choice{Name: config.TerminalKitty, BinaryPath: "/fake/kitty"}
	dir := KittySocketDir("/run/user/1000")
	if dir != "/run/user/1000/yoby/kitty" || KittySocketDir("") != "" || KittySocketDir("rel") != "" {
		t.Fatalf("KittySocketDir = %q", dir)
	}
	p := PlanLaunchWithSocket(kitty, wsID, "/abs/yoby", nil, "", dir)
	if len(p.Steps) != 2 {
		t.Fatalf("pasos = %+v", p.Steps)
	}
	if mk := p.Steps[0].(plan.MkdirStep); mk.Path != dir || mk.Perm != 0o700 {
		t.Fatalf("carpeta = %+v", mk)
	}
	step := p.Steps[1].(plan.TerminalLaunchStep)
	want := []string{"--listen-on", "unix:/run/user/1000/yoby/kitty/api-fix-{kitty_pid}.sock", "-o", "allow_remote_control=socket-only"}
	if i := slices.Index(step.Args, "--listen-on"); i < 0 || !slices.Equal(step.Args[i:i+4], want) {
		t.Fatalf("argumentos = %q", step.Args)
	}
	// Sin carpeta, igual que PlanLaunch.
	if got, plain := PlanLaunchWithSocket(kitty, wsID, "/abs/yoby", nil, "", ""), PlanLaunch(kitty, wsID, "/abs/yoby", nil, ""); !reflect.DeepEqual(got, plain) {
		t.Fatalf("sin carpeta = %+v", got)
	}
	// ghostty no tiene control remoto.
	g := PlanLaunchWithSocket(Choice{Name: config.TerminalGhostty, BinaryPath: "/fake/ghostty"}, wsID, "/abs/yoby", nil, "", dir)
	if len(g.Steps) != 1 || slices.Contains(g.Steps[0].(plan.TerminalLaunchStep).Args, "--listen-on") {
		t.Fatalf("ghostty = %+v", g.Steps)
	}
	// Una ruta que no entra en un socket Unix se omite.
	long := "/" + strings.Repeat("x", 90)
	if l := PlanLaunchWithSocket(kitty, wsID, "/abs/yoby", nil, "", long); len(l.Steps) != 1 {
		t.Fatalf("ruta larga = %+v", l.Steps)
	}
}

func TestPlanForwardTab(t *testing.T) {
	wsID := mustID(t, "api-fix")
	p := PlanForwardTab(Choice{Name: config.TerminalKitty, BinaryPath: "/fake/kitty"}, "/run/s.sock", wsID, []string{"5173", "8000:8080"}, "/abs/yoby", false)
	step := p.Steps[0].(plan.KittyTabStep)
	if step.Binary != "/fake/kitty" || step.Socket != "/run/s.sock" || step.Title != "reenvío 5173 8000:8080" || step.Group != "forwards" || step.GroupTitle != "🔌 reenvíos" ||
		!slices.Equal(step.Args, []string{"/abs/yoby", "forward", "--workspace", "api-fix", "--keep", "5173", "8000:8080"}) ||
		!maps.Equal(step.Env, map[string]string{"YOBY_WORKSPACE": "api-fix"}) {
		t.Fatalf("paso = %+v", step)
	}
	// Con el navegador, el reenvío lo abre al quedar listo.
	open := PlanForwardTab(Choice{Name: config.TerminalKitty, BinaryPath: "/fake/kitty"}, "/run/s.sock", wsID, []string{"5173"}, "/abs/yoby", true).Steps[0].(plan.KittyTabStep)
	if !slices.Equal(open.Args, []string{"/abs/yoby", "forward", "--workspace", "api-fix", "--keep", "--open-browser", "5173"}) {
		t.Fatalf("con navegador = %q", open.Args)
	}
	if step.Mark != "5173-8000" || !slices.Equal(step.Keys, []string{"5173", "8000"}) {
		t.Fatalf("marca = %q, %q", step.Mark, step.Keys)
	}
	// El puerto de un servicio, también con guion en el nombre (ADR-0049).
	ports := []string{"mi-pg:5432", "mi-pg:5433:15433"}
	svc := PlanForwardTab(Choice{Name: config.TerminalKitty, BinaryPath: "/fake/kitty"}, "/run/s.sock", wsID, ports, "/abs/yoby", false).Steps[0].(plan.KittyTabStep)
	if svc.Mark != "mi-pg_5432-mi-pg_5433" || !slices.Equal(svc.Keys, []string{"mi-pg_5432", "mi-pg_5433"}) || svc.Title != "reenvío mi-pg:5432 mi-pg:5433:15433" ||
		!slices.Equal(svc.Args[5:], ports) {
		t.Fatalf("servicio = %+v", svc)
	}
	focus := PlanFocusForwardTab(Choice{Name: config.TerminalKitty, BinaryPath: "/fake/kitty"}, "/run/s.sock", []string{"mi-pg:5432"}).Steps[0].(plan.KittyTabStep)
	if !focus.FocusOnly || focus.Mark != "mi-pg_5432" {
		t.Fatalf("enfocar = %+v", focus)
	}
}

// ADR-0046: el worktree, en una pestaña de kitty marcada con su nombre, o en
// una ventana aparte de ghostty que no cuenta como la principal.
func TestPlanWorktreeTabAndLaunch(t *testing.T) {
	wsID, name := mustID(t, "api-fix"), mustID(t, "fix-login")
	tab := PlanWorktreeTab(Choice{Name: config.TerminalKitty, BinaryPath: "/fake/kitty"}, "/run/k.sock", wsID, name, "/abs/yoby").Steps[0].(plan.KittyTabStep)
	want := plan.KittyTabStep{Binary: "/fake/kitty", Socket: "/run/k.sock", Title: "🌿 fix-login", Mark: "fix-login", MarkVar: "yoby_worktree",
		Args: []string{"/abs/yoby", "attach", "api-fix", "--worktree", "fix-login"}, Env: map[string]string{"YOBY_WORKSPACE": "api-fix"}}
	if !reflect.DeepEqual(tab, want) {
		t.Fatalf("pestaña = %+v", tab)
	}
	stepG := PlanWorktreeLaunch(Choice{Name: config.TerminalGhostty, BinaryPath: "/fake/ghostty"}, wsID, name, "/abs/yoby").Steps[0].(plan.TerminalLaunchStep)
	wantArgsG := []string{"--class=dev.yoby.ws-api-fix", "--title=yoby · api-fix · fix-login",
		"--clipboard-write=allow", "--clipboard-read=deny", "-e", "/abs/yoby", "attach", "api-fix", "--worktree", "fix-login"}
	if !slices.Equal(stepG.Args, wantArgsG) {
		t.Fatalf("ventana de ghostty = %q", stepG.Args)
	}
	windows := []Window{{Address: "0x9", Class: WindowClass(wsID), Title: WorktreeWindowTitle(wsID, name)}}
	if _, ok := MainWindow(wsID, windows); ok {
		t.Error("la ventana del worktree contó como la principal")
	}
}

// La ventana de kitty con socket nace con el tab `control` y el del
// workspace, con el foco en el segundo y el título fijo; con el control vivo,
// solo con el del workspace (ADR-0045).
func TestPlanWorkspaceWindowControl(t *testing.T) {
	wsID := mustID(t, "api-fix")
	kitty := Choice{Name: config.TerminalKitty, BinaryPath: "/fake/kitty"}
	dir := KittySocketDir("/run/user/1000")
	keys := map[config.KeyAction]config.KittyKey{config.KeyControl: "ctrl+alt+y"}

	p := PlanWorkspaceWindow(kitty, wsID, "/abs/yoby", keys, WindowOptions{AgentHandoff: "h1", SocketDir: dir, Control: true})
	step := p.Steps[len(p.Steps)-1].(plan.TerminalLaunchStep)
	want := "os_window_class dev.yoby.ws-api-fix\nos_window_title yoby · api-fix\n" +
		"new_tab ⚙️ control\nlaunch --var yoby_tab=control '/abs/yoby' 'control' 'api-fix'\n" +
		"new_tab 💻 api-fix\nlaunch --var yoby_tab=workspace '/abs/yoby' 'attach' 'api-fix' '--agent-handoff' 'h1'\n" +
		"focus\n"
	if step.Stdin != want {
		t.Fatalf("sesión =\n%s\nesperaba\n%s", step.Stdin, want)
	}
	if !slices.Contains(step.Args, "map ctrl+alt+y launch --type=background /abs/yoby control --toggle") {
		t.Fatalf("sin el atajo del control: %q", step.Args)
	}

	// Con el control vivo: solo el tab del workspace, marcado, y el atajo.
	p = PlanWorkspaceWindow(kitty, wsID, "/abs/yoby", keys, WindowOptions{SocketDir: dir})
	step = p.Steps[len(p.Steps)-1].(plan.TerminalLaunchStep)
	if step.Stdin != "os_window_class dev.yoby.ws-api-fix\nos_window_title yoby · api-fix\nnew_tab 💻 api-fix\nlaunch --var yoby_tab=workspace '/abs/yoby' 'attach' 'api-fix'\n" {
		t.Fatalf("sesión con el control vivo =\n%s", step.Stdin)
	}
	if !slices.Contains(step.Args, "map ctrl+alt+y launch --type=background /abs/yoby control --toggle") {
		t.Fatalf("sin el atajo del control: %q", step.Args)
	}

	// Sin socket: como antes, sin tab de control ni atajo.
	for _, d := range []string{"", "/" + strings.Repeat("x", 90)} {
		p = PlanWorkspaceWindow(kitty, wsID, "/abs/yoby", keys, WindowOptions{SocketDir: d, Control: true})
		if !reflect.DeepEqual(p, PlanLaunch(kitty, wsID, "/abs/yoby", keys, "")) {
			t.Fatalf("sin socket (%q) = %+v", d, p)
		}
		step = p.Steps[0].(plan.TerminalLaunchStep)
		if strings.Contains(step.Stdin, "control") || slices.ContainsFunc(step.Args, func(a string) bool { return strings.Contains(a, "control --toggle") }) {
			t.Fatalf("sin socket trae el control: %+v", step)
		}
	}

	// ghostty: como antes.
	g := PlanWorkspaceWindow(Choice{Name: config.TerminalGhostty, BinaryPath: "/fake/ghostty"}, wsID, "/abs/yoby", keys, WindowOptions{SocketDir: dir, Control: true})
	if len(g.Steps) != 1 || slices.ContainsFunc(g.Steps[0].(plan.TerminalLaunchStep).Args, func(a string) bool { return strings.Contains(a, "control") }) {
		t.Fatalf("ghostty = %+v", g.Steps)
	}

	// Atajo cambiado o desactivado.
	p = PlanWorkspaceWindow(kitty, wsID, "/abs/yoby", map[config.KeyAction]config.KittyKey{config.KeyControl: "ctrl+alt+k"}, WindowOptions{SocketDir: dir, Control: true})
	args := p.Steps[1].(plan.TerminalLaunchStep).Args
	if !slices.Contains(args, "map ctrl+alt+k launch --type=background /abs/yoby control --toggle") ||
		slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "map ctrl+alt+y ") }) {
		t.Fatalf("atajo cambiado = %q", args)
	}
	p = PlanWorkspaceWindow(kitty, wsID, "/abs/yoby", nil, WindowOptions{SocketDir: dir, Control: true})
	if slices.ContainsFunc(p.Steps[1].(plan.TerminalLaunchStep).Args, func(a string) bool { return strings.Contains(a, "control --toggle") }) {
		t.Fatal("el atajo desactivado sigue en la ventana")
	}
}

func TestControlKeyMap(t *testing.T) {
	if got := ControlKeyMap("/abs/yoby", "ctrl+alt+y"); !slices.Equal(got, []string{"-o", "map ctrl+alt+y launch --type=background /abs/yoby control --toggle"}) {
		t.Fatalf("= %q", got)
	}
	if got := ControlKeyMap("/abs/yo by", "ctrl+alt+y"); got != nil {
		t.Fatalf("binario inseguro = %q", got)
	}
	if got := ControlKeyMap("/abs/yoby", ""); got != nil {
		t.Fatalf("desactivado = %q", got)
	}
}

func TestPlanWorkspaceAndControlTab(t *testing.T) {
	wsID := mustID(t, "api-fix")
	kitty := Choice{Name: config.TerminalKitty, BinaryPath: "/fake/kitty"}
	ws := PlanWorkspaceTab(kitty, "/run/s.sock", wsID, "/abs/yoby", "h1").Steps[0].(plan.KittyTabStep)
	if ws.Socket != "/run/s.sock" || ws.Mark != "workspace" || ws.MarkVar != "yoby_tab" || ws.Title != "💻 api-fix" ||
		!slices.Equal(ws.Args, []string{"/abs/yoby", "attach", "api-fix", "--agent-handoff", "h1"}) ||
		!maps.Equal(ws.Env, map[string]string{"YOBY_WORKSPACE": "api-fix"}) {
		t.Fatalf("tab del workspace = %+v", ws)
	}
	c := PlanControlTab(kitty, "/run/s.sock", wsID, "/abs/yoby").Steps[0].(plan.KittyTabStep)
	if c.Mark != "control" || c.MarkVar != "yoby_tab" || c.Title != "⚙️ control" ||
		!slices.Equal(c.Args, []string{"/abs/yoby", "control", "api-fix"}) {
		t.Fatalf("tab del control = %+v", c)
	}
}

func TestNeedsWorkspaceTab(t *testing.T) {
	tab := func(v string) KittyTabInfo { return KittyTabInfo{Vars: map[string]string{"yoby_tab": v}} }
	cases := []struct {
		name string
		tabs []KittyTabInfo
		want bool
	}{
		{"solo el control", []KittyTabInfo{tab("control")}, true},
		{"control y un reenvío", []KittyTabInfo{tab("control"), {Vars: map[string]string{"yoby_forward": "5173"}}}, true},
		{"control y workspace", []KittyTabInfo{tab("control"), tab("workspace")}, false},
		{"solo el workspace", []KittyTabInfo{tab("workspace")}, false},
		{"ventana sin marcas", []KittyTabInfo{{Vars: map[string]string{}}}, false},
		{"sin tabs", nil, false},
	}
	for _, c := range cases {
		if got := NeedsWorkspaceTab(c.tabs); got != c.want {
			t.Errorf("%s = %v", c.name, got)
		}
	}
	if got := KittyWindowSocket("/run/user/1000/yoby/kitty", mustID(t, "api-fix"), 4242); got != "/run/user/1000/yoby/kitty/api-fix-4242.sock" {
		t.Errorf("KittyWindowSocket = %q", got)
	}
	if KittyWindowSocket("", mustID(t, "api-fix"), 4242) != "" || KittyWindowSocket("/d", mustID(t, "api-fix"), 0) != "" {
		t.Error("sin carpeta o sin pid debería ser vacío")
	}
}

// Al apagar se cierran las ventanas del workspace: en cada instancia de
// kitty por su socket, las de su clase, y los demás procesos cuya única
// ventana es de su clase. Un proceso con varias ventanas queda y se cuenta:
// una ventana nueva de ghostty hereda la clase (ADR-0041). Nunca los de otro
// workspace.
func TestPlanCloseWindows(t *testing.T) {
	wsID := mustID(t, "api")
	windows := []Window{
		{Class: "dev.yoby.ws-api", PID: 42}, // kitty, con socket
		{Class: "dev.yoby.ws-api", PID: 77}, // ghostty de un reenvío
		{Class: "dev.yoby.ws-api", PID: 90}, // ghostty con otra ventana del usuario
		{Class: "dev.yoby.ws-api", PID: 90},
		{Class: "dev.yoby.ws-api", PID: 91}, // terminal compartida con otra clase
		{Class: "com.mitchellh.ghostty", PID: 91},
		{Class: "dev.yoby.ws-api-fix", PID: 55}, // otro workspace
		{Class: "dev.yoby.ws-api", PID: 1},
	}
	sockets := []string{"/run/k/api-42.sock", "/run/k/api-fix-43.sock", "/run/k/api-x.sock"}
	p, shared := PlanCloseWindows(wsID, "/usr/bin/kitty", sockets, windows)
	want := plan.WindowsCloseStep{Binary: "/usr/bin/kitty", Class: "dev.yoby.ws-api", Workspace: "api", Sockets: []string{"/run/k/api-42.sock"}, PIDs: []int{77}}
	if len(p.Steps) != 1 || !reflect.DeepEqual(p.Steps[0], want) || shared != 2 {
		t.Fatalf("plan = %+v, compartidas %d", p.Steps, shared)
	}
	// Sin kitty, la ventana de kitty se cierra por su proceso.
	p, _ = PlanCloseWindows(wsID, "", sockets, windows)
	if want := (plan.WindowsCloseStep{Class: "dev.yoby.ws-api", Workspace: "api", PIDs: []int{42, 77}}); len(p.Steps) != 1 || !reflect.DeepEqual(p.Steps[0], want) {
		t.Fatalf("sin kitty = %+v", p.Steps)
	}
	// Sin nada que cerrar, el plan está vacío.
	if p, shared := PlanCloseWindows(wsID, "/usr/bin/kitty", nil, windows[6:7]); len(p.Steps) != 0 || shared != 0 {
		t.Fatalf("sin ventanas = %+v", p.Steps)
	}
}
