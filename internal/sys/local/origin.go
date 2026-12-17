package local

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// RealPathNearest devuelve la ruta real de p, que debe ser absoluta: resuelve
// los enlaces de su ancestro más cercano que exista y le agrega el resto. Así
// se compara con la raíz de yoby un origen local que todavía no existe, o
// que llega a ella por un enlace (ADR-0021).
func RealPathNearest(p string) (string, error) {
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("la ruta %q no es absoluta", p)
	}
	// Se recorre sin limpiar la ruta: EvalSymlinks resuelve cada `..` después
	// de seguir el enlace que lo precede, como el núcleo.
	parts := strings.Split(p, "/")
	for n := len(parts); n > 0; n-- {
		prefix := strings.Join(parts[:n], "/")
		if prefix == "" {
			prefix = "/"
		}
		real, err := filepath.EvalSymlinks(prefix)
		if err != nil {
			continue
		}
		return filepath.Join(append([]string{real}, parts[n:]...)...), nil
	}
	return "", errors.New("no existe ningún ancestro de " + p)
}
