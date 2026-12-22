package workspace

import (
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
)

// Claves de los servidores Git del workspace (ADR-0035): el contenedor monta
// ssh/ en solo lectura en la carpeta de configuración de su ssh, que incluye
// yoby.conf, y este apunta a known_hosts.
const (
	// ContainerSSHConfigDir es donde el contenedor monta ssh/ del workspace.
	ContainerSSHConfigDir = "/etc/ssh/ssh_config.d"
	// SSHKnownHostsFile y SSHConfigFile son los archivos de ssh/ que yoby
	// reescribe en cada open.
	SSHKnownHostsFile = "known_hosts"
	SSHConfigFile     = "yoby.conf"
)

// SSHDir devuelve <workspace>/ssh/, que el contenedor monta en
// ContainerSSHConfigDir.
func SSHDir(workspaceDir string) string { return filepath.Join(workspaceDir, "ssh") }

// RenderSSHConfig genera ssh/yoby.conf.
func RenderSSHConfig() string {
	return "# Generado por yoby en cada `yoby open`.\n" +
		"GlobalKnownHostsFile " + ContainerSSHConfigDir + "/" + SSHKnownHostsFile + "\n"
}

// SSHHostPatterns devuelve, en orden y sin repetir, los nombres con que
// known_hosts guarda los servidores de los repositorios con URL SSH: el host,
// o `[host]:puerto` si el puerto no es 22. Sin repositorios SSH, nil.
func SSHHostPatterns(repos []catalog.Repository) []string {
	var out []string
	for _, r := range repos {
		if p, ok := sshHostPattern(r.URL()); ok && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// plainHost es un host literal: sin comodines, listas ni negaciones, que en
// known_hosts tendrían otro significado.
var plainHost = regexp.MustCompile(`^[a-z0-9._:][a-z0-9._:-]*$`)

// sshHostPattern interpreta una URL de Git como lo hace Git: `ssh://…` o la
// forma corta `usuario@host:ruta`, también con corchetes (`[::1]:ruta`,
// `[host:puerto]:ruta`).
func sshHostPattern(raw string) (string, bool) {
	if _, local, err := LocalOriginPath(raw); local || err != nil {
		return "", false
	}
	var host, port string
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || !slices.Contains([]string{"ssh", "git+ssh", "ssh+git"}, u.Scheme) {
			return "", false
		}
		host, port = u.Hostname(), u.Port()
	} else {
		open, end := strings.IndexByte(raw, '['), strings.IndexByte(raw, ']')
		if colon := strings.IndexByte(raw, ':'); open >= 0 && open < colon && end > colon {
			host = raw[open+1 : end]
			if h, p, ok := strings.Cut(host, ":"); ok && !strings.Contains(p, ":") {
				host, port = h, p
			}
		} else {
			host = raw[:colon]
		}
		host = host[strings.LastIndexByte(host, '@')+1:]
	}
	host = strings.ToLower(host)
	if !plainHost.MatchString(host) {
		return "", false
	}
	if port == "" || port == "22" {
		return host, true
	}
	return "[" + host + "]:" + port, true
}

// KnownHostMatch son las líneas del known_hosts del usuario en el target que
// corresponden a un servidor, tal como las da `ssh-keygen -F`.
type KnownHostMatch struct {
	Pattern string
	Lines   []string
}

// RenderKnownHosts genera ssh/known_hosts y devuelve los servidores que no
// tienen ninguna clave. Cada línea nombra solo al servidor consultado: ni otros
// nombres, ni comodines, ni comentarios pasan al contenedor (ADR-0035).
func RenderKnownHosts(matches []KnownHostMatch) (content string, missing []string) {
	var lines []string
	for _, m := range matches {
		found := false
		for _, raw := range m.Lines {
			line, ok := rewriteKnownHost(raw, m.Pattern)
			if !ok {
				continue
			}
			found = true
			if !slices.Contains(lines, line) {
				lines = append(lines, line)
			}
		}
		if !found {
			missing = append(missing, m.Pattern)
		}
	}
	if len(lines) == 0 {
		return "", missing
	}
	return strings.Join(lines, "\n") + "\n", missing
}

// rewriteKnownHost parte una línea en marcador opcional, nombres, tipo, clave
// y comentario, y la devuelve como `[marcador] <pattern> <tipo> <clave>`.
func rewriteKnownHost(raw, pattern string) (string, bool) {
	fields := strings.Fields(raw)
	if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
		return "", false
	}
	var out []string
	if strings.HasPrefix(fields[0], "@") {
		if fields[0] != "@cert-authority" && fields[0] != "@revoked" {
			return "", false
		}
		out, fields = append(out, fields[0]), fields[1:]
	}
	if len(fields) < 3 {
		return "", false
	}
	return strings.Join(append(out, pattern, fields[1], fields[2]), " "), true
}
