package experience

import "strings"

// LocalImageRef es la referencia de la imagen que construye experience/build.sh
// y que usa el canal local (ADR-0016). El prefijo localhost/ evita pulls
// accidentales desde registros públicos como Docker Hub.
const LocalImageRef = "localhost/yoby/experience:dev"

// MainImageRef es la imagen del canal main: la última que publicó el workflow
// de la experiencia con un cambio integrado en main (ADR-0016).
const MainImageRef = publishedRepository + ":main"

// ContractLabel es la etiqueta con la que la imagen de experiencia declara la
// versión del contrato que cumple con yoby (ADR-0013).
const ContractLabel = "dev.yoby.experience.contract"

// ContractVersion es la versión del contrato de la imagen que espera esta
// versión de yoby. Debe coincidir con el LABEL de experience/Dockerfile. La 2
// suma mise, su entorno y la etiqueta de herramientas (ADR-0014); la 3, la
// etiqueta de dotfiles, la lista completa de herramientas, los envoltorios de
// los agentes en el PATH y los padres de sus montajes atravesables (ADR-0016).
const ContractVersion = "3"

// ToolsLabel es la etiqueta con la que la imagen declara las herramientas que
// fija la experiencia: nombres separados por comas (ADR-0014).
const ToolsLabel = "dev.yoby.experience.tools"

// DotfilesLabel es la etiqueta con la que la imagen declara los archivos del
// home a los que aplica defaults: rutas que empiezan con ~/, separadas por
// comas (ADR-0016). Desde el contrato 3 es obligatoria.
const DotfilesLabel = "dev.yoby.experience.dotfiles"

// RelativeWorktreesLabel es la etiqueta con la que la imagen declara que su
// Git admite worktrees con rutas relativas (Git >= 2.48, ADR-0017).
const RelativeWorktreesLabel = "dev.yoby.experience.relative-worktrees"

// RequiredTools son las herramientas que la lista de la imagen debe incluir
// siempre (spec experiencia, "Herramientas declaradas por la experiencia").
var RequiredTools = []string{"git", "mise", "zellij"}

// MiseIgnoredPaths son las carpetas de los repositorios expuestos cuya
// configuración y tareas mise ignora: los repositorios, las lanes y los
// worktrees (ADR-0014, ADR-0046). El compose del workspace también lo fija,
// para las imágenes anteriores a los worktrees.
const MiseIgnoredPaths = "/workspace/repositories:/workspace/lanes:/workspace/worktrees"

// MiseEnv es el entorno de mise que la imagen fija como parte del contrato
// (ADR-0014): la configuración y las tareas de los repositorios, de las lanes
// y de los worktrees se ignoran, solo la capa del proyecto es confiable y mise
// nunca instala por su cuenta. Debe coincidir con los ENV de
// experience/Dockerfile.
var MiseEnv = map[string]string{
	"MISE_IGNORED_CONFIG_PATHS":   MiseIgnoredPaths,
	"MISE_TASK_DISABLE_PATHS":     MiseIgnoredPaths,
	"MISE_TRUSTED_CONFIG_PATHS":   "/workspace/.mise",
	"MISE_AUTO_INSTALL":           "false",
	"MISE_EXEC_AUTO_INSTALL":      "false",
	"MISE_NOT_FOUND_AUTO_INSTALL": "false",
	"MISE_TASK_RUN_AUTO_INSTALL":  "false",
}

// Tools devuelve las herramientas que declara la imagen en sus etiquetas, en
// minúsculas, sin espacios ni elementos vacíos, en el orden de la etiqueta.
// Sin la etiqueta devuelve una lista vacía.
func Tools(labels map[string]string) []string {
	var out []string
	for _, t := range strings.Split(labels[ToolsLabel], ",") {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

// Dotfiles devuelve los archivos del home a los que la imagen aplica defaults,
// según su etiqueta, sin espacios ni elementos vacíos y en el orden de la
// etiqueta. Las rutas conservan las mayúsculas. El segundo valor es false si la
// imagen no declara la etiqueta.
func Dotfiles(labels map[string]string) ([]string, bool) {
	raw, ok := labels[DotfilesLabel]
	if !ok {
		return nil, false
	}
	var out []string
	for _, d := range strings.Split(raw, ",") {
		d = strings.TrimSpace(d)
		if d != "" {
			out = append(out, d)
		}
	}
	return out, true
}

// SupportsRelativeWorktrees informa si la imagen declara soporte para
// worktrees relativos mediante su etiqueta de capacidad (ADR-0017).
func SupportsRelativeWorktrees(labels map[string]string) bool {
	return strings.TrimSpace(labels[RelativeWorktreesLabel]) == "true"
}

// PersistBasesLabel es la etiqueta con la que la imagen declara las bases del
// home que prepara para las carpetas persistentes del perfil: rutas que
// empiezan con ~/, separadas por comas (ADR-0026). Es opcional: sin ella, la
// imagen no admite carpetas persistentes.
const PersistBasesLabel = "dev.yoby.experience.persist-bases"

// GitIdentityLabel es la etiqueta con la que la imagen declara que su
// /etc/gitconfig incluye la identidad de git que yoby monta en /etc/yoby/git
// (ADR-0027). Es opcional.
const GitIdentityLabel = "dev.yoby.experience.git-identity"

// PersistBases devuelve las bases que declara la imagen, relativas al home
// (por ejemplo, .local/share), en el orden de la etiqueta. Descarta los
// elementos vacíos y los que no empiezan con ~/. Sin la etiqueta devuelve una
// lista vacía.
func PersistBases(labels map[string]string) []string {
	var out []string
	for _, b := range strings.Split(labels[PersistBasesLabel], ",") {
		rel, ok := strings.CutPrefix(strings.TrimSpace(b), "~/")
		rel = strings.TrimSuffix(rel, "/")
		if ok && rel != "" {
			out = append(out, rel)
		}
	}
	return out
}

// IncludesGitIdentity informa si la imagen declara que incluye la identidad
// de git (ADR-0027).
func IncludesGitIdentity(labels map[string]string) bool {
	return strings.TrimSpace(labels[GitIdentityLabel]) == "true"
}
