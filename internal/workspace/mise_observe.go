package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/yohanyflores/yoby/internal/catalog"
)

// ImportObservation es lo que `open` lee del checkout para la importación de
// mise del proyecto: el archivo fuente y, por tarea aprobada, su directorio y
// su script. Nunca modifica nada.
type ImportObservation struct {
	// Replaced indica que el repositorio principal ya no es el origen
	// registrado: no se lee nada de su checkout.
	Replaced  bool
	Source    catalog.MiseSource
	SourceErr error
	DirErrs   map[string]error
	Scripts   map[string][]byte
	ScriptErr map[string]error
}

// ObserveImport lee el checkout del workspace con la misma regla que la
// importación: archivos regulares, sin enlaces simbólicos, recorridos desde la
// raíz del target.
func ObserveImport(rootDir string, wsID catalog.ID, project catalog.Project) ImportObservation {
	return ObserveImportFrom(func(repo string) CheckoutReader { return WorkspaceCheckout(rootDir, wsID, repo) }, project)
}

// CheckoutReader lee el checkout de un repositorio sin seguir enlaces: el de
// la máquina actual (Checkout) o el de un target remoto.
type CheckoutReader interface {
	ReadFile(rel string) ([]byte, error)
	CheckDir(rel string) error
}

// ObserveImportFrom es ObserveImport con el checkout que da open(repo).
func ObserveImportFrom(open func(repo string) CheckoutReader, project catalog.Project) ImportObservation {
	imp := project.MiseImport()
	obs := ImportObservation{DirErrs: map[string]error{}, Scripts: map[string][]byte{}, ScriptErr: map[string]error{}}
	if !imp.Exists() {
		return obs
	}
	primary, ok := project.PrimaryRepository()
	if !ok || !imp.Source().Matches(primary) {
		obs.Replaced = true
		return obs
	}
	checkout := open(imp.Source().Repository())
	if data, err := checkout.ReadFile(imp.Source().File()); err != nil {
		obs.SourceErr = err
	} else if parsed, err := catalog.ParseMiseSource(data); err != nil {
		obs.SourceErr = err
	} else {
		obs.Source = parsed
	}
	for _, task := range imp.Tasks() {
		if err := checkout.CheckDir(task.Dir()); err != nil {
			obs.DirErrs[task.Name()] = err
			continue
		}
		if !task.IsFile() {
			continue
		}
		data, err := checkout.ReadFile(task.File())
		if err != nil {
			obs.ScriptErr[task.Name()] = err
			continue
		}
		obs.Scripts[task.Name()] = data
	}
	return obs
}

// ImportAssessment es la evaluación pura de lo observado: qué tareas no se
// pueden activar, los bytes verificados de cada script y los avisos.
type ImportAssessment struct {
	Unavailable map[string]bool
	Scripts     map[string][]byte
	Warnings    []string
}

// AssessImport compara lo aprobado con lo observado en el checkout del
// workspace (spec capas, "Aviso de desincronización de mise"). Solo cuentan
// las diferencias semánticas de las entradas aprobadas: el formato, el orden
// y las entradas no aprobadas no generan avisos.
func AssessImport(wsID catalog.ID, project catalog.Project, obs ImportObservation) ImportAssessment {
	imp := project.MiseImport()
	out := ImportAssessment{Unavailable: map[string]bool{}, Scripts: map[string][]byte{}}
	if !imp.Exists() {
		return out
	}
	src := imp.Source()
	review := fmt.Sprintf("revisa con `yoby project import-mise %s --from %s` o retírala con `yoby project import-mise %s --clear --yes`",
		project.ID(), wsID, project.ID())
	if obs.Replaced {
		var names []string
		for _, t := range imp.Tasks() {
			out.Unavailable[t.Name()] = true
			names = append(names, t.Name())
		}
		msg := fmt.Sprintf("la importación de mise de %s se tomó del repositorio %s, que ya no es el principal del proyecto (cambió su nombre o su URL)",
			project.ID(), src.Repository())
		if len(names) > 0 {
			msg += "; sus tareas importadas quedan fuera: " + strings.Join(names, ", ")
		}
		out.Warnings = append(out.Warnings, msg+"; "+review)
		return out
	}

	where := fmt.Sprintf("repositories/%s/%s en %s", src.Repository(), src.File(), wsID)
	if obs.SourceErr != nil {
		out.Warnings = append(out.Warnings, fmt.Sprintf(
			"no se puede verificar el origen de la importación de mise de %s (%s: %v); quedan sin contrastar %s; se conserva lo aprobado; %s",
			project.ID(), where, obs.SourceErr, approvedEntries(imp), review))
	} else if diffs := sourceDifferences(imp, obs.Source); len(diffs) > 0 {
		out.Warnings = append(out.Warnings, fmt.Sprintf(
			"%s difiere de la importación de mise aprobada para %s: %s; se mantiene lo aprobado; %s",
			where, project.ID(), strings.Join(diffs, "; "), review))
	}

	var excluded []string
	for _, task := range imp.Tasks() {
		name := task.Name()
		if err, ok := obs.DirErrs[name]; ok {
			out.Unavailable[name] = true
			excluded = append(excluded, fmt.Sprintf("%s (directorio %s: %v)", name, displayDir(task.Dir()), err))
			continue
		}
		if !task.IsFile() {
			continue
		}
		if err, ok := obs.ScriptErr[name]; ok {
			out.Unavailable[name] = true
			reason := "no se puede verificar"
			if errors.Is(err, fs.ErrNotExist) {
				reason = "no existe"
			}
			excluded = append(excluded, fmt.Sprintf("%s (el script %s %s: %v)", name, task.File(), reason, err))
			continue
		}
		data := obs.Scripts[name]
		if catalog.SHA256Hex(data) != task.FileSHA256() {
			out.Unavailable[name] = true
			excluded = append(excluded, fmt.Sprintf("%s (el script %s cambió respecto de la huella aprobada)", name, task.File()))
			continue
		}
		out.Scripts[name] = data
	}
	if len(excluded) > 0 {
		out.Warnings = append(out.Warnings, fmt.Sprintf(
			"tareas importadas de %s que quedan fuera en %s: %s; %s",
			project.ID(), wsID, strings.Join(excluded, "; "), review))
	}
	return out
}

// approvedEntries enumera las herramientas y tareas aprobadas, para los avisos.
func approvedEntries(imp catalog.MiseImport) string {
	var parts []string
	if tools := imp.Tools(); len(tools) > 0 {
		names := make([]string, len(tools))
		for i, t := range tools {
			names[i] = t.Key()
		}
		parts = append(parts, "las herramientas "+strings.Join(names, ", "))
	}
	if tasks := imp.Tasks(); len(tasks) > 0 {
		names := make([]string, len(tasks))
		for i, t := range tasks {
			names[i] = t.Name()
		}
		parts = append(parts, "las tareas "+strings.Join(names, ", "))
	}
	return strings.Join(parts, " y ")
}

func displayDir(dir string) string {
	if dir == "" {
		return "."
	}
	return dir
}

// sourceDifferences describe, por entrada aprobada, lo que cambió en el
// origen: entradas ausentes, valores distintos o que dejaron de ser
// importables. La huella del script se compara aparte.
func sourceDifferences(imp catalog.MiseImport, src catalog.MiseSource) []string {
	var diffs []string
	for _, approved := range imp.Tools() {
		i := slices.IndexFunc(src.Tools, func(t catalog.MiseSourceTool) bool { return t.Key == approved.Key() })
		switch {
		case i < 0:
			diffs = append(diffs, fmt.Sprintf("la herramienta %s ya no está", approved.Key()))
		case src.Tools[i].Reason != "":
			diffs = append(diffs, fmt.Sprintf("la herramienta %s ya no es importable (%s)", approved.Key(), src.Tools[i].Reason))
		case !src.Tools[i].Tool.Equal(approved):
			diffs = append(diffs, fmt.Sprintf("la herramienta %s pide %s y lo aprobado es %s",
				approved.Key(), strings.Join(src.Tools[i].Tool.Versions(), ", "), strings.Join(approved.Versions(), ", ")))
		}
	}
	for _, approved := range imp.Tasks() {
		i := slices.IndexFunc(src.Tasks, func(t catalog.MiseSourceTask) bool { return t.Name == approved.Name() })
		switch {
		case i < 0:
			diffs = append(diffs, fmt.Sprintf("la tarea %s ya no está", approved.Name()))
		case src.Tasks[i].Reason != "":
			diffs = append(diffs, fmt.Sprintf("la tarea %s ya no es importable (%s)", approved.Name(), src.Tasks[i].Reason))
		case !src.Tasks[i].Task.WithFileSHA256(approved.FileSHA256()).Equal(approved):
			diffs = append(diffs, fmt.Sprintf("la tarea %s cambió", approved.Name()))
		}
	}
	return diffs
}

// ImportedDirState es lo observado en imported/ del workspace: los archivos
// regulares con nombre de artefacto de yoby, los únicos que la limpieza puede
// borrar.
type ImportedDirState struct {
	Managed []string
}

// isManagedArtifact indica si name tiene la forma de un archivo de imported/
// que genera yoby: guard-, task- o script- y 16 dígitos hexadecimales.
func isManagedArtifact(name string) bool {
	prefix, hash, ok := strings.Cut(name, "-")
	if !ok || (prefix != "guard" && prefix != "task" && prefix != "script") || len(hash) != importedArtifactNameN {
		return false
	}
	for i := 0; i < len(hash); i++ {
		if c := hash[i]; !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// ObserveImportedDir observa imported/ del workspace recorriendo
// workspaces/<ws>/mise/imported desde la raíz del target sin seguir enlaces.
// Si falta, no hay nada; si algún componente es un enlace u otra cosa que no
// es una carpeta real, falla antes de modificar nada.
func ObserveImportedDir(rootDir string, wsID catalog.ID) (ImportedDirState, error) {
	fd, err := openAnchored(rootDir, nil, "", strings.Split(importedRel(wsID), "/"))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ImportedDirState{}, nil
		}
		return ImportedDirState{}, fmt.Errorf("%s: %w; bórralo y vuelve a abrir el workspace", filepath.Join(rootDir, importedRel(wsID)), err)
	}
	defer syscall.Close(fd)
	dfd, err := syscall.Openat(fd, ".", syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return ImportedDirState{}, fmt.Errorf("no se pudo leer %s: %w", filepath.Join(rootDir, importedRel(wsID)), err)
	}
	dir := os.NewFile(uintptr(dfd), importedRel(wsID))
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return ImportedDirState{}, fmt.Errorf("no se pudo leer %s: %w", filepath.Join(rootDir, importedRel(wsID)), err)
	}
	var state ImportedDirState
	for _, e := range entries {
		if e.Type().IsRegular() && isManagedArtifact(e.Name()) {
			state.Managed = append(state.Managed, e.Name())
		}
	}
	slices.Sort(state.Managed)
	return state, nil
}

// ImportLayerWarnings describe las entradas importadas desplazadas por la
// configuración manual y las tareas que quedaron fuera en cascada.
func ImportLayerWarnings(project catalog.Project, eff catalog.EffectiveProjectMise) []string {
	var warnings []string
	if displaced := eff.Displaced(); len(displaced) > 0 {
		var parts []string
		for _, d := range displaced {
			kind := "la herramienta"
			if d.Kind == catalog.MiseEntryTask {
				kind = "la tarea"
			}
			parts = append(parts, fmt.Sprintf("%s %s (por %s)", kind, d.Name, d.By))
		}
		warnings = append(warnings, fmt.Sprintf(
			"%s tiene prioridad y desplaza entradas importadas: %s", project.Mise().ConfigPath(), strings.Join(parts, ", ")))
	}
	if excluded := eff.Excluded(); len(excluded) > 0 {
		var parts []string
		for _, e := range excluded {
			parts = append(parts, fmt.Sprintf("%s (necesita %s)", e.Task, e.Dependency))
		}
		warnings = append(warnings, fmt.Sprintf(
			"tareas importadas de %s que quedan fuera porque una dependencia no está disponible: %s",
			project.ID(), strings.Join(parts, ", ")))
	}
	return warnings
}
