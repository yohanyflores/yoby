# Handoff: manager-administrar-proyectos-y-agentes

## Estado
- **Tarea:** bloques 1–3 y 4.1 terminados: build, `gofmt -l`, `go vet ./...`, `go test ./...` (fuera del sandbox) y `go test -race ./internal/tui/` en verde el 2026-12-27. Sin commits, en `main`.
- **Agente y fecha:** Claude Code/Opus 5.5:implementador, 2026-12-27, en `main` (sin commits). Suite de partida en verde (fuera del sandbox: los tests de sockets Unix fallan dentro).

## Roles
- **Planificador:** Claude Code (Opus 5.5)
- **Implementador:** Claude Code (Opus 5.5), sesión nueva, pedido con `/openspec-apply-change` el 2026-12-27
- **Revisores de la propuesta:** OpenCode · openai/gpt-6.3-astra (medium) y Agy · gemini-4-neon (medium), los mismos del cambio anterior; ronda 1 lanzada el 2026-12-27
- **Revisores del código:** Agy · gemini-4-neon (medium), ronda 1, y OpenCode · openai/gpt-6.3-astra (medium), ronda 2, elegidos por el usuario el 2026-12-27

## Próximo paso
Archivar, con la autorización del usuario («cerremos el cambio», 2026-12-27). Hecho antes: validación en vivo (4.2), dos rondas de revisión del código con sus correcciones, y la lista previa a archivar: `docs/ARCHITECTURE.md` (sí altera la TUI y los comandos de proyectos: estado y fila de `internal/tui`), hallazgos promovidos (el de `TestStepKindsClassified` ya es un test; el de `GOCACHE` y los sockets es del sandbox de Claude Code, no del repo; `catalog.uncommitted` va al roadmap como fast-track) y `docs/ROADMAP.md` (fila de la entrega, H8, y las filas de dos líneas). Sin commits en `main`.

## Validación en vivo (4.2)
- 2026-12-27, paso 1 — el panel nuevo: confirmado por el usuario («lo vi bien»).
- 2026-12-27, paso 2 — ficha de un proyecto real: el usuario vio que le faltaba el ícono (estaba en la lista y no en la ficha); lo demás, bien. Corregido: la cabecera de la ficha lleva el ícono grande del proyecto con el nombre en su color, como la vista previa de un workspace (`adminDetail` devuelve también las imágenes). Test: `TestAdminProjectFichaIcon`. Confirmado por el usuario («ya se ve el ícono»).
- 2026-12-27, paso 3 — cambiar la identidad permitida de un proyecto de prueba, e intentar quitar una en uso: confirmado por el usuario («las dos partes se ven bien»).
- 2026-12-27, paso 4 — agregar un repositorio a un proyecto con workspaces y ver el aviso: confirmado por el usuario («se ve bien el aviso»).
- 2026-12-27, paso 5 — borrar un proyecto de prueba: confirmado por el usuario («se borró bien»).
- 2026-12-27, paso 6 — versiones de los agentes en esta máquina y en el servidor: confirmado por el usuario («se ven bien las versiones»).
- 2026-12-27, paso 7 — actualizar un agente en un servidor: el usuario actualizó los agentes desde el manager (`espacio` sobre el servidor), en los remotos y en laptop, y se actualizaron. El usuario comprobó en los workspaces que los agentes quedaron actualizados y funcionando.
- 2026-12-27, durante la validación: el usuario notó que un clic en `día a día` o `administrar` de la barra de arriba no cambiaba de modo; nunca estuvo especificado. Con su OK se sumó a este cambio: escenario «Cambiar de modo con el mouse» en la delta del manager (requisito «Modo administrar»), tarea 3.5 y `TestAdminModeClick`. Solo donde `tab` cambia de modo (día a día, administrar y la ficha); con una ventana abierta, no.
- 2026-12-27, paso 8 — administrar con un filtro, y el clic en los modos: el usuario dijo «veo lo que dices» (se toma como confirmado; si algo no se vio así, se reabre).
- 2026-12-27, decisión del usuario para un cambio aparte, después de este: filas de dos líneas solo en las listas de administrar (son angostas), adaptables al alto de la terminal, con un ícono intermedio; el día a día no se toca. Llevarlo a docs/ROADMAP.md al archivar.

## Decisiones menores
- Decisiones del usuario (2026-12-27): un solo cambio para proyectos y agentes. Los repositorios cambian solo en el catálogo, sin tocar los workspaces y avisando cuáles conservan los anteriores. Borrar un proyecto, solo sin workspaces. Quitar una identidad en uso se rechaza nombrando los workspaces. Agentes: ver la versión por servidor e instalar o actualizar desde `espacio`; las cuentas siguen en la ficha del workspace. Se trabaja en `main`.
- Panel como el prototipo elegido: `trabajo` = workspaces y proyectos; `máquinas` = servidores y agentes; `tuyo` = identidades.
- Con un filtro, la lista de agentes no se filtra (son definiciones), pero sus versiones se muestran solo en los servidores a la vista.
- Las herramientas del proyecto (mise) no entran en la ficha: quedan para la quinta entrega, con el perfil.
- `project edit --repo` no prueba el acceso a los repositorios (tampoco `create`): el error aparece al clonar.
- Tras la ronda 1 (2026-12-27): un repositorio agregado sí llega a los workspaces existentes al abrirlos (`yoby open` ya lo hace); el aviso lo dice. Editar con filtro exige una label del filtro, como crear. Editar exige al menos una identidad. La lista de agentes sale de `AgentList{NoState}`, sin conectarse.
- El panel del workspace (pendiente del roadmap) se decide al cerrar este cambio.

## Hallazgos
- En el sandbox de Claude Code, `go` necesita `GOCACHE=$TMPDIR/gocache` (la caché del usuario es de solo lectura) y los tests con sockets Unix fallan: la suite completa se corre fuera del sandbox.
- `TestStepKindsClassified` (`internal/workspace/mount_rule_test.go`) exige clasificar cada `StepKind` nuevo: `rename` va con los que escriben por ruta (origen y destino).
- Pendiente aparte (fast-track, sin aprobar): que `catalog.uncommitted` nombre los archivos sin registrar. Apareció el 2026-12-27 al borrar `prueba-yoby`.

## Decisiones menores (implementación)
- `EditProjectTOMLReport` devuelve además si se perdieron comentarios; `EditProjectTOML` queda como envoltorio.
- `ProjectEditResult` suma `repos_added`, `repos_removed`, `repos_url_changed` y `workspaces` (solo si cambian los repositorios de un proyecto con workspaces), y `ProjectReposNotice(added, removed, moved, workspaces, hidden)` exportada para que el manager arme el aviso filtrado.
- `project delete` toma el candado del proyecto (el de `project lock` y la importación de mise) y, si quedó `projects/.borrado-<id>/` de un borrado ya registrado, la borra antes de mover.
- `catalog.uncommitted` de `project delete` no nombra los archivos (queda para el fast-track pendiente).
- `ProjectEditResult.LostComments` (json `lost_comments`) y `ProjectCommentsNotice(path)` exportada: el manager arma los avisos desde los datos, no desde `Notices`.
- `agent list` usa el plazo de conexión de `workspace list` (`listConnectTimeout`) también en el CLI: es una consulta, como `workspace list`.
- En el manager, el formulario de editar un proyecto cuenta como de administrar (`adminForm`): se guarda con `acceptAdminForm` y su resultado llega como `adminSavedMsg`, como servidores e identidades.
- Con poco ancho, la fila de un proyecto abrevia la cantidad («2 ws») para que entren las labels; si tampoco entran, solo la cantidad. Las pestañas de la ficha pierden sus espacios si no entran (80×24).
- Guardar y borrar un proyecto, como servidores e identidades, no se cortan al salir con «cancelar»: se espera su resultado. Lo de agentes (consultas, instalaciones y actualizaciones) sí se corta.
- Al entrar en `agentes` (también volviendo con `J K`) se consultan otra vez los servidores a la vista, como pide la spec; `r` también. Una consulta en curso no se repite.
- Un servidor que no respondió, o que todavía no respondió, no ofrece instalar ni actualizar: sin la consulta no se sabe cuál de las dos.
- Un workspace de un proyecto a la vista siempre está a la vista: el «contando los ocultos» del borrado se cumple contando todos los workspaces de `ProjectList`.

## Revisión de la propuesta

### Ronda 1 — OpenCode · openai/gpt-6.3-astra (medium), 2026-12-27
Veredicto: con cambios. 4 altos, 8 medios y 2 bajos. Verificados por el planificador: repos (spec workspaces «Repositorios faltantes al abrir»), `PathsDifferFromHead` sin los archivos sin seguimiento, `parseProjectRepos` ya extraído y sin prueba remota.
- Alto: el borrado de una carpeta no sirve con `FileAtHead`/`PathsDifferFromHead`, que no ven árboles ni archivos sin seguimiento.
- Alto: un corte en medio de los `RemoveStep` deja la carpeta sin `project.toml`, o con cambios pendientes.
- Alto: la lista de agentes no puede salir de las respuestas de los servidores; hace falta una consulta local de las definiciones (`agent.Definitions`).
- Alto: `yoby open` clona los repositorios agregados en los workspaces existentes; el aviso debe decir eso.
- Medio: nombres explícitos de repositorios; quitar la última identidad; quitar la última label visible al editar; resultados tardíos con filtro (edición, borrado, agentes, reconsulta de un servidor oculto); escenario imposible «workspace oculto»; `J` y «Teclas de administrar» con el orden nuevo; límite de la cancelación de una actualización; symlinks en el borrado restaurable.
- Bajo: `CheckProjectRepos` es local; las tres condiciones de `catalog.uncommitted`.

### Ronda 1 — Agy · gemini-4-neon (medium), 2026-12-27
Veredicto: con cambios. 2 altos (borrado de carpeta con git; lista de agentes sin servidores, además archtest prohíbe que la TUI importe `internal/agent`), 4 medios (escenario imposible, label del filtro e identidades vacías al editar, reconsulta de un servidor oculto, `J`) y 2 bajos (`CheckRepos`, nombres de repos). Confirmó que la cancelación de `upgrade` no rompe la versión en uso (`installOne` cambia el enlace al final).

### Correcciones de la ronda 1 (planificador, 2026-12-27)
Se aplicaron todos los hallazgos de las dos revisiones:
- Borrado de proyecto: observaciones nuevas de git, comparación con el último commit antes de cargar el catálogo, recuperación de los dos cortes, `project.delete_unsupported` para symlinks, y las tres condiciones de `catalog.uncommitted`.
- Agentes: `AgentList{NoState}`; resultados tardíos y reconsulta con el filtro del momento; la cancelación deja el agente usable, con un test del comando.
- Repositorios: el aviso dice que se clonan al abrir, y se conservan los nombres propios.
- Formulario: label del filtro e identidades; escenario imposible reemplazado; «Teclas de administrar» modificado por `J`.
- Bajos: wording de `CheckRepos`.

### Ronda 2 — OpenCode · openai/gpt-6.3-astra (medium), 2026-12-27
Veredicto: con cambios. Ronda 1: 8 resueltos y 6 en parte. Hallazgos nuevos:
- N1 (alto): un `H` vacío con la carpeta en disco es `catalog.uncommitted`, no `project.not_found`.
- N2 (alto): la recuperación sin `project.toml` no prueba que ya se haya comprobado `in_use`; tampoco se ven los workspaces sin seguimiento.
- N3 (alto): `parseProjectRepos` valida la unicidad antes de conservar los nombres, y el formulario también la valida (`CheckRepos`).
- N4 (alto): `open` clona por nombre de carpeta; si cambia la URL y se conserva el nombre, no reclona.
- N5 (alto): cancelar una primera instalación no puede dejar el agente usable.
- N6 (alto): las tres condiciones de `catalog.uncommitted` amplían target e identidad sin tareas.
- N7 (medio): el orden del corte del escenario contradice el plan.
- N8 (medio): URLs repetidas hacen ambigua la correspondencia por URL.
Verificado por el planificador: el catálogo falla con una carpeta de proyecto sin `project.toml` (`loadProjects`) e ignora las carpetas que empiezan con punto. Corrección prevista para el borrado: mover la carpeta a un nombre con punto, hacer el commit y borrarla después.

### Ronda 2 — Agy · gemini-4-neon (medium), 2026-12-27
Veredicto: con cambios. Ronda 1 resuelta salvo el borrado y los nombres de repositorios. Nuevos: un `H` vacío con la carpeta en disco (alto, igual que N1); `parseProjectRepos` sin los nombres previos (medio, igual que N3); observar antes de cargar el catálogo pierde el código 3 y la identidad de git (medio).

### Correcciones de la ronda 2 (planificador, 2026-12-27)
- Borrado: se mueve la carpeta a `projects/.borrado-<id>/` (con un `RenameStep` restaurable), se hace el commit y se limpia. Así el catálogo nunca queda con una carpeta sin `project.toml`, se usa `preflightCatalogMutation` primero, y sobran el deshacer de carpetas y `project.delete_unsupported`. Con eso quedan resueltos N1, N2, N7, los symlinks y el código 3.
- `catalog.uncommitted`: el texto vigente de target e identidad queda igual; las condiciones nuevas son solo de proyecto (N6). Los `workspaces/` sin seguimiento cuentan.
- Repositorios: `parseProjectRepos` y `CheckRepos` reciben el mapa `url → name` (N3); una URL repetida da `project.edit_unsupported` (N8); el aviso dice que una carpeta existente no se reemplaza aunque cambie la URL (N4).
- Cancelación: una primera instalación cancelada puede quedar sin instalar y se puede repetir (N5); la activación termina con el plan completo.

### Ronda 3 — OpenCode · openai/gpt-6.3-astra (medium), 2026-12-27
Veredicto: con cambios. Ronda 2 resuelta, salvo N1 y N2, que quedaron en parte. El borrado con rename es viable: el commit de archivos ausentes funciona, lo comprobó con git real. Hallazgos nuevos:
- R3-1 (alto): un plan único revierte el movimiento si falla la limpieza o se cancela después del commit.
- R3-2 (alto): la recuperación no miraba `workspaces/`.
- R3-3 (alto): `--exclude-standard` oculta los ignorados, que la limpieza borraría.
- R3-4 (medio): `ls-tree` sin HEAD da 128.
- R3-5 (medio): sin `-z`, los nombres con tilde fallan en el commit.
- R3-6 (medio): limpiar antes de `project.not_found` contradecía «sin modificar nada».

### Correcciones de la ronda 3 (planificador, 2026-12-27)
Todas aplicadas:
- Dos planes: movimiento y commit, y después la limpieza; si la limpieza falla, código 0 con aviso.
- `workspaces/` se comprueba también al recuperar.
- Los ignorados se ven (`ls-files -z --others`).
- `ls-tree -z` devuelve vacío sin commits.
- Excepción explícita para la limpieza junto a `project.not_found`.
- Tests en las tareas 1.4 y 1.6.

## Revisión de la implementación

### Ronda 1 — Agy · gemini-4-neon (medium), 2026-12-27
Veredicto: con cambios. 0 altos, 2 medios y 3 bajos. Verificó en verde gofmt, vet, build, `-race` de la TUI, archtest y los tests del cambio; la suite completa no la pudo correr (sockets Unix con un `TMPDIR` largo y `/tmp` lleno).
- Medio: en la pestaña `servidores` de un agente, las líneas de error de un servidor corrían la fila elegida respecto de su servidor.
- Medio: solo reordenar los repositorios de un proyecto con workspaces daba un aviso vacío («Los workspaces no cambian… » sin más).
- Bajo: un filtro que achica la pestaña `servidores` dejaba la fila elegida fuera de la lista.
- Bajo: el resultado de borrar un proyecto se juzgaba con datos que se releen después (sin efecto hoy: el día a día conserva el proyecto borrado).
- Bajo: cambiar el filtro en `agentes` no consultaba los servidores que quedaban a la vista.

### Correcciones de la ronda 1 (implementador, 2026-12-27)
Se aplicaron los cinco:
- Los errores de los agentes van debajo de la lista, una fila por servidor (`TestAdminAgentErrorKeepsRows`, que fallaba antes).
- `project edit` no da aviso ni `workspaces` si solo cambia el orden (caso en `TestProjectEditRepos`).
- `adminFix` acota la fila de las pestañas que eligen filas, y `applyFilter` consulta los servidores en `agentes` (`TestAdminAgentFilterRows`, que fallaba antes).
- El borrado de un proyecto se juzga con las labels guardadas al confirmar (`TestAdminProjectDeleteSameFilter`, como guarda).
- Suite completa (fuera del sandbox), `gofmt`, `vet` y `-race` de la TUI en verde. Para correrla hubo que liberar `/tmp` (estaba al 100 %): se borraron la caché de Go de esta sesión y temporales de `go build`.

### Ronda 2 — OpenCode · openai/gpt-6.3-astra (medium), 2026-12-27
Los cinco hallazgos de la ronda 1, resueltos. Veredicto: con cambios. Marcó 8 altos y 4 medios; leídos con §3.8, ninguno incumple un requisito de forma grave, pero casi todos eran bugs reales y baratos de arreglar.
- Guardar un proyecto juzgaba la visibilidad con las labels de antes: un proyecto al que se le quitó la label del filtro puesto mientras se guardaba se nombraba.
- Una instalación que termina en un servidor ya oculto borraba su consulta en curso, y la salida no la esperaba.
- Una consulta que empezó antes de terminar una instalación la pisaba al responder: el menú volvía a ofrecer instalar.
- Un fallo de instalación tapaba la versión que respondía la consulta de después.
- Crear un proyecto (`n`) no contaba como en curso para salir. Venía del cambio que agregó crear proyectos, y el arreglo era trivial.
- Una edición de repositorios cortada antes del commit pierde sus avisos al repetirla. **No se corrige:** el catálogo queda bien y el comando es recuperable (§3.8); solo falta un aviso informativo.
- `project.edit_unsupported` sin `details.field`: el error no iba a su campo.
- Borrar un proyecto dejaba sus labels en el filtro del día a día.
- Al quitar el filtro en administrar no se pedían los íconos de los proyectos sin workspaces.
- Un clic en la barra de modos con una ventana abierta no la cerraba (la spec de mouse pide que un clic fuera de una ventana sea `esc`).
- Tests: los rechazos de repositorios no comprobaban HEAD antes del commit siguiente; el test del nombre propio no lo probaba (el fake deducía los nombres de nuevo).

### Correcciones de la ronda 2 (implementador, 2026-12-27)
Cada corrección tiene un test que falla sin ella (comprobado mutando el código):
- `savedShown` juzga un proyecto guardado con las labels del resultado (`TestAdminProjectSavedNewLabels`).
- La consulta en curso de un servidor que queda oculto no se borra ni se corta: sigue contando y se descarta al responder (`TestAdminAgentHiddenDoneKeepsQuery`). Cortarla hacía al test depender del orden de los mensajes.
- `agentQuery.again`: una consulta que empezó antes de terminar la operación se repite al responder (`TestAdminAgentStaleQuery`).
- Un fallo se muestra junto a la versión que respondió la consulta (`TestAdminAgentFailShowsVersion`).
- `ProjectCreate` cuenta en `admOps` hasta su resultado (`TestQuitProjectCreateWait`).
- `editedField`: si se pidió cambiar un solo campo, `edit_unsupported` lleva su `details.field` (caso en `TestProjectEditRejected`).
- El proyecto borrado sale de `m.projects` (`TestAdminProjectDeleteLabels`), y `applyFilter` en administrar pide los íconos de los proyectos (`TestAdminProjectIconsOnFilter`).
- El clic en la barra de modos solo se atiende en la lista, administrar y la ficha; con una ventana abierta, la cierra (`TestAdminModeClick` ampliado).
- Tests: HEAD y `status` tras los rechazos en `TestProjectEditRepos`; el fake de `project edit` conserva los nombres previos, y `TestAdminProjectRepoOwnName` falla si el formulario valida sin ellos.
- Suite completa fuera del sandbox, `gofmt`, `vet` y `-race` de la TUI (varias veces) en verde.
