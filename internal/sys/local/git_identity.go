package local

import (
	"context"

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
