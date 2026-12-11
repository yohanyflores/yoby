# Tareas

## 0. Revisión de la planificación

- [x] 0.1 El revisor confirma los ajustes restantes de H4 y H5 en el contrato de sesión y sus pruebas. Registra el dictamen en `handoff.md` y confirma el cierre de los hallazgos bloqueantes e importantes antes de implementar.

## 1. Experiencia y montaje

- [x] 1.1 Incorporar Git desde el snapshot fijado para `amd64` y `arm64`. Preparar `/workspace/lanes` y declarar la capacidad de worktrees relativos. Añadir en `.github/workflows/experience.yml` una comprobación por arquitectura de la etiqueta, `git --version` y un worktree relativo antes de publicar el manifiesto.
- [x] Tests: internal/experience/experience_test.go
- [x] Tests: internal/cli/experience_integration_test.go
- [x] 1.2 Añadir `lanes/` a la preparación y al Compose generado. Cubrir permisos, rutas con enlaces, estructura anterior, bind de solo lectura o de otra raíz, e imagen real antigua con registro compatible. Comprobar el rechazo en `open` y `attach` y la conservación de los worktrees en una recreación explícita.
- [x] Tests: internal/workspace/create_test.go
- [x] Tests: internal/workspace/open_test.go
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/sys/docker/docker_test.go
- [x] Tests: internal/cli/testdata/integration-open/open-recreate.txtar
- [x] 1.3 Verificar compatibilidad de los destinos de `experience upgrade` y `rollback` en revisión y aplicación. Probar que se puede volver a una imagen anterior en un workspace sin repos convertidos y que, después de cerrar la última lane, un Git antiguo ya es incompatible. Verificar el rechazo con y sin `--yes`, la conservación del contenedor y el registro y el candado compartido con las mutaciones de lanes.
- [x] Tests: internal/commands/experience_test.go
- [x] Tests: internal/cli/testdata/integration-open/experience-upgrade.txtar

## 2. Observación y operaciones Git

- [x] 2.1 Añadir la observación de Git con resultados tipados y los pasos serializables de creación y retiro. Probar rutas con espacios, HEAD separado, operaciones Git en curso, entradas bloqueadas o sin su checkout y rutas ajenas. Verificar con Git antiguo el diagnóstico al observar un repo convertido y detectar archivos ignorados con la configuración de usuario que los oculta.
- [x] Tests: internal/sys/git/git_test.go
- [x] Tests: internal/plan/plan_test.go
- [x] Tests: internal/sys/local/executor_test.go
- [x] 2.2 Planear la creación y reapertura como datos en el slice de workspace. Probar base por repo, repo sin commits, revisión `--from` que empieza por guion, ausencia de seguimiento remoto, colisión con la ref `lane`, ramas ocupadas y ramas faltantes al retomar. Comprobar que al fallar el segundo repo tanto en alta como en reapertura se revierten solo los worktrees nuevos seguros y se conservan las refs previas.
- [x] Tests: internal/workspace/lane_test.go
- [x] Tests: internal/commands/lane_test.go
- [x] 2.3 Implementar la consulta a partir de las rutas registradas, incluidos worktrees manuales, completos o parciales. Cubrir ramas conservadas sin checkout, repos faltantes, orden estable, estado no interactivo y consulta sin Docker.
- [x] Tests: internal/workspace/lane_test.go
- [x] Tests: internal/commands/lane_test.go

## 3. Sesiones y CLI

- [x] 3.1 Compartir la preparación de `open` con `lane open`. Probar que un contenedor detenido sin montaje o una base inválida con clones existentes fallan antes del arranque, que un contenedor arrancando espera el estado listo y que un fallo de arranque preserva las ramas. Probar repos añadidos con contenedor listo, un contenedor ajeno y dos raíces que compiten por el mismo candado.
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/commands/lane_test.go
- [x] 3.2 Compartir el lanzamiento de terminal de `open` con `lane open`. Probar identidad gráfica en kitty y ghostty, `attach --lane` con Git antiguo o una lane cerrada o alterada, y sesión sin colisión con la principal. Para `attach --lane` y `lane open --here`, verificar que la conexión final usa solo la instancia viva y omite `--create`. Simular una terminal tardía con caché, una sesión con prefijo parecido y una reapertura concurrente. Cubrir el nombre largo válido, el layout, la liberación del candado y una sesión que ya no existe. Tras cerrar con el contenedor apagado, probar apertura nueva y `--resume`, sesión viva huérfana y fallo de limpieza antes de crear worktrees.
- [x] Tests: internal/terminal/terminal_test.go
- [x] Tests: internal/commands/lane_test.go
- [x] Tests: internal/workspace/open_test.go
- [x] Tests: internal/sys/local/executor_test.go
- [x] Tests: internal/cli/open_integration_test.go
- [x] 3.3 Comprobar todos los repos, esperar el cierre efectivo de la sesión y repetir la observación antes de retirar los worktrees. Probar archivos de trabajo ocultos por `status.showUntrackedFiles=no` o por configuración de submódulos, bisect con árbol limpio, HEAD separado, rutas ajenas, registro sin checkout, Docker indisponible, contenedor ajeno y fallo al detener zellij. Simular cambios al terminar la sesión. Cubrir cierre sin arrancar el contenedor, ramas conservadas y reintento después de un fallo parcial.
- [x] Tests: internal/workspace/lane_test.go
- [x] Tests: internal/commands/lane_test.go
- [x] 3.4 Exponer los comandos de lanes y `attach --lane` desde la fachada. Probar flags incompatibles, errores con código estable, `lane list` vacío, cierre parcial con JSON y avisos del arranque en JSON y por stderr con `--here`. Documentar la migración y cómo usar el checkout de la lane cuando una tarea importada de mise tenga un directorio fijo.
- [x] Tests: internal/cli/cli_test.go
- [x] Tests: internal/cli/testdata/script/lanes.txtar

## 4. Integración y cierre

- [x] 4.1 Probar un workspace con dos repos y dos lanes desde el CLI y el contenedor. Tras habilitar el formato relativo, detectar un worktree manual creado dentro del contenedor y validar los enlaces en ambos entornos, también tras recrearlo. Probar cierre y `--resume`, ignorar `mise.toml` y `mise-tasks/` en la lane y ejecutar una tarea importada desde su checkout aprobado. Correr las pruebas con Docker del target y verificar zellij sin abrir terminales del escritorio.
- [x] Tests: internal/cli/open_integration_test.go
- [x] Tests: internal/cli/testdata/integration-open/lanes.txtar
- [x] 4.2 Ejecutar `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, el control de `gofmt` del repositorio, la suite de integración optativa y `mise exec -- openspec validate lanes --strict`. Anotar los resultados en el handoff.
- [x] 4.3 Actualizar el mapa de arquitectura y el roadmap antes de archivar. Ajustar las referencias a L1 para describir el layout de zellij y el alcance de la terminal entregados, y dejar el diseñador y Docker de pruebas como trabajo futuro. Registrar la aceptación del ADR-0017 al cierre y revisar el estado de los ADR-0001 y ADR-0004 por la ampliación de alcance y montajes.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
