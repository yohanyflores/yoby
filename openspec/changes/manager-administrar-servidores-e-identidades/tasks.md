## 1. Comandos

- [ ] 1.1 `notices` en `IdentityEditResult` e `IdentityDeleteResult`, con `Text()` leyéndolos (design.md, decisión 6); el de reutilización solo si hay carpetas; la salida legible no cambia y el JSON solo suma el campo
- [ ] 1.2 `details.field` (`id`, `ssh`, `root`, `git`) en los errores `target.invalid`, `target.exists`, `identity.invalid` e `identity.exists` de `target add/edit` e `identity add/edit`, sin cambiar los códigos
- [ ] 1.3 `GitCheck` en el puerto del target, con `git.unavailable`: local con un ayudante de internal/sys/local sobre internal/sys/git, y remoto con una operación nueva del servidor del target (design.md, decisión 4)
- [ ] 1.4 `TargetCheck` en internal/commands: conexión, docker, compose y git, en ese orden, con las reglas de omisión y el corte de la conexión de la spec; resultado y error con las comprobaciones en `details` y el resumen en el mensaje; plazo de `workspace list`; `target.unreachable` y `target.not_found` sin conectarse
- [ ] 1.5 `yoby target check <id>` en internal/cli, con texto y `--json`
- [ ] 1.6 `SSHHosts()` en internal/commands: `~/.ssh/config` y sus `Include`, sin comodines, sin error si no puede leer (design.md, decisión 5)
- [ ] Tests: internal/commands/identity_test.go
- [ ] Tests: internal/commands/target_test.go
- [ ] Tests: internal/commands/target_server_test.go
- [ ] Tests: internal/commands/entities_test.go
- [ ] Tests: internal/commands/sshhosts_test.go
- [ ] Tests: internal/cli/cli_test.go

## 2. Modo administrar

- [ ] 2.1 `Commands` de la TUI con `TargetAdd/Edit/Delete/Check`, `IdentityAdd/Edit/Delete` y `SSHHosts`, en `DefaultCommands` y el fake de los tests
- [ ] 2.2 `modeAdmin` con su estado; `tab` alterna con el día a día conservando lo elegido; panel por grupos sin cantidades, lista con `N de M` y ficha; `j k`, `h l`, `← →`, `J K`, `/` y `esc` según la spec; barra `ADMIN` (design.md, decisiones 1 y 2)
- [ ] 2.3 Workspaces en administrar: desde `m.shown()` sin filas sin registrar, con la búsqueda propia, por nombre; ficha, acciones y confirmaciones (apagar) sobre la fila elegida según el modo, y vuelta con `esc`; `home()` según el modo base (design.md, decisiones 1 y 2)
- [ ] 2.4 Visibilidad propia de administrar con la regla de `--label`, aparte de la de los formularios, en listas, usos, errores, avisos, resultados (también `Remains`) y respuestas tardías; el aviso «fuera del filtro» nombra lo guardado solo con el mismo filtro; lo oculto se cuenta y no se nombra (design.md, decisión 8)
- [ ] 2.5 Mouse en administrar: clic en el panel, las filas y las pestañas; rueda en la lista
- [ ] 2.6 `espacio` en administrar: solo las acciones de la entidad elegida; apagar todos y actualizar todos solo en el día a día
- [ ] Tests: internal/tui/admin_test.go

## 3. Servidores

- [ ] 3.1 Lista de servidores con su estado (`listo`, `incompleto`, `no responde` de la prueba; `responde`, `no responde` de la consulta; o `sin consultar`), esta máquina y alias; editar alias, raíz o máquina actual olvida la prueba; `n` con la lista vacía
- [ ] 3.2 Ficha de servidor: cabecera, pestaña `conexión` con la última prueba, y pestaña `workspaces` con `⏎` a la ficha del workspace y `esc` de vuelta
- [ ] 3.3 `r` prueba la conexión en segundo plano, sin preguntas: `probando…`, sin una segunda prueba a la vez, `t` con la terminal ante una passphrase, y sin mostrar respuestas de servidores que ya no están a la vista
- [ ] 3.4 Formulario de servidor (`n` y `e`): alias con sugerencias de `SSHHosts` solo sin filtro, raíz (vacía al crear = por defecto; al editar, no vacía), «esta máquina» solo si `local.toml` no declara otra; errores en su campo por `details.field`; edición sin cambios cierra sin llamar al comando; al crear con alias y a la vista, probar
- [ ] 3.5 Borrar un servidor sin workspaces desde `espacio`, con confirmación que empieza en «cancelar» y lo que queda en la máquina
- [ ] Tests: internal/tui/admin_targets_test.go

## 4. Identidades

- [ ] 4.1 Lista de identidades con git y la marca de llaves que faltan; `n` con la lista vacía
- [ ] 4.2 Ficha de identidad con las pestañas `llaves` y `proyectos`
- [ ] 4.3 Formulario de identidad (`n` y `e`): git junto, llaves una por fila; errores en su campo por `details.field` y los códigos de llaves; edición sin cambios cierra sin llamar al comando; los avisos del resultado al guardar
- [ ] 4.4 Borrar una identidad que nada usa desde `espacio`, con lo que queda y el aviso de reutilización; si algo la usa, la ficha lo dice contando lo oculto
- [ ] Tests: internal/tui/admin_identities_test.go

## 5. Ayuda, pantalla y salida

- [ ] 5.1 La ayuda y la barra con las teclas de administrar; `tab` en la del día a día
- [ ] 5.2 80×24 y 120×36 sin cortes en las tres columnas, las fichas y los formularios nuevos
- [ ] 5.3 Salir con una prueba, un guardado o un borrado en curso: esperar o cancelar, como lo demás (requisito «Salir»)
- [ ] Tests: internal/tui/help_test.go
- [ ] Tests: internal/tui/view_test.go
- [ ] Tests: internal/tui/quit_test.go

## 6. Verificación y cierre

- [ ] 6.1 Build, `gofmt -l`, `go vet ./...`, `go test ./...` y `go test -race ./internal/tui/`
- [ ] 6.2 Validación en vivo con el usuario, un paso a la vez: `tab` y el panel; probar la conexión de un servidor remoto y de esta máquina; crear, editar y borrar un servidor de prueba; crear, editar y borrar una identidad de prueba; administrar con un filtro
- [ ] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [ ] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [ ] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [ ] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
