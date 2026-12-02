# Design

## Context

H2b dejó `yoby open` y `yoby attach` funcionando en la máquina actual con el CLI de devcontainer: `internal/sys/devcontainer` lo invoca, `internal/sys/download` y `internal/target/runtime.go` instalan Node y el CLI en `user/runtime/`, y `internal/workspace/open.go` genera `.yoby/devcontainer.json` y el plan del target. La decisión que sigue vigente después de archivar está en un ADR nuevo, en estado *Propuesto* hasta archivar:

- **[ADR-0013](../../../docs/adr/0013-motor-con-docker-compose.md), "Motor de ejecución con Docker Compose":** el proyecto de compose por workspace, la configuración generada literal (`.yoby/compose.json`), cuál es el contenedor de un workspace, el contrato de `yoby.config`, el contrato de la imagen (versión, *entrypoint*, `/run/yoby/ready` y contenedor listo) y las dependencias del target. Reemplaza el ADR-0012 y partes del ADR-0003 y del ADR-0004. Este diseño solo explica cómo implementarlo.

## Goals / Non-Goals

**Goals:**
- Mantener todo lo que H2b especifica (idempotencia, puntos de control, comprobaciones previas en orden, aviso de desactualizado, `--here`, `attach` y el manejo de señales), cambiando solo el motor.
- Que el ejecutor siga separando el plan del target del plan del host, para que H4 lleve el del target por SSH.

**Non-Goals:**
- Servicios del proyecto en el compose (H7). La configuración generada tiene un solo servicio, pero su forma permite sumar otros.
- Descargar la imagen de experiencia de un registro (H3).

## Decisions

### Paquetes

| Paquete | Cambio |
| :--- | :--- |
| `internal/sys/devcontainer` | Se elimina. El manejo de la sesión interactiva (señales y código de salida) pasa a `internal/sys/docker` |
| `internal/sys/download` | Se elimina: no queda ninguna descarga |
| `internal/target` | Se eliminan `runtime.go` y sus tests. Queda la resolución de targets |
| `internal/sys/docker` | Comprobar el plugin de compose, `compose up`, `exec` interactivo, eliminar un contenedor y una referencia de imagen, leer las etiquetas de una imagen, y devolver de cada contenedor su referencia de imagen (`Config.Image`) y el estado de su *healthcheck* |
| `internal/sys/local` | Se elimina `runtime.go`; el ejecutor cambia los pasos del motor y reexporta las observaciones nuevas |
| `internal/plan` | Salen `RuntimeInstallStep` y `DevcontainerUpStep`; entran `ComposeUpStep`, `ContainerRemoveStep` e `ImageRemoveStep`; `AttachStep` cambia sus campos |
| `internal/workspace` | Genera la configuración de compose en lugar de `devcontainer.json`; el plan de `open` pierde el runtime |
| `internal/commands` | Sin runtime; comprueba el plugin de compose y el contrato de la imagen, detecta contenedores del motor anterior y elige el contenedor listo para conectarse |
| `internal/experience` | Suma la versión del contrato que espera esta versión de yoby |
| `experience/` | *Entrypoint* nuevo y `Dockerfile` con la etiqueta del contrato |

Lista blanca de `internal/archtest/archtest_test.go`: `internal/sys/local` deja de importar `internal/sys/devcontainer` e `internal/sys/download`, y ambos salen de la lista. No entra ninguna dependencia nueva.

### Configuración de compose

- **Archivo `.yoby/compose.json`, generado con `encoding/json`** (ADR-0013). Compose acepta JSON porque es YAML válido. **Alternativa descartada:** una librería de YAML, que sería una dependencia nueva solo para escribir un archivo que nadie edita a mano. La tarea 1.2 comprueba que `docker compose -f compose.json` lo lee.
- **Literal:** cada valor de texto se escribe con `$` escapado como `$$`. yoby escribe además `.yoby/compose.env` vacío y lo pasa con `--env-file`, para que compose no cargue el `.env` de la carpeta del proyecto. La tarea 1.2 lo comprueba con una raíz que contiene `$` y un `.env` en la carpeta, comparando los `Mounts[].Source` del contenedor creado (`docker inspect`) con las rutas reales. `docker compose config` no sirve para eso: vuelve a escribir cada `$` como `$$` al mostrar la configuración.
- **Contenido**, con un servicio `workspace`:
  - `image`: la referencia de `internal/experience`, con `pull_policy: never`, para que `open` nunca descargue la imagen (spec `experiencia`, "Imagen de experiencia local").
  - `init: true`, `hostname: <ws>` y `restart: "no"`.
  - `environment`: `YOBY_UID`, `YOBY_GID`, `SSH_AUTH_SOCK=/run/yoby/agent/agent.sock` y `HISTFILE=/persistent/state/bash_history`.
  - `volumes` en sintaxis larga, con `bind.create_host_path: false`, con los cinco montajes de la spec "Montajes del workspace". Así compose falla, en vez de crear como root una carpeta que falte (AGENTS.md §4).
  - `labels`: `yoby.workspace`, `yoby.project`, `yoby.owner` y `yoby.config`.
  - `healthcheck`: que exista `/run/yoby/ready`, con un intervalo corto.
- **Invocación:** `docker compose -p yoby-<uid>-<ws> -f <ws>/.yoby/compose.json --env-file <ws>/.yoby/compose.env --project-directory <ws>/.yoby up -d --wait`, con `--no-recreate` o, con `--recreate`, `--force-recreate`. El mismo comando crea el contenedor, arranca uno detenido o deja en paz uno en marcha. `--wait` espera el *healthcheck*, y eso cumple "Usuario ajustado antes de usarse". Del entorno del proceso se quitan las variables `COMPOSE_*` del usuario, para que no cambien el proyecto (por ejemplo, `COMPOSE_PROFILES`).
- **Contenedor desactualizado:** el contrato está en el ADR-0013. Para implementarlo, se compara el `Image` del contenedor con el `Id` de la imagen de experiencia, y la etiqueta `yoby.config` con el hash recién calculado. La etiqueta `yoby.image` de H2b ya no hace falta. **Alternativa descartada:** la etiqueta `com.docker.compose.config-hash`, que es un detalle interno de compose.

### Contrato de la imagen

`internal/experience` fija la versión del contrato (`1`), y `experience/Dockerfile` la declara con `LABEL dev.yoby.experience.contract="1"`. Un test comprueba que los dos valores coinciden, como ya se hace con la referencia de la imagen y `build.sh`. `yoby open` lee las etiquetas de la imagen (`docker image inspect`) después de comprobar que existe. Si falta la etiqueta o es otra versión, falla con `experience.image_incompatible` antes de modificar nada y, en particular, antes de borrar un contenedor del motor anterior. Así, la imagen de H2b, que sigue con el mismo tag, nunca llega a `compose up`.

### *Entrypoint* de la imagen

`experience/entrypoint.sh`, copiado a `/usr/local/bin/yoby-entrypoint`, con `USER root` y `ENTRYPOINT` en el `Dockerfile`:

1. Borra `/run/yoby/ready`, que puede quedar de un arranque anterior.
2. Si `YOBY_UID` o `YOBY_GID` difieren de los del usuario `yoby`, cambia los IDs **solo en las bases de usuarios**, sin recorrer archivos: `groupmod -o -g` para el grupo, que no toca archivos, y la línea de `yoby` en `/etc/passwd` reescrita con los campos de UID y GID nuevos (por ejemplo, con `awk` y un renombrado atómico). **No** se usa `usermod -u` ni `usermod -g`: los dos cambian solos el dueño de los archivos del home, y ese recorrido entra en los montajes que caigan bajo el home, como los que prevé el ADR-0004 ([`usermod`](https://manpages.debian.org/trixie/passwd/usermod.8.en.html)). El único cambio de dueño es el del paso 3.
3. Lee los puntos de montaje del contenedor en `/proc/self/mountinfo` y da la propiedad a `yoby` con `find /home/yoby /workspace /persistent /run/yoby /opt/yoby -xdev`, **podando cada punto de montaje** (`-path <montaje> -prune`), filtrado por el UID o el GID anteriores y con `chown -h`. La poda excluye el punto de montaje y todo lo que tiene dentro, sin depender de quién sea su dueño, también bajo el home. `find -xdev` solo, en cambio, visita el punto de montaje: si el directorio montado tiene el UID o el GID anteriores, `chown` le cambiaría el dueño en el target. **Alternativas descartadas:** `chown -R`, que recorre los repositorios montados; y confiar en que el dueño del montaje ya es el usuario del target, que falla cuando solo cambia uno de los dos IDs o cuando la carpeta es de otro usuario.
4. Crea `/run/yoby/ready` y ejecuta `exec sleep infinity`. Con `init: true`, el proceso 1 es el *init* de Docker, que reenvía las señales.

Sin `YOBY_UID` y `YOBY_GID`, el *entrypoint* no ajusta nada, para que `docker run` de la imagen siga funcionando.

### `attach`

`docker exec -it --user yoby -w <carpeta de trabajo> <contenedor> zellij attach --create <ws>`.

**Qué contenedor.** Una función pura elige, entre los contenedores encontrados por etiquetas, el del proyecto `yoby-<uid>-<ws>` que esté en marcha y con el *healthcheck* en `healthy`. Si no hay ninguno, no se conecta.
- `yoby attach` la usa en su comprobación previa. Uno en marcha pero `starting` da `workspace.not_running`, igual que uno detenido.
- `yoby open --here` vuelve a observar después de aplicar el plan del target y arma el plan del host con el contenedor elegido, que después de `--recreate` es el nuevo. Si la observación falla o no hay contenedor listo, `open` falla con código 1 y `docker.error`, sin conectarse a otro contenedor ni con un ID vacío. Lo mismo vale para el ID del resultado sin `--here`. La carpeta de trabajo es la misma que antes: el repositorio principal o `/workspace/repositories`. El manejo de señales y del código de salida de H2b se mueve sin cambios a `internal/sys/docker`: fuera del `ctx`, reenvío de `SIGTERM` y `SIGHUP`, `SIGINT` ignorado en el padre y `workspace.attach_failed` con código 1 si el hijo termina con otro código.

### Contenedores del motor anterior

- **Detección:** un contenedor con las etiquetas `yoby.workspace`, `yoby.project` y `yoby.owner` del workspace cuya etiqueta `com.docker.compose.project` no es `yoby-<uid>-<ws>`.
- **Sin `--recreate`:** `workspace.legacy_container` en las comprobaciones previas, después de la imagen de experiencia y antes de modificar nada.
- **Con `--recreate`:** el plan del target pone `ContainerRemoveStep` y después `ImageRemoveStep` justo antes de `ComposeUpStep`. El dato sale de la referencia con la que se creó el contenedor (`Config.Image`, por ejemplo `vsc-yoby-…-uid`), que el adaptador devuelve junto al ID de su imagen. El núcleo solo agrega `ImageRemoveStep` si esa referencia empieza con `vsc-`, y el paso lleva la referencia y el conjunto de IDs de imagen observados en los contenedores anteriores creados con ella (sin repetir, en orden de aparición): si hay varios contenedores anteriores, el plan quita primero todos los contenedores y después pone un solo `ImageRemoveStep` por referencia. Antes de borrar, el ejecutor comprueba que la referencia siga apuntando a alguno de esos IDs; si la reasignaron a una imagen ajena desde que se crearon los contenedores, no borra nada y lo avisa en el resultado.
- **Qué se borra:** `docker image rm <referencia>`, sin forzar. Si la imagen tiene otras etiquetas, Docker solo quita esa referencia, y la imagen queda con las demás: alcanza, porque la referencia `vsc-…` es lo que creó H2b. Si era la última, Docker borra la imagen. Si otro contenedor la usa, Docker se niega, y eso va como aviso en el resultado, no como error ([`docker image rm`](https://docs.docker.com/reference/cli/docker/image/rm/)). Es un paso de limpieza: cualquier otro fallo de `image inspect` o `image rm` también es un aviso con el detalle de Docker, y solo cortan el plan Docker no disponible y la cancelación. La ausencia y el conflicto se reconocen por la forma del mensaje del daemon, no por subcadenas.

### Plan del target

El mismo orden de H2b sin el runtime: estructura (la raíz con `0700` primero), punto de control, agente temporal y clonado de lo que falte (con un punto de control por repositorio), `.yoby/compose.json` y `.yoby/compose.env` con escritura atómica, contenedor del motor anterior (solo con `--recreate`) y `ComposeUpStep`. El plan del host cambia solo en que su `AttachStep` lleva el contenedor elegido después de aplicar el plan del target.

### Tests

- **Núcleo, unitarios:** la configuración de compose contra archivos de referencia en `internal/workspace/testdata/` (sin repositorios, con dos, y con una raíz que contiene `$`), el hash sin `yoby.config`, el plan de `open` con y sin contenedor anterior (con referencia `vsc-…` y con otra), la elección del contenedor listo (del proyecto o no, en marcha o no, `healthy` o `starting`), y los argumentos de `compose up` y de `exec`.
- **`internal/commands`:** el orden de las comprobaciones (compose después de Docker y antes de la imagen, contrato después de la imagen, contenedor anterior al final), `experience.image_incompatible` sin borrar el contenedor anterior, `workspace.legacy_container` en marcha y detenido, el aviso de desactualizado sin `yoby.image`, `--here --recreate` con el contenedor nuevo, `attach` con un contenedor `starting`, y el resultado sin runtime.
- **Integración, solo con `YOBY_INTEGRATION=1`:** los escenarios de H2b, más:
  - el proyecto `yoby-<uid>-<ws>` y la misma lista de imágenes antes y después;
  - un repositorio con su propio `compose.yaml`;
  - un contenedor del motor anterior, simulado con `docker create` y las etiquetas, con una imagen `vsc-…-uid` etiquetada para la prueba;
  - el UID ajustado: `docker run` de la imagen con una carpeta montada que contiene un archivo, ambos del usuario actual, en tres casos: solo cambia el UID (`YOBY_UID=1234`, `YOBY_GID` igual al actual), solo cambia el GID, y cambian los dos (`1234:1234`). Además, una segunda carpeta del usuario actual montada bajo el home (por ejemplo, en `~/.local/share/mise`). En cada caso se comprueban los IDs de `yoby`, los dueños del home y de los padres, y que ni las carpetas montadas ni sus archivos cambiaron de dueño. No hace falta otro usuario en el host.
- **`PATH` aislado** como en H2b: la lista de binarios permitidos pierde `node`, `tar` y `gzip`, si ya no hacen falta, y mantiene `docker` (el plugin de compose se encuentra por la configuración de Docker, no por el `PATH`; lo comprueba la tarea 1.2).

## Risks / Trade-offs

- **[El *entrypoint* cambia el dueño de algo montado]** → los IDs se cambian solo en las bases de usuarios, sin `usermod`, y el único `chown` poda cada punto de montaje leído de `/proc/self/mountinfo`. Lo comprueban la tarea 1.2 y el test de integración del UID ajustado, en sus tres casos y con un montaje bajo el home.
- **[Compose interpola `$` o carga un `.env`]** → escape `$$` y `--env-file` propio, comprobados en la tarea 1.2 con los `Mounts[].Source` del contenedor creado, y en los archivos de referencia.
- **[La imagen de H2b sigue con el mismo tag]** → la comprobación del contrato falla antes de modificar nada, y el mensaje pide `experience/build.sh`.
- **[`--wait`, `create_host_path` o `pull_policy` no existen en la versión de compose del target]** → la tarea 1.2 registra la versión mínima que los soporta. Una versión vieja falla en `up` con el error de compose, que yoby muestra.
- **[El *healthcheck* tarda]** → intervalo corto. `--wait` respeta el `ctx` del comando.
- **[`--recreate` borra el contenedor anterior y después falla `compose up`]** → el workspace queda sin contenedor, pero sin perder datos, porque todo lo que importa está en carpetas montadas (ADR-0004). Otro `yoby open` lo crea.
- **[El contenedor arranca como root]** → solo el *entrypoint* y el `sleep` corren como root. Todo lo que lanza yoby corre como `yoby`.
- **[Docker rootless o Podman]** → igual que en H2b, fuera de la v0.1.

## Migration Plan

Para el usuario de H2b, una sola vez:

1. `experience/build.sh`, para reconstruir la imagen con el contrato nuevo. Sin este paso, `yoby open` falla con `experience.image_incompatible` sin tocar nada.
2. `yoby open <ws> --recreate` en cada workspace creado con H2b. Reemplaza su contenedor y quita su referencia `vsc-…-uid`; si era la última referencia de la imagen, Docker la borra.
3. Las imágenes `vsc-yoby-<hash>-uid` sin contenedor, que dejó H2b, se borran a mano con `docker image rm`. El patrón `vsc-yoby-*` no alcanza para elegirlas: también incluye el devcontainer de cualquier repositorio en una carpeta llamada `yoby`, como el de este (`vsc-yoby-<hash>-features` y `vsc-yoby-<hash>-features-uid`). Para listarlas: `docker images --format '{{.Repository}}' 'vsc-yoby-*-uid' | grep -v -- '-features-uid$'`, y antes de borrar cada una, comprobar que `docker ps -a --filter ancestor=<imagen>` sale vacío.
4. `<raíz>/user/runtime/` se puede borrar a mano.

No hay vuelta atrás automática: volver a H2b es volver a su commit y recrear los contenedores.
