# Design

## Context

H1 y H2a dejaron el plan como datos, el ejecutor local con pasos `Always` y deshacer en orden inverso, las slices `catalog`, `target`, `identity` y `workspace`, y el test de fronteras con su lista blanca estricta ([ADR-0009](../../../docs/adr/0009-organizacion-del-codigo-y-dependencias-base.md)). `workspace create` ya crea la estructura y clona con el agente temporal del perfil. Los requisitos están en `specs/`. Una decisión de este cambio sigue vigente después de archivarlo y está en un ADR nuevo, en estado *Propuesto* hasta archivar:

- **[ADR-0012](../../../docs/adr/0012-runtime-del-target.md), "Runtime del target":** de dónde salen Node y el CLI de devcontainer, cómo se verifican, dónde quedan y cuándo se instalan. Reemplaza el momento de instalación del ADR-0003.

## Goals / Non-Goals

**Goals:**
- Que `open` sea idempotente: repetirlo no crea nada de más y retoma lo que falte.
- Que lo único que yoby ejecute en el target sea la configuración que genera, nunca la de los repositorios.
- Que ninguna prueba automática abra una ventana en el escritorio del usuario.

**Non-Goals:**
- Que el ejecutor o los planes ya sirvan para un target remoto. Se mantiene la separación entre los pasos del target y los del host para no impedirlo (H4).
- Mostrar el progreso de `devcontainer up` paso a paso. Basta con un mensaje por fase en la salida de error estándar.

## Decisions

### Paquetes

| Paquete | Tipo (ADR-0009) | Responsabilidad nueva |
| :--- | :--- | :--- |
| `internal/workspace` | Slice | Borde: observar la carpeta del workspace y qué repositorios faltan. Núcleo: plan de `open` y contenido de `.yoby/devcontainer.json` |
| `internal/target` | Slice | Núcleo: versiones y checksums fijados por arquitectura, rutas de `user/runtime/` y plan de instalación del runtime |
| `internal/experience` | Slice (nueva) | Núcleo: referencia de la imagen de experiencia que espera esta versión de yoby |
| `internal/terminal` | Slice (nueva) | Núcleo: elegir la terminal y armar su línea de comandos y su entorno |
| `internal/sys/docker` | Adaptador (nuevo) | `docker info`, `image inspect` y buscar e inspeccionar contenedores por etiqueta |
| `internal/sys/devcontainer` | Adaptador (nuevo) | Ejecutar `node devcontainer.js up` y `exec` con el runtime de `user/runtime/` |
| `internal/sys/download` | Adaptador (nuevo) | Descargar a la caché con `net/http` y verificar el checksum. Solo biblioteca estándar |
| `internal/sys/terminal` | Adaptador (nuevo) | Buscar kitty o ghostty en el `PATH` y lanzarlas como proceso independiente |
| `internal/sys/local` | Adaptador | Pasos nuevos del ejecutor y reexportación de las observaciones nuevas |

Se sigue el patrón de H2a: `internal/commands` observa a través de `internal/sys/local`, que reexporta las funciones de los adaptadores, como ya hace con `AgentIsAlive` o `CheckGitIdentity`. Cambios en la lista blanca de `internal/archtest/archtest_test.go`:

| Paquete | Puede importar (además de lo actual) |
| :--- | :--- |
| `internal/commands` | `internal/experience`, `internal/terminal` |
| `internal/workspace` | `internal/experience` |
| `internal/experience` | — |
| `internal/terminal` | `internal/catalog`, `internal/config`, `internal/plan` |
| `internal/sys/local` | `internal/sys/docker`, `internal/sys/devcontainer`, `internal/sys/download`, `internal/sys/terminal` |
| `internal/sys/docker`, `internal/sys/devcontainer`, `internal/sys/download`, `internal/sys/terminal` | — |

### Un plan del target y uno del host

`open` arma dos planes. Así, en H4, el del target pasa al ejecutor SSH y el del host sigue en el local.

1. **Plan del target**, en este orden: estructura de carpetas (la raíz con `0700` primero), punto de control, instalación del runtime si falta, punto de control, agente temporal y clonado de los repositorios que faltan, `.yoby/devcontainer.json` (escritura atómica) y `devcontainer up`. En `AlwaysSteps`, detener el agente y borrar el config SSH temporal, como en `create`. La estructura va antes que el runtime porque `missingDirs` crea los padres que faltan con `0755` y un `MkdirStep` posterior no corrige una carpeta que ya existe: extraer primero en `<raíz>/user/runtime/` dejaría la raíz accesible por otros.
2. **Plan del host:** abrir la ventana (`TerminalLaunchStep`) o, con `--here`, conectarse (`AttachStep`). `yoby attach` aplica solo un `AttachStep`.

**Pasos nuevos** en `internal/plan`: `RuntimeInstallStep` (URL, checksum, archivo en caché y carpeta destino), `DevcontainerUpStep` (rutas de Node y del CLI, carpeta `.yoby`, configuración, etiquetas de identidad y si se recrea), `AttachStep`, `TerminalLaunchStep` (binario, argumentos y entorno) y `CheckpointStep`.

**Puntos de control.** La spec "Clonado fallido al abrir" pide conservar la estructura y los clones que salieron bien, pero el ejecutor deshace todo lo creado en la ejecución. `CheckpointStep` vacía la lista de deshacer del ejecutor: lo hecho antes queda. El plan pone uno después de la estructura, otro después del runtime y otro después de cada clonado completo (incluido su cambio de rama). Si falla el segundo clonado, solo se deshace su clon parcial, y los `AlwaysSteps` siguen corriendo antes de deshacer. **Alternativas descartadas:** un plan por repositorio, que inicia el agente y pide la passphrase una vez por repositorio; y una marca de "conservar" en cada paso, que repartiría la misma regla en todos los tipos de paso.

**El agente solo si hay que clonar.** Si no falta ningún repositorio, el plan no incluye el agente y `open` no exige llaves en `local.toml`. Esto cumple "Perfil sin llaves utilizables", porque ese `open` no necesita el perfil.

**Comprobaciones previas.** `internal/commands` las hace en el orden de la spec "Comprobaciones antes de abrir", reutilizando las de `workspace create` para la raíz (`os.Stat`), el largo de `agent-local.sock` (`identity.ValidateSocketPath`) y las llaves (`identity.ResolveKeys`, solo si faltan repositorios). La terminal va antes que Docker para que sus errores se prueben sin Docker, y porque es más barata de observar. `yoby attach` hace las suyas en el orden de su spec.

### Invocación del CLI de devcontainer

- `--workspace-folder <ws>/.yoby` y `--override-config <ws>/.yoby/devcontainer.json`, más `--mount-workspace-git-root false`. **No** se usa el repositorio como carpeta del workspace, porque el CLI leería su `.devcontainer/` y combinaría la configuración de yoby encima. Esto se comprueba primero con el CLI fijado (tarea 1.2), con un repositorio que trae su propio `devcontainer.json`.
- `--id-label` con `yoby.workspace`, `yoby.project` y `yoby.owner` (UID). `--remove-existing-container` solo con `--recreate`. `--log-format json`: yoby captura la salida y, si falla, muestra las últimas líneas del registro.
- `devcontainer.json` generado: `image`, `remoteUser: "yoby"`, `updateRemoteUserUID: true` y `workspaceMount` explícito (`repositories/` en `/workspace/repositories`). `workspaceFolder` en el repositorio principal, o en `/workspace/repositories` si el proyecto no tiene repositorios. `mounts` con los otros cuatro montajes de la spec. `containerEnv` con `SSH_AUTH_SOCK` y `HISTFILE=/persistent/state/bash_history`. `runArgs` con `--hostname <ws>`, `--label yoby.image=<Id de la imagen de experiencia>` y `--label yoby.config=<sha256>`. El hash se calcula sobre el JSON generado **sin** las etiquetas `yoby.*` de `runArgs`, para que no dependa de sí mismo ni del ID de la imagen. Nunca `--restart`.
- **Contenedor desactualizado:** se compara la etiqueta `yoby.image` del contenedor con el `Id` actual de la imagen de experiencia, y `yoby.config` con el hash de la configuración recién generada. Si alguna difiere, va un aviso. **No** se compara el `Image` del contenedor: con un UID o GID del host distinto de 1000, `updateRemoteUserUID` hace que el CLI construya una imagen derivada (`vsc-…-uid`), cuyo ID nunca coincide con el de la experiencia y daría un aviso permanente.
- **Attach:** `devcontainer exec --workspace-folder <ws>/.yoby --override-config <ws>/.yoby/devcontainer.json` con las mismas `--id-label`, seguido de `zellij attach --create <ws>`, con la entrada y la salida de yoby heredadas. Sin `--workspace-folder` ni `--override-config`, el CLI no sabe el `workspaceFolder` ni el `remoteUser`, y buscaría un `.devcontainer/` en la carpeta actual del host. El proceso **no** va atado al `ctx` del comando: en H2a, `main.go` cancela el `ctx` con la primera señal, y `exec.CommandContext` mataría al hijo con `SIGKILL`, dejando la terminal en modo crudo. Mientras dura la conexión, yoby se suscribe con `signal.Notify` a `SIGTERM`, `SIGHUP` y `os.Interrupt`: reenvía al hijo solo `SIGTERM` y `SIGHUP`, ignora `SIGINT` en el padre (le llega al hijo por la terminal) y espera al hijo. Suscribirse también a `os.Interrupt` evita que un segundo `SIGINT` durante el arranque de la conexión mate a yoby, porque el `stop()` de `cmd/yoby/main.go` restaura el comportamiento por defecto después de la primera señal. Si el hijo termina con 0, `attach` termina con 0; con cualquier otro código, falla con código 1 y `workspace.attach_failed` (interfaz-de-comandos solo admite 0, 1, 2 y 3). La terminal se detecta con `ioctl(TCGETS)` en la entrada y la salida estándar (AGENTS.md §4).

### Runtime

La decisión está en el ADR-0012. Para implementarlo:
- Las versiones y los checksums son datos de `internal/target`. `internal/commands` los recibe por una opción interna, para que los tests usen un servidor `httptest` con archivos propios. Ningún test de `go test ./...` usa la red.
- Se usa el tarball `.tar.gz` de Node, que no necesita `xz`, y se extrae con el `tar` del sistema, que conserva los enlaces simbólicos de `bin/`.
- La arquitectura se traduce como `uname -m` (`x86_64` → `x64`, `aarch64` → `arm64`). En H2b sale de `runtime.GOARCH`, porque el target es la máquina actual.
- El implementador toma las versiones vigentes al implementar (la LTS de Node y la última del CLI), con los checksums de `SHASUMS256.txt` y del campo `dist.integrity` de npm, y comprueba que el CLI siga sin dependencias.

### Imagen de experiencia

- `experience/Dockerfile`, `experience/zellij/config.kdl` y `experience/build.sh`. La referencia `localhost/yoby/experience:dev` vive en `internal/experience`, y un test comprueba que `build.sh` usa el mismo valor. El prefijo `localhost/` hace que un pull accidental falle en vez de traer una imagen homónima de Docker Hub.
- Base `debian:trixie-slim` fijada por digest. Paquetes: `bash`, `ca-certificates`, `git` y `openssh-client`. zellij desde el binario de su release (musl), fijado por SHA-256 para cada arquitectura.
- Usuario `yoby` con UID y GID 1000, home `/home/yoby` y shell `/bin/bash` (`useradd -s /bin/bash`; sin `-s`, Debian asigna `/bin/sh`, que es `dash` e ignora `HISTFILE`). `/etc/bash.bashrc` agrega `shopt -s histappend` y `PROMPT_COMMAND='history -a'`, para que cada comando llegue al historial en cuanto se ejecuta: `--recreate` elimina el contenedor con `SIGKILL`, y bash solo escribe el historial al salir limpiamente. La imagen crea con ese usuario todos los padres de los puntos de montaje del ADR-0004: `/workspace/{repositories,inbox,sandbox,.mise}`, `/persistent/{state,identities}`, `/run/yoby/agent`, `/opt/yoby/bin`, `~/.config/mise` y `~/.local/share/{mise,yoby/agents}`.
- `config.kdl` completo, partiendo de `zellij setup --dump-config` de la versión fijada, con `copy_on_select true`, `show_startup_tips false`, `show_release_notes false` y `default_shell "bash"`, y sin `copy_command`, para usar OSC 52 ([ADR-0006](../../../docs/adr/0006-interaccion-entre-host-y-workspace.md)). Va en `/etc/yoby/zellij/config.kdl` con `ZELLIJ_CONFIG_FILE`. En H3 pasa a una plantilla de mise ([ADR-0005](../../../docs/adr/0005-mise-como-motor-de-capas.md)).
- Sin mise ni `CMD` propio: el CLI de devcontainer mantiene vivo el contenedor (`overrideCommand`).

### Terminal

- **Detección:** `exec.LookPath` de `kitty` y `ghostty`. La regla de elección está en la spec `terminal`.
- **Líneas de comandos:**
  - kitty: `kitty --class <clase> --title "yoby · <ws>" <yoby> attach <ws>`.
  - ghostty: `ghostty --class=<clase> --title="yoby · <ws>" -e <yoby> attach <ws>`.
  - `<yoby>` es `os.Executable()`. `YOBY_WORKSPACE` se agrega al entorno del proceso.
- **Clase `dev.yoby.ws-<ws>`:** ghostty exige un ID de aplicación GTK, con al menos un punto y ningún segmento que empiece por un dígito, y los IDs de yoby sí pueden empezar por un dígito. Se usa la misma clase en kitty, para que los atajos del escritorio (H6) tengan una sola regla.
- **Lanzamiento:** proceso nuevo con `Setsid`, la entrada y la salida a `/dev/null`, sin esperar (`Start` y `Release`). **Alternativa descartada:** `kitty @ launch --type=os-window`, que exige `allow_remote_control` y mete la ventana en una instancia del usuario con su configuración.

### Aperturas simultáneas

`flock` no bloqueante sobre `$XDG_RUNTIME_DIR/yoby/locks/<target>-<ws>.lock`, tomado por `internal/commands` durante todo `open`. Si `XDG_RUNTIME_DIR` no está definida, se usa `<os.TempDir()>/yoby-<uid>/locks/`, creada con `0700`, para que dos usuarios de la misma máquina no compartan locks (ADR-0001, servidores compartidos). El lock va en el host y no en `.yoby/`, porque esa carpeta puede no existir todavía.

### `terminal` en `local.toml`

Se lee como `*string`, para distinguir el campo omitido (se aplica la regla de "Terminal sin declarar") de `terminal = ""`, que es un valor inválido y da `config.local_invalid`.

### Tests

- **`PATH` aislado, siempre:** en este host, `kitty` y `ghostty` reales viven en `/usr/bin`, junto con `docker`, `git` y `tar`. Anteponer una carpeta al `PATH`, como hace `internal/cli/e2e_test.go`, deja visibles las terminales reales: un test de "Terminal declarada sin instalar" abriría una ventana en el escritorio del usuario. Todo test que pueda llegar a lanzar una terminal arma su `PATH` con **una sola** carpeta propia, que tiene enlaces simbólicos solo a los binarios permitidos (la lista sale de la tarea 1.2), más las terminales falsas que el escenario necesite. Un helper hace fallar el test, antes de ejecutar yoby, si `kitty` o `ghostty` se resuelven fuera de esa carpeta, con `exec.LookPath` y `filepath.EvalSymlinks` (ninguna terminal falsa puede ser un enlace a una real). El helper vive en `internal/cli/isolatedpath_test.go` y sirve a los tests de `internal/cli`. Para los tests de `open`, `e2e_test.go` deja de concatenar `os.Getenv("PATH")`. Como un `_test.go` no se puede importar desde otro paquete, `internal/sys/terminal` usa un `t.TempDir()` propio como `PATH`, con la misma guarda.
- **Núcleo, unitarios:** el plan de `open` (faltan repositorios o no, puntos de control, agente solo si se clona, `--recreate`), `devcontainer.json` comparado con archivos de referencia, el plan del runtime (instalado o no, arquitectura no soportada), la elección de terminal y las líneas de comandos y la clase.
- **Adaptadores, sin Docker:** la descarga contra `httptest` (checksum correcto, incorrecto y sin red). El ejecutor con `CheckpointStep` y `RuntimeInstallStep` (extracción interrumpida). El lanzamiento de la terminal con un `kitty` o `ghostty` **falso** en un `PATH` temporal, que escribe sus argumentos y su entorno en un archivo.
- **testscript, en `go test ./...`:** los errores que no necesitan Docker (workspace inexistente, target remoto o inalcanzable, `docker` ausente del `PATH`, terminal sin configurar o sin instalar, `attach` sin terminal y `--here --json`), con terminales falsas en el `PATH` aislado.
- **Integración, solo con `YOBY_INTEGRATION=1`:** Docker real, la imagen de `experience/build.sh` y el runtime real. `YOBY_INTEGRATION_CACHE` permite reutilizar las descargas. Usa siempre el `PATH` aislado y el `kitty` falso. Se salta con un mensaje si falta Docker y limpia sus contenedores por etiqueta al terminar. `--here` y `attach` necesitan una terminal, así que se prueban bajo un PTY (`ttyin`/`ttyout` de testscript o un PTY abierto en Go), desconectándose con el atajo de detach de zellij, enviado por el maestro del PTY, y comprobando con `zellij list-sessions` (por `docker exec`) que la sesión sigue viva, tal como compruebe la tarea 1.2. `zellij kill-session` queda solo para la limpieza. Que `--here` no busque ninguna terminal gráfica se prueba además en `internal/commands`, con un aplicador de prueba: el plan del host no tiene `TerminalLaunchStep`.
- **Verificación en vivo, a cargo del usuario:** abrir kitty y ghostty de verdad. Ningún agente las ejecuta (AGENTS.md §4).

## Risks / Trade-offs

- **[El CLI de devcontainer combina el `devcontainer.json` de un repositorio o monta la raíz git]** → tarea 1.2 antes de escribir código, y un test de integración permanente con un repositorio que trae su propio `.devcontainer/`.
- **[UID del host distinto de 1000]** → `updateRemoteUserUID` cambia el UID y `usermod` corrige el dueño del home, pero no el de `/workspace` ni `/persistent`. Ninguna capacidad de H2b escribe ahí fuera de los montajes. La integración solo cubre el UID de la máquina que la corre; queda anotado en el handoff.
- **[Docker rootless o Podman]** → fuera de la v0.1: el ajuste de UID no da los permisos esperados en los montajes. H2b no lo detecta; queda anotado en el handoff para H3/H4.
- **[Clase, título o instancia única distintos de lo esperado en kitty o ghostty]** → verificados en la documentación, no en vivo ([ADR-0006](../../../docs/adr/0006-interaccion-entre-host-y-workspace.md)). La verificación en vivo del usuario es una tarea explícita.
- **[El primer `open` descarga unos 50 MB]** → el resultado dice que se instaló el runtime, y la descarga queda en la caché.
- **[El tag `:dev` se reconstruye en el mismo nombre]** → el aviso de contenedor desactualizado lo detecta comparando la etiqueta `yoby.image` con el ID actual de la imagen.
- **[Un test de terminal ve una terminal real]** → `PATH` aislado y helper de guarda (tarea 1.4), obligatorios en todo test que pueda lanzar una terminal.
