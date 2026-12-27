package catalog

import (
	"fmt"
	"strings"

	"github.com/yohanyflores/yoby/internal/config"
)

// ValidateSSHAlias valida que el alias SSH de un target no contenga caracteres de control
// ni espacios en blanco, y que no empiece con «-».
func ValidateSSHAlias(ssh string) error {
	if ssh == "" {
		return nil
	}
	if config.HasControlChars(ssh) || strings.ContainsAny(ssh, " \t") {
		return fmt.Errorf("el alias SSH no puede contener caracteres de control ni espacios")
	}
	if strings.HasPrefix(ssh, "-") {
		return fmt.Errorf("el alias SSH no puede empezar con «-»: ssh lo leería como una opción")
	}
	return nil
}

// FormatTargetTOML genera el contenido TOML de targets/<id>.toml.
func FormatTargetTOML(id ID, ssh, root string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "id = %s\n", config.QuoteTOMLString(id.String()))
	if ssh != "" {
		fmt.Fprintf(&b, "ssh = %s\n", config.QuoteTOMLString(ssh))
	}
	if root != "" {
		fmt.Fprintf(&b, "root = %s\n", config.QuoteTOMLString(root))
	}
	return b.String()
}

// FormatIdentityTOML genera el contenido TOML de identities/<id>.toml.
func FormatIdentityTOML(id ID) string {
	return fmt.Sprintf("id = %s\n", config.QuoteTOMLString(id.String()))
}

// FormatProjectTOML genera el contenido TOML de projects/<id>/project.toml.
// Las labels y el ícono se escriben solo si se indican; icon es nil si no.
func FormatProjectTOML(id ID, identities []ID, repos []Repository, labels []Label, icon *Icon) string {
	var b strings.Builder
	fmt.Fprintf(&b, "id = %s\n", config.QuoteTOMLString(id.String()))
	if len(identities) > 0 {
		fmt.Fprintf(&b, "identities = %s\n", tomlStringArray(texts(identities)))
	}
	if len(labels) > 0 {
		fmt.Fprintf(&b, "labels = %s\n", tomlStringArray(texts(labels)))
	}
	if icon != nil {
		fmt.Fprintf(&b, "icon = %s\n", config.QuoteTOMLString(icon.String()))
	}
	for _, repo := range repos {
		b.WriteString("\n[[repositories]]\n")
		fmt.Fprintf(&b, "url = %s\n", config.QuoteTOMLString(repo.URL()))
	}
	return b.String()
}

// FormatWorkspaceTOML genera el contenido TOML de workspaces/<id>.toml. Un
// icon nil no se declara: el workspace toma el de por defecto (ADR-0042).
func FormatWorkspaceTOML(id, project, target, identity ID, branch string, icon *Icon) string {
	var b strings.Builder
	fmt.Fprintf(&b, "id = %s\n", config.QuoteTOMLString(id.String()))
	fmt.Fprintf(&b, "project = %s\n", config.QuoteTOMLString(project.String()))
	fmt.Fprintf(&b, "target = %s\n", config.QuoteTOMLString(target.String()))
	fmt.Fprintf(&b, "identity = %s\n", config.QuoteTOMLString(identity.String()))
	if branch != "" {
		fmt.Fprintf(&b, "branch = %s\n", config.QuoteTOMLString(branch))
	}
	if icon != nil {
		fmt.Fprintf(&b, "icon = %s\n", config.QuoteTOMLString(icon.String()))
	}
	return b.String()
}
