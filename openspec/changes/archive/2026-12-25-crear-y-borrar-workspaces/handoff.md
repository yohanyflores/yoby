# Handoff: crear-y-borrar-workspaces

## Estado
- **Tarea:** implementación, validación en vivo (salvo la llave con passphrase, por decisión del usuario), cierre y revisión del código (3 rondas, aprobada) hechos; todas las tareas en `[x]`. Falta archivar, con autorización del usuario. En `main`, sin commits del agente.
- **Agente y fecha:** Claude Code/Opus 5.5:implementador, 2026-12-25

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** Claude Code/Opus 5.5 (asignado por el usuario el 2026-12-24)
- **Revisores de la propuesta:** OpenCode / GPT-6.3 Astra, medio (en las rondas 1 y 2 figura como «Codex») y Agy / Gemini Neon, medio, en paralelo, cada uno en su sección de abajo
- **Revisores del código:** Agy / Gemini Neon, medio, y OpenCode / GPT-6.3 Astra, medio, con el skill `subagente-externo` (asignados por el usuario el 2026-12-24, al empezar la implementación)

## Próximo paso
Ninguno: archivado el 2026-12-25 con autorización del usuario, con la spec viva de `manager` sincronizada (20 requisitos nuevos y 5 modificados), y commiteado y pusheado en `main` a su pedido.

## Validación en vivo (6.3)
Solo lo confirmado por el usuario.
- 2026-12-25: crear un proyecto con una URL desde el formulario (`pr-32`) y un workspace local de ese proyecto; la creación fallida mostró su error en la vista previa, `⏎` volvió al formulario, y al reintentar se creó y se abrió su ventana.
- 2026-12-25: el formulario de proyecto con los campos resumidos, la barra del campo elegido, las flechas dentro del campo, `espacio`/`x` y las casillas `[ ]`/`[x]` «se ve bien».

- 2026-12-25: crear un proyecto desde una carpeta local con `ctrl+f` (`juguete`, `url = "/home/yohany/src/juguete"`, ruta absoluta) y su workspace en `laptop`: se crearon; el clon está en `workspaces/juguete/repositories/juguete` con el commit `inicio` y `origin` en la carpeta original, sin tocarla.
- 2026-12-25: el ícono de `juguete` quedó en `skyline:juguete` (se cambió el estilo en el formulario). Los formularios se usaron con el filtro `yoniko` puesto.
- 2026-12-25: borrar `juguete` y cancelar con `esc` no borró nada. Con un archivo sin commitear, se borró: commit `borrar workspace juguete` en el catálogo, sin su carpeta en el target ni contenedores; `~/src/juguete` intacta. El usuario vio el aviso de trabajo en riesgo que pide escribir el nombre. Un nombre equivocado no se probó en vivo (cubierto por tests).
- 2026-12-25, por pedido del usuario lo corrió el agente, con el manager actual en un pty virtual (pyte, sin tocar el escritorio salvo la ventana que abre al crear): workspace `pr-32-srv` de `pr-32` en el servidor remoto `srv`, identidad `personal`, nombre cambiado a mano. La fila dijo «creándose…» con el manager usable; terminó en marcha y con ventana; commit en el catálogo, contenedor `healthy` en srv y `sga-mono` clonado. No hubo pedido de passphrase: no se probó una llave con passphrase. En la vista previa del pty se vieron líneas superpuestas justo al terminar; el usuario confirmó en su terminal que la vista previa de `pr-32-srv` se ve limpia: era de pyte. La llave con passphrase queda sin validar en vivo: el usuario no usa passphrase; no es urgente (cubierta por los tests de crear).
- 2026-12-25: el manager dentro de zellij (en un workspace): `ctrl+f` en repositorios abrió el selector de carpetas de yoby.
- 2026-12-25, lo corrió el agente con un catálogo vacío y temporal (`XDG_CONFIG_HOME` en la carpeta del trabajo, el del usuario sin tocar): la pantalla dice que no hay proyectos y ofrece `n`; `n` abre el formulario de proyecto, con identidades bloqueada y la pista `yoby identity add`.
## Hallazgos
- **Promoción al cierre (2026-12-25):** el pegado (`tea.PasteMsg`) y el falso positivo de «yoby» en `private` quedan protegidos por `paste_test.go` y `TestPrivateYobyCommand`; las teclas y las casillas de los formularios, por la spec y `TestFormArrowsStayInField`/`TestFilterMarkWithX`. Que `go test` falle dentro del sandbox de Claude Code es del entorno del agente, no del repo: no va a AGENTS.md §4. Ningún hallazgo pide un ADR. La bitácora de los comandos pasó al ROADMAP como trabajo futuro.
- 2026-12-25, con el OK del usuario: las opciones de varias se ven como casillas `[ ]`/`[x]` (los círculos son de una sola elección), como en el filtro de labels; y el filtro también marca con `x`. Delta: «Filtrar por labels» como MODIFIED y la casilla en «Teclas de los formularios»; `TestFilterMarkWithX`. Los `● ○` de las cuentas de la ficha quedan: ahí solo una está activa.
- 2026-12-25, validación en vivo del formulario de proyecto: labels e identidades se mezclaban (todas las opciones desplegadas siempre, desvío mío del prototipo) y se veía plano. Con el OK del usuario: un campo sin el foco ocupa una línea con su resumen, el elegido se despliega con una barra `▌` a la izquierda, y hay una línea en blanco entre campos (`TestFormFocusedFieldOnly`). La cabecera queda igual (decisión del usuario). Después, con el OK del usuario y comparado con el código de `huh` (keymap.go y field_multiselect.go): solo tab/⏎/clic cambian de campo, ↑↓ se mueven dentro de una lista sin salir en los extremos, ←→ solo en elecciones de una línea, `espacio` o `x` marcan (pedido del usuario), y escribir sobre una opción pasa a la fila de una nueva. Spec corregida (teclas del formulario); `TestFormArrowsStayInField`; los tests que bajaban con ↓ usan tab.
- 2026-12-25, pedido del usuario fuera de este cambio: los comandos deberían dejar una bitácora de lo que hacen, para depurar rápido. No entra aquí (comportamiento nuevo); proponerlo como cambio aparte y llevarlo al ROADMAP al archivar.
- Validación en vivo, 2026-12-24 (paso 1, crear un proyecto y un workspace): el proyecto `pr-32` se creó; el workspace falló y la vista previa solo decía `workspace.create_failed` y que el filtro oculta el detalle. Causa: con el filtro `yoniko`, el proyecto `yoby` queda oculto y el mensaje termina en «repite `yoby workspace create`»: `m.private` tomaba al programa por el proyecto. Arreglado: «yoby» seguido de uno de sus comandos no cuenta (`yobyCommand`; `TestPrivateYobyCommand`). Con el binario nuevo, la vista previa mostró el error entero: GitHub rechazó la llave de la identidad `prueba` (`llave-prueba`, de pruebas) para `lefp-org/sga-mono`; no era un error de yoby. El usuario cambió `pr-32` a la identidad `personal` a mano → resuelto.
- Validación en vivo, 2026-12-24: pegar no funcionaba en ninguna entrada. Con el pegado entre corchetes, Bubble Tea v2 entrega `tea.PasteMsg`, que el manager no atendía. Arreglado: `paste.go` pega en el formulario, el selector, la búsqueda, el menú, el nombre del borrado y los diálogos de la ficha, en una línea y sin los espacios de los bordes; fuera de una entrada no hace nada (`paste_test.go`) → resuelto.
- En el sandbox de Claude Code, `go test` falla con los sockets Unix (`operation not permitted`) y, después de correr fuera de él, con la caché de Go en solo lectura: los tests de Go se corren fuera del sandbox → pendiente (entorno de esta herramienta, no del repo).
- `WorkspaceDelete` con `JSON: true` y sin `Yes` devuelve la revisión sin preguntar ni borrar (`workspace.DecideDelete` → `DeleteReport`): el manager no necesita una opción nueva para revisar → pendiente (design.md, decisión 1).
- `WorkspaceCreate` ya informa `identity.passphrase_required` con `WithoutPrompts` (`mapCreateApplyError`): sirve el mismo reintento con la terminal cedida que usa abrir → pendiente.
- `IdentityList` con `Labels` deja fuera las identidades que ningún proyecto permite, y la spec pide ofrecerlas: la TUI lee sin filtro y filtra ella → pendiente (decisión 4).

## Decisiones menores
- El mensaje de repositorio repetido de `project create` pasa a `ya hay un repositorio "api"`, el que pide la spec del formulario; la validación de `project create` y del formulario es la misma (`CheckProjectRepos`).
- `HostPath` en `internal/commands`: resuelve la ruta escrita en el selector sin subir a la carpeta de arriba (decisión 6); la TUI no resuelve `~` por su cuenta.
- En la barra de abajo, `n` va al final y se llama «crear»: si no entra, queda en el menú de `espacio` como «nuevo workspace».
- Crear un workspace lo abre al terminar, como en el prototipo elegido (`begin(id, true)`). Crear sin abrir queda fuera.
- El selector de carpetas, en el formulario de proyecto, sirve para agregar un repositorio de origen local; es el único campo del formulario que pide una carpeta.
- Con un filtro, un proyecto nuevo exige al menos una label del filtro, en vez de crearlo «fuera del filtro» como el prototipo: así nunca aparece en pantalla algo de otro cliente.
- Una creación fallida queda como fila con su error, `⏎` vuelve al formulario y `espacio` la quita: el manager no se bloquea, así que el error no puede ir solo en el formulario.
- El ícono se elige por estilo entre los de DiceBear, con el nombre como semilla, como en el ADR de labels e ícono.
- `ctrl+f` abre el selector desde el campo de repositorios (el campo recibe texto, así que hace falta una tecla con `ctrl`); `ctrl+o` y `ctrl+s` quedaron fuera porque zellij los usa (Agy 2).
- Aceptar un formulario es `⏎` en una fila final «crear», sin tecla para aceptar desde cualquier campo (Agy 2).
- En la ventana del borrado, un clic en las teclas de la barra no confirma: solo `esc` responde, porque la spec pide confirmar con el teclado.
- `ctrl+c` con un formulario o la ventana del borrado abiertos los cierra antes de preguntar si salir: así un resultado que llega después no reabre el formulario ni pisa la pregunta.
- La ayuda suma `n` y una sección «en un formulario:»; si no entra (80×24), se recorre con `↑↓` y la barra lo dice. Su ventana pasa a 64 columnas para que no se corten las filas.
- Alineados con el prototipo elegido por pedido del usuario (2026-12-24, después de la revisión del código): los dos formularios empiezan con una cabecera fija, con el ícono grande y, a su lado, el nombre en su color y lo que se crea («pagos en laptop»; en el de proyecto, sus labels y el ícono que tendrá); labels e identidades van una por fila, ● marcada y ○ no; el campo del target se llama «servidor» (el aviso sigue nombrando `yoby target add`). El campo ícono queda como una elección simple de estilo; su vista previa es la de la cabecera.
- El fondo se apaga detrás de toda ventana del manager (menú, filtro, apagar, salir, ayuda, selector, formularios, borrado y diálogos de la ficha), como acordó la revisión del prototipo («7 · Acabado») y la 1.ª entrega no había hecho: lo de atrás queda en texto plano del color de los bordes, menos la barra de abajo, y sus íconos se quitan. `TestIconsNotUnderWindows` pasa a pedir eso.
- Las preguntas abiertas (abrir al crear, selector para repos locales, estilo del ícono) siguieron el plan tal como estaba, que los dos revisores de la propuesta respaldaron; se confirman en la validación en vivo.

## Descartado
- Pasarle a `WorkspaceDelete` una función que pregunte desde la TUI — obliga a bloquear el comando esperando al modelo; dos llamadas alcanzan (decisión 1).

## Preguntas para el usuario
Los dos revisores están de acuerdo con lo planificado en las tres; falta la confirmación del usuario.
- ¿Crear un workspace debe abrirlo al terminar (así está planificado) o dejarlo apagado en la lista?
- ¿El selector de carpetas en el formulario de proyecto es para agregar repositorios locales, o pensabas en otro uso?
- ¿Va el estilo del ícono en el formulario, o lo dejamos con el ícono por defecto y se cambia después con `project edit`?

## Revisión de la propuesta (Codex)
**OpenCode / GPT-6.3 Astra (medio) · revisor · 2026-12-24**

Veredicto: «requiere cambios».

| # | Severidad (alta/media/baja) | Dónde (archivo y sección o línea) | Hallazgo, con la evidencia | Propuesta |
| :--- | :--- | :--- | :--- | :--- |
| 1 | alta | `design.md` D1; delta 143–147; tarea 4.2 | `JSON: true` sin `Yes` sí devuelve solo la revisión. Pero si se vio un stash y después aparece un commit, `Yes` con `Discard` y el nombre correcto autoriza perder ambos: `DecideDelete` no compara revisiones y se omite la comprobación posterior al apagado (`internal/workspace/delete.go:150–162`, `internal/commands/workspace_delete.go:229–245`). | Alinear el contrato con ADR-0033: aclarar antes de escribir el nombre que autoriza descartar **todo**, incluso cambios posteriores, y limitar la garantía de rechazo al sí sin riesgo. Si se quiere proteger también el riesgo adicional, hace falta cambiar el comando. Probar el caso stash + commit en `internal/tui/delete_test.go`. |
| 2 | alta | `design.md` D1; tarea 4.2; delta 145–147 | Si la primera revisión fue limpia y aparece trabajo antes de la segunda llamada, `Yes` solo puede pedir el nombre en la terminal del manager: `Interactive` depende de `JSON`, no de `WithoutPrompts`. Con JSON rechaza **antes** de apagar; solo si detecta el cambio después de detener queda apagado (`workspace_delete.go:195–212,223–243`). | Exigir `JSON: true` y `WithoutPrompts` en **ambas** llamadas. Probar los dos momentos en `internal/tui/delete_test.go`, mostrar el estado devuelto y, ante fallo SSH, ofrecer `t` para conectar y volver a revisar, sin repetir un borrado autorizado. |
| 3 | media | `design.md` D2, D3 y D9; delta 36–45,173–175; tareas 3.2–3.3 y 5.3 | Perder el acuse después del commit devuelve `target.ssh_failed` con el workspace registrado (`internal/commands/workspace.go:320–340,373–386`). Repetir crear falla por nombre ocupado y «quitar» ocultaría una fila real. Cancelar tampoco garantiza ausencia si ya hubo commit o falló la limpieza (spec `workspaces:556–579`). | Reconciliar con el catálogo antes de reintentar o quitar. Si quedó registrado, conservar la fila, ofrecer abrir y mostrar la recuperación; si no, permitir reintentar crear. Al cancelar, esperar el resultado sin encadenar apertura ni pregunta y comunicar limpieza incierta. Probar ambos lados del commit y salir esperando/cancelando un borrado en `internal/tui/{create,delete}_test.go`. |
| 4 | media | Delta 101–114; `design.md` D2, D4 y D8; tareas 2.2 y 3.2 | Un `ThisMachine` con solo workspaces de otro cliente se ofrecería por excepción. Además, `newFailure` no oculta por sí solo; `private` en `internal/tui/view.go` no coteja identidades y `catalog.load_failed` es categoría general (`entities.go:124`). Si cambia el filtro durante la creación, ceder la terminal o abrir al terminar puede revelar el cliente anterior. | Aplicar primero la exclusión de targets solo ocultos, también al predeterminado. Filtrar opciones, errores y avisos con el filtro vigente, incluidas identidades y otras labels de proyectos visibles. Antes de ceder o abrir, comprobar visibilidad como `model.go:646–651`. Probar máquina oculta, error con identidad oculta y respuesta tardía en `internal/tui/form_test.go` y `internal/tui/create_test.go`. |
| 5 | media | `design.md` D3; tareas 3.2–3.3 y 4.2 | Una consulta iniciada antes de borrar puede devolver la fila después del éxito. `applyTarget` la recrea como externa si ya no existe, sin poder consultar su `changed` (`internal/tui/model.go:510–524`). Además, los nombres del catálogo no incluyen creaciones en curso o fallidas: reutilizar el ID puede pisar su acción y sacarla de `busy()` (345–355). | Invalidar respuestas anteriores al borrado, reservar IDs locales salvo el propio reintento y reconciliar una fila fallida si aparece en catálogo. Probar respuestas demoradas, doble alta del mismo ID y selección estable en `internal/tui/create_test.go` y `internal/tui/delete_test.go`. |
| 6 | media | Delta 66–74,90–95; tareas 1.2, 2.4 y 3.1 | Se exige rechazar el repo repetido **al agregarlo** y el nombre inválido **antes** de crear la fila. La interfaz prevista solo expone las mutaciones; `ProjectCreate` valida y luego escribe (`entities.go:361–399`), `WorkspaceCreate` valida ID y rama dentro del comando (`workspace.go:97–110`). Copiar esas reglas en la TUI viola §3.5. | Exponer validación sin escrituras desde `internal/commands`, compartida con las altas, y añadir su tarea y `Tests: internal/commands/form_test.go`. Probar que el duplicado no cambia la lista y que un dato inválido deja el foco en el campo. |
| 7 | baja | `design.md` D6; tarea 2.4 | El selector ya acepta callback (`internal/tui/picker.go:74–76`); devuelve `Short` al navegar y texto libre al escribir (242,260). `HostFolder` puede subir al padre si la ruta no existe. | Usar `Path` al elegir y resolver la ruta escrita sin sustituirla por un ancestro. Probar ambas vías y conservar `Short` para descargas en `internal/tui/picker_test.go`. |
| 8 | baja | Delta 117–136; tarea 4.1 | «Nombra esos commits» no es comprobable por ID: `UnpushedWork` solo da rama y cantidad. La enumeración omite los ignorados, que se pierden con un sí simple, y los restos de un borrado (`internal/workspace/delete.go:14–20,96–109`). | Pedir rama y cantidad, ignorados por checkout y aviso de restos como en el CLI. Probar un `.env` ignorado sin riesgo en `internal/tui/delete_test.go`. |
| 9 | baja | Tareas 2.3, 3.1–3.2 y 5.1 | Las líneas `Tests:` por bloque tienen rutas plausibles. Faltan casos explícitos: proyecto existente sin identidades permitidas (`workspace.go:436–443`), creación con búsqueda que excluiría la fila (`data.go:156–159`) y menú «nuevo proyecto» con lista vacía (`keys.go:124–139`). | Precisar acceso por `espacio`, impedir aceptar sin identidad permitida y limpiar la búsqueda al crear como el prototipo. Cubrir en `internal/tui/form_project_test.go`, `internal/tui/create_test.go` y `internal/tui/view_test.go`. |

- **¿Abrir al crear?** Sí, como el prototipo, si sigue visible y no se canceló. `WithoutPrompts` sí permite detectar `identity.passphrase_required` cuando hay que cargar la llave para clonar (`workspace.go:265–280,404–410`).
- **¿Selector de carpetas?** Sí, para repositorios locales; advertir que el target remoto necesita esa misma ruta.
- **¿Estilo del ícono?** Sí, opcional, con vista previa y `shapes:<id>` implícito si no se cambia.

## Revisión de la propuesta (Agy)
**Agy / Gemini Neon (Medium) · revisor · 2026-12-24**

Veredicto: «requiere cambios».

| # | Severidad (alta/media/baja) | Dónde (archivo y sección o línea) | Hallazgo, con la evidencia | Propuesta |
| :--- | :--- | :--- | :--- | :--- |
| 1 | alta | `specs/manager/spec.md` «Confirmar el borrado» (127–132); `proposal.md` (9); `tasks.md` 4.2 | Sin trabajo en riesgo, `⏎` confirma el borrado de inmediato. Tras abrir la revisión con `espacio d ⏎`, un doble `⏎` o un `⏎` distraído mientras se lee borra sin vuelta atrás el contenedor, la carpeta entera (incluidos `inbox/`, `sandbox/`, `services/` y archivos ignorados como `.env`) y el catálogo. Contradice al CLI (`[s/N]` en `internal/commands/workspace_delete.go:205`) y al prototipo aprobado (`m.yes = false` por defecto en `docs/exploraciones/tui/prototipos/elegido/modelo.go:527,889–893`). | Que el foco por defecto en la confirmación sin riesgo sea **cancelar** (selector `[cancelar] / borrar` con `←`/`→`/`tab`/`h`/`l` + `⏎`, como el prototipo, o una tecla explícita distinta de `⏎`), para que un `⏎` distraído nunca borre nada. |
| 2 | media | `specs/manager/spec.md` «Aceptar o cancelar un formulario» (91); `design.md` decisión 6; `tasks.md` 2.1 y 2.4 | `ctrl+o` y `ctrl+s` chocan con los atajos por defecto de **zellij** (`Ctrl+o` = *Session Mode*, `Ctrl+s` = *Scroll/Search Mode*). Si el manager corre dentro de zellij (caso previsto en el README del prototipo), `ctrl+o` nunca llega a la TUI y deja sin forma de abrir el selector de carpetas por teclado; `ctrl+s` tampoco acepta el formulario. | Cambiar `ctrl+o` por una tecla libre en zellij, kitty y ghostty (p. ej. `ctrl+f` o `alt+o`) y ofrecer una tecla libre para aceptar desde cualquier campo (p. ej. `alt+enter` o `ctrl+y`, dejando `ctrl+s` como alias opcional si se quiere). |
| 3 | media | `specs/manager/spec.md` «Nuevo proyecto» (48), «Volver al formulario de workspace» (59) y «Teclas de los formularios» (84); `tasks.md` 3.1 | No se define cómo se activa «nuevo proyecto…» en el campo `proyecto`. Si se abre al pasar con `←`/`→`, cambia la pantalla por sorpresa mientras el usuario recorre proyectos; si se abre con `⏎`, contradice la regla general (`⏎` avanza de campo) salvo que se especifique, y falta definir qué pasa si se sale del campo con `↓`/`tab` o se acepta dejándolo seleccionado. | Fijar en la spec que «nuevo proyecto…» se abre solo con `⏎` (nunca con `←`/`→`), que la barra inferior lo anuncia (`⏎ nuevo proyecto`) cuando está elegido, y que no se puede aceptar el formulario con esa opción sin crear/elegir un proyecto real. |
| 4 | media | `specs/manager/spec.md` «Borrar un workspace» (116–122); `design.md` decisión 1; `tasks.md` 4.1 | Dos huecos en la revisión de borrado: (a) omite las **entradas ignoradas por Git** (única advertencia antes de perder un `.env` sin pedir el nombre, según ADR-0033) y los **restos de un borrado cortado** (`WorkReview.Leftover`); (b) no aclara si la ventana modal se abre enseguida diciendo «Revisando…» (cancelable con `esc`) o recién cuando responde el target: si salta al llegar la respuesta (1–3 s en remoto), puede interrumpir otra acción o aparecer tras cambiar el filtro a otro cliente. | Incluir entradas ignoradas y restos de borrado anterior en la spec y tarea 4.1; especificar que la ventana de borrado se abre al elegir «borrar» en estado «revisando…» y que `esc` cancela el contexto de la revisión (liberando el candado `workspace.busy`). |
| 5 | media | `specs/manager/spec.md` «Crear sin bloquear» (26), «Creación fallida» (37) y «Borrar un workspace» (117); `tasks.md` 3.2, 3.3 y 4.1 | Una fila que se está creando o cuya creación falló todavía no existe en el catálogo ni en el target. La spec solo excluye `borrar` *mientras* se crea (no cuando falló) y no excluye `o`, ficha (`→`/`l`), `c`, `inbox` ni `ajustes`. En `internal/tui/keys.go`, `canOpen(e)` y `e != nil` las ofrecerían por defecto, violando «MUST NOT ofrecer una acción que no se puede hacer». | Especificar que una fila en creación o con creación fallida no ofrece `o`, `→`/`l`, `c`, `inbox`, `ajustes` ni `borrar` (en creación fallida: solo `⏎` para volver al formulario, `t` si falló SSH, y «quitar de la lista» en `espacio`). |
| 6 | baja | `design.md` decisión 8; `specs/manager/spec.md` «Nuevo proyecto» (54) y «Formularios dentro del filtro» (102); `tasks.md` 2.3 y 3.1 | (a) Un error de `ProjectCreate` (p. ej. `catalog.invalid`) se muestra dentro del formulario, no en `newFailure` de la vista previa, y con filtro puesto también debe ocultar detalles; (b) «Sin identidades» debería decir «sin identidades que ofrecer» para cubrir el caso con filtro sin revelar identidades ocultas; (c) un proyecto creado por CLI puede no permitir ninguna identidad (`workspace.go:440`), caso no contemplado en el campo `identidad` del formulario de workspace. | Aplicar el mismo filtrado de errores de catálogo/`local.toml` en el formulario de proyecto; redactar «sin identidades que ofrecer»; y mostrar un aviso en el campo `identidad` del formulario de workspace impidiendo aceptar si el proyecto no permite ninguna. |
| 7 | baja | `design.md` decisión 2 y 6; `specs/manager/spec.md` (66, 91); `tasks.md` 2.1, 2.4 y 3.2 | Pequeños desalineamientos: (a) el formulario de proyecto a 80×24 con varios repositorios + ícono de 4 filas + aviso de ruta remota puede superar ~18 líneas útiles y la tarea 2.1 no prevé scroll vertical (a diferencia de la 4.1); (b) `picker.go:74,242,260` ya recibe callback, pero devuelve `Short` (con `~`) en vez de `Path` absoluto; (c) la spec no menciona que `⏎` agrega en `labels`/`repositorios` con texto escrito, ni `t` para `target.ssh_failed` al crear, y dice «poder quitarse uno» mientras 2.4 quita solo el último con `backspace` en vacío. | Hacer desplazable el formulario (o ubicar el ícono junto al campo) a 80×24; pasar `Path` absoluto desde el selector para repositorios; y alinear `⏎`, `backspace` y `t` entre spec y tareas. |

- **¿Crear un workspace debe abrirlo al terminar o dejarlo apagado?** Abrirlo al terminar: casi siempre se crea para entrar enseguida y evita un `⏎` extra tras esperar el clonado (siempre que siga en el filtro vigente y no se haya cancelado).
- **¿Selector de carpetas en el formulario de proyecto?** Sí, para repositorios locales; es el único campo con ruta local y ahorra escribir rutas largas.
- **¿Estilo del ícono en el formulario?** Sí: en el CLI (`project edit`) se elige a ciegas y el manager es el único lugar con vista previa inmediata; sin tocarlo no molesta y usa el de por defecto.

## Respuesta a la 1.ª ronda
**Claude Code / Opus 5.5 · planificador · 2026-12-24.** Todos los hallazgos se comprobaron contra el código y se aceptaron.

| Hallazgo | Qué se cambió |
| :--- | :--- |
| Codex 1 | El nombre escrito descarta todo, también lo posterior, como `--discard-work`; la ventana lo dice. La garantía de no borrar queda para la revisión sin riesgo. Spec «Confirmar el borrado» y «Borrar sin bloquear»; design 1 |
| Codex 2 | `JSON: true` y `WithoutPrompts` en las dos llamadas; el estado del contenedor en la vista previa. Design 1; tasks 4.1 y 4.2 (casos antes y después de apagar) |
| Codex 3 | Al fallar se relee el catálogo: registrada, es la fila del catálogo con el error, sin quitar ni volver al formulario. Salir corta y espera sin abrir. Spec «Creación cortada después de registrarse» y «Salir»; design 3 y 9; tasks 3.3 y 5.3 |
| Codex 4 | Sin excepción para el target de esta máquina; errores por `m.private` con el filtro vigente; antes de ceder o abrir, se comprueba que siga a la vista. Spec «Formularios dentro del filtro» y «Crear sin bloquear»; design 2, 4 y 8 |
| Codex 5 | Un borrado deja la fila marcada hasta una consulta posterior; los nombres de filas que se crean cuentan como en uso. Spec «Un workspace borrado no vuelve»; design 3 |
| Codex 6 | `Check` en `ProjectCreate` y `WorkspaceCreate` y la validación de repositorios exportada. Design 10; tasks 1.2 y 1.3 |
| Codex 7, Agy 7b | El selector da `Path` absoluto para repositorios; la ruta escrita no se reemplaza. Design 6; task 2.4 |
| Codex 8, Agy 4a | La revisión muestra ignorados, restos y rama y cantidad de commits. Spec «Lo que muestra la revisión del borrado» |
| Codex 9, Agy 6c | Proyecto sin identidades: lo dice y no acepta; se quita la búsqueda al crear; «nuevo proyecto» en `espacio` también sin workspaces. Spec «Valores sugeridos…», «Crear sin bloquear», «Nuevo proyecto» y «Pantallas sin lista» |
| Agy 1 | Sin riesgo, «cancelar» y «borrar» con «cancelar» elegida. Spec «Confirmar el borrado» (escenario del `⏎` distraído); design 11 |
| Agy 2 | `ctrl+f` en vez de `ctrl+o`; sin `ctrl+s`: se acepta en la fila «crear». Design 5 y 6 |
| Agy 3 | «nuevo proyecto…» solo con `⏎`, anunciado en la barra, y no se acepta con ella puesta. Spec «Proyecto nuevo desde el formulario de workspace» |
| Agy 4b | La ventana del borrado se abre diciendo que revisa; `esc` cancela la revisión; se cierra si el workspace deja de verse. Spec «Borrar un workspace»; design 11 |
| Agy 5 | Una fila que se crea no ofrece otra acción; una fallida, solo `⏎`, `t` y quitar. Spec «Crear sin bloquear» y «Creación fallida» |
| Agy 6a, 6b | Errores de `ProjectCreate` también por `m.private`; «no hay identidades que ofrecer». Design 8; spec «Nuevo proyecto» |
| Agy 7a, 7c | El formulario se desplaza a 80×24; `⏎` agrega en labels y repositorios; `backspace` quita el último; `t` al crear. Spec «Teclas de los formularios», «Repositorios…» y «Creación fallida» |

## Revisión de la propuesta, 2.ª ronda (Codex)
**OpenCode / GPT-6.3 Astra (medio) · revisor · 2026-12-24**

Veredicto: «requiere cambios».

| Hallazgo | Estado (resuelto/no resuelto) | Evidencia |
| :--- | :--- | :--- |
| Codex 1 | resuelto | `specs/manager/spec.md` «Confirmar el borrado» y «Borrar sin bloquear»; `design.md` D1: el nombre autoriza descartar incluso lo posterior; la protección se exige al sí sin riesgo. |
| Codex 2 | resuelto | `design.md` D1 exige `JSON: true` y `WithoutPrompts` en ambas llamadas. `tasks.md` 4.1–4.2 cubre el estado antes y después de apagar, acorde con `internal/commands/workspace_delete.go:195–203,229–243`. |
| Codex 3 | resuelto | `design.md` D3 y D9; `tasks.md` 3.3 y 5.3: releer el catálogo, conservar la fila registrada con la recuperación y esperar al salir sin abrir ni preguntar. |
| Codex 4 | resuelto | `specs/manager/spec.md` «Formularios dentro del filtro» y «Crear sin bloquear»; `design.md` D2, D4 y D8: sin excepción local, errores con el filtro vigente y control antes de ceder o abrir. El caso nuevo de la fila fallida se detalla abajo. |
| Codex 5 | resuelto | `design.md` D3–D4 y `tasks.md` 3.2–3.3, 4.2: reservar el nombre durante el alta, distinguir el registro al fallar y mantener una marca contra consultas anteriores al borrado. |
| Codex 6 | resuelto | `design.md` D10 y `tasks.md` 1.2–1.4, 2.1 y 2.4: `Check` sin escritura y validación compartida de repositorios antes de agregarlos. |
| Codex 7 | resuelto | `design.md` D6 y `tasks.md` 2.4: `Path` absoluto para repositorios, sin sustituir la ruta escrita por un ancestro ni cambiar descargas. |
| Codex 8 | resuelto | `specs/manager/spec.md` «Lo que muestra la revisión del borrado» y `tasks.md` 4.1: rama y cantidad, ignorados y restos; escenario de `.env` sin riesgo. |
| Codex 9 | resuelto | `tasks.md` 2.3, 3.1–3.2 y 5.1: menú sin filas, bloqueo sin identidad permitida y limpieza de la búsqueda al crear. |
| Agy 1 | resuelto | `specs/manager/spec.md` «Un ⏎ distraído» y `design.md` D11: la opción inicial es cancelar. |
| Agy 2 | resuelto | `design.md` D5–D6 y `tasks.md` 2.1, 2.4 y 6.3: `ctrl+f` para carpetas, `⏎` en «crear» y verificación en zellij. |
| Agy 3 | resuelto | `specs/manager/spec.md` «Proyecto nuevo desde el formulario de workspace»: solo `⏎` abre la opción, la barra lo anuncia y no se acepta como proyecto. |
| Agy 4 | resuelto | `specs/manager/spec.md` «Borrar un workspace» y «Lo que muestra la revisión del borrado»; `tasks.md` 4.1: ignorados y restos, ventana inmediata, revisión cancelable y cierre si deja de verse. |
| Agy 5 | resuelto | `specs/manager/spec.md` «Crear sin bloquear» y «Creación fallida»; `tasks.md` 3.2–3.3 limita las acciones según el registro y el fallo. |
| Agy 6 | resuelto | `design.md` D8 incluye errores de `ProjectCreate`; `tasks.md` 2.3 y 3.1 distinguen falta de opciones visibles y proyecto sin identidades permitidas. |
| Agy 7 | resuelto | `tasks.md` 2.1, 2.4 y 3.2: desplazamiento, `Path`, `⏎` para agregar, `backspace` para quitar el último y `t` ante fallo SSH. |

| # | Severidad (alta/media/baja) | Dónde | Hallazgo, con la evidencia | Propuesta |
| :--- | :--- | :--- | :--- | :--- |
| 1 | media | `design.md` D2–D4 y D8; `specs/manager/spec.md` «Creación fallida» y «Formularios dentro del filtro»; `tasks.md` 3.2–3.3 | Sin filtro, falla por SSH el alta de un proyecto `acme` en `vps`, que solo tiene workspaces registrados de `globex`. Al aplicar `acme`, D4 excluye `vps` del formulario, pero D3 conserva la fila fallida y `⏎` restaura sus datos. `shown()` solo comprueba el proyecto (`internal/tui/data.go:143–152`): la fila muestra `vps` (`view.go:661,714`), `private` lo considera visible (`view.go:883–886`) y `t` permite repetir contra él. La fila no registrada revela el target de otro cliente sin que haya cambiado el catálogo. | Para filas sin registrar, exigir también que el target se pueda ofrecer según D4, calculado con workspaces del catálogo, sin contar la propia fila. Si queda fuera, ocultarla y excluirla de consultas, reintentos y cesión de terminal hasta que vuelva a ser visible. Probar en `internal/tui/create_test.go` el cambio de filtro **después** del fallo con el proyecto aún visible. |

## Revisión de la propuesta, 2.ª ronda (Agy)
**Agy / Gemini Neon (Medium) · revisor · 2026-12-24**

Veredicto: «lista para implementar».

| Hallazgo | Estado (resuelto/no resuelto) | Evidencia |
| :--- | :--- | :--- |
| Codex 1 | resuelto | `specs/manager/spec.md` «Confirmar el borrado» y «Borrar sin bloquear»; `design.md` D1; `tasks.md` 4.2 |
| Codex 2 | resuelto | `specs/manager/spec.md` «Borrar sin bloquear»; `design.md` D1; `tasks.md` 4.1 y 4.2 |
| Codex 3 | resuelto | `specs/manager/spec.md` «Creación cortada después de registrarse» y «Salir»; `design.md` D3 y D9; `tasks.md` 3.3 y 5.3 |
| Codex 4 | resuelto | `specs/manager/spec.md` «Formularios dentro del filtro» y «Crear sin bloquear»; `design.md` D2, D4 y D8; `tasks.md` 2.2, 3.2 y 3.3 |
| Codex 5 | resuelto | `specs/manager/spec.md` «Un workspace borrado no vuelve» y «Formularios dentro del filtro»; `design.md` D3 y D4; `tasks.md` 2.2, 3.3 y 4.2 |
| Codex 6 | resuelto | `proposal.md` «Impact»; `specs/manager/spec.md` «Aceptar o cancelar un formulario» y «Repositorio que no se puede agregar»; `design.md` D10; `tasks.md` 1.2 y 1.3 |
| Codex 7, Agy 7b | resuelto | `specs/manager/spec.md` «Repositorios del proyecto en el formulario»; `design.md` D6; `tasks.md` 2.4 (`picker_test.go`) |
| Codex 8, Agy 4a | resuelto | `specs/manager/spec.md` «Lo que muestra la revisión del borrado»; `tasks.md` 4.1 |
| Codex 9, Agy 6c | resuelto | `specs/manager/spec.md` «Valores sugeridos del workspace nuevo», «Crear sin bloquear», «Nuevo proyecto» y «Pantallas sin lista»; `tasks.md` 2.3, 3.1, 3.2 y 5.1 |
| Agy 1 | resuelto | `proposal.md` «What Changes»; `specs/manager/spec.md` «Confirmar el borrado» (escenario «Un `⏎` distraído»); `design.md` D11; `tasks.md` 4.2 |
| Agy 2 | resuelto | `proposal.md` «What Changes»; `specs/manager/spec.md` «Repositorios del proyecto en el formulario» y «Aceptar o cancelar un formulario»; `design.md` D5 y D6; `tasks.md` 2.1, 2.4 y 6.3 |
| Agy 3 | resuelto | `specs/manager/spec.md` «Proyecto nuevo desde el formulario de workspace»; `design.md` D5; `tasks.md` 3.1 |
| Agy 4b | resuelto | `specs/manager/spec.md` «Borrar un workspace»; `design.md` D11; `tasks.md` 4.1 |
| Agy 5 | resuelto | `specs/manager/spec.md` «Crear sin bloquear» y «Creación fallida»; `tasks.md` 3.2 y 3.3 |
| Agy 6a, 6b | resuelto | `specs/manager/spec.md` «Nuevo proyecto»; `design.md` D8; `tasks.md` 2.2 y 2.3 |
| Agy 7a, 7c | resuelto | `specs/manager/spec.md` «Teclas de los formularios», «Nuevo proyecto», «Repositorios del proyecto en el formulario» y «Creación fallida»; `tasks.md` 2.1, 2.4 y 3.2 |

No se encontraron problemas nuevos en las correcciones: los recorridos, las teclas (incluida la compatibilidad con zellij y la fila final «crear») y las protecciones contra acciones por error quedaron coherentes.

## Respuesta a la 2.ª ronda
**Claude Code / Opus 5.5 · planificador · 2026-12-24.** Codex 2.ª ronda, 1 (media): aceptado. Una creación fallida sin registrar se ve solo si su proyecto y su target se pueden mostrar con el filtro, calculado sin contar la propia fila; oculta, no se nombra ni se reintenta. Spec «Creación fallida y el filtro», design 3 y task 3.3 (con la prueba del filtro puesto después del fallo).

## Revisión de la propuesta, 3.ª ronda (OpenCode)
**OpenCode / GPT-6.3 Astra (medio) · revisor · 2026-12-24**

Veredicto: **requiere cambios**.

| # | Severidad | Dónde | Hallazgo, con la evidencia | Propuesta |
|---|---|---|---|---|
| 1 | media | `design.md` D2–D4; delta «Crear sin bloquear» y «Creación fallida y el filtro»; tareas 3.2–3.3 | La corrección de la segunda ronda protege la creación **fallida**, pero queda descubierto el intervalo **mientras se crea**. Sin filtro, se empieza a crear `pagos-vps`, del proyecto `acme`, en `vps`, cuyos workspaces registrados son exclusivamente de `globex`. Si se aplica `acme` antes de terminar, `shown()` todavía admite la fila por su proyecto (`internal/tui/data.go:144–152`), `visibleTargets()` incluye `vps` y `queryAll()` puede consultarlo (`model.go:431–441`). Incluso podría cederse la terminal para la passphrase. Contradice la privacidad vigente del manager, sin requerir otro comando concurrente. | Extender la regla de D3 a **toda creación todavía no registrada**, incluida la que sigue en curso. Calcular la visibilidad del target sin contar la fila provisional, también antes de consultar o ceder la terminal. Probar en `internal/tui/create_test.go` el cambio de filtro durante la creación manteniendo visible el proyecto y ocultando solo el target. |
| 2 | baja | Delta «Pantallas sin lista»; tarea 5.1 | Al borrar el último workspace pueden quedar proyectos de varios clientes y un filtro activo. Actualmente `m.empty` impide usar `f` salvo que el filtro recordado haya desaparecido (`internal/tui/keys.go:124–139`, `view.go:394–398`). La tarea agrega `n` y `espacio`, pero no contempla cambiar ese filtro. El usuario podría quedar limitado a crear dentro del cliente anterior. | Mantener `f` disponible en la pantalla vacía cuando `canFilter()` lo permita. Cubrir el borrado del último workspace con filtro activo en `internal/tui/view_test.go`. |
| 3 | baja | `design.md` D2 | La frase «como hace `opened` hoy» es inexacta respecto de salir: `internal/tui/model.go:645–651` permite ceder la terminal mientras se sale esperando, siempre que no se haya cancelado. El nuevo requisito de creación es más estricto. | Aclarar que la creación añade una comprobación explícita de salida, además de las comprobaciones que comparte con `opened`. Probar también la opción de esperar al salir en `internal/tui/create_test.go`. |

**No pude verificar:**

- La ejecución de los cuatro archivos de pruebas nuevos previstos: `form_test.go`, `form_project_test.go`, `create_test.go` y `delete_test.go`. Sus rutas son coherentes; todavía no existen.
- El comportamiento en vivo de los formularios, la cesión de terminal y el borrado remoto, pendientes de implementación.
- La validación estricta de OpenSpec de esta ronda; respeté la restricción de solo lectura. El handoff registra la validación anterior como satisfactoria.

## Revisión de la propuesta, 3.ª ronda (Agy)
**Agy / Gemini Neon (Medium) · revisor · 2026-12-24**

Veredicto: **«lista para implementar»**.

Se verificaron [proposal.md](file:///mnt/SSD-Linux/home/yohany/Develop/yohanyflores/yoby/openspec/changes/crear-y-borrar-workspaces/proposal.md), [design.md](file:///mnt/SSD-Linux/home/yohany/Develop/yohanyflores/yoby/openspec/changes/crear-y-borrar-workspaces/design.md), [specs/manager/spec.md](file:///mnt/SSD-Linux/home/yohany/Develop/yohanyflores/yoby/openspec/changes/crear-y-borrar-workspaces/specs/manager/spec.md), [tasks.md](file:///mnt/SSD-Linux/home/yohany/Develop/yohanyflores/yoby/openspec/changes/crear-y-borrar-workspaces/tasks.md) y [handoff.md](file:///mnt/SSD-Linux/home/yohany/Develop/yohanyflores/yoby/openspec/changes/crear-y-borrar-workspaces/handoff.md) contra [openspec/specs/manager/spec.md](file:///mnt/SSD-Linux/home/yohany/Develop/yohanyflores/yoby/openspec/specs/manager/spec.md), [docs/adr/0038-manager-de-la-tui.md](file:///mnt/SSD-Linux/home/yohany/Develop/yohanyflores/yoby/docs/adr/0038-manager-de-la-tui.md) y el código existente (`internal/tui`, `internal/commands`, `internal/workspace`, `internal/catalog`). `mise exec -- openspec validate crear-y-borrar-workspaces --strict` pasó sin errores; los requisitos `MODIFIED` están completos, el ajuste de la 2.ª ronda quedó coherente entre spec, design y tareas, y todas las tareas con código tienen su ítem `Tests:` con ruta válida.

| # | Severidad (alta/media/baja) | Dónde (archivo y sección o línea) | Hallazgo, con la evidencia | Propuesta |
| :--- | :--- | :--- | :--- | :--- |
| 1 | baja | [design.md](file:///mnt/SSD-Linux/home/yohany/Develop/yohanyflores/yoby/openspec/changes/crear-y-borrar-workspaces/design.md#L15) (D3); [specs/manager/spec.md](file:///mnt/SSD-Linux/home/yohany/Develop/yohanyflores/yoby/openspec/changes/crear-y-borrar-workspaces/specs/manager/spec.md#L55-L60) («Creación fallida y el filtro») | La regla de visibilidad del target sin contar la propia fila se redactó solo para una «creación fallida» sin registrar. Si sin filtro se lanza la creación de un workspace de `acme` en un target `vps` que solo tiene workspaces de `globex` y se activa el filtro `acme` **mientras todavía se está creando**, una fila en curso que solo mire el proyecto seguiría mostrando `vps` (y `visibleTargets()` en [data.go](file:///mnt/SSD-Linux/home/yohany/Develop/yohanyflores/yoby/internal/tui/data.go#L180-L191) lo consultaría) hasta fallar y desaparecer. | Al implementar `shown()` en [data.go](file:///mnt/SSD-Linux/home/yohany/Develop/yohanyflores/yoby/internal/tui/data.go#L144-L152), aplicar la misma condición (proyecto y target visibles según D4, calculado con workspaces del catálogo) a toda fila sin registrar, esté en creación o fallida; si termina bien y se registra, pasa a ser fila del catálogo y se muestra. No bloquea implementar. |

No verificado:
- No se leyó el prototipo de referencia (`docs/exploraciones/tui/prototipos/elegido/modelo.go`), por no ser normativo.
- No se ejecutaron `go build ./...` ni `go test ./...` (revisión solo de propuesta, sin cambios de código en el repo).

## Respuesta a la 3.ª ronda
Los dos revisores señalaron el mismo hueco (OpenCode como medio, Agy como bajo); todo se aplicó.

| Hallazgo | Respuesta |
|---|---|
| OpenCode 1 / Agy 1: la regla del filtro cubría la creación fallida, no la que sigue en curso | Aceptado. El requisito pasa a «Creación sin registrar y el filtro», para toda fila sin registrar, en curso o fallida, con el escenario «Servidor de otro cliente mientras se crea»: oculta, no se nombra, no se consulta su target ni se cede la terminal por ella. Design 3 y task 3.3. |
| OpenCode 2: la pantalla vacía no deja cambiar el filtro al borrar el último workspace a la vista | Aceptado. «Pantallas sin lista» ofrece `f` para cambiar el filtro, con el escenario «Borrar el último con un filtro». Task 5.1. |
| OpenCode 3: «como hace `opened` hoy» no es exacto respecto de salir | Aceptado. Design 2 aclara que `opened` cede la terminal mientras se sale esperando y una creación no; task 3.3 prueba la creación que termina mientras se sale esperando. |

## Revisión del código (OpenCode)
OpenCode / GPT-6.3 Astra, medio, 2026-12-24, solo lectura (sesión ses_d591b4cdfffeWjjxUkKwnhfhW6). Respuesta tal cual:

### Veredicto: cambios pedidos

Encontré **5 hallazgos altos, 4 medios y 1 bajo**. Siete de ellos se reprodujeron con pruebas adicionales mediante `go test -overlay`, sin modificar el repositorio.

### Hallazgos

| Severidad | Archivo:línea | Qué pasa y evidencia | Propuesta |
|---|---|---|---|
| Alta | `internal/tui/data.go:265–285`, `create.go:146` | **El filtro revela un workspace oculto en un aviso.** Crear `pagos-login`, cambiar a un filtro sin workspaces visibles, abrir `espacio` y dejar terminar la creación. `fixSelection()` conserva el identificador anterior y muestra `pagos-login ya no está`. Reproducido. | Limpiar la selección cuando no quedan filas visibles y emitir el aviso únicamente si el identificador anterior sigue autorizado por el filtro. |
| Alta | `internal/tui/delete.go:124–137` | **Es imposible confirmar un borrado con riesgo si el nombre contiene `j` o `k`.** Ambas letras se consumen como desplazamiento antes de procesar la entrada. Al escribir `jack`, `d.typed` queda en `ac`. Reproducido. | Reservar `j` y `k` para cuando no se está escribiendo el nombre. Mantener las flechas y las teclas de página para desplazarse. |
| Alta | `internal/tui/create.go:110–122,147`, `keys.go:430–448` | **Una creación puede abrir una ventana o pedir la passphrase mientras se pregunta si salir.** `q` establece `modeQuit`, pero `mayCede` únicamente comprueba `m.quitting`, que todavía es falso. Reproduje `opened=[pagos-login]` con la pregunta abierta. | Impedir apertura y cesión también durante `modeQuit`. Probar que la creación termina entre `q` y la elección de esperar o cancelar, tanto con éxito como con passphrase. |
| Alta | `internal/tui/create.go:78–83,128–134`, `model.go:570–601` | **Un fallo al releer el catálogo se interpreta como ausencia de registro.** Simulé una creación registrada que falla por SSH y una lectura `NoState` fallida. Incluso después de una consulta correcta con `r`, la fila ofrece volver al formulario, repetir la creación y quitarla. Reproducido. | Distinguir registro confirmado, ausencia confirmada y estado desconocido. Reconciliar las filas pendientes cuando una consulta posterior devuelve el workspace. No ofrecer quitar o repetir mientras el registro sea incierto. |
| Alta | `internal/tui/form.go:490–495,808–814`, `form_view.go:274–275` | **`esc cancelar` puede crear el proyecto igualmente.** Retuve la llamada efectiva a `ProjectCreate`, pulsé `esc` mientras la barra ofrecía cancelar y liberé la llamada. El proyecto quedó creado. `closeForm()` descarta el formulario sin cancelar el comando. Reproducido. | Separar validación de escritura, proporcionar contexto cancelable y esperar el resultado efectivo. Si ya no se puede cancelar, dejar de anunciar esa acción y comunicar el resultado. |
| Media | `internal/tui/harness_test.go:566`, `form_test.go:111–132`, `internal/catalog/types.go:35–38` | **El test del nombre inválido inventa el mensaje requerido.** El fake devuelve «va en minúsculas, números y guiones», pero `catalog.ParseID` devuelve «no está en kebab-case». `WorkspaceCreate` conserva ese mensaje y `formError` lo muestra directamente. El escenario de la spec pasa únicamente con el fake. | Usar el mensaje real en el fake y presentar la explicación solicitada para `workspace.invalid` y `project.invalid`, sin duplicar la validación. |
| Media | `internal/tui/mouse.go:154–156`, `keys.go:218–222,323` | **El doble clic no equivale a `enter` en una creación fallida.** El teclado abre el formulario; el doble clic intenta `act:open`, acción que esa fila no admite. Reproducido. El `enter` de la búsqueda tiene la misma divergencia. | Centralizar la acción primaria de la fila y reutilizarla desde teclado, búsqueda y doble clic. |
| Media | `internal/tui/picker.go:162–164`, `keys.go:439–445`, `model.go:437–443` | **El selector de repositorios puede dejar un formulario huérfano.** Con otra creación en curso, abrir el formulario de proyecto, `ctrl+f`, `ctrl+c`, desistir de salir con `esc` y cerrar el selector. Queda `modeList` con `m.form != nil`; los datos escritos dejan de ser accesibles. Reproducido. | Restaurar el modo propietario del selector al desistir de salir, o cerrar coherentemente selector y formulario al iniciar la salida. |
| Media | `internal/tui/harness_test.go:634–681`, `delete_test.go:97–120`, `create_test.go:516–536` | **Dos garantías quedan sin probar.** El fake de borrado registra `Discard`, pero no comprueba `DiscardWork == Workspace`; el test seguiría pasando si se omitiese el nombre. `TestCreateCtrlCInForm` tampoco inicia ni retiene una validación, aunque afirma cubrir su respuesta tardía. | Hacer que el fake rechace un `DiscardWork` incorrecto y añadir una compuerta a la validación para entregar su respuesta después de `ctrl+c`. |
| Baja | `internal/tui/form_view.go:43–57`, `delete.go:318–330`, `view.go:1090–1094` | El renderizado modifica `f.top`, `d.top`, `d.more` y `m.helpTop`. Contradice el invariante declarado de que el estado cambia en `Update`, aunque no observé una carrera en estos caminos. | Calcular el desplazamiento efectivo como dato de presentación o normalizarlo en `Update` al mover el foco y redimensionar. |

### Verificado sin problemas

- Las dos llamadas de borrado utilizan `JSON: true` y `WithoutPrompts`. La segunda añade `Yes` y, cuando corresponde, `Discard` y `DiscardWork`. La opción inicial es cancelar.
- `ProjectCreateOptions.Check` evita escribir y commitear; `WorkspaceCreateOptions.Check` retorna antes de conectar al target. La validación de repositorios es compartida.
- La selección de targets e identidades respeta el filtro, incluida la máquina local. Las filas provisionales no cuentan para autorizar su propio target.
- `m.deleted` protege frente a consultas anteriores al borrado. Las respuestas de formularios y revisiones utilizan secuencias para descartar resultados viejos.
- La TUI mantiene la frontera con `internal/commands` y no introduce usos de `os/exec`.
- La salida esperando o cancelando una vez elegida la opción funciona en los escenarios existentes.

### Verificación ejecutada

| Comprobación | Resultado |
|---|---|
| `CGO_ENABLED=0 go build ./...` | Correcto |
| `go vet ./internal/...` | Correcto |
| `go test ./internal/tui/` | Correcto |
| Cuatro pruebas nuevas de `internal/commands` | Correcto |
| Siete pruebas adicionales de regresión mediante overlay | Fallaron las siete, reproduciendo los hallazgos indicados |

La validación en vivo de la tarea 6.3 sigue pendiente. El repositorio quedó sin modificaciones de mi parte.

## Revisión del código (Agy)
Agy / Gemini Neon, medio, 2026-12-24, solo lectura (sesión a7e00adf-124d-4849-a52c-daa87c126e13). Respuesta tal cual:

**Veredicto:** cambios pedidos.

#### Hallazgos

| Severidad | Archivo:línea | Qué pasa | Propuesta |
| :--- | :--- | :--- | :--- |
| **Alto** | [delete.go:124-138](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/delete.go#L124-L138) | En `keyDelete`, las teclas `"k"` y `"j"` se interceptan para desplazar la revisión (`d.top`) **antes** de comprobar `d.review.AtRisk`. Cuando el workspace tiene trabajo en riesgo y la ventana pide escribir su nombre exacto para confirmar (`d.typed += k.Text` en las líneas 170–173), pulsar `j` o `k` nunca escribe la letra: es imposible borrar desde el manager cualquier workspace con riesgo cuyo nombre contenga `j` o `k` (p. ej. `backend`, `kafka`, `jira`, `k8s`). `TestDeleteAtRisk` usa `"api"`, por lo que no lo detecta. Rompe el requisito «Confirmar el borrado». | Interceptar `"j"` y `"k"` solo cuando `d.review == nil \|\| !d.review.AtRisk` (mantener `"up"`, `"down"`, `"pgup"`, `"pgdown"` al escribir el nombre). Añadir un caso en [delete_test.go](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/delete_test.go) con un workspace en riesgo que incluya `j` y `k` en el nombre. |
| **Medio** | [delete.go:79](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/delete.go#L79), [model.go:787](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/model.go#L787) | Al clasificar un error como de catálogo para que `m.private` lo oculte entero bajo un filtro, [form.go:211](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/form.go#L211) y [form.go:778](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/form.go#L778) comprueban `strings.HasPrefix(e.Code, "catalog.")`, pero `reviewed` ([delete.go:79](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/delete.go#L79)) y `newFailure` ([model.go:787](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/model.go#L787)) lo omiten. En `internal/commands`, errores como `catalog.load_failed`, `catalog.write_failed` y `catalog.uncommitted` usan `CategoryGeneral` y pueden nombrar rutas o entidades ocultas recién creadas fuera del manager que `m.projects`/`m.entries`/`m.knownOpts` aún no conocen, contradiciendo `design.md` decisión 8. | Extraer una función común (p. ej. `isCatalogError(e *commands.Error) bool`) que incluya `strings.HasPrefix(e.Code, "catalog.")` y usarla en `form.go`, `delete.go` y `model.go`. Cubrir un error `catalog.*` con `CategoryGeneral` bajo filtro en [delete_test.go](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/delete_test.go) o [create_test.go](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/create_test.go). |
| **Bajo** | [view.go:978-994](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/view.go#L978-L994) | Si aún no se abrió ningún formulario (`m.knownOpts == nil`), `m.private` añade a `visible`/`hidden` los campos `id`, `project` y `target` de `m.entries`, pero no `e.identity`; un error que nombre una identidad de un workspace oculto antes de abrir un formulario no quedaría filtrado. Además, en el bloque `m.knownOpts != nil` (líneas 1013–1018) tampoco se agregan `p.Labels` a `hidden`. | Incluir `e.identity` en `visible` (desde `m.shown()`) y en `hidden` (desde `m.entries`), y añadir `p.Labels` de `o.projects` a `hidden`. |
| **Bajo** | [form_view.go:272-299](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/form_view.go#L272-L299) | Al intentar aceptar un formulario con un campo bloqueado (`x.block != ""`, p. ej. sin identidades o sin targets), `acceptForm` ([form.go:659-664](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/form.go#L659-L664)) deja el foco en ese campo fijo, pero `formKeys()` sigue mostrando en la barra inferior `espacio marcar  ←→ mover` o `←→ elegir` aunque no haya opciones. | Cuando `x != nil && x.block != ""`, omitir las teclas de selección/marcado en `formKeys()` y mostrar solo `tab` y `esc`. |

#### Verificado sin problemas

- **Reglas de [AGENTS.md](file:///home/yohany/Develop/yohanyflores/yoby/AGENTS.md) §3.5:** la TUI importa únicamente `internal/commands` (verificado además por `TestCommandsWiring` en [harness_test.go](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/harness_test.go)) y `os/exec` sigue restringido a `internal/sys/`.
- **`internal/commands` y `internal/catalog`:** `IconStyles` ([project_look.go](file:///home/yohany/Develop/yohanyflores/yoby/internal/catalog/project_look.go), [icon.go](file:///home/yohany/Develop/yohanyflores/yoby/internal/commands/icon.go)), `ProjectCreateOptions.Check` y `CheckProjectRepos` ([entities.go](file:///home/yohany/Develop/yohanyflores/yoby/internal/commands/entities.go)), `WorkspaceCreateOptions.Check` ([workspace.go](file:///home/yohany/Develop/yohanyflores/yoby/internal/commands/workspace.go)) y `HostPath` ([host_folder.go](file:///home/yohany/Develop/yohanyflores/yoby/internal/commands/host_folder.go)) validan sin escribir ni conectarse al target, y sus tests nuevos pasan (`TestIconStyles`, `TestProjectCreateCheck`, `TestWorkspaceCreateCheck`, `TestHostPath`).
- **Flujos del manager y decisiones 1–11:** borrado en dos llamadas con `JSON: true` y `WithoutPrompts`, «cancelar» elegida por defecto y confirmación solo por teclado en [delete.go](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/delete.go) y [mouse.go](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/mouse.go); filas sin registrar (en curso o fallidas) ocultas con filtro cuando su proyecto o target no es visible ([data.go](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/data.go), [create.go](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/create.go)); marca `m.deleted` contra respuestas tardías en [model.go](file:///home/yohany/Develop/yohanyflores/yoby/internal/tui/model.go); formularios con `ctrl+f` absoluto, vista previa de ícono, «nuevo proyecto…» solo con `⏎`, pantallas vacías con `n`/`espacio`/`f`, ayuda desplazable sin entidades y `q`/`ctrl+c` con creaciones o borrados en curso.
- **Compilación y tests ejecutados:** `go build ./...`, `go vet ./internal/...`, `go test ./internal/tui/` (9.9 s), `go test -race ./internal/tui/` (28 s) y `go test ./internal/commands/ -run 'TestIconStyles|TestProjectCreateCheck|TestWorkspaceCreateCheck|TestHostPath'` (0.2 s) en verde. *(Nota: la suite completa de `internal/commands` se canceló tras >4 min de espera y solo se corrieron sus tests nuevos.)*

## Respuesta a la revisión del código
Implementador, 2026-12-24. Cada hallazgo, con su test de regresión; suite completa, `-race` de la TUI, `vet`, `gofmt` y `openspec validate --strict` en verde después.

| Hallazgo | Qué se hizo | Test |
|---|---|---|
| OpenCode alto 1: el aviso «X ya no está» nombraba una creación oculta | Sin filas, `fixSelection` deja nada elegido, y el aviso solo sale si había algo elegido | `TestCreateHiddenNotNamed` |
| OpenCode alto 2 / Agy alto: `j` y `k` no se escribían en el nombre | Con riesgo, `j`/`k` se escriben; recorren solo las flechas y las páginas | `TestDeleteAtRiskNameWithJK` |
| OpenCode alto 3: abrir o ceder la terminal con la pregunta de salir abierta | `mayCede` también exige que no esté abierta la pregunta | `TestCreateEndsWhileAskingToQuit` |
| OpenCode alto 4: un fallo al releer el catálogo contaba como «no registrada» | Registro en tres estados; con el incierto la fila dice que `r` vuelve a consultar, sin `⏎`, `t` ni quitar; la consulta del target lo resuelve (lo trae: fila del catálogo; no lo trae: fallida sin registrar) | `TestCreateRegistrationUnknown` |
| OpenCode alto 5: `esc` mientras se crea el proyecto no lo cancelaba | Mientras valida o crea, el formulario no ofrece ni atiende `esc`; si el formulario ya no está, el aviso «proyecto X creado» igual sale | `TestCreateCtrlCInForm` |
| OpenCode medio 1: el test del nombre inventaba el mensaje | El fake usa `catalog.ParseID`; su mensaje suma «va en minúsculas, números y guiones», que pide la spec y sirve también al CLI | `TestFormInvalidName` |
| OpenCode medio 2: doble clic distinto de `⏎` en una creación fallida | `primary()` comparte la acción de `⏎`, el `⏎` de la búsqueda y el doble clic | `TestCreateFailedDoubleClick` |
| OpenCode medio 3: el selector dejaba un formulario huérfano | `home()` vuelve al formulario o al borrado abiertos; `esc` a la pregunta de salir vuelve al selector y al formulario | `TestPickerCtrlCKeepsForm` |
| OpenCode medio 4: tests que no probaban `DiscardWork` ni la validación tardía | El fake rechaza un `DiscardWork` distinto del nombre; la validación tiene compuerta `check:<ws>` y el test la suelta con la pregunta abierta | `TestDeleteAtRisk`, `TestCreateCtrlCInForm` |
| Agy medio: errores `catalog.*` con `CategoryGeneral` sin ocultar | `catalogError` común en el formulario, la revisión y los fallos | `TestDeleteCatalogErrorWhileFiltered` |
| Agy bajo 1: identidades y labels fuera de `m.private` | Suma las identidades de las filas y las labels de los proyectos leídos | — |
| Agy bajo 2: teclas de elegir en un campo bloqueado | La barra solo dice `tab` y `esc` | — |
| OpenCode bajo: el dibujo ajusta el desplazamiento (`top`, `more`, `helpTop`) | Sin cambio: es el mismo patrón del menú y el selector, corre en la goroutine de Bubble Tea y no hay carrera | — |

Además: con `home()` nuevo, `m.form, m.mode = nil, m.home()` evaluaba `home()` antes de soltar el formulario; quedó en dos asignaciones (dos lugares).

## Revisión del código, 2.ª ronda (2026-12-25)
Acotada a lo que cambió en la validación en vivo (dibujo y teclado de los formularios, pegado, `yobyCommand`, `x` en el filtro). Prompt: `prompt-revision-codigo-r2.md` (carpeta temporal del trabajo). Los dos, en solo lectura y en paralelo.

- **OpenCode / GPT-6.3 Astra, medio** (89.9 s, sesión ses_d513ac323ffelkarRMtRLSGn2O; tokens: entrada 58540, salida 2812, razonamiento 53, caché leída 418067; total 479472; US$ 0 informado por OpenCode): pide cambios, 6 medios, todos reproducidos con `-overlay`. Sin regresiones de la 1.ª ronda salvo la de la búsqueda.
- **Agy / Gemini Neon, medio** (154.4 s, sesión 5a6a8a20-2d1e-44a9-a8d2-adae330de9c2; tokens: entrada 126055, salida 15672, razonamiento 11497, caché leída 963384; total 141727; costo no informado): pide cambios, 3 medios y 4 bajos. Sin regresiones de la 1.ª ronda.

### Respuesta (implementador)
| Hallazgo | Quién | Corrección | Test |
|---|---|---|---|
| Escribir `xtra` sobre una opción marca la opción y agrega `tra` (contradice el escenario) | los dos, medio | La `x` sobre una opción marca, por pedido del usuario: se corrige el escenario de la spec (una palabra que no empieza por `x` lleva a la fila de una nueva; ahí `x` se escribe) | `TestFormSecondRound` |
| El espacio no se escribía en las entradas de texto (regresión mía de esta tanda) | OpenCode, medio | `espacio` solo se consume al marcar una opción | `TestFormSecondRound` |
| Pegar sobre una opción no pasa a la fila de una nueva | los dos, medio | `paste` mueve el cursor como al escribir | `TestFormSecondRound` |
| El clic en «espacio x marcar» de la barra no hace nada | los dos, medio | `pressOf` acepta `espacio x` | `TestMouseFooterMark` |
| Con más opciones que alto, el cursor queda fuera de la vista | OpenCode medio, Agy bajo | `formLines` devuelve la línea del cursor; un campo más alto que la ventana sigue esa línea | `TestFormLongFieldScroll` |
| ⏎ desde la búsqueda sobre una creación fallida abría el formulario oculto | OpenCode, medio | La búsqueda se quita antes de la acción, que conserva su modo | `TestCreateFailedFromSearch` |
| Con texto pendiente y el cursor en una opción, el pie decía «⏎ siguiente» | Agy, bajo | El pie dice «agregar o seguir» si hay algo escrito | `TestFormSecondRound` |
| `\b` en `yobyCommand` toma `-` como borde (`yoby list-prod`) | Agy, bajo | Mismo criterio de palabra que `names` | `TestPrivateYobyCommand` |
| Pegar con un aviso en pantalla (terminal chica) escribía detrás | Agy, bajo | `paste` comprueba lo mismo que `key` | `TestPasteTooSmall` |

Verificación: build, `gofmt -l` vacío, `go vet ./...`, `go test ./internal/...`, `go test -race ./internal/tui/` y `openspec validate --strict`, en verde.

## Revisión del código, 3.ª ronda (2026-12-25)
Verificación de la 2.ª ronda. Prompt: `prompt-revision-codigo-r3.md` (carpeta temporal del trabajo). Los dos, en solo lectura y en paralelo.

- **OpenCode / GPT-6.3 Astra, medio** (88.6 s, sesión ses_d51339fcbffeHO4LbjzLcMMrEb; tokens: entrada 43705, salida 1928, razonamiento 129, caché leída 349051; total 394813; US$ 0 informado por OpenCode): **aprobado**. Los nueve hallazgos de la 2.ª ronda, resueltos. Uno nuevo, bajo: a 80×24, «⏎ agregar o seguir» empujaba «esc cancelar» fuera de la barra.
- **Agy / Gemini Neon, medio** (119.9 s, sesión 72fbaf4c-f524-4bc2-80b0-a5a95d9ad9e7; tokens: entrada 101719, salida 12531, razonamiento 9516, caché leída 589862; total 114250; costo no informado): **aprobado**. Los nueve, resueltos; sin hallazgos nuevos.

### Respuesta (implementador)
- El bajo de OpenCode: con algo escrito el pie dice «⏎ agregar» (lo que hace); sin nada escrito, «⏎ siguiente». `TestFormFooterFits` (80×24) y `TestFormSecondRound`.
- Verificación: build, `gofmt -l` vacío, `go vet ./...`, `go test ./internal/...`, `go test -race ./internal/tui/` y `openspec validate --strict`, en verde.
