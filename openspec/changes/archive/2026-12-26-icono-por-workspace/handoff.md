# Handoff: icono-por-workspace

## Estado

- **Tarea:** archivado el 2026-12-26, con la autorización del usuario, con las specs sincronizadas. Revisión: Codex (dos rondas, corregidas) y Agy (aprobado con observaciones). Validación en vivo: los cinco pasos, confirmados por el usuario.
- **Agente y fecha:** Claude Code/Opus 5.5:implementador, 2026-12-26.
- Verificado: build, `gofmt -l`, `go vet ./...`, `go test ./...` y `-race` del manager fuera del sandbox; `TestRemoteSSH` contra `yohany@192.168.1.18`.

## Roles

- Planificador: Claude Code (Opus 5.5), en la rama base `main`.
- Implementador: Claude Code (Opus 5.5), asignado por el usuario el 2026-12-25 (`/openspec-apply-change`).
- Revisor de la implementación: Codex · gpt-6.3-astra (high), asignado por el usuario el 2026-12-26.

## Decisiones del usuario (2026-12-25)

- Cada workspace tiene su propio ícono; la ventana usa ese, y el del proyecto queda para agruparlos en el manager.
- Valor por defecto: la familia del proyecto con el nombre del workspace como semilla; los workspaces existentes pasan a ese valor.
- La familia sale siempre del proyecto, también si en el futuro el proyecto usa una imagen propia. No hay familia de reserva fija.
- En el formulario de workspace se cambian la familia y la semilla.
- Descartados: marco, bolita y rombo de color.

## Supuestos del planificador (confirmados por el usuario, 2026-12-25)

- La fila de la lista lleva dos íconos: el del workspace delante de su nombre y el del proyecto donde está hoy, junto al nombre del proyecto (corrección del usuario). En la vista previa, el del proyecto va chico junto a su nombre.
- Cambiar el ícono después de crear: por CLI (`workspace edit`), no desde el manager.

## Revisión de la propuesta

### Ronda 1 (2026-12-25): cambios necesarios en las dos

- Revisores: OpenCode · GPT-6.3 Astra (medio), sesión ses_d50f52c1affe361SxLJEYeWXSW, y Agy · Gemini Neon (medio), sesión 34045d40-93c0-4185-8e85-9f1f62258775.

| Hallazgo | Respuesta |
|---|---|
| Semilla por defecto de más de 64 caracteres, rechazada al dibujar (OpenCode, alto) | Decisión del usuario: se quita el límite de 64 de la semilla, en proyectos y workspaces (MODIFIED «Ícono de un proyecto», tarea 1.3, ADR-0042). Se descartó un hash. |
| `workspace edit` cortado antes del commit (OpenCode, alto) | Escenario «Edición cortada antes del commit» y «sin cambios» solo si el archivo está registrado, como `project edit`. |
| «MUST NOT declararlo» leído como regla de validación (OpenCode, medio) | Solo al escribir; al leer se acepta y sigue siendo propio (escenario nuevo). |
| Códigos de salida y errores de `edit` y `create --icon` (las dos, medio) | Alineados con `project edit`: código 2 de uso, código 1 con `workspace.not_found`, ícono inválido y `workspace.edit_unsupported`. Requisito nuevo «Edición de un workspace rechazada». |
| `--icon` igual al de por defecto (las dos, medio) | Quita la declaración; escenario «Elegir el de por defecto». |
| Filas que se crean o fallaron, sin ícono en `list` (OpenCode, medio) | design.md: la fila pendiente guarda el ícono resuelto; el reintento conserva familia y semilla tocadas (tarea 3.3). |
| «Íconos distintos» no está garantizado (OpenCode, medio) | Los escenarios prometen `estilo:semilla`; el ADR lo aclara. |
| Ícono en el texto de `workspace list` (las dos) | Solo en `--json`, como `project list`. |
| `Lista del día a día` sin MODIFIED; propuesta incompleta (Agy, bajo) | MODIFIED agregado; propuesta corregida. |
| Semilla inválida en el formulario (Agy, bajo) | Escenario «Semilla inválida»; design.md dice «al aceptar, antes de crear». |
| El ADR-0041 no nombra el ícono del proyecto (Agy, bajo) | El ADR-0042 reemplaza en parte solo el ADR-0037; el ADR-0041 no cambia (tarea 4.3). |
| Impacto en `internal/workspace`; clave `raw:raw:` (OpenCode, bajo) | Agregados a la propuesta, el diseño y las tareas 2.1 y 3.1. |

### Ronda 2 (2026-12-25)

- OpenCode · GPT-6.3 Astra (medio), sesión ses_d50ed99fcffe36os6O8QKvwKit: cambios necesarios. Los 12 de la ronda 1, resueltos.
- Agy · Gemini Neon (medio), sesión 188b36ee-0680-4a75-9e02-c7221a4ac6b9: aprobado con observaciones. Los 12 de la ronda 1, resueltos.

| Hallazgo | Respuesta |
|---|---|
| `workspace edit` sin exclusión frente a `delete` u otra edición (OpenCode, alto) | Candado local de la ficha, sin esperar, en `edit` y en el paso de `delete` que la quita; `workspace.busy` (escenario «Mientras se borra», design.md, tarea 2.2). No se toma la exclusión del target: `edit` no se conecta, y cada host tiene su clon del catálogo. |
| El formulario decide el valor por defecto (OpenCode, bajo) | El formulario solo compone la vista previa; `WorkspaceCreate`/`Check` deciden y omiten; la fila pendiente usa el ícono de `Check`. |
| Volver atrás con semillas largas de proyecto (OpenCode, bajo) | Agregado al plan de migración. |
| Propuesta: límite de la semilla y `create --icon` en `internal/cli` (Agy, bajo) | Agregados. |
| Numeración 1.1, 1.3, 1.2 (Agy, bajo) | Renumerado. |
| `--icon ""` confundido con omitido (Agy, bajo) | Tarea 2.1: `SetIcon` como `project create`. |

### Ronda 3 (2026-12-25): cambios necesarios en las dos

- OpenCode · GPT-6.3 Astra (medio), sesión ses_d50e8bea2ffetcJHypgxdkWYVV; Agy · Gemini Neon (medio), sesión 118ff79f-fab7-4880-8132-9c4afc89c1d1. Los dos: 5 de 6 de la ronda 2 resueltos; queda el candado de la ficha.

| Hallazgo | Respuesta |
|---|---|
| `delete` toma el candado demasiado tarde, después de confirmar y borrar en el target (las dos; OpenCode alto, Agy medio) | `delete` lo toma al empezar su parte exclusiva, junto a `connectWorkspace`, y lo suelta al terminar (design.md, tarea 2.2, escenario «Borrar mientras se edita»). |
| `create` no toma el candado: `edit` puede commitear una ficha a medio crear (OpenCode, alto) | `create` lo toma antes de escribir la ficha y hasta su commit o su reversión (escenario «Mientras se crea», test en `workspace_test.go`). |

## Observaciones del usuario

- Vista previa y ficha: el ícono chico del proyecto iba pegado a su nombre. Corregido: un espacio entre ambos, como en la fila (test `TestProjectIconSpacedFromName`, internal/tui/icon_test.go).
- Formulario de workspace: con una mayúscula en el nombre, la semilla la copia y el ícono de la cabecera es un cuadrado gris. Opciones para después: que la semilla siga al nombre en minúsculas, o que la cabecera diga por qué no hay ícono. Decidir con el usuario.
- Menú `espacio` (fuera de este cambio; viene del día a día del manager): abre con el buscador activo y muestra al lado de cada acción su tecla de la lista (`f`, `r`, `q`…). La primera impresión es que esa tecla la ejecuta, pero se escribe en el buscador (solo pone esa acción primera, `keys.go`, `menu()`). Las teclas son ayuda para fuera del menú y confunden dentro de él. Decidir con el usuario cómo resolverlo antes de cambiar nada; va a la nota del manager en ROADMAP al archivar.

## Revisión de la implementación

### Ronda 1 (2026-12-26): cambios necesarios

Codex · gpt-6.3-astra (high), sesión 01a2b32a-0937-7081-836c-f58727a715b2. Un alto, cuatro medios y un bajo; todos corregidos:

| Hallazgo | Corrección |
|---|---|
| (Alto) El candado de la ficha dependía de `XDG_RUNTIME_DIR`: una sesión sin esa variable no veía el de otra con ella | Vive en la base estable de los candados del workspace (`/tmp/yoby-<uid>/locks/_ficha-<ws>.lock`, `workspaceCardLockBase`). Test `TestWorkspaceCardLockIgnoresRuntimeDir`. Los candados de proyecto y de `local.toml` comparten la forma anterior; queda fuera de este cambio |
| (Medio) Pedir el ícono ya declarado con otro formato reescribía la línea y commiteaba | Si el valor declarado es el pedido (o no hay ninguno y se pide el de por defecto), se conservan los bytes. Test `TestWorkspaceEditSameIconKeepsBytes` |
| (Medio) A 80×24 el error general de `Check` quedaba fuera de la vista | El error es parte de «crear» y el recorrido lo muestra con el botón. Test `TestFormGeneralErrorVisibleAt80x24` |
| (Medio) `r` no actualizaba el ícono de los proyectos | `r` también relee los proyectos (`reloadProjects`) y pide las imágenes nuevas. Ampliado `TestIconsFollowRefresh` |
| (Medio) Agregar `icon` detrás de una `branch` en varias líneas fallaba | Se inserta solo detrás de una asignación completa, como en `project edit`. Caso nuevo en `TestEditWorkspaceIconTOML` |
| (Bajo) ARCHITECTURE.md: la fila del ADR-0037 decía que los workspaces heredan el ícono | Corregida |

### Ronda 2 (2026-12-26): cambios necesarios

Codex · gpt-6.3-astra (high), sesión 01a2b355-ad4b-7ad1-be9d-1bb4345c22e8. Los seis de la ronda 1, resueltos. Dos nuevos, corregidos:

| Hallazgo | Corrección |
|---|---|
| (Medio) Con un `icon` en varias líneas igual a lo pedido, «sin cambios» saltaba el rechazo `workspace.edit_unsupported` (y commiteaba si estaba pendiente) | El editor corre siempre; recién después, si el valor coincide, se conservan los bytes. Casos nuevos en `TestWorkspaceEditRefusals` y `TestWorkspaceEditMultilineSamePending` |
| (Bajo) `r` consultaba los targets antes de aplicar las labels releídas, y no ajustaba la selección | `r` relee los proyectos y, al llegar, ajusta la selección y consulta los targets a la vista, como `applyFilter`. Test `TestRefreshFollowsProjectLabels` (internal/tui/filter_test.go) |

### Agy (2026-12-26): aprobado con observaciones

Agy · gemini-4-neon (medio), sesión c37efe68-2c6d-4cbf-ba84-66d6fe51f8a0, en paralelo con la ronda 2 de Codex (vio el código anterior a esas correcciones). Los seis de la ronda 1, resueltos; cumple specs, ADR-0042 y §3.5. Un bajo, corregido: `TestWorkspaceCardLockIgnoresRuntimeDir` probaba con la base ya cambiada por `setupIsolatedEnv`; ahora compara antes la base de producción con y sin `XDG_RUNTIME_DIR`.

Tras las correcciones de la ronda 2 y de Agy: build, `gofmt -l`, `go vet`, `go test ./...` y `-race` del manager en verde, fuera del sandbox (2026-12-26). Dentro del sandbox, `TestTerminalYobyWithoutArguments` falla al compilar yoby; fuera pasa.

## Validación en vivo (4.2)

- Paso 1 (2026-12-26): binario nuevo instalado (`workspace edit --help` existe); `workspace list --json` da íconos distintos a `pr-32` y `pr-32-srv`. Confirmado por el usuario.
- Paso 2 (2026-12-26): `open pr-32` y `open pr-32-srv` con `--new-window`: en la barra (DMS) cada ventana tiene su propio ícono, distinto del de la otra, y es el que muestra el manager delante del nombre del workspace. Confirmado por el usuario.
- Paso 3 (2026-12-26): `workspace edit pr-32-srv --icon rings:remoto` cambia y commitea; repetido, «nada que cambiar» sin commit. En el manager, el ícono nuevo delante del nombre, en la vista previa y en la ficha, y el del proyecto junto a su nombre, con el espacio. Confirmado por el usuario.
- Paso 4 (2026-12-26): `workspace edit pr-32-srv --no-icon` vuelve al de por defecto en yoby y en el manager (confirmado por el usuario), pero la barra de DMS seguía con `rings` aunque cerró y reabrió la ventana. En disco estaban el SVG nuevo y la `.desktop` (misma ruta): DMS guarda la imagen según su ruta. **Corregido:** el SVG va en `icons/dev.yoby.ws-<ws>/<hash del contenido>.svg` y yoby vacía esa carpeta y quita el suelto de antes (ADR-0042, que reemplaza en parte la ruta del ADR-0041; escenario «Cambia el ícono del workspace» en la spec de terminal; tests en internal/terminal/terminal_test.go, open_test.go y workspace_delete_test.go). Repetido con el binario nuevo: `edit --icon rings:remoto` + `open` y `edit --no-icon` + `open`, y la barra cambia bien en los dos sentidos. Confirmado por el usuario.
- Paso 5 (2026-12-26): crear un workspace desde el manager cambiando la familia: confirmado por el usuario. Observación: con una mayúscula en el nombre, la semilla la copia y la cabecera muestra un cuadrado gris (ícono inválido); el nombre también es inválido y `Check` lo rechaza. No bloquea; anotado en «Observaciones del usuario».

## Próximo paso

1. Si el usuario lo pide, ronda 3 de Codex solo sobre las dos correcciones de la ronda 2 (los dos revisores ya no tienen bloqueantes abiertos).
2. Validación en vivo (4.2), un paso a la vez con el usuario: `pr-32` y `pr-32-srv` con íconos distintos en la barra y en el manager; `workspace edit --icon` y `--no-icon`; crear uno desde el manager cambiando la familia.
3. Con autorización del usuario: archivar (y preguntar aparte por la sincronización de specs); la fila del ROADMAP pasa a ✅.

## Hallazgos

- La barra de DMS guarda la imagen del ícono según su ruta → promovido a ADR-0042 (ruta por contenido) y a tests en internal/terminal/terminal_test.go. No va a AGENTS.md §4: es propio del ícono de la ventana.
- Observaciones del usuario sin decidir (menú `espacio`, mayúscula en el nombre) → promovidas a la nota de H8 en ROADMAP.md.

- (Del entorno de Claude Code, no del repo; no se promueve) La caché de Go (`~/.cache/go-build`) queda de solo lectura en el sandbox tras una corrida fuera: usar `GOCACHE=$TMPDIR/gocache`.
- La suite completa necesita correr fuera del sandbox de Claude Code: los tests de sockets Unix (ssh-agent) fallan dentro con «operation not permitted». La base estaba en verde fuera.

## Decisiones menores

- API del catálogo: `Workspace.Icon(project)`, `Workspace.DeclaredIcon()`, `catalog.DefaultWorkspaceIcon(id, project)`, `catalog.EditWorkspaceIconTOML(existing, *Icon)` (nil quita). `ParseWorkspaceFile` también lee el ícono.
- Candado de la ficha: `acquireWorkspaceCardLock` (target `_ficha`, sin esperar) en catalog_lock.go. `create` lo toma junto a la exclusión del target, antes de tocarlo (más temprano que «antes de escribir la ficha»: así un `busy` no deja nada que revertir); `delete`, antes de `connectWorkspace`.
- `setupIsolatedEnv` (tests de commands) aísla `XDG_RUNTIME_DIR` y la base del candado de la ficha (`workspaceCardLockBase`) en carpetas propias.
- Código de error del ícono inválido: `workspace.invalid_icon`. `WorkspaceCreateResult.Icon` y `WorkspaceEditResult{Icon, Declared, Changed}`.
- Manager: la caché de íconos es por ícono (`iconKey(raw)` = `raw:<ícono>`, `requestIcon`), y `entry.icon` viene de `WorkspaceListItem.Icon` (se actualiza en cada consulta) o del `Check` de la creación. La ficha también muestra el ícono chico del proyecto, como la vista previa, para que la cantidad de imágenes no cambie al pasar de una a otra.
- Fila de la lista: el ancho del workspace pasó de 2/5 a 1/2 del disponible, para que `pr-32-srv` entre entero a 80×24 con el ícono nuevo.
- Formulario de workspace: con los dos campos nuevos, a 80×24 se recorre (ya lo hacía con «↓ N más»); `semilla` recibe el error `workspace.invalid_icon`. La semilla vacía la rechaza `Check` (la forma `estilo:` no es válida).
- Un `icon` nuevo va detrás del último campo de yoby que lo precede (id, project, target, identity, branch), como en el editor de targets.
