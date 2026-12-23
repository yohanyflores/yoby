package target

import (
	"fmt"
	"path/filepath"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
)

// Kind clasifica cómo alcanza yoby a un target desde la máquina actual.
type Kind string

const (
	// KindThisMachine indica que el target coincide con this_target en local.toml.
	KindThisMachine Kind = "this_machine"
	// KindRemote indica que el target es otra máquina alcanzable por su alias SSH.
	KindRemote Kind = "remote"
	// KindUnreachable indica que el target es otra máquina y no declara alias SSH.
	KindUnreachable Kind = "unreachable"
)

// Resolved describe el resultado puro de resolver un target contra local.toml.
type Resolved struct {
	Target  catalog.Target
	Kind    Kind
	RootDir string
	SSH     string
	Reason  string
}

// Resolve clasifica t según local.ThisTarget y expande su raíz con homeDir.
// Equivale a Classify seguido de Expand; sirve cuando el home del target ya
// se conoce (la máquina actual, los tests).
func Resolve(t catalog.Target, local config.LocalConfig, homeDir string) Resolved {
	return Classify(t, local).Expand(homeDir)
}

// Classify clasifica t según local.ThisTarget, sin E/S: máquina actual,
// remoto (con alias SSH) o inalcanzable. La raíz queda sin resolver hasta
// Expand, que necesita el home del usuario en el target (ADR-0023).
func Classify(t catalog.Target, local config.LocalConfig) Resolved {
	id := t.ID().String()
	if local.ThisTarget != "" && local.ThisTarget == id {
		return Resolved{
			Target: t,
			Kind:   KindThisMachine,
		}
	}

	if t.SSH() != "" {
		return Resolved{
			Target: t,
			Kind:   KindRemote,
			SSH:    t.SSH(),
			Reason: fmt.Sprintf("el target %q es remoto (alias SSH %q) y los targets remotos todavía no están soportados", id, t.SSH()),
		}
	}

	var reason string
	if local.ThisTarget == "" {
		reason = fmt.Sprintf(
			"el target %q no se puede alcanzar porque no declara alias SSH y esta máquina no tiene this_target en local.toml; si esta máquina es %q, declara `this_target = %q` en local.toml con `yoby target edit %s --this-machine`",
			id, id, id, id,
		)
	} else {
		reason = fmt.Sprintf(
			"el target %q es otra máquina (esta máquina es %q) y no declara alias SSH",
			id, local.ThisTarget,
		)
	}
	return Resolved{
		Target: t,
		Kind:   KindUnreachable,
		Reason: reason,
	}
}

// Expand devuelve r con la raíz expandida ("~/" con homeDir, el home del
// usuario en el target) y limpia. Un target inalcanzable no tiene raíz.
func (r Resolved) Expand(homeDir string) Resolved {
	if r.Kind == KindUnreachable {
		return r
	}
	r.RootDir = filepath.Clean(config.ExpandHome(r.Target.Root(), homeDir))
	return r
}

// WorkspaceDir devuelve la ruta del directorio del workspace dentro de la raíz resuelta.
func (r Resolved) WorkspaceDir(workspaceID catalog.ID) string {
	return filepath.Join(r.RootDir, "workspaces", workspaceID.String())
}

// IdentityDir devuelve la carpeta del perfil de identidad en el target
// (user/identities/<perfil>/), donde guardan su sesión los agentes de código.
// El contenedor la monta con escritura.
func (r Resolved) IdentityDir(identityID catalog.ID) string {
	return filepath.Join(r.RootDir, "user", "identities", identityID.String())
}

// SSHAgentDir devuelve la carpeta del agente SSH del perfil en el target
// (user/ssh-agents/<perfil>/). Está fuera de la carpeta del perfil, que el
// contenedor monta con escritura, para que no pueda reemplazarla por un enlace
// (ADR-0022).
func (r Resolved) SSHAgentDir(identityID catalog.ID) string {
	return filepath.Join(r.RootDir, "user", "ssh-agents", identityID.String())
}
