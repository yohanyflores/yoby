## 1. Lo que la TUI necesita de los comandos

- [x] 1.1 En internal/commands, exportar las constantes de estado de la experiencia y el tipo de los choques, y lo necesario para describir una revisión y construir resultados sin importar internal/experience (design.md, decisión 1); sin cambiar el comportamiento ni el JSON
- [x] 1.2 `Commands.ExperienceUpgrade` y `Commands.ExperienceRollback` en internal/tui/model.go, con `DefaultCommands` y el fake de los tests
- [x] Tests: internal/commands/experience_test.go

## 2. Menú y acciones de a varios

- [x] 2.1 Teclas del menú que distinguen mayúsculas (`menu()` en internal/tui/keys.go); `X` y `U` solo si hay workspaces que tocar y nada de a varios en curso; mientras corre, «ver el progreso»
- [x] 2.2 Qué se toca: filas registradas de `m.rows()`, sin creaciones; targets a la vista con error, nombrados como lo que no se puede tocar
- [x] 2.3 Ventana de lo de a varios: confirmación, progreso y balance; `esc` la cierra sin detener; «ver el progreso» y «ver el resultado» en el menú; reintentar lo no hecho; en `busy()`/`cancelAll()`; modo en el manejo del mouse; con el filtro vigente (lo oculto se cuenta), y al terminar consultar solo los targets tocados que siguen a la vista
- [x] 2.4 Apagar todos con `Commands.Stop`, de a uno; cancelar no empieza el siguiente
- [x] 2.5 Actualizar todos: revisión por target sin `Yes`; aplicar con `Yes` solo los dados para actualizar, en targets sin choques ni error; resultado por workspace aunque haya error; el error del target a los pedidos que faltan o siguen `pending` sin error, y mostrado aparte aunque todos estén hechos
- [x] 2.6 Errores y avisos por `m.private`
- [x] Tests: internal/tui/batch_test.go
- [x] Tests: internal/tui/keys_test.go

## 3. Pestaña experiencia

- [x] 3.1 Pestaña `experiencia` segunda en la ficha: revisión de upgrade con las reglas de las pestañas que consultan el target (consultando, error y `r`, `t`, respuesta tardía); filas «actualizar a …» y «volver a la anterior»; «experiencia de <ws>» en el menú y `cliOf`
- [x] 3.2 Volver revisa con rollback al elegirla (`experience.no_previous`, otros errores, choques)
- [x] 3.3 Confirmación con lo que cambia y el contenedor que se elimina; aplicar sin bloquear, seguido en la entrada del workspace (no en `m.act`); al terminar, con éxito o error, consultar de nuevo la pestaña y el target
- [x] 3.4 Ajustar los tests existentes que recorren las pestañas por posición (ficha, inbox, ajustes, mouse)
- [x] Tests: internal/tui/experience_test.go
- [x] Tests: internal/tui/ficha_test.go

## 4. Salir, ayuda y pantalla

- [x] 4.1 Salir con apagar todos o un cambio de experiencia en curso: esperar o cancelar, sin empezar apagados nuevos
- [x] 4.2 La ayuda y la barra de abajo con lo nuevo; 80×24 y 120×36 sin cortes en la ventana de lo de a varios y en la pestaña
- [x] Tests: internal/tui/quit_test.go
- [x] Tests: internal/tui/view_test.go

## 5. Verificación y cierre

- [x] 5.1 Build, `gofmt -l`, `go vet ./...`, `go test ./...` y `go test -race ./internal/tui/`
- [x] 5.2 Validación en vivo con el usuario, un paso a la vez: apagar todos con y sin filtro, la pestaña experiencia de un workspace (actualizar y volver), y actualizar todos con uno pendiente
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
