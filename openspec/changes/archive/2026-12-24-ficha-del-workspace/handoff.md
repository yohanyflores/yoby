# Handoff: ficha-del-workspace

## Estado
- **Tarea:** implementación hecha: grupos 1–5, 6.1 y 6.2 en `[x]`. Falta 6.3 (validación en vivo, con el usuario) y el cierre.
- 6.1 (2026-12-23): `CGO_ENABLED=0 go build ./...`, `go vet ./...` y `gofmt` limpios; `go test ./...` en verde **fuera del sandbox** (dentro, fallan los paquetes que crean sockets Unix); `go test -race ./internal/tui` en verde; `openspec validate ficha-del-workspace --strict` válido.
- 6.2 (2026-12-23): pantallas de la ficha miradas a 120×30 y 80×24 con `screen()` (cuentas, alcance, agregar, espera, dejar de esperar, inbox, limpiar, confirmar, ajustes, lugar, ayuda). Se corrigió lo visto: la espera se muestra desde arriba, la carpeta larga se parte y la ayuda entra sin cortes.
- 6.3 (2026-12-23), confirmado por el usuario: en la lista el ícono se ve bien; en la ficha y con el menú de `espacio` se volvía un bloque de un color, y al volver con `esc` reaparecía. Corregido (ver Decisiones menores) y confirmado por el usuario: los íconos ya se ven.
- 6.3, paso 1, confirmado por el usuario: `→` cambia la vista previa por la ficha con las cuentas; `→` el inbox; `→` los ajustes; `esc` vuelve a la vista previa.
- 6.3, paso 2, confirmado por el usuario: en un workspace remoto cambió de cuenta con `⏎` y el `●` pasó a la nueva. También vio la línea «↳ cambia…» y el aviso «<agente> usa la cuenta <x>.».
- 6.3, paso 3, confirmado por el usuario: `+` con el alcance antes de aceptar, la espera con la anterior guardada y cómo iniciar sesión, `esc` deja de esperar con sus avisos, y `⏎` sobre la anterior la vuelve a activar.
- 6.3, paso 4 (agregar con inicio de sesión real): no se prueba en vivo, de acuerdo con el usuario. Lo cubren `TestAgentAccountNewWaitLogin` (comandos, espera sin terminal), `TestFichaAccountsAdd` (TUI) y la espera remota que ya corrió en el paso 3; el sondeo no usa la terminal.
- 6.3, paso 5, confirmado por el usuario: limpiar el inbox de un workspace remoto (lista, elegir «todos», confirmación con la lista, `esc` no borra, confirmar borra y la lista queda vacía).
- 6.3, paso 6, confirmado por el usuario: cambiar «abrir rutas en» y la carpeta de descargas, y volver a heredarlos.
- 2026-12-23, pedido del usuario en la validación: un **selector de carpetas propio del manager**, al estilo de yazi (navegar, elegir, crear una carpeta; escribir la ruta sigue), **reutilizable**, y **en este cambio**. Sumado a la propuesta, al design (decisión 13), a la spec (requirements «Selector de carpetas» y «Crear una carpeta en el selector») y a las tareas 4.3 y 4.4; implementado. Verificado el 2026-12-23: build, vet y gofmt limpios; `go test ./...` en verde fuera del sandbox; `-race` en la TUI en verde; `openspec validate --strict` válido.
- 6.3, paso 7, confirmado por el usuario: el selector de carpetas en vivo (navegar, ocultas, crear y elegir, `esc` sin cambios, heredar).
- Visto en la validación: con Bloq Mayús, ninguna letra responde (`Q` no sale). Se le ofreció tomar las letras como minúsculas con Bloq Mayús; no respondió: queda como idea, fuera del cambio.
- 6.3, paso 8, confirmado por el usuario con `mig-remoto` y 192.168.1.18 cortado desde la laptop (`ip route add unreachable`): sin «cuentas» en el menú ni `c`; `→` abre la ficha; cuentas e inbox con el error y el comando; `t terminal`; ajustes normal. Al volver la red, reaparecen `c` y el inbox.
- 6.3, paso 9 (la ficha con filtro): el usuario no tenía cómo hacerlo; lo corrió el implementador el 2026-12-23 con el modelo real y `DefaultCommands` sobre el catálogo del usuario (test temporal, ya borrado; filtro en memoria, sin tocar el recordado). Par real: `yoby` (label `personal`) y `mig` (`yoniko`) comparten cuentas (`shared_with: ["mig"]`). Sin filtro, el alcance de `+` dice «aquí y en mig»; con `personal`, «aquí y en workspaces fuera del filtro», sin nombrar a `mig`; al cambiar a `yoniko`, la ficha se cerró y la lista quedó en `mig` sin nombrar a `yoby`. No se vio la línea «↳ cambia también en …» con filtro porque cada agente tiene una sola cuenta: la cubre `TestFichaFilter`.
- 6.3, guardar una sesión (`s`): no se probó en vivo (ningún workspace tiene una sesión sin guardar); lo cubren `TestFichaAccountsSave` y `TestAgentAccountSaveOnlyUnsaved`.
- **Agente y fecha:** Claude Code/Opus 5.5:implementador, 2026-12-23
- Se trabaja en `main`, sin commits del agente (AGENTS.md §3.6).

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** Claude Code/Opus 5.5 (asignado por el usuario al pedir `/openspec-apply-change`, 2026-12-23)
- **Revisor del código:** Antigravity CLI / Gemini (Medium) en la 1.ª ronda (2026-12-23); OpenCode / GPT-6.3 Astra en la 2.ª (2026-12-24)

## Próximo paso
Nada: archivado el 2026-12-24 con autorización del usuario, specs sincronizadas (manager y agentes) y fila del roadmap en ✅. Lo siguiente es otro cambio: crear y borrar workspaces con el formulario de proyecto, que reutiliza el selector de carpetas. Guardar una sesión (`s`) solo si tiene una sin guardar. Luego, la revisión independiente (revisor pendiente de asignar). Guardar una sesión (`s`) solo si tiene una sin guardar. Después, según `tasks.md` 6.3; anotar aquí solo lo confirmado. Luego, la revisión independiente (revisor pendiente de asignar).

## Hallazgos
- En el sandbox, `go test ./...` falla en los paquetes que crean sockets Unix (`sys/local`, `sys/sshagent`, `commands`, `cli`, `identity`): no es del cambio; la suite completa se corre fuera del sandbox. Con la suite de fondo corriendo, la caché de Go queda de solo lectura: usar `GOCACHE` en el scratchpad → no se promueve: es del entorno del agente, no del repo.
- El avance de `use --new` (`alsoAffectedText`) y los `Text()` de los resultados nombran workspaces sin conocer el filtro del manager: por eso el manager arma sus textos con los campos (design.md, decisión 7) → test `internal/tui/ficha_cuentas_test.go` (`TestFichaAccountsPrivate`).
- Las imágenes de Bubble Tea quedan encima del texto: una ventana del manager no puede taparlas, así que el manager apaga o recorta las que tapa (`m.cover`) → tests `internal/tui/icon_test.go` (`TestIconsNotUnderWindows`, `TestIconsCutByWindow`, `TestIconsInFicha`).
- El selector lee el home de verdad: un test de la TUI puede leer el del usuario → el harness cambia `HOME` por una carpeta temporal (`newHarness` en `internal/tui/harness_test.go`).

## Decisiones menores
- Al quitarse la sesión (`SignedOut`), cuentas se vuelve a consultar: muestra el agente sin sesión mientras espera.
- `+` y `s` usan una fila elegible por agente (la del nombre del agente) además de las de sus cuentas; `⏎` sobre la fila del agente no hace nada.
- El menú de `espacio` suma «cuentas de <ws>» (con `c`, misma regla), «inbox de <ws>» y «ajustes de <ws>»; elegir `/` desde la ficha la cierra, porque la búsqueda es de la lista.
- La ayuda depende de dónde se abre: desde la lista, las teclas del día a día (con `→` y `c`); desde la ficha, las de la ficha. Las dos juntas no entran a 80×24.
- Después de una acción, la pestaña se muestra desde arriba, con su aviso; ↑↓ vuelve a seguir la fila.
- Sobre una cuenta que se puede usar, la línea «↳ cambia también en …» va debajo de la fila, para que se lea junto a ella a 80×24.
- `SignedOut` se llama solo cuando el comando va a esperar (con `WaitLogin` o terminal); sin espera, el resultado ya lo dice todo.
- Con `Files`, el motivo por defecto «ya no es el mismo archivo» se pone solo en ese camino: el JSON del CLI no cambia.
- Es la primera parte de la segunda entrega del manager; crear y borrar, con el formulario de proyecto, van en el cambio siguiente — acordado con el usuario el 2026-12-23.
- La ficha del proyecto queda para la entrega de administrar — el día a día no tiene dónde mostrarla.
- `c` abre la ficha en `cuentas`, no una ventana flotante como en el prototipo — un solo lugar para las cuentas.
- Sin pestaña `repos` hasta que exista la consulta de Git — solo repetía la vista previa (duda a, de acuerdo el revisor).
- Lugares de `view` en español con el valor del CLI entre paréntesis al elegir (duda b, propuesta del revisor).
- Consulta en cada visita, sin caché (duda c, de acuerdo el revisor).
- Los datos del workspace a la vista (cuentas, archivos, carpetas) se muestran tal cual aunque coincidan con un nombre oculto — son del workspace que se eligió ver (design.md, decisión 7). A confirmar con el usuario.
- Con filtro, los workspaces ocultos que comparten las cuentas se resumen como «y otros fuera del filtro», sin cuántos — avisa del alcance sin nombrar a otro cliente. A confirmar con el usuario en la validación en vivo.
- Sin ADR nuevo: lo durable ya está en el ADR-0038.
- El harness de la TUI cambia `HOME` por una carpeta temporal si sigue siendo el real: el selector lee el home de verdad, y un test viejo de ajustes llegó a leer `~/Downloads` del usuario (solo lectura) antes de esto.
- En la barra del selector, `esc cancelar` va antes que `a`, `e`, `.` y `~`: a 80 columnas se cortaba.
- Las imágenes se apagan solo donde las tapa la ventana del manager (`m.cover`, `visible`), no en todo modo distinto de la lista: la ficha sin diálogo no tiene ventana, y el menú deja los íconos chicos. Si la ventana tapa una franja entera del ícono grande, se dibuja el resto recortado (`SubImage` con otra `Key`); una esquina, el bloque. Tests: `TestIconsNotUnderWindows`, `TestIconsCutByWindow`, `TestIconsInFicha` en `internal/tui/icon_test.go`.

## Descartado
- `use --new` con `JSON: true` y `s` después — deja al agente sin sesión hasta volver al manager (design.md, decisión 5).
- La ficha como `tea.Model` aparte — duplicaba mensajes, filtro y selección (design.md, decisión 1).

## Preguntas para el usuario
- Quién implementa y quién revisa el código.
- ¿Está bien mostrar tal cual una cuenta o un archivo del workspace a la vista aunque su nombre coincida con el de otro cliente? (Codex y Agy coinciden en que sí.)

## Revisión de la propuesta
**OpenCode / GPT-6.3 Astra · revisor · 2026-12-23**

| Nº | Severidad | Archivo y sección | Hallazgo | Qué cambiaría |
|---:|---|---|---|---|
| 1 | alta | `design.md` §5 y riesgos; `tasks.md` 1.2 | `yoby 2>log` puede abrir el manager y dejar al agente sin sesión **sin esperar**. El manager comprueba stdin/stdout (`internal/commands/prompts.go:25`, `internal/sys/local/executor.go:66`); cuentas, stdin/stderr (`internal/sys/clipboard/clipboard.go:280`, `internal/commands/agent_account.go:172-176,448-450`). `JSON: false` no basta. | Permitir que el manager pida explícitamente la espera en `commands`, conservando la detección del CLI. Probar con `interactive=false`, `Progress=nil` y espera solicitada; la ruta interactiva normal ya se prueba en `TestAgentAccountNew`. |
| 2 | alta | `design.md` §5; delta manager «Guardar y agregar» | La lista anterior no confirma que se haya cerrado la sesión. Con `Progress:nil` no hay señal para distinguir «preparando» de «inicia sesión»: el usuario podría iniciar sesión antes de que termine `DecideSignOut` o ante un nombre rechazado. El comando conoce `Previous` y `AlsoAffected` reales justo antes de esperar (`internal/commands/agent_account.go:438-464`); puede no haber anterior (`internal/agent/account.go:270-273`). | Mostrar el alcance previsto antes de aceptar `+`; emitir desde `commands` un evento estructurado tras cerrar sesión. Solo entonces mostrar el login y la vuelta si había anterior. Probar preparación lenta, rechazo y cancelación sin anterior; si quedó una sesión sin guardar, indicar `s` antes de volver (`DecideUse:235-239`). |
| 3 | alta | `design.md` §7; `tasks.md` 3.3 y 4 | Filtrar las dos listas no cubre campos libres: una cuenta `globex`, `infra.png` o `/datos/infra` pueden revelar una label o workspace ocultos en filas, confirmaciones o resultados. `m.private` solo reconoce nombres conocidos y devuelve el `cli` que recibe sin filtrar (`internal/tui/view.go:800-853`). Un `config.local_invalid` puede nombrar un workspace nuevo (`internal/config/interaction.go:226-240`). Rige «El filtro no nombra lo demás». | Aplicar la privacidad al dibujar todas las vistas, incluidos avisos y errores tardíos. Usar la clasificación de `newFailure` (`model.go:652-663`) y ayuda CLI segura. Sustituir valores sensibles por referencias distinguibles sin cambiar los identificadores de las acciones. Probar estos ejemplos, un ID desconocido en `shared_with` y cambio de filtro antes de responder. |
| 4 | alta | `design.md` §8; delta manager «Inbox»; `tasks.md` 4.1 | Se confirma una lista y se borra otra. Basta dejar abierto el diálogo hasta que otro archivo supere los siete días. `InboxClean(Yes:true)` vuelve a listar y elegir; la comprobación de identidad protege solo esa segunda selección (`internal/commands/inbox.go:252-293`, ADR-0029 «Reparto entre host y target»). | Hacer que `commands` prepare la selección y reciba la confirmación de la TUI para esa misma selección, sin preguntar en terminal. Mantener el plazo y las identidades; probar que no se agrega un archivo al cruzar el umbral. Por defecto, los viejos y su lista, como en `revision-respuesta.md`, Codex 1. |
| 5 | media | `design.md` §5; `tasks.md` 3.2 y 5.3 | `inflight` espera **después** de salir; `q` decide por `busy()`, cuenta con `opening()` y cancela `e.action` (`internal/tui/run.go:68-77`, `model.go:288-315`, `keys.go:365-390`). Una espera solo en `m.ficha` puede perder su cancelación al cambiar de pestaña, cerrar la ficha o perder el workspace. | Registrar la espera en el modelo hasta su resultado, incluirla en pregunta, contador y cancelación; fijar dónde vuelve `esc` y cómo recuperar la espera. Probar esperar, cancelar y desistir de salir, también junto con una apertura. |
| 6 | media | `design.md` §8; `tasks.md` 4.1 | El delta pide **cuáles** se omitieron; la tarea solo cuenta. `inbox.clean_failed` devuelve resultado **y** error (`internal/commands/inbox.go:297-304`). Además, `Name` es crudo: sin el escape que hace `Text()` un salto o ESC altera la lista que se confirma (spec `interaccion`, «Listar inbox»). | Exponer el escape de `DisplayPath` vía `commands`; aplicarlo a lista, diálogo y balance. Probar controles, omitidos por nombre y fallo parcial con motivo, conservando el balance al refrescar. Añadir `Tests: internal/commands/inbox_test.go` al grupo 4 para la confirmación. |
| 7 | media | Delta manager «Cuentas»; `tasks.md` 3.1–3.2 | «Por agente con cuentas» deja sin fila la primera sesión que se quiere guardar. `list` incluye agentes sin cuentas (`internal/commands/agent_account.go:515-534`); `s` sobre una sesión guardada puede **renombrar** la cuenta activa, aunque esté elegida otra (spec `agentes`, «Guardar la cuenta de un agente»). | Dar una fila seleccionable a cada agente aun vacío. Indicar qué sesión guarda `s` y cuándo renombra; probar dos agentes, primera cuenta, renombre y rechazo de `use`/`+` con sesión sin guardar. |
| 8 | media | `design.md` §§1, 3, 11; `tasks.md` 2 y 5 | Sin `m.chosen`, la primera ronda puede mover la selección; un clic izquierdo en la lista también cambia `m.selected` (`internal/tui/data.go:222-256`, `mouse.go:95-116`). El delta no resuelve ese clic con una ficha abierta ni cómo recorrer filas y avisos largos, incluido `codex resume` (`internal/commands/agent_account.go:425`). | Fijar `chosen` al entrar, cerrar la ficha al elegir otro workspace y descartar respuestas por visita, incluso al reabrir el mismo. Especificar ↑↓, desplazamiento y retorno de ayuda; probar a 80×24 que se alcanza la última fila y se lee el alcance antes de actuar. |
| 9 | media | Delta manager «Pestañas»; `tasks.md` 2.2 y 5.2 | El prototipo aprobado excluye `c` si ya se sabe que el servidor cayó (`revision-respuesta.md`, Agy 8); el delta lo abre siempre. Además, `t` no ve un `target.ssh_failed` exclusivo de la ficha (`internal/tui/model.go:666-676`; spec manager «Preguntas en la terminal»). | Distinguir caída conocida de fallo descubierto al consultar. Alinear `c`, menú y barra; mantener ajustes disponible. Ofrecer `t` para conectar y repetir la lectura, sin repetir una mutación. Probar ambas rutas. |
| 10 | baja | `design.md` §9; `tasks.md` 4.2 y 6.2 | `WorkspaceSettings` también valida el catálogo; `Downloads:""` no cambia nada y `inherit` elimina el ajuste (`internal/commands/workspace_settings.go:69-104`). El harness tiene `screen()`, no `dump`; `keyMsg` no traduce `left/right` (`internal/tui/harness_test.go:431-468`). | Definir cómo elegir heredar y tratar el campo vacío. Usar valores de `commands` sin importar `config`. Separar `Tests: internal/tui/ficha_ajustes_test.go` en 4.2; registrar `Tests: internal/tui/harness_test.go` en 2.2 y probar las flechas reales. |

**Contraste:** la validación estricta de OpenSpec pasa. `m.entries` sí incluye los ocultos desde la carga inicial (`model.go:218-226,327-353`); usar `inFilter`, no la búsqueda. `workspacesSharing` ordena y devuelve `nil` sin pares: convertirlo en `[]` para `shared_with`. `Text()` de `use` y `Progress` pueden nombrar afectados; el de `list` hoy nombra el workspace en la sugerencia de `save`. `clean` pregunta solo sin `Yes`, sin JSON y con terminal (`inbox.go:275-286`).

**Dudas del planificador**

a) Quitaría `repos` hasta tener datos de Git: `→` abriría `cuentas`, como `c`, y los repos seguirían en la vista previa.  
b) Mostraría «panel flotante», «a la derecha», «debajo» y «pestaña», con el valor CLI entre paréntesis al elegir.  
c) Consultaría en cada visita, sin caché; descartaría las respuestas anteriores y dejaría `r` para actualizar sin salir.

**Veredicto: corregir antes.**

### Respuesta del planificador (2026-12-23)

| Nº | Respuesta |
|---:|---|
| 1 | Aceptado. `AgentAccountOptions.WaitLogin`: el manager pide la espera; el CLI conserva su detección (design.md, decisión 5; tarea 1.2). |
| 2 | Aceptado. `SignedOut func(AgentAccountResult)`, llamada tras `DecideSignOut` y antes de esperar, con `Previous` y `AlsoAffected` reales; antes de aceptar `+` se muestra el alcance previsto; sin anterior no se ofrece volver; con sesión sin guardar, `s`. Delta «Agregar una cuenta», escenario «Nombre en uso». |
| 3 | Aceptado en parte. Errores y mensajes por `m.private` con un `cli` que solo nombra el workspace a la vista, y los de catálogo y `local.toml` con `catalog = true`. Los **datos del workspace a la vista** (cuentas, archivos, carpetas) se muestran tal cual: ocultarlos deja la pestaña inservible. Nueva requirement «Lo que muestra la ficha»; se pregunta al usuario. |
| 4 | Aceptado. `InboxOptions.Files`: `clean` borra solo la selección confirmada, con la misma comprobación de identidad. Primera opción, los viejos. Escenario «Llegó otro archivo»; tarea 1.3. |
| 5 | Aceptado. La espera vive en `m.waits`, cuenta en `busy()` y en `q`, «cancelar» la corta, salir de la ficha no; `esc` en `cuentas` la cancela. Escenarios «Salir de la ficha mientras espera» y «Desistir de salir». |
| 6 | Aceptado. `commands.InboxDisplayName`; el balance nombra omitidos y fallidos con motivo, también con `inbox.clean_failed`. `Tests: internal/commands/inbox_test.go` en el grupo 1. |
| 7 | Aceptado. Cada agente con cuentas tiene fila aunque no tenga ninguna guardada; `s` solo con sesión sin guardar (renombrar queda en el CLI); sin `⏎` ni `+` con sesión sin guardar. Requirement aparte «Guardar una sesión». |
| 8 | Aceptado. `m.chosen = true` al entrar; un clic en otra fila de la lista cierra la ficha y la elige; respuestas por visita; `↑↓`, `avpág`/`repág`; `?` vuelve a la ficha. Escenarios nuevos en «Ficha del workspace» y «Ayuda». |
| 9 | Aceptado. `c` no se ofrece con el target caído; `→` abre la ficha igual. `t` repite solo la lectura con la terminal cedida. Escenario «La conexión pregunta». |
| 10 | Aceptado. Vacía cancela, heredar es una opción aparte, `commands.OpenInChoices` (sin importar `config`), `screen()` en 6.2, `keyMsg` con `left`/`right`, `Tests: internal/tui/ficha_ajustes_test.go` y `harness_test.go`. |

Dudas: a, b y c, como propone el revisor.

## Revisión de la propuesta, 2.ª ronda (Codex)
**OpenCode / GPT-6.3 Astra · revisor · 2026-12-23**

| Nº | Estado | Contraste |
|---:|---|---|
| 1 | Resuelto | `WaitLogin` evita depender de stderr; 1.2 prueba la espera sin terminal ni `Progress` y conserva la detección del CLI. |
| 2 | Resuelto | `SignedOut` tras el éxito de `r.decide` y antes de `waitLogin` distingue preparación de espera y aporta el `Previous` real, incluso vacío (`agent_account.go:438-464`). |
| 3 | Resuelto | §7 y 3.4 filtran afectados al dibujar, tratan los desconocidos como ocultos con filtro y cubren catálogo y configuración como `newFailure` (`model.go:652-659`). Véase abajo. |
| 4 | Resuelto en parte | `Files` fija los candidatos y evita sumar archivos por plazo. Falta conservar la identidad de la primera lista (A). |
| 5 | Resuelto en parte | `busy`, `q` y la vuelta a la ficha cubren una espera. Falta proteger su registro frente a otro `+` (B). |
| 6 | Resuelto | §8 y 4.1 cubren escape, balance y resultado con error. Para `InboxSkipped` sin `Reason`, usar «ya no es el mismo archivo», como `inbox.go:103-104`. |
| 7 | Resuelto en parte | Hay fila aun sin cuentas y `Unsaved` gobierna las teclas. Falta garantizar al guardar que `s` no renombre (C). |
| 8 | Resuelto en parte | `chosen`, clic, visita, ayuda y desplazamiento están cubiertos. Falta cerrar sin filas, incluso al volver de ayuda o de `q` (D). |
| 9 | Resuelto | §2–3 distinguen caída conocida y fallo de la lectura. `t` reutiliza la cesión, no `retryInTerminal`, que podría abrir (`model.go:677-687`). |
| 10 | Resuelto | §9, 2.2, 4.2 y 6.2 distinguen vacío de heredar, exportan las opciones y corrigen las pruebas y el harness. |

**Filtro.** El argumento se sostiene: «El filtro no nombra lo demás» (`openspec/specs/manager/spec.md:93-102`) protege referencias a entidades del catálogo. Mostrar una cuenta homónima no afirma que exista otra label ni identifica un workspace oculto. Es coherente con `m.private`, que ya distingue los nombres también visibles (`view.go:813-834`). La distinción depende de la procedencia del campo, no de que el usuario pueda renombrarlo; no se extiende a texto libre de diagnósticos.

| Severidad | Archivo y sección | Hallazgo nuevo | Qué cambiaría |
|---|---|---|---|
| Alta (A) | `design.md` §8; `tasks.md` 1.3 | Tamaño y fecha no son la identidad actual. `inboxFileOf` descarta `Dev/Ino` (`internal/commands/inbox.go:211-213`); si se reemplaza el archivo conservando tamaño y fecha, volver a listar entrega a `RemoveInbox` la identidad del sustituto y permite borrarlo (`target_local.go:109-128`; `openspec/specs/interaccion/spec.md:238-240`, «Archivo reemplazado»). | Conservar `dev:ino` de la lista en campos privados de `InboxFile`, además de tamaño y fecha. Probar reemplazo con igual nombre, tamaño y fecha y otro inodo: se omite. Distinguir selección vacía de `Files == nil` (CLI); sin viejos, no enviar una limpieza por plazo. |
| Media (B) | `design.md` §5; `tasks.md` 3.3 y 5.3 | `m.waits[workspace]` solo admite una espera. Al volver a `cuentas`, otro `+` incluso para otro agente podría sobrescribir su cancelación. La espera no retiene el candado (`internal/commands/agent_account.go:434-439,480-499`); `q` dejaría de contar ambas como exige el delta «Salir». | No admitir otro `+` en ese workspace desde la aceptación hasta el resultado. Probar salir, volver, intentar `+` en otro agente y cancelar la espera original. |
| Media (C) | `proposal.md` «Non-goals»; `tasks.md` 3.2 | Mientras se escribe el nombre, el usuario puede guardar la sesión desde el CLI. El `AccountSave` previsto vuelve a observar y renombra la cuenta ya guardada (`internal/commands/agent_account.go:394-402`; `internal/agent/account.go:204-216`), operación excluida de la ficha. | Pedir desde la TUI guardar solo si sigue sin guardar; comprobarlo en la decisión bajo el candado existente. Probar que, si ya está guardada, conserva el nombre y se refresca la pestaña. |
| Media (D) | `design.md` §1; `tasks.md` 2.1 | Al desaparecer la única fila visible, `fixSelection` retorna sin cambiar `m.selected` (`internal/tui/data.go:222-243`). El criterio previsto no cierra la ficha, en contra de «El workspace deja de verse». | Invalidar la visita si `selectedEntry()` es `nil` o no coincide con la ficha. Si hay ayuda o pregunta de salida, cambiar también el destino de retorno a la lista. Probar con la última fila del filtro. |
| Baja (E) | Delta `manager`, «Ficha del workspace» y «Agregar una cuenta» | El primer `SHALL` manda salir con `esc` incluso cuando el segundo manda cancelar la espera y §5 dice quedarse. | Explicitar la excepción en la regla general y en la barra: durante la espera en `cuentas`, `esc` cancela y `←` vuelve a la lista. |

**Veredicto: corregir antes.**

## Revisión de la propuesta (Agy)

- **Herramienta y modelo:** Antigravity CLI / Gemini (Medium)
- **Fecha:** 2026-12-23

| # | Severidad | Archivo y sección | Hallazgo | Qué cambiarías |
|---:|---|---|---|---|
| 1 | Media | `design.md` decisión 9; `tasks.md` 4.2; `specs/manager/spec.md` «Ajustes en la ficha» | Queda abierta la interacción para «volver a heredar» la carpeta de `descargas`: `design.md` dice que la carpeta se escribe en una línea propia (vacía cancela) y que «Heredar» es una opción aparte, pero no define qué tecla o paso la dispara (no puede ser `h` porque cambia de pestaña, ni una letra dentro de la entrada de texto), ni si se ofrece cuando ya hereda. | Fijar el recorrido en `design.md` decisión 9 y `tasks.md` 4.2: p. ej., que `⏎` sobre `descargas` abra un selector breve («cambiar carpeta» / «heredar») cuando el origen es `workspace` y vaya directo a escribir cuando ya hereda (o siempre ofrezca las dos opciones). Así funciona igual con teclado y doble clic sin inventar una tecla aparte. |
| 2 | Media | `design.md` decisión 1; `tasks.md` 2.1; `specs/manager/spec.md` «Ficha del workspace» | El escenario «El workspace deja de verse» exige que la ficha se cierre si «el filtro cambia y lo deja fuera», y el prototipo (`elegido-ficha.png`) muestra `f labels` y `espacio más` en la barra de `FICHA`. Sin embargo, `design.md` decisión 1 solo hace volver al modo anterior a `?` y `q` (`modeQuit`), y en el código `keyFilter` (`keys.go:326,344`) y `keyMenu` (`keys.go:292,302`) vuelven siempre a `modeList`. Si `f` no está habilitada en `modeFicha`, esa mitad del escenario es inalcanzable desde la UI. | Definir explícitamente en `design.md` decisión 1 y `tasks.md` 2.1 si `f` (y `espacio`) se habilitan en `modeFicha`. Si sí, hacer que `modeFilter` (y `modeMenu`, si aplica) use el mismo retorno al modo anterior (cerrando la ficha sin nombrar el workspace cuando el filtro lo oculta); si no, ajustar el escenario del spec. |
| 3 | Media | `design.md` decisión 5; `tasks.md` 3.3 | La espera de `+` se guarda en `m.waits[workspace]` (una por workspace, no por agente), pero no se define qué pasa si el usuario pulsa `+`, `⏎` o `s` en `cuentas` mientras ya hay una espera activa en ese workspace (p. ej., en el otro agente). Permitir un segundo `+` pisaría `m.waits[ws]` y perdería el `cancel` del primero, rompiendo `esc` y `q` → cancelar. | Aclarar en `design.md` decisión 5 y `tasks.md` 3.3 que mientras `m.waits[ws]` está activo no se ofrecen `+`, `⏎` ni `s` en `cuentas` de ese workspace (o indexar por `(workspace, agent)` si se quiere permitir el otro agente; bloquear la pestaña durante la espera es más simple y coherente con que `esc` cancela la espera de la pestaña). |
| 4 | Media | `design.md` decisión 8; `tasks.md` 1.3 y 4.1 | Tres detalles contra el código real de `inbox`: (a) `inboxCleanAt` (`internal/commands/inbox.go:263`) elige por plazo cuando no hay selección; si se comprueba `len(opts.Files) > 0`, pasar un slice vacío (`[]InboxFile{}`) caería por error en `DefaultInboxAge`, y en la TUI «más de 7 días (0)» cuando solo hay archivos recientes no debe poder confirmar un borrado; (b) `RemoveInbox` (`internal/commands/target_local.go:126`) devuelve `removeSkipped` con `Reason: ""` (el texto «ya no es el mismo archivo» hoy vive en `inbox.go:104,390`), y `inbox.go:297-300` asume índice 1:1 entre `outcomes` y `res.Files`, que deja de cumplirse si algunos `opts.Files` se omiten antes de `RemoveInbox`; (c) a 80×24, listar muchos archivos en el recuadro de confirmación puede desbordar las 24 filas. | En `design.md` decisión 8 y `tasks.md` 1.3 / 4.1: (a) distinguir `opts.Files != nil` en `inboxCleanAt` y en la TUI no confirmar una opción con 0 archivos (elegir «todos» por defecto o deshabilitar `⏎` en 0); (b) cruzar `outcomes` solo contra los archivos enviados a `RemoveInbox` y poner motivo por defecto («ya no es el mismo archivo») cuando `Reason == ""`; (c) acotar o desplazar la lista de archivos en la confirmación a 80×24. |
| 5 | Media | `design.md` decisión 11; `tasks.md` 5.1 | En `internal/tui/mouse.go:117-134`, `pressOf` solo traduce `enter`, `esc`, `espacio`/`space`, `↑` y `↓`; una runa como `←` o `→` se envía como texto literal, no como `tea.KeyLeft`/`tea.KeyRight`, y `view.go:463-469` solo divide el área de clic de `↑↓`. Por el requisito vigente «Mouse» (`openspec/specs/manager/spec.md:156`), hacer clic en `→ ficha`, `← lista` o `←→ pestañas` en la barra inferior no funcionaría. | Agregar en `design.md` decisión 11 y `tasks.md` 5.1 que `pressOf` traduzca `←`/`→` y `footer` divida `←→` como `↑↓`, cubierto en `internal/tui/mouse_test.go`. |
| 6 | Baja | `design.md` decisión 2; `tasks.md` 2.1; `specs/manager/spec.md` «Cuentas en la ficha» | El escenario «Servidor que no responde» exige que «ni la barra ni el menú ofrecen `c` para `api`». A 80×24 la barra de `modeList` (`view.go:416-455`) ya llega al tope y descarta `r actualizar`; ni `design.md` ni `tasks.md` fijan la prioridad de `→` y `c` en esa barra, así que podrían caerse siempre a 80 columnas. | Especificar en `tasks.md` 2.1 el lugar y prioridad de `→` y `c` en la barra de `modeList` (ocultando `c` cuando el target falló) para que se cumpla el escenario también a 80×24. |
| 7 | Baja | `tasks.md` 3.1 y 3.3 | `tasks.md` 3.1 dice que `⏎` no se ofrece con sesión sin guardar, pero omite que `+` tampoco se ofrece (escenario «Sesión sin guardar» del spec). Tampoco explicita que un agente sin cuentas guardadas (o con sesión sin guardar) debe tener una fila seleccionable para poder pulsar `s` o `+` (escenario «Guardar la primera»). | Completar `tasks.md` 3.1/3.3 con la fila seleccionable para agentes sin cuentas y la restricción de `+` con sesión sin guardar. |
| 8 | Baja | `design.md` decisión 7; `proposal.md` §Impact | `AgentAccountUse`/`Save` pueden devolver `res.Warnings` con texto de error (`internal/commands/agent_account.go:373-374`); si la ficha los muestra, deben pasar por `m.private` igual que los errores. Además, `proposal.md` §Impact atribuye el texto de `agent account list` a `internal/cli`, cuando `Text()` vive en `internal/commands/agent_account.go:130` (`internal/cli` solo lleva el test `.txtar`). | Incluir `res.Warnings` en el paso por `m.private` en `design.md` decisión 7 y ajustar la referencia en `proposal.md` si se edita. |

**Opinión sobre privacidad (`design.md` decisión 7 / «Lo que muestra la ficha») y `esc` en `cuentas`:**
- **Mostrar tal cual los datos propios del workspace a la vista** (cuentas, archivos del inbox, carpeta de descargas, con caracteres de control escapados) es la decisión correcta: son atributos del workspace que el usuario eligió abrir dentro del filtro (igual que su identidad y repos en la vista previa). Censurarlos si coinciden con un nombre oculto inutilizaría la pestaña y delataría la existencia de la label/proyecto oculto. Mantener el filtrado en `shared_with`, `also_affected` y errores (`m.private` + `catalog = true`) protege lo que importa.
- **`esc` en `cuentas` cancelando la espera** en vez de salir de la ficha tiene sentido siempre que la barra cambie de forma explícita a `esc dejar de esperar` y `← lista` (y conviene dejar esa excepción explícita también en el requisito «Ficha del workspace», donde hoy dice sin salvedad que `esc` vuelve a la lista).

**Veredicto: corregir antes.**

### Respuesta del planificador a Codex (2.ª ronda) y a Agy (2026-12-23)

| Hallazgo | Respuesta |
|---|---|
| Codex A | Aceptado. `InboxFile` guarda `dev`/`ino` sin exportar (fuera de `--json`); `clean` con `Files` pasa a `RemoveInbox` la identidad de la lista que se vio; `Files` vacío no borra nada. Escenario «Reemplazado con el mismo nombre»; tarea 1.4. |
| Codex B, Agy 3 | Aceptado. Una espera por workspace: mientras dura, `cuentas` no ofrece `⏎`, `+` ni `s` en ningún agente. Requirement «Una espera por workspace». |
| Codex C | Aceptado. `AgentAccountOptions.OnlyUnsaved`: `save` no renombra una cuenta ya guardada. Escenario «Ya se guardó desde otro lado»; tarea 1.3. |
| Codex D | Aceptado. La ficha se cierra si lo elegido es `nil` o es otro; `?`, `q`, `f` y `espacio` vuelven a la lista si se cerró. Escenario «El último del filtro». |
| Codex E | Aceptado. Requirement «Teclas dentro de la ficha»: durante la espera, `esc` corta y `←` vuelve; la barra lo dice. |
| Codex 6 (nota) | Aceptado: motivo por defecto «ya no es el mismo archivo». |
| Agy 1 | Aceptado. `⏎` sobre la carpeta del workspace ofrece «escribir otra» o «heredar»; heredar solo si el valor es del workspace. |
| Agy 2 | Aceptado. `f` y `espacio` funcionan en la ficha y vuelven a ella; el retorno al modo anterior vale para `?`, `q`, `f` y `espacio`. |
| Agy 4 | Aceptado: `nil` frente a vacío, opción vacía oculta, resultados cruzados por nombre, motivo por defecto y lista acotada a 80×24. |
| Agy 5 | Aceptado: `pressOf` traduce `←`/`→` y la barra los parte en dos zonas. |
| Agy 6 | Aceptado: `→ ficha` después de `⏎` y `espacio`, antes que `r`; `c` solo si cabe, siempre en menú y ayuda. |
| Agy 7 | Aceptado: tarea 3.1 con la fila de cada agente y sin `+` con sesión sin guardar. |
| Agy 8 | Aceptado: `Warnings` por `m.private`; `proposal.md` corregido (el texto vive en `internal/commands`). |

Los requisitos largos se partieron para `validate --strict` (sin cambiar lo que piden): «Teclas dentro de la ficha», «Ir a las cuentas», «Una espera por workspace», «Borrar lo confirmado del inbox», «Heredar y valores no válidos».

## Verificación final
Pendiente (opcional).

## Revisión del código
**Antigravity CLI / Gemini (Medium) · revisor · 2026-12-23**

| Nº | Severidad | Archivo y línea | Hallazgo | Qué cambiaría |
|---:|---|---|---|---|
| 1 | media | `internal/tui/picker.go:176-187,196-200` | Si la primera lectura del selector falla (p. ej. la carpeta de descargas configurada no tiene permiso de lectura) o aún no llega (`len(p.rows) == 0`), pulsar `↓`/`j`/`ctrl+n`/`pgdown`/`end`/`G` deja `p.at = -1` (a diferencia de `mouse.go:48`, que sí usa `max(0, ...)`). Si después se pulsa `.`, `if p.at < len(p.rows)` (`-1 < 0`) es verdadero y `p.rows[p.at]` provoca un **panic** (`index out of range [-1]`). | Acotar `p.at` con `max(0, ...)` en `down`/`pgdown`/`end` (o no mover cuando `len(p.rows) == 0`) y comprobar `p.at >= 0 && p.at < len(p.rows)` en `case "."`. Agregar un test en `internal/tui/picker_test.go` abriendo el selector sobre una carpeta sin permiso y pulsando `down` y `.`. |
| 2 | baja | `internal/tui/picker_view.go:18-19,65-70` | Cuando la primera lectura del selector falla (`!p.loaded && p.err != ""`), la ventana sigue mostrando `leyendo…` encima del error aunque la consulta ya terminó. | Mostrar `leyendo…` solo cuando `!p.loaded && p.err == ""`. |
| 3 | baja | `internal/tui/ficha.go:326-334`; `internal/tui/picker.go:23,95` | Código muerto menor: `failText` no se llama en ningún lugar, y `picker.top` solo se inicializa a `0` sin leerse (el desplazamiento del selector usa `scroll(len(p.rows), p.at, m.pickRoom())`). | Eliminar `failText` y `picker.top`. |
| 4 | baja | `internal/tui/picker_test.go:215-219` | En `TestPickerErrorAndLate`, la respuesta tardía sin error envía el mismo `h.m.picker.dir` que ya estaba cargado (`~/abierta`), así que esa línea pasaría aunque `pickRead` no descartara el resultado viejo (el caso de error en la línea siguiente sí falla si no se descarta). | Enviar en ese `pickReadMsg` una carpeta distinta (p. ej. `Short: "~/vieja"`) para verificar también el descarte de una lectura exitosa tardía. |

**Contraste:** comprobado el diff completo, los archivos nuevos, fronteras (`go list` de `internal/tui` solo importa `internal/commands`; `os/exec` solo en `internal/sys/*`), `go test -race ./internal/tui` y los nuevos tests de `internal/commands` (todo en verde). Están bien resueltos: la privacidad con filtro en todos los textos, errores, avisos (`Warnings`) y compartidos (incluidos workspaces desconocidos y cambios de filtro con la ficha o una espera abierta); el ciclo completo de `+` (`WaitLogin`, `SignedOut` tras quitar la sesión, una espera por workspace, `esc`/`←`/`q` y `OnlyUnsaved` en `s`); la limpieza del inbox por selección e identidad `dev`/`ino` sin alterar `--json`; el descarte de respuestas tardías por visita y `seq`; el recorte de imágenes con `m.cover`; el aislamiento de `HOME` en todos los tests; y la compatibilidad del CLI salvo `shared_with`.

**Veredicto: corregir antes.**

### Respuesta del implementador (2026-12-24)

| Nº | Respuesta |
|---:|---|
| 1 | Aceptado. `keyPicker` mueve la fila con `move`, acotada a `[0, len-1]` (0 sin filas), y `.` comprueba `p.at >= 0`. Test `TestPickerFirstReadFails`: la primera lectura falla, `↓ avpág G end ↑ . ⏎ →` no rompen nada ni cambian el ajuste, y `~` sigue en el home. |
| 2 | Aceptado. Sin carpeta y con error, la ventana muestra el error y «~ va al home; e escribe la ruta.», sin «leyendo…» (mismo test). |
| 3 | Aceptado. Quitados `failText` y `picker.top`. |
| 4 | Aceptado. La respuesta vieja sin error trae otra carpeta (`~/vieja`) en `TestPickerErrorAndLate`. |

Además, a pedido del usuario: la cabecera de la ficha muestra el último uso junto a la identidad, si entra («identidad trabajo · usado hace 1 h»; a 80 columnas no entra y se omite). Delta de manager («Ficha del workspace») y tarea 2.1 actualizados; probado en `TestFichaEnterAndBack`.

Verificado: build, vet y gofmt limpios; `go test ./...` en verde fuera del sandbox; `-race` en la TUI en verde; `openspec validate --strict` válido.

## Revisión del código, 2.ª ronda
**OpenCode / GPT-6.3 Astra · revisor · 2026-12-24**

| Nº | Estado o severidad | Archivo y línea | Comentario | Qué cambiaría |
|---:|---|---|---|---|
| 1 | Corregido en código; baja de cobertura | `internal/tui/picker.go:172-204`; `internal/tui/picker_test.go:250-253` | `move` deja el índice en 0 sin filas y `.` comprueba ambos límites. Al reintroducir el movimiento anterior y quitar la guarda inferior, `TestPickerFirstReadFails` **sigue pasando**: `↑` devuelve el índice a 0 antes de `.`. Con `↓` seguido de `.` reproduje el pánico en `-1`. | Probar `↓` y `.` consecutivos y comprobar el índice justo después de `↓`, antes de que `fill` lo recalcule. |
| 2 | Resuelto | `internal/tui/picker_view.go:18-24,69-74`; `internal/tui/picker_test.go:245-257` | Tras el fallo inicial se ven el error y las opciones `~` y `e`. Al restaurar «leyendo…» en lugar de la ayuda, el test falla. `~` recupera el selector. | Ningún cambio para el fallo inicial. Véase 6 para la cancelación de `e`. |
| 3 | Resuelto | `internal/tui/ficha.go`; `internal/tui/picker.go:16-32,94-95` | Ya no existen `failText` ni el campo `picker.top`. | Ninguno. |
| 4 | Resuelto | `internal/tui/picker_test.go:215-222`; `internal/tui/picker.go:85-96` | `TestPickerErrorAndLate` distingue `~/vieja` de `~/abierta`. Al aceptar solo los éxitos tardíos y seguir descartando los errores tardíos, falla en la línea 221. | Ninguno para lecturas de una misma apertura. |
| 5 | Media | `internal/tui/picker.go:69-78,85-101,176-177,245-249`; `tasks.md:36` | Cada apertura reinicia `seq`. Reproduje con el harness: dejar pendiente la entrada en `~/vieja`, cerrar con `esc`, reabrir, entrar en `~/nueva` y entregar la lectura anterior. Ambas llevan `seq=2`: la vieja sustituye la carpeta visible y `⏎` guarda `downloads=~/vieja`. Basta un usuario en el mismo manager. | Usar una secuencia del modelo que no se reinicie al reabrir, o identificar la apertura además de `seq`, tanto en lecturas como en creaciones. Probar la secuencia descrita y verificar el ajuste guardado. |
| 6 | Baja | `internal/tui/picker.go:155-157,209-210,236-239`; `internal/tui/picker_view.go:18-23` | Tras fallar la primera lectura, `e` borra `p.err` sin iniciar otra lectura. Al cancelar con `esc` o aceptar la ruta vacía queda «leyendo…» indefinidamente: `loaded` sigue en falso. | Conservar el fallo inicial al editar y cancelar, o distinguir una lectura pendiente de una fallida. Probar `e`, `esc` tras el fallo. |
| 7 | Baja | `specs/manager/spec.md:4` del cambio; `tasks.md:15`; `internal/tui/ficha_view.go:40-49,63` | `identityLine` mide las celdas disponibles y añade el uso o «nunca abierto» solo si cabe, como pide 2.1. El `SHALL` de «Ficha del workspace» exige el último uso sin esa salvedad. | Escribir «identidad y, si cabe, último uso» en el requisito. |
| 8 | Baja | `internal/tui/ficha_test.go:44-48` | A 120 columnas se comprueba la frase completa. A 80, forzar que siempre se añada el uso deja «identidad trabajo · us…» y `TestFichaEnterAndBack` sigue pasando porque solo busca la frase completa. | A 80 comprobar que la fila de identidad no contiene el separador ` · ` después de `trabajo`. |

**Contraste:** pasaron `go test ./...`, los tres tests solicitados sin caché y `mise exec -- openspec validate ficha-del-workspace --strict`. Las variantes de regresión y la reproducción del nº 5 se ejecutaron con `go test -overlay` en memoria.

**Veredicto: corregir antes.** Bloquea el nº 5.

### Respuesta del implementador a la 2.ª ronda (2026-12-24)

| Nº | Respuesta |
|---:|---|
| 1 | Aceptado. `TestPickerFirstReadFails` pulsa `↓`, comprueba que la fila quedó en 0 y después pulsa `.`. |
| 5 | Aceptado. Las lecturas y creaciones del selector toman su número de `m.pickSeq`, un contador del modelo que no vuelve a empezar al reabrir. `TestPickerReopenLate`: entrar en `~/vieja`, cerrar, reabrir, entrar en `~/nueva`, entregar la lectura y la creación viejas; se ve `~/nueva` y se guarda `downloads=~/nueva`. design.md, decisión 13, lo dice. |
| 6 | Aceptado. `picker.reading` distingue una lectura en curso de una fallida: «leyendo…» solo con una en curso. Si la primera falló, su error queda a la vista al escribir la ruta y al cancelar con `esc` o vacía (mismo test). |
| 7 | Aceptado. El requisito dice «identidad y, si cabe, último uso». |
| 8 | Aceptado. A 80 columnas, `TestFichaEnterAndBack` comprueba que después de «identidad trabajo» no hay `·`; a 120, que sigue « · usado hace 1 h». |

Mutaciones con `go test -overlay` (claves de `go list -f '{{.Dir}}'`): con la fila sin acotar y sin la guarda de `.`, con el contador por selector, con `esc` que borra el error y con el último uso siempre, falla el test correspondiente.

Verificado: build, vet y gofmt limpios; `go test ./...` en verde fuera del sandbox; `-race` en la TUI en verde; `openspec validate --strict` válido.

## Revisión del código, 3.ª ronda
**OpenCode / GPT-6.3 Astra · revisor · 2026-12-24**

| Nº | Estado | Comentario |
|---:|---|---|
| 1 | Resuelto | `TestPickerFirstReadFails` comprueba la fila entre `↓` y `.`. Al quitar la cota inferior, falla con `-1` antes de que `fill` recalcule la fila. |
| 2 | Resuelto | Tras el fallo inicial se ven el error y la ayuda. Forzar «leyendo…» sin carpeta hace fallar el test. |
| 3 | Resuelto | Sin cambios respecto de la 2.ª ronda. |
| 4 | Resuelto | Al aceptar lecturas antiguas falla `TestPickerErrorAndLate` y también `TestPickerReopenLate`. |
| 5 | Resuelto | `readPicker` y `pickSubmit` toman números de `m.pickSeq` entre aperturas. Se muestra y guarda `~/nueva`. Reiniciar el contador al abrir hace fallar `TestPickerReopenLate` por repetición del número 2. Véase 9. |
| 6 | Resuelto | El fallo inicial persiste al editar y cancelar. Borrar el error en `e`, `esc` o `enter` vacío, por separado, hace fallar `TestPickerFirstReadFails`. Véase 10. |
| 7 | Resuelto | «Identidad y, si cabe, último uso» coincide con la cabecera y la tarea 2.1. |
| 8 | Resuelto | `TestFichaEnterAndBack` falla a 80 columnas si se fuerza el uso (`· us…`) y a 120 si se omite. |
| 9 | Baja de cobertura | `picker_test.go:278-293` simula la creación con el número de una lectura. Si `pickMade` la acepta, relee la misma carpeta y las aserciones pasan. También pasan todos los tests `Picker` si solo `pickSubmit` usa `p.seq++`. Probar una creación pendiente real, reabrir y comprobar que su respuesta no lanza otra lectura ni cambia la selección. |
| 10 | Baja de cobertura | Todos los tests `Picker` pasan si `readPicker` deja `reading=false`: se mostraría la ayuda de fallo durante la primera lectura. Comprobar «leyendo…» antes de entregar el resultado y su desaparición tras el fallo. |

**Contraste:** pasaron `go test ./...`, los tres tests solicitados sin caché y `mise exec -- openspec validate ficha-del-workspace --strict`. Mutaciones con `go test -overlay` en memoria y rutas de `go list -f '{{.Dir}}' ./internal/tui`.

**Veredicto: aprobado con bajas.** El nº 5 deja de bloquear. Los nº 9 y 10 son de cobertura.

### Respuesta del implementador a la 3.ª ronda (2026-12-24)

| Nº | Respuesta |
|---:|---|
| 9 | Aceptado, sin otra ronda (baja). `TestPickerReopenLateCreate`: una creación real queda pendiente, se cierra y se reabre el selector, solo se mueve la fila, y su respuesta no relee ni cambia carpeta ni fila. Con `p.seq++` en `pickSubmit`, falla. |
| 10 | Aceptado, sin otra ronda (baja). `TestPickerReadingThenFails`: «leyendo…» antes de la respuesta, y el error y la ayuda después. Con `reading=false` en `readPicker`, falla. |

## Cierre
- **Arquitectura:** el cambio altera módulos (la ficha y el selector en `internal/tui`; las carpetas del host y las opciones nuevas en `internal/commands`). docs/ARCHITECTURE.md actualizado: estado, `internal/tui` e `internal/commands`.
- **Hallazgos:** promovidos o descartados arriba, cada uno con su destino.
- **Roadmap:** fila «Manager: la ficha del workspace» en ✅ Archivado, con su enlace, y notas de H8 actualizadas.
- **Revisión independiente:** tres rondas; veredicto final «aprobado con bajas», y las dos bajas corregidas.
