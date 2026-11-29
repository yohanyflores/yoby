package catalog

import (
	"fmt"
	"strconv"
	"strings"
)

// FormatTargetTOML genera el contenido TOML de targets/<id>.toml.
func FormatTargetTOML(id ID, ssh, root string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "id = %s\n", strconv.Quote(id.String()))
	if ssh != "" {
		fmt.Fprintf(&b, "ssh = %s\n", strconv.Quote(ssh))
	}
	if root != "" {
		fmt.Fprintf(&b, "root = %s\n", strconv.Quote(root))
	}
	return b.String()
}

// FormatIdentityTOML genera el contenido TOML de identities/<id>.toml.
func FormatIdentityTOML(id ID) string {
	return fmt.Sprintf("id = %s\n", strconv.Quote(id.String()))
}

// FormatProjectTOML genera el contenido TOML de projects/<id>/project.toml.
func FormatProjectTOML(id ID, identities []ID, repos []Repository) string {
	var b strings.Builder
	fmt.Fprintf(&b, "id = %s\n", strconv.Quote(id.String()))
	if len(identities) > 0 {
		quoted := make([]string, len(identities))
		for i, ident := range identities {
			quoted[i] = strconv.Quote(ident.String())
		}
		fmt.Fprintf(&b, "identities = [%s]\n", strings.Join(quoted, ", "))
	}
	for _, repo := range repos {
		b.WriteString("\n[[repositories]]\n")
		fmt.Fprintf(&b, "url = %s\n", strconv.Quote(repo.URL()))
	}
	return b.String()
}

// FormatWorkspaceTOML genera el contenido TOML de workspaces/<id>.toml.
func FormatWorkspaceTOML(id, project, target, identity ID, branch string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "id = %s\n", strconv.Quote(id.String()))
	fmt.Fprintf(&b, "project = %s\n", strconv.Quote(project.String()))
	fmt.Fprintf(&b, "target = %s\n", strconv.Quote(target.String()))
	fmt.Fprintf(&b, "identity = %s\n", strconv.Quote(identity.String()))
	if branch != "" {
		fmt.Fprintf(&b, "branch = %s\n", strconv.Quote(branch))
	}
	return b.String()
}
