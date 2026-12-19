package commands

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/yohanyflores/yoby/internal/workspace"
)

// errOriginInWorkspaces indica un origen local dentro de `<raíz>/workspaces/`.
var errOriginInWorkspaces = errors.New("origen local dentro de los workspaces de yoby")

// absoluteLocalOrigin resuelve un origen local relativo contra la carpeta
// actual (getwd), como lo resolvía Git, que ya no corre en ella (ADR-0021). Un
// origen remoto, o una ruta local ya absoluta, vuelve igual. local dice si es
// local, y p es su ruta absoluta. Un `file://` vuelve reconstruido desde p, la
// ruta decodificada que se comprueba: Git decodifica exactamente esa ruta.
func absoluteLocalOrigin(origin string, getwd func() (string, error)) (resolved, p string, local bool, err error) {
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
	cwd, err := getwd()
	if err != nil {
		return "", "", true, fmt.Errorf("no se pudo leer la carpeta actual para resolver el origen %q: %w", origin, err)
	}
	// Sin filepath.Join ni Clean: un `..` después de un enlace se resuelve en
	// el destino del enlace, como lo hace Git, y RealPathNearest comprueba
	// exactamente la ruta que recibe el plan.
	abs := strings.TrimSuffix(cwd, "/") + "/" + p
	return abs, abs, true, nil
}

// resolveCloneOriginsWith resuelve el origen de cada repo de repos que se va a
// clonar (clone dice cuáles). Un origen local relativo se resuelve contra la
// carpeta actual (getwd) y uno dentro de `<raíz>/workspaces/`, también a
// través de enlaces (realPath, en el target), falla antes de ejecutar Git
// sobre él (ADR-0021).
func resolveCloneOriginsWith(repos []cloneRepo, rootDir string,
	getwd func() (string, error), realPath func(string) (string, error)) (map[string]string, error) {
	origins := map[string]string{}
	var wsReal string
	for _, repo := range repos {
		resolved, p, isLocal, err := absoluteLocalOrigin(repo.URL, getwd)
		if err != nil {
			// El error no repite el origen: se nombra el repositorio.
			return nil, fmt.Errorf("repositorio %s: %w", repo.Name, err)
		}
		origins[repo.Name] = resolved
		if !isLocal {
			continue
		}
		if wsReal == "" {
			if wsReal, err = realPath(filepath.Join(rootDir, "workspaces")); err != nil {
				return nil, err
			}
		}
		real, err := realPath(p)
		if err != nil {
			return nil, err
		}
		if real == wsReal || strings.HasPrefix(real, wsReal+string(filepath.Separator)) {
			return nil, fmt.Errorf("%w: el repositorio %s se clonaría desde %s, que está en %s; yoby no clona desde un workspace",
				errOriginInWorkspaces, repo.Name, repo.URL, wsReal)
		}
	}
	return origins, nil
}

// rejectRelativeOrigins rechaza, para un target remoto, un origen local
// relativo de los repos que se van a clonar: en el target no hay una carpeta
// actual que tenga sentido (design.md decisión 13).
func rejectRelativeOrigins(repos []cloneRepo) error {
	for _, repo := range repos {
		p, local, err := workspace.LocalOriginPath(repo.URL)
		if err != nil {
			return fmt.Errorf("repositorio %s: %w", repo.Name, err)
		}
		if local && !filepath.IsAbs(p) {
			return fmt.Errorf("%w: el repositorio %s tiene el origen %q, relativo, y en un target remoto no hay una carpeta actual contra la cual resolverlo; usa una ruta absoluta del target",
				workspace.ErrRelativeLocalOrigin, repo.Name, repo.URL)
		}
	}
	return nil
}
