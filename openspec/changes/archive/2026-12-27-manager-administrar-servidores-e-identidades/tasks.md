## 1. Comandos

- [x] 1.1 `notices` en `IdentityEditResult` e `IdentityDeleteResult`, con `Text()` leyéndolos (design.md, decisión 6); el de reutilización solo si hay carpetas; la salida legible no cambia y el JSON solo suma el campo
- [x] 1.2 `details.field` (`id`, `ssh`, `root`, `git`) en los errores `target.invalid`, `target.exists`, `identity.invalid` e `identity.exists` de `target add/edit` e `identity add/edit`, sin cambiar los códigos
- [x] 1.3 `GitCheck` en el puerto del target, con `git.unavailable`: local con un ayudante de internal/sys/local sobre internal/sys/git, y remoto con una operación nueva del servidor del target (design.md, decisión 4)
- [x] 1.4 `TargetCheck` en internal/commands: conexión, docker, compose y git, en ese orden, con las reglas de omisión y el corte de la conexión de la spec; resultado y error con las comprobaciones en `details` y el resumen en el mensaje; plazo de `workspace list`; `target.unreachable` y `target.not_found` sin conectarse
- [x] 1.5 `yoby target check <id>` en internal/cli, con texto y `--json`
- [x] 1.6 `SSHHosts()` en internal/commands: `~/.ssh/config` y sus `Include`, sin comodines, sin error si no puede leer (design.md, decisión 5)
- [x] Tests: internal/commands/identity_test.go
- [x] Tests: internal/commands/target_test.go
- [x] Tests: internal/commands/target_server_test.go
- [x] Tests: internal/commands/entities_test.go
- [x] Tests: internal/commands/sshhosts_test.go
- [x] Tests: internal/cli/cli_test.go

## 2. Modo administrar

- [x] 2.1 `Commands` de la TUI con `TargetAdd/Edit/Delete/Check`, `IdentityAdd/Edit/Delete` y `SSHHosts`, en `DefaultCommands` y el fake de los tests
- [x] 2.2 `modeAdmin` con su estado; `tab` alterna con el día a día conservando lo elegido; panel por grupos sin cantidades, lista con `N de M` y ficha; `j k`, `h l`, `← →`, `J K`, `/` y `esc` según la spec; barra `ADMIN` (design.md, decisiones 1 y 2)
- [x] 2.3 Workspaces en administrar: desde `m.shown()` sin filas sin registrar, con la búsqueda propia, por nombre; ficha, acciones y confirmaciones (apagar) sobre la fila elegida según el modo, y vuelta con `esc`; `home()` según el modo base (design.md, decisiones 1 y 2)
- [x] 2.4 Visibilidad propia de administrar con la regla de `--label`, aparte de la de los formularios, en listas, usos, errores, avisos, resultados (también `Remains`) y respuestas tardías; el aviso «fuera del filtro» nombra lo guardado solo con el mismo filtro; lo oculto se cuenta y no se nombra (design.md, decisión 8)
- [x] 2.5 Mouse en administrar: clic en el panel, las filas y las pestañas; rueda en la lista
- [x] 2.6 `espacio` en administrar: solo las acciones de la entidad elegida; apagar todos y actualizar todos solo en el día a día
- [x] Tests: internal/tui/admin_test.go

## 3. Servidores

- [x] 3.1 Lista de servidores con su estado (`listo`, `incompleto`, `no responde` de la prueba; `responde`, `no responde` de la consulta; o `sin consultar`), esta máquina y alias; editar alias, raíz o máquina actual olvida la prueba; `n` con la lista vacía
- [x] 3.2 Ficha de servidor: cabecera, pestaña `conexión` con la última prueba, y pestaña `workspaces` con `⏎` a la ficha del workspace y `esc` de vuelta
- [x] 3.3 `r` prueba la conexión en segundo plano, sin preguntas: `probando…`, sin una segunda prueba a la vez, `t` con la terminal ante una passphrase, y sin mostrar respuestas de servidores que ya no están a la vista
- [x] 3.4 Formulario de servidor (`n` y `e`): alias con sugerencias de `SSHHosts` solo sin filtro, raíz (vacía al crear = por defecto; al editar, no vacía), «esta máquina» solo si `local.toml` no declara otra; errores en su campo por `details.field`; edición sin cambios cierra sin llamar al comando; al crear con alias y a la vista, probar
- [x] 3.5 Borrar un servidor sin workspaces desde `espacio`, con confirmación que empieza en «cancelar» y lo que queda en la máquina
- [x] Tests: internal/tui/admin_targets_test.go

## 4. Identidades

- [x] 4.1 Lista de identidades con git y la marca de llaves que faltan; `n` con la lista vacía
- [x] 4.2 Ficha de identidad con las pestañas `llaves` y `proyectos`
- [x] 4.3 Formulario de identidad (`n` y `e`): git junto, llaves una por fila; errores en su campo por `details.field` y los códigos de llaves; edición sin cambios cierra sin llamar al comando; los avisos del resultado al guardar
- [x] 4.4 Borrar una identidad que nada usa desde `espacio`, con lo que queda y el aviso de reutilización; si algo la usa, la ficha lo dice contando lo oculto
- [x] 4.5 `ctrl+f` en «llaves SSH» elige el archivo con el selector en modo archivo, desde `~/.ssh`, sin los `.pub` (pedido del usuario en la validación en vivo, 2026-12-27)
- [x] Tests: internal/tui/admin_identities_test.go

## 5. Ayuda, pantalla y salida

- [x] 5.1 La ayuda y la barra con las teclas de administrar; `tab` en la del día a día
- [x] 5.2 80×24 y 120×36 sin cortes en las tres columnas, las fichas y los formularios nuevos
- [x] 5.3 Salir con una prueba, un guardado o un borrado en curso: esperar o cancelar, como lo demás (requisito «Salir»)
- [x] 5.4 Edición estándar en toda entrada de texto del manager (pedido del usuario en la validación en vivo, 2026-12-27): cursor con ← →, inicio/fin (ctrl+a/ctrl+e), escribir en el cursor, ⌫ y supr; en formularios, selector de carpetas, diálogos de la ficha, búsquedas, menú y confirmación del borrado
- [x] Tests: internal/tui/textedit_test.go
- [x] Tests: internal/tui/help_test.go
- [x] Tests: internal/tui/view_test.go
- [x] Tests: internal/tui/quit_test.go

## 6. Verificación y cierre

- [x] 6.1 Build, `gofmt -l`, `go vet ./...`, `go test ./...` y `go test -race ./internal/tui/`
- [x] 6.2 Validación en vivo con el usuario, un paso a la vez: `tab` y el panel; probar la conexión de un servidor remoto y de esta máquina; crear, editar y borrar un servidor de prueba; crear, editar y borrar una identidad de prueba; administrar con un filtro
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
