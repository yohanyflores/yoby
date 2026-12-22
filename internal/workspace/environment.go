package workspace

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/yohanyflores/yoby/internal/catalog"
)

// Carpetas del home persistentes (ADR-0026 y ADR-0032) e identidad de git (ADR-0027).
const (
	// ContainerGitIdentityDir es donde el contenedor monta git/ del
	// workspace, en solo lectura; el /etc/gitconfig de la imagen incluye su
	// config.
	ContainerGitIdentityDir = "/etc/yoby/git"
	// GitIdentityFile es el archivo de git/ que yoby reescribe en cada open.
	GitIdentityFile = "config"
)

// UserHomeDir devuelve <raíz>/user/home/, donde se guardan las carpetas
// persistentes de nivel user.
func UserHomeDir(rootDir string) string { return filepath.Join(rootDir, "user", "home") }

// IdentityHomesDir devuelve <raíz>/user/identity-home/, con una carpeta por
// perfil de identidad. No se monta (ADR-0032).
func IdentityHomesDir(rootDir string) string { return filepath.Join(rootDir, "user", "identity-home") }

// IdentityHomeDir devuelve <raíz>/user/identity-home/<perfil>/, donde se
// guardan las carpetas persistentes de nivel identity. Está fuera de
// user/identities/<perfil>/, que el contenedor monta entera con escritura
// (ADR-0022 y ADR-0032).
func IdentityHomeDir(rootDir string, identityID catalog.ID) string {
	return filepath.Join(IdentityHomesDir(rootDir), identityID.String())
}

// WorkspaceHomeDir devuelve <workspace>/home/, donde se guardan las carpetas
// persistentes de nivel workspace.
func WorkspaceHomeDir(workspaceDir string) string { return filepath.Join(workspaceDir, "home") }

// GitIdentityDir devuelve <workspace>/git/, que el contenedor monta en
// ContainerGitIdentityDir.
func GitIdentityDir(workspaceDir string) string { return filepath.Join(workspaceDir, "git") }

// GitIdentityPath devuelve la ruta del archivo de identidad de git del workspace.
func GitIdentityPath(workspaceDir string) string {
	return filepath.Join(GitIdentityDir(workspaceDir), GitIdentityFile)
}

// PersistSource devuelve la carpeta del target donde se guarda una carpeta
// persistente, con la misma ruta relativa al home: bajo user/home/ si es de
// nivel user, bajo user/identity-home/<perfil>/ si es de nivel identity y bajo
// home/ del workspace si es de nivel workspace. identityID es el perfil de
// identidad del workspace.
func PersistSource(rootDir, workspaceDir string, identityID catalog.ID, d catalog.PersistDir) string {
	base := WorkspaceHomeDir(workspaceDir)
	switch d.Level() {
	case catalog.PersistUser:
		base = UserHomeDir(rootDir)
	case catalog.PersistIdentity:
		base = IdentityHomeDir(rootDir, identityID)
	}
	return filepath.Join(base, filepath.FromSlash(d.HomeRel()))
}

// sortedPersist devuelve las carpetas ordenadas por su ruta en el home.
func sortedPersist(dirs []catalog.PersistDir) []catalog.PersistDir {
	out := slices.Clone(dirs)
	slices.SortFunc(out, func(a, b catalog.PersistDir) int { return strings.Compare(a.HomeRel(), b.HomeRel()) })
	return out
}

// GitIdentity es la identidad de git del workspace que se escribe en git/:
// la del perfil de identidad o la global del host (ADR-0027). Cualquiera de
// los dos campos puede faltar; uno con caracteres de control no se escribe.
type GitIdentity struct {
	Name  string
	Email string
}

// RenderGitIdentity genera el contenido de git/config: una sección [user] con
// los valores entre comillas, y \ y " escapados, o vacío sin identidad. Un
// valor vacío o con caracteres de control no se escribe (ADR-0027).
func RenderGitIdentity(id GitIdentity) string {
	var b strings.Builder
	for _, f := range []struct{ key, value string }{{"name", id.Name}, {"email", id.Email}} {
		if f.value == "" || strings.ContainsFunc(f.value, unicode.IsControl) {
			continue
		}
		if b.Len() == 0 {
			b.WriteString("[user]\n")
		}
		escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(f.value)
		fmt.Fprintf(&b, "\t%s = \"%s\"\n", f.key, escaped)
	}
	return b.String()
}
