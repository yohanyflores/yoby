package commands

import "github.com/yohanyflores/yoby/internal/catalog"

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
