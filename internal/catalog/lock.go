package catalog

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"

	"github.com/yohanyflores/yoby/internal/plan"
)

// LockStatus dice qué le pasó al lockfile de una capa al fijar sus herramientas.
type LockStatus string

const (
	LockCreated   LockStatus = "created"
	LockUpdated   LockStatus = "updated"
	LockRemoved   LockStatus = "removed"
	LockUnchanged LockStatus = "unchanged"
)

// LockPassEnv son las variables que `mise lock` recibe del host por nombre, si
// existen, para no chocar con el límite de consultas sin autenticar de GitHub.
var LockPassEnv = []string{"GITHUB_TOKEN", "MISE_GITHUB_TOKEN"}

// MiseLockResultPath devuelve dónde deja mise el lockfile dentro de la carpeta
// temporal de la primera fase.
func MiseLockResultPath(tmpDir string) string {
	return filepath.Join(tmpDir, ".mise", "mise.lock")
}

// PlanMiseLockResolve arma la primera fase de `project lock` y `profile lock`
// (ADR-0014): crea la carpeta temporal que eligió commands, copia ahí la
// configuración de la capa como .mise/config.toml y ejecuta `mise lock` en un
// contenedor efímero de la imagen. El punto de control antes de `mise lock`
// evita que, si falla con archivos en la carpeta, el deshacer del MkdirStep
// (que no es recursivo) tape el error con uno propio. No usa AlwaysSteps: el
// ejecutor los correría antes de que commands lea el lockfile; la carpeta la
// borra el plan de PlanMiseLockCleanup.
func PlanMiseLockResolve(tmpDir string, layer MiseLayer, image string, uid, gid int) (plan.Plan, error) {
	if strings.TrimSpace(tmpDir) == "" || !filepath.IsAbs(tmpDir) {
		return plan.Plan{}, errors.New("la carpeta temporal del lockfile debe ser una ruta absoluta")
	}
	if !layer.DeclaresTools() {
		return plan.Plan{}, errors.New("la configuración no declara herramientas que fijar")
	}
	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: tmpDir, Perm: 0o700},
		plan.MkdirStep{Path: filepath.Join(tmpDir, ".mise"), Perm: 0o700},
		plan.WriteFileStep{
			Path:    filepath.Join(tmpDir, ".mise", "config.toml"),
			Content: string(layer.Config().Content()),
			Perm:    0o600,
		},
		plan.CheckpointStep{Label: "mise lock"},
		plan.MiseLockStep{
			Image:   image,
			Dir:     tmpDir,
			UID:     uid,
			GID:     gid,
			PassEnv: append([]string(nil), LockPassEnv...),
			Env:     map[string]string{ServicesPasswordVar: ServicesPasswordStandIn},
		},
	)
	return p, nil
}

// PlanMiseLockCleanup arma el plan que borra la carpeta temporal de la primera
// fase. commands lo aplica con defer apenas elige la ruta, así que corre
// también si la primera fase falla.
func PlanMiseLockCleanup(tmpDir string) plan.Plan {
	var p plan.Plan
	p.Add(plan.RemoveStep{Path: tmpDir, Recursive: true})
	return p
}

// PlanMiseLockStore arma la segunda fase: deja en el catálogo el lockfile que
// resolvió mise y lo registra en un commit local que solo lo incluye a él.
// newLock nil significa que la configuración no declara herramientas: si había
// un lockfile se borra, y el GitCommitStep lo quita también del índice; solo
// hay commit si estaba en HEAD (git.CommitFiles no commitea si no hay
// diferencias). Con LockUnchanged el plan está vacío.
func PlanMiseLockStore(catalogDir string, layer MiseLayer, newLock []byte) (plan.Plan, LockStatus, error) {
	if strings.TrimSpace(catalogDir) == "" {
		return plan.Plan{}, "", errors.New("el directorio del catálogo no puede estar vacío")
	}
	rel, err := normalizeCatalogRelPath(layer.LockPath())
	if err != nil {
		return plan.Plan{}, "", err
	}
	full := filepath.Join(catalogDir, filepath.FromSlash(rel))
	old := layer.Lock()

	var p plan.Plan
	if newLock == nil {
		if !old.Exists() {
			return p, LockUnchanged, nil
		}
		p.Add(
			plan.RemoveStep{Path: full},
			plan.GitCommitStep{
				Dir:     catalogDir,
				Files:   []string{rel},
				Message: "chore(catalog): borrar " + rel,
			},
		)
		return p, LockRemoved, nil
	}

	if old.Exists() && bytes.Equal(old.Content(), newLock) {
		return p, LockUnchanged, nil
	}
	status := LockCreated
	message := "chore(catalog): crear " + rel
	if old.Exists() {
		status = LockUpdated
		message = "chore(catalog): actualizar " + rel
	}
	p.Add(
		plan.WriteBytesStep{Path: full, Data: bytes.Clone(newLock), Perm: 0o644},
		plan.GitCommitStep{Dir: catalogDir, Files: []string{rel}, Message: message},
	)
	return p, status, nil
}
