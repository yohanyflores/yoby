// Package desktop es el borde del host que abre archivos y carpetas en el
// escritorio del usuario (ADR-0031): xdg-open para los tipos con visor y las
// carpetas, la aplicación de text/plain (xdg-mime y gtk-launch) para el texto
// y la de image/png para un SVG. Solo ejecuta los binarios del sistema.
package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// ErrNoTextApp: el escritorio no declara una aplicación para text/plain, o
// la que declara es un navegador.
var ErrNoTextApp = errors.New("el escritorio no tiene un editor de texto predeterminado que no sea un navegador")

// ErrNoImageApp: el escritorio no declara una aplicación para image/png, o
// la que declara es un navegador.
var ErrNoImageApp = errors.New("el escritorio no tiene un visor de imágenes predeterminado que no sea un navegador")

// launchWait es cuánto se espera a que termine el lanzador: xdg-open sin un
// entorno de escritorio conocido espera a la aplicación, así que, si sigue
// en marcha, se da por lanzada.
var launchWait = 3 * time.Second

// Open abre path con la aplicación que elige el escritorio (xdg-open).
func Open(ctx context.Context, path string) error {
	return launch(ctx, "xdg-open", path)
}

// ShowFolder abre la carpeta dir en el gestor de archivos (xdg-open).
func ShowFolder(ctx context.Context, dir string) error {
	return launch(ctx, "xdg-open", dir)
}

// OpenAsText abre path con la aplicación de text/plain del escritorio, sea
// cual sea su tipo: `xdg-mime query default text/plain` y `gtk-launch`. Un
// navegador no sirve: interpretaría un HTML o un SVG (ErrNoTextApp).
func OpenAsText(ctx context.Context, path string) error {
	app, err := safeDefaultApp(ctx, "text/plain")
	if err != nil {
		return err
	}
	if app == "" {
		return ErrNoTextApp
	}
	return launch(ctx, "gtk-launch", app, path)
}

// OpenAsImage abre path (un SVG) con la aplicación de image/png del
// escritorio, salvo que sea un navegador (ErrNoImageApp).
func OpenAsImage(ctx context.Context, path string) error {
	app, err := safeDefaultApp(ctx, "image/png")
	if err != nil {
		return err
	}
	if app == "" {
		return ErrNoImageApp
	}
	return launch(ctx, "gtk-launch", app, path)
}

// safeDefaultApp es la aplicación por defecto para mime si no es un
// navegador: su .desktop aparece en las carpetas de XDG y no declara la
// categoría WebBrowser. Si no, "".
func safeDefaultApp(ctx context.Context, mime string) (string, error) {
	app, err := defaultApp(ctx, mime)
	if err != nil || app == "" || !strings.HasSuffix(app, ".desktop") {
		return "", err
	}
	categories, found := desktopCategories(app)
	if !found || slices.Contains(categories, "WebBrowser") {
		return "", nil
	}
	return app, nil
}

// defaultApp es la aplicación por defecto del escritorio para mime
// (`xdg-mime query default`), o "" si no hay una o su nombre no es seguro
// como argumento de gtk-launch.
func defaultApp(ctx context.Context, mime string) (string, error) {
	bin, err := exec.LookPath("xdg-mime")
	if err != nil {
		return "", fmt.Errorf("xdg-mime no está en el PATH: %w", err)
	}
	cmd := exec.CommandContext(ctx, bin, "query", "default", mime)
	cmd.Stdin = nil
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("xdg-mime falló: %w", err)
	}
	app := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	if app == "" || strings.ContainsAny(app, "/\x00") || strings.HasPrefix(app, "-") {
		return "", nil
	}
	return app, nil
}

// desktopCategories lee las categorías del .desktop app en las carpetas de
// aplicaciones de XDG ($XDG_DATA_HOME, después $XDG_DATA_DIRS), con la misma
// precedencia que el escritorio. found es false si no aparece.
func desktopCategories(app string) (categories []string, found bool) {
	home := os.Getenv("XDG_DATA_HOME")
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = filepath.Join(h, ".local", "share")
		}
	}
	dirs := os.Getenv("XDG_DATA_DIRS")
	if dirs == "" {
		dirs = "/usr/local/share:/usr/share"
	}
	for _, d := range append([]string{home}, filepath.SplitList(dirs)...) {
		if d == "" || !filepath.IsAbs(d) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(d, "applications", app))
		if err != nil {
			continue
		}
		return parseCategories(string(data))
	}
	return nil, false
}

// parseCategories devuelve la clave Categories del grupo [Desktop Entry], y
// false si está repetida.
func parseCategories(desktop string) ([]string, bool) {
	inEntry := false
	var out []string
	seen := false
	for _, line := range strings.Split(desktop, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			inEntry = line == "[Desktop Entry]"
			continue
		}
		key, v, ok := strings.Cut(line, "=")
		if ok && inEntry && strings.TrimSpace(key) == "Categories" {
			// Una clave repetida hace inválido el .desktop, y GLib lee la
			// última: no se confía en él.
			if seen {
				return nil, false
			}
			seen = true
			for _, c := range strings.Split(v, ";") {
				if c = strings.TrimSpace(c); c != "" {
					out = append(out, c)
				}
			}
		}
	}
	return out, true
}

// launch corre name con args en su propia sesión, sin terminal ni salida, y
// espera hasta launchWait: si termina con error, lo informa; si sigue en
// marcha, la aplicación quedó abierta y sigue viva después de yoby.
func launch(ctx context.Context, name string, args ...string) error {
	bin, err := exec.LookPath(name)
	if err != nil {
		return fmt.Errorf("%s no está en el PATH: %w", name, err)
	}
	devnull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer devnull.Close()
	cmd := exec.Command(bin, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devnull, devnull, devnull
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s no arrancó: %w", name, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(launchWait)
	defer timer.Stop()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("%s falló: %w", name, err)
		}
		return nil
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
