package commands

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// errOriginInWorkspaces indica un origen local dentro de `<raíz>/workspaces/`.
var errOriginInWorkspaces = errors.New("origen local dentro de los workspaces de yoby")

// absoluteLocalOrigin resuelve un origen local relativo contra la carpeta
// actual, como lo resolvía Git, que ya no corre en ella (ADR-0021). Un origen
// remoto, o una ruta local ya absoluta, vuelve igual. local dice si es local,
// y p es su ruta absoluta. Un `file://` vuelve reconstruido desde p, la ruta
// decodificada que se comprueba: Git decodifica exactamente esa ruta.
func absoluteLocalOrigin(origin string) (resolved, p string, local bool, err error) {
	p, local, err = workspace.LocalOriginPath(origin)
	if err != nil {
		return "", "", true, err
	}
	if !local {
		return origin, "", false, nil
	}
	if strings.HasPrefix(origin, "file://") {
		// LocalOriginPath solo devuelve rutas absolutas para un file://.
		return (&url.URL{Scheme: "file", Path: p}).String(), p, true, nil
	}
	if filepath.IsAbs(p) {
		return origin, p, true, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", "", true, fmt.Errorf("no se pudo leer la carpeta actual para resolver el origen %q: %w", origin, err)
	}
	// Sin filepath.Join ni Clean: un `..` después de un enlace se resuelve en
	// el destino del enlace, como lo hace Git, y RealPathNearest comprueba
	// exactamente la ruta que recibe el plan.
	abs := strings.TrimSuffix(cwd, "/") + "/" + p
	return abs, abs, true, nil
}

// resolveCloneOrigins resuelve el origen de cada repo de repos que se va a
// clonar (clone dice cuáles). Un origen local relativo se resuelve contra la
// carpeta actual y uno dentro de `<raíz>/workspaces/`, también a través de
// enlaces, falla antes de ejecutar Git sobre él (ADR-0021).
func resolveCloneOrigins(repos []catalog.Repository, clone func(name string) bool, rootDir string) (map[string]string, error) {
	origins := map[string]string{}
	var wsReal string
	for _, repo := range repos {
		if !clone(repo.Name()) {
			continue
		}
		resolved, p, isLocal, err := absoluteLocalOrigin(repo.URL())
		if err != nil {
			// El error no repite el origen: se nombra el repositorio.
			return nil, fmt.Errorf("repositorio %s: %w", repo.Name(), err)
		}
		origins[repo.Name()] = resolved
		if !isLocal {
			continue
		}
		if wsReal == "" {
			if wsReal, err = local.RealPathNearest(filepath.Join(rootDir, "workspaces")); err != nil {
				return nil, err
			}
		}
		real, err := local.RealPathNearest(p)
		if err != nil {
			return nil, err
		}
		if real == wsReal || strings.HasPrefix(real, wsReal+string(filepath.Separator)) {
			return nil, fmt.Errorf("%w: el repositorio %s se clonaría desde %s, que está en %s; yoby no clona desde un workspace",
				errOriginInWorkspaces, repo.Name(), repo.URL(), wsReal)
		}
	}
	return origins, nil
}
