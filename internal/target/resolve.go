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

// Resolve clasifica t según local.ThisTarget y, si corresponde a la máquina actual,
// expande "~/" en su raíz usando homeDir.
func Resolve(t catalog.Target, local config.LocalConfig, homeDir string) Resolved {
	id := t.ID().String()
	if local.ThisTarget != "" && local.ThisTarget == id {
		root := filepath.Clean(config.ExpandHome(t.Root(), homeDir))
		return Resolved{
			Target:  t,
			Kind:    KindThisMachine,
			RootDir: root,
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
			"el target %q no se puede alcanzar porque no declara alias SSH y esta máquina no tiene this_target en local.toml; si esta máquina es %q, declara `this_target = %q` en local.toml",
			id, id, id,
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

// WorkspaceDir devuelve la ruta del directorio del workspace dentro de la raíz resuelta.
func (r Resolved) WorkspaceDir(workspaceID catalog.ID) string {
	return filepath.Join(r.RootDir, "workspaces", workspaceID.String())
}

// IdentityAgentDir devuelve la ruta del directorio del agente de una identidad en el target.
func (r Resolved) IdentityAgentDir(identityID catalog.ID) string {
	return filepath.Join(r.RootDir, "user", "identities", identityID.String(), "agent")
}
