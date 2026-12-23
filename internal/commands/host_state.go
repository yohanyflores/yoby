package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
)

// hostState es lo que yoby recuerda en este host de un uso al otro: la última
// apertura de cada workspace y el último filtro del manager (ADR-0038). No va
// al catálogo ni lleva secretos, y perderlo no rompe nada: lo que falta o está
// dañado se lee como vacío.
type hostState struct {
	// dir es $XDG_STATE_HOME/yoby; vacío si no se pudo resolver, y err dice
	// por qué.
	dir string
	err error
	now func() time.Time
}

// managerState es el contenido de manager.json.
type managerState struct {
	Labels []string `json:"labels"`
}

// defaultHostState resuelve la carpeta de estado con el entorno actual.
func defaultHostState() hostState {
	dir, err := config.DefaultStateDir()
	return hostState{dir: dir, err: err, now: time.Now}
}

func (s hostState) openedPath(id catalog.ID) string {
	return filepath.Join(s.dir, "opened", id.String())
}

// lastOpened devuelve la última apertura de id en este host, o la hora cero si
// no hay una que se pueda leer.
func (s hostState) lastOpened(id catalog.ID) time.Time {
	if s.dir == "" {
		return time.Time{}
	}
	data, err := os.ReadFile(s.openedPath(id))
	if err != nil {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(data)))
	if err != nil {
		return time.Time{}
	}
	return t
}

// recordOpened anota que id se abrió ahora y devuelve la hora anotada.
func (s hostState) recordOpened(id catalog.ID) (time.Time, error) {
	now := time.Now
	if s.now != nil {
		now = s.now
	}
	t := now().UTC()
	if err := s.write(s.openedPath(id), []byte(t.Format(time.RFC3339Nano)+"\n")); err != nil {
		return time.Time{}, err
	}
	return t, nil
}

// restoreOpened vuelve la última apertura de id a prev, la que tenía antes,
// si sigue siendo ours, la que anotó quien restaura: otra apertura posterior
// no se pierde. Con prev cero, la quita.
func (s hostState) restoreOpened(id catalog.ID, prev, ours time.Time) error {
	if got := s.lastOpened(id); !got.Equal(ours) {
		return nil
	}
	if prev.IsZero() {
		return s.forgetOpened(id)
	}
	return s.write(s.openedPath(id), []byte(prev.UTC().Format(time.RFC3339Nano)+"\n"))
}

// forgetOpened quita la última apertura de id.
func (s hostState) forgetOpened(id catalog.ID) error {
	if s.dir == "" {
		return s.unavailable()
	}
	if err := os.Remove(s.openedPath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// managerFilter devuelve las labels del último filtro del manager.
func (s hostState) managerFilter() []string {
	if s.dir == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(s.dir, "manager.json"))
	if err != nil {
		return nil
	}
	var st managerState
	if json.Unmarshal(data, &st) != nil {
		return nil
	}
	// Una label vacía (o null) no es de nadie: el estado está dañado.
	if slices.Contains(st.Labels, "") {
		return nil
	}
	return st.Labels
}

// saveManagerFilter recuerda labels como el filtro del manager.
func (s hostState) saveManagerFilter(labels []string) error {
	data, err := json.Marshal(managerState{Labels: append([]string{}, labels...)})
	if err != nil {
		return err
	}
	return s.write(filepath.Join(s.dir, "manager.json"), append(data, '\n'))
}

func (s hostState) unavailable() error {
	if s.err != nil {
		return s.err
	}
	return errors.New("no se pudo resolver la carpeta de estado de yoby")
}

// write reemplaza path de una vez: quien lee ve el contenido anterior o el
// nuevo, nunca uno a medias.
func (s hostState) write(path string, data []byte) error {
	if s.dir == "" {
		return s.unavailable()
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// openedWarning es el aviso de una última apertura que no se pudo anotar.
func openedWarning(id catalog.ID, err error) string {
	return fmt.Sprintf("no se pudo anotar la última apertura de %s en este host: %v", id, err)
}

// ManagerFilter devuelve las labels del último filtro del manager en este
// host; vacío si no hay uno que se pueda leer.
func ManagerFilter() []string {
	return defaultHostState().managerFilter()
}

// SaveManagerFilter recuerda labels como el filtro del manager en este host.
func SaveManagerFilter(labels []string) error {
	return defaultHostState().saveManagerFilter(labels)
}

// recordOpenedWarning anota la apertura de id; si no puede, lo devuelve como
// aviso: abrir no falla por eso.
func recordOpenedWarning(s hostState, id catalog.ID) []string {
	_, warnings := recordOpenedAt(s, id)
	return warnings
}

// recordOpenedAt es recordOpenedWarning con la hora anotada; cero si no se
// pudo anotar.
func recordOpenedAt(s hostState, id catalog.ID) (time.Time, []string) {
	t, err := s.recordOpened(id)
	if err != nil {
		return time.Time{}, []string{openedWarning(id, err)}
	}
	return t, nil
}
