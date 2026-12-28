## 1. Comandos

- [x] 1.1 `ProjectList` suma, por proyecto, `tools` (nombre, origen `manual`/`imported`, versiones de las importadas, `in_lock`), `import` (herramientas, tareas con descripción, y entradas desplazadas y excluidas), `lock` (ruta, `exists`, `complete`). Separa en `internal/catalog` la resolución de las entradas con efecto del TOML fusionado, y `ProjectList` usa solo la resolución, con la regla de `workspace.MissingFromLock` (design.md, decisión 2). Verificación: un test por cada escenario nuevo de «Listar los proyectos»; uno que compara `complete` con lo que decide `checkMiseLayers` para la misma capa; uno con la versión cambiada y la misma clave, que sigue `complete`; y uno con un `mise.toml` que `open` no puede combinar, que se lista igual. Los tests de `ComposeProjectMise` siguen en verde.
- [x] 1.2 `ProfileShow` con `config_exists`, herramientas, lockfile, dotfiles (uno por `Target()`, con `DisplayTarget` y `edit`/`replace`) y carpetas persistentes (ruta y nivel), sin conectarse. Verificación: tests de los tres escenarios de «Mostrar el perfil» y uno con dos ediciones del mismo archivo.
- [x] 1.3 `internal/terminal`: plan de la ventana del reenvío con la clase del workspace y el título `yoby · <ws> · reenvío <puertos>`, y `ParseWindow` con el resultado `secondary` (design.md, decisión 1). Verificación: tests del plan en kitty y en ghostty, con `YOBY_WORKSPACE` en el entorno y sin atajos de rutas, y uno de que `MainWindow` ignora la ventana del reenvío.
- [x] 1.4 `ForwardWindow` y `forward --window`: resuelve el workspace, la terminal y el binario antes de lanzar, aplica el plan desde `internal/commands` y devuelve un resultado estructurado. Rechaza `--window` con `--list` o con `--json` (`cli.usage`). La flag oculta `--hold-on-error` escribe el error y espera una tecla. Verificación: un test de que con error espera una tecla y con Ctrl+C sale sin esperar; tests del comando con un lanzador falso y un `PATH` aislado (AGENTS.md §4, kitty), un puerto inválido sin lanzar nada y el uso inválido.
- [x] 1.5 Cancelar `project lock` durante la descarga y durante el commit deja el catálogo como antes o con el commit completo (design.md, decisión 5). Verificación: tests del comando con el contexto cancelado en cada paso.
- [x] 1.5b `MiseImportResult` suma `unchanged_entries` con `kind` y `name` separados, sin quitar `unchanged` (design.md, decisión 4). Verificación: un test con la tarea `test:ci` ya importada.
- [x] 1.6 CLI: `profile show` en texto y `--json`, `forward --window` y `--hold-on-error` (oculta), y el texto de `project list` sin cambios. Verificación: los tests de la CLI.
- [x] Tests: internal/commands/project_test.go
- [x] Tests: internal/commands/entities_test.go
- [x] Tests: internal/catalog/mise_import_test.go
- [x] Tests: internal/commands/lock_test.go
- [x] Tests: internal/commands/mise_import_test.go
- [x] Tests: internal/commands/forward_test.go
- [x] Tests: internal/terminal/terminal_test.go
- [x] Tests: internal/cli/forward_test.go
- [x] Tests: internal/cli/cli_test.go
- [x] Tests: internal/sys/local/waitkey_test.go

## 2. Red en la ficha del workspace

- [x] 2.1 `Commands` de la TUI con `ForwardList`, `ForwardWindow`, `ProfileShow`, `ProjectLock`, `ProfileLock` y `ProjectImportMise`, en `DefaultCommands` y en el fake. Verificación: `TestCommandsWiring` en verde.
- [x] 2.2 La pestaña `red`, tercera, con el patrón de `inbox`: consulta en cada visita, `r` y `t`, sin consultar sola si el último estado es apagado (`r` consulta igual), `workspace.not_running` mostrado como «no está en marcha y listo», no como apagado, puertos con su alcance y los no alcanzables con su motivo (design.md, decisión 3). Verificación: tests de los escenarios de «Red en la ficha», de `r` con un estado apagado viejo, del contenedor `running` con el healthcheck en `starting` y de una respuesta tardía, y actualizar el orden de pestañas que suponen `ficha_test.go`, `help_test.go` (con el texto de la ayuda de la ficha) y `mouse_test.go`.
- [x] 2.3 `⏎` sobre un puerto alcanzable llama a `ForwardWindow` sin bloquear y muestra el resultado o el error. Verificación: tests de los escenarios de «Reenviar desde la ficha».
- [x] Tests: internal/tui/ficha_red_test.go (nuevo)
- [x] Tests: internal/tui/ficha_test.go
- [x] Tests: internal/tui/help_test.go
- [x] Tests: internal/tui/mouse_test.go
- [x] Tests: internal/tui/ficha_cuentas_test.go
- [x] Tests: internal/tui/ficha_inbox_test.go
- [x] Tests: internal/tui/ficha_ajustes_test.go
- [x] Tests: internal/tui/picker_test.go

## 3. Herramientas del proyecto

- [x] 3.1 La pestaña `herramientas` de la ficha del proyecto, desde los datos de `project list`, con el estado del lockfile, el origen, las versiones, si está fijada (por nombre, aclarado), las tareas importadas, las entradas desplazadas o excluidas y la aclaración sobre las tareas manuales. Verificación: tests de los escenarios de «Herramientas en la ficha de un proyecto».
- [x] 3.2 Fijar desde `espacio`, ofrecido solo si hay herramientas o lockfile, en segundo plano, una operación por proyecto, con el resultado o el error y la relectura. Verificación: tests de los escenarios de «Fijar herramientas desde el manager», más uno de una segunda operación rechazada.
- [x] 3.3 La pantalla de importar: elegir un workspace del proyecto a la vista, revisar en segundo plano, casillas marcadas al empezar, aceptar revisa otra vez con la selección explícita sin aplicar, y confirmar aplica. `t` repite la revisión o la aplicación con la misma selección. El conflicto y la selección vacía se muestran sin aplicar, y al final el aviso de que falta fijar (design.md, decisión 4). Verificación: tests de los escenarios de «Importar de mise desde el manager», más uno de una entrada nueva en el origen entre la revisión y la aplicación, que no se importa, uno que desmarca una dependencia necesaria, uno con entradas `Unchanged` (incluida una tarea `test:ci`), uno con nada marcado que no llama al comando, uno con una tarea marcada y su dependencia desmarcada, que no llama con `Yes` aunque queden otras entradas válidas, y el inverso, con la dependencia declarada en `mise.toml`, que sí permite confirmar.
- [x] 3.4 Retirar la importación con la revisión de `--clear`, una confirmación que empieza en «cancelar» y el aviso de fijar, ofrecido también si todas sus entradas están desplazadas. Verificación: el test del escenario «Retirar» y uno con la importación desplazada por completo.
- [x] Tests: internal/tui/admin_projects_test.go
- [x] Tests: internal/tui/admin_mise_test.go (nuevo)
- [x] Tests: internal/commands/mise_import_test.go

## 4. Perfil en administrar

- [x] 4.1 La entidad `perfil` en «tuyo», después de identidades, con una lista de una sola fila (design.md, decisión 3). Verificación: tests del orden del panel (actualizar el de `admin_projects_test.go`), de `J` desde identidades y `K` de vuelta, del clic y de 80×24.
- [x] 4.2 La ficha del perfil con `herramientas`, `dotfiles` y `carpetas`, desde `ProfileShow`, con las pestañas vacías explicadas, y fijar desde `espacio`. Verificación: tests de los escenarios de «Ficha del perfil», de fijar el perfil y de «Perfil sin config.toml».
- [x] Tests: internal/tui/admin_profile_test.go (nuevo)

## 5. Filtro y salir

- [x] 5.1 Los resultados de fijar, importar y retirar con el filtro del momento en que llegan. El perfil se ve con cualquier filtro. Verificación: el escenario «Lockfile que termina con otro filtro» y uno del perfil con filtro.
- [x] 5.2 `q` con fijar, revisar, importar o retirar en curso pregunta, y cancelar corta el contexto. Verificación: el escenario «Fijar herramientas en curso».
- [x] Tests: internal/tui/admin_mise_test.go (los resultados de fijar e importar con otro filtro; van junto a los demás de mise, no en admin_test.go)
- [x] Tests: internal/tui/admin_profile_test.go (el perfil con filtro)
- [x] Tests: internal/tui/quit_test.go

## 6. Editar la configuración de mise

- [x] 6.1 `ProjectEditMise` y `ProfileEditMise` con el núcleo común, el adaptador del editor en `internal/sys/local`, la validación con la copia sin tocar el catálogo, el plan de escritura y commit, y el resultado con `status` y `tools_changed` (design.md, decisión 6). Verificación: tests de los escenarios de «Editar la configuración de mise» con un editor falso (un script en un `PATH` aislado), más uno de volver al editor después de un error, uno con `EDITOR` con argumentos y uno con el editor inexistente.
- [x] 6.2 CLI: `project edit-mise <proyecto>` y `profile edit-mise`, que rechazan `--json` (`cli.usage`). Verificación: los tests de la CLI.
- [x] 6.3 La TUI: `espacio` → editar en la ficha de un proyecto y en la del perfil, salvo con otra operación de mise en curso, cediendo la terminal con `tea.Exec`; al volver relee y muestra el resultado. Verificación: tests de los escenarios de «Editar la configuración de mise desde el manager», con lo cedido corriendo de verdad (`model.execRun`).
- [x] Tests: internal/commands/mise_edit_test.go (nuevo)
- [x] Tests: internal/sys/local/editor_test.go (nuevo)
- [x] Tests: internal/cli/cli_test.go
- [x] Tests: internal/tui/admin_edit_mise_test.go (nuevo; los de proyecto y perfil juntos)

## 6b. Reenvío en la ventana del workspace (tras la validación en vivo)

- [x] 6b.1 `internal/terminal`: el socket de la ventana de kitty en `PlanLaunch`, `PlanForwardTab` y el título `reenvío <puertos>`; `internal/sys/terminal`: buscar el socket vivo y el paso de la pestaña (enfocar o abrir); `open` crea la carpeta de sockets (ADR-0043, design.md decisión 1). Verificación: tests de los planes, y del paso y la búsqueda con un kitty falso en un `PATH` aislado y sockets de prueba.
- [x] 6b.2 `ForwardWindow`: pestaña con kitty y socket, `forward.no_window` sin socket, ventana aparte con ghostty; `forward --keep` con `ForwardKeep` (reintento con los mismos puertos locales, SIGHUP), en lugar de `--hold-on-error`. Verificación: tests de los escenarios de «Reenviar en la ventana del workspace».
- [x] 6b.3 La TUI dice dónde quedó el reenvío y muestra `forward.no_window` con su indicación. Verificación: tests de «Reenviar desde la ficha».
- [x] Tests: internal/terminal/terminal_test.go
- [x] Tests: internal/sys/terminal/terminal_test.go
- [x] Tests: internal/commands/forward_test.go
- [x] Tests: internal/cli/forward_test.go
- [x] Tests: internal/tui/ficha_red_test.go

## 8. Puertos al estilo de VS Code (pedido en la validación en vivo)

- [x] 8.1 Catálogo: `ports.toml` del proyecto y `[ports.N]` del workspace, validación, `EffectivePorts` con el origen de cada campo, y el editor de líneas de la tabla del workspace (ADR-0044). Verificación: tests de «Configuración de los puertos».
- [x] 8.2 Comandos `yoby workspace port` y `yoby project edit-ports` (reutiliza `edit-mise`). Verificación: tests de los escenarios de cambiar el puerto local y editar la receta.
- [x] 8.3 Registro de reenvíos vivos en `internal/sys/local`; `Forward` usa el `local` configurado, registra y borra; `ForwardKeep` marca `retrying` y abre el navegador con `--open-browser`; SIGTERM corta. `forward --list` con la unión, la configuración y el estado; `--stop` y `--open`. Verificación: tests de «Reenvíos vivos».
- [x] 8.4 TUI: la pestaña red con colores, detalle, `⏎` (reenviar o abrir), `espacio` (reenviar en otro puerto local, detener, abrir, nombre, puerto local, al aparecer, quitar lo del workspace), consulta cada 5 s y «al aparecer»; en administrar, `espacio` → editar `ports.toml`. Verificación: tests de «Red en la ficha», «Reenviar desde la ficha», «Configurar los puertos desde la ficha» y «Puertos que aparecen».
- [x] Tests: internal/catalog/ports_test.go
- [x] Tests: internal/sys/local/forwards_test.go
- [x] Tests: internal/commands/ports_test.go
- [x] Tests: internal/commands/forward_test.go
- [x] Tests: internal/cli/forward_test.go
- [x] Tests: internal/tui/ficha_red_test.go
- [x] Tests: internal/tui/ficha_ports_test.go
- [x] Tests: internal/sys/terminal/kitty_tab_test.go

## 7. Verificación y cierre

- [x] 7.1 Build, `gofmt -l`, `go vet ./...`, `go test ./...` y `go test -race ./internal/tui/` en verde (repetido después de sumar la edición).
- [x] 7.2 Validación en vivo con el usuario, un paso a la vez:
  - la pestaña red de un workspace encendido y la de uno apagado;
  - reenviar un puerto, abrir el workspace y comprobar que va a la ventana principal;
  - la pestaña herramientas de un proyecto real;
  - fijar un proyecto con una herramienta sin fijar;
  - importar desde un workspace y retirar la importación en un proyecto de prueba;
  - la ficha del perfil y fijarlo;
  - editar el `mise.toml` de un proyecto de prueba, agregar una herramienta y fijarla, y editar el perfil sin cambios;
  - administrar con un filtro.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar (sí: forward con puertos configurados, registro y pestaña; catálogo con puertos; TUI con red, herramientas y perfil)
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar (el único hallazgo es propio de la herramienta del agente, no del repo; las decisiones durables quedaron en ADR-0043 y ADR-0044)
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
