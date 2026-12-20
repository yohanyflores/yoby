package commands

import (
	"context"
	"fmt"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// openEnvironment son las entradas del plan de open que salen del perfil y
// de la identidad: las carpetas persistentes (ADR-0026) y la identidad de git
// (ADR-0027). Se resuelven una vez por comando y van iguales a todas las
// llamadas a PlanOpen y PlanOpenPublish de open y de lane open, para que el
// hash de la primera fase sea el de la configuración publicada y git/config
// no quede vacío (diseño, decisión 3).
type openEnvironment struct {
	persist []catalog.PersistDir
	git     workspace.GitIdentity
}

// resolveOpenEnvironment toma las carpetas persistentes del perfil y la
// identidad de git: el [git] del perfil de identidad del workspace o, si no
// lo declara, la identidad global de git del host. Si no se puede leer la del
// host, sigue sin identidad y lo avisa.
func resolveOpenEnvironment(ctx context.Context, deps openDeps, cat catalog.Catalog, ws catalog.Workspace) (openEnvironment, []string) {
	env := openEnvironment{persist: cat.Profile().Persist()}
	if id, ok := cat.Identities()[ws.Identity()].Git(); ok {
		env.git = workspace.GitIdentity{Name: id.Name(), Email: id.Email()}
		return env, nil
	}
	if deps.readHostGitIdentity == nil {
		return env, nil
	}
	host, err := deps.readHostGitIdentity(ctx)
	if err != nil {
		return env, []string{fmt.Sprintf("no se pudo leer la identidad global de git de esta máquina, así que %s no tendrá identidad de git puesta por yoby: %v", ws.ID(), err)}
	}
	env.git = workspace.GitIdentity{Name: host.Name, Email: host.Email}
	return env, nil
}

// planInput completa in con las carpetas persistentes y la identidad de git.
func (e openEnvironment) planInput(in workspace.OpenPlanInput) workspace.OpenPlanInput {
	in.Persist = e.persist
	in.GitIdentity = e.git
	return in
}

// gitIdentityWarning avisa que la identidad de git no se aplica porque la
// experiencia no la incluye, si hay una identidad que aplicar (spec
// workspaces, «Experiencia que no incluye la identidad de git»).
func (e openEnvironment) gitIdentityWarning(wsID catalog.ID, labels map[string]string, upgradeTarget string) string {
	if workspace.RenderGitIdentity(e.git) == "" || experience.IncludesGitIdentity(labels) {
		return ""
	}
	return fmt.Sprintf(
		"la identidad de git de %s no se aplica porque su experiencia no la incluye; ejecuta `yoby experience upgrade %s%s` para revisarla",
		wsID, wsID, upgradeTarget)
}
