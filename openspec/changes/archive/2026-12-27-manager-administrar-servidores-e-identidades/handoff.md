# Handoff: manager-administrar-servidores-e-identidades

## Estado
- **Tarea:** implementación y validación en vivo (6.2) completas el 2026-12-27; falta la revisión independiente del código y los controles de cierre (arquitectura, hallazgos, roadmap) antes de archivar.
- **Agente y fecha:** Claude Code/Opus 5.5:implementador, 2026-12-26, en `main` (sin commits).

## Roles
- **Planificador:** Claude Code (Opus 5.5)
- **Implementador:** Claude Code (Opus 5.5), sesión nueva del 2026-12-26
- **Revisores de la propuesta:** Agy · gemini-4-neon (medium) y OpenCode · openai/gpt-6.3-astra (medium), asignados por el usuario el 2026-12-26
- **Revisor del código:** pendiente de asignar

## Próximo paso
Archivado el 2026-12-27 con las specs sincronizadas (catalogo, manager, targets) y el roadmap actualizado. Nada pendiente salvo que el usuario revise el diff y commitee (en la rama base el agente no commitea).

## Decisiones menores
- TUI de administrar en internal/tui/admin.go (estado, visibilidad, teclas), admin_view.go (tres columnas), admin_ops.go (prueba, borrado, ventana de resultado) y admin_form.go (formularios sobre el tipo `form` existente, con `edit`, `orig` y sugerencias en `formField`). Modos nuevos: `modeAdmin`, `modeAdminConfirm`, `modeInfo` (lo que deja guardar o borrar, hasta ⏎).
- Validación en vivo, paso 1 (2026-12-26): el usuario no encontraba administrar porque nada decía que `tab` lleva ahí. Se alineó con el prototipo: barra de arriba «día a día · administrar · tab» en los dos modos, panel sin título, filas de una línea con ícono y marca `▌` apagada sin foco, y la barra de abajo en el orden del prototipo. En servidores, «esta máquina» o el alias van en la fila solo si entran (la ficha los dice siempre).
- Al salir y cancelar se cortan las pruebas de conexión; un guardado o un borrado del catálogo no se corta: se espera.
- La ayuda del día a día creció una fila (`tab`) y a 120×36 ya no entra entera: TestHelpFits ahora la recorre.
- Lo recién guardado queda elegido al llegar la lectura siguiente (`adm.pick`), porque la lista sale de esa lectura.
- La cuarta entrega del manager se parte en tres cambios (decisión del usuario, 2026-12-26): este (servidores e identidades), proyectos (con `project edit` de repos e identidades y `project delete` antes) y agentes. Se trabaja en `main`.
- Decisiones del usuario: probar la conexión entra en este cambio (`yoby target check`); crear con `n` también; el alias SSH se escribe con sugerencias de `~/.ssh/config`.
- El panel muestra solo las entidades que funcionan (workspaces, servidores, identidades), sin lugares vacíos para las que vienen.
- `git` es parte de la prueba porque la spec de targets lo exige como dependencia del target.
- Abrir la ficha de un servidor no conecta: la prueba corre solo con `r` o al crear un servidor con alias.
- Borrar solo se ofrece si nada usa al servidor o la identidad, contando lo oculto; la ficha dice quién lo usa.
- Queda fuera el origen de las referencias huérfanas en `catalog validate --json` (pendiente del roadmap), porque ninguna pantalla de este cambio lo muestra.
- `ValidateSSHAlias` ahora rechaza un alias que empieza con `-` (implementación, 2026-12-26): el escenario «Alias inválido» lo exige y hoy se aceptaba; vale también al cargar el catálogo.
- `TargetCheck` devuelve el resultado y, si algo falla, un error con el mismo `TargetCheckResult` en `details`; el código de una comprobación de git que falla es siempre `git.unavailable`. `SSHHosts()` devuelve `[]string` (vacío, nunca error).
- `openspec validate --strict` solo avisa por requisitos largos; la validación normal pasa.

## Hallazgos
- Validación en vivo (2026-12-27): ninguna entrada de texto del manager tenía cursor (solo escribir al final y ⌫), herencia de los formularios de crear y borrar que nadie especificó. El usuario lo considera el estándar mínimo: ahora toda entrada usa `editText`/`textSegs` de internal/tui/textedit.go. Una entrada nueva debe usarlos.
- `/tmp` es un tmpfs de 7,7 GB y casi lleno en este host: un GOCACHE en `$TMPDIR` (1,2 GB) hizo fallar `internal/cli` con «No space left on device». Usar un GOCACHE fuera de `/tmp` o borrarlo al terminar.
- En el sandbox, `go test ./...` falla por sockets Unix (sshagent, target_server) y por la caché de Go en solo lectura: usar `GOCACHE=$TMPDIR/gocache` y correr la suite completa fuera del sandbox.

## Descartado

## Revisión de la propuesta

### Ronda 1 (2026-12-26): cambios necesarios en las dos
OpenCode · openai/gpt-6.3-astra (sesión ses_d4a715cd0ffeeEg7AnLGucdOXq): 5 altos, 7 medios, 2 bajos. Agy · gemini-4-neon (sesión b6d1ff6a-8a90-4ac7-8a1c-3df16f6740c1): 2 altos, 4 medios, 3 bajos. Verificado contra el código y corregido:
- Probar al crear un servidor oculto por el filtro → solo si queda a la vista («Probar al crear un servidor»).
- Sugerencias de `~/.ssh/config` con filtro podían nombrar otro cliente → con filtro no se sugiere nada («Sugerencias del alias SSH»).
- Corte de SSH después de un fallo de Docker → `target.ssh_failed` prevalece y detiene lo que falta; `git.unavailable`; resumen de las cuatro en el mensaje legible; plazo de `workspace list` (targets: tres requisitos).
- `fieldOf` no distingue campos con `target.invalid`/`identity.invalid` → `details.field` en catálogo (requisito nuevo, tarea 1.2).
- `m.private` usa la visibilidad de formularios → visibilidad propia de administrar (design.md, decisión 8), con `Remains` y respuestas tardías.
- `m.rows()` arrastra la búsqueda del día a día y la selección → `m.shown()`, búsqueda y elegido por modo; `espacio` por entidad y sin las de a varios («Teclas de administrar», «Workspaces al administrar»).
- Estado tras una prueba parcial y prueba vieja tras editar → `listo`/`incompleto`/`no responde`, y editar olvida la prueba.
- Editar sin cambios (`cli.usage`), raíz vacía al editar y desmarcar máquina actual → definidos en los formularios y en la decisión 7.
- Aviso de reutilización sin targets → solo si hay carpetas; «Salir» suma pruebas y guardados; `tab` con el catálogo vacío; `/` busca por identificador.
- Descartado del propio delta: el escenario de borrar con filtro, imposible porque lo que nada usa nunca está a la vista con un filtro.

### Ronda 2 (2026-12-26): Agy aprobada; OpenCode, cambios necesarios
Agy (sesión f3e6c577-ecc3-429a-ad68-a7ca790e7a93): los 10 puntos resueltos; 1 bajo. OpenCode (sesión ses_d4a6a1d19ffeLwtqeT167fQQp3): 8 de 10 resueltos; 1 alto, 2 medios. Verificado en el código y corregido:
- Aviso «fuera del filtro» tras cambiar el filtro → nombra solo con el mismo filtro del guardado; escenario de edición tardía.
- `m.shown()` incluye creaciones sin registrar sobre un servidor vacío (`targetShown`) → workspaces de administrar sin filas sin registrar.
- `keyConfirm` apaga solo si `e.id == m.selected` → las confirmaciones comparan con lo elegido en el modo de origen; escenario extendido hasta el apagado.
- (bajo, Agy) `home()` vuelve al modo base (`modeAdmin` si se administraba).

## Revisión del código

### Ronda 1 — OpenCode (openai/gpt-6.3-astra, medium), 2026-12-27

**Veredicto**: cambios pedidos

Encontré **6 hallazgos altos, 4 medios y 2 bajos**. Reproduje los problemas de privacidad, selección de acciones y salida con pruebas temporales sobre el arnés de la TUI.

| Severidad | Archivo:línea | Escenario concreto que falla y evidencia | Propuesta breve |
|---|---|---|---|
| Alto | `internal/tui/admin_ops.go:243-250` | Borrar `vieja`, aplicar `acme` antes de recibir `catalog.uncommitted`. El error oculta el título, pero muestra `yoby identity delete vieja`. Reproducido. Incumple «Administrar con un filtro». | Cuando la entidad esté oculta, construir también la sugerencia del CLI sin su identificador. |
| Alto | `internal/tui/admin_ops.go:359-365`, `internal/tui/keys.go:475-476` | Borrar `vieja`, abrir `f`, marcar `acme`, recibir el resultado y después confirmar el filtro. La ventana pendiente conserva el nombre de `vieja`, las rutas y `vps`, aunque ya están ocultos. Reproducido con teclas reales del arnés. | Guardar el resultado estructurado y aplicar la visibilidad al mostrarlo, incluidas las ventanas pendientes. |
| Alto | `internal/tui/admin_ops.go:452-454`, `262` | Mientras `r` prueba `vps`, editar su alias. Se elimina la prueba del mapa sin cancelarla. Reproduje `busy=false` con la primera prueba bloqueada y dos llamadas a `target check vps` tras otra `r`. El borrado tiene el mismo problema. | Separar la invalidación del resultado del seguimiento de la operación. Cancelar la prueba anterior y conservarla como activa hasta recibir su finalización. |
| Alto | `internal/tui/form.go:539-549`, `internal/tui/admin_ops.go:480-482` | Durante un guardado, `q` se ignora. Además, al crear un servidor con alias y elegir `Ctrl+C`, `c` antes de terminar el guardado, se inicia una prueba nueva mientras se sale. Ambos comportamientos fueron reproducidos. | Admitir `q` durante el guardado y evitar iniciar pruebas automáticas al cancelar la salida o mientras se abandona el manager. |
| Alto | `internal/tui/admin.go:665-689`, `internal/tui/ficha.go:529-532` | Desde `laptop`, pestaña `workspaces`, abrir la ficha de `api` y pulsar espacio. El menú ofrece probar y editar `laptop`, en vez de las acciones de `api`. Reproducido. Incumple «Workspaces al administrar». | Resolver la entidad efectiva como workspace mientras exista `adm.jump`, también para construir y ejecutar el menú. |
| Alto | `internal/tui/admin_view.go:250-269`, `internal/tui/admin.go:561-566`, `internal/tui/admin_ops.go:367-395` | Una ficha con muchas llaves, proyectos o un diagnóstico largo muestra filas restantes, pero `j/k` solo recorren la pestaña de workspaces. Una ventana de borrado con suficientes servidores pierde las últimas carpetas y el aviso de reutilización: `over` descarta las líneas fuera de pantalla (`view.go:93-98`). No existe desplazamiento para recuperarlas. | Añadir desplazamiento a las fichas informativas y a `modeInfo`, garantizando acceso a todas las comprobaciones, rutas y avisos. |
| Medio | `internal/tui/admin.go:490-491`, `667-675`, `736-739` | En workspaces, `n` no abre el formulario, aunque la barra anuncia crear. Reproducido: `dayActions()` aporta `act:new`, pero la tecla solicita `adm:new` y `do()` lo rechaza. | Usar el mismo identificador de acción para la tecla y el menú. |
| Medio | `internal/tui/create.go:35-48`, `internal/tui/form.go:959-961` | Crear un workspace desde el menú de administrar borra la búsqueda del día a día y reemplaza su selección por la creación. Además, la fila pendiente no aparece en administrar, por lo que un fallo sin registro queda fuera de la pantalla actual. | Conservar la búsqueda y selección del modo anterior y hacer visible el resultado de la creación desde su modo de origen. |
| Medio | `internal/tui/admin.go:136-183`, `internal/tui/delete.go:217-226`, `internal/tui/create.go:145-168` | Crear o borrar un workspace desde administrar actualiza `m.entries`, pero no las relaciones de `m.ad.opts`. Tras borrar el último workspace de un servidor, su ficha sigue nombrándolo y no ofrece borrar el servidor hasta recargar. Con filtro, también puede seguir figurando un servidor que ya perdió su último uso visible. | Actualizar los datos administrativos tras cambios de proyectos y workspaces, o mantener una fuente común para sus relaciones. |
| Medio | `internal/tui/paste.go:20-25`, `27-63` | En el selector, pegar tras mover el cursor sigue concatenando al final (`in.text += text`). La búsqueda de administrar ignora por completo `tea.PasteMsg`. Son dos excepciones a la edición estándar de 5.4. | Usar `insertText` en el selector y atender `modeAdmin` cuando `adm.searching` esté activo. |
| Bajo | `internal/tui/admin_view.go:154-189`, `internal/tui/admin_identities_test.go:30-40` | La fila de identidad nunca incorpora el correo de git y la de workspace no incorpora explícitamente el proyecto. El test del correo pasa porque busca en toda la pantalla y lo encuentra en la ficha de la identidad elegida. | Aprovechar el espacio disponible para los datos de cada fila y probar la lista independientemente de la ficha. |
| Bajo | `internal/commands/target_test.go:432-524` | `checkPort` devuelve errores configurados, pero no registra las llamadas. Los tests verifican estados finales, sin demostrar el orden efectivo ni que las operaciones marcadas como omitidas nunca se ejecutaron. | Registrar la secuencia de llamadas del puerto y compararla con la esperada en cada escenario, especialmente los cortes SSH. |

**Sin hallazgos adicionales:** el flujo de `target check` respeta el orden, las dependencias, la prioridad del corte SSH y el plazo de conexión. Abrir la ficha del servidor no conecta; el apagado desde administrar actúa sobre el workspace correcto. También revisé las fronteras de paquetes, `details.field`, los avisos JSON, los `Include` de SSH y el selector de llaves.

**Verificación:** pasaron las pruebas seleccionadas existentes de comandos, CLI y TUI. Las pruebas adicionales por `go test -overlay` confirmaron los fallos indicados. No ejecuté la suite completa ni la integración remota. El repositorio quedó sin modificaciones de mi parte y eliminé la caché temporal de Go.

### Ronda 1 — Agy (gemini-4-neon, medium), 2026-12-27

**Veredicto**

**Cambios pedidos** (1 hallazgo alto, 1 medio, 2 bajos).


**Hallazgos**

| Severidad | Archivo:línea | Escenario concreto y evidencia | Propuesta breve |
| :--- | :--- | :--- | :--- |
| **Alto** | `admin_ops.go:243-250` | **Fuga de entidad oculta en error tardío al borrar:** sin filtro, el usuario confirma borrar `globex-prod` (o la identidad `vieja`), cambia el filtro a `acme` antes del resultado y `TargetDelete`/`IdentityDelete` falla con un error distinto de `in_use` (p. ej. `catalog.uncommitted` o `target.not_found`). Con `named == false`, `cli` se arma con `"yoby target delete " + msg.id` (o `"yoby identity delete " + msg.id`) y entra tanto en `text` como en el cuarto argumento de `adminPrivate`: se muestra `msg.id` en pantalla aunque el filtro lo oculte, incumpliendo «Administrar con un filtro» (*MUST NOT nombrar lo demás en … errores ni resultados, tampoco en los que llegan después de cambiar el filtro*). | Cuando `!named`, armar `cli` sin `msg.id` (p. ej. `yoby catalog validate` si `catalog`, o `yoby target delete`/`yoby identity delete` sin el identificador) y no interpolar `msg.id` en el mensaje. |
| **Medio** | `admin_ops.go:480-482` | **Prueba de conexión lanzada al salir:** sin filtro, el usuario crea un servidor con alias SSH (`vps-3`), pulsa `ctrl+c` mientras `TargetAdd` corre y elige esperar (`e`) o cancelar (`c`). Al llegar `adminSavedMsg`, se ejecuta `m.startCheck(msg.id, false)` sin comprobar `!m.quitting && m.mode != modeQuit` (a diferencia de `create.go:120` y `experience.go:343`). Esto abre una conexión SSH nueva estando en salida, vuelve a poner `m.opening() > 0` y retiene el cierre hasta que la prueba termine o venza el plazo. | Condicionar `m.startCheck(msg.id, false)` a `!m.quitting && m.mode != modeQuit` (y omitir el `showInfo` / `loadAdmin` innecesarios si `m.quitting`). |
| **Bajo** | `paste.go:20-25` y `paste.go:26-61` | **Pegado con cursor y en búsqueda de administrar:** en el selector de carpetas/archivos (`m.picking()`), `in.text += text` pega al final ignorando `in.back`; además, `paste` no contempla `modeAdmin` con `m.adm.searching`, por lo que pegar texto en `/` dentro de administrar no hace nada. | Usar `in.text, in.back = insertText(in.text, in.back, text)` en `m.picking()` y añadir `case modeAdmin:` cuando `m.adm.searching` (actualizando la primera coincidencia como en `keyAdminSearch`). |
| **Bajo** | `form.go:613-617` | **Cursor tras elegir sugerencia de alias SSH:** si el usuario escribe parte del alias, mueve el cursor a la izquierda (`←`) y luego elige una sugerencia con `↓` + `⏎`, `x.value` pasa a ser la sugerencia completa pero `x.back` no se reinicia a `0`, dejando el cursor en medio del alias. | Reiniciar `x.back = 0` al asignar `x.value = x.opts[x.sat]`. |


**Revisado sin hallazgos**

- **Specs de `targets` y `catalogo`:** `target_check.go` (orden de las cuatro comprobaciones, omisiones, corte SSH con `target.ssh_failed`, resumen legible y `details`, plazo de `workspace list`, `git.unavailable` local y remoto en `available.go`, `target_local.go`, `target_remote.go` y `target_server.go`); `notices` en `IdentityEditResult`/`IdentityDeleteResult` y `details.field` en todos los errores `target.invalid/exists` e `identity.invalid/exists` (`entities.go`, `identity.go`, `target.go`); `sshhosts.go` y subcomando `target check` en `entities.go`.
- **Reglas de AGENTS.md §3.5, modo administrar y regresiones:** `os/exec` queda acotado a `internal/sys/*` y `internal/tui` solo importa `internal/commands`; la selección por modo (`selectedEntry` y `keyConfirm`), el aislamiento de búsquedas y acciones, abrir fichas sin conectar, el selector de llaves con `ctrl+f` (`picker.go`) y la edición de texto (`textedit.go`) son coherentes y sin regresiones.
- **Verificación ejecutada:** `gofmt -l` limpio, `go vet ./...` en verde y `go test -race ./internal/tui/` en verde (`3.9s`); los tests nuevos de `internal/commands` pasan (solo falló el preexistente `TestTargetServerRetiresPublication` por longitud >108 bytes del `TMPDIR` temporal para sockets Unix).

### Correcciones de la ronda 1 (implementador, 2026-12-27)

- **Error tardío al borrar con otro filtro** (OpenCode alto 1, Agy alto): la línea para verlo con el CLI ya no lleva el nombre (`yoby identity delete` y su nombre), y conserva el código. `admin_ops.go` `deletedLines`. Test: `TestAdminIdentityDeleteErrorOtherFilter`.
- **Ventana de resultado que espera mientras cambia el filtro** (OpenCode alto 2): `infoWindow` guarda cómo armar sus filas y las arma al dibujarse, con el filtro de ese momento (`deletedLines`, `savedLines`). Test: `TestAdminIdentityDeleteResultWaits`.
- **Prueba en curso al editar o borrar el servidor** (OpenCode alto 3): `dropCheck` la corta y la deja en curso, marcada `stale`, hasta que termina; su resultado no se muestra y no se lanza otra a la vez. Tests: `TestAdminTargetEditWhileChecking`, `TestAdminTargetDropCheckBusy`.
- **Salir durante un guardado** (OpenCode alto 4, Agy medio): `q` con el formulario guardando pregunta si salir, como `ctrl+c`; crear un servidor con alias mientras se sale no prueba su conexión. Test: `TestQuitAdminSaveNoCheck`.
- **Menú de la ficha de un workspace abierta desde un servidor** (OpenCode alto 5): con `adm.jump`, `espacio` da las acciones del workspace. Test: `TestAdminJumpMenu`.
- **Lo que no entra en pantalla** (OpenCode alto 6): la ventana del resultado se recorre con ↑↓ y re pág/av pág, con «↓ N más · ⏎ cierra»; las pestañas de la ficha que no eligen filas (conexión, llaves, proyectos) se recorren con ↑↓ (`scrollFrom`). Test: `TestAdminIdentityDeleteResultScroll`.
- **`n` en workspaces** (OpenCode medio 1): abre el formulario de workspace (`act:new`); se quitó la rama muerta de `adm:new`. Test: `TestAdminWorkspaceNew`.
- **Crear un workspace desde administrar** (OpenCode medio 2): la spec deja fuera de administrar las creaciones sin registrar, así que no se agregan a su lista. La creación sigue en el día a día (se quita su búsqueda y queda elegida allí, como antes), administrar avisa «creando X: se sigue en el día a día (tab)» y, al registrarse, queda elegida también en administrar.
- **Datos de administrar después de crear o borrar** (OpenCode medio 3): crear un proyecto o un workspace, o borrar un workspace, vuelve a leer los datos de administrar si está a la vista (`reloadAdmin`). Test: `TestAdminWorkspaceDeleteReloads`.
- **Pegar** (OpenCode medio 4, Agy bajo): el selector pega donde está el cursor y la búsqueda de administrar acepta lo pegado. Test: `TestAdminSearchPaste`.
- **Bajos:** el cursor queda al final al elegir una sugerencia de alias (Agy); la fila de un workspace agrega su proyecto y la de una identidad su correo de git cuando entran (OpenCode). Con el ancho de la lista (máximo 34 columnas) el correo casi nunca entra: la ficha lo muestra siempre. No se aplicó el bajo de registrar las llamadas de `checkPort` en `internal/commands/target_test.go`.
- Verificación: `gofmt -l` limpio, `go vet ./...`, `go test ./...` y `go test -race ./internal/tui/` en verde.

### Ronda 2 — OpenCode (openai/gpt-6.3-astra, medium), 2026-12-27

**Veredicto: cambios pedidos**

De los 16 hallazgos de la primera ronda, **13 quedaron resueltos, 2 en parte y 1 bajo sigue pendiente**. Encontré además tres regresiones o problemas nuevos de severidad alta y uno medio, reproducidos con el arnés de la TUI.

**Estado de la ronda 1**

Las rutas sin prefijo corresponden a `internal/tui/`.

| Revisor y severidad | Hallazgo | Estado | Evidencia |
|---|---|---|---|
| OpenCode · Alto | Nombre oculto en el error tardío de borrado | Resuelto | `admin_ops.go:265-284` omite el identificador del mensaje y del comando sugerido. `TestAdminIdentityDeleteErrorOtherFilter`. |
| OpenCode · Alto | Resultado pendiente conserva datos ocultos al cambiar el filtro | Resuelto | `admin_ops.go:373-389,417,545-555` construye las filas al dibujar, con el filtro vigente. `TestAdminIdentityDeleteResultWaits`. |
| OpenCode · Alto | Editar o borrar pierde el seguimiento de una prueba activa | Resuelto | `admin_ops.go:47,83-85,560-570` cancela, marca `stale` y mantiene la operación activa hasta recibir su resultado. `TestAdminTargetEditWhileChecking` y `TestAdminTargetDropCheckBusy`. |
| OpenCode · Alto | `q` ignorada durante el guardado y prueba nueva durante la salida | Resuelto | `form.go:541-546` admite `q`; `admin_ops.go:512-514` impide iniciar la prueba al salir. `TestQuitAdminSaveNoCheck`. Hay una regresión distinta al desistir de salir, detallada abajo. |
| OpenCode · Alto | Menú del servidor sobre la ficha de un workspace | Resuelto | `admin.go:681-695` usa las acciones de workspace cuando existe `jump`. `TestAdminJumpMenu`. |
| OpenCode · Alto | Resultados y fichas largas inaccesibles | Resuelto en parte | `admin_ops.go:391-441` y `admin_view.go:264-271,470-478` permiten desplazamiento vertical. `TestAdminIdentityDeleteResultScroll` cubre el resultado. Las rutas largas de llaves todavía se truncan horizontalmente (`admin_view.go:360-365`). |
| OpenCode · Medio | `n` no crea workspaces | Resuelto | `admin.go:498-502` ejecuta `act:new`. `TestAdminWorkspaceNew`. |
| OpenCode · Medio | Creación desde administrar y seguimiento en el día a día | Resuelto | `create.go:35-53` avisa dónde seguir la creación; `admin.go:351-357` excluye las pendientes. La decisión cumple el delta y la especificación vigente de creación (`openspec/specs/manager/spec.md:470`), que exige quitar la búsqueda y elegir la nueva fila. |
| OpenCode · Medio | Relaciones administrativas desactualizadas tras crear o borrar | Resuelto | `model.go:452-462` y `admin.go:159-165` recargan los datos. `TestAdminWorkspaceDeleteReloads`. |
| OpenCode · Medio | Pegado incorrecto en selector y búsqueda | Resuelto | `paste.go:20-25,61-67` utiliza `insertText` y actualiza la selección administrativa. `TestAdminSearchPaste`. |
| OpenCode · Bajo | Filas sin correo de git ni proyecto | Resuelto en parte | `admin_view.go:165-170,191-198` añade ambos cuando caben. `admin_identities_test.go:30-40` todavía comprueba toda la pantalla, sin aislar la lista. |
| OpenCode · Bajo | `checkPort` no verifica la secuencia de llamadas | No resuelto | `internal/commands/target_test.go:432-441,449-524` sigue comprobando estados finales, sin registrar las operaciones ejecutadas. |
| Agy · Alto | Fuga del identificador en el error de borrado | Resuelto | `admin_ops.go:269-284`. `TestAdminIdentityDeleteErrorOtherFilter`. |
| Agy · Medio | Prueba automática durante la salida | Resuelto | `admin_ops.go:510-514`. `TestQuitAdminSaveNoCheck`. |
| Agy · Bajo | Pegado con cursor y búsqueda administrativa | Resuelto | `paste.go:20-25,61-67`. `TestAdminSearchPaste`. |
| Agy · Bajo | Cursor mal ubicado al aceptar una sugerencia SSH | Resuelto | `form.go:615-618` asigna explícitamente `x.back = 0`. `TestAdminTargetNew` cubre la aceptación, aunque no comprueba el cursor. |

**Hallazgos nuevos**

| Severidad | Archivo:línea | Escenario concreto y evidencia | Propuesta breve |
|---|---|---|---|
| **Alto** | `admin.go:172-178`; `admin_view.go:98-99`; `model.go:998-1007` | **Fuga de datos al cambiar el filtro tras un error de lectura.** Simulé una respuesta `catalog.invalid` que nombraba `infra` y `globex` sin filtro. Después apliqué `acme` mediante el formulario de labels. La pantalla siguió mostrando `globex`: `m.ad.err` conserva el texto ya procesado con el filtro anterior. Incumple «Administrar con un filtro». | Guardar el error estructurado y construir su texto al dibujar, como en `infoWindow`. |
| **Alto** | `create.go:153-155`; `ficha.go:217-224` | **Una creación en segundo plano cambia la selección y cierra otra ficha.** Inicié `pagos-login` desde el día a día, entré en administrar y abrí la ficha de `web`. Al terminar la creación, obtuve `adminSel() == "pagos-login"` y `ficha == nil`. Incumple «Lo elegido no cambia solo» (`openspec/specs/manager/spec.md:30-35`). | Registrar el origen de la creación y seleccionar el nuevo workspace únicamente si el usuario no cambió posteriormente su elección. |
| **Alto** | `form.go:541-546`; `admin_ops.go:483-493` | **Desistir de salir durante un guardado pierde el formulario y su error.** Retuve el guardado de un servidor con alias inválido, pulsé `q`, `esc` y liberé la respuesta. El resultado fue `form=nil`, `notice=""`, `info=nil`, sin error visible. Se pierde lo escrito y se incumple el requisito de mostrar el error en su campo. | Conservar el formulario durante la pregunta de salida y restaurarlo al desistir. Procesar el resultado aunque llegue mientras se pregunta. |
| **Medio** | `admin_ops.go:503-505`; `admin.go:181-190,375-384` | **Un servidor recién creado no queda elegido si había una búsqueda.** Busqué `laptop`, acepté la búsqueda y creé `nuevo` con `n`. Tras guardar y recargar, seguían `query="laptop"` y `adminSel()="laptop"`. La búsqueda excluye el nuevo servidor y se descarta `adm.pick`. | Limpiar la búsqueda de administrar al crear una entidad visible que no coincide con ella, antes de aplicar `adm.pick`. |

#**Pendiente bloqueante de la ronda anterior

La corrección del desplazamiento todavía deja inaccesibles rutas largas de llaves. A 80×24 reproduje una llave inexistente `~/.ssh/identidades/cliente/produccion/id_ed25519` que aparece como `! ~/.ssh/identidades/cliente/produc…`. Ni `j` ni el desplazamiento permiten recuperar el nombre del archivo o el texto `no existe`.

**Severidad alta:** «Ficha de una identidad» exige mostrar las rutas y su existencia. `admin_view.go:360-365` debería partir esas filas con `wrap`, conservando la marca de estado.**

**Verificación**

- Pasaron las pruebas seleccionadas de administrar, salida y edición de texto.
- Ejecuté cinco pruebas temporales mediante `go test -overlay` para comprobar los escenarios descritos.
- No ejecuté la suite completa ni integración remota.
- No modifiqué el repositorio y eliminé la caché temporal de Go.

### Ronda 2 — Agy (gemini-4-neon, medium), 2026-12-27

**Veredicto**

**Aprobado con bajos** (0 hallazgos altos, 0 medios; todos los bloqueantes de la ronda 1 quedaron resueltos sin regresiones).


**Estado de los hallazgos de la ronda 1**

| Revisor y severidad | Hallazgo | Estado | Evidencia |
| :--- | :--- | :--- | :--- |
| OpenCode · Alto 1 / Agy · Alto | Fuga de entidad oculta en error tardío al borrar (`yoby identity delete vieja`) | **Resuelto** | En `admin_ops.go`, cuando `!named`, la sugerencia del CLI omite `msg.id` (`yoby identity delete` / `yoby target delete` y «su nombre»), conservando el código. Cubierto por `TestAdminIdentityDeleteErrorOtherFilter` en `admin_identities_test.go`. |
| OpenCode · Alto 2 | Ventana de resultado pendiente conserva nombres/rutas tras cambiar el filtro | **Resuelto** | `infoWindow` guarda `build func(m *model) []string` en `admin_ops.go` y evalúa `deletedLines`/`savedLines` al renderizar en `admin_ops.go` con el filtro vigente. Cubierto por `TestAdminIdentityDeleteResultWaits` en `admin_identities_test.go`. |
| OpenCode · Alto 3 | Editar o borrar un servidor durante `r` borra la entrada sin cancelar la prueba ni bloquear otra `r` | **Resuelto** | `dropCheck` en `admin_ops.go` (llamado en `admin_ops.go` y `admin_ops.go`) cancela la prueba en curso, la marca `stale` y la mantiene `running` hasta `checked` (`admin_ops.go`). Cubierto por `TestAdminTargetEditWhileChecking` y `TestAdminTargetDropCheckBusy` en `admin_targets_test.go`. |
| OpenCode · Alto 4 / Agy · Medio | `q` ignorada durante un guardado y prueba automática lanzada mientras se sale | **Resuelto** | `form.go` admite `q` cuando `f.busy`; `admin_ops.go` condiciona `startCheck` a `!m.quitting && m.mode != modeQuit`. Cubierto por `TestQuitAdminSaveNoCheck` en `quit_test.go`. |
| OpenCode · Alto 5 | Menú (`espacio`) en la ficha de un workspace abierta desde un servidor ofrecía acciones del servidor | **Resuelto** | `adminActions` en `admin.go` resuelve `kind = kindWorkspaces` si `a.jump != nil`, y `selectedEntry()`/`adminWs()` resuelven `j.ws`. Cubierto por `TestAdminJumpMenu` en `admin_test.go`. |
| OpenCode · Alto 6 | Fichas informativas y `modeInfo` sin desplazamiento cuando superan la altura de pantalla | **Resuelto** | `keyInfo` e `infoLines` en `admin_ops.go` desplazan `modeInfo` con `↑↓`/`j k`/`pgup`/`pgdown` y `room := max(3, h-6)`; las pestañas informativas se recorren en `admin.go` y `admin_view.go` con `scrollFrom` (`admin_view.go`). Cubierto para `modeInfo` por `TestAdminIdentityDeleteResultScroll` en `admin_identities_test.go`. |
| OpenCode · Medio 1 | `n` en workspaces no abría el formulario | **Resuelto** | `admin.go` despacha `act:new` en `kindWorkspaces`. Cubierto por `TestAdminWorkspaceNew` en `admin_test.go`. |
| OpenCode · Medio 2 | Crear un workspace desde administrar (búsqueda/selección del día a día y fila pendiente) | **Resuelto** *(cumple la spec)* | La spec («Workspaces al administrar», `spec.md`) exige dejar fuera de administrar las creaciones sin registrar. En `create.go` se avisa dónde seguirla (`creando X: se sigue en el día a día (tab)`) y en `create.go` queda elegida en administrar al registrarse. |
| OpenCode · Medio 3 | Relaciones de `m.ad.opts` desactualizadas tras crear/borrar proyectos o workspaces desde administrar | **Resuelto** | `model.go` llama a `reloadAdmin()` (`admin.go`) al recibir `projectCreatedMsg`, `createdMsg` y `deletedMsg`. Cubierto por `TestAdminWorkspaceDeleteReloads` en `admin_test.go`. |
| OpenCode · Medio 4 / Agy · Bajo 1 | Pegar en el selector ignoraba el cursor y la búsqueda de administrar ignoraba `tea.PasteMsg` | **Resuelto** | `paste.go` usa `insertText` en el selector y `paste.go` atiende `modeAdmin` con `a.searching`. Cubierto por `TestAdminSearchPaste` en `admin_test.go`. |
| Agy · Bajo 2 | Cursor (`x.back`) sin reiniciar al elegir sugerencia de alias SSH | **Resuelto** | `form.go` asigna `x.value, x.back, x.err = x.opts[x.sat], 0, ""`. |
| OpenCode · Bajo 1 | Fila de workspace sin proyecto y fila de identidad sin correo de git | **Resuelto** | `admin_view.go` y `admin_view.go` incluyen proyecto y correo cuando entran en `room` (la ficha los muestra siempre). |
| OpenCode · Bajo 2 | `checkPort` en `internal/commands/target_test.go` no registra la secuencia de llamadas | **No resuelto** *(bajo, no bloqueante)* | Descartado explícitamente por el implementador en `handoff.md`. |


**Hallazgos nuevos**

Sin hallazgos altos ni medios.

**Bajos (no bloqueantes):**
- `admin_view.go`: el desplazamiento de las pestañas informativas con `scrollFrom` (`conexión`, `llaves`, `proyectos`) no tiene un test unitario dedicado equivalente a `TestAdminIdentityDeleteResultScroll`.


**Verificación ejecutada**

- `gofmt -l $(git ls-files -co --exclude-standard '*.go')`: limpio.
- `go vet ./...`: sin errores.
- `go test -race ./internal/tui/`: en verde (`43.0s`), con `GOCACHE` en la carpeta temporal y eliminado al finalizar. No se ejecutó la suite completa de integración fuera de `internal/tui/`.

### Correcciones de la ronda 2 (implementador, 2026-12-27)

Agy aprobó con bajos; OpenCode pidió cambios. Lo corregido, de OpenCode:

- **Error de lectura con otro filtro** (alto): `adminData.err` guarda el error y su texto se arma al dibujar (`adminErrText`). Test: `TestAdminLoadErrorFilter`.
- **Una creación que termina cambia lo elegido en administrar** (alto): solo queda elegida en administrar si se pidió desde allí, lo elegido en su lista de workspaces no cambió y no hay una ficha abierta (`pendingCreate.fromAdmin`, `admSel`). Tests: `TestAdminCreateKeepsSelection`, `TestAdminCreateSelects`.
- **Desistir de salir durante un guardado** (alto, regresión de la ronda 1): un servidor o una identidad que se está guardando conserva su formulario durante la pregunta de salir; al desistir se vuelve a él y su resultado o su error llegan ahí; el resultado no saca de la pregunta. Test: `TestAdminTargetSaveQuitBack`.
- **Lo creado no queda elegido con una búsqueda** (medio): si la búsqueda lo deja fuera, se quita. Test: `TestAdminTargetNewSearch`.
- **Rutas de llaves largas** (alto, pendiente de la ronda 1): se parten en varias filas, con la marca y «no existe». Test: `TestAdminIdentityLongKey`.
- Sin aplicar, bajos: registrar las llamadas de `checkPort` y un test dedicado al desplazamiento de las pestañas de la ficha.
- Verificación: `gofmt -l` limpio, `go vet ./...`, `go test ./...` y `go test -race ./internal/tui/` en verde.

### Ronda 3 — OpenCode (openai/gpt-6.3-astra, medium), 2026-12-27

**Veredicto: cambios pedidos**

Los cinco puntos de la ronda 2 quedaron resueltos. Encontré **un hallazgo nuevo de severidad alta** al desistir de salir después de que termina un guardado exitoso.

**Verificación de las correcciones**

Las rutas sin prefijo corresponden a `internal/tui/`.

| Punto | Estado | Evidencia |
|---|---|---|
| Error de lectura con otro filtro | Resuelto | `admin.go:163-168,184-188` conserva el error estructurado y `admin_view.go:98-99` construye el mensaje con el filtro vigente. `TestAdminLoadErrorFilter`. |
| Creación que cambia la selección o cierra la ficha | Resuelto | `create.go:51-54,155-159` comprueba origen, selección anterior y ausencia de ficha abierta. `TestAdminCreateKeepsSelection` y `TestAdminCreateSelects`. |
| Desistir de salir conserva el formulario y su error | Resuelto | `form.go:541-551`, `admin_ops.go:485-499` y `model.go:519-522` conservan el formulario y permiten regresar a él con el error. `TestAdminTargetSaveQuitBack`. |
| Lo creado queda elegido pese a una búsqueda | Resuelto | `admin_ops.go:505-511` limpia la búsqueda incompatible y `admin.go:189-198` recupera la selección tras recargar. `TestAdminTargetNewSearch`. |
| Rutas largas de llaves | Resuelto | `admin_view.go:362-377` parte las rutas en varias filas y conserva la marca de existencia. `TestAdminIdentityLongKey`. |

**Hallazgo nuevo**

| Severidad | Archivo:línea | Escenario y evidencia | Propuesta breve |
|---|---|---|---|
| **Alto** | `admin_ops.go:516-520`; `keys.go:509-512` | Crear `vps-3` con alias SSH, pulsar `q`, dejar que termine el guardado mientras se muestra la pregunta de salida y pulsar `esc`. El servidor queda visible y elegido, pero nunca se prueba su conexión. El test temporal `TestR3BackAfterSuccess` reprodujo cero llamadas a `target check`. Incumple «Probar al crear un servidor» (`specs/manager/spec.md:165-170`). | Diferir la prueba mientras se pregunta si salir y ejecutarla al desistir, si el servidor sigue visible. Descartarla si se confirma la salida. |

**Verificación ejecutada**

- `go test ./internal/tui`: **aprobado**, suite completa.
- Prueba adicional mediante `go test -overlay`: **falló**, reproduciendo el hallazgo nuevo.
- Sin otras regresiones detectadas en los formularios de proyecto y workspace, la creación desde el día a día ni la salida con operaciones en curso.

Repositorio sin modificaciones. Caché temporal de Go eliminada.

### Correcciones de la ronda 3 (implementador, 2026-12-27)

- **Servidor creado mientras se pregunta si salir** (alto): queda anotado en `checkLater` y se prueba al desistir con `esc`, si sigue a la vista; si se sale, no se prueba. `admin_ops.go` adminSaved, `keys.go` keyQuit. Test: `TestQuitAdminSaveCheckLater`.
- Verificación: `gofmt -l` limpio, `go vet ./...`, `go test ./...` y `go test -race ./internal/tui/` en verde.

## Controles de cierre (implementador, 2026-12-27)

- **Arquitectura:** sí altera módulos y flujos. `docs/ARCHITECTURE.md`: estado (administrar servidores e identidades, con `target check`), `internal/tui` (modo administrar y edición de texto común), `internal/commands` (prueba de conexión y `Host` de la configuración SSH) e `internal/sys/git` (si `git` está disponible). Sigue en 246 líneas.
- **Hallazgos:** ninguno se promueve a AGENTS.md §4. La edición de texto es una trampa del módulo y la protegen `textedit_test.go` y los tests de cada entrada; lo de `/tmp` y los sockets del sandbox es del entorno de los agentes, no del proyecto.
- **Roadmap:** fila nueva «Manager: administrar servidores e identidades» (✅ Implementado, sin archivar: al archivar pasa a «Archivado» con el enlace al cambio) y la nota de H8 dice que de la cuarta entrega faltan proyectos y agentes.
