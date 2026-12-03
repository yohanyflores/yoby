package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

// Rutas de las capas de mise dentro del contenedor (ADR-0014).
const (
	ContainerMiseDataDir    = "/home/yoby/.local/share/mise"
	ContainerProfileMiseDir = "/home/yoby/.config/mise"
	ContainerProjectMiseDir = "/workspace/.mise"

	// InstallLockFile es el archivo sobre el que `flock` serializa las
	// instalaciones de todos los workspaces del target, que comparten
	// user/mise/: los candados de mise viven en la caché de cada contenedor.
	InstallLockFile = ContainerMiseDataDir + "/.yoby-install.lock"

	// LayersWorkDir es la carpeta desde la que se aplican las capas.
	LayersWorkDir = "/workspace"
)

// Índices de los pasos del plan de las capas, para que commands traduzca el
// paso que falló a su código de error.
const (
	LayersInstallStep = 0
	LayersApplyStep   = 1
)

// ToolName lleva una clave de [tools] a su nombre (ADR-0014): sin las opciones
// entre corchetes y, de lo que queda, lo que hay después del último `:` y de la
// última `/`, en minúsculas. Con los backends de plugins (asdf:, vfox:) es el
// nombre del plugin.
func ToolName(key string) string {
	name := key
	if i := strings.IndexByte(name, '['); i >= 0 {
		name = name[:i]
	}
	if i := strings.LastIndexByte(name, ':'); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	return strings.ToLower(strings.TrimSpace(name))
}

func toolNameSet(keys []string) map[string]bool {
	set := make(map[string]bool, len(keys))
	for _, k := range keys {
		set[ToolName(k)] = true
	}
	return set
}

// sharedNames devuelve, ordenados y sin repetir, los nombres de as que también
// están en bs (comparando nombres normalizados).
func sharedNames(as, bs []string) []string {
	other := toolNameSet(bs)
	seen := map[string]bool{}
	var out []string
	for _, k := range as {
		n := ToolName(k)
		if other[n] && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// ProfileExperienceConflicts devuelve las herramientas del perfil que ya fija
// la experiencia, por nombre (spec capas, "Perfil sin herramientas de la experiencia").
func ProfileExperienceConflicts(profileTools, experienceTools []string) []string {
	return sharedNames(profileTools, experienceTools)
}

// SharedTools devuelve las herramientas que declaran a la vez el perfil y el
// proyecto, por nombre, para el aviso de `yoby open`.
func SharedTools(profileTools, projectTools []string) []string {
	return sharedNames(profileTools, projectTools)
}

// MissingFromLock devuelve las claves de la configuración de la capa cuyo
// nombre no tiene entrada en su lockfile, o todas si no hay lockfile.
func MissingFromLock(layer catalog.MiseLayer) []string {
	tools := layer.Config().Tools()
	if !layer.Lock().Exists() {
		return tools
	}
	locked := toolNameSet(layer.Lock().Tools())
	var missing []string
	for _, k := range tools {
		if !locked[ToolName(k)] {
			missing = append(missing, k)
		}
	}
	return missing
}

// ProfileDir y MiseDataDir devuelven las carpetas del target que comparten
// todos los workspaces: user/profile/ y user/mise/.
func ProfileDir(rootDir string) string  { return filepath.Join(rootDir, "user", "profile") }
func MiseDataDir(rootDir string) string { return filepath.Join(rootDir, "user", "mise") }

// ProjectMiseDir devuelve la carpeta de las capas del proyecto y del workspace.
func ProjectMiseDir(workspaceDir string) string { return filepath.Join(workspaceDir, "mise") }

// RenderWorkspaceLayer genera `config.local.toml`, la capa del workspace, con
// YOBY_WORKSPACE y YOBY_PROJECT. Los identificadores están en kebab-case, así
// que van entre comillas sin escapar nada.
func RenderWorkspaceLayer(wsID, projID catalog.ID) []byte {
	return []byte(fmt.Sprintf(`# Generado por yoby en cada `+"`yoby open`"+`: capa del workspace (ADR-0014).
[env]
YOBY_WORKSPACE = %q
YOBY_PROJECT = %q
`, wsID.String(), projID.String()))
}

// addProjectLayers agrega la escritura atómica de las capas del proyecto y del
// workspace en workspaces/<ws>/mise/. Sin mise.toml, la capa del proyecto
// queda vacía y sin lockfile; sin mise.lock, se borra el que haya quedado.
func addProjectLayers(p *plan.Plan, wsDir string, wsID catalog.ID, project catalog.Project) {
	dir := ProjectMiseDir(wsDir)
	layer := project.Mise()
	config := []byte{}
	if layer.Config().Exists() {
		config = layer.Config().Content()
	}
	p.Add(plan.WriteBytesStep{Path: filepath.Join(dir, "config.toml"), Data: config, Perm: 0o644})
	lockPath := filepath.Join(dir, catalog.MiseLockFile)
	if layer.Config().Exists() && layer.Lock().Exists() {
		p.Add(plan.WriteBytesStep{Path: lockPath, Data: layer.Lock().Content(), Perm: 0o644})
	} else {
		p.Add(plan.RemoveStep{Path: lockPath})
	}
	p.Add(plan.WriteBytesStep{
		Path: filepath.Join(dir, "config.local.toml"),
		Data: RenderWorkspaceLayer(wsID, project.ID()),
		Perm: 0o644,
	})
}

// EntryKind es el tipo de una entrada observada en un árbol de archivos.
type EntryKind int

const (
	EntryFile EntryKind = iota + 1
	EntryDir
	// EntryOther es cualquier otra cosa (un enlace simbólico, un socket): en
	// la copia del perfil siempre se borra.
	EntryOther
)

// TreeEntry es un archivo, una carpeta u otra cosa observada en un árbol.
type TreeEntry struct {
	Kind EntryKind
	Data []byte
	Perm fs.FileMode
}

// Tree es un árbol de archivos observado, con rutas relativas y barras.
type Tree map[string]TreeEntry

// ObserveTree lee el árbol bajo dir sin seguir enlaces simbólicos. Las entradas
// para las que skip devuelve true no se incluyen (ni lo que tienen dentro). Si
// dir no existe devuelve un árbol vacío.
func ObserveTree(dir string, skip func(rel string, d fs.DirEntry) bool) (Tree, error) {
	tree := Tree{}
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return tree, nil
	}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if skip != nil && skip(rel, d) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		switch {
		case d.IsDir():
			tree[rel] = TreeEntry{Kind: EntryDir}
		case d.Type().IsRegular():
			info, err := d.Info()
			if err != nil {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			tree[rel] = TreeEntry{Kind: EntryFile, Data: data, Perm: info.Mode().Perm()}
		default:
			tree[rel] = TreeEntry{Kind: EntryOther}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer %s: %w", dir, err)
	}
	return tree, nil
}

// SkipGitkeep descarta los `.gitkeep` del perfil del catálogo.
func SkipGitkeep(rel string, d fs.DirEntry) bool {
	return !d.IsDir() && filepath.Base(rel) == ".gitkeep"
}

// profileFilePerm es el permiso de la copia de un archivo del perfil: se
// conserva solo si es ejecutable.
func profileFilePerm(catalogPerm fs.FileMode) fs.FileMode {
	if catalogPerm&0o111 != 0 {
		return 0o755
	}
	return 0o644
}

// PlanProfileSync arma el plan que deja user/profile/ igual que el perfil del
// catálogo (want, ya sin .gitkeep), a partir de lo observado en user/profile/
// (have). Es un plan aparte del de `open` porque todos los workspaces del
// target comparten esa carpeta: commands observa y aplica con el candado del
// perfil tomado, para que dos aperturas no lean ni borren los temporales de la
// escritura atómica de la otra.
func PlanProfileSync(rootDir string, want, have Tree) plan.Plan {
	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: rootDir, Perm: 0o700},
		plan.MkdirStep{Path: ProfileDir(rootDir), Perm: 0o700},
	)
	addProfileSync(&p, ProfileDir(rootDir), want, have)
	return p
}

// addProfileSync agrega los pasos que dejan dest igual que want, a partir de
// lo observado en dest (have): primero borra lo que ya no está o cambió de
// tipo, después crea las carpetas y escribe los archivos nuevos o cambiados
// (contenido o permiso).
func addProfileSync(p *plan.Plan, dest string, want, have Tree) {
	full := func(rel string) string { return filepath.Join(dest, filepath.FromSlash(rel)) }

	// Borrados, de afuera hacia adentro: lo que está dentro de una carpeta
	// borrada ya no hace falta.
	var removed []string
	for _, rel := range sortedKeys(have) {
		if underAny(rel, removed) {
			continue
		}
		h := have[rel]
		w, ok := want[rel]
		if ok && w.Kind == h.Kind && h.Kind != EntryOther {
			continue
		}
		p.Add(plan.RemoveStep{Path: full(rel), Recursive: h.Kind == EntryDir})
		removed = append(removed, rel)
	}

	for _, rel := range sortedKeys(want) {
		w := want[rel]
		h, ok := have[rel]
		present := ok && !underAny(rel, removed) && !slices.Contains(removed, rel)
		switch w.Kind {
		case EntryDir:
			if !present {
				p.Add(plan.MkdirStep{Path: full(rel), Perm: 0o755})
			}
		case EntryFile:
			perm := profileFilePerm(w.Perm)
			if present && h.Kind == EntryFile && h.Perm == perm && bytes.Equal(h.Data, w.Data) {
				continue
			}
			p.Add(plan.WriteBytesStep{Path: full(rel), Data: bytes.Clone(w.Data), Perm: perm})
		}
	}
}

func sortedKeys(t Tree) []string {
	keys := make([]string, 0, len(t))
	for k := range t {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func underAny(rel string, dirs []string) bool {
	for _, d := range dirs {
		if strings.HasPrefix(rel, d+"/") {
			return true
		}
	}
	return false
}

// LayersPlan arma el plan que aplica las capas con el contenedor listo
// (ADR-0014): instala las herramientas de los lockfiles dentro de un `flock`
// compartido por los workspaces del target y aplica los dotfiles, como `yoby`
// y desde /workspace. Devuelve false, sin plan, si el contenedor no usa la
// imagen de experiencia actual: puede no traer mise o traer otra versión.
func LayersPlan(ready Container, imageID string) (plan.Plan, bool) {
	if ready.ImageID != imageID {
		return plan.Plan{}, false
	}
	var p plan.Plan
	p.Add(
		plan.ExecStep{
			Container: ready.ID,
			User:      ContainerRemoteUser,
			WorkDir:   LayersWorkDir,
			Args:      []string{"flock", InstallLockFile, "mise", "install", "--locked"},
		},
		plan.ExecStep{
			Container: ready.ID,
			User:      ContainerRemoteUser,
			WorkDir:   LayersWorkDir,
			Args:      []string{"mise", "dot", "apply", "--yes", "--force"},
		},
	)
	return p, true
}
