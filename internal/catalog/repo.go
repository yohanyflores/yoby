package catalog

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/config"
)

// ValidateRepoURL comprueba que la URL de un repositorio sea utilizable
// (no vacía y no empieza con '-') y no contenga secretos (contraseña en autoridad
// o en sintaxis SCP, usuario en http/https, o parámetros de consulta '?').
// Nunca incluye la URL ni los secretos en el mensaje de error.
func ValidateRepoURL(rawURL string) error {
	if config.HasControlChars(rawURL) {
		return fmt.Errorf("la URL del repositorio no puede contener caracteres de control")
	}
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return fmt.Errorf("la URL del repositorio no puede estar vacía")
	}
	if strings.HasPrefix(trimmed, "-") {
		return fmt.Errorf("la URL del repositorio no puede empezar con '-'")
	}
	if strings.Contains(rawURL, "?") {
		return fmt.Errorf("la URL del repositorio no puede incluir una consulta ('?')")
	}

	if idx := strings.Index(rawURL, "://"); idx >= 0 {
		scheme := strings.ToLower(rawURL[:idx])
		u, err := url.Parse(rawURL)
		if err != nil {
			// Inspeccionar la autoridad cruda para no devolver nunca secretos en err.
			rest := rawURL[idx+3:]
			if slash := strings.Index(rest, "/"); slash >= 0 {
				rest = rest[:slash]
			}
			if at := strings.LastIndex(rest, "@"); at >= 0 {
				if scheme == "http" || scheme == "https" {
					return fmt.Errorf("una URL %s de repositorio no puede incluir credenciales de usuario", scheme)
				}
				if strings.Contains(rest[:at], ":") {
					return fmt.Errorf("la URL del repositorio no puede incluir una contraseña")
				}
			}
			return fmt.Errorf("la URL del repositorio no es válida")
		}
		if u.RawQuery != "" {
			return fmt.Errorf("la URL del repositorio no puede incluir una consulta ('?')")
		}
		if u.User != nil {
			if scheme == "http" || scheme == "https" {
				return fmt.Errorf("una URL %s de repositorio no puede incluir credenciales de usuario", scheme)
			}
			if _, hasPass := u.User.Password(); hasPass {
				return fmt.Errorf("la URL del repositorio no puede incluir una contraseña")
			}
		}
		return nil
	}

	// Sintaxis tipo SCP: [usuario[:clave]@]host:ruta (sin "://" y sin "/" antes del ":" de host).
	beforeSlash := rawURL
	if slash := strings.Index(rawURL, "/"); slash >= 0 {
		beforeSlash = rawURL[:slash]
	}
	if at := strings.LastIndex(beforeSlash, "@"); at >= 0 {
		if strings.Contains(beforeSlash[at+1:], ":") {
			userPart := beforeSlash[:at]
			if strings.Contains(userPart, ":") {
				return fmt.Errorf("la URL del repositorio no puede incluir una contraseña")
			}
		}
	}

	return nil
}

// DeriveRepoName deriva el nombre del repositorio como el último segmento no vacío
// de la ruta de rawURL, sin el sufijo ".git".
func DeriveRepoName(rawURL string) string {
	pathPart := rawURL
	if strings.Contains(rawURL, "://") {
		if u, err := url.Parse(rawURL); err == nil {
			pathPart = u.Path
		}
	} else {
		beforeSlash := rawURL
		if slash := strings.Index(rawURL, "/"); slash >= 0 {
			beforeSlash = rawURL[:slash]
		}
		if at := strings.LastIndex(beforeSlash, "@"); at >= 0 {
			if relColon := strings.Index(beforeSlash[at+1:], ":"); relColon >= 0 {
				pathPart = rawURL[at+1+relColon+1:]
			}
		} else if colon := strings.Index(beforeSlash, ":"); colon >= 0 {
			pathPart = rawURL[colon+1:]
		}
	}

	pathPart = strings.TrimRight(pathPart, "/")
	if pathPart == "" {
		return ""
	}
	if slash := strings.LastIndex(pathPart, "/"); slash >= 0 {
		pathPart = pathPart[slash+1:]
	}
	return strings.TrimSuffix(pathPart, ".git")
}

// IsValidRepoName verifica que name no esté vacío, no empiece con '.' y use solo
// letras ASCII, dígitos, '.', '_' y '-'.
func IsValidRepoName(name string) bool {
	if len(name) == 0 || name[0] == '.' {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		ok := (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '.' || c == '_' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

// ParseRepository construye un Repository validando URL y nombre (declarado o derivado).
func ParseRepository(rawName, rawURL string) (Repository, error) {
	if err := ValidateRepoURL(rawURL); err != nil {
		return Repository{}, err
	}
	name := rawName
	if name == "" {
		name = DeriveRepoName(rawURL)
	}
	if !IsValidRepoName(name) {
		if rawName == "" {
			return Repository{}, fmt.Errorf("nombre de repositorio derivado inválido %q (use solo letras, dígitos, '.', '_' o '-' sin empezar por '.')", name)
		}
		return Repository{}, fmt.Errorf("nombre de repositorio inválido %q (use solo letras, dígitos, '.', '_' o '-' sin empezar por '.')", name)
	}
	return Repository{name: name, url: rawURL}, nil
}

// ValidateLocalRefs comprueba que las referencias de local.toml (this_target e
// identities.<id>) correspondan a entidades existentes en el catálogo.
// Devuelve *config.LocalConfigError para que commands lo traduzca a config.local_invalid (código 1).
func ValidateLocalRefs(cat Catalog, local config.LocalConfig) error {
	if !local.Exists {
		return nil
	}

	file := local.Path
	if file == "" {
		file = "local.toml"
	}

	var msgs []string
	if local.ThisTarget != "" {
		id, err := ParseID(local.ThisTarget)
		if err != nil {
			msgs = append(msgs, fmt.Sprintf("this_target referencia un target inexistente %q", local.ThisTarget))
		} else if _, ok := cat.targets[id]; !ok {
			msgs = append(msgs, fmt.Sprintf("this_target referencia un target inexistente %q", local.ThisTarget))
		}
	}

	for _, rawID := range slices.Sorted(maps.Keys(local.Identities)) {
		id, err := ParseID(rawID)
		if err != nil {
			msgs = append(msgs, fmt.Sprintf("identities.%s referencia una identidad inexistente %q", rawID, rawID))
			continue
		}
		if _, ok := cat.identities[id]; !ok {
			msgs = append(msgs, fmt.Sprintf("identities.%s referencia una identidad inexistente %q", rawID, rawID))
		}
	}

	for _, rawID := range slices.Sorted(maps.Keys(local.Interaction.Workspaces)) {
		id, err := ParseID(rawID)
		if err == nil {
			if _, ok := cat.workspaces[id]; ok {
				continue
			}
		}
		msgs = append(msgs, fmt.Sprintf("interaction.workspaces.%s referencia un workspace inexistente %q", rawID, rawID))
	}

	if len(msgs) > 0 {
		return &config.LocalConfigError{
			File:    file,
			Message: strings.Join(msgs, "; "),
		}
	}
	return nil
}
