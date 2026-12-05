package experience

import (
	"maps"
	"slices"
)

// RetiredImageIDs selecciona las imágenes publicadas que dejaron de ser
// anteriores en esta ejecución y que ningún registro de la raíz conserva.
// Si el inventario es incompleto, no se elimina ninguna imagen.
func RetiredImageIDs(retired []Identity, records []Record, inventoryComplete bool, yobyImage Identity) []string {
	if !inventoryComplete {
		return nil
	}
	keep := map[string]bool{yobyImage.ID(): true}
	for _, record := range records {
		keep[record.Current().ID()] = true
		keep[record.Previous().ID()] = true
	}
	candidates := make(map[string]struct{})
	for _, image := range retired {
		if image.Digest() != "" && !keep[image.ID()] {
			candidates[image.ID()] = struct{}{}
		}
	}
	return slices.Sorted(maps.Keys(candidates))
}
