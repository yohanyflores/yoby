# Handoff: motor-docker

## Estado
- **Tarea:** hasta la 7.1 commiteado (`c553209`). **7.2 y 8.2 hechas, sin commitear en `main`** (las commitea el usuario). Siguiente: 8.1.
- **Agente y fecha:** claude-code/opus-5.5:implementador, 2026-12-02.
- **Verificación (7.2 y 8.2):** `gofmt -l` vacío, `go vet ./...`, `CGO_ENABLED=0 go build ./...` y `go test -count=1 ./...` pasan (fuera del sandbox). El `grep` de la 7.1 sigue encontrando solo la integración de `open` (`internal/cli/open_integration_test.go` y `internal/cli/testdata/integration-open/`), que es la 8.1. **`TestIntegrationOpen` sigue roto hasta la 8.1.**
- **Fuera del cambio:** `.devcontainer/` (fast-track de tooling, en `544977b`). `.devcontainer/devcontainer-lock.json` y `mise.toml` quedan sin seguimiento; decide el usuario.

## Roles
- **Planificador:** claude-code/opus-5.5 (high). **Revisor de la planificación:** Codex.
- **Implementador:** claude-code/opus-5.5 (asignado por el usuario el 2026-12-01).
- **Revisor de la implementación:** Codex (reasignado por el usuario el 2026-12-01).

## Próximo paso
Tarea 8.1: pasar `internal/cli/open_integration_test.go` y `internal/cli/testdata/integration-open/` al motor nuevo (quitar la caché de descargas, el seguimiento de `vsc-yoby-*` y el `devcontainer exec pwd`; sumar los escenarios de la tarea) y verificar con `YOBY_INTEGRATION=1 go test -count=1 ./internal/cli/` fuera del sandbox, sin que queden contenedores ni imágenes del test.

## Revisiones
El detalle de cada ronda está en el historial de git de este archivo (hasta `a594b6f`).
- **Planificación (Codex):** siete hallazgos, aceptados en dos rondas. Los contratos durables están en el ADR-0013.
- **Implementación, grupos 3 a 6:** una revisión de claude-code y cinco rondas de Codex, la última con "correcciones aceptadas". Resultado: clasificación de errores de Docker por el diagnóstico principal; consulta acotada y cancelable a `docker info` (`probeDaemon`) tras fallar `compose up` o el `inspect` agrupado; la limpieza de la imagen anterior avisa y no corta el plan; avisos conservados en `StepError` y `CleanupError`; `ImageRemoveStep` con `image_ids`; `open` elige el contenedor listo después de aplicar. Cada caso tiene test y mutación que muere.

## Hallazgos
- **Tarea 1.2** (Docker 29.10, compose 5.8, almacén de containerd), promovibles al archivar:
  - `--env-file` vacío evita cargar el `.env` del proyecto, y `$$` conserva las rutas literales.
  - `docker exec` funciona con el *healthcheck* en `starting`: "listo" lo decide yoby.
  - `--no-recreate` no recrea aunque cambie la imagen.
  - `create_host_path: false` y `pull_policy: never` hacen fallar `up` sin crear nada.
  - `Config.Image` es la referencia y `Image` el ID, igual al `Id` de `image inspect`.
  - `docker image rm <ref>` sin forzar solo desetiqueta si hay otras referencias.
  - Versión mínima: compose v2.24.0 y Docker Engine 25, por `start_interval` → ADR-0013 y requisito "Dependencias del target".
- **Trampa de `find`:** `,` tiene menos precedencia que `-o`; hay que agrupar las ramas UID y GID después de la poda → la cubre el test 2.2.
- **Mensajes del cliente Docker 29:** socket inexistente → `failed to connect to the docker API at …`; acceso denegado → `permission denied while trying to connect to the docker API …`; Compose v2 envuelve el diagnóstico con `unable to get image '…': `. Están cubiertos por tests de `internal/sys/docker`; candidato a AGENTS.md §4 al archivar.
- **docker-in-docker del devcontainer:** necesita `iptables-nft` en este kernel; el arreglo vive solo en el contenedor. Si se repite, llevarlo a `.devcontainer/post-create.sh`.
- **`Reemplazado en parte por`:** ya se usa (ADR-0003 → ADR-0012); la tarea 9.2 lo formaliza.

## Decisiones menores
- Proyecto `yoby-<uid>-<ws>`; configuración en JSON; `--wait` espera el *healthcheck*; un contenedor anterior exige `--recreate`.
- *Healthcheck* (decidido por el usuario): `test -f /run/yoby/ready`, `interval: 30s`, `start_period: 60s`, `start_interval: 1s`, `retries: 3`.
- El grupo 5 avanzó sin esperar la revisión de los grupos 3 y 4 (decidido por el usuario).
- La imagen de H2b está respaldada como `localhost/yoby/experience:h2b`. Para la 9.4, `docker tag localhost/yoby/experience:h2b localhost/yoby/experience:dev` antes del primer paso; borrar `:h2b` después.
- El test 2.2 construye su propia referencia (`localhost/yoby/experience-it:<ejecución>`) y no toca `:dev`.
- El *entrypoint* rechaza `YOBY_UID`/`YOBY_GID` no numéricos y escapa los metacaracteres de glob de los montajes.
- `ImageLabels` parsea el JSON completo, porque la imagen de H2b no tiene etiquetas.
- `RemoveContainer` usa `rm -f`.
- `Apply` devuelve `*WarningsError` si todo terminó bien con avisos. Quien aplique pasos que avisan lo trata como éxito. La firma `(Report, error)` queda como mejora fuera del cambio.
- `ImageRemoveStep` con una referencia inexistente no hace nada. La ventana entre `inspect` y `rm` se acepta: el paso corre bajo el lock y las referencias `vsc-…` solo las crea el CLI de devcontainer.
- `workspace.Container` es el contenedor observado en el núcleo; `commands` lo convierte en el borde.
- `PlanOpenCompose` devuelve `ErrLegacyContainer` como defensa.
- `compose.json`: los cinco montajes de H2b en el mismo orden y `YOBY_UID`/`YOBY_GID` del usuario del target. El hash no incluye `yoby.config` ni el ID de la imagen. Las referencias se regeneran con `YOBY_UPDATE_GOLDEN=1`.
- Orden de `open`: Docker → compose → imagen → contrato → lock → contenedores → plan. El estado `running`/`started` exige el mismo ID antes y después de aplicar.
- `attach`: "listo" significa del proyecto, en marcha y `healthy`. Sin *healthcheck* o solo del motor anterior → `workspace.not_running`.
- `probeDaemon` tiene un plazo de 5 s. Si se agota, se conserva el diagnóstico original. Codex lo verificó también con `DOCKER_HOST=ssh://…`.

- **7.1:** el plan del motor de compose quedó como `PlanOpen`/`OpenPlanInput`/`OpenPlanResult` y `PlanAttach` en `internal/workspace/compose.go`, y el paso como `AttachStep` (kind `attach`). `local.AttachError` es alias de `docker.AttachError`, sin traducción. `OpenObservation` perdió `ConfigExists`. El caso "solo falta el segundo repositorio, no cambia la rama del principal" se portó al plan nuevo (`TestPlanOpenOnlySecondRepoMissing`). `TestAttachStepJSONLiteral` fija el kind `attach`. Los comentarios que nombraban el CLI de devcontainer hablan ahora del "motor anterior (H2b)".

- **7.2:** `tar` y `gzip` salen del `PATH` aislado; un subtest de `TestIsolatedPathGuard` exige que no estén (ni `node`).
- **8.2:** ningún script de `internal/cli/testdata/script/` dependía del runtime ni de devcontainer (no cambiaron desde H2b). Se sumó el escenario "Docker sin el plugin de compose" a `open-errores.txtar`, con el comando `fakedocker sin-compose` en `e2e_test.go` (Docker responde y `compose` no existe), porque el Docker real del host tiene el plugin. Ese escenario destapó que el mensaje de `docker.compose_unavailable` repetía "no está disponible"; arreglado en `internal/commands/open.go`, con aserción en `TestOpenComposeEngineChecks`.

## Descartado
- Watcher de señales y tab de control: fuera del cambio.
- Reconocer el envoltorio de Compose v2 por su texto: se reemplazó por la consulta al daemon, porque compose mezcla líneas de progreso y cambia la redacción según la versión.

## Preguntas para el usuario
- Ninguna por ahora.
