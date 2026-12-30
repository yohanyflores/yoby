# Tasks

## 1. Spike: zellij y kitty

- [x] 1.1 Spike con zellij 0.46.1 en la imagen de experiencia, y kitty y Hyprland en el host (design.md, preguntas del paso 1), en `docs/exploraciones/control-del-workspace/`: los comandos exactos y lo observado en cada caso. Verificación: el README del spike responde cada pregunta con evidencia, y lo que contradiga los ADRs 0045, 0046 o 0047 o las specs queda corregido en ellos antes del bloque 2, anotado en handoff.md.

## 2. Base de los worktrees

- [x] 2.1 `worktrees/` en la estructura del workspace (creada anclada, como `lanes/`, también al abrir un workspace viejo) y montada con escritura en `/workspace/worktrees`. Un contenedor sin el montaje da el aviso de desactualizado. Verificación: tests de la estructura y del compose generado, y `mount_rule_test.go` en verde con el montaje nuevo.
- [x] 2.2 El compose fija `MISE_IGNORED_CONFIG_PATHS` y `MISE_TASK_DISABLE_PATHS` con `repositories`, `lanes` y `worktrees`, y `experience/Dockerfile` y `experience.MiseEnv` suman `/workspace/worktrees` para la próxima experiencia. Verificación: un test del compose generado, el test que compara el Dockerfile con `MiseEnv`, y en integración, «Repositorio dentro de un worktree» con la imagen actual.
- [x] 2.3 El relevo monta `worktrees/` si existe (en su misma ruta, con escritura o en solo lectura según el comando), en local y en remoto, y la apertura del relevo en el puerto remoto acepta los pasos de worktrees. Verificación: tests de los montajes exactos (con y sin `worktrees/`, y en solo lectura para la revisión), de la validación de rutas, y del servidor remoto con un paso de worktree.
- [x] 2.4 Formato de la raíz 2: el binario acepta 1 y 2, una raíz nueva sigue naciendo en 1 (el máximo admitido se separa del formato inicial), y una función reemplaza de forma atómica `format = 1` o su ausencia por `format = 2`, sin tocar una declaración distinta. Los tests que usan `format = 2` como formato no admitido pasan a 3. Verificación: tests de la raíz sin archivo, en 1, en 2 y con otra declaración, y de un lector de formato 1 frente a una raíz en 2.
- [x] Tests: internal/workspace/create_test.go
- [x] Tests: internal/workspace/open_test.go
- [x] Tests: internal/workspace/mount_rule_test.go
- [x] Tests: internal/experience/experience_test.go
- [x] Tests: internal/sys/local/relay_test.go
- [x] Tests: internal/sys/docker/docker_test.go
- [x] Tests: internal/commands/target_server_test.go
- [x] Tests: internal/target/format_test.go
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/cli/testdata/script/remoto-open.txtar

## 3. Estado de los repos

- [x] 3.1 La revisión lee la rama actual (o HEAD separado) de cada checkout y atribuye a cada uno los commits sin subir de su rama o su HEAD. Las otras ramas locales y los stashes quedan en el repositorio. Verificación: tests con una copia principal con commits propios, dos worktrees, una rama sin checkout y un stash compartido.
- [x] 3.2 `WorkspaceRepos` y `yoby workspace repos [--json]`: recorre `repositories/` y `worktrees/` sin modificar nada y sin el contenedor en marcha, con el error de la revisión cuando el relevo no puede correr. Verificación: tests de los escenarios de «Estado de los repos» y un script de la CLI.
- [x] Tests: internal/sys/git/git_test.go
- [x] Tests: internal/commands/workspace_repos_test.go (nuevo)
- [x] Tests: internal/cli/testdata/script/workspace-repos.txtar (nuevo)
- [x] Tests: internal/workspace/repos_test.go (nuevo)

## 4. Comandos de worktrees

- [x] 4.1 Extraer de las lanes, sin cambiar su comportamiento, los pasos de worktrees relativos y la sesión de zellij con `ZELLIJ_SOCKET_DIR` privado. Verificación: los tests de las lanes (unitarios e `integration-open/lanes.txtar`) en verde sin cambios en sus expectativas.
- [x] 4.2 `worktree create`: `worktree.no_repositories`, `worktree.missing_repository` y `worktree.empty_repository`, nombre válido, `worktree.exists` (también con restos), `worktree.branch_exists` solo para ramas sin la marca, `worktree.git_incompatible`, `worktree.needs_recreate` si hay un contenedor sin el montaje, candado del workspace, subida del formato de la raíz, en cada repo la marca antes de la rama `<nombre>` desde su commit actual, y reversión si un repo falla. Funciona con el contenedor apagado o sin crear. Verificación: un test por escenario de «Crear un worktree», «Nombre del worktree», «Git de la imagen para los worktrees», «Formato de la raíz con worktrees», «Estado del contenedor para los worktrees», «Contenedor anterior al montaje de worktrees» y «Exclusión al crear un worktree».
- [x] 4.3 `worktree list [--json]`: repos, rama, si está completo y si la sesión está viva. Verificación: tests de «Listar los worktrees» y de «Restos de un worktree incompleto», con una carpeta con `.git` a medias, un registro de worktree a medias y una carpeta ajena.
- [x] 4.4 `attach --worktree` (el `MODIFIED` de «Conectarse a un workspace en marcha»): la sesión propia (creada si falta y reabierta si se cerró la terminal), el agente del perfil como `attach`, el candado solo mientras prepara la sesión, `worktree.not_found`, `workspace.not_running`, `workspace.foreign_container`, `terminal.required`, y código 2 con `--json` o junto con `--lane`. Verificación: tests de «Conectarse a un worktree» y «Exclusión al conectarse a un worktree».
- [x] 4.5 `worktree open`: `workspace.not_running` sin abrir nada, el tab de kitty por el socket (o enfocarlo si existe), la ventana aparte en ghostty con el título `yoby · <ws> · <nombre>`, que `MainWindow` ignora, y `worktree.no_window`. Verificación: tests del plan con un `kitty` falso en un `PATH` aislado (AGENTS.md §4) y de `MainWindow`.
- [x] 4.6 `worktree delete`: verificar el vínculo de cada carpeta con su registro y su rama marcada (`worktree.diverged`); la revisión con el trabajo en riesgo de un worktree; la confirmación (sí o no, el nombre, `--yes`, `--discard-work`); el candado de punta a punta; terminar la sesión, esperarla y revisar otra vez si la confirmación fue simple; quitar los worktrees, las ramas marcadas y la carpeta; y completar uno cortado. Verificación: tests de «Trabajo en riesgo al borrar un worktree», «Worktree que no coincide con lo que creó yoby», «Borrar un worktree», «Trabajo que aparece después de la revisión del worktree» y «Borrado de un worktree interrumpido», con cortes antes y después de cada marca, de cada checkout y de cada rama, también al crear; un registro de worktree sin `gitdir` que el borrado no toca, junto a otro registro ajeno que tampoco cambia; y un corte después de confirmar y antes del primer cambio en Git.
- [x] 4.7 Atajos en el tab de un worktree: `send`, `view` y `receive` reconocen por el socket el tab enfocado y lo tratan como una ventana de lane, y `receive` rechaza ahí las relativas con `path.ambiguous` (el `MODIFIED` de «Rutas señaladas»). Verificación: tests de «Atajos en el tab de un worktree» y de los escenarios nuevos de «Rutas señaladas» con un `kitty` falso y archivos homónimos, y los de las lanes sin cambios en sus expectativas.
- [x] 4.8 Con worktrees, `open` y `attach` fallan con `worktree.git_incompatible` o `worktree.needs_recreate` después de las comprobaciones de las lanes, y `experience upgrade` y `rollback` cuentan los repos de `worktrees/` para `experience.image_incompatible`. Verificación: un test por comando con un worktree y una imagen sin la capacidad, y uno con lanes y worktrees a la vez (el `MODIFIED` de «Compatibilidad de los repositorios con lanes»).
- [x] 4.9 CLI: `worktree create|list|open|delete` con texto y `--json`, y `attach --worktree`. Verificación: scripts de la CLI.
- [x] 4.10 Integración con Docker real: crear, conectarse, ver el trabajo en `workspace repos`, comprobar que mise ignora el repo dentro del worktree, y borrar con trabajo en riesgo. Además, el mismo ciclo en remoto en `TestRemoteSSH` (`YOBY_SSH_TARGET`, fuera del sandbox). Verificación: los dos tests en verde.
- [x] Tests: internal/workspace/worktree_test.go (nuevo)
- [x] Tests: internal/workspace/lane_test.go
- [x] Tests: internal/sys/gitrelay/relay_test.go
- [x] Tests: internal/commands/worktree_test.go (nuevo)
- [x] Tests: internal/commands/worktree_delete_test.go (nuevo)
- [x] Tests: internal/sys/git/worktree_mark_test.go (nuevo)
- [x] Tests: internal/plan/plan_test.go
- [x] Tests: internal/commands/experience_test.go
- [x] Tests: internal/commands/lane_test.go
- [x] Tests: internal/commands/send_test.go
- [x] Tests: internal/commands/view_test.go
- [x] Tests: internal/commands/receive_test.go
- [x] Tests: internal/terminal/terminal_test.go
- [x] Tests: internal/cli/testdata/script/worktree.txtar (nuevo)
- [x] Tests: internal/cli/testdata/integration-open/worktrees.txtar (nuevo)
- [x] Tests: internal/cli/testdata/integration-open/lanes.txtar
- [x] Tests: internal/cli/remote_integration_test.go

## 5. Tareas

- [x] 5.1 `task list [--json]`: `mise tasks ls --json` en el contenedor, con el último resultado de cada tarea (o interrumpida) leído del registro, y `workspace.not_running`. Verificación: tests de «Listar las tareas» y de «Último resultado» con un puerto del target falso.
- [x] 5.2 El envoltorio fijo (`sh -c` con el nombre como argumento) que anota el inicio con un identificador de ejecución, corre `mise run` y anota el código y la duración, en un archivo con el nombre de la tarea codificado. Verificación: tests del script con nombres con `:`, `/` y comillas, de una repetición que vuelve a anotar, y de una ejecución cortada que queda interrumpida.
- [x] 5.3 `task run`: el tab `tarea <nombre>` con el panel de comando en el repo principal (o en `/workspace/repositories` sin repositorios), como lo fijó el spike; enfocarlo si corre, o reemplazarlo si terminó y solo tiene el panel de yoby y es de la misma instancia de la sesión (si no, `task.tab_in_use`); el candado mientras decide; `task.not_found` y `task.no_session`. Verificación: tests de «Correr una tarea», «Exclusión al correr una tarea» y «Sesión necesaria».
- [x] 5.4 CLI: `task list|run`. Verificación: un script de la CLI.
- [x] 5.5 Integración con Docker real: correr una tarea que falla, ver su resultado en `task list`, repetirla desde el tab y ver el nuevo, cerrar el tab mientras corre y verla interrumpida; y `task run` en remoto. Verificación: los tests en verde.
- [x] Tests: internal/commands/task_test.go (nuevo)
- [x] Tests: internal/workspace/task_test.go (nuevo)
- [x] Tests: internal/cli/testdata/script/task.txtar (nuevo)
- [x] Tests: internal/cli/testdata/integration-open/tareas.txtar (nuevo)
- [x] Tests: internal/cli/remote_integration_test.go

## 6. Ventana y atajo

- [x] 6.1 El candado del control en `internal/sys/local`, en `/tmp/yoby-<uid>/control/` (carpeta `0700` del usuario), sin depender del entorno: tomar, consultar y soltar al terminar el proceso, también con SIGKILL. Verificación: tests con dos procesos de entornos distintos (con y sin `XDG_RUNTIME_DIR`), y con un proceso hijo que muere con SIGKILL.
- [x] 6.2 La sesión de kitty con los tabs `control` y del workspace, con el foco en el segundo y el título `yoby · <ws>` fijo, cuando hay socket y el candado está libre. Con el candado tomado, solo el tab del workspace. Sin cambios en ghostty ni sin socket. Con una ventana principal a la que le falta el tab del workspace, `open` se lo abre por el socket además de enfocarla, con su candado y el agente; una ventana normal conserva el camino rápido, y sin respuesta del socket solo se enfoca (los `MODIFIED` de «Ir a la ventana abierta» y de «Aperturas simultáneas»: recuperar el tab durante una actualización falla con `workspace.busy`, e ir a una ventana normal no toma el candado). Verificación: tests de `KittySession` y del plan de `open` en cada caso de «Tab de control en kitty» y de «Ir a la ventana abierta».
- [x] 6.3 El atajo `ctrl+alt+y`, solo con socket y un binario seguro, configurable como `control` en `[interaction.keys]` (con su validación en `local.toml`), y `control --toggle` en la ventana que lo lanzó: enfocar, volver, abrir si el candado está libre, avisar si el control está en otra ventana, y `control.no_window`. Verificación: tests de «Atajo del control» y «Alternar el control» con un `kitty` y un `notify-send` falsos, y de la configuración.
- [x] 6.4 Emoji delante del título de cada tab de kitty que abre yoby: ⚙️ control, 💻 workspace, 🌿 worktree, 🔌 reenvío; ningún tab se reconoce por su título. Verificación: los escenarios de «Emoji en los tabs de yoby».
- [x] 6.5 Reenvíos como paneles de una sola pestaña `🔌 reenvíos` en kitty, en vez de una pestaña por reenvío (pedido en la validación en vivo): el paso de kitty con `Group`, `focus-window` por las marcas del panel, y los textos de `forward --window`, la ficha y el control. Verificación: los escenarios de «Reenviar en la ventana del workspace» y «Reenvíos vivos».
- [x] 6.6 Apagar y borrar un workspace cierran después sus ventanas en este host (pedido en la validación en vivo): `plan.WindowsCloseStep`, `terminal.PlanCloseWindows` (kitty por su socket; con Hyprland, procesos cuyas ventanas son todas del workspace), `closeWorkspaceWindows` en `workspace stop` y `workspace delete`. Verificación: los escenarios de «Cerrar las ventanas al apagar».
- [x] Tests: internal/commands/workspace_stop_test.go
- [x] Tests: internal/commands/workspace_delete_test.go
- [x] Tests: internal/terminal/terminal_test.go
- [x] Tests: internal/sys/local/windows_close_test.go (nuevo)
- [x] 6.7 Dos puntos de estado en la lista de red, en la ficha y el control (pedido en la validación en vivo): el origen en el contenedor y el reenvío en este host, con forma y color, en la forma `● 5173 web solo localhost → ● 127.0.0.1:5174`, bajo la leyenda `contenedor → este host`. Verificación: los escenarios de «Red en la ficha».
- [x] Tests: internal/tui/ficha_ports_test.go
- [x] Tests: internal/sys/local/control_lock_test.go (nuevo)
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/terminal/terminal_test.go
- [x] Tests: internal/sys/terminal/kitty_tab_test.go
- [x] Tests: internal/commands/forward_test.go
- [x] Tests: internal/cli/forward_test.go
- [x] Tests: internal/config/config_test.go
- [x] Tests: internal/commands/control_test.go (nuevo)
- [x] Tests: internal/cli/testdata/script/control.txtar (nuevo)

## 7. Programa del control

- [x] 7.1 Pasar las vistas de red, inbox y ajustes de la ficha a componentes que usan la ficha y el control, sin cambiar la ficha. Verificación: los tests de la ficha (`ficha_red_test.go`, `ficha_inbox_test.go`, `ficha_ajustes_test.go` y `ficha_ports_test.go`) en verde sin cambios en sus expectativas.
- [x] 7.2 `yoby control <ws>` y `RunControl`: el candado (`control.already_running`), `workspace.not_found`, `control.kitty_required`, `terminal.required`, código 2 con `--json`, el encabezado con el contenedor apagado o sin conexión, y Ctrl+C. Verificación: tests de «Abrir el control», «Un control por workspace» y «Encabezado del control».
- [x] 7.3 Puertos en el control: la consulta cada 5 s sin depender de la sección a la vista, «al aparecer» desde la primera consulta del control, y las acciones de la pestaña red. Verificación: tests de «Puertos y reenvíos en el control» y «Puertos que aparecen en el control».
- [x] 7.4 Repos, inbox y ajustes en el control: los repos se leen al abrir, con una tecla y después de cambiar los worktrees, nunca solos. Verificación: tests de «Repos en el control» y de «Inbox y ajustes en el control».
- [x] 7.5 Tareas y worktrees en el control: correr con `⏎`, el resultado dentro de 5 s, y crear, abrir y borrar worktrees con la revisión y la confirmación. Verificación: tests de «Tareas en el control» y «Worktrees en el control».
- [x] 7.6 Nada pregunta detrás del control: la marca «sin preguntas», y ceder la terminal para la passphrase de la conexión a un target remoto, como el manager. Verificación: un test de «Nada pregunta detrás del control».
- [x] 7.7 Notificación del escritorio de lo que hace el control con un puerto que aparece (notify, reenvío, navegador, error), pedida en la validación en vivo. Verificación: el escenario «Abrir al aparecer con el usuario en el workspace».
- [x] 7.8 El control con el mouse: secciones, filas (doble clic como `⏎`), rueda, teclas de la barra y ventanas, como la ficha; pedido en la validación en vivo. Verificación: los escenarios de «Control con el mouse».
- [x] Tests: internal/tui/control_test.go (nuevo)
- [x] Tests: internal/tui/control_mouse_test.go (nuevo)
- [x] Tests: internal/tui/ficha_red_test.go
- [x] Tests: internal/tui/ficha_inbox_test.go
- [x] Tests: internal/tui/ficha_ajustes_test.go
- [x] Tests: internal/tui/ficha_ports_test.go

## 8. Ficha y borrado

- [x] 8.1 Con un control vivo, la ficha no aplica `forward` ni `open` al aparecer y solo marca el puerto como nuevo. `notify`, `silent`, `ignore` y las acciones a mano no cambian. Verificación: tests de los escenarios nuevos de «Puertos que aparecen».
- [x] 8.2 `workspace delete` lista los worktrees, revisa `worktrees/` en solo lectura con el mismo criterio de trabajo en riesgo, y los borra con la carpeta. Verificación: tests de los escenarios nuevos de «Revisión antes de borrar» y «Trabajo en riesgo», e `integration-open/workspace-delete.txtar` con un worktree.
- [x] Tests: internal/tui/ficha_ports_test.go
- [x] Tests: internal/commands/workspace_delete_test.go
- [x] Tests: internal/workspace/delete_test.go
- [x] Tests: internal/cli/testdata/integration-open/workspace-delete.txtar

## 9. Cierre

- [x] 9.1 Suite completa: `CGO_ENABLED=0 go build ./...`, `go test ./...`, `gofmt -l $(git ls-files -co --exclude-standard '*.go')` vacío y `go vet ./...`. Verificación: todo en verde, anotado en handoff.md.
- [x] 9.2 Validación en vivo con el usuario, paso a paso:
  - abrir un workspace y ver los dos tabs;
  - el atajo;
  - «al aparecer» con el usuario en el workspace;
  - una tarea que falla y se repite;
  - crear, abrir y borrar un worktree, en local y en remoto;
  - la ficha con el control abierto.
  
  Verificación: cada paso confirmado por el usuario en handoff.md.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
