package experience

import "strings"

// DefaultImageRef es la referencia local de la imagen de experiencia que espera
// esta versión de yoby. El prefijo localhost/ evita pulls accidentales desde
// registros públicos como Docker Hub.
const DefaultImageRef = "localhost/yoby/experience:dev"

// ContractLabel es la etiqueta con la que la imagen de experiencia declara la
// versión del contrato que cumple con yoby (ADR-0013).
const ContractLabel = "dev.yoby.experience.contract"

// ContractVersion es la versión del contrato de la imagen que espera esta
// versión de yoby. Debe coincidir con el LABEL de experience/Dockerfile. La 2
// suma mise, su entorno y la etiqueta de herramientas (ADR-0014).
const ContractVersion = "2"

// ToolsLabel es la etiqueta con la que la imagen declara las herramientas que
// fija la experiencia: nombres separados por comas (ADR-0014).
const ToolsLabel = "dev.yoby.experience.tools"

// RequiredTools son las herramientas que la lista de la imagen debe incluir
// siempre (spec experiencia, "Herramientas declaradas por la experiencia").
var RequiredTools = []string{"git", "mise", "zellij"}

// MiseEnv es el entorno de mise que la imagen fija como parte del contrato
// (ADR-0014): la configuración y las tareas de los repositorios y de las lanes
// se ignoran, solo la capa del proyecto es confiable y mise nunca instala por
// su cuenta. Debe coincidir con los ENV de experience/Dockerfile.
var MiseEnv = map[string]string{
	"MISE_IGNORED_CONFIG_PATHS":   "/workspace/repositories:/workspace/lanes",
	"MISE_TASK_DISABLE_PATHS":     "/workspace/repositories:/workspace/lanes",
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
