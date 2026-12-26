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

// workspaceCardLockTarget es el "target" del candado de la ficha de un
// workspace en el catálogo de este host: como los anteriores, no choca con
// ningún target.
const workspaceCardLockTarget = "_ficha"

// workspaceCardLockBase es la carpeta del candado de la ficha; los tests la
// cambian por una propia.
var workspaceCardLockBase = defaultWorkspaceLockBase

// acquireWorkspaceCardLock toma, sin esperar, el candado de la ficha de ws:
// lo toman los comandos que la escriben (create, edit y delete), para no
// pisarse en este host (ADR-0042, design.md). Si otro lo tiene, workspace.busy.
//
// Vive en la base estable de los candados del workspace (/tmp/yoby-<uid>), no
// en XDG_RUNTIME_DIR: dos sesiones del mismo usuario, una con esa variable y
// otra sin ella, tienen que ver el mismo candado.
func acquireWorkspaceCardLock(ws catalog.ID, uid int) (func(), error) {
	f, err := acquireWorkspaceLock(workspaceCardLockBase(), workspaceCardLockTarget+"-"+ws.String(), uid)
	if err != nil {
		if e, ok := AsError(err); ok && e.Code == "workspace.busy" {
			return nil, NewError(CategoryGeneral, "workspace.busy",
				fmt.Sprintf("otro comando de este host está creando, editando o borrando el workspace %q", ws))
		}
		return nil, err
	}
	return func() { releaseWorkspaceLock(f) }, nil
}
