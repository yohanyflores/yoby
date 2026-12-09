// Package misetools reúne la gramática de mise que comparten los slices: el
// nombre normalizado de una herramienta (ADR-0014) y el subconjunto de claves
// y solicitudes que admite una importación (ADR-0019). Es puro y no depende de
// otros paquetes del módulo.
package misetools

import "strings"

// Name lleva una clave de [tools] a su nombre según el ADR-0014: sin backend,
// sin opciones entre corchetes, el último segmento de la ruta y en minúsculas.
func Name(key string) string {
	name, _, _ := strings.Cut(key, "[")
	if i := strings.LastIndexByte(name, ':'); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	return strings.ToLower(strings.TrimSpace(name))
}

// IsSimpleKey indica si key es una clave simple del registro de mise: letras
// ASCII, números, guion, punto o guion bajo, empezando por una letra o un
// número. Excluye backends (`aqua:`), opciones (`[exe=…]`) y rutas.
func IsSimpleKey(key string) bool {
	if key == "" {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case (c == '-' || c == '.' || c == '_') && i > 0:
		default:
			return false
		}
	}
	return true
}

// IsImportableRequest indica si req es una solicitud de versión que admite una
// importación: `latest`, `lts` o una versión numérica, completa o como prefijo
// (`22`, `22.1`, `1.7.1`).
func IsImportableRequest(req string) bool {
	if req == "latest" || req == "lts" {
		return true
	}
	if req == "" {
		return false
	}
	for _, part := range strings.Split(req, ".") {
		if part == "" {
			return false
		}
		for i := 0; i < len(part); i++ {
			if part[i] < '0' || part[i] > '9' {
				return false
			}
		}
	}
	return true
}
