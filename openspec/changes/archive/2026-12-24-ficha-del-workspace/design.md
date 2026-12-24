## Context

Lo vigente está en el [ADR-0038](../../../docs/adr/0038-manager-de-la-tui.md): Bubble Tea v2 sin Bubbles, `internal/tui` solo importa `internal/commands`, todo corre con `commands.WithoutPrompts` y ningún comando escribe en la terminal. Aquí van solo las decisiones de la implementación.

Hoy:
- `internal/tui` tiene la lista, la vista previa, el menú, el filtro, la búsqueda y las confirmaciones como modos de `model`. Las consultas corren aparte y responden con mensajes que llevan el workspace o el target y un `seq`. `m.private(...)` reemplaza un mensaje entero si nombra algo que el filtro oculta. `m.entries` tiene todos los workspaces del catálogo, también los ocultos.
- `q` decide con `busy()`, cuenta con `opening()` y cancela `e.action` (`keys.go`, `askQuit`/`keyQuit`); `esc` en esa pregunta vuelve a `modeList`.
- `Commands` (en `model.go`) es la tabla de casos de uso del manager, reemplazada por fakes en `harness_test.go`. El harness tiene `screen()`, y `keyMsg` todavía no traduce `left`/`right`.
- Los comandos ya existen: `AgentAccountList`, `AgentAccountUse` (con `New`), `AgentAccountSave`, `InboxList`, `InboxClean` y `WorkspaceSettings`. Pero:
  - `workspacesSharing` calcula los workspaces del mismo perfil y target y devuelve `nil` si no hay; solo `use` lo devuelve (`also_affected`), y después de cambiar.
  - `use --new` espera solo si `!opts.JSON && deps.interactive()`, y `interactive` mira stdin y **stderr** (`clipboard.InteractiveTerminal`). El manager mira stdin y stdout: con `yoby 2>log` el manager abre y `use --new` no esperaría. El avance va a `opts.Progress` como texto, y nombra los workspaces afectados. `loginHints` no se exporta.
  - `inbox clean` vuelve a listar y elegir dentro del candado; la identidad de cada archivo protege solo esa segunda elección. Con un error parcial devuelve el resultado **y** `inbox.clean_failed`.
  - `InboxFile.Name` es el nombre crudo; el escape lo hace `interaction.DisplayPath` en `Text()`.
  - `internal/tui` no puede importar `internal/config`, donde están los lugares de `view` (`OpenFloating`…).

El prototipo de referencia es `docs/exploraciones/tui/prototipos/elegido` (capturas `elegido-ficha.png`, `elegido-cuentas.png` y `elegido-inbox.png`).

## Goals / Non-Goals

**Goals:** una ficha a la que las entregas siguientes le suman pestañas sin rehacerla; ninguna salida de texto de un comando llega a la pantalla; ninguna acción hace algo distinto de lo que se vio y confirmó.

**Non-Goals:** guardar en caché lo consultado entre visitas; el modo administrar; la pestaña `repos`.

## Decisions

1. **La ficha es un modo más de `model`** (`modeFicha`), con su estado en `m.ficha`: workspace, pestaña, fila elegida, desplazamiento, un número de **visita** y lo consultado de cada pestaña. Las pestañas son una lista fija en un solo lugar (`cuentas`, `inbox`, `ajustes`), para sumar las que vienen. Archivos nuevos: `internal/tui/ficha.go` (estado, teclas y mensajes) y `internal/tui/ficha_view.go` (dibujo).
   - Al entrar se fija `m.chosen = true`, para que una ronda de estados no mueva la selección. Un clic en otra fila de la lista cierra la ficha y elige esa fila.
   - **Cierre:** después de cada `fixSelection`, si `m.selectedEntry()` es `nil` o no es el workspace de la ficha, la ficha se cierra y su visita se invalida. Hace falta mirar las dos cosas: sin filas, `fixSelection` no cambia `m.selected`.
   - **Volver al modo de antes:** `?`, la pregunta de salir, `f` (filtro) y `espacio` (menú) vuelven al modo desde el que se abrieron, guardado en un campo nuevo, y no siempre a `modeList` como hoy (`keyFilter`, `keyMenu`, `keyQuit`). Si mientras tanto la ficha se cerró, vuelven a la lista. Elegir otro workspace desde el menú («ir a …») cierra la ficha.
   - **Barra de abajo de la lista:** `→ ficha` entra después de `⏎` y `espacio`, antes que `r`; `c` solo si cabe, y siempre en el menú y en la ayuda.
   - Alternativa descartada: la ficha como `tea.Model` aparte. Duplicaba el manejo de mensajes, del filtro y de lo elegido.
2. **`c` abre la ficha en `cuentas`**, en vez de la ventana flotante del prototipo: un solo lugar para las cuentas. No se ofrece si el último estado del target fue un error (como en el prototipo); `→` abre la ficha igual, porque `ajustes` no necesita el target.
3. **Consultas por visita y pestaña, sin caché.** Mostrar `cuentas` o `inbox` lanza su consulta en segundo plano con `WithoutPrompts`. La respuesta lleva workspace, visita, pestaña y `seq`, y se descarta si no coinciden con lo que está a la vista; así, reabrir la ficha del mismo workspace no muestra una respuesta vieja. `ajustes` también corre aparte, aunque solo lee archivos. `r` repite la consulta de la pestaña. Después de cada acción se vuelve a consultar.
   - **`t`:** si la consulta falla con el código que hoy hace ofrecer `t` en la lista (`canRetryInTerminal`), la pestaña lo ofrece. `t` repite **la misma lectura** sin la marca y con la terminal cedida, con el mecanismo de `ceding` que ya existe. Nunca repite una acción.
4. **`Commands` suma** `AccountList`, `AccountUse`, `AccountSave`, `InboxList`, `InboxClean` y `Settings`, con las firmas de `internal/commands`, y `DefaultCommands` los conecta.
5. **Agregar una cuenta: el manager pide la espera y recibe un evento.**
   - `AgentAccountOptions` suma `WaitLogin bool`: con él, `use --new` espera aunque `deps.interactive()` diga que no. El CLI no lo usa y conserva su detección.
   - Suma también `SignedOut func(AgentAccountResult)`: el comando la llama después de `DecideSignOut` y antes de esperar, con `Previous` y `AlsoAffected` reales (`Previous` puede estar vacío). Recién entonces el manager dice cómo iniciar la sesión, con `commands.AgentLoginHint(agente)` (hoy `loginHints`, exportado). Si el comando falla antes (nombre en uso, sesión sin guardar), nunca se pidió iniciar sesión.
   - Antes de aceptar `+`, el manager muestra el alcance previsto con `shared_with` de la lista: «claude quedará sin sesión aquí y en …». Es una previsión; lo que pasó lo dice el evento.
   - `Progress` queda en `nil`: el manager no muestra el texto del avance.
   - **Una espera por workspace:** mientras `m.waits[ws]` existe, `cuentas` de ese workspace no ofrece `⏎`, `+` ni `s`, para ningún agente; así nunca se pisa el `cancel` de una espera.
   - **La espera es del modelo, no de la ficha:** `m.waits[workspace]` con su `cancel`, hijo de `m.ctx`, hasta que llega su resultado. Cuenta en `busy()` y en la pregunta de `q`, y `keyQuit` con «cancelar» también la cancela. Salir de la ficha no la cancela; al volver a la ficha de ese workspace, `cuentas` la muestra. En `cuentas`, con una espera en curso, `esc` la cancela (y no sale de la ficha; para salir, `←`). La barra lo dice.
   - El resultado de cancelar (`agent.account_failed` con `ctx.Err()`) se muestra con texto del manager: «se dejó de esperar» y, si había anterior, «`⏎` sobre `personal` la vuelve a activar». Si quedó una sesión sin guardar (el usuario inició sesión justo al cancelar), la lista lo dirá y ofrecerá `s`.
   - Alternativa descartada: `JSON: true` (no espera) y pedir `s` después. Deja al agente sin sesión hasta volver al manager, y es un paso más que el prototipo no tiene.
   - **`s` no renombra:** `AgentAccountOptions.OnlyUnsaved bool`. Con él, `save` decide bajo el candado de siempre: si la sesión ya es de una cuenta guardada, no la renombra y devuelve `unchanged` con el nombre que tiene. El manager vuelve a consultar y la muestra activa.
6. **`shared_with` en `AgentAccountListResult`**, siempre una lista (`[]` si `workspacesSharing` da `nil`). El texto agrega «Un cambio de cuenta vale también en: docs, web.» solo si hay alguno.
7. **Qué se muestra (privacidad).**
   - El manager nunca muestra el `Text()` de un resultado ni el avance de un comando: arma sus textos con los campos.
   - De `shared_with` y `also_affected`, sin filtro nombra todos; con filtro, solo los que deja a la vista (de `m.entries`, con proyecto que pasa `inFilter`). Uno que no está en `m.entries`, porque se creó después de cargar, cuenta como oculto. Si hay otros, agrega «y otros fuera del filtro», sin cuántos.
   - Los datos propios del workspace a la vista (nombres de cuentas, de archivos del inbox, carpetas) se muestran tal cual, escapados. Son del workspace que el usuario eligió ver; ocultarlos dejaría la pestaña inservible. Si una cuenta lleva el nombre de otro cliente, es un nombre que el usuario eligió y puede cambiar.
   - Los `Warnings` de un resultado se tratan como errores: pasan por `m.private`.
   - Todo mensaje de error pasa por `m.private`, con el `cli` de esa pestaña (`yoby agent account list --workspace <ws>`, `yoby inbox list <ws>`, `yoby workspace settings <ws>`), que solo nombra el workspace a la vista. Un error de catálogo o de `local.toml` va con `catalog = true`, como hoy.
8. **Inbox: se borra lo que se confirmó.**
   - `InboxFile` suma campos sin exportar con la identidad del archivo (`dev`, `ino`), que `inboxFileOf` llena y que no salen en `--json`. El manager devuelve los mismos `InboxFile` que recibió de `InboxList`, así que la identidad es la de la lista que se vio.
   - `InboxOptions` suma `Files []InboxFile`. `nil` es el comportamiento de hoy (por plazo); no `nil`, aunque esté vacía, es esa selección y nada más. Dentro del candado, `clean` vuelve a listar: un archivo que falta o cuyo tamaño, fecha o identidad cambiaron se omite; los demás van a `RemoveInbox` **con la identidad de la lista que se vio**, que la comprueba justo antes de borrar (un reemplazo con el mismo nombre, tamaño y fecha tiene otro inodo y se omite).
   - Los resultados de `RemoveInbox` se cruzan por nombre, no por posición, porque no todos los elegidos llegan a borrarse. Un omitido sin `Reason` lleva «ya no es el mismo archivo», como el texto de hoy.
   - Las dos opciones se calculan con la lista a la vista (`ModTime` frente a `now - commands.DefaultInboxAge`); la primera es la de los viejos, y una opción sin archivos no se muestra. Se llama con `Yes: true`, así que nunca pregunta en la terminal.
   - A 80×24, la lista de archivos de la confirmación tiene un alto máximo y se desplaza con `avpág`/`repág`.
   - `commands.InboxDisplayName(name)` exporta el escape de `interaction.DisplayPath`. Se usa en la lista, en la confirmación y en el balance.
   - El balance cuenta los borrados y nombra los omitidos y los fallidos con su motivo. Con `inbox.clean_failed`, el manager usa también el resultado que vino con el error.
9. **Ajustes.**
   - `commands` exporta los lugares de `view` (`OpenInChoices`, con los valores de `config`), y el manager les pone nombre: «panel flotante (floating)», «panel derecho (right)», «panel abajo (down)», «pestaña (tab)», más «heredar». En la pestaña se ve el nombre en español.
   - `⏎` sobre el lugar abre la lista de lugares; «heredar» aparece al final solo si el valor es del workspace.
   - `⏎` sobre la carpeta: si el valor es del workspace, ofrece «elegir otra» o «heredar»; si no, abre directo el selector de carpetas (decisión 13), desde donde también se escribe. Una carpeta vacía cancela (en el comando, `Downloads: ""` no cambia nada). «Heredar» envía `commands.SettingInherit`. La valida el comando, y su error queda en la pestaña.
   - `WorkspaceSettings` valida también el catálogo: su error pasa por la decisión 7.
10. **Entrada de texto propia** para el nombre de una cuenta y la carpeta: una línea con `⏎` y `esc`, como la búsqueda. Sin Bubbles (ADR-0038).
11. **Mouse.** Las pestañas y las filas de la ficha se registran en `m.hits`, como la lista. El doble clic reutiliza `lastClick`. Confirmar el borrado del inbox es siempre un paso aparte. `pressOf` traduce `←` y `→` a sus teclas, y la barra parte `←→` en dos zonas de clic, como `↑↓`.
12. **Teclas en el harness:** `keyMsg` suma `left` y `right`, para probar las flechas reales y no solo `h`/`l`.
13. **Selector de carpetas, propio y reutilizable** (pedido del usuario en la validación en vivo, al estilo de yazi y del navegador del yobydev anterior).
   - **Dónde vive:** `internal/tui/picker.go` y `picker_view.go`. Es del modelo (`m.picker`), no de la ficha: se abre con un título, la carpeta de partida y qué hacer con la elegida, y vuelve a donde estaba. Así lo usa el formulario de proyecto del cambio siguiente. Se dibuja como las demás ventanas (`window`), y las imágenes que tapa se apagan.
   - **Qué lee y crea, en `commands`:** `HostFolder(ctx, dir)` resuelve `~`, sube hasta la carpeta más cercana que exista (o el home) y devuelve la ruta absoluta, cómo mostrarla, la forma corta para el ajuste (`~/…` si está en el home) y sus entradas, con nombre y si es carpeta (un enlace a una carpeta cuenta como carpeta). `MakeHostFolder(ctx, dir, name)` valida el nombre y crea una sola carpeta, sin pisar una que exista. La TUI no toca el sistema de archivos (ADR-0038); el filtro de ocultas y el de tipo son de la vista.
   - **Teclas, como yazi:** `↑↓`/`jk` mueven; `→`/`l`/`⏎` entran en la carpeta; `←`/`h` suben, con la fila en la carpeta de la que se vino; la primera fila es «usar esta carpeta» y `⏎` sobre ella elige; `.` muestra u oculta las ocultas; `a` crea una carpeta (una línea; vacía cancela) y la deja elegida; `e` pasa a escribir la ruta, con la actual ya escrita; `~` va al home; `esc` cierra sin cambiar nada. Mouse: clic elige la fila, doble clic hace lo de `⏎`, la rueda desplaza.
   - Cada lectura y cada creación llevan un número de un contador del modelo, que no vuelve a empezar al reabrir el selector; una respuesta vieja se descarta. Un error (permiso, carpeta que desapareció) queda en el selector, que sigue en la carpeta de antes.
   - Alternativa descartada: ceder la terminal a yazi. Depende de que esté instalado y de cómo devuelve una carpeta; el selector propio funciona igual con el mouse y en cualquier host.

## Risks / Trade-offs

- [Mientras se espera, el agente queda sin sesión en todos los workspaces del perfil] → es el comportamiento del CLI. La pestaña lo dice antes de aceptar `+`, y cancelar no pierde ninguna sesión.
- [Una consulta por cada visita a una pestaña, por SSH] → la conexión maestra de 30 s se reutiliza; sin caché, nunca se muestra algo viejo después de un cambio hecho desde el CLI.
- [Una cuenta o un archivo con el nombre de otro cliente se ve con el filtro puesto] → son datos del workspace a la vista (decisión 7); lo dice la spec («Lo que muestra la ficha»).
- [`Files` en `inbox clean` es una opción que el CLI no expone] → no cambia el CLI ni su JSON; un test de `internal/commands` cubre la selección y el archivo que llegó después.
