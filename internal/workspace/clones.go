package workspace

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

// ErrRelativeLocalOrigin indica que un plan recibió un origen local relativo:
// `internal/commands` debe resolverlo antes contra la carpeta actual (ADR-0021).
var ErrRelativeLocalOrigin = errors.New("origen local relativo sin resolver")

// ErrInvalidFileOrigin indica un origen `file://` que yoby no admite: con
// una autoridad distinta de vacía o `localhost`, usuario, consulta o
// fragmento, o que no se puede interpretar como URL. Es un error de plan, no un origen remoto (ADR-0021).
var ErrInvalidFileOrigin = errors.New("origen file:// no admitido")

// LocalOriginPath dice si origin es un origen local para Git y devuelve su
// ruta. Es local una ruta, un `file://` o un texto cuyo primer `:` va después
// de una `/`: Git solo trata como `host:ruta` un `:` anterior a toda `/`.
//
// Un `file://` se interpreta con net/url: la autoridad debe ser vacía o
// `localhost` y la ruta devuelta es la decodificada, que es la que usa Git.
// Si no, devuelve un error que envuelve ErrInvalidFileOrigin.
func LocalOriginPath(origin string) (string, bool, error) {
	if strings.HasPrefix(origin, "file://") {
		p, err := fileOriginPath(origin)
		if err != nil {
			return "", true, err
		}
		return p, true, nil
	}
	colon := strings.IndexByte(origin, ':')
	if colon < 0 {
		return origin, true, nil
	}
	if slash := strings.IndexByte(origin, '/'); slash >= 0 && slash < colon {
		return origin, true, nil
	}
	return "", false, nil
}

// fileOriginPath devuelve la ruta decodificada de un origen `file://`.
// Rechaza lo que haría que la ruta comprobada no fuera la que usa Git:
// otra autoridad, usuario, consulta o fragmento, o una ruta vacía.
//
// Ningún error repite el origen ni el texto de net/url, que lo incluye: en
// `yoby init` puede llevar credenciales («URL con credenciales» de catalogo).
func fileOriginPath(origin string) (string, error) {
	// Una `?` o una `#` literales se rechazan en cualquier posición, por
	// diseño: Git las toma como parte de la ruta, y la URL reconstruida no.
	// net/url además pierde una `#` final (una `?` final la conserva con
	// ForceQuery), así que Git recibiría una ruta distinta de la escrita.
	if strings.ContainsAny(origin, "?#") {
		return "", fmt.Errorf("%w: tiene consulta o fragmento; escribe `?` y `#` de la ruta como %%3F y %%23", ErrInvalidFileOrigin)
	}
	u, err := url.Parse(origin)
	if err != nil {
		return "", fmt.Errorf("%w: no se puede interpretar como URL", ErrInvalidFileOrigin)
	}
	switch {
	case u.User != nil:
		return "", fmt.Errorf("%w: no admite un usuario en la autoridad", ErrInvalidFileOrigin)
	case u.Host != "" && u.Host != "localhost":
		return "", fmt.Errorf("%w: la autoridad debe ser vacía o localhost", ErrInvalidFileOrigin)
	case !strings.HasPrefix(u.Path, "/"):
		return "", fmt.Errorf("%w: no tiene una ruta absoluta", ErrInvalidFileOrigin)
	}
	return u.Path, nil
}

// cloneOrigin devuelve el origen con que se clona repo: el resuelto en
// origins o, si no está, el del catálogo. Rechaza un origen local relativo.
func cloneOrigin(repo catalog.Repository, origins map[string]string) (string, error) {
	origin := repo.URL()
	if resolved, ok := origins[repo.Name()]; ok {
		origin = resolved
	}
	p, local, err := LocalOriginPath(origin)
	if err != nil {
		return "", fmt.Errorf("repositorio %s: %w", repo.Name(), err)
	}
	if local && !filepath.IsAbs(p) {
		return "", fmt.Errorf("%w: %q del repositorio %s", ErrRelativeLocalOrigin, origin, repo.Name())
	}
	return origin, nil
}

// ClonesDir devuelve la carpeta privada de clonado de un workspace, que el
// contenedor no ve (ADR-0021).
func ClonesDir(workspaceDir string) string {
	return filepath.Join(workspaceDir, ".yoby", "clones")
}

// privateClone describe el clonado de un repositorio en la carpeta privada.
type privateClone struct {
	RootDir      string
	WorkspaceID  catalog.ID
	WorkspaceDir string
	Repo         catalog.Repository
	Origin       string
	Nonce        string
	Env          map[string]string
	Branch       string
}

// addPrivateClone agrega el clonado de un repositorio en
// `.yoby/clones/<nombre>-<nonce>`, la rama inicial si se indica y la
// publicación en `repositories/<nombre>` sin reemplazar nada. Necesita un
// PrepareClonesStep antes.
func addPrivateClone(p *plan.Plan, c privateClone) {
	nonce := c.Nonce
	if nonce == "" {
		nonce = "clon"
	}
	clone := c.Repo.Name() + "-" + nonce
	cloneDir := filepath.Join(ClonesDir(c.WorkspaceDir), clone)
	p.Add(plan.GitCloneStep{URL: c.Origin, Dir: cloneDir, Env: c.Env})
	if c.Branch != "" {
		p.Add(plan.GitSwitchBranchStep{Dir: cloneDir, Branch: c.Branch})
	}
	p.Add(plan.PublishRepoStep{
		Root:  c.RootDir,
		Rel:   workspaceRel(c.WorkspaceID),
		Clone: clone,
		Name:  c.Repo.Name(),
	})
}

// workspaceRel devuelve `workspaces/<id>`, relativo a la raíz del target.
func workspaceRel(wsID catalog.ID) string {
	return path.Join("workspaces", wsID.String())
}
