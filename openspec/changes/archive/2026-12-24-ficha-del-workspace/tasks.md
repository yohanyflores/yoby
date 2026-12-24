## 1. Comandos que necesita la ficha

- [x] 1.1 `AgentAccountListResult.SharedWith` (`shared_with`, siempre lista: `[]` si `workspacesSharing` da `nil`) y la línea «Un cambio de cuenta vale también en: …» en `Text()` solo si hay alguno (design.md, decisión 6). Casos: tres workspaces del mismo perfil y target, otro perfil, otro target, ninguno.
- [x] Tests: internal/commands/agent_account_test.go
- [x] Tests: internal/cli/testdata/script/agent-account.txtar
- [x] 1.2 `AgentAccountOptions.WaitLogin` y `SignedOut`, y `commands.AgentLoginHint` exportado (decisión 5). Probar: con `WaitLogin`, `interactive=false` y `Progress=nil`, `use --new` espera y guarda; `SignedOut` llega una vez, después de quitar la sesión y antes de esperar, con `Previous` y `AlsoAffected` reales, también sin cuenta anterior; con nombre en uso o sesión sin guardar, `SignedOut` no se llama; sin `WaitLogin`, el CLI se comporta como hoy.
- [x] Tests: internal/commands/agent_account_test.go
- [x] 1.3 `AgentAccountOptions.OnlyUnsaved` (decisión 5): si la sesión ya es de una cuenta guardada, `save` no la renombra y devuelve `unchanged` con su nombre. Probar con la sesión guardada como `trabajo` y `save … personal`.
- [x] Tests: internal/commands/agent_account_test.go
- [x] 1.4 Identidad en `InboxFile` (campos sin exportar, fuera de `--json`) e `InboxOptions.Files` (decisión 8): `nil` igual que hoy; no `nil`, solo esa selección, con la identidad de la lista que se vio; resultados cruzados por nombre; motivo por defecto para un omitido. Exportar `commands.InboxDisplayName` y `commands.OpenInChoices`. Probar: un archivo que llegó después no se borra; uno reemplazado con el mismo nombre, tamaño y fecha se omite; uno que cruzó el plazo no se suma; `Files` vacío no borra nada; un fallo parcial devuelve resultado y error; el JSON del CLI no cambia.
- [x] Tests: internal/commands/inbox_test.go

## 2. La ficha y sus consultas

- [x] 2.1 `modeFicha` y `m.ficha` en `internal/tui/ficha.go` (decisión 1): `→`/`l` entra en `cuentas`, `→ ← l h` recorren `cuentas`, `inbox` y `ajustes`, `←` en la primera o `esc` vuelven con el mismo workspace elegido, `↑↓`/`jk` mueven la fila, `avpág`/`repág` desplazan. Al entrar, `m.chosen = true`; la ficha se cierra sin nombrar el workspace si lo elegido es `nil` o es otro, también al quedar sin filas. `?`, `q`, `f` y `espacio` vuelven a la ficha, o a la lista si se cerró. `c` entra en `cuentas`, salvo con el target caído (decisión 2); `→ ficha` y `c` en la barra de la lista con la prioridad de la decisión 1. Dibujo en `internal/tui/ficha_view.go`: cabecera (ícono, estado, proyecto, target, identidad y último uso, si entra), pestañas, y la barra de abajo con lo que hace `⏎` en la fila elegida.
- [x] 2.2 `Commands` suma `AccountList`, `AccountUse`, `AccountSave`, `InboxList`, `InboxClean` y `Settings`, con los fakes del harness, y `keyMsg` traduce `left` y `right` (decisiones 4 y 12). Consulta por visita y pestaña en segundo plano con `WithoutPrompts`, descartando lo que no coincide con lo que está a la vista; «consultando…» mientras tanto; errores por `m.private` con el `cli` de la pestaña; `r` repite; `t` repite solo la lectura con la terminal cedida (decisiones 3 y 7).
- [x] Tests: internal/tui/ficha_test.go
- [x] Tests: internal/tui/harness_test.go

## 3. Cuentas

- [x] 3.1 Pestaña `cuentas`: una fila elegible por cada agente con cuentas, aunque no tenga ninguna guardada; las guardadas, la activa, las dañadas y la sesión sin guardar. Sobre una cuenta, en qué otros workspaces cambiaría, con la regla de la decisión 7. `⏎` llama a `AccountUse` y muestra `Notice`; no se ofrece sobre la activa, sobre una dañada, con la sesión sin guardar ni durante una espera. `+` tampoco con la sesión sin guardar. `Warnings` por `m.private`.
- [x] 3.2 Entrada de texto propia (decisión 10). `s`, solo con una sesión sin guardar: pide un nombre (vacío cancela) y llama a `AccountSave` con `OnlyUnsaved`.
- [x] 3.3 `+`: muestra el alcance previsto, pide un nombre y llama a `AccountUse` con `New` y `WaitLogin`; el texto de inicio de sesión aparece recién con `SignedOut`. La espera vive en `m.waits` (decisión 5), una por workspace: mientras dura, `cuentas` de ese workspace no ofrece `⏎`, `+` ni `s` en ningún agente; cuenta en `busy()` y en la pregunta de `q`, «cancelar» la corta, salir de la ficha no la corta, `esc` en `cuentas` la cancela y dice cómo volver si había anterior, y la barra muestra `esc` y `←`.
- [x] 3.4 Ningún `Text()` ni avance de un comando llega a la pantalla: con filtro, `shared_with` y `also_affected` con un workspace oculto y uno creado después de cargar, y un error que nombra lo oculto, ninguna pantalla de la ficha los nombra.
- [x] Tests: internal/tui/ficha_cuentas_test.go

## 4. Inbox y ajustes

- [x] 4.1 Pestaña `inbox`: archivos del más nuevo al más viejo con `InboxDisplayName`, tamaño y antigüedad; `⏎` (solo con archivos) abre «más de 7 días» (primera) o «todos», cada una con sus archivos, sin mostrar una opción vacía y con la lista acotada y desplazable a 80×24; confirmar llama a `InboxClean` con `Yes` y `Files`; el balance cuenta los borrados y nombra los omitidos y fallidos con su motivo, también con `inbox.clean_failed` (decisión 8).
- [x] Tests: internal/tui/ficha_inbox_test.go
- [x] 4.2 Pestaña `ajustes`: lugar de `view` y descargas con su origen; `⏎` sobre el lugar elige entre los de `OpenInChoices` con nombre en español, y heredar solo si es del workspace; sobre la carpeta, si es del workspace ofrece «elegir otra» o «heredar», y si no abre directo el selector (4.3), desde donde se escribe (vacía cancela); un error del comando queda en la pestaña sin cambiar nada (decisión 9).
- [x] Tests: internal/tui/ficha_ajustes_test.go
- [x] 4.3 `commands.HostFolder` y `commands.MakeHostFolder` (decisión 13): `~` resuelto, la carpeta más cercana que exista o el home, ruta para mostrar y forma corta para el ajuste, entradas con nombre y si son carpeta (también un enlace a una carpeta); crear valida el nombre (vacío, `/`, `.`, `..`, controles), no pisa una que existe y crea un solo nivel. Probar cada caso y una carpeta sin permiso.
- [x] Tests: internal/commands/host_folder_test.go
- [x] 4.4 Selector de carpetas en `internal/tui/picker.go` y `picker_view.go` (decisión 13), del modelo y reutilizable: entrar, subir con la fila en la carpeta de la que se vino, «usar esta carpeta», ocultas con `.`, crear con `a`, escribir con `e`, `~`, `esc` sin cambios, error que deja la carpeta de antes, respuestas viejas descartadas, mouse y rueda; ventana que entra a 80×24, con desplazamiento. La carpeta de descargas de `ajustes` lo usa.
- [x] Tests: internal/tui/picker_test.go

## 5. Mouse, ayuda y salir

- [x] 5.1 Clic en una pestaña o en una fila de la ficha, doble clic como `⏎`, y clic en otra fila de la lista que cierra la ficha y la elige; `←` y `→` de la barra responden al clic; borrar del inbox siempre pide confirmar (decisión 11).
- [x] Tests: internal/tui/mouse_test.go
- [x] Tests: internal/tui/icon_test.go
- [x] 5.2 La ayuda suma `→`, `c` y las teclas de la ficha, sin nombrar cuentas, y vuelve a la ficha; el menú de `espacio` ofrece «cuentas», «inbox» y «ajustes» del workspace elegido, con la misma regla de `c`.
- [x] Tests: internal/tui/help_test.go
- [x] 5.3 `q` con una espera: pregunta, «cancelar» corta la espera y sale, `esc` sigue con la espera y vuelve a donde estaba; también con una apertura en curso a la vez.
- [x] Tests: internal/tui/ficha_cuentas_test.go

## 6. Verificación

- [x] 6.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1 y `mise exec -- openspec validate ficha-del-workspace --strict`. Anotar los resultados en el handoff.
- [x] 6.2 Mirar la ficha a 120×30 y a 80×24, con `screen()` del harness o en una terminal real, antes de pedir la validación en vivo: que se alcance la última fila y se lea el alcance antes de actuar.
- [x] 6.3 Validación en vivo con el usuario, un paso a la vez: entrar y recorrer la ficha; cambiar de cuenta en un servidor remoto; guardar una sesión; agregar otra cuenta y dejar de esperar; limpiar el inbox; cambiar y heredar un ajuste; elegir y crear una carpeta con el selector; un servidor caído; la ficha con un filtro puesto. Anotar en el handoff solo lo confirmado.

## 7. Cierre

- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
