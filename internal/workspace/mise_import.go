package workspace

import (
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

// Las tareas importadas se ejecutan desde la capa de gestión del proyecto,
// montada en solo lectura (ADR-0019): un guard que comprueba el directorio de
// trabajo, un lanzador por tarea de archivo y la copia verificada de su
// script. mise no descubre esta carpeta por su cuenta.
const (
	ImportedDirName       = "imported"
	ContainerImportedDir  = ContainerProjectMiseDir + "/" + ImportedDirName
	importedInlineShell   = "sh -c -o errexit"
	importedArtifactPerm  = 0o755
	importedArtifactNameN = 16
)

// guardScript comprueba, con la ruta física, que la tarea corre en el
// directorio aprobado; si un componente se redirigió, falla antes de ejecutar.
const guardScript = `#!/bin/sh
# Generado por yoby: comprueba el directorio de trabajo de una tarea importada (ADR-0019).
# La «x» final evita que la sustitución de comandos quite los saltos de línea
# finales de la ruta; después se quita solo el que agrega pwd.
actual=$(pwd -P && printf x) || exit 1
actual=${actual%x}
actual=${actual%"
"}
if [ "$actual" != "$1" ]; then
	echo "yoby: la tarea importada debe ejecutarse en $1, pero el directorio de trabajo es $actual; revisa el checkout o la importación" >&2
	exit 1
fi
`

// ShellQuote devuelve s como un literal de sh entre comillas simples.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func contentName(prefix string, content []byte) string {
	return prefix + "-" + catalog.SHA256Hex(content)[:importedArtifactNameN]
}

func guardName() string { return contentName("guard", []byte(guardScript)) }

func scriptCopyName(task catalog.ImportedTask) string {
	return "script-" + task.FileSHA256()[:importedArtifactNameN]
}

// ImportedTaskDir devuelve el directorio de trabajo de una tarea importada en
// el contenedor: el repositorio de origen o su subdirectorio aprobado.
func ImportedTaskDir(repo string, task catalog.ImportedTask) string {
	dir := path.Join(ContainerRepositoriesDir, repo)
	if task.Dir() != "" {
		dir = path.Join(dir, task.Dir())
	}
	return dir
}

func guardLine(dir string) string {
	return ShellQuote(ContainerImportedDir+"/"+guardName()) + " " + ShellQuote(dir) + " || exit 1"
}

func launcherScript(repo string, task catalog.ImportedTask) []byte {
	return []byte("#!/bin/sh\n# Generado por yoby: lanzador de la tarea importada " + task.Name() + " (ADR-0019).\n" +
		guardLine(ImportedTaskDir(repo, task)) + "\n" +
		"exec " + ShellQuote(ContainerImportedDir+"/"+scriptCopyName(task)) + " \"$@\"\n")
}

// RenderImportedTask devuelve cómo aparece una tarea importada en la capa
// efectiva: con `run`, cada comando lleva delante el guard, y mise conserva el
// orden, el corte al primer fallo y los argumentos del último; con `file`, el
// lanzador ejecuta el guard y después la copia verificada con "$@". No depende
// del checkout: `project lock` y `open` generan la misma capa.
func RenderImportedTask(repo string) catalog.TaskRenderer {
	return func(task catalog.ImportedTask) map[string]any {
		dir := ImportedTaskDir(repo, task)
		table := map[string]any{"dir": dir}
		if task.Description() != "" {
			table["description"] = task.Description()
		}
		if deps := task.Depends(); len(deps) > 0 {
			table["depends"] = deps
		}
		if task.IsFile() {
			table["file"] = ContainerImportedDir + "/" + contentName("task", launcherScript(repo, task))
			return table
		}
		run := make([]any, 0, len(task.Run()))
		for _, cmd := range task.Run() {
			run = append(run, guardLine(dir)+"\n"+cmd)
		}
		table["run"] = run
		table["shell"] = importedInlineShell
		return table
	}
}

// ImportedArtifacts devuelve los archivos de imported/ que necesitan las
// tareas activas: el guard, y por cada tarea de archivo su lanzador y la
// copia de los bytes verificados (scripts, por nombre de tarea).
func ImportedArtifacts(repo string, tasks []catalog.ImportedTask, scripts map[string][]byte) map[string][]byte {
	out := map[string][]byte{}
	if len(tasks) == 0 {
		return out
	}
	out[guardName()] = []byte(guardScript)
	for _, task := range tasks {
		if !task.IsFile() {
			continue
		}
		launcher := launcherScript(repo, task)
		out[contentName("task", launcher)] = launcher
		out[scriptCopyName(task)] = scripts[task.Name()]
	}
	return out
}

// ProjectMise es la capa efectiva del proyecto que publica `open`: el TOML y
// el lockfile, los archivos de imported/ y lo que ya había en esa carpeta.
type ProjectMise struct {
	Layer     catalog.MiseLayer
	Artifacts map[string][]byte
	// Existing es lo observado en imported/: de ahí solo se borran los
	// artefactos de yoby que sobran, después de publicar el TOML.
	Existing ImportedDirState
}

// miseRel e importedRel son las carpetas de las capas y de imported/ del
// workspace, relativas a la raíz del target.
func miseRel(wsID catalog.ID) string     { return path.Join("workspaces", wsID.String(), "mise") }
func importedRel(wsID catalog.ID) string { return path.Join(miseRel(wsID), ImportedDirName) }

// addProjectLayers agrega la publicación de las capas del proyecto y del
// workspace en workspaces/<ws>/mise/: primero los archivos de imported/ que
// necesita la capa nueva, después el TOML, el lockfile y la capa del
// workspace, y al final se borran los artefactos que sobran de imported/, sin
// borrar la carpeta. Todos los pasos están anclados a la raíz del target y no
// siguen enlaces en ningún componente: si alguno es un enlace, el plan falla
// antes de escribir fuera del workspace. Cada escritura y cada borrado es de
// un archivo regular que el ejecutor repone si el plan se revierte (por
// ejemplo, si falla compose): el TOML restaurado nunca apunta a copias
// borradas. Sin configuración efectiva, la capa del proyecto queda vacía y sin
// lockfile; sin mise.lock, se borra el que haya quedado.
func addProjectLayers(p *plan.Plan, rootDir string, wsID, projID catalog.ID, mise ProjectMise) {
	dir := miseRel(wsID)
	importedDir := importedRel(wsID)
	p.Add(plan.AnchoredMkdirStep{Root: rootDir, Rel: dir, Perm: 0o755})
	if len(mise.Artifacts) > 0 {
		p.Add(plan.AnchoredMkdirStep{Root: rootDir, Rel: importedDir, Perm: 0o755})
		for _, name := range slices.Sorted(maps.Keys(mise.Artifacts)) {
			p.Add(plan.AnchoredWriteStep{Root: rootDir, Rel: path.Join(importedDir, name), Data: mise.Artifacts[name], Perm: importedArtifactPerm})
		}
	}
	layer := mise.Layer
	config := []byte{}
	if layer.Config().Exists() {
		config = layer.Config().Content()
	}
	p.Add(plan.AnchoredWriteStep{Root: rootDir, Rel: path.Join(dir, "config.toml"), Data: config, Perm: 0o644})
	lockRel := path.Join(dir, catalog.MiseLockFile)
	if layer.Config().Exists() && layer.Lock().Exists() {
		p.Add(plan.AnchoredWriteStep{Root: rootDir, Rel: lockRel, Data: layer.Lock().Content(), Perm: 0o644})
	} else {
		p.Add(plan.AnchoredRemoveStep{Root: rootDir, Rel: lockRel})
	}
	p.Add(plan.AnchoredWriteStep{
		Root: rootDir,
		Rel:  path.Join(dir, "config.local.toml"),
		Data: RenderWorkspaceLayer(wsID, projID),
		Perm: 0o644,
	})
	for _, name := range mise.Existing.Managed {
		if _, keep := mise.Artifacts[name]; !keep {
			p.Add(plan.AnchoredRemoveStep{Root: rootDir, Rel: path.Join(importedDir, name)})
		}
	}
}

// ImportedDir devuelve la carpeta imported/ del workspace en el target.
func ImportedDir(workspaceDir string) string {
	return filepath.Join(ProjectMiseDir(workspaceDir), ImportedDirName)
}

// ManualProjectMise es la capa del proyecto sin importación ni observación:
// el TOML manual tal cual.
func ManualProjectMise(project catalog.Project) ProjectMise {
	return ProjectMise{Layer: project.Mise()}
}
