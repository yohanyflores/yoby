# Tasks

## 1. Listado y última apertura

- [ ] 1.1 Estado del host en `$XDG_STATE_HOME/yoby` (ADR-0038): leer, escribir de forma atómica y quitar la última apertura de un workspace, y leer y escribir el filtro. Verificar: sin carpeta, archivo dañado, carpeta sin permiso de escritura, y `XDG_STATE_HOME` sin definir.
- [ ] Tests: internal/commands/host_state_test.go
- [ ] 1.2 `yoby open` la registra solo al abrir bien, también con `--here`, y `workspace delete` la quita. Verificar que un fallo al clonar no la cambia, y que no poder escribirla es un aviso.
- [ ] Tests: internal/commands/open_test.go
- [ ] Tests: internal/commands/workspace_delete_test.go
- [ ] 1.3 `yoby workspace list` con `last_opened`, `--target` y `--no-state`, combinables con `--label`. Verificar que `--target` no contacta otros targets, que `--no-state` no contacta ninguno, y `target.not_found`, que con `--label` no nombra nada más.
- [ ] Tests: internal/commands/workspace_list_test.go
- [ ] Tests: internal/cli/testdata/script/workspace-list.txtar

## 2. Comandos sin preguntas

- [ ] 2.1 Marca «sin preguntas» en el contexto (ADR-0038): `BatchMode=yes` en todo `ssh`, y `ssh-add` y `git` sin terminal. Verificar los argumentos de cada conexión, con y sin la marca, y que sin ella nada cambia.
- [ ] Tests: internal/sys/remote/bootstrap_test.go
- [ ] Tests: internal/sys/remote/forward_test.go
- [ ] 2.2 Con la marca, `Open` devuelve `identity.passphrase_required` antes de abrir la ventana, aunque no haya nada que clonar. Verificar con una llave real con passphrase.
- [ ] Tests: internal/commands/open_test.go
- [ ] 2.3 Dos `Open` a la vez en un mismo proceso, de workspaces distintos con el mismo perfil: los dos terminan bien, y nada se escribe fuera de `Progress`.
- [ ] Tests: internal/commands/open_concurrent_test.go

## 3. Íconos

- [ ] 3.1 `internal/icon`: SVG y color de un ícono con DiceBear (ADR-0039). Verificar los 69 estilos, que la misma semilla da siempre lo mismo, y que todo color se distingue del fondo.
- [ ] Tests: internal/icon/icon_test.go
- [ ] 3.2 Adaptador `internal/sys/svg` sobre `rsvg-convert`, con un plazo, y el caso de uso que da imagen y color. Verificar que sin el binario, o si falla, queda el color sin error.
- [ ] Tests: internal/sys/svg/svg_test.go
- [ ] Tests: internal/commands/icon_test.go
- [ ] 3.3 Atribución de los estilos CC BY 4.0 y licencias de DiceBear en `CREDITOS.md` (ADR-0037).

## 4. Pantalla

- [ ] 4.1 `yoby` sin argumentos: abre el manager en una terminal y muestra la ayuda si no lo es. `cmd/yoby` arma los dos drivers, y el test de fronteras lo recoge.
- [ ] Tests: internal/cli/testdata/script/sin-argumentos.txtar
- [ ] Tests: internal/archtest/archtest_test.go
- [ ] 4.2 Lista en dos grupos, vista previa, barras y pantallas sin lista, a 80×24 y a 120×36. Verificar el orden, los estados que no son apagado, y la primera pantalla antes de consultar.
- [ ] Tests: internal/tui/view_test.go
- [ ] 4.3 Consultas por target y selección estable: un target lento o caído, respuestas fuera de orden, y lo elegido que desaparece.
- [ ] Tests: internal/tui/refresh_test.go
- [ ] 4.4 Filtro por labels y búsqueda. Verificar que con un filtro nada más se nombra (aviso, error, menú, respuesta tardía) y que se recuerda.
- [ ] Tests: internal/tui/filter_test.go
- [ ] 4.5 Menú de `espacio`, abrir varios a la vez, apagar con confirmación y salir con aperturas en curso.
- [ ] Tests: internal/tui/actions_test.go
- [ ] 4.6 Ceder la terminal, en una pseudo-terminal: responder, cancelar con `Ctrl+C` y volver con lo mismo elegido; `t`; `SIGHUP` y `SIGTERM` con una apertura en curso; y la terminal como estaba al salir.
- [ ] Tests: internal/tui/terminal_test.go
- [ ] 4.7 Íconos grande y chico, con y sin imágenes en la terminal, y sin ninguna encima de una ventana del manager.
- [ ] Tests: internal/tui/icon_test.go

## 5. Verificación

- [ ] 5.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1 y `mise exec -- openspec validate manager-dia-a-dia --strict`. Anotar los resultados en el handoff.
- [ ] 5.2 Validación en vivo con el usuario y su catálogo, un paso a la vez, en kitty y en ghostty: lista e íconos, abrir, llave con passphrase, filtro, buscar, apagar, un servidor caído, dentro de zellij y salir. Anotar en el handoff solo lo confirmado.

## 6. Cierre

- [ ] Arquitectura: ¿este cambio altera módulos, límites o flujos? Sí: `internal/tui`, `internal/icon`, `internal/sys/svg`, `cmd/yoby` y el estado del host. Actualizar `docs/ARCHITECTURE.md` antes de archivar
- [ ] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [ ] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md, con las cinco entregas del manager en lugar de los cuatro cambios
- [ ] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
