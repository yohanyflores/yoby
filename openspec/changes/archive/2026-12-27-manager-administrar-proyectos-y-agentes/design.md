## Context

Ver proposal.md. Lo que existe y condiciona el diseño:

- `project edit` solo cambia `labels` e `icon` con ediciones de línea (`setRootKey` en `internal/catalog/project_edit.go`). Después vuelve a leer el archivo y exige que el resto quede igual (`DeepEqual` de `rawProject`). Si el archivo usa una forma que no sabe editar, falla con `project.edit_unsupported`.
- El borrado de un target o una identidad es un plan con un `RemoveStep` no recursivo por archivo, que el ejecutor restaura si falla el commit, más `checkDeleteCommittable` (`catalog.uncommitted`). Un `RemoveStep` recursivo no se deshace.
- El manager ya tiene el modo administrar con workspaces, servidores e identidades (`internal/tui/admin*.go`), un formulario de proyecto para crear, la ventana de resultado, las pruebas en segundo plano con reintento `t` con la terminal, y el salto de una ficha a un workspace (`a.jump`).
- `ProjectList` sin filtro trae todas las labels, identidades, repositorios y workspaces de cada proyecto. `AgentList --target` lee las versiones conectándose por SSH, sin Docker. `AgentInstall` y `AgentUpgrade` aceptan `Target` y un `Progress` que puede ser nil.

## Goals / Non-Goals

**Goals:** el orden de implementación, las piezas del catálogo que hay que agregar y cómo encajan proyectos y agentes en el modo administrar sin lógica propia en la TUI.

**Non-Goals:** cambiar la forma de `project.toml` o de `AgentListResult`, y consultar agentes por un canal nuevo.

## Decisions

### 1. Editar `identities` y `[[repositories]]` en el mismo editor de líneas

`identities` es una clave raíz como `labels`: se reemplaza con `setRootKey`, en una línea. Los repositorios son tablas `[[repositories]]` al final del archivo. Se reemplaza el bloque que va desde la primera `[[repositories]]` hasta el final del archivo, o hasta la primera tabla que no sea `[[repositories]]`. Los comentarios de la cabecera y de las claves raíz se conservan; los que estén dentro de ese bloque se pierden, y se avisa en el resultado. Se escribe `url` y, solo si difiere del nombre que yoby deduce, `name`. Un repositorio cuya URL ya estaba conserva el `name` que tenía; uno nuevo toma el que se deduce. La unicidad se comprueba después de resolver los nombres. Una colisión falla con `project.invalid_repo`, sin escribir. La edición, desde el CLI y desde el formulario, opera por URL. Si el archivo repite una URL, no se puede saber qué nombre conservar: falla con `project.edit_unsupported`. El control de `DeepEqual` sigue igual, comparando ahora con lo pedido. Si el archivo tiene repositorios en otra forma (tabla en línea, `repositories = [...]`), falla con `project.edit_unsupported`.

*Alternativa descartada:* reescribir el archivo entero con go-toml. Perdería comentarios y orden en todo el archivo, que el requisito de hoy exige conservar.

### 2. `--repo` reutiliza `parseProjectRepos`

`--repo` acepta lo mismo que en `project create`, con `parseProjectRepos`, que ya está extraída: tipos de dominio, URLs sin secretos y `project.invalid_repo`, ahora con `details.field = repositories`. `parseProjectRepos` recibe un mapa opcional `url → name` de los repositorios que ya estaban: vacío en `create`, y con los del proyecto en `edit`. Así resuelve los nombres antes de comprobar que sean únicos. En el formulario de edición, la comprobación local (`CheckRepos`) recibe el mismo mapa, que la TUI arma con los repositorios de `ProjectList`. Ni `create` ni `edit` prueban el acceso a los repositorios: un error aparece al clonar, al crear o abrir un workspace.

### 3. Identidad en uso y aviso de repositorios, con el catálogo cargado

`project edit` ya carga el catálogo. Con las identidades nuevas, busca los workspaces del proyecto cuya identidad queda fuera: `project.identity_in_use` con `details.workspaces`, sin escribir. Si cambian los repositorios y el proyecto tiene workspaces, `ProjectEditResult` suma `notices` y `workspaces`. `yoby open` clona por nombre de carpeta: un nombre nuevo se clona al abrir cada workspace, uno quitado sigue en ellos, y uno cuya URL cambió conserva el clon anterior. Los `workspaces` permiten que el manager construya su aviso filtrando por visibilidad, sin mostrar el texto del comando. La salida legible lee los mismos avisos.

### 4. `project delete`: mover la carpeta a un nombre con punto, commit, y limpiar

El catálogo falla con una carpeta de proyecto sin `project.toml` (`loadProjects`), así que borrar archivo por archivo deja un momento en que un corte rompe el catálogo. En cambio, `loadProjects` ignora las carpetas que empiezan con punto. El borrado se hace en tres pasos, repartidos en dos planes que se aplican uno después del otro:
1. Primer plan: mover `projects/<id>/` a `projects/.borrado-<id>/`, con un paso nuevo del plan (`RenameStep`) cuyo deshacer la devuelve a su lugar.
2. Primer plan: hacer el commit con los archivos del proyecto en el último commit, que ya no están en disco.
3. Segundo plan: borrar `projects/.borrado-<id>/` con un `RemoveStep` recursivo.

El ejecutor revierte todo su plan ante cualquier fallo, y el commit corre sin cancelación. Si la limpieza estuviera en el mismo plan, un fallo o una cancelación después del commit devolvería la carpeta a un proyecto que git ya dio por borrado. Separados, el borrado queda registrado al terminar el primer plan. Si el segundo falla o no llega a correr, el comando termina con código 0 y el resultado dice que quedó la carpeta oculta, que el siguiente `project delete` de ese id borrará.

Un symlink o cualquier otra entrada se mueve con la carpeta, así que no hace falta rechazarlos.

Se agregan en `internal/sys/git` dos observaciones, con su adaptador local, ambas con `-z` y separadas por NUL para no recibir nombres entrecomillados:
- los archivos bajo una ruta en el último commit (`git ls-tree -r -z --name-only HEAD -- <ruta>`), que devuelve una lista vacía si el repo no tiene commits;
- los archivos sin seguimiento bajo una ruta, incluidos los ignorados (`git ls-files -z --others -- <ruta>`), porque un archivo ignorado del proyecto se perdería al limpiar. `checkDeleteCommittable` no sirve, porque `FileAtHead` lee un blob y `PathsDifferFromHead` no ve los archivos sin seguimiento.

El orden de las comprobaciones es el de `target delete`: `preflightCatalogMutation` primero (catálogo válido con código 3, identidad de git del catálogo). Esto funciona en todos los casos, porque nunca queda una carpeta de proyecto incompleta. Después, con `H` = los archivos de `projects/<id>/` en el último commit:
- **Carpeta en disco:** si `H` está vacío, `catalog.uncommitted`. Si `projects/<id>/` tiene cambios respecto del último commit o archivos sin seguimiento, o `workspaces/` tiene cambios o archivos sin seguimiento, también `catalog.uncommitted`. Si el proyecto tiene workspaces en el catálogo cargado, `project.in_use`. Si no, el plan de tres pasos.
- **Carpeta ausente y `H` no vacío** (un corte entre los pasos 1 y 2): el catálogo cargó sin el proyecto. Si `workspaces/` tiene cambios o archivos sin seguimiento, `catalog.uncommitted`: un workspace quitado a mano sin commit quedaría en el último commit apuntando al proyecto borrado. Si no, se hacen solo los pasos 2 y 3.
- **Carpeta ausente y `H` vacío:** `project.not_found`. Si quedó `projects/.borrado-<id>/` de un corte entre los pasos 2 y 3, se borra antes de devolver el error. Es la única modificación permitida junto a ese error.

*Alternativa descartada:* un `RemoveStep` por archivo, con `project.toml` al final y deshacer de carpetas en el ejecutor. Un corte después de borrar `project.toml` dejaba el catálogo inválido, y los symlinks no se restauraban.

### 5. Proyectos en administrar: los datos de `ProjectList` sin filtro

La entidad `proyectos` usa la lista de proyectos que el manager ya carga sin filtro, y aplica la visibilidad de administrar: un proyecto está a la vista si tiene alguna label del filtro. Sus labels a la vista son las del filtro, y los workspaces, solo los visibles.

El formulario de edición es el de crear, con `edit` y `orig` como en servidores e identidades, y el nombre fijo. Al guardar, manda en `--label` las labels marcadas más las ocultas que tenía. Si las labels, las identidades o los repositorios no cambiaron, no los manda. Los errores de `project edit` van a su campo por `details.field` (`labels`, `icon`, `identities`, `repositories`), que se agrega en `project edit` igual que en `target`/`identity`. `project.identity_in_use` filtra los workspaces nombrados por visibilidad y cuenta los ocultos. El formulario valida antes de mandar: con un filtro, al menos una label del filtro, como al crear; y al menos una identidad, salvo que el proyecto no tuviera ninguna y no se tocaron. Los resultados que llegan después (guardar, borrar) se muestran con la visibilidad del momento, desde los datos estructurados y no desde `Text()`.

### 6. Agentes en administrar: definiciones sin conectar, versiones por servidor

La TUI no puede importar `internal/agent` (archtest). `AgentListOptions` suma `NoState`, como `WorkspaceListOptions`: devuelve las definiciones del catálogo y de yoby sin conectarse, con `Installed` en falso. La lista de agentes sale de esa consulta, que no depende de ningún servidor. No es una opción del CLI.

Al entrar en `agentes`, el manager lanza además `AgentList{Target}` por cada servidor a la vista, en paralelo, con el plazo de `workspace list`. Las respuestas se guardan por servidor para la ficha. `r` vuelve a consultar.

Instalar o actualizar llama a `AgentInstall` o `AgentUpgrade` con un agente, el `Target` y `Progress` nil, y con un contexto propio que `q` → cancelar corta. Si falla porque SSH pidió algo, `t` lo repite con la terminal cedida, como la prueba de conexión. Al terminar, la visibilidad se decide con el filtro de ese momento. Un servidor que sigue a la vista se vuelve a consultar; uno oculto no se nombra, no se consulta y no ofrece `t`. Una segunda operación del mismo par agente-servidor no se lanza mientras corre la primera.

Cancelar no rompe la versión en uso: `installOne` instala en una carpeta nueva y la activa al final. Si se corta a mitad de `PlanActivate`, el ejecutor revierte el enlace. La activación cuenta como terminada cuando el plan completo terminó bien. Un test del comando cubre los dos lados de ese límite en `upgrade`. Una primera instalación cancelada queda sin instalar y se puede repetir.

### 7. Orden de implementación

Primero el catálogo y los comandos (edición, borrado, CLI), con sus tests. Después proyectos en administrar, y al final agentes, que no dependen del catálogo nuevo. Cada bloque queda en verde antes del siguiente.

## Risks / Trade-offs

- [Comentarios dentro del bloque de repositorios] → se pierden al cambiar los repositorios. El resultado lo avisa, y solo pasa si se piden `--repo` o `--no-repos`.
- [Una consulta de agentes por servidor en cada entrada] → con servidores apagados, la ficha muestra «no responde» después del plazo. No bloquea el manager y es lo mismo que hace el día a día con los estados.
- [`RenameStep` nuevo en el plan] → toca el aplicador compartido. Se cubre con un test de un commit que falla y devuelve la carpeta.
- [`projects/.borrado-<id>/` que queda si el paso 3 falla o se corta] → el catálogo la ignora. La borra el siguiente `project delete` de ese id, que termina con `project.not_found`.

## Migration Plan

No hay datos que migrar: `project.toml` mantiene su forma. Volver atrás es revertir el código.
