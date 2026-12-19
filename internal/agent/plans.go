package agent

import (
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/target"
)

// Status dice qué le pasó a un agente (o a Node) en `yoby agent install` o
// `yoby agent upgrade` (spec agentes, "Resultado de los comandos de agentes").
type Status string

const (
	StatusInstalled Status = "installed"
	StatusUpdated   Status = "updated"
	StatusUnchanged Status = "unchanged"
	StatusFailed    Status = "failed"
)

// cleanPath es el PATH de los contenedores efímeros: sin los envoltorios de
// user/agents/bin, para que un instalador no los confunda con otra
// instalación del agente.
const cleanPath = "/usr/local/bin:/usr/bin:/bin"

// Runner son los datos del contenedor efímero que comparten los pasos.
type Runner struct {
	Image string
	UID   int
	GID   int
}

// PlanAgentsDir crea, si faltan, la raíz de yoby y user/agents/ con 0700
// (spec agentes, "Carpeta de los agentes"). user/ queda con 0700, como en
// `yoby workspace create`.
func PlanAgentsDir(root string, l Layout) plan.Plan {
	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: root, Perm: 0o700},
		target.RootFormatStep(root),
		plan.MkdirStep{Path: filepath.Dir(l.Dir), Perm: 0o700},
		plan.MkdirStep{Path: l.Dir, Perm: 0o700},
	)
	return p
}

// PlanRelease instala la versión n de un agente con su instalador oficial y
// lee su versión (ADR-0015). Solo la carpeta de esa versión tiene escritura,
// montada en su ruta de los workspaces; con withNode, el Node activo se monta
// en solo lectura y va primero en el PATH. Si falla, commands aplica
// PlanDiscard: el deshacer de MkdirStep no borra una carpeta con archivos.
func PlanRelease(l Layout, d Definition, n int, r Runner, withNode bool) plan.Plan {
	dir := l.ReleaseDir(d.ID, n)
	at := containerRelease(d.ID, n)
	pathVar := cleanPath
	var ro []plan.Mount
	if withNode {
		pathVar = path.Join(containerNodeCurrent(), "bin") + ":" + cleanPath
		ro = append(ro, plan.Mount{Source: l.NodeCurrent(), Target: containerNodeCurrent(), ReadOnly: true})
	}
	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: dir, Perm: 0o755},
		plan.CheckpointStep{Label: "instalación de " + d.ID},
		plan.AgentInstallStep{
			Image: r.Image, UID: r.UID, GID: r.GID,
			Dir: dir, MountAt: at, ReadOnly: ro,
			Env:    map[string]string{"PATH": pathVar, "HOME": at, "YOBY_AGENT_DIR": at},
			Script: d.Install,
		},
		plan.AgentVersionStep{
			Image: r.Image, UID: r.UID, GID: r.GID,
			Dir: dir, MountAt: at, ReadOnly: ro,
			Env:    map[string]string{"PATH": pathVar, "HOME": "/tmp", "YOBY_AGENT_DIR": at},
			Args:   []string{path.Join(at, d.Bin), "--version"},
			Output: filepath.Join(dir, versionOutputFile),
		},
	)
	return p
}

// PlanDiscard borra una versión que no se pudo instalar o que no cambió nada.
func PlanDiscard(dir string) plan.Plan {
	var p plan.Plan
	p.Add(plan.RemoveStep{Path: dir, Recursive: true})
	return p
}

// PlanActivate deja activa la versión n de un agente con la versión detectada
// (ADR-0015). Si es igual a la activa, la borra y no cambia nada más. Si no,
// registra la versión, cambia current de forma atómica, escribe el envoltorio y
// borra las versiones anteriores a la previa: la que estaba activa se
// conserva, para que un agente que corre en un workspace siga funcionando.
func PlanActivate(l Layout, d Definition, n int, version string, before Installation) (plan.Plan, Status) {
	dir := l.ReleaseDir(d.ID, n)
	if before.Installed() && before.Version == version {
		return PlanDiscard(dir), StatusUnchanged
	}
	var p plan.Plan
	p.Add(
		plan.WriteFileStep{Path: filepath.Join(dir, VersionFile), Content: version + "\n", Perm: 0o644},
		plan.RemoveStep{Path: filepath.Join(dir, versionOutputFile)},
		plan.SymlinkStep{Target: "releases/" + strconv.Itoa(n), Link: l.Current(d.ID), Replace: true},
		plan.MkdirStep{Path: l.BinDir(), Perm: 0o755},
		plan.WriteFileStep{Path: l.Wrapper(d.ID), Content: RenderWrapper(d), Perm: 0o755, Atomic: true},
	)
	addPrune(&p, before, n, l.ReleaseDir, d.ID)
	if before.Installed() {
		return p, StatusUpdated
	}
	return p, StatusInstalled
}

// PlanNodeRelease instala la última versión LTS de Node en la instalación n,
// con `mise install` en un contenedor efímero (ADR-0015): mise verifica las
// sumas de nodejs.org. MISE_DATA_DIR es la carpeta nueva, la única con
// escritura; el home y la caché son temporales.
func PlanNodeRelease(l Layout, n int, r Runner) plan.Plan {
	dir := l.NodeRelease(n)
	at := containerNodeRelease(n)
	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: dir, Perm: 0o755},
		plan.CheckpointStep{Label: "instalación de Node"},
		plan.AgentInstallStep{
			Image: r.Image, UID: r.UID, GID: r.GID,
			Dir: dir, MountAt: at,
			Env: map[string]string{
				"PATH":           cleanPath,
				"HOME":           "/tmp",
				"MISE_DATA_DIR":  at,
				"MISE_CACHE_DIR": "/tmp/mise-cache",
				"MISE_STATE_DIR": "/tmp/mise-state",
			},
			Script: "mise install node@lts",
		},
	)
	return p
}

// PlanNodeActivate deja activa la instalación n de Node, con la versión que
// dejó mise, igual que PlanActivate con un agente.
func PlanNodeActivate(l Layout, n int, version string, before Installation) (plan.Plan, Status) {
	if before.Installed() && before.Version == version {
		return PlanDiscard(l.NodeRelease(n)), StatusUnchanged
	}
	var p plan.Plan
	p.Add(plan.SymlinkStep{
		Target:  strings.Join([]string{strconv.Itoa(n), "installs", NodeID, version}, "/"),
		Link:    l.NodeCurrent(),
		Replace: true,
	})
	addPrune(&p, before, n, func(_ string, r int) string { return l.NodeRelease(r) }, NodeID)
	if before.Installed() {
		return p, StatusUpdated
	}
	return p, StatusInstalled
}

// addPrune borra las versiones que no son ni la nueva ni la que estaba activa.
func addPrune(p *plan.Plan, before Installation, n int, dirOf func(string, int) string, id string) {
	for _, r := range before.Releases {
		if r != n && r != before.Current {
			p.Add(plan.RemoveStep{Path: dirOf(id, r), Recursive: true})
		}
	}
}
