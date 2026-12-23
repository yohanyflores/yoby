# Tasks

## 1. Catálogo y local.toml

- [x] 1.1 Referencias huérfanas de `local.toml` (design, decisión 3): `ValidateLocalRefs` devuelve la configuración sin huérfanos y sus avisos, y sigue rechazando un identificador que no es kebab-case. Ajustar cada lugar que la llama para usar el resultado. `catalog validate` suma `warnings` a su resultado. Verificar: `this_target` y `[identities.x]` huérfanos, que aparecen como aviso con código 0; `this_target = "Mi_Laptop"`, con código 1; y un comando sin `--target` con `this_target` huérfano, que falla con `target.not_declared`. Los mensajes que sugieren declarar la máquina nombran también `target edit --this-machine`.
- [x] Tests: internal/catalog/validate_test.go
- [x] Tests: internal/cli/testdata/script/validate-huerfanos.txtar
- [x] 1.2 Edición de `local.toml` en `internal/config/edit.go`: reemplazar las llaves de una identidad, quitar su tabla, quitar `this_target`, y `FormatSetThisTarget` que reemplaza uno huérfano. Verificar que el resto del archivo queda byte a byte igual (comentarios, otras tablas, sin salto final) y que el resultado se vuelve a leer.
- [x] Tests: internal/config/edit_test.go
- [x] Tests: internal/cli/testdata/script/target-add.txtar
- [x] 1.3 Edición como texto de `targets/<id>.toml` (`ssh`, `root`) e `identities/<id>.toml` (tabla `[git]`: agregar, reemplazar y quitar). Verificar: comentarios conservados, `[git]` en una tabla en línea o con claves con punto rechazada como no editable, y el resultado releído por el cargador del catálogo.
- [x] Tests: internal/catalog/entity_edit_test.go

## 2. Servidores

- [x] 2.1 `yoby target list`, con `--label` y `--json`. Verificar: no usa ningún target, un servidor sin workspaces aparece sin filtro y no aparece con uno, con un filtro no se nombran otros targets, workspaces ni labels, y los errores del catálogo quedan ocultos.
- [x] Tests: internal/commands/target_test.go
- [x] Tests: internal/cli/testdata/script/target-list.txtar
- [x] 2.2 `yoby target edit`, con `--ssh`, `--no-ssh`, `--root` y `--this-machine`, y cada error de la spec catalogo («Edición de un target rechazada», «Cambiar la raíz de un target», «Declarar como máquina actual un target existente»). Verificar que sin cambios no hay commit, que una edición cortada se completa al repetirla, y que `--this-machine` no hace commit.
- [x] Tests: internal/commands/target_test.go
- [x] Tests: internal/cli/testdata/script/target-edit.txtar
- [x] 2.3 `yoby target delete`: plan con el borrado, `local.toml` y el commit al final (design, decisión 4), `target.in_use` con los workspaces en `error.details`, y el resultado con la raíz y la copia del binario. Verificar: falla del commit que restaura el archivo y `local.toml`, borrado cortado antes del commit que se completa, y ninguna conexión.
- [x] Tests: internal/commands/target_test.go
- [x] Tests: internal/cli/testdata/script/target-delete.txtar

## 3. Identidades

- [x] 3.1 `--git-name` y `--git-email` en `yoby identity add`. Verificar el archivo, que `catalog validate` lo acepta, que sin ellos el archivo es igual al de hoy, y el código 2 con uno solo.
- [x] Tests: internal/commands/entities_test.go
- [x] Tests: internal/cli/testdata/script/identity-add.txtar
- [x] 3.2 `yoby identity list`, con `--label` y `--json`. Verificar: llaves de esta máquina con su existencia, proyectos y workspaces, identidad compartida entre clientes con un filtro, y que no usa ningún target.
- [x] Tests: internal/commands/identity_test.go
- [x] Tests: internal/cli/testdata/script/identity-list.txtar
- [x] 3.3 `yoby identity edit`, con `[git]` y las llaves, y cada error de la spec catalogo («Opciones de identity edit», «Edición de una identidad rechazada»). Verificar que cambiar solo las llaves no hace commit, que `[git]` y llaves juntos cambian los dos o ninguno, y el aviso de cuándo se aplica cada cosa.
- [x] Tests: internal/commands/identity_test.go
- [x] Tests: internal/cli/testdata/script/identity-edit.txtar
- [x] 3.4 `yoby identity delete`, con `identity.in_use` (proyectos y workspaces en `error.details`) y el resultado con las llaves quitadas y las carpetas por target. Verificar los mismos casos de corte y falla del commit que 2.3.
- [x] Tests: internal/commands/identity_test.go
- [x] Tests: internal/cli/testdata/script/identity-delete.txtar

## 4. Verificación

- [x] 4.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1 y `mise exec -- openspec validate servidores-e-identidades --strict`. Anotar los resultados en el handoff.
- [x] 4.2 Validación en vivo con el usuario y su catálogo, un paso a la vez: `target list` e `identity list` con y sin `--label`, `identity edit` de una identidad suya con `[git]`, y `target edit --ssh` con el mismo alias, sin cambios. Anotar en el handoff solo lo confirmado.

## 5. Cierre

- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí

## Workflow follow-up

- Antes de integrar en `main`, después del manager: `git merge main` en este worktree y `go test ./...`.
- Archivar solo con la autorización del usuario.
