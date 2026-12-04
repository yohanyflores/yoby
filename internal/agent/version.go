package agent

import (
	"regexp"
	"strconv"
	"strings"
)

// UnknownVersion es la versión de un agente cuyo `--version` no dijo nada.
const UnknownVersion = "desconocida"

// maxVersionLen es el largo máximo de una versión que no tiene la forma X.Y.Z.
const maxVersionLen = 64

var semverRe = regexp.MustCompile(`[0-9]+\.[0-9]+\.[0-9]+`)

// ParseVersion extrae la versión de la salida de `<agente> --version`: el
// primer X.Y.Z; si no hay ninguno, la primera línea no vacía recortada a 64
// caracteres; y si no hay ninguna, UnknownVersion.
func ParseVersion(output string) string {
	if v := semverRe.FindString(output); v != "" {
		return v
	}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if r := []rune(line); len(r) > maxVersionLen {
			line = string(r[:maxVersionLen])
		}
		return line
	}
	return UnknownVersion
}

// nodeVersion es una versión de Node X.Y.Z comparable.
type nodeVersion [3]int

// parseNodeVersion lee "X.Y.Z", "vX.Y.Z", "X.Y" o ">=X.Y[.Z]".
func parseNodeVersion(s string) (nodeVersion, bool) {
	s = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s), ">="), "v")
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return nodeVersion{}, false
	}
	var v nodeVersion
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nodeVersion{}, false
		}
		v[i] = n
	}
	return v, true
}

func (v nodeVersion) less(o nodeVersion) bool {
	for i := range v {
		if v[i] != o[i] {
			return v[i] < o[i]
		}
	}
	return false
}

// NodeRequirement devuelve el mínimo de Node más alto de las definiciones
// (">=X.Y[.Z]"), o vacío si ninguna lo pide.
func NodeRequirement(defs []Definition) string {
	var best string
	var bestV nodeVersion
	for _, d := range defs {
		v, ok := parseNodeVersion(d.Node)
		if !ok {
			continue
		}
		if best == "" || bestV.less(v) {
			best, bestV = d.Node, v
		}
	}
	return best
}

// NodeSatisfies dice si la versión instalada de Node cumple el mínimo.
func NodeSatisfies(version, requirement string) bool {
	if requirement == "" {
		return true
	}
	v, ok := parseNodeVersion(version)
	min, okMin := parseNodeVersion(requirement)
	return ok && okMin && !v.less(min)
}

// IsNodeVersion dice si un nombre de carpeta de installs/node es una versión.
func IsNodeVersion(name string) bool {
	parts := strings.Split(name, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if _, err := strconv.Atoi(p); err != nil {
			return false
		}
	}
	return true
}
