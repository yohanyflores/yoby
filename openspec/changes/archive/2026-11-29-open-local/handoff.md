# Handoff: open-local

## Estado
- **Tarea:** cambio **archivado** el 2026-11-29 en `openspec/changes/archive/2026-11-29-open-local/`, con 54/54 tareas. Las specs se sincronizaron en `openspec/specs/`: se crearon `experiencia` y `terminal`; `interfaz-de-comandos`, `targets` y `workspaces` recibieron requisitos nuevos, y en `catalogo` se modificó "Esquema de local.toml". `openspec validate --specs` pasa. Gate §3.4: sí altera flujos, así que el diagrama de `yoby open` de `docs/ARCHITECTURE.md` §5 suma la instalación del runtime al primer uso. `docs/ROADMAP.md` anota, en Pendiente, la imagen derivada `vsc-…-uid` al borrar un workspace. Las correcciones I1–I6 se commitearon en `2394383`. El sync, el archivado y los ajustes de documentación están **sin commitear**.
  - Verificaciones tras I1–I6: `gofmt -l .` (vacío), `go vet ./...` (OK), `CGO_ENABLED=0 go build ./...` (OK), `go test -count=1 ./...` (PASS), `YOBY_INTEGRATION=1 go test -count=1 ./...` (PASS; 0 contenedores huérfanos y 0 imágenes `vsc-yoby-*` nuevas: 25 antes / 25 después), `mise exec -- openspec validate open-local --strict` (válido).
- **Agente y fecha:** claude-code/opus-5.5 (high):revisor, 2026-11-29

## Roles
- **Planificador:** claude-code/opus-5.5 (high)
- **Revisor de la planificación:** antigravity/Carbon (high)
- **Implementador:** antigravity/Neon (high)
- **Revisor de la implementación:** claude-code/opus-5.5 (high). El usuario reasignó este rol, que antes era de antigravity/Carbon.

## Próximo paso
1. **Usuario:** revisar el diff (sync de specs, archivado, gate de ARCHITECTURE/ROADMAP y handoff) y hacer el commit final en `change/open-local`, o pedirlo explícitamente.
2. **Usuario, desde la copia principal:** cerrar el worktree con el skill `worktree` (`close`). Ese paso integra con *squash* en `main` y quita el worktree y la rama.

## Regla para el implementador
- **No abrir ventanas en el escritorio del usuario.** Nunca ejecutar `kitty` ni `ghostty` reales (`kitty <cmd>` y `kitty +kitten <cmd>` abren una ventana nueva). Las pruebas usan binarios falsos en un `PATH` temporal. La verificación en vivo (tarea 9.3) la hace el usuario, con aviso previo. Si alguna otra prueba lo necesitara, avisar al usuario antes y esperar.
- **`PATH` aislado, nunca antepuesto.** En este host, `kitty` y `ghostty` reales viven en `/usr/bin`, junto con `docker`, `git` y `tar`. Todo test que pueda lanzar una terminal usa el helper de la tarea 1.4: una carpeta propia con enlaces simbólicos solo a los binarios permitidos, más una guarda que hace fallar el test si una terminal se resuelve fuera de ella.

## Hallazgos
- El CLI de devcontainer 0.89.0/0.91.0 no tiene `dependencies` en su `package.json` → promovido a ADR-0012.
- Con `updateRemoteUserUID: true`, `@devcontainers/cli` 0.91.0 deriva `vsc-yoby-*-uid` incluso cuando el UID coincide con 1000; el CLI solo requiere `docker` en `PATH` y `zellij` v0.46.1 se desconecta con `Ctrl+o` + `d` (`\x0fd`) dejando la sesión viva → promovido a `AGENTS.md` §4 y cubierto en tests (`internal/commands/open_test.go`, `internal/sys/devcontainer/devcontainer_test.go`, `internal/cli/open_integration_test.go`).
- Reglas de ID GTK en ghostty (`dev.yoby.ws-<ws>`) y `--class`/`--title` + OSC 52 en kitty y ghostty → verificadas en vivo por el usuario (tarea 9.3, workspace `1-demo`) y `PATH` aislado promovido a `AGENTS.md` §4.
- GNU `tar -xzf` invoca `gzip` desde el `PATH` → cubierto en test `internal/cli/isolatedpath_test.go`.
- En bash, `bash -ic "history"` no carga `HISTFILE` (`-c` desactiva la carga); hay que alimentar `history` por stdin a `bash -i` → cubierto en test `internal/cli/open_integration_test.go`.
- Ajuste de UID distinto de 1000 en `/workspace` y `/persistent` y Docker rootless → promovido a `docs/ROADMAP.md` (notas de H3/H4).

## Decisiones menores
- Runtime instalado en el primer `open` que lo necesita. El ADR-0012 reemplaza solo ese punto del ADR-0003, y en el ADR-0003 únicamente cambia el `Estado`, al archivar (tarea 10.2) — decisión del usuario.
- `workspace create` sigue siendo atómico. El "reintento al abrir" de H2a se lee como: `open` clona los repositorios que falten, y si un clon falla borra solo ese clon parcial y no levanta el contenedor — decisión del usuario.
- Comandos: `yoby open <ws>` (ventana), `yoby open <ws> --here` y `yoby attach <ws>`; la ventana ejecuta `yoby attach` — decisión del usuario.
- Sin `terminal` en `local.toml`, se usa la única terminal instalada; si están las dos o ninguna, `terminal.not_configured` — decisión del usuario.
- Detener y borrar workspaces quedan fuera, anotados en el ROADMAP sin hito (tarea 10.3) — decisión del usuario.
- La imagen es `localhost/yoby/experience:dev`, para que un pull accidental falle en vez de traer una imagen homónima de Docker Hub.
- El lock de `open` va en el host (`$XDG_RUNTIME_DIR/yoby/locks/`), porque `.yoby/` puede no existir todavía.
- Versiones fijadas del runtime (4.4): Node `v26.13.1` LTS (`x64`: `sha256:518674de2b621728a5e4486f5fb3b7d2900bb3cc4aa97969edaa463db99f9778`, `arm64`: `sha256:80a330b35415382878df18d41afbd106ea89bfb3be0087d6608e289a14c5cc7d`, de `https://nodejs.org/dist/v26.13.1/SHASUMS256.txt`) y `@devcontainers/cli` `0.91.0` (`sha512-KrrvqwpODvEakJhoXweaAkoMG3+NZilboT4e4SQTf6dxVXLeiyLDKupnEtUMaVe1FJXHO4Yme7TTjqxskSOucg==`, de `dist.integrity` en `https://registry.npmjs.org/@devcontainers/cli/latest`; `dependencies: {}` verificado).

## Descartado
- Instalar el runtime en `target add` (red y SSH en una operación del catálogo) y usar el Node o el CLI del sistema — ver ADR-0012.
- Usar el repositorio como `--workspace-folder` (el CLI combinaría su `.devcontainer/`) y `kitty @ launch` (exige control remoto y usa la instancia del usuario) — ver `design.md`.
- Un plan por repositorio para el clonado al abrir (pide la passphrase una vez por repositorio) — se usa `CheckpointStep`.
- `workspace stop`/`delete` en H2b — fuera de alcance por decisión del usuario.

## Preguntas para el usuario
- Ninguna.

## Revisión de la planificación
- **Revisor y fecha:** antigravity/Carbon (high), 2026-11-29
- **Veredicto:** **requiere cambios** (5 hallazgos importantes, 3 menores).

### Hallazgos
- **P1 (importante) — `openspec/changes/open-local/design.md:51` y `openspec/changes/open-local/specs/workspaces/spec.md:16-18`:** `design.md` ordena el plan del target con `RuntimeInstallStep` **antes** de la estructura de carpetas. Si `<raíz>` aún no existe (por ejemplo, catálogo recién clonado o carpeta borrada), extraer en `<raíz>/user/runtime/` creará `<raíz>` con permisos `0755`, y el `MkdirStep{Path: rootDir, Perm: 0o700}` posterior no corrige permisos de directorios ya existentes (`missingDirs` en `internal/sys/local/executor.go:273-292`), haciendo fallar el siguiente `open` con `workspace.insecure_root`. Además, *"Comprobaciones antes de abrir"* omite verificar antes de tocar el disco los permisos de `<raíz>` si existe, el largo de `agent-local.sock` (`identidades`) y las llaves de `local.toml` cuando faltan repositorios por clonar: si fallaran después de `RuntimeInstallStep`, se violaría el *"MUST fallar … sin modificar nada"* de `workspaces` e `identidades`. **Corrección:** crear `<raíz>` (`0700`) y la estructura antes de `RuntimeInstallStep`, e incluir en las comprobaciones previas de `open` los permisos de `<raíz>`, `ValidateSocketPath` y (si faltan repositorios) las llaves del perfil (`identity.no_keys` / `identity.key_not_found`).
- **P2 (importante) — `openspec/changes/open-local/specs/workspaces/spec.md:17,129` y `openspec/changes/open-local/tasks.md:58-59`:** `workspaces/spec.md:17` ordena comprobar Docker y la imagen de experiencia **antes** de la terminal, y la tarea `8.2` exige *"comprobaciones previas en el orden de la spec"*; pero la tarea `8.3` y `design.md:102` exigen probar **sin Docker** en `go test ./...` los escenarios *"Terminal declarada sin instalar"*, *"Las dos terminales instaladas"* y *"Sin terminal"*, que con ese orden fallarán antes con `docker.unavailable` o `experience.image_missing`. Además, `workspaces/spec.md:129` no indica que `yoby attach <ws>` comprueba catálogo, `local.toml`, existencia del workspace (`workspace.not_found`), target y Docker (`docker.unavailable`) antes de informar `workspace.not_running`. **Corrección:** comprobar la terminal (o el TTY interactivo en `--here` y `attach`) antes de Docker y de la imagen en `workspaces/spec.md:17` y `tasks.md:58`, y explicitar las comprobaciones previas de `attach` en `workspaces/spec.md:129`.
- **P3 (importante) — `openspec/changes/open-local/design.md:64-65`, `openspec/changes/open-local/specs/workspaces/spec.md:110-112` y `openspec/changes/open-local/tasks.md:8`:** Con `updateRemoteUserUID: true`, `@devcontainers/cli` construye en Linux una imagen derivada (`vsc-…-uid`) cuando el UID o GID del host difiere de `1000:1000`; en ese caso `container.Image` nunca coincide con el `Id` de `localhost/yoby/experience:dev`, dando un falso positivo permanente en *"Contenedor desactualizado"*. Además, el escenario *"Imagen reconstruida"* (`workspaces/spec.md:111`) ejecuta `experience/build.sh` sin indicar un cambio en la imagen, lo que contradice `experiencia/spec.md:18` (con las mismas fuentes la caché produce el mismo contenido e ID y no dispara el aviso). **Corrección:** etiquetar el contenedor al crearlo con el ID de la imagen de experiencia base (por ejemplo, `yoby.image=<id>`, precisando que `yoby.config` se calcula antes de insertar el propio hash) y comparar esa etiqueta con el `Id` actual; comprobarlo en `1.2`; y precisar en *"Imagen reconstruida"* que la imagen cambió tras reconstruirla.
- **P4 (importante) — `openspec/changes/open-local/design.md:64,79-80` (frente a `openspec/changes/open-local/specs/workspaces/spec.md:71-76`):** En `debian:trixie-slim`, `useradd` sin `-s /bin/bash` asigna `/bin/sh` (`dash`, que ignora `HISTFILE`); y `bash` por defecto solo escribe `HISTFILE` al salir limpiamente, pero `yoby open <ws> --recreate` elimina el contenedor con `docker rm -f` (`SIGKILL`), perdiendo todo comando ejecutado en una sesión abierta y haciendo fallar *"Historial tras recrear"*. **Corrección:** fijar `/bin/bash` como shell del usuario `yoby` y configurar en la imagen `shopt -s histappend` y `PROMPT_COMMAND='history -a'` (por ejemplo, en `/etc/bash.bashrc`).
- **P5 (importante) — `openspec/changes/open-local/tasks.md:59,68` y `openspec/changes/open-local/design.md:102-103`:** La tarea `9.1` pide probar *"Sin terminal gráfica"* (`yoby open api-fix --here`) en `testscript` *"sin conectarse"*, pero sin TTY `open --here` falla con código 1 (`terminal.required`, `interfaz-de-comandos/spec.md:6`) antes de levantar el contenedor. Además, en Linux `docker`, `git`, `ssh-agent` y `tar` viven en `/usr/bin` junto con `kitty` y `ghostty` reales: anteponer un directorio al `PATH` (como `e2e_test.go:66-69`) deja visible la otra terminal de `/usr/bin`, rompiendo *"Una sola terminal instalada"*, *"Terminal declarada sin instalar"* y *"Sin terminal gráfica"*, con riesgo real de abrir una ventana en el escritorio del usuario. **Corrección:** exigir en `design.md` y `tasks.md` un `PATH` aislado con enlaces simbólicos solo a los binarios del sistema permitidos (nunca `/usr/bin` completo), y probar *"Sin terminal gráfica"* con un PTY (`openpty` enviando detach a zellij) en `9.1` o repartido entre `commands/open_test.go` y `9.3`.
- **P6 (menor) — `openspec/changes/open-local/design.md:66` (frente a `openspec/specs/interfaz-de-comandos/spec.md:38` y `cmd/yoby/main.go:16-23`):** `design.md:66` dice devolver el código de salida del proceso en `Attach`, pero `interfaz-de-comandos` restringe los códigos de salida a `0`, `1`, `2` y `3` (y `internal/cli/cli.go` no propaga otros códigos). Además, `main.go` cancela `ctx` en el primer `SIGINT` (`exec.CommandContext` enviaría `SIGKILL` inmediato a `devcontainer exec` pudiendo corromper el modo raw de la terminal), y `devcontainer exec` necesita también `--workspace-folder <ws>/.yoby --override-config <ws>/.yoby/devcontainer.json` (no solo `--id-label`) para abrir en `workspaceFolder` sin leer un `.devcontainer/` del directorio actual del host. **Corrección:** alinear el código de salida con `interfaz-de-comandos`, pasar `--workspace-folder` y `--override-config` en `devcontainer exec` (y manejar con mensaje claro si faltan `.yoby/devcontainer.json` o el runtime al hacer `attach`) y no matar con `SIGKILL` al proceso interactivo por `SIGINT`.
- **P7 (menor) — `openspec/changes/open-local/design.md:43,52`:** La lista blanca de `archtest` solo permite a `internal/terminal` importar `internal/config`, impidiéndole recibir `catalog.ID` (*parse, don't validate*, necesario para garantizar que `dev.yoby.ws-<ws>` es un ID GTK válido) y devolver `plan.Plan` como las demás slices (ADR-0009). **Corrección:** permitir a `internal/terminal` importar `internal/catalog`, `internal/config` e `internal/plan`.
- **P8 (menor) — `openspec/changes/open-local/tasks.md:8,29,58` y `openspec/changes/open-local/design.md:96`:** En `1.2` falta comprobar que `.Mounts` son exactamente los 5 montajes (sin `.yoby/` ni volúmenes extra), qué hace `devcontainer up` sin `--remove-existing-container` cuando cambia la imagen/config y el comportamiento de `devcontainer exec`, y conviene cambiar *"zellij 0.46"* por *"la versión de zellij que fije la imagen"*. En `8.2` falta verificar el mapeo a `runtime.checksum_mismatch`, `runtime.download_failed`, `runtime.unsupported_arch` y `*local.CleanupError` → `Warnings`. En `design.md:96`, el fallback del lock en `os.TempDir()` debe aislarse por UID (`/tmp/yoby-<uid>/locks`, `0700`) para no chocar en máquinas multiusuario (ADR-0001); y al parsear `local.toml` (`2.1`) conviene distinguir `terminal` omitido de `terminal = ""` (`*string`).

### Verificado sin problemas
- **ADRs e invariantes:** `ADR-0012` no contradice nada más del `ADR-0003`; descargar con `net/http` usa la biblioteca estándar (ADR-0009) sin violar el `ADR-0002`; y el reemplazo parcial en el `Estado` del `ADR-0003` respeta `AGENTS.md` §2 sin editar su cuerpo.
- **Ejecutor y agente temporal:** la separación plan del target / plan del host detiene el agente temporal antes de `attach`/`--here`; `CheckpointStep` conserva estructura y clones previos corriendo `AlwaysSteps` antes de deshacer; y detener el agente al final de `open` no deja nada roto en el contenedor porque se monta la carpeta `agent/` (no el socket) y `AgentStopStep` borra `agent-local.sock` y `agent.sock` (`ENOENT` limpio hasta H5).
- **Specs y OpenSpec:** `mise exec -- openspec validate open-local --strict` válido; los 36 requisitos incluyen `SHALL`/`MUST` y tienen ≤ 483 caracteres; el bloque `MODIFIED` de `catalogo` conserva íntegros los escenarios vigentes; `"Sin repositorios que clonar"` es coherente con `"Perfil sin llaves utilizables"` porque no usa el perfil; `tasks.md` incluye las líneas `Tests:` por grupo y los cuatro chequeos obligatorios de cierre.

### Respuesta del planificador (claude-code/opus-5.5, 2026-11-29)
Acepté los ocho hallazgos tras verificarlos contra el código y las specs. Correcciones aplicadas con la aprobación del usuario:
- **P1 →** `design.md` §Un plan del target y uno del host: la estructura (raíz `0700` primero) va antes del runtime, y se explica `missingDirs`. `specs/workspaces` "Comprobaciones antes de abrir": se suman la raíz, el socket y las llaves (si faltan repositorios), con el escenario "Llaves faltantes con repositorios por clonar". Tareas 8.1 y 8.2.
- **P2 →** "Comprobaciones antes de abrir" con un orden explícito (la terminal antes que Docker) y el escenario "Terminal antes que Docker". "Conectarse a un workspace en marcha" lista sus comprobaciones previas. Tareas 8.2 y 8.3.
- **P3 →** etiquetas `yoby.image` y `yoby.config` (el hash sin las `yoby.*`), comparadas sin usar `container.Image`. "Imagen reconstruida" exige cambiar una fuente, y se suma el escenario "UID distinto del de la imagen". Tareas 1.2, 8.1, 8.2 y 9.1.
- **P4 →** `design.md` §Imagen: `useradd -s /bin/bash`, `histappend` y `PROMPT_COMMAND='history -a'` en `/etc/bash.bashrc`, y `default_shell "bash"`. El historial se guarda en cuanto se ejecuta el comando, y el escenario recrea el contenedor sin cerrar la shell. `specs/experiencia`: escenario "Shell del usuario". Tarea 9.1.
- **P5 →** `PATH` aislado con guarda (`design.md` §Tests, tarea 1.4 nueva y `internal/cli/isolatedpath_test.go`), obligatorio en las tareas 7.2, 8.3 y 9.1. "Sin terminal gráfica" y el escenario nuevo "Desconectarse" se prueban bajo un PTY con `zellij kill-session`, y `--here` sin `TerminalLaunchStep`, en `commands`.
- **P6 →** `AttachStep` con `--workspace-folder` y `--override-config`, fuera del `ctx`, con reenvío de `SIGTERM` y `SIGHUP`; un código distinto de 0 da `workspace.attach_failed` (código 1). La spec de `attach` incluye la falta de configuración o runtime y el código 0 al desconectarse. Tareas 6.2 y 9.3.
- **P7 →** `internal/terminal` puede importar `internal/catalog`, `internal/config` e `internal/plan`. Tarea 1.3.
- **P8 →** la tarea 1.2 se amplía (montajes, `up` sin recrear, imagen derivada, `exec`, binarios del `PATH` y `kill-session` en la versión de zellij que fije la imagen). La tarea 8.2 suma el mapeo de `runtime.*` y de `CleanupError`. El lock de respaldo va en `yoby-<uid>/locks` con `0700`, y `terminal` se lee como `*string`, con `""` inválido (tarea 2.1).

### Verificación de las correcciones
- **Revisor y fecha:** antigravity/Carbon (high), 2026-11-29
- **Veredicto:** **aprobada** (con 3 notas menores/nit N1–N3 para la implementación; no requieren otra pasada de planificación).
- **Estado por hallazgo:**
  - **P1:** resuelto (`design.md:51,60`, `specs/workspaces/spec.md:17,27-30`, `tasks.md:67-69`).
  - **P2:** resuelto (`specs/workspaces/spec.md:17,19-26,142`, `tasks.md:68-73`), coherente con `terminal`, `identidades` y `targets`.
  - **P3:** resuelto (`design.md:66-67,120`, `specs/workspaces/spec.md:117-126`, `tasks.md:12,67-69,86`), coherente con *"Contenedor identificado por etiquetas"* porque la búsqueda y `--id-label` usan solo `yoby.workspace`, `yoby.project` y `yoby.owner`, mientras `yoby.image` y `yoby.config` van en `runArgs`.
  - **P4:** resuelto (`design.md:82-83`, `specs/experiencia/spec.md:39,45-47`, `specs/workspaces/spec.md:81-85`, `tasks.md:84,87`).
  - **P5:** resuelto (`design.md:106,109-110,121`, `tasks.md:3,18,20,61,70,73,82,89`, `handoff.md:19`).
  - **P6:** resuelto (`design.md:68`, `specs/workspaces/spec.md:142,152-154`, `tasks.md:54,71,89,91`), coherente con `interfaz-de-comandos` y `cmd/yoby/main.go`.
  - **P7:** resuelto (`design.md:43`, `tasks.md:17`).
  - **P8:** resuelto (`design.md:98,100-102`, `tasks.md:8-16,24,72`).
- **Hallazgos nuevos (para tener presentes al implementar):**
  - **N1 (menor, tests — `tasks.md:89` frente a `specs/workspaces/spec.md:152-154`):** `zellij kill-session` destruye la sesión, así que por sí solo no verifica la segunda mitad de *"Desconectarse"* (*"y el contenedor y la sesión siguen en marcha"*). Al probar bajo un PTY en Go en `1.2` y `9.1`, conviene desconectar enviando el atajo de detach (`\x0fd`) por el maestro del PTY (o la acción equivalente de zellij) y comprobar con `zellij list-sessions` que la sesión sigue viva, reservando `kill-session` para limpieza.
  - **N2 (nit, tests — `tasks.md:18,20,61,73`):** un helper definido en `internal/cli/isolatedpath_test.go` sirve directamente a `8.3` (donde `internal/cli/e2e_test.go:66-69` debe dejar de concatenar `os.Getenv("PATH")`) y `9.1`, pero en Go no es importable desde `internal/sys/terminal/terminal_test.go` (`7.2`); en `7.2` basta un `t.TempDir()` exclusivo como `PATH` con la misma guarda de `LookPath` (verificando además con `EvalSymlinks` que ninguna terminal falsa apunte fuera de esa carpeta).
  - **N3 (nit, señales/texto — `design.md:56,68`, `tasks.md:54`):** en `AttachStep`, suscribir el canal de `signal.Notify` también a `os.Interrupt` (ignorándolo en el padre y reenviando solo `SIGTERM` y `SIGHUP`) evita que el `stop()` de `cmd/yoby/main.go:18-21` restaure `SIG_DFL` ante un segundo `SIGINT` durante el arranque. Y en `design.md:56` falta mencionar el punto de control tras el runtime que sí aparece en `design.md:51`.
- **N1–N3 incorporados por el planificador** (claude-code/opus-5.5, 2026-11-29, con aprobación del usuario): N1 → `design.md` §Tests y tareas 1.2 y 9.1 (desconectar con el atajo de detach por el PTY y comprobar la sesión viva con `zellij list-sessions`; `kill-session` solo para limpieza). N2 → `design.md` §Tests y tareas 1.4 y 7.2 (el helper vive en `internal/cli/isolatedpath_test.go`; `internal/sys/terminal` usa su propio `t.TempDir()` con la misma guarda, más `EvalSymlinks`; `e2e_test.go` deja de concatenar el `PATH`). N3 → `design.md` §Invocación y tarea 6.2 (`os.Interrupt` en `signal.Notify`, ignorado en el padre) y errata de los puntos de control corregida.

### Confirmación de N1–N3
- **Revisor y fecha:** antigravity/Carbon (high), 2026-11-29
- **N1:** confirmado (`design.md:110`, `tasks.md:16,89`).
- **N2:** confirmado (`design.md:106`, `tasks.md:18,61`).
- **N3:** confirmado (`design.md:56,68`, `tasks.md:54`).
- **Veredicto final:** **aprobada** (sin hallazgos pendientes).

## Revisión de la implementación
- **Revisor y fecha:** claude-code/opus-5.5 (high), 2026-11-29. El usuario le asignó el rol.
- **Alcance:** `git diff d8e1ef6..4038f1e`, es decir, 61 archivos y los 12 commits `wip`, contrastados con `specs/**`, `design.md`, `tasks.md`, el ADR-0012 y AGENTS.md §3.5.
- **Verificaciones corridas por el revisor:**
  - `gofmt -l .`: vacío.
  - `go vet ./...`: OK.
  - `CGO_ENABLED=0 go build ./...`: OK.
  - `go test -count=1 ./...`: PASS.
  - `mise exec -- openspec validate open-local --strict`: válido.
  - `YOBY_INTEGRATION=1 go test -count=1 ./internal/cli/ -run TestIntegration`: PASS en 52 s. Antes de correrlo se comprobó que no había contenedores reales con `yoby.workspace` (ver I1). Al terminar no quedaron contenedores.
  - Las 24 rutas de las líneas `Tests:` de `tasks.md` existen.
- **Veredicto:** **requiere cambios** (1 hallazgo importante, 5 menores).

### Hallazgos
- **I1 (importante): los tests de integración pueden tocar workspaces reales del usuario.**
  - **Dónde:**
    - `internal/cli/open_integration_test.go:200-211`: `cleanupContainersByWorkspace`.
    - `internal/cli/open_integration_test.go:602`: `wsName := "pty-here"`.
    - Los nombres fijos de `testdata/integration-open/*.txtar`: `api-fix`, `api-rec` y otros.
  - **Problema:** el contenedor se identifica solo por `yoby.workspace`, `yoby.project` y `yoby.owner`, y la raíz no forma parte de la identidad. Los tests de integración corren en la máquina del desarrollador, con su UID y con nombres de workspace y de proyecto comunes. Si el usuario tiene un workspace real con el mismo nombre y proyecto (por ejemplo `api-fix` del proyecto `api`), pasa lo siguiente:
    - `devcontainer up --id-label …` del test encuentra y reutiliza el contenedor real, cuyos montajes apuntan a las carpetas del workspace real.
    - Los pasos del test escriben dentro de él, con `docker exec` y marcas de historial.
    - Con `--recreate`, el test lo recrea.
    - Al terminar, `cleanupContainersByWorkspace` le hace `docker rm -f`.

    Además, `hideexperience` (`:247`) y `rebuildchangedimage` (`:276`) retaggean y reconstruyen la imagen real `localhost/yoby/experience:dev`. Si la caché de Docker se purgó, el ID cambia, y los contenedores reales del usuario quedan con un aviso de desactualizados.
  - **Corrección sugerida:**
    1. Nombres de workspace (y de proyecto) únicos por ejecución, por ejemplo con el prefijo `it<aleatorio>-`. Hay que generarlos en el `Setup` y pasarlos a los `.txtar` por variable.
    2. Una guarda al empezar `TestIntegrationOpen`: si hay contenedores con `yoby.owner=<uid>` cuyo `yoby.workspace` coincide con un nombre del test, el test falla (o se salta) con un mensaje, en vez de seguir.
    3. Documentar en el test, o en el mensaje de salto, que la integración reconstruye `localhost/yoby/experience:dev`.
- **I2 (menor): el agente temporal sigue vivo, y alcanzable desde el contenedor, durante `devcontainer up`.**
  - **Dónde:** `internal/workspace/open.go:313-314`, junto con `internal/identity/identity.go:133,138`.
  - **Problema:** el agente solo se detiene en `AlwaysSteps`, que corren al final del plan del target, es decir, después de `DevcontainerUpStep`. `agent.sock` es un enlace relativo a `agent-local.sock` dentro de la carpeta montada en `/run/yoby/agent`, y `SSH_AUTH_SOCK` apunta ahí. Mientras dura `up`, que incluye derivar la imagen `-uid`, los procesos del contenedor pueden usar las llaves del perfil. Cumple la spec de `identidades` ("detenerlo … al terminar el comando"), pero en H2b nada necesita el agente después del último clonado.
  - **Corrección sugerida:** agregar un `AgentStopStep` en `Steps`, justo después del último `CheckpointStep` de los clonados. `stopTrackedAgent` es idempotente, así que el de `AlwaysSteps` se mantiene como red de seguridad. Cubrirlo en `internal/workspace/open_test.go`.
- **I3 (menor): los tests de integración dejan imágenes derivadas.**
  - **Dónde:** `internal/cli/open_integration_test.go:200-211`.
  - **Problema:** `cleanupContainersByWorkspace` borra los contenedores, pero no la imagen `vsc-yoby-<hash>-uid` que el CLI deriva para cada carpeta `.yoby`. Como cada ejecución usa carpetas temporales nuevas, las imágenes se acumulan: después de las ejecuciones de esta rama hay 25 `vsc-yoby-*-uid` en este host.
  - **Corrección sugerida:** antes del `rm -f`, leer `{{.Image}}` del contenedor y, después, hacer `docker rmi` de esa imagen si su nombre empieza con `vsc-yoby-`. En producción, la acumulación por `--recreate` queda para el "borrar" de la sección Pendiente del ROADMAP.
- **I4 (menor): el lock de respaldo no verifica la carpeta que ya existe.**
  - **Dónde:** `internal/commands/open.go:596-611`.
  - **Problema:** sin `XDG_RUNTIME_DIR`, se usa `<TempDir>/yoby-<uid>/locks` con `os.MkdirAll(…, 0o700)`. `MkdirAll` no cambia ni comprueba una carpeta existente, así que otro usuario puede crear antes `/tmp/yoby-<uid>` (o un enlace simbólico) y quedarse con los locks, o bloquear `open` con `workspace.busy`. Esto va contra la intención de "no compartir locks" del design (ADR-0001, servidores compartidos).
  - **Corrección sugerida:** hacer `Lstat` de `yoby-<uid>` y exigir que sea un directorio (no un enlace), con dueño `uid` y permisos `0700`. Si no se cumple, fallar con `workspace.lock_failed`. Agregar un test unitario.
- **I5 (menor): el test de PTY no falla si zellij nunca arranca.**
  - **Dónde:** `internal/cli/open_integration_test.go:729-746`.
  - **Problema:** si pasan los 90 s de `startDeadline` sin ver `Zellij (` ni `yoby@`, el bucle sale y el test envía igual el detach. El fallo que resulte será confuso, o un falso verde si el proceso termina con 0 por otro motivo.
  - **Corrección sugerida:** si se cumple el plazo sin ver la marca, `t.Fatalf` con la salida capturada.
- **I6 (menor): el historial persistente se recorta a 500 líneas.**
  - **Dónde:** `experience/Dockerfile:37`.
  - **Problema:** bash usa por defecto `HISTSIZE=500` y `HISTFILESIZE=500`, así que el historial "persistente" se recorta a 500 comandos. La spec no fija un tamaño, así que no es un incumplimiento, pero sí una sorpresa probable.
  - **Corrección sugerida:** fijar `HISTSIZE` y `HISTFILESIZE` en `/etc/bash.bashrc` (por ejemplo, 100000), o anotarlo para H3, donde la configuración de la shell pasa a mise.

### Verificado sin problemas
- **Orden de las comprobaciones previas de `open`:** `internal/commands/open.go:156-310` sigue el orden de la spec. La terminal, o la TTY con `--here`, va antes que la raíz, el socket, las llaves (solo si faltan repositorios), Docker, la imagen y la arquitectura. El lock se toma después, y antes de modificar nada.
- **Comprobaciones de `attach`:** catálogo, workspace, target, TTY, Docker, contenedor en marcha, configuración y runtime, todo antes de `AttachStep`.
- **Uso de `--json`:** `--here --json` y `attach --json` dan código 2 antes de hacer nada (`internal/cli/open.go`).
- **Plan del target** (`internal/workspace/open.go:243-370`): estructura con la raíz `0700` primero y punto de control; runtime y punto de control; agente y clonados solo de lo que falta, con su punto de control; `devcontainer.json` atómico; y `up`.
- **Ejecutor:** `CheckpointStep` vacía la lista de deshacer, y `RuntimeInstallStep` no registra deshacer. Así se respeta "nunca borrar una versión instalada" aunque falle el CLI después de Node.
- **Rollback del clonado:** el test con el ejecutor real (`internal/commands/open_test.go:220`) cubre "Falla el segundo clonado" y su reintento.
- **Runtime (ADR-0012):**
  - SHA-256 y `sha512` SRI, comparados en tiempo constante.
  - La caché se reutiliza solo si verifica, y la descarga se escribe con un archivo temporal y `rename`.
  - Se extrae en `.installing-*` y se renombra al final, con la carrera entre dos instalaciones resuelta.
  - `node --version` y `devcontainer.js --version` se comprueban antes del `rename`.
  - Errores tipados: `runtime.checksum_mismatch`, `runtime.download_failed` y `runtime.unsupported_arch`.
- **Invocación de devcontainer:**
  - `--workspace-folder <ws>/.yoby`, `--override-config`, `--mount-workspace-git-root false`, `--log-format json` e `--id-label` ordenadas.
  - `--remove-existing-container` solo con `--recreate`.
  - Sin `--restart`.
  - `yoby.config` se calcula sin las etiquetas `yoby.*`.
  - El aviso de desactualizado compara solo etiquetas, nunca `container.Image`.
  - La integración comprueba los cinco montajes exactos, que no hay política de reinicio, el devcontainer ajeno y el UID.
- **Attach:**
  - Va fuera del `ctx`.
  - `signal.Notify` con `SIGTERM`, `SIGHUP` y `os.Interrupt`, reenviando solo `SIGTERM` y `SIGHUP`.
  - Sin `SIGKILL`.
  - Un código distinto de 0 da `workspace.attach_failed`, con código 1.
- **Terminal:**
  - La clase `dev.yoby.ws-<ws>`, el título `yoby · <ws>` y `YOBY_WORKSPACE`.
  - El binario sale de `os.Executable()`.
  - Se lanza con `Setsid`, con `/dev/null` y `Release`, y nunca con `kitty @`.
  - `terminal = ""` da `config.local_invalid` (`*string`).
- **Fronteras:**
  - `os/exec` aparece solo en `internal/sys/*`, y la lista blanca de archtest coincide con el design.
  - Solo `internal/commands` aplica planes.
  - Los tests de `internal/commands` usan aplicadores falsos para el plan del host.
  - Ningún test usa `defaultOpenDeps`, ni puede lanzar una terminal real.
- **PATH aislado:**
  - Lo usan `e2e_test.go`, la integración y `internal/sys/terminal`, sin anteponer nunca un directorio.
  - La guarda tiene tests negativos con `/usr/bin` y con un enlace hacia fuera.
- **Imagen:**
  - Base fijada por digest y zellij 0.46.1 con SHA-256 por arquitectura.
  - `yoby` 1000:1000 con `/bin/bash`, `histappend` y `history -a`.
  - Los padres de los montajes pertenecen a `yoby`.
  - `config.kdl` completo, con `copy_on_select`, sin tips ni notas de versión, `default_shell "bash"` y `ZELLIJ_CONFIG_FILE`.
- **Documentación:**
  - En los ADR solo cambió `Estado`.
  - `docs/ARCHITECTURE.md` tiene 136 líneas y lista los paquetes nuevos.
  - AGENTS §4 tiene 16 trampas, todas transversales.
  - El ROADMAP está actualizado.

### Respuesta del implementador (antigravity/Neon, 2026-11-29)
Corregidos todos los hallazgos (**I1–I6**), dejados sin commitear para verificación del revisor:
- **I1 →** `internal/cli/open_integration_test.go:30-62,163-167,203-244,751` y `internal/cli/testdata/integration-open/{open,open-devcontainer-ajeno,open-clonado,open-recreate}.txtar`: se genera un prefijo aleatorio por ejecución (`it<8-hex>`) para el proyecto (`IT_PROJ`) y todos los workspaces (`IT_WS_OPEN`, `IT_WS_AJENO`, `IT_WS_CLON`, `IT_WS_REC` y `wsPTY`), se agrega `assertNoConflictingWSContainers` antes de crear nada en Docker y se documenta (comentario, `t.Skip` y `t.Log`) que la integración reconstruye `localhost/yoby/experience:dev`. Verificado con `TestIntegrationGuardsAndDerivedImageFilter` (`internal/cli/open_integration_test.go:934`) y `TestIntegrationOpen`.
- **I2 →** `internal/workspace/open.go:340-348`: agregado `plan.AgentStopStep` en `Steps` justo después del último `CheckpointStep` de clonado (cuando `!in.AgentAlive`), manteniendo el de `AlwaysSteps` como red de seguridad. Verificado en `TestPlanOpenOrderAndCheckpoints` (`internal/workspace/open_test.go:184,205-206,240,280`): confirma que `AgentStopStep` va antes de `WriteFileStep` y `DevcontainerUpStep`, y que no aparece si todos los repositorios existen.
- **I3 →** `internal/cli/open_integration_test.go:281-334,515-525` y `internal/sys/devcontainer/devcontainer_test.go:276-288`: antes de `docker rm -f` se lee `{{.Image}}` de cada contenedor y tras borrarlo se ejecuta `docker rmi` únicamente sobre tags con prefijo `vsc-yoby-` (nunca `localhost/yoby/experience:dev` ni otras imágenes). Verificado con `TestIntegrationGuardsAndDerivedImageFilter` (`derivedTagsToRemove`) y snapshot de imágenes `vsc-yoby-*` antes y después de `YOBY_INTEGRATION=1 go test -count=1 ./...` (25 antes / 25 después, diff vacío).
- **I4 →** `internal/commands/open.go:596-665`: `workspaceLockPath` devuelve también la carpeta base de respaldo `<TempDir>/yoby-<uid>` y `acquireWorkspaceLock` valida con `os.Lstat` (`ensureOwnedPrivateDir`) que tanto `<TempDir>/yoby-<uid>` como su subcarpeta `locks` sean directorios reales (no enlaces simbólicos), propiedad de `uid` y con permisos `0700`, fallando con `workspace.lock_failed` sin modificar nada en caso contrario. Verificado con `TestAcquireWorkspaceLockFallbackValidation` (`internal/commands/open_test.go:692-780`: enlace simbólico, permisos abiertos `0755`, dueño distinto y caso válido).
- **I5 →** `internal/cli/open_integration_test.go:877-904`: en `runPTYDetach`, se controla `started` y si expira `startDeadline` sin ver el arranque de zellij, se mata el proceso hijo y falla con `t.Fatalf` mostrando la salida capturada.
- **I6 →** `experience/Dockerfile:37-38`: fijados `HISTSIZE=100000` y `HISTFILESIZE=100000` en `/etc/bash.bashrc` junto a `histappend` y `history -a`, y eliminadas las asignaciones `HISTSIZE=1000`/`HISTFILESIZE=2000` heredadas de `/etc/skel/.bashrc` en `/home/yoby/.bashrc` para que no las sobrescriban. Imagen reconstruida con `experience/build.sh` y verificado en `bash -i` dentro del contenedor mediante `checkhistsize` (`internal/cli/open_integration_test.go:497-513` y `internal/cli/testdata/integration-open/open.txtar:75`).

### Verificación de las correcciones
- **Revisor y fecha:** claude-code/opus-5.5 (high), 2026-11-29.
- **I1:** confirmado.
  - Nombres `it<8-hex>-*` únicos por ejecución, para el proyecto y los cinco workspaces, también en el PTY. En los `.txtar` no quedan nombres fijos.
  - `assertNoConflictingWSContainers` corre antes de crear nada.
  - El aviso sobre `localhost/yoby/experience:dev` está en el comentario, en `t.Skip` y en `t.Log`.
  - La guarda tiene un test puro (`TestIntegrationGuardsAndDerivedImageFilter`).
- **I2:** confirmado. `AgentStopStep` va en `Steps` después del último clonado, solo si yoby inició el agente (`!AgentAlive`), y antes de `WriteFileStep` y de `DevcontainerUpStep`. El de `AlwaysSteps` se conserva. Lo cubre `TestPlanOpenOrderAndCheckpoints`, que incluye el caso sin clonados.
- **I3:** confirmado. Se borran solo los tags `vsc-yoby-*` de los contenedores del test, nunca la experiencia. Se comprobó en vivo: 25 imágenes `vsc-yoby-*` antes de `YOBY_INTEGRATION=1 go test ./...` y 25 después, sin contenedores huérfanos.
- **I4:** confirmado. `ensureOwnedPrivateDir` exige, con `Lstat`, un directorio real con dueño `uid` y permisos `0700`, tanto en `yoby-<uid>` como en `locks/`, y resuelve la carrera de `Mkdir`. Los tests cubren el enlace, los permisos `0755`, el dueño distinto y el caso válido, y comprueban que no se modifica nada.
- **I5:** confirmado. Sin la marca de arranque, el test mata al hijo y falla con `t.Fatalf` y la salida capturada.
- **I6:** confirmado. `HISTSIZE` y `HISTFILESIZE` valen 100000 en `/etc/bash.bashrc`, y se quitan las asignaciones del `~/.bashrc` de skel, que si no los pisaban (bien encontrado). Lo verifica `checkhistsize` en `bash -i`.
- **Verificaciones del revisor:**
  - `gofmt -l .`: vacío.
  - `go vet ./...`: OK.
  - `CGO_ENABLED=0 go build ./...`: OK.
  - `go test -count=1 ./...`: PASS.
  - `YOBY_INTEGRATION=1 go test -count=1 ./...`: PASS en todos los paquetes (`cli` 61 s).
  - `mise exec -- openspec validate open-local --strict`: válido.
- **Veredicto final:** **aprobada**, sin hallazgos pendientes. Se marca `Revisión independiente` en `tasks.md`.
