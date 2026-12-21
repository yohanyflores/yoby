package commands

import (
	"fmt"

	"github.com/yohanyflores/yoby/internal/catalog"
)

// El candado del catálogo es del host (ADR-0023): lo comparten la
// confirmación de una importación de mise y `project lock`.

// catalogProjectLockTarget es el "target" de los candados del catálogo: el
// guion bajo no es válido en un ID, así que no choca con ningún target.
const catalogProjectLockTarget = "_catalogo"

// acquireProjectLock toma, esperando, el candado del proyecto en el catálogo.
func acquireProjectLock(projectID catalog.ID, uid int) (func(), error) {
	f, err := acquireLockFile(catalogProjectLockTarget, projectID.String(), uid, true)
	if err != nil {
		return nil, err
	}
	return func() { releaseWorkspaceLock(f) }, nil
}

// localConfigLockTarget es el "target" del candado de local.toml: como el
// del catálogo, no choca con ningún target.
const localConfigLockTarget = "_local"

// acquireLocalConfigLock toma, sin esperar, el candado de local.toml para
// editar los ajustes de ws. Si otra edición lo tiene, workspace.busy.
func acquireLocalConfigLock(ws string, uid int) (func(), error) {
	f, err := acquireLockFile(localConfigLockTarget, "local", uid, false)
	if err != nil {
		if e, ok := AsError(err); ok && e.Code == "workspace.busy" {
			return nil, NewError(CategoryGeneral, "workspace.busy",
				fmt.Sprintf("otra ejecución está editando local.toml: vuelve a intentar los ajustes de %q", ws))
		}
		return nil, err
	}
	return func() { releaseWorkspaceLock(f) }, nil
}
