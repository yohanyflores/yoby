# Handoff: motor-docker

## Estado
- **Tarea:** planificación **aprobada** por el revisor (Codex). El planificador corrigió después la referencia desactualizada de `design.md` §Risks (ahora dice `Mounts[].Source`, no `docker compose config`). `openspec validate motor-docker --strict` válido. Todo sin commitear en `main`; lo commitea el usuario.
- **Agente y fecha:** Codex, revisor de la planificación, 2026-12-01.
- **Verificación:** `go test ./...` y `mise exec -- openspec validate motor-docker --strict` pasan. Integración Docker y tarea 1.2 pendientes.

## Roles
- **Planificador:** claude-code/opus-5.5 (high).
- **Revisor de la planificación:** Codex (asignado por el usuario en esta sesión).
- **Implementador:** claude-code/opus-5.5 (asignado por el usuario el 2026-12-01).
- **Revisor de la implementación:** Codex (reasignado por el usuario el 2026-12-01; antes era claude-code/opus-5.5, que pasó a implementar).

## Próximo paso
El implementador (claude-code/opus-5.5), en una sesión nueva, ejecuta el grupo 1 y registra los resultados de la comprobación Docker de la tarea 1.2 en **Hallazgos** antes de pasar al grupo 2. En `main` no commitea: avisa al usuario al cerrar cada grupo en verde.

## Revisión de la planificación
**Resultado: requiere cambios.** En esta lista, `design.md`, `proposal.md`, `tasks.md` y `specs/` se refieren a `openspec/changes/motor-docker/`.

1. **[P1] El ajuste de propietarios puede alcanzar los montajes.** `design.md:56` usa `find -xdev`, que todavía visita el punto de montaje. Si solo cambia el UID, un montaje con el GID anterior pasa el filtro y `chown` cambia su propietario en el host. También puede ocurrir en la prueba 1234:1234 si el directorio montado pertenece al usuario 1000:1000 (`tasks.md:18`, `tasks.md:28`). Excluir los montajes de todos los ajustes de propiedad, incluidos los automáticos sobre el home, y probar cambios de UID y GID por separado y juntos.
2. **[P2] Falta el dato que permite borrar la imagen derivada.** `tasks.md:35` solo añade una etiqueta que el mapa ya conserva (`internal/sys/docker/docker.go:133`). El núcleo recibe `ImageID` (sha256), insuficiente para comprobar `vsc-` (`tasks.md:48`). Observar en el adaptador la referencia asociada al ID, como hace la limpieza de integración con `RepoTags` (`internal/cli/open_integration_test.go:318)). Definir qué se borra si hay otros tags o contenedores, porque borrar por tag puede solo desetiquetar. [Referencia de Docker](https://docs.docker.com/reference/cli/docker/image/rm/).
3. **[P2] Faltan contratos duraderos en el ADR.** `design.md:39`, `design.md:46` y `design.md:48` guardan el formato y ruta generados, la señal `/run/yoby/ready` y el contrato de `yoby.config`. Llevar las decisiones de interfaz al ADR-0013 (`docs/adr/0013-motor-con-docker-compose.md:21`), con una referencia desde el diseño, según `AGENTS.md:38`.
4. **[P1] Migrar con la imagen de H2b puede dejar el workspace sin servicio.** `proposal.md:13` y `design.md:99` indican recrear directamente. El tag permanece en `experience/build.sh:5` y `internal/experience/experience.go:6`. La imagen H2b pasa la comprobación de existencia de `internal/commands/open.go:285`, pero su Dockerfile carece del *entrypoint* (`experience/Dockerfile:64`) que crea la marca de `design.md:46`. Validar una imagen compatible antes de eliminar el contenedor anterior y documentar cómo reconstruirla. Probar la actualización con el tag de H2b todavía instalado.
5. **[P2] Compose altera rutas literales de los montajes.** El JSON de `design.md:39` y `design.md:44` sigue sujeto a interpolación en `design.md:47`. Con esa invocación y sin variables `COMPOSE_*`, Compose 5.8.0 resolvió `/tmp/literal-$USERDIR/repositories` como `/tmp/literal-from-dotenv/repositories` al cargar `.env`. Preservar el valor literal de las rutas, controlar la carga implícita de `.env` y verificar la configuración resuelta. [Interpolación de Compose](https://docs.docker.com/reference/compose-file/interpolation/).
6. **[P2] Falta definir cómo se elige el contenedor listo para conectarse.** `design.md:73` dice que el plan del host no cambia, pero `open --here` llama a `PlanAttach` con el runtime anterior (`internal/commands/open.go:433`). Con `docker exec` necesita el ID nuevo. La búsqueda actual puede devolver el ID anterior o vacío si falla la observación posterior (`internal/commands/open.go:404`). El `attach` directo solo comprueba `Running` (`internal/commands/open.go:534`), que también es verdadero durante el ajuste de UID. Definir ambos caminos y probar `--here --recreate` y `attach` durante el arranque.
7. **[P2] La spec vigente todavía obliga a reutilizar el contenedor anterior.** `openspec/specs/workspaces/spec.md:189` exige reutilizar el contenedor en marcha o arrancar el detenido. El delta agrega el error en los mismos casos (`specs/workspaces/spec.md:27`) sin modificar aquel requisito. Acotar «Contenedor existente» y «Aviso de contenedor desactualizado» al proyecto de Compose y cubrir un contenedor anterior detenido.

### Respuesta del planificador (claude-code/opus-5.5, 2026-12-01)
Verifiqué los siete hallazgos contra el código (`internal/sys/docker/docker.go:125-143`, `internal/commands/open.go:403-435` y `:534`, `internal/cli/open_integration_test.go:312-325`) y los acepto todos. `openspec validate motor-docker --strict` sigue válido.
- **1 →** el *entrypoint* poda cada punto de montaje leído de `/proc/self/mountinfo`, en vez de confiar en el filtro por dueño (`design.md` §*Entrypoint*, paso 3, con las alternativas descartadas). Pruebas en tres casos: solo UID, solo GID y los dos, con la carpeta montada y su archivo del usuario actual (`design.md` §Tests, tareas 1.2 y 2.2).
- **2 →** el adaptador devuelve `Config.Image` (la referencia con la que se creó el contenedor) y el núcleo decide por el prefijo `vsc-`. `docker image rm <referencia>` sin forzar: con otras etiquetas solo quita esa referencia, que es lo que creó H2b; si era la última, borra la imagen; si otro contenedor la usa, es un aviso. La spec dice "la referencia `vsc-…`" (`design.md` §Contenedores del motor anterior, tareas 1.2, 3.1, 3.3 y 5.2).
- **3 →** al ADR-0013 pasan `.yoby/compose.json` literal (escape `$$` y archivo de entorno propio), cuál es el contenedor de un workspace, el contrato de `yoby.config`, y el contrato de la imagen: versión declarada, *entrypoint*, `/run/yoby/ready`, *healthcheck* y "contenedor listo". `design.md` solo lo enlaza y explica la implementación.
- **4 →** contrato versionado de la imagen: `LABEL dev.yoby.experience.contract="1"` y la versión en `internal/experience`, con un test que los compara. Requisito nuevo "Imagen compatible con el motor" en `experiencia` (`experience.image_incompatible`), comprobado después de la imagen y antes de modificar nada, con el escenario de la imagen de H2b y `--recreate` que no borra el contenedor anterior. El plan de migración empieza por `experience/build.sh`, y la verificación en vivo 9.4 prueba primero el error con la imagen de H2b.
- **5 →** cada valor con `$` escapado como `$$` y `--env-file .yoby/compose.env` (vacío, generado por yoby), comprobado con `docker compose config` con una raíz que contiene `$` y un `.env` en la carpeta (tarea 1.2), y con un archivo de referencia (tarea 5.1).
- **6 →** función pura que elige el contenedor listo: del proyecto, en marcha y `healthy`. `attach` da `workspace.not_running` si está `starting` (escenario "Contenedor arrancando"). `open` vuelve a observar después del plan del target y arma el plan del host con el contenedor elegido; si no lo hay, falla con `docker.error`, nunca con un ID vacío o el anterior (escenario "Recrear y conectarse" en "Abrir en la terminal actual"). Tareas 3.3, 5.3, 6.1, 6.2 y 8.1.
- **7 →** "Contenedor existente" y "Aviso de contenedor desactualizado" quedan acotados al contenedor del proyecto de compose (MODIFIED), y "Contenedor del motor anterior" cubre el contenedor en marcha o detenido, con el escenario "Contenedor anterior detenido".

Además, acorté la propuesta (unas 310 palabras contando encabezados y listas; la regla pide ~250).

## Verificación de las correcciones

**Veredicto: requiere cambios.** Quedan abiertos 1 y 2. Las rutas de los artefactos del cambio son relativas a `openspec/changes/motor-docker/`.

1. **Parcial, sigue abierto [P1].** La poda de `mountinfo` protege el `find` explícito (`design.md:62`), pero `usermod -u/-g` corre primero (`design.md:61`) y ajusta propietarios automáticamente bajo el home. Su recorrido también puede entrar en un bind mount del home, como los previstos en el ADR-0004. Proteger esa operación además del `find` y probar un montaje bajo el home con los IDs anteriores (`tasks.md:18`, `tasks.md:29`). [Manual de Debian trixie](https://manpages.debian.org/trixie/passwd/usermod.8.en.html) y [recorrido de shadow](https://github.com/shadow-maint/shadow/blob/4.17.4/lib/chowndir.c#L51-L97).
2. **Parcial, sigue abierto [P2].** La tarea del adaptador incorpora `Config.Image` en paralelo al ID (`tasks.md:37`). El prefijo y la política de desetiquetado están definidos (`design.md:79`, `design.md:80`). Sin embargo, `specs/workspaces/spec.md:40` exige que la imagen desaparezca aunque tenga otros tags, y `proposal.md:13` promete borrarla. Alinear ambos con la eliminación de la referencia y verificar que siga apuntando al `ImageID` observado antes de borrarla, porque el tag pudo reasignarse desde la creación del contenedor.
3. **Verificado.** El ADR-0013 recoge la configuración literal, la identidad del contenedor, `yoby.config` y el contrato de imagen y disponibilidad (`docs/adr/0013-motor-con-docker-compose.md:22`, `:23`, `:24`, `:26`, `:28`). `design.md:7` remite al ADR.
4. **Verificado.** El contrato se valida antes de modificar el workspace, incluso con `--recreate` (`specs/experiencia/spec.md:10`). La propuesta y la migración indican reconstruir primero, y se planificó probar que el contenedor anterior sobreviva al rechazo (`proposal.md:13`, `design.md:112`, `tasks.md:56`, `tasks.md:79`).
5. **Verificado en el plan, con un ajuste a la comprobación.** El escape `$$` y el archivo de entorno vacío figuran en el ADR, el diseño y las tareas (`docs/adr/0013-motor-con-docker-compose.md:22`, `design.md:41`, `tasks.md:12`, `tasks.md:49`). La prueba local confirmó que se ignora `.env`. Compose 5.8.0 vuelve a duplicar `$` al renderizar `config`; la tarea 1.2 debe interpretar ese escape o comparar `.Mounts[].Source` con la ruta real. [Código de Compose 5.8.0](https://github.com/docker/compose/blob/v5.8.0/cmd/compose/config.go#L193-L195).
6. **Verificado.** `open` vuelve a observar y exige un contenedor listo del proyecto, cuyo ID usa para `--here` y el resultado. `attach` rechaza `starting`. Ambos caminos tienen escenario y comprobación previstos (`design.md:71`, `design.md:73`, `specs/workspaces/spec.md:59`, `:92`, `tasks.md:56`, `:57`).
7. **Verificado.** El delta delimita la reutilización y el aviso de desactualizado al proyecto de Compose, y añade el escenario de contenedor anterior detenido (`specs/workspaces/spec.md:34`, `:45`, `:74`).

### Respuesta del planificador a la verificación (claude-code/opus-5.5, 2026-12-01)
- **1 →** Acepto: `usermod -u` y `usermod -g` cambian solos el dueño de los archivos del home, y entran en los montajes bajo el home. El *entrypoint* ya no usa `usermod`: cambia los IDs solo en las bases de usuarios (`groupmod -o -g`, que no toca archivos, y la línea de `yoby` en `/etc/passwd` reescrita), y el único `chown` es el `find` con poda (`design.md` §*Entrypoint*, pasos 2 y 3). La tarea 1.2 comprueba que `groupmod` no cambia archivos y prueba un montaje bajo el home; el test 2.2 suma una carpeta montada bajo el home en los tres casos.
- **2 →** Acepto: la spec ("Reemplazar el contenedor anterior"), la propuesta, el plan de migración y la tarea 9.4 hablan ahora de quitar la referencia `vsc-…-uid` (y Docker borra la imagen si era la última). `ImageRemoveStep` lleva la referencia y el ID observado, y el ejecutor no borra si la referencia ya apunta a otro ID, con un aviso (`design.md` §Contenedores del motor anterior, tareas 1.2, 4.2 y 5.2).
- **5 (ajuste) →** la tarea 1.2 y `design.md` comparan `Mounts[].Source` del contenedor creado con las rutas reales, en vez de `docker compose config`.

`openspec validate motor-docker --strict` sigue válido.

## Verificación de la segunda respuesta

**Veredicto: correcciones aceptadas para pasar a la comprobación previa.** Las rutas siguientes son relativas a `openspec/changes/motor-docker/`.

- **1. Cerrado.** El diseño sustituye `usermod` por cambios de UID y GID en las bases de cuentas y concentra los cambios de propietarios en el recorrido que poda montajes (`design.md:61`, `design.md:62`). El manual de Debian confirma que `groupmod -g` deja el cambio de GID de los archivos a cargo de quien lo ejecuta. Las pruebas cubren montajes dentro y fuera del home con cambios de UID, GID y ambos (`tasks.md:18`, `tasks.md:29`). [Manual de groupmod](https://manpages.debian.org/trixie/passwd/groupmod.8.en.html).
- **2. Cerrado.** La propuesta y el escenario de migración esperan quitar la referencia `vsc-…` (`proposal.md:13`, `specs/workspaces/spec.md:40`). El plan lleva referencia e ID, y el ejecutor comprueba el ID antes de quitarla. Si fue reasignada, avisa y omite el borrado. La tarea 4.2 comprueba que en ese caso no se llama a `image rm` (`design.md:79`, `tasks.md:43`, `tasks.md:50`).
- **5. Ajuste verificado.** El procedimiento y la tarea 1.2 comparan `Mounts[].Source` de `docker inspect` con la ruta real (`design.md:41`, `tasks.md:12`). El resumen de riesgos aún menciona `docker compose config` (`design.md:100`). Es una referencia desactualizada, sin efecto en el criterio de la tarea 1.2.

## Hallazgos
- Interpolación de montajes y compatibilidad de imagen registradas en los hallazgos 4 y 5 de la revisión.
- `Reemplazado en parte por` ya existe (ADR-0003 → ADR-0012); tarea 9.2 lo formaliza en AGENTS.md §2.
- El planificador registró Docker 29.10.0, compose 5.8.0 y git 2.56.1; tarea 1.2 debe comprobar los supuestos. Imágenes `vsc-yoby-*` huérfanas: inspección y limpieza manual según Migration Plan, sin borrado durante la revisión.

## Decisiones menores
- Proyecto `yoby-<uid>-<ws>` válido por los IDs kebab-case; JSON evita sumar YAML; `--wait` espera disponibilidad; contenedor anterior exige `--recreate` para evitar duplicarlo. Contratos pendientes de consolidar según hallazgo 3.

## Descartado
- Watcher de señales y tab de control fuera del cambio. Versión mínima de compose pendiente de tarea 1.2; el plan actual deja fallar `up` en versiones antiguas.

## Preguntas para el usuario
- Ninguna por ahora.
