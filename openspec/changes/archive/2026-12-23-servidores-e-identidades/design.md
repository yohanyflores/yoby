# Design

## Context

Las decisiones que siguen vigentes después de archivar están en el [ADR-0040](../../../docs/adr/0040-editar-y-borrar-servidores-e-identidades.md). Este documento cubre solo cómo se implementa.

Precedentes en el código: `project list` y `project edit` (`internal/commands/project.go`) para listar con filtro, ocultar errores con `hideFiltered`, editar el TOML como texto y repetir una edición cortada; `target add` e `identity add` (`internal/commands/entities.go`) para el plan que escribe la entidad y `local.toml` juntos; y `catalogDeletePlan` (`internal/commands/workspace_delete.go`) para quitar un archivo del catálogo con su commit.

## Goals / Non-Goals

**Goals:** comandos sin red; los tipos de resultado los consume el manager tal como salen con `--json`.

**Non-Goals:** cambios en `internal/tui` y en los archivos de abrir, listar y borrar workspaces, salvo la línea de la decisión 3.

## Decisions

1. **Edición como texto, igual que `project edit`.** `targets/<id>.toml` se edita con claves de la raíz (`ssh`, `root`), como `setRootKey`. `identities/<id>.toml` necesita además reemplazar o quitar la tabla `[git]` entera: si `git` aparece en otra forma (tabla en línea, claves con punto), se rechaza con `identity.edit_unsupported`. El resultado se vuelve a leer con el cargador del catálogo antes de escribirlo.
2. **`local.toml`:** se suman a `internal/config/edit.go` las funciones que reemplazan las llaves de una identidad, quitan su tabla y quitan `this_target`, con las mismas garantías que `FormatSetThisTarget`: el resto queda igual y el resultado se vuelve a leer. `FormatSetThisTarget` reemplaza un `this_target` huérfano, así que recibe si el valor actual existe en el catálogo.
3. **Referencias huérfanas en un solo lugar.** `catalog.ValidateLocalRefs` pasa a devolver el `LocalConfig` sin las referencias huérfanas, junto con los avisos, y sigue fallando por un identificador que no es kebab-case. Cada comando que hoy la llama usa el resultado. Así `target.Classify`, el target por defecto y los avisos de `workspace list` ven un `this_target` huérfano como no declarado, sin lógica repetida. Cuesta cambiar una línea en cada uno de los 12 lugares que la llaman, entre ellos `open.go`, `workspace_list.go` y `workspace_delete.go`. La alternativa, comprobar el huérfano solo en el target por defecto, dejaba mensajes que decían "esta máquina es `vieja`".
4. **Borrar con un plan:** `RemoveStep` del archivo, la escritura atómica de `local.toml` si cambia y `GitCommitStep` al final, como `PlanWriteEntityAndLocal`, para que el ejecutor deshaga todo junto si falla el commit. Un borrado cortado antes del commit deja el archivo fuera del disco y sin commit: repetir el comando no encuentra la entidad en el catálogo cargado y fallaría con `not_found`. Para eso se toma la ficha del último commit, como `workspace delete` (`CatalogFileAtHead`), y se completa el commit.
5. **Lo que se informa al borrar** se arma sin E/S: la raíz declarada de cada target (sin expandir `~`) y las carpetas relativas a ella. Así funciona con todos los targets apagados.
6. **Mensajes que sugieren declarar la máquina actual** (`target.not_declared`, target inalcanzable) nombran también `yoby target edit <id> --this-machine`.

## Risks / Trade-offs

- [Conflictos al integrar con el manager, que toca los mismos archivos de comandos] → La decisión 3 cambia una sola línea en cada uno; se resuelve en el `git merge main` previo a integrar, con los tests.
- [Un `this_target` mal escrito en forma kebab ya no falla] → `catalog validate` lo avisa, y los comandos sin `--target` piden declararlo.
