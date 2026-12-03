# Tasks

> **Reglas para todo el cambio:**
> - Ningún agente ejecuta `kitty` ni `ghostty` reales. Todo test que pueda lanzar una terminal usa el `PATH` aislado de `internal/cli/isolatedpath_test.go` (AGENTS.md §4). La verificación en vivo es la tarea 9.4 y la hace el usuario.
> - Los grupos 3 a 6 agregan el motor nuevo **junto** al anterior, y el grupo 7 borra el anterior. Así cada grupo termina con `go build ./...` y `go test ./...` en verde.
> - Ningún test borra contenedores ni imágenes que no haya creado él mismo: los de integración usan nombres únicos por ejecución y limpian por etiqueta.

## 1. Decisiones y comprobación previa

- [x] 1.1 Sumar el ADR-0013 a la tabla de `docs/ARCHITECTURE.md` §6 con "(propuesto)" y a la lista de `AGENTS.md` §1; verificar que los enlaces de `proposal.md` y `design.md` apuntan a archivos existentes.
- [x] 1.2 Comprobar con el Docker y el plugin de compose de esta máquina, y una imagen de prueba basada en `debian:trixie-slim` con un usuario `yoby` de UID 1000, los supuestos de `design.md`:
  - `docker compose -p <p> -f compose.json --env-file <vacío> --project-directory <d>` lee un archivo JSON generado; con una raíz que contiene `$`, los valores escapados como `$$` y un `.env` en la carpeta del proyecto, los `Mounts[].Source` del contenedor creado (`docker inspect`) son las rutas literales y no se usó ese `.env` (`docker compose config` no sirve: vuelve a mostrar `$` como `$$`);
  - `up -d --wait` espera a que el *healthcheck* pase, y `--wait` respeta un `healthcheck` que comprueba un archivo;
  - `up -d --no-recreate` arranca un contenedor detenido y **no** recrea uno en marcha aunque cambien la imagen o la configuración; `--force-recreate` sí lo recrea;
  - `bind.create_host_path: false` hace fallar `up` si falta la carpeta de origen, sin crearla;
  - `pull_policy: never` falla si la imagen no existe, sin descargar nada;
  - las etiquetas del servicio llegan al contenedor, `com.docker.compose.project` vale el nombre del proyecto, y `docker inspect` da `Config.Image` y `State.Health.Status` (`starting` mientras el *entrypoint* ajusta, `healthy` después);
  - el *entrypoint* de `design.md` (IDs cambiados solo en `/etc/passwd` y con `groupmod`, sin `usermod`, y `chown` con la poda de los puntos de montaje de `/proc/self/mountinfo`), en tres casos (solo cambia el UID, solo cambia el GID, cambian los dos): deja a `yoby` con esos IDs, le da la propiedad del home y de los padres, y **no** cambia el dueño de una carpeta montada con el UID o el GID anteriores ni el de su archivo, tampoco de una montada bajo el home; comprobar también que `groupmod -g` no cambia el dueño de ningún archivo;
  - `docker image rm <referencia>` sin forzar: quita solo esa referencia si la imagen tiene otras, borra la imagen si era la última, y qué error da si otro contenedor la usa; y cómo leer a qué ID apunta una referencia (`docker image inspect`);
  - `docker exec -it --user yoby -w <dir>` abre con el UID ajustado, `HOME=/home/yoby` y las variables del servicio;
  - la versión mínima de compose que soporta `--wait`, `create_host_path` y `pull_policy`, y si el plugin se encuentra sin `docker-compose` en el `PATH`;
  - qué binarios del sistema necesita ahora el motor en el `PATH`, para la lista del `PATH` aislado (grupo 7).

  Anotar cada resultado en **Hallazgos** de `handoff.md`. Si un supuesto no se cumple, anotarlo, no seguir con el grupo 2 y avisar al usuario, porque cambia el diseño y le toca al planificador.

## 2. Imagen de experiencia

- [x] 2.1 Escribir `experience/entrypoint.sh` según `design.md` §*Entrypoint* (borrar la marca; si `YOBY_UID` o `YOBY_GID` difieren, cambiar los IDs solo en `/etc/passwd` y con `groupmod`, sin `usermod`; `find -xdev` podando los puntos de montaje y filtrado por el dueño anterior; crear la marca y `exec sleep infinity`), y ajustar `experience/Dockerfile` (`COPY` a `/usr/local/bin/yoby-entrypoint`, `USER root`, `ENTRYPOINT` y `LABEL dev.yoby.experience.contract`). Fijar la versión del contrato en `internal/experience` y comprobar en su test que coincide con la del `Dockerfile`. Verificar con `experience/build.sh` que la imagen se construye y que `docker run` sin las variables no ajusta nada.
- [x] 2.2 Test de integración del UID ajustado (`design.md` §Tests), en sus tres casos: solo UID, solo GID y los dos, con una carpeta montada fuera del home y otra bajo el home. Verificar los escenarios "UID distinto del de la imagen" y "Padres con el UID ajustado" de `experiencia`, y que ninguna carpeta montada ni sus archivos cambiaron de dueño. Solo corre con `YOBY_INTEGRATION=1` y limpia sus contenedores.
- [x] Tests: internal/experience/experience_test.go
- [x] Tests: internal/cli/experience_integration_test.go

## 3. Adaptador de Docker

- [x] 3.1 En `internal/sys/docker`: comprobar el plugin de compose (`docker compose version`), `compose up` con los argumentos de `design.md` (`-p`, `-f`, `--project-directory`, `-d`, `--wait`, `--no-recreate` o `--force-recreate`) y sin las variables `COMPOSE_*` del entorno, `--env-file`, eliminar un contenedor, eliminar una referencia de imagen sin forzar (distinguiendo "la usa otro contenedor") y leer las etiquetas de una imagen. Verificar los argumentos y el entorno con un `docker` falso en un `PATH` temporal.
- [x] 3.2 Mover a `internal/sys/docker` la sesión interactiva de `internal/sys/devcontainer` (señales, código de salida y `AttachError`) para `docker exec -it --user yoby -w <dir> <contenedor> zellij attach --create <ws>`, sin borrar todavía la de `devcontainer`; verificar con un `docker` falso los argumentos, el reenvío de `SIGTERM` y `SIGHUP`, y que un código distinto de 0 da `AttachError`.
- [x] 3.3 Hacer que la búsqueda de contenedores por etiquetas devuelva también la referencia de imagen (`Config.Image`) y el estado del *healthcheck* (`State.Health.Status`, vacío si no tiene); verificarlo en el test de `parseInspectOutput`, con y sin *healthcheck*.
- [x] Tests: internal/sys/docker/docker_test.go

## 4. Plan y ejecutor

- [x] 4.1 Sumar a `internal/plan` `ComposeUpStep`, `ContainerRemoveStep` e `ImageRemoveStep`, y un `AttachStep` para `docker exec` (contenedor, usuario, carpeta de trabajo y sesión), sin quitar todavía los pasos de H2b; verificar que se serializan y se leen de vuelta sin pérdida.
- [x] 4.2 Ejecutar los pasos nuevos en `internal/sys/local`: `ImageRemoveStep` comprueba antes que la referencia siga apuntando a alguno de los IDs observados (si no, no borra y avisa) y convierte "la usa otro contenedor" en aviso y no en error, y `ComposeUpStep` no tiene deshacer; verificar con un `docker` falso que se invocan en orden, los dos avisos, y que con la referencia reasignada no se ejecuta `image rm`.
- [x] Tests: internal/plan/plan_test.go
- [x] Tests: internal/sys/local/executor_test.go

## 5. Núcleo del workspace

- [x] 5.1 En `internal/workspace`, generar `.yoby/compose.json` y `.yoby/compose.env` (vacío) según `design.md` §Configuración de compose, con el nombre de proyecto `yoby-<uid>-<ws>`, cada `$` escapado como `$$` y el hash sin la etiqueta `yoby.config`; verificar contra archivos de referencia (sin repositorios, con dos y con una raíz que contiene `$`) en `internal/workspace/testdata/`, que el hash no cambia si solo cambia el ID de la imagen, y que los cinco montajes llevan `create_host_path: false`.
- [x] 5.2 Plan de `open` sin runtime y con el motor nuevo (`design.md` §Plan del target), con `ContainerRemoveStep` e `ImageRemoveStep` solo si hay un contenedor anterior y `--recreate`, e `ImageRemoveStep` solo si su `Config.Image` empieza con `vsc-`, con la referencia y los IDs de imagen observados (un solo paso por referencia, después de quitar todos los contenedores anteriores); y el plan de `attach` con el `AttachStep` nuevo y el contenedor que se le pasa. Verificar el plan con y sin repositorios que clonar, con y sin contenedor anterior (con referencia `vsc-…` y con otra), y con `--recreate`.
- [x] 5.3 Funciones puras que clasifican los contenedores encontrados por etiquetas (del proyecto, del motor anterior o ninguno), eligen el contenedor listo para conectarse (del proyecto, en marcha y `healthy`) y comparan el desactualizado por `Image` y `yoby.config`. Verificar cada caso, incluidos uno en marcha pero `starting` y uno detenido, y que un UID distinto del de la imagen no da aviso.
- [x] Tests: internal/workspace/open_test.go

## 6. Comandos

- [x] 6.1 `yoby open` con el motor nuevo: el plugin de compose después de Docker y antes de la imagen (`docker.compose_unavailable`); el contrato de la imagen después de la imagen (`experience.image_incompatible`); `workspace.legacy_container` al final de las comprobaciones (sin `--recreate`); el aviso de desactualizado sin `yoby.image`; después de aplicar el plan del target, volver a observar y usar el contenedor listo para el resultado y, con `--here`, para el plan del host (`docker.error` si no lo hay); y el resultado sin runtime. Verificar con aplicadores y observaciones de prueba los escenarios "Docker sin el plugin de compose", "Imagen de una versión anterior" (sin borrar el contenedor anterior), "Contenedor anterior sin --recreate", "Contenedor anterior detenido", "Recrear y conectarse" (el `AttachStep` lleva el ID nuevo) y "Resultado en JSON", y que las comprobaciones de H2b siguen en su orden.
- [x] 6.2 `yoby attach` con el `AttachStep` nuevo, el contenedor listo y sin exigir runtime ni `.yoby/devcontainer.json`; verificar "Contenedor detenido" y "Contenedor arrancando" (`workspace.not_running`, sin ejecutar nada) y que el plan tiene un solo `AttachStep` con el contenedor elegido.
- [x] Tests: internal/commands/open_test.go

## 7. Quitar el motor anterior

- [x] 7.1 Borrar `internal/sys/devcontainer`, `internal/sys/download`, `internal/target/runtime.go`, `internal/sys/local/runtime.go` y sus tests, `RuntimeInstallStep`, `DevcontainerUpStep`, el `AttachStep` de H2b, la generación de `devcontainer.json` y los códigos `runtime.*`; quitar los dos paquetes de la lista blanca del test de fronteras. Verificar que `CGO_ENABLED=0 go build ./...`, `go vet ./...` y `go test ./...` pasan, y que `grep -rn "devcontainer\|runtime\." internal/ cmd/` solo encuentra la spec de "Configuración generada por yoby" y su test.
- [x] 7.2 Quitar del `PATH` aislado los binarios que el motor ya no necesita, según la tarea 1.2; verificar que los tests de `internal/cli` pasan con la lista nueva.
- [x] Tests: internal/archtest/archtest_test.go
- [x] Tests: internal/cli/isolatedpath_test.go

## 8. Integración

- [x] 8.1 Actualizar `internal/cli/open_integration_test.go` y `internal/cli/testdata/integration-open/` al motor nuevo: quitar la caché de descargas y el seguimiento de imágenes `vsc-yoby-*`, y sumar los escenarios "Proyecto después de abrir", "Imágenes después de abrir", "Repositorio con su propio compose", "Contenedor anterior sin --recreate", "Contenedor anterior detenido" y "Reemplazar el contenedor anterior" (contenedor simulado con `docker create` y las etiquetas, e imagen `vsc-…-uid` etiquetada por el test), "Recrear y conectarse" (bajo un PTY, como "Sin terminal gráfica" en H2b), "Proceso inmediato" y "Primera apertura en la máquina" de `targets`. Verificar con `YOBY_INTEGRATION=1 go test -count=1 ./internal/cli/` que pasan y que no quedan contenedores ni imágenes del test.
- [x] 8.2 Revisar los escenarios de `internal/cli/testdata/script/` que dependían del runtime o de `devcontainer` y ajustarlos; verificar con `go test ./internal/cli/`.
- [x] Tests: internal/cli/open_integration_test.go
- [x] Tests: internal/cli/e2e_test.go

## 9. Documentación y verificación en vivo

- [x] 9.1 `docs/ARCHITECTURE.md`: componentes, diagramas y tabla de paquetes con compose en lugar del CLI de devcontainer y sin runtime; verificar que sigue entre 1 y 2 páginas y que el diagrama Mermaid se renderiza.
- [x] 9.2 `AGENTS.md`: §2 reconoce `Reemplazado en parte por` en el `Estado` de un ADR (como ya usa el ADR-0003); §3.5 lista `docker compose` en lugar de `devcontainer`; §4 quita las dos trampas del CLI de devcontainer y suma las transversales que encontró la tarea 1.2. Verificar que §4 sigue en unas 20 líneas.
- [x] 9.3 `docs/GLOSARIO.md`: revisar los términos que nombran el runtime o el CLI de devcontainer; verificar con `grep -n -i "devcontainer\|runtime" docs/GLOSARIO.md`.
- [x] 9.4 Verificación en vivo, **a cargo del usuario**, con un workspace de prueba y la imagen nueva (`experience/build.sh`): `yoby open <ws>` abre la ventana de kitty conectada a la sesión; con `terminal = "ghostty"` en `local.toml`, `yoby open <ws>` abre ghostty conectada al mismo contenedor; `yoby open <ws> --recreate` crea un contenedor nuevo y se conecta. No hay migración desde H2b, que nunca se desplegó (9.5). Después, el usuario borra a mano lo que dejó H2b en su máquina (`design.md` §Migration Plan, pasos 2 a 4) y la imagen `localhost/yoby/experience:h2b`. El implementador lo deja indicado en `handoff.md` y se detiene hasta que el usuario lo confirme. *Confirmada por el usuario el 2026-12-02: kitty y ghostty se conectaron al contenedor de `mig`, también después de `--recreate`.*
- [x] 9.5 Quitar el soporte de los contenedores de H2b (decidido por el usuario el 2026-12-02: H2b nunca se desplegó). Sale el requisito "Contenedor del motor anterior" y `workspace.legacy_container`; salen `ContainerRemoveStep`, `ImageRemoveStep`, `docker.RemoveContainer`, `docker.RemoveImageRef`, `ErrImageInUse` y `ContainerInfo.ImageRef`; sale el mecanismo de avisos del ejecutor, que solo usaba `ImageRemoveStep` (`WarningsError` y los `Warnings` de `StepError` y `CleanupError`); y sale `open-legacy.txtar`. `open` y `attach` buscan los contenedores con la etiqueta del proyecto de compose (`workspace.ProjectContainerLabels`). Actualizar `design.md`, la propuesta, las specs del cambio, el ADR-0013 y `docs/ARCHITECTURE.md`. Verificar con `go test ./...`, la integración contra Docker real y `openspec validate --strict`.
- [x] 9.6 `experience/build.sh` construye sin la atestación de procedencia (`--provenance=false`), que cambiaba el ID de la imagen en cada build y dejaba desactualizados todos los contenedores aunque la imagen fuera idéntica (apareció en la 9.4). `TestIntegrationOpen` reconstruye dos veces y exige el mismo ID; con la atestación, falla.

## 10. Cierre

- [x] 10.1 Correr `gofmt -l .` (vacío), `go vet ./...`, `CGO_ENABLED=0 go build ./...`, `go test -count=1 ./...` y `YOBY_INTEGRATION=1 go test -count=1 ./...`, y `mise exec -- openspec validate motor-docker --strict`; anotar los resultados en `handoff.md`.
- [x] 10.2 Estados de los ADRs al archivar: ADR-0013 → `Aceptado`; ADR-0012 → `Reemplazado por ADR-0013`; ADR-0003 → `Aceptado · Reemplazado en parte por ADR-0012 y ADR-0013`; ADR-0004 → `Aceptado · Reemplazado en parte por ADR-0013`; y quitar "(propuesto)" en `docs/ARCHITECTURE.md` §6.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí

## Workflow follow-up

- En `docs/ROADMAP.md`, marcar H2c como archivado y H3 como siguiente, y cerrar la pregunta del reemplazo parcial de ADRs (ya resuelta con `Reemplazado en parte por`).
- Archivar el cambio con `/openspec-archive-change motor-docker` cuando la revisión independiente esté registrada.
