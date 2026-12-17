package workspace

import (
	"path/filepath"
	"strings"
)

// BindMount es un montaje bind de un contenedor: su fuente en el target, su
// destino en el contenedor y si el contenedor puede escribir en él.
type BindMount struct {
	Source   string
	Target   string
	Writable bool
}

// NestedMounts devuelve los montajes cuya fuente es igual a la fuente de otro
// montaje con escritura o está dentro de ella (ADR-0022): el contenedor podría
// reemplazar esa fuente por un enlace simbólico, y Docker lo seguiría la
// próxima vez que monte. Compara las rutas limpias por componentes, sin seguir
// enlaces: seguirlos dejaría que el contenedor decida el resultado.
func NestedMounts(mounts []BindMount) []BindMount {
	var nested []BindMount
	for i, m := range mounts {
		for j, w := range mounts {
			if i == j || !w.Writable {
				continue
			}
			if PathWithin(m.Source, w.Source) {
				nested = append(nested, m)
				break
			}
		}
	}
	return nested
}

// PathWithin informa si p es igual a dir o está dentro de él, comparando las
// rutas limpias por componentes y sin seguir enlaces simbólicos.
func PathWithin(p, dir string) bool {
	p, dir = filepath.Clean(p), filepath.Clean(dir)
	if p == dir {
		return true
	}
	if dir == string(filepath.Separator) {
		return strings.HasPrefix(p, dir)
	}
	return strings.HasPrefix(p, dir+string(filepath.Separator))
}
