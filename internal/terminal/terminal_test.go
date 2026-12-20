package terminal

import (
	"errors"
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

		pKitty := PlanLaunch(Choice{Name: config.TerminalKitty, BinaryPath: "/fake/kitty"}, wsID, "/abs/yoby")
		if len(pKitty.Steps) != 1 {
			t.Fatalf("esperaba 1 paso, obtuvo %d", len(pKitty.Steps))
		}
		stepK, ok := pKitty.Steps[0].(plan.TerminalLaunchStep)
		if !ok {
			t.Fatalf("esperaba TerminalLaunchStep, obtuvo %T", pKitty.Steps[0])
		}
		wantArgsK := []string{"--class", "dev.yoby.ws-api-fix", "--title", "yoby · api-fix",
			"-o", "clipboard_control=write-clipboard write-primary",
			"-o", "map ctrl+alt+v launch --type=background '/abs/yoby' send --notify",
			"/abs/yoby", "attach", "api-fix"}
		if stepK.Binary != "/fake/kitty" || !slices.Equal(stepK.Args, wantArgsK) || stepK.Env["YOBY_WORKSPACE"] != "api-fix" {
			t.Fatalf("paso kitty inesperado: %+v", stepK)
		}

		pGhostty := PlanLaunch(Choice{Name: config.TerminalGhostty, BinaryPath: "/fake/ghostty"}, wsID, "/abs/yoby")
		stepG := pGhostty.Steps[0].(plan.TerminalLaunchStep)
		wantArgsG := []string{"--class=dev.yoby.ws-api-fix", "--title=yoby · api-fix",
			"--clipboard-write=allow", "--clipboard-read=deny", "-e", "/abs/yoby", "attach", "api-fix"}
		if stepG.Binary != "/fake/ghostty" || !slices.Equal(stepG.Args, wantArgsG) || stepG.Env["YOBY_WORKSPACE"] != "api-fix" {
			t.Fatalf("paso ghostty inesperado: %+v", stepG)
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
		wantArgsK := []string{"--class", "dev.yoby.ws-api-fix", "--title", "yoby · api-fix · fix-login",
			"-o", "clipboard_control=write-clipboard write-primary",
			"-o", "map ctrl+alt+v launch --type=background '/abs/yoby' send --notify",
			"/abs/yoby", "attach", "api-fix", "--lane", "fix-login"}
		if stepK.Binary != "/fake/kitty" || !slices.Equal(stepK.Args, wantArgsK) || stepK.Env["YOBY_WORKSPACE"] != "api-fix" || stepK.Env["YOBY_LANE"] != "fix-login" {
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

func TestKittyShortcutQuotesThePath(t *testing.T) {
	wsID := mustID(t, "api-fix")
	p := PlanLaunch(Choice{Name: config.TerminalKitty, BinaryPath: "/fake/kitty"}, wsID, "/home/a b/it's/yoby")
	step := p.Steps[0].(plan.TerminalLaunchStep)
	want := `map ctrl+alt+v launch --type=background '/home/a b/it'"'"'s/yoby' send --notify`
	if !slices.Contains(step.Args, want) {
		t.Fatalf("args = %q, esperaba %q", step.Args, want)
	}
}

func TestParseWindow(t *testing.T) {
	cases := []struct {
		class, title string
		ws           string
		lane, ok     bool
	}{
		{"dev.yoby.ws-api-fix", "yoby · api-fix", "api-fix", false, true},
		{"dev.yoby.ws-api-fix", "yoby · api-fix · ui", "api-fix", true, true},
		// Un programa del workspace puede cambiar el título: sin el título
		// principal se trata como lane (las rutas van al portapapeles).
		{"dev.yoby.ws-api-fix", "vim", "api-fix", true, true},
		{"kitty", "yoby · api-fix", "", false, false},
		{"dev.yoby.ws-", "x", "", false, false},
		{"dev.yoby.ws-API", "x", "", false, false},
	}
	for _, c := range cases {
		ws, lane, ok := ParseWindow(c.class, c.title)
		if ok != c.ok || (ok && (ws.String() != c.ws || lane != c.lane)) {
			t.Errorf("ParseWindow(%q, %q) = %v, %v, %v", c.class, c.title, ws, lane, ok)
		}
	}
}
