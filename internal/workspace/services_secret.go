package workspace

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

// Contraseña de los servicios de un workspace (ADR-0049): una al azar, que no
// cambia, con un identificador que no es secreto. Vive en tres archivos del
// target, siempre con 0600: el suyo, services.json y la capa de mise.

const (
	// ServicesSecretFile es el archivo de la contraseña, en .yoby/.
	ServicesSecretFile = "services-password.json"
	// ServicesLayerRel es la capa que la da a mise, dentro de mise/: mise lee
	// conf.d/ antes que la configuración del proyecto, que así puede usarla.
	ServicesLayerRel = "conf.d/00-yoby.toml"

	servicesFilePerm = 0o600
	// Oracle, hasta la 21, no admite contraseñas de más de 30.
	passwordLength = 24
)

// ServicesSecret es la contraseña de los servicios de un workspace.
type ServicesSecret struct {
	ID       string `json:"id"`
	Password string `json:"password"`
}

// Zero dice si no hay contraseña.
func (s ServicesSecret) Zero() bool { return s.Password == "" }

// String y GoString evitan que un `%v` la escriba.
func (s ServicesSecret) String() string   { return "ServicesSecret(" + s.ID + ")" }
func (s ServicesSecret) GoString() string { return s.String() }

var (
	secretID       = regexp.MustCompile(`^[0-9a-f]{16}$`)
	secretPassword = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{15,127}$`)
)

// NewServicesSecret genera una contraseña: letras y números, y una letra al
// comienzo, para que valga en cualquier motor y dentro de una URL.
func NewServicesSecret() ServicesSecret {
	const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	const all = letters + "0123456789"
	var id [8]byte
	_, _ = rand.Read(id[:])
	password := make([]byte, 0, passwordLength)
	for len(password) < passwordLength {
		alphabet := all
		if len(password) == 0 {
			alphabet = letters
		}
		var b [1]byte
		_, _ = rand.Read(b[:])
		// Sin el resto, para que todas salgan igual de seguido.
		if limit := 256 - 256%len(alphabet); int(b[0]) < limit {
			password = append(password, alphabet[int(b[0])%len(alphabet)])
		}
	}
	return ServicesSecret{ID: hex.EncodeToString(id[:]), Password: string(password)}
}

// ParseServicesSecret lee el archivo de la contraseña. Sus errores nunca
// citan el contenido.
func ParseServicesSecret(data []byte) (ServicesSecret, error) {
	var s ServicesSecret
	if err := json.Unmarshal(data, &s); err != nil {
		return ServicesSecret{}, errors.New("no es un JSON válido")
	}
	if !secretID.MatchString(s.ID) || !secretPassword.MatchString(s.Password) {
		return ServicesSecret{}, errors.New("no tiene la forma que escribe yoby")
	}
	return s, nil
}

// ServicesSecretPath es la ruta del archivo de la contraseña.
func ServicesSecretPath(workspaceDir string) string {
	return filepath.Join(workspaceDir, ".yoby", ServicesSecretFile)
}

// passwordMask es lo que se muestra en lugar de la contraseña.
const passwordMask = "•••"

// Hide oculta la contraseña en un texto.
func (s ServicesSecret) Hide(text string) string {
	if s.Zero() {
		return text
	}
	return strings.ReplaceAll(text, s.Password, passwordMask)
}

// RenderServicesLayer genera la capa de mise con la contraseña.
func RenderServicesLayer(s ServicesSecret) []byte {
	return fmt.Appendf(nil, "# Generado por yoby: la contraseña de los servicios (ADR-0049).\n[env]\n%s = %q\n", ServicesPasswordVar, s.Password)
}

// PlanServicesSecret escribe la contraseña y su capa de mise, con 0600.
// created dice que es nueva; si no, su archivo no se toca.
func PlanServicesSecret(rootDir string, wsID catalog.ID, s ServicesSecret, created bool) plan.Plan {
	var p plan.Plan
	ws := workspaceRel(wsID)
	if created {
		data, _ := json.Marshal(s)
		p.Add(plan.AnchoredWriteStep{Root: rootDir, Rel: path.Join(ws, ".yoby", ServicesSecretFile), Data: append(data, '\n'), Perm: servicesFilePerm})
	}
	layer := path.Join(miseRel(wsID), ServicesLayerRel)
	p.Add(
		plan.AnchoredMkdirStep{Root: rootDir, Rel: path.Dir(layer), Perm: 0o755},
		plan.AnchoredWriteStep{Root: rootDir, Rel: layer, Data: RenderServicesLayer(s), Perm: servicesFilePerm},
	)
	return p
}

// PlanServicesLayerRemove quita la capa de la contraseña, cuando el proyecto
// ya no declara servicios. La contraseña queda: los datos también.
func PlanServicesLayerRemove(rootDir string, wsID catalog.ID) plan.Plan {
	layer := path.Join(miseRel(wsID), ServicesLayerRel)
	var p plan.Plan
	p.Add(
		// Borrar algo de una carpeta que falta es un error.
		plan.AnchoredMkdirStep{Root: rootDir, Rel: path.Dir(layer), Perm: 0o755},
		plan.AnchoredRemoveStep{Root: rootDir, Rel: layer},
	)
	return p
}

// PlanServicesFile escribe `.yoby/services.json`.
func PlanServicesFile(rootDir string, wsID catalog.ID, content []byte) plan.Plan {
	var p plan.Plan
	p.Add(plan.AnchoredWriteStep{Root: rootDir, Rel: path.Join(workspaceRel(wsID), ".yoby", ServicesFile), Data: content, Perm: servicesFilePerm})
	return p
}
