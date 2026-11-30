# Tasks

> **Regla para todo el cambio:** ningún agente ejecuta `kitty` ni `ghostty` reales (`kitty <cmd>` y `kitty +kitten <cmd>` abren una ventana en el escritorio del usuario). En este host las dos viven en `/usr/bin`, así que anteponer una carpeta al `PATH` **no** alcanza: todo test que pueda lanzar una terminal usa el `PATH` aislado de la tarea 1.4. La verificación en vivo es la tarea 9.3 y la hace el usuario.

## 1. Decisiones, comprobación previa y estructura

- [x] 1.1 Sumar el ADR-0012 a la tabla de `docs/ARCHITECTURE.md` §6 con "(propuesto)" y a la lista de `AGENTS.md` §1; verificar que los enlaces de `design.md` y `proposal.md` apuntan a archivos existentes.
- [x] 1.2 Comprobar, con el CLI de devcontainer de la versión que se va a fijar y una imagen cualquiera (por ejemplo, `debian:trixie-slim`), los supuestos de `design.md` §Invocación:
  - con `--workspace-folder <tmp>/.yoby`, `--override-config` y un `workspaceMount` hacia una carpeta que trae `.devcontainer/devcontainer.json` con otra imagen y un `postCreateCommand`, el contenedor usa la imagen de la configuración de yoby y ese comando no corre;
  - `--mount-workspace-git-root false` existe, y `docker inspect` muestra en `.Mounts` exactamente los montajes declarados (sin `.yoby/` ni volúmenes extra);
  - `up` con `--id-label` reutiliza un contenedor en marcha, arranca uno detenido y **no** lo recrea sin `--remove-existing-container` aunque cambien la imagen o la configuración; su salida trae `containerId`;
  - con una imagen de prueba cuyo usuario tiene UID 1001, `updateRemoteUserUID` construye una imagen derivada, y las etiquetas de `runArgs` (`yoby.image`, `yoby.config`) llegan al contenedor;
  - `devcontainer exec --workspace-folder … --override-config …` con las `--id-label` abre en el `workspaceFolder` y con el `remoteUser`;
  - qué binarios del sistema necesita el CLI en el `PATH`, para la lista del `PATH` aislado (tarea 1.4).

  Comprobar también, en la versión de zellij que fije la imagen, que `zellij attach --create <s>` y `zellij setup --check` funcionan como dice `design.md`, cuál es el atajo de detach del preset por defecto, que enviarlo por un PTY desconecta el cliente con la sesión todavía viva en `zellij list-sessions`, y que `zellij kill-session <s>` desde otro proceso la termina (para la limpieza de los tests). Anotar cada resultado en **Hallazgos** de `handoff.md`. Si un supuesto no se cumple, anotarlo, no seguir con el grupo 6 y avisar al usuario, porque cambia el diseño y le toca al planificador.
- [x] 1.3 Crear los paquetes nuevos de la tabla de `design.md` (`internal/experience`, `internal/terminal`, `internal/sys/docker`, `internal/sys/devcontainer`, `internal/sys/download`, `internal/sys/terminal`) con su `doc.go`, y completar la lista blanca del test de fronteras según `design.md` (incluido `internal/terminal` → `internal/catalog`, `internal/config` e `internal/plan`); verificar que `go test ./internal/archtest/` pasa y que falla si `internal/terminal` importa temporalmente `os/exec`.
- [x] 1.4 Escribir en `internal/cli/isolatedpath_test.go` el helper del `PATH` aislado de `design.md` §Tests: una carpeta del test con enlaces simbólicos solo a los binarios permitidos (de la tarea 1.2) y las terminales falsas que se pidan, y una guarda (`exec.LookPath` y `filepath.EvalSymlinks`) que hace fallar el test si `kitty` o `ghostty` se resuelven fuera de esa carpeta. Verificar que la guarda falla con un `PATH` que incluye `/usr/bin`, que falla con una terminal falsa que es un enlace a una real, y que pasa con el aislado. Usarlo en los tests de `internal/cli` que puedan lanzar una terminal (8.3 y 9.1), en los que `e2e_test.go` deja de concatenar `os.Getenv("PATH")`.
- [x] Tests: internal/archtest/archtest_test.go
- [x] Tests: internal/cli/isolatedpath_test.go

## 2. `terminal` en local.toml

- [x] 2.1 Aceptar `terminal` (`"kitty"` o `"ghostty"`) en el esquema de `local.toml`, leído como `*string`, y rechazar cualquier otro valor, incluido `terminal = ""`, con `config.local_invalid`, indicando el campo y los valores aceptados; verificar los escenarios "Terminal válida" y "Terminal desconocida", que `terminal = ""` falla y el campo omitido no, y que los escenarios de `local.toml` de H2a siguen pasando.
- [x] Tests: internal/config/config_test.go
- [x] Tests: internal/commands/catalog_test.go

## 3. Plan y ejecutor

- [x] 3.1 Sumar a `internal/plan` los pasos de `design.md` (`RuntimeInstallStep`, `DevcontainerUpStep`, `AttachStep`, `TerminalLaunchStep` y `CheckpointStep`); verificar que se serializan y se leen de vuelta sin pérdida.
- [x] 3.2 Implementar `CheckpointStep` en el ejecutor local: vacía la lista de deshacer de esa ejecución; verificar con un plan que falla después de un punto de control que lo anterior se conserva, que lo posterior se deshace y que los `AlwaysSteps` corren antes de deshacer.
- [x] 3.3 Agregar la detección de terminal en la entrada **y** la salida estándar (`ioctl(TCGETS)`, AGENTS.md §4), para `attach` y `--here`; verificar que `/dev/null` y una tubería no cuentan como terminal.
- [x] Tests: internal/plan/plan_test.go
- [x] Tests: internal/sys/local/executor_test.go

## 4. Runtime del target

- [x] 4.1 Implementar en `internal/target` (núcleo puro) las versiones y los checksums fijados por arquitectura, las rutas de `user/runtime/` y el plan de instalación (no planifica nada si ya está instalado, y falla con `runtime.unsupported_arch` antes de tocar nada); verificar los escenarios "Runtime ya instalado", "Otra versión ya instalada" (el plan no toca las existentes) y "Arquitectura sin runtime".
- [x] 4.2 Implementar `internal/sys/download`: descarga a la caché con `net/http`, verificación del checksum (SHA-256 y `sha512` de npm) y borrado del archivo si no coincide; verificar contra `httptest` los escenarios "Checksum distinto" y "Sin red", y que un archivo ya verificado en la caché no se vuelve a descargar.
- [x] 4.3 Implementar `RuntimeInstallStep` en el ejecutor: extraer con el `tar` del sistema a una carpeta temporal dentro de `user/runtime/`, renombrar al final y comprobar las versiones; verificar con tarballs de prueba el escenario "Instalación interrumpida" (no queda ninguna versión a medias y un segundo intento la instala completa) y que una versión ya instalada no cambia.
- [x] 4.4 Fijar las versiones reales según el ADR-0012 (la LTS de Node vigente y la última versión del CLI de devcontainer, comprobando que sigue sin `dependencies`), con sus checksums tomados de `SHASUMS256.txt` y de `dist.integrity`; anotar en `handoff.md` las versiones y de dónde salió cada checksum.
- [x] Tests: internal/target/runtime_test.go
- [x] Tests: internal/sys/download/download_test.go
- [x] Tests: internal/sys/local/runtime_test.go

## 5. Imagen de experiencia

- [x] 5.1 Escribir `experience/Dockerfile`, `experience/zellij/config.kdl` y `experience/build.sh` según `design.md` §Imagen (base y zellij fijados, usuario `yoby`, padres de los montajes, `ZELLIJ_CONFIG_FILE`), y la referencia de la imagen en `internal/experience`; verificar con un test que `build.sh` usa la misma referencia, y a mano que `experience/build.sh` termina bien y que `docker run --rm localhost/yoby/experience:dev zellij setup --check` informa una configuración válida.
- [x] Tests: internal/experience/experience_test.go

## 6. Adaptadores de Docker y del CLI de devcontainer

- [x] 6.1 Implementar `internal/sys/docker` (disponibilidad, `image inspect`, buscar contenedores por etiqueta e inspeccionar imagen, etiquetas, estado y política de reinicio); verificar sin Docker que un `PATH` sin `docker` da `docker.unavailable`, y con `YOBY_INTEGRATION=1` el resto contra el Docker real.
- [x] 6.2 Implementar `internal/sys/devcontainer` (argumentos de `up` y de `exec`, ambos con `--workspace-folder` y `--override-config`, captura de `--log-format json` y lectura de `containerId`) y los pasos `DevcontainerUpStep` y `AttachStep` en el ejecutor, con `AttachStep` fuera del `ctx` del comando, reenvío de `SIGTERM` y `SIGHUP` al hijo y cualquier código distinto de 0 traducido a `workspace.attach_failed` (`design.md` §Invocación); verificar los argumentos con tests unitarios, que un `SIGTERM` a yoby llega al hijo en vez de matarlo con `SIGKILL` y que dos `SIGINT` seguidos durante la conexión no matan a yoby (con un hijo de prueba), y con `YOBY_INTEGRATION=1` un `up` y un `exec` no interactivo reales.
- [x] Tests: internal/sys/docker/docker_test.go
- [x] Tests: internal/sys/devcontainer/devcontainer_test.go

## 7. Terminal

- [x] 7.1 Implementar en `internal/terminal` (núcleo puro) la elección de la terminal y su línea de comandos, entorno y clase; verificar los escenarios de "Terminal declarada", "Terminal sin declarar" e "Identidad de la ventana", incluido un workspace cuyo identificador empieza por un dígito.
- [x] 7.2 Implementar `internal/sys/terminal` (búsqueda en el `PATH` y lanzamiento con `Setsid`, sin esperar) y `TerminalLaunchStep` en el ejecutor; verificar con un `kitty` y un `ghostty` **falsos** en un `t.TempDir()` propio usado como único `PATH`, con la misma guarda de la tarea 1.4 (el helper de `internal/cli` no se puede importar desde este paquete), que registran sus argumentos y su entorno en un archivo, que `yoby` no espera a que terminen y que reciben `YOBY_WORKSPACE`.
- [x] Tests: internal/terminal/terminal_test.go
- [x] Tests: internal/sys/terminal/terminal_test.go

## 8. `yoby open` y `yoby attach`

- [x] 8.1 Implementar en `internal/workspace` el borde que observa la carpeta del workspace y los repositorios que faltan, el núcleo que arma el plan del target de `design.md` (estructura con la raíz en `0700` antes que el runtime, puntos de control, agente solo si se clona, rama si falta el principal, `--recreate`) y el contenido de `.yoby/devcontainer.json`, con las etiquetas `yoby.image` y `yoby.config` (el hash sin las etiquetas `yoby.*`); verificar con tests unitarios el orden del plan y, con archivos de referencia en `internal/workspace/testdata/`, el JSON de un proyecto sin repositorios y de uno con dos.
- [x] 8.2 Implementar `Open` y `Attach` en `internal/commands`: comprobaciones previas en el orden de la spec (terminal antes que Docker; raíz, socket y, si faltan repositorios, llaves antes de tocar el disco), lock por workspace, observación del contenedor, aviso de contenedor desactualizado comparando `yoby.image` y `yoby.config`, planes del target y del host, y resultado. Verificar con un aplicador de prueba:
  - los escenarios "Workspace inexistente", "Terminal antes que Docker", "Llaves faltantes con repositorios por clonar", "Sin repositorios que clonar", "Falla el segundo clonado", "Dos aperturas a la vez", "UID distinto del de la imagen" (con una imagen derivada observada), "Contenedor detenido" (de `attach`) y "Resultado en JSON";
  - que `--here` no busca ninguna terminal gráfica ni planifica `TerminalLaunchStep`;
  - las comprobaciones previas de `attach` y su `workspace.not_running` cuando falta la configuración generada;
  - el mapeo de `runtime.checksum_mismatch`, `runtime.download_failed` y `runtime.unsupported_arch`, y de un `*local.CleanupError` a `Warnings`.
- [x] 8.3 Implementar en `internal/cli` `yoby open <ws> [--here] [--recreate]` y `yoby attach <ws>`, con `--here` y `attach` exigiendo terminal y dando código 2 con `--json`; verificar con testscript, en el `PATH` aislado de la tarea 1.4, los escenarios que no necesitan Docker: "Workspace inexistente", "Docker no disponible" (con un `kitty` falso), "Terminal antes que Docker", "Terminal declarada sin instalar", "Las dos terminales instaladas", "Sin terminal" y "Conexión interactiva con --json", y los de `targets` ("Workspace en un target remoto" y "Otra máquina sin alias") a través de `open`.
- [x] Tests: internal/workspace/open_test.go
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/cli/testdata/script/open-errores.txtar
- [x] Tests: internal/cli/testdata/script/open-terminal.txtar
- [x] Tests: internal/cli/testdata/script/attach-sin-terminal.txtar

## 9. Integración con Docker y verificación en vivo

- [x] 9.1 Montar el test de integración de `open`, que solo corre con `YOBY_INTEGRATION=1` y se salta con un mensaje si no hay Docker: construye la imagen con `experience/build.sh`, instala el runtime real (reutilizando `YOBY_INTEGRATION_CACHE` si está definida), usa el `PATH` aislado de la tarea 1.4 con el `kitty` falso y elimina sus contenedores por etiqueta al terminar. Verificar con `YOBY_INTEGRATION=1 go test -count=1 ./internal/cli/ -run Integration`:
  - "Abrir un workspace creado", "Primera apertura en la máquina", "CLI de devcontainer en el PATH", "Imagen ausente" y "Construir y abrir";
  - "Archivo creado dentro del contenedor", "Padre dentro del home", "Herramientas disponibles", "Shell del usuario" y "Configuración válida";
  - "Carpeta del workspace borrada", "Contenido existente", "Repositorio agregado al proyecto", "Repositorio existente" y "Repositorio con su propio devcontainer";
  - "Montajes exactos", "Un contenedor por workspace", "Política de reinicio", "Contenedor detenido" (de `open`), "Recrear" e "Imagen reconstruida" (cambiando una fuente de la experiencia antes de reconstruir);
  - "Historial tras recrear", con una bash interactiva viva dentro del contenedor (alimentada por una tubería o un PTY) mientras se recrea;
  - "Directorio inicial", con `devcontainer exec pwd`;
  - "Sin terminal gráfica" y "Desconectarse", bajo un PTY (`ttyin`/`ttyout` de testscript o un PTY en Go), sin kitty ni ghostty en el `PATH` aislado, desconectándose con el atajo de detach de zellij enviado por el maestro del PTY, y comprobando que yoby termina con código 0 y que `zellij list-sessions` sigue mostrando la sesión. `zellij kill-session` queda solo para la limpieza.
- [x] 9.2 Correr `YOBY_INTEGRATION=1 go test -count=1 ./internal/sys/docker/ ./internal/sys/devcontainer/` y dejar el resultado en `handoff.md`.
- [x] 9.3 **Paso humano (usuario):** avisar al usuario de que esta verificación abre ventanas en su escritorio y pedirle que la haga él, con kitty y con ghostty: `yoby open` abre una ventana con el título `yoby · <ws>` y la clase `dev.yoby.ws-<ws>` (`hyprctl clients` o equivalente), la sesión abre en el repositorio principal sin asistente de zellij, copiar al seleccionar llega al portapapeles del host, cerrar la ventana deja el contenedor en marcha, `yoby attach` vuelve a la misma sesión y desconectarse con el atajo de zellij termina `yoby attach` con código 0 ("Primera sesión", "Ventana de un workspace", "Cerrar la ventana", "Volver a la sesión" y "Desconectarse"). Registrar en `handoff.md` lo que informe el usuario; si no está disponible, dejarlo constar y detenerse.
- [x] Tests: internal/cli/open_integration_test.go
- [x] Tests: internal/cli/testdata/integration-open/open.txtar
- [x] Tests: internal/cli/testdata/integration-open/open-devcontainer-ajeno.txtar
- [x] Tests: internal/cli/testdata/integration-open/open-clonado.txtar
- [x] Tests: internal/cli/testdata/integration-open/open-recreate.txtar

## 10. Cierre

- [x] 10.1 Correr `gofmt -l .`, `go vet ./...`, `CGO_ENABLED=0 go build ./...`, `go test -count=1 ./...`, `YOBY_INTEGRATION=1 go test -count=1 ./...` y `mise exec -- openspec validate open-local --strict`, y dejar el resultado en `handoff.md`.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] 10.2 Pasar el ADR-0012 de *Propuesto* a *Aceptado*, cambiar el `Estado` del ADR-0003 a "Aceptado · Reemplazado en parte por [ADR-0012](./0012-runtime-del-target.md)" (decidido por el usuario en la planificación) y quitar "(propuesto)" de `docs/ARCHITECTURE.md` §6; verificar con `grep -n Propuesto docs/adr/0012*`, que no debe devolver nada.
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] 10.3 Anotar en `docs/ROADMAP.md`, sin hito asignado, detener y borrar workspaces y borrar versiones viejas del runtime; verificar que aparecen en el documento.
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí

## Workflow follow-up

- Archivar el cambio con `/openspec-archive-change` una vez aprobada la revisión, y hacer el commit final en `change/open-local`.
- Integrar en `main` y quitar el worktree con el skill `worktree` (`close`), desde la copia principal. Lo hace el usuario o un agente con su autorización.
