# Tasks

> **Reglas para todo el cambio:**
> - Ningún agente ejecuta `kitty` ni `ghostty` reales. Todo test que pueda lanzar una terminal usa el `PATH` aislado de `internal/cli/isolatedpath_test.go` (AGENTS.md §4). La verificación en vivo es la tarea 8.3 y la hace el usuario.
> - Ningún test borra contenedores, imágenes ni carpetas que no haya creado él mismo. Los de integración usan nombres únicos por ejecución, limpian por etiqueta, y su raíz de yoby es temporal, así que nunca tocan el `user/mise/` del usuario.
> - La integración reconstruye `localhost/yoby/experience:dev` (aviso I1 del test): no correrla mientras el usuario hace la verificación en vivo.

## 1. Comprobación previa y documentos

- [x] 1.1 Los revisores ya verificaron casi todos los supuestos (`handoff.md`, "Supuestos de la tarea 1.1" y "Supuestos adicionales verificados por el revisor"): el lockfile del perfil, los dotfiles con `source` relativo y en el modo por defecto, la shell activada en un panel real de zellij, `mise exec` sin autoinstalación, la carpeta de las tareas, `MISE_TASK_DISABLE_PATHS` y `mise lock` sin herramientas. Confirmarlos en una imagen de prueba basada en `localhost/yoby/experience:dev`, con mise 2026.12.1 y el entorno de mise del ADR-0014, y comprobar además `mise dot apply --yes --force` en dos casos:
  - sobrescribe un dotfile `mode = "copy"` cuyo archivo fuente cambió, con el contenedor en marcha;
  - reemplaza `~/.bashrc` de la imagen con un dotfile del perfil en el modo por defecto.

  Anotar cada resultado en **Hallazgos** de `handoff.md`. Si un supuesto no se cumple, no seguir con el grupo 2 y avisar al usuario, porque cambia el diseño y le toca al planificador.
- [x] 1.2 Sumar el ADR-0014 a la tabla de `docs/ARCHITECTURE.md` §6 con "(propuesto)" y a la lista de `AGENTS.md` §1. En `docs/ROADMAP.md`, partir H3 en H3a (capas de mise), H3b (imagen completa y GHCR) y H3c (`experience upgrade`), con H3a como siguiente, y pasar las referencias al ADR de las lanes de 0014 a 0015. Verificar que los enlaces de `proposal.md` y `design.md` apuntan a archivos existentes.

## 2. Imagen de experiencia

- [x] 2.1 En `experience/Dockerfile`:
  - mise fijado por versión y checksum para amd64 y arm64;
  - el entorno de mise del ADR-0014, con `MISE_IGNORED_CONFIG_PATHS` y `MISE_TASK_DISABLE_PATHS` separadas por `:`;
  - `eval "$(mise activate bash)"` en `/etc/bash.bashrc`;
  - un `/etc/mise/config.toml` mínimo;
  - `LABEL dev.yoby.experience.tools="git,mise,zellij"` y el contrato `2`.

  En `internal/experience`: `ContractVersion` en `2` y la lectura de la lista de herramientas desde las etiquetas. El test comprueba que el `Dockerfile` declara el mismo contrato, la misma lista y las mismas variables de mise. Verificar con `experience/build.sh` que la imagen se construye y que `mise --version` funciona en ella.
- [x] Tests: internal/experience/experience_test.go

## 3. Catálogo

- [x] 3.1 En `internal/catalog`:
  - leer `projects/<id>/mise.toml` y `profile/config.toml` si existen, y rechazar los que no sean TOML válido, con su ruta (código 3);
  - rechazar los enlaces simbólicos dentro de `profile/`, con su ruta;
  - rechazar un `mise.lock` que no sea TOML válido, con su ruta y la línea;
  - no aplicar "Campos desconocidos" a los archivos en formato mise;
  - exponer las claves de `[tools]` tal como están escritas, con valores de texto, de lista y de tabla, y las de `[[tools.<clave>]]` del `mise.lock` de cada uno, si existe.

  Verificar los escenarios de "Herramientas del proyecto", "Perfil del usuario" y "Campos desconocidos" de `catalogo`, con un perfil que tiene archivos ocultos, también con `yoby catalog validate` en un script e2e.
- [x] 3.2 En `internal/catalog`, los planes del lockfile (`design.md` §Lockfiles):
  - la primera fase, sin `AlwaysSteps`;
  - la segunda, que escribe el lockfile con `WriteBytesStep` en `0644`, o lo borra si la configuración ya no declara herramientas, con el commit local si estaba en `HEAD` y sin commit si no (siempre lo quita del índice);
  - el `CheckpointStep` antes del `MiseLockStep` en la primera;
  - el plan de limpieza de la carpeta temporal.

  Verificar que la segunda fase solo incluye el lockfile en el commit.
- [x] Tests: internal/catalog/validate_test.go
- [x] Tests: internal/catalog/lock_test.go
- [x] Tests: internal/cli/testdata/script/validate-mise.txtar

## 4. Núcleo de las capas

- [x] 4.1 En `internal/workspace`, funciones puras para los nombres y los conflictos:
  - normalizar el nombre de una herramienta según el ADR-0014, con casos de *backend* (`aqua:`, `npm:@scope/`, `cargo:`, `go:` con ruta, `asdf:`, `vfox:`), de opciones entre corchetes (`ubi:org/zellij[exe=zellij]`) y de mayúsculas;
  - los conflictos del perfil con la experiencia;
  - las herramientas que comparten el perfil y el proyecto, para el aviso;
  - las herramientas sin entrada en el lockfile, o sin lockfile, para `mise.lock_missing`.
- [x] 4.2 Generar `config.local.toml` con `YOBY_WORKSPACE` y `YOBY_PROJECT`, y armar los pasos de la capa del proyecto y de la sincronización del perfil a partir de las dos observaciones (`design.md` §Orden de `yoby open`). Verificar:
  - archivo nuevo, cambiado, borrado y en subcarpeta;
  - un archivo oculto que se copia y un `.gitkeep` que no;
  - un archivo binario, con su contenido idéntico;
  - un archivo que pasa a ser ejecutable, y uno que deja de serlo;
  - una carpeta que ya no existe, y un archivo que pasa a ser carpeta;
  - el `CheckpointStep` después de la sincronización;
  - un proyecto sin `mise.toml`: capa vacía, y se borra un `mise.lock` viejo.
- [x] 4.3 Sumar `user/mise/` y `user/profile/`, con permisos `0700`, a la estructura de `workspace create` y de `open` (el test comprueba el permiso), y los tres montajes de "Montajes de las capas de mise" a `compose.json`. Regenerar los golden con `YOBY_UPDATE_GOLDEN=1` y revisar el diff.
- [x] 4.4 Armar el plan de las capas: dos `ExecStep` sobre el contenedor listo. El test fija los comandos exactos: el `flock` antes de `mise install --locked`, porque es el que protege las instalaciones simultáneas, y `mise dot apply --yes --force`. Sin el plan de las capas si la imagen del contenedor no es la actual.
- [x] Tests: internal/workspace/mise_test.go
- [x] Tests: internal/workspace/open_test.go
- [x] Tests: internal/workspace/create_test.go

## 5. Plan, adaptador de Docker y ejecutor

- [x] 5.1 En `internal/plan`, `ExecStep`, `MiseLockStep` y `WriteBytesStep`, con sus literales JSON fijados por test, incluido uno de `WriteBytesStep` con bytes que no son UTF-8 válido, que vuelven idénticos después de pasar por JSON.
- [x] 5.2 En `internal/sys/docker`: `Exec` no interactivo con la salida capturada, y `RunEphemeral`. Verificar con un `docker` falso en un `PATH` temporal:
  - argumentos, usuario, carpeta y entorno;
  - `GITHUB_TOKEN` pasado por nombre, sin su valor en los argumentos;
  - que un código distinto de 0 devuelve la salida para el diagnóstico.
- [x] 5.3 En `internal/sys/local`, ejecutar los tres pasos nuevos. Verificar:
  - con un `docker` falso, que `MiseLockStep` deja el `mise.lock` en la carpeta temporal y que un `ExecStep` fallido devuelve un error con la salida;
  - que `WriteBytesStep` fija el permiso pedido también al sobrescribir un archivo que tenía otro.
- [x] Tests: internal/plan/plan_test.go
- [x] Tests: internal/sys/docker/docker_test.go
- [x] Tests: internal/sys/local/executor_test.go
- [x] Tests: internal/sys/git/git_test.go

## 6. Comandos y CLI

- [x] 6.1 En `internal/commands`, `open`:
  - después de "imagen compatible" y antes de modificar nada, en este orden: `profile.experience_tool`, `mise.lock_missing` (con las herramientas que faltan, del proyecto y del perfil, con la sugerencia que corresponde a cada uno) y el aviso de perfil y proyecto; con un caso de perfil que redeclara una herramienta de la experiencia sin `profile/mise.lock`, que da `profile.experience_tool`;
  - la observación de los dos árboles del perfil;
  - el plan de las capas con el contenedor listo, antes de conectar, con el progreso "Aplicando las capas de mise…";
  - con un contenedor de otra imagen: sin ejecutar mise, con el aviso de "Capas con un contenedor desactualizado";
  - `mise.install_failed`, con la sugerencia de los comandos de lockfile, y `mise.apply_failed`, con las últimas líneas de la salida.

  Verificar con *fakes* cada escenario de error de `capas`: que no se modificó nada en los previos, y que no se conectó la terminal en los de aplicación.
- [x] 6.2 Comandos `project lock <id>` y `profile lock`, en `internal/commands` y en `internal/cli`:
  - las comprobaciones de "Comprobaciones antes de fijar herramientas", en su orden: `project.not_found` y `mise.no_config` (también en `profile lock` sin `profile/config.toml`) sin ejecutar Docker, y Docker, la imagen y el contrato solo si hay herramientas declaradas (un caso sin herramientas y sin Docker termina con código 0);
  - `mise.lock_failed` con el diagnóstico;
  - una configuración sin herramientas, sin ejecutar Docker: no crea el lockfile, o borra el que había con su commit;
  - el lockfile escrito en `0644`, con el commit local solo si cambió;
  - la carpeta temporal borrada con el plan de limpieza, también cuando `mise lock` falla;
  - el resultado con `project`, `path` y `status`, también en `--json`.

  Verificar los escenarios de "Fijar las herramientas de un proyecto", "Fijar las herramientas del perfil", "Comprobaciones antes de fijar herramientas", "Configuración sin herramientas" y "Resultado de fijar herramientas" con *fakes*, y los errores en un script e2e con un `docker` falso.
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/commands/lock_test.go
- [x] Tests: internal/cli/testdata/script/lock-errores.txtar
- [x] Tests: internal/cli/testdata/script/open-errores.txtar

## 7. Integración con Docker real

- [x] 7.1 Con `YOBY_INTEGRATION=1`, con un proyecto que declara `jq = "1.7.1"`, la variable `PUERTO` y la tarea `saludo`, y un perfil con `jq = "1.6"`, la variable `EDITOR` y un dotfile:
  - la imagen construida con `experience/build.sh` declara en sus etiquetas el contrato `2` y las herramientas `git`, `mise` y `zellij` ("Lista de herramientas");
  - `yoby project lock` y `yoby profile lock` generan los lockfiles, y el del proyecto tiene `jq` para Linux en amd64 y arm64;
  - `yoby open` deja en el repositorio principal, en una shell interactiva (`bash -i`, porque `mise activate` solo corre en ellas):
    - `mise --version` y `jq --version` (`jq-1.7.1`, gana el proyecto);
    - `EDITOR`, `PUERTO` y las variables `YOBY_*` en el entorno;
    - el dotfile en `~`;
    - `mise run saludo` funcionando;
  - un `mise.toml` del repositorio y otro bajo `/workspace/lanes`, creado dentro del contenedor, quedan ignorados aunque se les haga `mise trust`;
  - un `mise-tasks/build` y un `mise-tasks/saludo` del repositorio no se listan, no se ejecutan y no tapan la tarea del proyecto;
  - `mise exec` no instala nada que falte;
  - cambiar el proyecto, o un dotfile `mode = "copy"` del perfil, y volver a abrir aplica el cambio sin recrear el contenedor;
  - un dotfile del perfil para `~/.bashrc` reemplaza el de la imagen;
  - escribir en `/workspace/.mise/config.toml` y en `~/.config/mise/config.toml` falla dentro del contenedor;
  - los montajes exactos: `checkmounts` pasa a ocho, y comprueba también el origen y si es de solo lectura o escribible de cada uno.
- [x] 7.2 Dos `yoby open` simultáneos de workspaces del mismo proyecto, con `user/mise/` vacío, terminan bien y dejan `jq` utilizable en los dos ("Instalaciones simultáneas"). Como este test depende del azar, una pasada en verde no lo protege por sí sola: lo protege el `flock` que fija el test de la 4.4.
- [x] Tests: internal/cli/open_integration_test.go
- [x] Tests: internal/cli/testdata/integration-open/open.txtar
- [x] Tests: internal/cli/testdata/integration-open/capas.txtar

## 8. Documentación y verificación en vivo

- [x] 8.1 `docs/ARCHITECTURE.md`: la aplicación de las capas en el flujo de `open`, los pasos nuevos y los comandos de lockfile, sin pasar de 2 páginas. `docs/GLOSARIO.md`: revisar "capa", "perfil" y "lockfile".
- [x] 8.2 `AGENTS.md` §4: las trampas transversales de mise que encontraron el spike y la revisión. Son cinco:
  - `ignored_config_paths` desde un archivo no tiene efecto;
  - `mise run` confía en la carpeta actual;
  - las tareas de archivo de los repositorios se ignoran aparte, con `MISE_TASK_DISABLE_PATHS`;
  - la autoinstalación por defecto;
  - los candados en la caché de cada contenedor.

  Fusionarlas con la línea de mise que ya existe (que habla de `ignored_config_paths`, y hay que corregirla), sin pasar de unas 20 líneas en total.
- [x] 8.3 Verificación en vivo, **a cargo del usuario**, con la imagen reconstruida y `yoby open <ws> --recreate`. Cubre:
  - una herramienta del proyecto, una variable y un dotfile del perfil, y una tarea del proyecto, en la ventana de kitty;
  - el aviso de perfil y proyecto con la misma herramienta;
  - antes de recrear, el aviso de que las capas no se aplicaron en el contenedor viejo.

  El implementador deja los pasos en `handoff.md` y se detiene hasta que el usuario lo confirme.

## 9. Cierre

- [x] 9.1 Correr `gofmt -l $(git ls-files '*.go')` (vacío), `go vet ./...`, `CGO_ENABLED=0 go build ./...`, `go test -count=1 ./...`, `YOBY_INTEGRATION=1 go test -count=1 ./...` y `mise exec -- openspec validate capas-mise --strict`; anotar los resultados en `handoff.md`.
- [x] 9.2 Estados de los ADRs al archivar:
  - ADR-0014 → `Aceptado`;
  - ADR-0005 → `Aceptado · Reemplazado en parte por ADR-0014`;
  - ADR-0007 → `Aceptado · Reemplazado en parte por ADR-0014` (las herramientas del proyecto salen de `project.toml`);
  - ADR-0013 sin cambio de estado, porque el contrato `2` lo amplía el ADR-0014.

  Quitar "(propuesto)" en `docs/ARCHITECTURE.md` §6 y en `AGENTS.md` §1.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí

## Workflow follow-up

- En `docs/ROADMAP.md`, marcar H3a como archivado y H3b como siguiente.
- Archivar el cambio con `/openspec-archive-change capas-mise` cuando la revisión independiente esté registrada.
