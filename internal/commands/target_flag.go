package commands

import (
	"fmt"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/target"
)

// resolveTargetFlag resuelve `--target <id>` sin conectarse (design.md
// decisión 11): vacío, la máquina actual declarada (target.not_declared); un
// ID que no está en el catálogo, target.not_found; uno inalcanzable,
// target.unreachable.
func resolveTargetFlag(cat catalog.Catalog, localCfg config.LocalConfig, raw string) (catalog.ID, target.Resolved, error) {
	if raw == "" {
		if localCfg.ThisTarget == "" {
			return catalog.ID{}, target.Resolved{}, NewError(CategoryGeneral, "target.not_declared",
				"no se indicó --target y local.toml no declara this_target; ejecuta `yoby target edit <id> --this-machine`, o `yoby target add <id> --this-machine` si el target no existe")
		}
		raw = localCfg.ThisTarget
	}
	id, err := catalog.ParseID(raw)
	if err != nil {
		return catalog.ID{}, target.Resolved{}, NewError(CategoryGeneral, "target.not_found",
			fmt.Sprintf("el target %q no existe en el catálogo", raw))
	}
	tgt, ok := cat.Targets()[id]
	if !ok {
		return catalog.ID{}, target.Resolved{}, NewError(CategoryGeneral, "target.not_found",
			fmt.Sprintf("el target %q no existe en el catálogo", raw))
	}
	resolved := target.Classify(tgt, localCfg)
	if resolved.Kind == target.KindUnreachable {
		return catalog.ID{}, target.Resolved{}, NewError(CategoryGeneral, "target.unreachable", resolved.Reason)
	}
	return id, resolved, nil
}
