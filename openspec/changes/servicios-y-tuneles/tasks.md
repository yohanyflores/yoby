# Tasks

## 1. Declaración de los servicios

- [ ] 1.1 El catálogo carga `projects/<id>/services.yaml` como texto, sin interpretarlo, con un tope de tamaño. Verificación: tests con el archivo, sin él y con uno que no es un archivo regular.
- [ ] 1.2 `internal/sys/docker`: `compose config` por la entrada, sin interpolar, con una carpeta de proyecto vacía y sin las variables `COMPOSE_*`, y la validación del archivo final. Verificación: tests de los argumentos y de los errores con un `docker` falso, y uno de integración que incluye la versión mínima de compose del ADR-0013 (o anota por qué no se pudo).
- [ ] 1.3 Homologar: comprobar las claves del YAML, y del JSON de compose a servicios válidos, con los avisos de lo quitado y `services.unsupported` o `services.invalid`. Verificación: un test de tabla con cada clave de la tabla del ADR-0049 y una desconocida; `include` y `extends` a un archivo que existe, que no se lee; volúmenes con `driver_opts`, `name`, externos y sin nombre; `configs` con `file`; un segundo documento YAML; una variable sin valor, como lista y como mapa; `${YOBY_PASSWORD}`, `$YOBY_PASSWORD`, `${YOBY_PASSWORD:-x}`, `$$` y otra variable; los nombres reservados; una dependencia inexistente y un intervalo inválido.
- [ ] 1.4 `catalog validate` no interpreta `services.yaml`. `yoby project edit-services`, sobre el mismo camino que `edit-ports`, con la validación en el Docker del host y el aviso si no hay. Verificación: tests de los escenarios de «Declarar servicios», «Lo que un servicio no admite», «Fragmento inválido» y «Fragmento de compose en el catálogo».
- [ ] Tests: internal/catalog/services_test.go
- [ ] Tests: internal/catalog/validate_test.go
- [ ] Tests: internal/sys/docker/services_test.go
- [ ] Tests: internal/workspace/services_test.go
- [ ] Tests: internal/commands/services_edit_test.go
- [ ] Tests: internal/cli/testdata/script/service.txtar

## 2. Contraseña y capa

- [ ] 2.1 Generar la contraseña y su identificador una vez, con el candado del workspace, en `.yoby/` con `0600`; nunca en un error, un aviso ni un plan impreso. Verificación: tests de la forma, de que no cambia al repetir, de los permisos de sus tres archivos, y de que no aparece en un error de compose, de las capas ni de un servicio que falla.
- [ ] 2.2 `mise/conf.d/00-yoby.toml` con `YOBY_PASSWORD`, solo si el proyecto declara servicios, y quitarlo si deja de declararlos. Verificación: tests de «Capa del workspace», y en integración, una `DATABASE_URL` armada en el `mise.toml` del proyecto.
- [ ] 2.3 `project lock` con el valor ficticio. Verificación: los escenarios de «Fijar herramientas con la contraseña de los servicios», el primero en integración.
- [ ] Tests: internal/workspace/mise_test.go
- [ ] Tests: internal/catalog/lock_test.go
- [ ] Tests: internal/commands/lock_test.go
- [ ] Tests: internal/sys/local/executor_test.go
- [ ] Tests: internal/cli/testdata/integration-open/capas.txtar

## 3. Encender y manejar los servicios

- [ ] 3.1 `.yoby/services.json` con la red, las etiquetas (también `yoby.root` en contenedores y volúmenes, y `yoby.password` en los volúmenes), el hash y los volúmenes de cada servicio, sin cambiar `compose.json`. Verificación: tests del JSON generado para dos workspaces, y que un proyecto sin servicios no lo escribe.
- [ ] 3.2 Pasos del plan y operaciones del target, en local y en remoto, para descargar, encender, observar, detener, quitar, leer la salida y borrar volúmenes, siempre comprobando que son de ese proyecto y de esta raíz; y la salida en flujo, en remoto, terminando al cortarse. `service.go` y `tunnel.go` entran en la regla del puerto del target. Verificación: tests de los argumentos (nunca `--remove-orphans`), de las etiquetas, de las operaciones nuevas del servidor remoto y de «Servicios de otra raíz», también sin el contenedor del workspace y con un proyecto sin servicios.
- [ ] 3.3 `open` enciende los servicios después de abrir la ventana, en el orden de sus dependencias, con progreso y avisos, y sin recrear los que corren; `--here`, antes de conectarse; el candado, libre durante la descarga y la espera; y `lane open`, cuando arranca el workspace. Verificación: tests de «Encender al abrir», «Abrir sin esperar a los servicios» y «Exclusión de los servicios», con dependencias a pedido, fallidas y lentas; «Apagar mientras un servicio se enciende»; y «Datos sin su contraseña» en dos aperturas seguidas, con un servicio viejo y otro nuevo.
- [ ] 3.4 `yoby service list|start|stop|restart|logs|reset`, con `--json` donde la spec lo pide. Verificación: tests de sus escenarios, y de `reset` con un volumen compartido y sin `--yes`.
- [ ] 3.5 Integración con Docker real, con `postgres` y `redis`: conectarse por nombre, dos workspaces del mismo proyecto, un servicio roto, uno a pedido, recrear sin perder datos y vaciar. Además, el ciclo en remoto en `TestRemoteSSH` (`YOBY_SSH_TARGET`, fuera del sandbox). Verificación: los tests en verde.
- [ ] Tests: internal/plan/plan_test.go
- [ ] Tests: internal/archtest/target_access_test.go
- [ ] Tests: internal/sys/docker/docker_test.go
- [ ] Tests: internal/sys/remote/transfer_test.go
- [ ] Tests: internal/commands/lane_test.go
- [ ] Tests: internal/commands/target_server_test.go
- [ ] Tests: internal/commands/open_test.go
- [ ] Tests: internal/commands/service_test.go
- [ ] Tests: internal/cli/testdata/integration-open/servicios.txtar
- [ ] Tests: internal/cli/remote_integration_test.go

## 4. Reenviar, apagar y borrar

- [ ] 4.1 `yoby forward <servicio>:<puerto>[:<local>]` de punta a punta (design.md, decisión 7), en local y en remoto. Verificación: tests de «Reenviar un servicio» y «Opciones de forward con un servicio», con un servicio recreado con otra IP, uno con guion en el nombre, uno sin *healthcheck* y un `local` configurado para el mismo número, y que los registros y los argumentos de hoy siguen valiendo.
- [ ] 4.2 `workspace stop` detiene también los servicios, incluidos los a pedido. aunque el contenedor del workspace esté detenido o no exista. Antes de apagar o recrear, el registro de túneles se limpia de los que se cerraron a mano. Verificación: los escenarios «Servicio a pedido encendido», «Servicios que quedaron encendidos» y «Cerrado a mano y apagado después», y repetirlo después de un fallo a la mitad.
- [ ] 4.3 `workspace delete` revisa qué servicios tienen datos y borra sus contenedores y volúmenes antes que la red, y se puede repetir si se cortó. Verificación: los escenarios de «Datos de los servicios en la revisión» y los nuevos de «Borrar un workspace», con otro workspace del mismo proyecto que no cambia.
- [ ] 4.4 La ventana de borrado del manager nombra los servicios cuyos datos se perderían. Verificación: el escenario «Base que se pierde».
- [ ] Tests: internal/interaction/forward_test.go
- [ ] Tests: internal/commands/forward_test.go
- [ ] Tests: internal/cli/forward_test.go
- [ ] Tests: internal/commands/workspace_stop_test.go
- [ ] Tests: internal/terminal/terminal_test.go
- [ ] Tests: internal/sys/local/forwards_test.go
- [ ] Tests: internal/tui/delete_test.go
- [ ] Tests: internal/commands/workspace_delete_test.go
- [ ] Tests: internal/cli/testdata/integration-open/workspace-delete.txtar

## 5. Túneles

- [ ] 5.1 `projects/<id>/tunnels.toml` con sus dos formas y sus errores, y `yoby project edit-tunnels`. Verificación: tests de «Declarar túneles» y «Declaración de túnel inválida», con valores que empiezan con `-` y un `via` con IPv6.
- [ ] 5.2 El envoltorio y los argumentos del `ssh`: reintento, espera, registro, fin al cerrar el panel y nada en otra instancia de la sesión. Verificación: tests del script con un comando que falla, uno que dura, una señal y otra instancia, y de que ningún valor se interpreta como shell.
- [ ] 5.3 La configuración de `ssh` de los túneles y las claves de sus bastiones, en archivos propios de `ssh/`, reescritas en cada `tunnel up`. Verificación: tests de «Llave y servidor de un túnel» con un bastión conocido, uno que falta, uno con otro puerto y dos claves discordantes; `ssh -G` con la configuración generada: solo el agente, sin conexión maestra y con plazos; y en integración, que `ssh -G git@github.com` sin `-F` no recoge nada de ese archivo.
- [ ] 5.4 `tunnel up`: el registro antes del panel, la pestaña `túneles` sin mover el foco, un panel por túnel, la espera del puerto sin el candado, `tunnel.port_in_use`, `tunnel.no_session` y la confirmación de producción. Verificación: tests de sus escenarios, de repetirlo mientras reintenta, y de un corte antes y después de abrir el panel.
- [ ] 5.5 `tunnel down`, `tunnel list` y `.yoby/tunnels.json`, que se limpia solo en el mismo arranque del contenedor. Verificación: tests de «Cerrar un túnel», «Túnel cuya declaración cambió» y «Listar los túneles», con el panel cerrado a mano, el mismo contenedor vuelto a arrancar y uno recreado.
- [ ] 5.6 Integración con Docker real y un bastión de prueba: abrir, cortar el bastión y volver, dos túneles, cerrar uno, un script, y un ciclo en remoto. Verificación: los tests en verde.
- [ ] Tests: internal/catalog/tunnels_test.go
- [ ] Tests: internal/workspace/tunnel_test.go
- [ ] Tests: internal/workspace/knownhosts_test.go
- [ ] Tests: internal/commands/tunnel_test.go
- [ ] Tests: internal/cli/testdata/script/tunnel.txtar
- [ ] Tests: internal/cli/testdata/integration-open/tuneles.txtar

## 6. Control y manager

- [ ] 6.1 Sección `servicios` del control, con sus acciones, la salida y la confirmación de vaciar, y la barra de siete secciones en 80 columnas. Verificación: tests de «Servicios en el control» y «Acciones de un servicio en el control», también con el mouse.
- [ ] 6.2 Sección `túneles`, con la confirmación de producción y el encabezado en rojo. Verificación: tests de «Túneles en el control», también con el mouse.
- [ ] 6.3 El control reabre los túneles que no son de producción cuando el contenedor arrancó otra vez, el mismo u otro, y hay una terminal conectada; una sola vez, y ofrece los de producción. Verificación: tests de «Volver a abrir los túneles», con un control que se abre después del arranque.
- [ ] 6.4 Los tabs de la ventana en rojo con un túnel de producción, y su color al cerrarlo o al salir el control. Verificación: tests con un `kitty` falso en un `PATH` aislado (AGENTS.md §4), con un tab de worktree, uno abierto después y uno del usuario, que no se pinta.
- [ ] 6.5 La señal en la lista y en la vista previa del manager, leída con el estado del workspace. Verificación: tests de «Producción en la lista», con el workspace apagado y con un registro de otro arranque.
- [ ] 6.6 Editar servicios y túneles desde el menú de un proyecto. Verificación: tests de «Editar servicios y túneles desde administrar».
- [ ] Tests: internal/tui/control_services_test.go
- [ ] Tests: internal/tui/control_tunnels_test.go
- [ ] Tests: internal/tui/control_mouse_test.go
- [ ] Tests: internal/sys/terminal/kitty_tab_test.go
- [ ] Tests: internal/commands/workspace_list_test.go
- [ ] Tests: internal/tui/view_test.go
- [ ] Tests: internal/tui/admin_projects_test.go

## 7. Cierre

- [ ] 7.1 Suite completa: `CGO_ENABLED=0 go build ./...`, `go test ./...`, `gofmt -l $(git ls-files -co --exclude-standard '*.go')` vacío y `go vet ./...`. Verificación: todo en verde, anotado en handoff.md.
- [ ] 7.2 Validación en vivo con el usuario, un paso a la vez: declarar PostgreSQL y usarlo desde la aplicación; abrirlo con un cliente gráfico; un servicio que no arranca como root (su Oracle); un túnel con su bastión; un script suyo; uno de producción, con la confirmación y el rojo; recrear con túneles abiertos; y servicios y túneles en remoto. Verificación: cada paso confirmado por el usuario en handoff.md.
- [ ] 7.3 Estados de los ADRs: 0049 y 0050 aceptados, y 0004 y 0006 reemplazados en parte. Verificación: los cuatro encabezados y el índice de docs/ARCHITECTURE.md.
- [ ] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [ ] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [ ] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [ ] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
