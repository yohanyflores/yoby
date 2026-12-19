//go:build yobytest

package commands

import "os"

// Solo en el binario de los tests de punta a punta (etiqueta yobytest): cada
// script aísla sus candados del target, que en el binario normal van siempre
// en /tmp/yoby-<uid> sin leer el entorno (design.md decisión 8).
func init() {
	if dir := os.Getenv("YOBY_TEST_LOCK_BASE"); dir != "" {
		lockBaseOverride = dir
	}
}
