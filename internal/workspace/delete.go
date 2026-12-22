package workspace

import (
	"fmt"
	"path"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
)

// Núcleo del borrado de un workspace (ADR-0033): qué se perdería y qué
// confirmación hace falta. Lo observa el target; aquí solo se decide.

// UnpushedWork son los commits de una rama local, o de un HEAD separado, que no
// están en ninguna rama remota conocida.
type UnpushedWork struct {
	// Branch está vacía en un HEAD separado.
	Branch  string `json:"branch,omitempty"`
	Commits int    `json:"commits"`
}

// CheckoutWork es lo que se perdería en un repositorio de repositories/ o en un
// worktree de una lane. Las ramas y los stashes se informan una sola vez por
// repositorio, aunque los use una lane.
type CheckoutWork struct {
	Repository string `json:"repository"`
	Lane       string `json:"lane,omitempty"`
	// Path es la carpeta dentro del workspace.
	Path string `json:"path"`
	// Changes son los archivos sin commitear y Hidden los marcados en el índice
	// para que Git no mire sus cambios.
	Changes  int            `json:"changes"`
	Hidden   int            `json:"hidden"`
	Unpushed []UnpushedWork `json:"unpushed"`
	Stashes  int            `json:"stashes"`
	// Ignored son las entradas que ignora Git; no son trabajo en riesgo.
	Ignored int `json:"ignored"`
	// Unreviewed es por qué no se pudo revisar entero; vacío si se pudo.
	Unreviewed string `json:"unreviewed,omitempty"`
}

// AtRisk dice si borrar el checkout perdería trabajo. Lo que no se pudo revisar
// entero cuenta.
func (c CheckoutWork) AtRisk() bool {
	return c.Changes > 0 || c.Hidden > 0 || len(c.Unpushed) > 0 || c.Stashes > 0 || c.Unreviewed != ""
}

// Label nombra el checkout para la persona.
func (c CheckoutWork) Label() string {
	label := c.Repository
	if c.Lane != "" {
		label += " (lane " + c.Lane + ")"
	}
	usual := path.Join("repositories", c.Repository)
	if c.Lane != "" {
		usual = path.Join("lanes", c.Lane, c.Repository)
	}
	if c.Path != usual {
		label += " (" + c.Path + ")"
	}
	return label
}

// Risks describe, uno por elemento, lo que se perdería.
func (c CheckoutWork) Risks() []string {
	var out []string
	if c.Changes > 0 {
		out = append(out, countOf(c.Changes, "archivo sin commitear", "archivos sin commitear"))
	}
	if c.Hidden > 0 {
		out = append(out, countOf(c.Hidden, "archivo marcado en el índice para ocultar sus cambios", "archivos marcados en el índice para ocultar sus cambios"))
	}
	for _, u := range c.Unpushed {
		where := "de " + u.Branch
		if u.Branch == "" {
			where = "de un HEAD separado"
		}
		out = append(out, countOf(u.Commits, "commit", "commits")+" "+where+" sin subir")
	}
	if c.Stashes > 0 {
		out = append(out, countOf(c.Stashes, "stash", "stashes"))
	}
	if c.Unreviewed != "" {
		out = append(out, "no se pudo revisar entero: "+c.Unreviewed)
	}
	return out
}

func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// WorkReview es lo que hay en la carpeta de un workspace antes de borrarla.
type WorkReview struct {
	Checkouts []CheckoutWork `json:"repositories"`
	// Lanes son las lanes que hay en lanes/, también las vacías.
	Lanes []string `json:"lanes"`
	// Inbox es cuántos archivos regulares hay en inbox/, como los lista
	// `yoby inbox list`.
	Inbox int `json:"inbox_files"`
	// Sandbox y Services dicen si esas carpetas tienen contenido.
	Sandbox  bool `json:"sandbox"`
	Services bool `json:"services"`
	// Leftover dice si queda la carpeta de un borrado anterior que se cortó.
	Leftover bool `json:"leftover"`
}

// AtRisk dice si borrar el workspace perdería trabajo.
func (r WorkReview) AtRisk() bool {
	for _, c := range r.Checkouts {
		if c.AtRisk() {
			return true
		}
	}
	return false
}

// DeletingName es el nombre, dentro de workspaces/, con el que se aparta la
// carpeta de un workspace para borrarla. Queda reservado para yoby.
func DeletingName(id catalog.ID) string { return ".deleting-" + id.String() }

// DeleteMode es cómo se pidió el borrado.
type DeleteMode struct {
	// Interactive dice que se puede preguntar: hay terminal y no es --json.
	Interactive bool
	// Yes es --yes, y Discard, --discard-work con el nombre del workspace.
	Yes     bool
	Discard bool
}

// DeleteDecision es qué hacer después de revisar.
type DeleteDecision int

const (
	// DeleteReport solo informa la revisión.
	DeleteReport DeleteDecision = iota
	// DeleteAskYes pide un sí o no, y DeleteAskName, el nombre del workspace.
	DeleteAskYes
	DeleteAskName
	// DeleteProceed borra sin preguntar.
	DeleteProceed
	// DeleteRefuse se niega: hay trabajo en riesgo y no se pidió descartarlo.
	DeleteRefuse
)

// DecideDelete elige la confirmación proporcional al riesgo (ADR-0033).
func DecideDelete(atRisk bool, m DeleteMode) DeleteDecision {
	confirmed := m.Yes && (!atRisk || m.Discard)
	switch {
	case confirmed:
		return DeleteProceed
	case m.Interactive && atRisk:
		return DeleteAskName
	case m.Interactive:
		return DeleteAskYes
	case m.Yes:
		return DeleteRefuse
	}
	return DeleteReport
}

// HostCheckoutPath devuelve la ruta en el target de una ruta que informa Git,
// que dentro del contenedor empieza con /workspace/. ok es false si no cae en
// repositories/ ni en lanes/.
func HostCheckoutPath(gitPath, reposDir, lanesDir string) (hostPath, rel string, ok bool) {
	for _, base := range []struct{ from, to, name string }{
		{reposDir, reposDir, "repositories"},
		{lanesDir, lanesDir, "lanes"},
		{ContainerRepositoriesDir, reposDir, "repositories"},
		{ContainerLanesDir, lanesDir, "lanes"},
	} {
		if sub, found := strings.CutPrefix(path.Clean(gitPath), base.from+"/"); found {
			return path.Join(base.to, sub), path.Join(base.name, sub), true
		}
	}
	return "", "", false
}
