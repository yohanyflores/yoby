package local

import (
	"context"
	"strings"
	"unicode"

	"github.com/yohanyflores/yoby/internal/sys/git"
)

// Lecturas de la identidad de Git del usuario en el target. Es uno de los
// pocos archivos donde se da permiso al ejecutor del target: ninguna toca un
// repositorio expuesto (ADR-0021, regla de archtest).

// CheckGitIdentity verifica antes de modificar el disco si git tiene configurados
// user.name y user.email.
func CheckGitIdentity(ctx context.Context) error {
	return git.CheckIdentity(git.AllowTargetExecution(ctx))
}

// CheckGitIdentityIn verifica si git tiene configurados user.name y user.email
// considerando la configuración del repositorio en dir.
func CheckGitIdentityIn(ctx context.Context, dir string) error {
	return git.CheckIdentityIn(git.AllowTargetExecution(ctx), dir)
}

// ReadGlobalGitIdentity lee en el target la identidad global del usuario
// (`user`, `author` y `committer`, nombre y correo) para pasarla en el saludo
// del relevo Git (ADR-0021).
func ReadGlobalGitIdentity(ctx context.Context) (GitRelayIdentity, error) {
	id, err := git.ReadGlobalIdentity(git.AllowTargetExecution(ctx))
	if err != nil {
		return GitRelayIdentity{}, err
	}
	return GitRelayIdentity{
		UserName:       id.UserName,
		UserEmail:      id.UserEmail,
		AuthorName:     id.AuthorName,
		AuthorEmail:    id.AuthorEmail,
		CommitterName:  id.CommitterName,
		CommitterEmail: id.CommitterEmail,
	}, nil
}

// HostGitIdentity es el user.name y el user.email de la configuración global
// de git de la máquina que ejecuta yoby (ADR-0027). Cualquiera puede faltar.
type HostGitIdentity struct {
	Name  string
	Email string
}

// ReadHostGitIdentity lee la identidad global de git de esta máquina (las dos
// fuentes globales, con sus include), para la identidad de git del workspace
// cuando el perfil de identidad no declara la suya. Devuelve solo user.name y
// user.email, e ignora un valor con caracteres de control (ADR-0027).
func ReadHostGitIdentity(ctx context.Context) (HostGitIdentity, error) {
	name, email, err := git.ReadHostIdentity(git.AllowTargetExecution(ctx))
	if err != nil {
		return HostGitIdentity{}, err
	}
	clean := func(v string) string {
		if strings.ContainsFunc(v, unicode.IsControl) {
			return ""
		}
		return v
	}
	return HostGitIdentity{Name: clean(name), Email: clean(email)}, nil
}
