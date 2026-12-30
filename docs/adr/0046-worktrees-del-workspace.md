# ADR-0046: Worktrees del workspace

- **Estado:** Aceptado
- **Fecha:** 2026-12-27

## Contexto

A veces hace falta trabajar en dos cosas a la vez dentro de un workspace: un arreglo mientras sigue otra tarea, o un agente en paralelo. Para eso hace falta otra copia de todos sus repos. Las lanes ([ADR-0017](./0017-lanes.md), [ADR-0020](./0020-integracion-de-lanes.md)) lo resolvían, pero su costo vino de integrar y publicar: están congeladas y solo funcionan en local. El usuario quiere algo más simple, en local y en remoto. yoby crea y borra las copias, y el trabajo vuelve a la principal con git, a mano.

## Opciones Consideradas

1. **Descongelar las lanes sin su integración** — Ya existen / arrastran su modelo (base registrada, marcas, solo local) y mezclan lo congelado con lo nuevo.
2. **Worktrees nuevos en su propia carpeta, sobre la misma base técnica** (Git en el contenedor desechable, worktrees relativos, una sesión de zellij por copia) — Un concepto simple y aparte / hay que extender los contratos de montajes, del relevo, de mise y de la revisión de borrado a la carpeta nueva.
3. **Worktrees nuevos dentro de `lanes/`** — Sin montajes nuevos / se confunden con las lanes en `lane list` y en sus comandos.
4. **Clones completos en vez de worktrees** — Sin las trampas de los worktrees relativos / duplican el disco, y las ramas no se ven desde la copia principal.

## Decisión

Elegimos la **opción 2**.

- **Dónde.** `worktrees/<nombre>/<repo>`, una carpeta más de la estructura del workspace, montada con escritura en `/workspace/worktrees`. No está dentro de otra carpeta montada ([ADR-0022](./0022-carpetas-que-el-contenedor-puede-escribir.md)). Un contenedor sin ese montaje da el aviso de contenedor desactualizado. Si ya hay worktrees, o se va a crear uno, falla con `worktree.needs_recreate` hasta un `open --recreate`.
- **Qué es.** En cada repositorio de `repositories/`, un worktree relativo (`--relative-paths`, como las lanes) con una rama nueva que se llama igual que el worktree, sin prefijo, y parte del commit actual de la copia principal. No hace fetch ni push. Git es la fuente de verdad y nada va al catálogo. Cada rama lleva la marca `branch.<nombre>.yobyWorktree = <nombre>` en la configuración del repo, escrita antes de crear la rama y quitada después de borrarla. Así no hay una rama de yoby sin marca: la marca distingue una rama de yoby de una creada a mano, y permite completar un worktree a medio crear o a medio borrar sin un registro propio. Un proyecto sin repositorios, con un clon que falta o con un repositorio sin commits no admite worktrees (`worktree.no_repositories`, `worktree.missing_repository`, `worktree.empty_repository`). Una carpeta a medio crear por Git en un repositorio marcado es un resto: su contenido cuenta como trabajo en riesgo, y al quitarla solo se borran los registros de worktree que apuntan a ella. Un registro sin un vínculo utilizable no se toca. Si se corta un borrado antes de quitar nada, el worktree sigue completo y el mismo comando lo vuelve a intentar.
- **Git.** Todo pasa por el relevo, el contenedor desechable con la imagen del workspace ([ADR-0021](./0021-git-del-workspace-en-un-contenedor-desechable.md)), que monta también `worktrees/` si existe. En remoto, el relevo se abre en el target por su puerto ([ADR-0023](./0023-yoby-en-el-target-remoto.md)). `worktree create` exige que la imagen admita worktrees relativos (`worktree.git_incompatible`). Con worktrees, `open` y `attach` fallan con `worktree.git_incompatible` o `worktree.needs_recreate` si la imagen o los montajes no sirven, después de las comprobaciones de las lanes, que no cambian. `experience upgrade` y `rollback` siguen con `experience.image_incompatible`, que ya mira el formato relativo de cada repo. Un contenedor ajeno da `workspace.foreign_container`.
- **mise.** Mise ignora la configuración y las tareas bajo `/workspace/worktrees`, como en `repositories/` y `lanes/` ([ADR-0014](./0014-aplicacion-de-las-capas-de-mise.md)). Para no exigir una imagen nueva, el compose del workspace fija `MISE_IGNORED_CONFIG_PATHS` y `MISE_TASK_DISABLE_PATHS` con las tres carpetas, lo que pisa el valor de la imagen. La imagen también lo suma en su próxima versión.
- **Formato de la raíz.** El binario admite los formatos 1 y 2, y una raíz nueva sigue naciendo en 1. Antes del primer worktree de una raíz, `worktree create` reemplaza de forma atómica una declaración `format = 1` (o la ausencia de declaración) por `format = 2`, y no toca una declaración distinta. Así, un yoby anterior, que no revisa `worktrees/` al borrar, deja de usar esa raíz.
- **Sesión.** Cada worktree tiene su propia sesión de zellij en el worktree del repositorio principal, con un `ZELLIJ_SOCKET_DIR` corto y privado, como las lanes. `attach --worktree` se conecta a ella o la crea, y sostiene el agente del perfil como `attach`. Cerrar el tab no termina la sesión.
- **Tab.** `worktree open` abre un tab en la ventana de kitty del workspace por su socket, o lo enfoca si ya existe. Con ghostty abre una ventana aparte con el título `yoby · <ws> · <nombre>`, que no cuenta como ventana principal. Para `send`, `view` y `receive`, el tab de un worktree enfocado cuenta como una ventana de lane, reconocido por el socket de kitty, y `receive` rechaza ahí las rutas relativas (`path.ambiguous`): nunca escribe en la sesión principal ni trae un archivo de la copia principal por error. Dirigir esas acciones al worktree queda para después.
- **Trabajo en riesgo al borrar.** Cuenta lo que se perdería: en cada checkout, los cambios sin commitear y una operación de Git a medias, y los commits de su rama que no están en un remoto ni en otra rama local. Los stashes son del repositorio y no se pierden al borrar un worktree. Los archivos ignorados se muestran contados, como en `workspace delete`, sin exigir el nombre. `workspace repos` usa la misma atribución: lo de la rama actual de cada checkout, y por repositorio, las otras ramas y los stashes.
- **Borrar.** Primero comprueba que cada carpeta siga registrada como worktree de su repo y en su rama marcada. Si algo no coincide, falla con `worktree.diverged` sin tocar nada. Después revisa y pide el nombre si hay riesgo, como `workspace delete` ([ADR-0033](./0033-apagar-y-borrar-workspaces.md)). Con una confirmación simple, termina la sesión, espera a que haya terminado y revisa otra vez antes de quitar nada. Al final quita los worktrees, las ramas marcadas y la carpeta. Repetirlo completa uno cortado.
- **Las lanes no cambian.** Siguen congeladas y solo locales. Si se retiran o se rehacen sobre los worktrees se decide al retomarlas.

## Consecuencias

- **Positivas:** una copia de todos los repos con un comando, en local y en remoto, que se abre en un tab y se borra sin perder trabajo. No hay integración ni estado propio que mantener.
- **Negativas / Trade-offs:**
  - Los worktrees relativos activan `extensions.relativeWorktrees` en cada repo, y la extensión queda aunque se borren todos (Git anterior a 2.48 rechaza el repo).
  - Los contenedores existentes se recrean una vez para tener el montaje.
  - El primer worktree obliga a actualizar yoby en los demás hosts que usan esa raíz.
  - Mientras las lanes sigan, hay dos carpetas con worktrees, y el relevo, mise, la revisión de borrado y las comprobaciones de imagen cubren las dos.
