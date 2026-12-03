# Handoff: motor-docker

## Estado
- **Tarea:** todas las tareas hechas y commiteadas (`bf66929`); la 9.4 la confirmó el usuario el 2026-12-02 (kitty y ghostty conectadas al contenedor de `mig`, también tras `--recreate`). Revisión de la 9.6 y del cierre aprobada por agy. Archivado el 2026-12-02.
- **Agente y fecha:** claude-code/opus-5.5:implementador, 2026-12-02.
- **Verificación (10.1, 2026-12-02):** `gofmt -l` sobre los `.go` versionados vacío (lista dos archivos de `.home/`, excluida por `.git/info/exclude`), `go vet ./...`, `CGO_ENABLED=0 go build ./...`, `go test -count=1 ./...`, `YOBY_INTEGRATION=1 go test -count=1 ./...` (Docker 29.10, compose 5.8) y `openspec validate motor-docker --strict` pasan, sin restos del test. Después de la 9.6, `TestIntegrationOpen` pasa y muere la mutación que devuelve la atestación.
- **Fuera del cambio:** `.devcontainer/` (fast-track de tooling, en `544977b`).

## Roles
- **Planificador:** claude-code/opus-5.5 (high). **Revisor de la planificación:** Codex.
- **Implementador:** claude-code/opus-5.5 (asignado por el usuario el 2026-12-01).
- **Revisor de la implementación:** Codex (reasignado por el usuario el 2026-12-01) para los grupos 3 a 6. **Revisión del código del cambio completo:** agy (asignado por el usuario el 2026-12-02).

## Próximo paso
Archivado en `openspec/changes/archive/2026-12-02-motor-docker/`, con las specs sincronizadas (2026-12-02). El usuario commitea. El usuario ya recreó `mig` y borró lo que dejó H2b y `:h2b`.

## Revisiones
El detalle de cada ronda está en el historial de git de este archivo (hasta `a594b6f`).
- **Planificación (Codex):** siete hallazgos, aceptados en dos rondas. Los contratos durables están en el ADR-0013.
- **Implementación, grupos 3 a 6:** una revisión de claude-code y cinco rondas de Codex, la última con "correcciones aceptadas". Resultado: clasificación de errores de Docker por el diagnóstico principal; consulta acotada y cancelable a `docker info` (`probeDaemon`) tras fallar `compose up` o el `inspect` agrupado; `open` elige el contenedor listo después de aplicar. Cada caso tiene test y mutación que muere. (La limpieza de la imagen de H2b y los avisos del ejecutor que salieron de esas rondas se quitaron en la 9.5.)

## Hallazgos
- **Tarea 1.2** (Docker 29.10, compose 5.8, almacén de containerd):
  - La interpolación y el `.env`, `docker exec` en `starting` y `--no-recreate` → AGENTS.md §4 (9.2).
  - `--env-file` vacío y `$$`; `create_host_path: false` y `pull_policy: never` → los fijan los golden de `internal/workspace/testdata/` y la integración.
  - El `Image` de un contenedor es el `Id` de `image inspect` → lo comprueba `checkproject` en `internal/cli/open_integration_test.go`.
  - Versión mínima (Docker Engine 25, compose v2.24.0, por `start_interval`) → ADR-0013, "Dependencias del target" (10.2).
- **Trampa de `find`:** `,` tiene menos precedencia que `-o`; hay que agrupar las ramas UID y GID después de la poda → la cubre el test 2.2 y está en AGENTS.md §4.
- **Mensajes del cliente Docker 29:** socket inexistente → `failed to connect to the docker API at …`; acceso denegado → `permission denied while trying to connect to the docker API …`; Compose v2 envuelve el diagnóstico con `unable to get image '…': `. Están cubiertos por tests de `internal/sys/docker` y en AGENTS.md §4.
- **docker-in-docker del devcontainer:** necesita `iptables-nft` en este kernel; el arreglo vive solo en el contenedor → AGENTS.md §4. Si se repite, llevarlo a `.devcontainer/post-create.sh`.
- **`build.sh` cambiaba el ID de la imagen en cada build**, aunque nada cambiara: buildx agrega por defecto una atestación de procedencia con la hora. Con eso, cada build (y cada corrida de la integración) marcaba como desactualizados todos los contenedores; apareció en la 9.4 → arreglado en la 9.6 (`--provenance=false`), con comentario en `experience/build.sh` y aserción en `TestIntegrationOpen`. La integración igual reetiqueta `:dev` mientras corre (aviso I1 al inicio del test): no correrla mientras se usa yoby en la misma máquina.
- **`Reemplazado en parte por`:** ya se usa (ADR-0003 → ADR-0012); formalizado en AGENTS.md §2 (9.2).

## Decisiones menores
- **Sin soporte de H2b** (decidido por el usuario el 2026-12-02, tareas 9.4 y 9.5): H2b nunca se desplegó, así que no se detectan ni se reemplazan sus contenedores, y la 9.4 no prueba ninguna migración. yoby solo mira los contenedores del proyecto de compose; lo que quede de H2b se borra a mano (`design.md` §Migration Plan).
- Proyecto `yoby-<uid>-<ws>`; configuración en JSON; `--wait` espera el *healthcheck*.
- *Healthcheck* (decidido por el usuario): `test -f /run/yoby/ready`, `interval: 30s`, `start_period: 60s`, `start_interval: 1s`, `retries: 3`.
- El grupo 5 avanzó sin esperar la revisión de los grupos 3 y 4 (decidido por el usuario).
- La imagen de H2b está respaldada como `localhost/yoby/experience:h2b`. La 9.4 ya no la usa: se borra al limpiar lo que dejó H2b.
- El test 2.2 construye su propia referencia (`localhost/yoby/experience-it:<ejecución>`) y no toca `:dev`.
- El *entrypoint* rechaza `YOBY_UID`/`YOBY_GID` no numéricos y escapa los metacaracteres de glob de los montajes.
- `ImageLabels` parsea el JSON completo, porque la imagen de H2b no tiene etiquetas.
- `workspace.Container` es el contenedor observado en el núcleo; `commands` lo convierte en el borde.
- `compose.json`: los cinco montajes de H2b en el mismo orden y `YOBY_UID`/`YOBY_GID` del usuario del target. El hash no incluye `yoby.config` ni el ID de la imagen. Las referencias se regeneran con `YOBY_UPDATE_GOLDEN=1`.
- Orden de `open`: Docker → compose → imagen → contrato → lock → contenedores → plan. El estado `running`/`started` exige el mismo ID antes y después de aplicar.
- `attach`: "listo" significa del proyecto, en marcha y `healthy`. Sin *healthcheck* → `workspace.not_running`.
- `probeDaemon` tiene un plazo de 5 s. Si se agota, se conserva el diagnóstico original. Codex lo verificó también con `DOCKER_HOST=ssh://…`.

- **7.1:** el plan del motor de compose quedó como `PlanOpen`/`OpenPlanInput`/`OpenPlanResult` y `PlanAttach` en `internal/workspace/compose.go`, y el paso como `AttachStep` (kind `attach`). `local.AttachError` es alias de `docker.AttachError`, sin traducción. `OpenObservation` perdió `ConfigExists`. El caso "solo falta el segundo repositorio, no cambia la rama del principal" se portó al plan nuevo (`TestPlanOpenOnlySecondRepoMissing`). `TestAttachStepJSONLiteral` fija el kind `attach`. Los comentarios que nombraban el CLI de devcontainer hablan ahora del "motor anterior (H2b)".

- **7.2:** `tar` y `gzip` salen del `PATH` aislado; un subtest de `TestIsolatedPathGuard` exige que no estén (ni `node`).
- **8.2:** ningún script de `internal/cli/testdata/script/` dependía del runtime ni de devcontainer (no cambiaron desde H2b). Se sumó el escenario "Docker sin el plugin de compose" a `open-errores.txtar`, con el comando `fakedocker sin-compose` en `e2e_test.go` (Docker responde y `compose` no existe), porque el Docker real del host tiene el plugin. Ese escenario destapó que el mensaje de `docker.compose_unavailable` repetía "no está disponible"; arreglado en `internal/commands/open.go`, con aserción en `TestOpenComposeEngineChecks`.

- **8.1:**
  - Sin caché de descargas ni seguimiento de imágenes derivadas: la limpieza es por proyecto de compose (`docker compose -p … down`, más la red `<proyecto>_default`) y por etiqueta.
  - `assertNoLeftovers` comprueba al final que no quede nada.
  - "Directorio inicial" se comprueba bajo PTY leyendo `/proc/<pid>/cwd` de los procesos de zellij (la mutación sin `-w` lo detecta).
  - "Recrear y conectarse" también corre bajo PTY.
  - `rebuildchangedimage` copia todo `experience/`, porque el Dockerfile ahora copia el *entrypoint*.
  - `TestIntegrationGuardsAndDerivedImageFilter` pasa a `TestIntegrationGuards`.
- **"Proceso inmediato" en la integración** solo prueba con el UID del host, que aquí es 1000 como el de la imagen: no ejercita el ajuste. El ajuste con otros UID lo cubre `TestIntegrationExperienceUID` (con las variables del *entrypoint*, sin pasar por `yoby open`). Para probarlo por `yoby open` haría falta un host con otro UID; candidato para la 9.4.

- **9.1 a 9.3:**
  - `docs/ARCHITECTURE.md` cambia componentes, diagrama, tabla de paquetes, invariantes y el flujo de `open` al motor de compose, con un tamaño similar al anterior.
  - El Mermaid no se pudo renderizar localmente: no hay `mmdc`, y no se mandó el contenido a ningún servicio. Queda por verificar con los links de Kroki que generó el implementador, o en GitHub.
  - `AGENTS.md`: §2 suma `Reemplazado en parte por`; §3.5 usa `docker compose`; §4 pierde las dos trampas del CLI de devcontainer y suma cinco (19 líneas).
  - `docs/GLOSARIO.md` no nombraba el runtime ni el CLI de devcontainer: sin cambios.

## Descartado
- Watcher de señales y tab de control: fuera del cambio.
- Reconocer el envoltorio de Compose v2 por su texto: se reemplazó por la consulta al daemon, porque compose mezcla líneas de progreso y cambia la redacción según la versión.

## Preguntas para el usuario
- Ninguna por ahora.

## Revisión del código del cambio (agy)

- **Fecha:** 2026-12-02
- **Veredicto:** **requiere cambios** (tres hallazgos `[P2]` y dos `[P3]`; sin hallazgos `[P1]`).

### Hallazgos

1. **`[P2]` `docker.unavailable` se pierde si Docker cae al aplicar el plan o al re-observar después de levantar**
   - **Dónde:** `internal/commands/open.go:554-559` (`mapTargetApplyError`) y `internal/commands/open.go:412-416` (`openAt`, segunda llamada a `dockerFindContainers`).
   - **Escenario que falla:** Si el daemon de Docker deja de responder durante `ContainerRemoveStep`, `ImageRemoveStep` o `ComposeUpStep` (donde `docker.ComposeUp` usa `probeDaemon` y `local.runImageRemoveStep` corta el plan devolviendo `ErrDockerUnavailable`), `mapTargetApplyError` devuelve `workspace.open_failed` en lugar de `docker.unavailable`. Lo mismo ocurre en `openAt:414`, que devuelve siempre `docker.error` aunque `afterContainers` falle con `local.ErrDockerUnavailable` (a diferencia de la primera observación en `open.go:334` y de `attachAt:536`).
   - **Propuesta:** En `mapTargetApplyError`, comprobar `errors.Is(err, local.ErrDockerUnavailable)` y devolver `WrapError(CategoryGeneral, "docker.unavailable", formatWorkspaceApplyError(err), err)` (conservando avisos previos y fallos de rollback). En `openAt:414`, mapear `local.ErrDockerUnavailable` a `docker.unavailable`. Agregar tests en `internal/commands/open_test.go`.

2. **`[P2]` Cancelación (`Ctrl-C` / `ctx.Err()`) mal clasificada en cuatro funciones de `internal/sys/docker`**
   - **Dónde:** `internal/sys/docker/docker.go:45-52` (`CheckAvailable`), `internal/sys/docker/compose.go:27-33` (`CheckCompose`), `internal/sys/docker/docker.go:184-190` (`FindContainersByLabels`, fase `docker ps`) y `internal/sys/docker/compose.go:105-111` (`RemoveContainer`).
   - **Escenario que falla:** Si el usuario cancela el comando mientras corre `docker info`, `docker compose version`, `docker ps` o `docker rm -f`, `CheckAvailable` envuelve la terminación por señal como `ErrUnavailable` (sin `%w` de `ctx.Err()`), `CheckCompose` la envuelve como `ErrComposeUnavailable` (`docker.compose_unavailable`), y `ps`/`rm` no comprueban `ctx.Err() != nil` antes de clasificar `stderr` — en contraste con `imageError`, la fase `inspect` y `ComposeUp`, que sí priorizan `ctx.Err() != nil`.
   - **Propuesta:** Comprobar `if ctx.Err() != nil { return fmt.Errorf("docker <op>: %w", ctx.Err()) }` antes de clasificar `stderr` en esas cuatro funciones y cubrirlo con un test de cancelación (`FAKE_DOCKER_HANG=1`) en `internal/sys/docker/docker_test.go`.

3. **`[P2]` Interrupción durante el ajuste de UID/GID en el *entrypoint* deja el contenedor en estado intermedio irrecuperable al reintentar**
   - **Dónde:** `experience/entrypoint.sh:45-65`.
   - **Escenario que falla:** En el primer arranque con `YOBY_UID` o `YOBY_GID` distintos de `1000`, el *entrypoint* actualiza `/etc/group` y `/etc/passwd` (líneas 49–55) antes de ejecutar `find ... chown/chgrp` (líneas 62–64). Si el arranque se corta a mitad del `find` (por ejemplo, `Ctrl-C` durante `yoby open`), el contenedor queda detenido con `/etc/passwd` ya en `new_uid:new_gid` pero parte de `/home/yoby` o los padres todavía en `1000:1000`. En el siguiente `yoby open`, `compose up --no-recreate` arranca ese contenedor, `old_uid == new_uid && old_gid == new_gid` salta el ajuste, crea `/run/yoby/ready` y deja el contenedor `healthy` con carpetas que no pertenecen a `yoby`.
   - **Propuesta:** Ejecutar el `find ... chown -h "$new_uid" ... chgrp -h "$new_gid"` **antes** de `groupmod` y de `mv /etc/passwd.yoby /etc/passwd`. Como `find` usa los IDs numéricos y `id -u`/`id -g` leen `/etc/passwd`, el renombrado atómico de `/etc/passwd` al final funciona como punto de confirmación y un reintento completa el ajuste.

4. **`[P3]` `TestCheckCompose` fija `COMPOSE_PROFILES` pero no comprueba que `CheckCompose` lo filtre (mutante M8 sobrevive)**
   - **Dónde:** `internal/sys/docker/docker_test.go:355-363`.
   - **Escenario que falla:** El test declara `t.Setenv("COMPOSE_PROFILES", "db")` pero nunca inspecciona `<dir>/env`; si `CheckCompose` deja de pasar `composeEnv(os.Environ())`, el test sigue pasando.
   - **Propuesta:** Leer `<dir>/env` en `TestCheckCompose` y verificar que no contiene `COMPOSE_` (igual que `TestComposeUpWithoutComposeEnv`).

5. **`[P3]` Restos menores de código muerto de H2b**
   - **Dónde:** `internal/workspace/open.go:23-25` (`LabelImage = "yoby.image"`, sin usos) y `internal/commands/open_test.go:40-41,59,103-104` (`cacheDir` y `runtimeDir` sin usar en `openFixture`).
   - **Propuesta:** Eliminar `LabelImage` (ajustar el comentario de `LabelConfig`) y quitar esos campos sin uso de `openFixture`.

### Qué se verificó y cómo

- **Cumplimiento de las specs (`experiencia`, `targets`, `workspaces`):** revisión requisito por requisito y escenario por escenario contra implementación y tests. Todos los requisitos de los tres deltas tienen implementación y cobertura (con la salvedad conocida de `handoff.md` de que `Proceso inmediato` en `open.txtar` corre con UID 1000 del host y el ajuste a 1234 se prueba en `TestIntegrationExperienceUID`).
- **Reglas del proyecto (`AGENTS.md` §3.5):** `grep` de `"os/exec"` en producción confirmó que solo se importa en `internal/sys/*` (`docker`, `git`, `sshagent`, `terminal`); `go.mod` no incluye SDK de Docker ni `golang.org/x/crypto/ssh`; `internal/archtest` hace cumplir fronteras y exclusividad de ejecutores en `internal/commands`; el núcleo de `internal/workspace/compose.go` es puro.
- **Seguridad e integridad:**
  - *Entrypoint:* `groupmod -o -g` + reescritura atómica de `/etc/passwd` (sin `usermod`) y `find -xdev` con poda de `/proc/self/mountinfo` y agrupación `\( ... , ... \)`; verificado con `TestIntegrationExperienceUID` y con mutación M7 contra Docker real (salvo el orden de confirmación del hallazgo `[P2]` #3).
  - *Configuración literal:* `composeLiteral` escapa `$` → `$$` en `Image`, `Hostname`, `Labels` y `Volumes[].Source`; `.yoby/compose.env` vacío pasado con `--env-file`; `composeEnv` quita `COMPOSE_*`.
  - *Montajes:* exactamente los cinco bind mounts de la spec con `create_host_path: false`, verificados en los golden files y en `cmdCheckMounts` contra Docker real.
  - *Borrado seguro:* solo contenedores con las 3 etiquetas del workspace fuera del proyecto; `ImageRemoveStep` solo para referencias `vsc-…`, verificando `ImageIDs` antes de `docker image rm` sin `-f`. Además se probó contra Docker 29 real que `docker image rm` sobre una imagen en uso por un contenedor en marcha o detenido devuelve exactamente el formato que reconoce `isImageInUse`.
  - *Contenedor listo:* `ReadyContainer` exige proyecto correcto, `Running == true` y `Health == "healthy"`; `openAt` y `attachAt` no ejecutan nada si `!ok`.
- **Restos del motor anterior:** `grep -rn "devcontainer\|runtime\." internal/ cmd/` solo encontró `internal/cli/testdata/integration-open/open-devcontainer-ajeno.txtar`. `grep -n -i "devcontainer\|runtime" docs/GLOSARIO.md` sin coincidencias.
- **Integración y limpieza:** antes y después de correr la integración contra Docker real (29.10.0 / Compose 5.8.0), `assertNoLeftovers` y una verificación directa con `docker ps -a`, `docker network ls` y `docker image ls` confirmaron 0 contenedores, 0 redes y 0 imágenes `vsc-yoby-it*`/`experience-it*` residuales.
- **Documentación:** `docs/ARCHITECTURE.md` (137 líneas, tabla de paquetes coincidente 1:1 con `internal/archtest`, diagramas Mermaid válidos) y `AGENTS.md` (§2, §3.5 y §4 con 19 ítems) reflejan el código actual.

### Mutaciones dirigidas y resultados

Todas se hicieron respaldando el archivo en `/tmp` y restaurándolo con verificación `cmp` (sin usar `git restore`):

- **M1** (`internal/workspace/compose.go`, quitar escape `$` → `$$` en `composeLiteral`): **matada** por `TestRenderComposeJSONMatchesGolden/raíz_con_$`.
- **M2** (`internal/workspace/compose.go`, `ReadyContainer` acepta `starting`): **matada** por `TestClassifyAndReadyContainers` y `TestOpenComposeEngineChecks`.
- **M3** (`internal/sys/local/docker.go`, omitir comprobación de `ImageIDs` en `runImageRemoveStep`): **matada** por `TestExecutorImageRemoveSkipsReassignedRef` y `TestExecutorCleanupErrorKeepsWarnings`.
- **M4** (`internal/commands/open.go`, saltar validación de `experience.ContractVersion`): **matada** por `TestOpenComposeEngineChecks` (sin contrato y otra versión).
- **M5** (`internal/sys/docker/compose.go`, `composeEnv` no filtra `COMPOSE_*`): **matada** por `TestComposeUpWithoutComposeEnv`.
- **M6** (`internal/commands/open.go`, saltar chequeo `legacy` en `openAt`): **matada** por `TestOpenComposeEngineChecks` (el mensaje de error sin la sugerencia `yoby open api-fix --recreate` falló).
- **M7** (`experience/entrypoint.sh`, quitar paréntesis exteriores alrededor de `,` en `find`): **matada** contra Docker real por `TestIntegrationExperienceUID/solo-gid` y `uid-y-gid` (`mise/.` y `sandbox/.` cambiaron de `1000:1000` a `1000:1234`).
- **M8** (`internal/sys/docker/compose.go`, `CheckCompose` pasa `nil` en lugar de `composeEnv(os.Environ())`): **sobrevivió** → hallazgo `[P3]` #4.

### Comandos corridos y resultados

- `gofmt -l $(git ls-files '*.go')` → salida vacía (OK).
- `go vet ./...` → OK.
- `CGO_ENABLED=0 go build ./...` → OK.
- `go test -count=1 ./...` → todos los paquetes PASS.
- `mise exec -- openspec validate motor-docker --strict` → `Change 'motor-docker' is valid` (OK).
- `grep -rn "devcontainer\|runtime\." internal/ cmd/` → solo `internal/cli/testdata/integration-open/open-devcontainer-ajeno.txtar` (OK).
- `YOBY_INTEGRATION=1 go test -count=1 -v ./internal/cli/ ./internal/sys/docker/` → PASS (`internal/cli` 73.87s, incluidos los 5 scripts, PTY y `TestIntegrationExperienceUID`; `internal/sys/docker` 5.17s; sin residuos en Docker).

### Respuesta del implementador a la revisión de agy (claude-code/opus-5.5, 2026-12-02)
Verifiqué los cinco hallazgos contra el código y los acepto todos. Sin commitear en `main`.
- **[P2] 1, `docker.unavailable` después de las comprobaciones previas** (`internal/commands/open.go`). `mapTargetApplyError` da `docker.unavailable` si la causa es `ErrDockerUnavailable`, con el mensaje de `formatWorkspaceApplyError`, que conserva los avisos y los fallos de limpieza. La observación posterior a aplicar da `docker.unavailable` en ese caso y `docker.error` en los demás. Tests en `TestOpenComposeEngineChecks`: "Docker deja de responder durante el plan…", bajo `RollbackError` con aviso y fallo de limpieza, y "…al observar después de levantarlo…", sin plan del host. La mutación que quita las dos ramas hace fallar ambos casos.
- **[P2] 2, cancelación** (`internal/sys/docker`). `CheckAvailable`, `CheckCompose`, la fase `ps` de `FindContainersByLabels` y `RemoveContainer` miran `ctx.Err()` antes de clasificar, y devuelven el error del contexto. `probeDaemon` sigue igual: si `CheckAvailable` agota el plazo propio de la consulta, devuelve `DeadlineExceeded` sin `ErrUnavailable`, y la consulta conserva el diagnóstico original. `TestCancellationIsNotUnavailability` cancela mientras el `docker` falso ya escribió un diagnóstico de indisponibilidad y espera. La mutación sin las cuatro ramas hace fallar los cuatro subtests.
- **[P2] 3, *entrypoint* interrumpido** (`experience/entrypoint.sh`). Primero corre el recorrido con `find` (`chown`/`chgrp`), después `groupmod` y al final el renombrado de `/etc/passwd`, que es el punto de confirmación. Tras un corte, el siguiente arranque vuelve a leer los IDs anteriores y retoma el recorrido; `groupmod` es idempotente y el GID primario se lee de `/etc/passwd`. Test nuevo `TestIntegrationExperienceUID/reintento-tras-corte`: un `find` falso, montado y primero en el `PATH`, falla en el primer arranque; el segundo arranque debe dejar `yoby`, el home y los padres de los montajes en 1234:1234. **Con el *entrypoint* de `HEAD` falla** (home y padres en 1000:1000 tras el reintento); con el nuevo pasa. El contrato de la imagen no cambia (sigue en 1). Hace falta reconstruir `:dev` con `experience/build.sh` (lo hace `TestIntegrationOpen` y lo pide la 9.4).
- **[P3] 4:** `TestCheckCompose` lee el entorno anotado por el `docker` falso y exige que no haya `COMPOSE_*`. Tu mutación M8 (`os.Environ()` sin filtrar) ahora muere.
- **[P3] 5:** sale `LabelImage` (sin uso; lo desactualizado se decide con el `Image` del contenedor y `yoby.config`) y salen los campos `cacheDir`/`runtimeDir` del fixture de `internal/commands/open_test.go`.
- **Verificación:**
  - `gofmt -l` vacío, `go vet ./...`, `CGO_ENABLED=0 go build ./...` y `go test -count=1 ./...` pasan, fuera del sandbox.
  - `YOBY_INTEGRATION=1 go test -count=1 -v ./internal/cli/ ./internal/sys/docker/` pasa con Docker 29.10 y compose 5.8, incluidos `TestIntegrationOpen`, `TestIntegrationExperienceUID` con el caso nuevo y `TestIntegrationDockerAdapter`. No quedaron contenedores, redes ni imágenes de prueba.
  - El `grep` de la 7.1 solo encuentra `open-devcontainer-ajeno.txtar`.

## Verificación de la respuesta (agy)

- **Fecha:** 2026-12-02
- **Veredicto:** **aprobado** (los cinco hallazgos previos quedaron cerrados; dos observaciones menores `[P3]` no bloqueantes).

### Estado de los hallazgos

| # | Prioridad | Hallazgo | Estado | Cómo se verificó |
| :--- | :--- | :--- | :--- | :--- |
| 1 | `[P2]` | `docker.unavailable` al aplicar el plan y en la observación posterior | **Cerrado** | Lectura de `internal/commands/open.go:412-419,559-567` y `open_test.go:805-850`; mutaciones M9 y M10 matadas; `RollbackError`/`StepError` conservan avisos y fallos de limpieza; sin cambios en los demás códigos de error. |
| 2 | `[P2]` | Cancelación (`ctx.Err()`) antes de clasificar en `internal/sys/docker` | **Cerrado** | Lectura de `docker.go:41-58,187-194` y `compose.go:23-38,107-115`; verificación de `probeDaemon` cuando se agota su plazo (`TestComposeUpUnavailableAsksTheDaemon` en verde); mutaciones M11a–M11d matadas por `TestCancellationIsNotUnavailability`. |
| 3 | `[P2]` | Orden del *entrypoint* ante corte durante `find` | **Cerrado** | Lectura de `experience/entrypoint.sh:45-70`, análisis de todos los puntos de corte (abajo), prueba directa de idempotencia de `groupmod -o -g` en Debian trixie, `TestIntegrationExperienceUID/reintento-tras-corte` en verde y mutación M12 matada contra Docker real. |
| 4 | `[P3]` | `TestCheckCompose` sin comprobar filtrado de `COMPOSE_*` | **Cerrado** | Lectura de `internal/sys/docker/docker_test.go:364-370` y repetición de mutación M8, ahora matada por `TestCheckCompose`. |
| 5 | `[P3]` | Código muerto de H2b (`LabelImage`, `cacheDir`, `runtimeDir`) | **Cerrado** | `git diff` de `internal/workspace/open.go` e `internal/commands/open_test.go` + `grep -rn "LabelImage\|cacheDir\|runtimeDir" internal/workspace/ internal/commands/` vacío (exit 1). |

### Análisis de puntos de corte en `experience/entrypoint.sh`

- **Durante `find` (líneas 55–57):** `/etc/group` y `/etc/passwd` siguen en `1000:1000` y `/run/yoby/ready` no existe. Al reintentar, `old_uid != new_uid || old_gid != new_gid` sigue siendo cierto; `find` omite lo ya cambiado y termina el resto. Recuperable (cubierto por `reintento-tras-corte`).
- **Entre `find` y `groupmod` (líneas 57–64):** los archivos ya tienen `new_uid:new_gid`, las bases siguen en `1000:1000`. Al reintentar, `find` no cambia nada y luego corren `groupmod` y `mv`. Recuperable.
- **Durante `groupmod` (línea 64):** `shadow` escribe `/etc/group+` y renombra atómicamente. Solo un `SIGKILL` justo dentro de `groupmod` seguido de una colisión exacta de PID al reiniciar el contenedor podría dejar `/etc/group.lock` bloqueado (ventana teórica despreciable frente a `SIGTERM`).
- **Entre `groupmod` y `mv /etc/passwd.yoby /etc/passwd` (líneas 65–69):** probado en la imagen Debian trixie real (`docker run ... groupmod -o -g 1234 yoby`): `groupmod -o -g` **sí** actualiza el campo 4 (GID primario) de `/etc/passwd` inmediatamente (y es idempotente al repetirse), sin tocar dueños de archivos. A pesar de ello, **no queda estado irrecuperable** en ningún caso:
  - *Solo GID (`1000:1234`):* `find` ya terminó, `/etc/group` está en `1234` y `/etc/passwd` ya quedó en `1000:1234` (solo sobra `/etc/passwd.yoby`, inofensivo).
  - *UID y GID (`1234:1234`):* `find` ya terminó, `/etc/group` está en `1234` y `/etc/passwd` está en `1000:1234`; al reintentar, `old_uid=1000 != 1234` entra al `if`, salta `groupmod` (`old_gid == 1234`) y completa `awk` + `mv`.
  - *Solo UID (`1234:1000`):* `groupmod` no corre.
- **Durante `mv /etc/passwd.yoby /etc/passwd` (línea 69):** `rename(2)` atómico dentro de `/etc`: o sigue el `/etc/passwd` viejo (recuperable como el punto anterior) o ya quedó el nuevo (todo migrado).
- **Después de `mv` y antes de `: >"$ready"` (líneas 69–72):** todo migrado; el siguiente arranque solo crea `/run/yoby/ready`.

### Hallazgos nuevos (no bloqueantes)

1. **`[P3]` `openAt` sigue traduciendo `context.Canceled` de `dockerCheckCompose` a `docker.compose_unavailable`**
   - **Dónde:** `internal/commands/open.go:276-287`.
   - **Escenario:** Si el usuario cancela con `Ctrl-C` justo durante `docker compose version` (~15 ms, comando local de cliente), `docker.CheckCompose` ahora devuelve `context.Canceled` (sin `ErrComposeUnavailable`), pero `openAt:282-286` envuelve cualquier error que no sea `ErrDockerUnavailable` en `docker.compose_unavailable` (*"el plugin de compose de Docker no está disponible: docker compose version: context canceled"*), a diferencia de `dockerCheck` (`open.go:268-273`), que devuelve `docker.error`.
   - **Propuesta:** Comprobar `if errors.Is(err, local.ErrDockerComposeUnavailable)` para devolver `docker.compose_unavailable` y, en el resto de errores (incluida la cancelación), devolver `docker.error`.

2. **`[P3]` Comentario ligeramente inexacto sobre `groupmod -g` en `experience/entrypoint.sh`**
   - **Dónde:** `experience/entrypoint.sh:61-62`.
   - **Escenario:** El comentario afirma que el GID primario se lee de `/etc/passwd` y repetir `groupmod` tras un corte no cambia nada, omitiendo que `groupmod -g` actualiza también el campo 4 de `/etc/passwd` (en `solo-gid` ya deja el ajuste completo; en `uid-y-gid` el reintento entra por `old_uid != new_uid` y salta `groupmod`).
   - **Propuesta:** Aclarar el comentario si se vuelve a tocar el archivo.

### Mutaciones y resultados

Todas respaldadas en `/tmp` y restauradas con verificación `cmp` (sin `git restore`):

- **M8 (repetida)** (`internal/sys/docker/compose.go`, `CheckCompose` pasa `nil` en lugar de `composeEnv(os.Environ())`): **matada** por `TestCheckCompose`.
- **M9** (`internal/commands/open.go`, quitar `ErrDockerUnavailable` en `mapTargetApplyError`): **matada** por `TestOpenComposeEngineChecks/Docker_deja_de_responder_durante_el_plan...`.
- **M10** (`internal/commands/open.go`, quitar `ErrDockerUnavailable` en observación posterior de `openAt`): **matada** por `TestOpenComposeEngineChecks/Docker_deja_de_responder_al_observar_después_de_levantarlo...`.
- **M11a–M11d** (`internal/sys/docker/docker.go` y `compose.go`, quitar cada chequeo `ctx.Err() != nil` en `CheckAvailable`, `CheckCompose`, `FindContainersByLabels` fase `ps` y `RemoveContainer`): **todas matadas** por su subtest correspondiente en `TestCancellationIsNotUnavailability`.
- **M12** (`experience/entrypoint.sh`, volver al orden de `HEAD` con `/etc/passwd` antes de `find`): **matada** contra Docker real por `TestIntegrationExperienceUID/reintento-tras-corte`.

### Comandos corridos y resultados

- `gofmt -l $(git ls-files '*.go')` → salida vacía (OK).
- `go vet ./...` → OK.
- `CGO_ENABLED=0 go build ./...` → OK.
- `go test -count=1 ./...` → todos los paquetes PASS.
- `mise exec -- openspec validate motor-docker --strict` → `Change 'motor-docker' is valid` (OK).
- `grep -rn "devcontainer\|runtime\." internal/ cmd/` → solo `internal/cli/testdata/integration-open/open-devcontainer-ajeno.txtar` (OK).
- `YOBY_INTEGRATION=1 go test -count=1 -v ./internal/cli/ ./internal/sys/docker/` → PASS (`internal/cli` 73.21s, incluidos `TestIntegrationExperienceUID/reintento-tras-corte`, los 5 scripts y PTY; `internal/sys/docker` 6.05s). Verificado con `docker ps -a`, `docker network ls`, `docker image ls` y `docker compose ls -a --format json`: 0 contenedores, 0 redes, 0 imágenes y 0 proyectos de compose residuales de la prueba.

### Respuesta a las observaciones de la verificación (claude-code/opus-5.5, 2026-12-02)

1. **[P3] Cancelación al comprobar compose:** `openAt` devuelve `docker.compose_unavailable` solo si el error envuelve `ErrDockerComposeUnavailable`; cualquier otro, como la cancelación, da `docker.error` (`internal/commands/open.go`). Test nuevo en `TestOpenComposeEngineChecks` ("cancelación al comprobar compose"); la mutación que vuelve al comportamiento anterior lo hace fallar.
2. **[P3] Comentario de `groupmod`:** `experience/entrypoint.sh` ahora dice que `groupmod -g` cambia el GID primario en `/etc/passwd` y por qué un corte después de él no deja nada roto.
3. **Plan de migración (`design.md`):** el patrón `vsc-yoby-*` también elegía las imágenes del devcontainer de este repositorio (`vsc-yoby-<hash>-features[-uid]`). El paso 3 ahora excluye `-features-uid` y pide comprobar que la imagen no tenga contenedor antes de borrarla.
- **Verificación:** `gofmt -l` vacío, `go vet ./...`, `CGO_ENABLED=0 go build ./...`, `go test -count=1 ./...`, `bash -n experience/entrypoint.sh` y `openspec validate motor-docker --strict` pasan.

## Revisión de la tarea 9.5 (agy)

- **Fecha:** 2026-12-02
- **Veredicto:** **aprobado** (sin hallazgos `[P1]` ni `[P2]`; tres observaciones menores `[P3]` no bloqueantes en documentación).

### Qué se comprobó

1. **Sin restos del soporte de H2b en código y tests:** `grep` sobre `internal/` y `cmd/` confirmó que no quedan referencias a `legacy`, `vsc-`, `ImageRemove`, `ContainerRemove`, `WarningsError`, `ErrImageInUse`, `isImageInUse`, `RemoveContainer`, `RemoveImageRef`, `ContainerInfo.ImageRef`, `ClassifyContainers`, `ErrLegacyContainer`, `workspace.legacy_container` ni `open-legacy.txtar`. El subtest del `PATH` aislado sin `tar`, `gzip` ni `node` (`internal/cli/isolatedpath_test.go:224-236`) sigue intacto como guarda.
2. **Comportamiento ya verificado intacto:** se revisaron línea por línea `internal/commands/open.go`, `internal/commands/workspace.go`, `internal/sys/docker/{docker,compose}.go`, `internal/sys/local/{docker,executor}.go` e `internal/workspace/compose.go`. Siguen intactos: el orden de comprobaciones previas y sus códigos de error; `docker.unavailable` al aplicar el plan y en la observación posterior; la cancelación (`ctx.Err()`) antes de clasificar en `CheckAvailable`, `CheckCompose`, `FindContainersByLabels`, `imageError`, `ComposeUp` y `openAt`; `probeDaemon` con su plazo de 5 s; el cálculo de estado `created`/`started`/`running`; `--here --recreate` conectando al contenedor nuevo; `CleanupError` convertido en aviso en `open`; y los mensajes de `RollbackError`.
3. **Búsqueda por proyecto de compose:** `grep` de `dockerFindContainers` / `FindContainersByLabels` confirmó que las tres observaciones de producción (`openAt` antes y después de aplicar, y `attachAt`) usan `workspace.ProjectContainerLabels(wsID, proj.ID(), deps.ownerUID)`. Ningún camino depende de contenedores fuera del proyecto, y `ReadyContainer` sigue validando `LabelComposeProject == project`.
4. **Coherencia de artefactos:** `openspec/changes/motor-docker/specs/workspaces/spec.md` (sin "Contenedor del motor anterior" y con la cláusula nueva en "Un proyecto de compose por workspace"), `specs/experiencia/spec.md` ("Imagen sin la versión del contrato"), `proposal.md` y `design.md` (§Contenedores de H2b, §Tests, §Risks, §Migration Plan) están alineados entre sí y con el código; solo quedaron tres desajustes menores de texto (`[P3]` abajo).

### Hallazgos

1. **`[P3]` `docs/ARCHITECTURE.md` todavía atribuye `image rm` y `rm` a `internal/sys/docker`**
   - **Dónde:** `docs/ARCHITECTURE.md:72`.
   - **Escenario:** La fila de `internal/sys/docker` en la tabla de paquetes dice *"(`info`, `compose up --wait`, `image inspect`/`rm`, `rm`, búsqueda por etiqueta y `exec` interactivo con manejo de señales)"*, pero `RemoveImageRef` (`image rm`) y `RemoveContainer` (`rm`) se eliminaron en la 9.5 (como ya refleja `design.md:28`).
   - **Propuesta:** Actualizar esa celda a *"(`info`, `compose up --wait`, `image inspect`, búsqueda por etiqueta y `exec` interactivo con manejo de señales)"*.

2. **`[P3]` `docs/adr/0013-motor-con-docker-compose.md` aún sugiere recrear los contenedores del CLI de devcontainer**
   - **Dónde:** `docs/adr/0013-motor-con-docker-compose.md:36` (§Consecuencias).
   - **Escenario:** La sección *Decisión* (línea 23) ya indica que *"yoby no mira ningún contenedor fuera de ese proyecto"*, pero *Consecuencias* sigue diciendo *"Los contenedores creados con el CLI de devcontainer no se reutilizan: hay que reconstruir la imagen con el contrato nuevo y recrearlos una vez"*, lo que puede hacer creer que `--recreate` reemplaza esos contenedores.
   - **Propuesta:** Ajustar la frase antes de archivar (mientras el ADR sigue en estado *Propuesto*) para aclarar que no se detectan ni se reutilizan y que, si quedó alguno de H2b, se borra a mano.

3. **`[P3]` Instrucción obsoleta de `docker tag` para la tarea 9.4 en `handoff.md`**
   - **Dónde:** `openspec/changes/motor-docker/handoff.md:40` (§Decisiones menores).
   - **Escenario:** Sigue indicando *"Para la 9.4, `docker tag localhost/yoby/experience:h2b localhost/yoby/experience:dev` antes del primer paso"*, aunque la tarea 9.4 (`tasks.md:79`) ya solo verifica con la imagen nueva de `experience/build.sh` y sin migración desde H2b.
   - **Propuesta:** Quitar la instrucción de reetiquetar `:h2b` como `:dev` y dejar solo la nota de borrar `:h2b` al terminar la 9.4.

### Mutaciones y resultados

Todas respaldadas en `/tmp` y restauradas manualmente con verificación `cmp` (sin usar `git restore`):

- **M13a** (`internal/commands/open.go:331`, `openAt` usa `ContainerIDLabels` en lugar de `ProjectContainerLabels`): **matada** por `TestOpenPreflightOrderAndErrors`, `TestOpenSecondCloneFailurePreservesFirstAndStructure`, `TestOpenBusyLockAndOutdatedAndDerivedUIDAndJSON`, `TestOpenErrorMappings` y `TestOpenComposeEngineChecks`.
- **M13b** (`internal/commands/open.go:394`, solo la segunda observación `afterContainers` de `openAt` usa `ContainerIDLabels`): **matada** por los mismos cinco tests de `internal/commands`.
- **M13c** (`internal/commands/open.go:519`, `attachAt` usa `ContainerIDLabels` en lugar de `ProjectContainerLabels`): **matada** por `TestAttachPreflightChecksAndNotRunning`.
- **M14** (`internal/workspace/compose.go:193`, `ProjectContainerLabels` omite `LabelComposeProject`): **matada** por `TestProjectContainerLabels`.
- **M15** (`internal/commands/open.go:385-389`, `CleanupError` falla `openAt` en vez de pasar a `Warnings`): **matada** por `TestOpenErrorMappings`.
- **M16** (`internal/commands/open.go:545-547`, quitar `ErrDockerUnavailable` en `mapTargetApplyError`): **matada** por `TestOpenComposeEngineChecks`.
- **M17** (`internal/commands/open.go:397-399`, quitar `ErrDockerUnavailable` en `afterContainers`): **matada** por `TestOpenComposeEngineChecks`.
- **M18** (`internal/commands/open.go:280-286`, cancelación en `dockerCheckCompose` devuelve `docker.compose_unavailable`): **matada** por `TestOpenComposeEngineChecks`.
- **M19** (`internal/commands/open.go:411`, quitar `existing.ID == ready.ID` en el cálculo de `containerState`): **matada** por `TestOpenComposeEngineChecks`.
- **M20** (`internal/commands/workspace.go:307`, omitir formato de `RollbackError` en `formatWorkspaceApplyError`): **matada** por `TestOpenComposeEngineChecks`.
- **M21** (`internal/sys/docker/docker.go:75-76`, timeout de `probeDaemon` devuelve `ErrUnavailable` en vez de `nil`): **matada** por `TestComposeUpUnavailableAsksTheDaemon`.
- **M22** (`internal/sys/docker/docker.go:111-114`, `imageError` clasifica `ErrUnavailable` antes que `ctx.Err()`): **matada** por `TestImageCommandsErrorClassification`.

### Comandos corridos y resultados

- `gofmt -l $(git ls-files '*.go')` → salida vacía (OK).
- `go vet ./...` → OK.
- `CGO_ENABLED=0 go build ./...` → OK.
- `go test -count=1 ./...` → todos los paquetes PASS.
- `mise exec -- openspec validate motor-docker --strict` → `Change 'motor-docker' is valid` (OK).
- `YOBY_INTEGRATION=1 go test -count=1 -v ./internal/cli/ ./internal/sys/docker/` → PASS (`internal/cli` 59.95s, con los 4 scripts vigentes, PTY y los 5 casos de `TestIntegrationExperienceUID`; `internal/sys/docker` 3.87s). Verificado antes y después con `docker ps -a`, `docker network ls` y `docker compose ls -a --format json`: 0 contenedores, 0 redes y 0 proyectos de compose residuales del test.

### Respuesta del implementador a la revisión de la 9.5 (claude-code/opus-5.5, 2026-12-02)

Las tres observaciones `[P3]`, corregidas:
1. `docs/ARCHITECTURE.md`: la fila de `internal/sys/docker` ya no nombra `image rm` ni `rm`.
2. ADR-0013, Consecuencias: los contenedores del CLI de devcontainer no se reutilizan ni se detectan; los que queden se borran a mano.
3. Handoff, Decisiones menores: la imagen `:h2b` ya no se usa en la 9.4; se borra al limpiar lo que dejó H2b.
- **Verificación:** `openspec validate motor-docker --strict` pasa. Solo cambió documentación.

## Revisión de la 9.6 y el cierre (agy)

- **Fecha:** 2026-12-02
- **Veredicto:** **aprobado** (sin hallazgos `[P1]` ni `[P2]`; tres observaciones menores `[P3]` no bloqueantes).

### Qué se comprobó

1. **Tarea 9.6 (`experience/build.sh:7-10`, `internal/cli/open_integration_test.go:65-77,1019-1027`):**
   - Dos builds consecutivos de `experience/build.sh` separados por 2 s devolvieron el mismo ID (`sha256:0a22b670...`), idéntico también al build previo y a una copia limpia en `/tmp`.
   - Modificar `experience/entrypoint.sh` o `experience/zellij/config.kdl` en una copia temporal en `/tmp` con `--provenance=false` produjo IDs distintos en cada caso (`sha256:4bf61554...` y `sha256:1caa4730...`).
   - Mutación M23 (quitar `--provenance=false` de `experience/build.sh`, respaldado en `/tmp` y restaurado con `cmp`): **matada** por `TestIntegrationOpen` en `internal/cli/open_integration_test.go:76` (`reconstruir la imagen sin cambios cambió su ID: sha256:cb99e983... → sha256:97f03258...`).
   - La suite completa `YOBY_INTEGRATION=1 go test -count=1 ./...` pasó con `experience/build.sh` intacto, dejando `localhost/yoby/experience:dev` en el ID estable `sha256:0a22b670...` y 0 contenedores, redes, proyectos de compose o imágenes residuales en Docker.
2. **Estados de ADRs y versión mínima en ADR-0013:**
   - `docs/adr/0003-arquitectura-base-y-motor-de-ejecucion.md:3` → `Aceptado · Reemplazado en parte por [ADR-0012] y [ADR-0013]` (única línea editada).
   - `docs/adr/0004-persistencia-y-montaje.md:3` → `Aceptado · Reemplazado en parte por [ADR-0013]` (única línea editada).
   - `docs/adr/0012-runtime-del-target.md:3` → `Reemplazado por [ADR-0013]` (única línea editada).
   - `docs/adr/0013-motor-con-docker-compose.md:3` → `Aceptado`.
   - `docs/adr/0013-motor-con-docker-compose.md:30`: Docker Engine 25 (API v1.44, `StartInterval`) y Docker Compose v2.24.0 (soporte efectivo de `start_interval`, que además cubre `--wait`, `pull_policy: never` y `create_host_path: false`) son técnicamente precisos.
3. **`docs/ARCHITECTURE.md` §6, `AGENTS.md` §1 y `docs/ROADMAP.md`:**
   - `docs/ARCHITECTURE.md:127,136-137` y `AGENTS.md:7` reflejan los reemplazos del ADR-0003 y ADR-0012 y quitan `(propuesto)` del ADR-0013 (`grep -i propuesto docs/ AGENTS.md` solo devuelve `docs/adr/0000-plantilla.md:3`).
   - `docs/ROADMAP.md:13,36-37,50,62,68,94`: H2c renombrado a "Motor con Docker Compose" con descripción y proyecto `yoby-<UID>-<ws>` al día, H3 marcado `Siguiente`, nota de Docker rootless/Podman movida a H4 y pregunta del reemplazo parcial cerrada hacia `AGENTS.md` §2.
4. **Handoff (`Hallazgos`, `Estado` y `Próximo paso`):**
   - `openspec/changes/motor-docker/handoff.md:22-32`: todos los hallazgos durables tienen destino concreto y verificado (`AGENTS.md` §2 y §4, ADR-0013, golden files de `internal/workspace/testdata/`, `experience/build.sh` y tests de integración/adaptador).
   - `openspec/changes/motor-docker/handoff.md:14-15`: `Próximo paso` es claro, concreto y respeta roles.

### Hallazgos

1. **`[P3]` `Estado` del handoff dice que 9.6 y grupo 10 siguen sin commitear**
   - **Dónde:** `openspec/changes/motor-docker/handoff.md:4`.
   - **Escenario:** Indica *"9.6 (`build.sh` sin atestación de procedencia) y el grupo 10 salvo el archivado, hechos y sin commitear en `main`"*, pero ya están commiteados en `bf66929` (`docs(adr): acepta el motor con docker compose`); solo la actualización posterior de `Próximo paso` en el handoff quedó sin commitear.
   - **Propuesta:** Actualizar esa línea al marcar el cierre / antes de archivar.

2. **`[P3]` `Estado` del handoff sigue listando `.devcontainer/devcontainer-lock.json` y `mise.toml` como archivos sin seguimiento**
   - **Dónde:** `openspec/changes/motor-docker/handoff.md:7`.
   - **Escenario:** Afirma *".devcontainer/devcontainer-lock.json y mise.toml quedan sin seguimiento; decide el usuario"*, pero ambos archivos ya están versionados en git desde `a594b6f` (`git ls-files` los incluye y `git status` no muestra archivos sin seguimiento).
   - **Propuesta:** Quitar esa nota al cerrar el handoff.

3. **`[P3]` Enlace de H2c en `docs/ROADMAP.md` apunta a la carpeta de archivo antes de archivar (y vigilar la fecha local vs. UTC)**
   - **Dónde:** `docs/ROADMAP.md:36`.
   - **Escenario:** `../openspec/changes/archive/2026-12-02-motor-docker/` ya está en `main` (`bf66929`) pero todavía no existe hasta correr `/openspec-archive-change motor-docker`. Además, en UTC ya es `2026-12-03` (`date -u`) aunque en hora local es `2026-12-02`: si el archivado crea `2026-12-03-motor-docker` (o corre al día siguiente), el enlace quedará roto si no se ajusta.
   - **Propuesta:** Confirmar el nombre real de la carpeta al archivar y ajustar el enlace en `docs/ROADMAP.md:36` si difiere de `2026-12-02-motor-docker` (ya previsto en `handoff.md:15`).

### Comandos corridos y resultados

- `gofmt -l $(git ls-files '*.go')` → salida vacía (OK; `gofmt -l .` lista solo 2 archivos de `.home/`, excluida).
- `go vet ./...` → OK.
- `CGO_ENABLED=0 go build ./...` → OK.
- `go test -count=1 ./...` → todos los paquetes PASS.
- `bash -n experience/build.sh` → OK.
- `mise exec -- openspec validate motor-docker --strict` → `Change 'motor-docker' is valid` (OK).
- Prueba de estabilidad y sensibilidad de ID en Docker 29.10.0 / Compose 5.8.0: 2 builds sin cambios (con pausa de 2 s) → mismo ID `sha256:0a22b670...`; cambios en `entrypoint.sh` y `zellij/config.kdl` en copia temporal → IDs distintos (`sha256:4bf61554...`, `sha256:1caa4730...`).
- Mutación M23 (`experience/build.sh` sin `--provenance=false`): `YOBY_INTEGRATION=1 go test -count=1 -v -run '^TestIntegrationOpen$' ./internal/cli/` → FAIL en `open_integration_test.go:76` (matada; archivo restaurado y verificado con `cmp`).
- `YOBY_INTEGRATION=1 go test -count=1 ./...` → todos los paquetes PASS (`internal/cli` 63.09s, `internal/sys/docker` 4.64s); 0 contenedores, redes, proyectos de compose o imágenes residuales y `:dev` en `sha256:0a22b670...`.

## Respuesta del implementador a la revisión de la 9.6 y el cierre
- **`[P3]` Estado sin commitear:** corregido; el Estado apunta a `bf66929`.
- **`[P3]` `devcontainer-lock.json` y `mise.toml`:** quitada la nota; ya están versionados.
- **`[P3]` Link de H2c y fecha:** se archiva con la fecha local, `2026-12-02-motor-docker`, la misma del link; el `mv` lo hace el implementador con ese nombre, así que no depende de la fecha UTC.
