# Tasks

> **Reglas para todo el cambio:**
> - Ningún agente ejecuta `kitty` ni `ghostty` reales. Todo test que pueda lanzar una terminal usa el `PATH` aislado de `internal/cli/isolatedpath_test.go` (AGENTS.md §4).
> - Ningún test borra contenedores, imágenes ni carpetas que no haya creado él mismo. Los de integración usan nombres únicos, etiquetas propias, una raíz de yoby temporal y limpian sus imágenes por identificador. Como la integración actual, son dueños de `localhost/yoby/experience:dev` mientras corren: no correrlos durante una verificación en vivo.
> - Cada revisión va en una sesión nueva.
> - Dos suites de integración no corren a la vez sobre el mismo Docker.

## 1. Documentos y spike

- [x] 1.1 Spike, con anotaciones en **Hallazgos** de `handoff.md`:
  - si `docker compose` acepta un identificador de imagen (`sha256:…`) como `image:`, y si no, si basta con etiquetar la construcción local;
  - leer `/etc/mise/mise.lock` de una imagen con `docker create` y `docker cp`, sin arrancarla;
  - qué trae `RepoDigests` después de `docker pull` de una etiqueta móvil (`:main`), de una referencia con digest y de una construcción local, y si la regla de elección de `design.md` alcanza;
  - que `docker rm --force <id>` elimina el contenedor de un workspace sin tocar las carpetas montadas, y que el siguiente `compose up` del mismo proyecto reutiliza su red;
  - que `docker image rm --no-prune <id>` sin `--force` falla con una imagen que usa un contenedor detenido y con una imagen con varias etiquetas.

  Si algo contradice `design.md`, detenerse y consultar al planificador antes de seguir.
- [x] 1.2 Sumar el ADR-0018 a la tabla de `docs/ARCHITECTURE.md` §6 con "(propuesto)" y a la lista de `AGENTS.md` §1. En `docs/ROADMAP.md`, poner el ADR-0018 en la fila de H3c, con el enlace al cambio. Verificar que los enlaces de `proposal.md` y `design.md` apuntan a archivos existentes.

## 2. Dominio de la experiencia (puro)

- [x] 2.1 `experience.Record` (actual y anterior, cada una con identificador y digest opcional): lectura desde JSON en el borde (un archivo inválido es un error, sin adivinar), escritura, y las transiciones de `upgrade` (la actual pasa a anterior) y de `rollback` (intercambio).
- [x] Tests: internal/experience/record_test.go
- [x] 2.2 Origen efectivo: registro, imagen del contenedor o "sin experiencia", según los casos de la spec «Workspace sin experiencia registrada».
- [x] Tests: internal/experience/record_test.go
- [x] 2.3 Diferencias entre dos experiencias: contrato, herramientas que entran y salen (etiquetas, con la regla de nombres del ADR-0014) y versiones que cambian (lectura del `mise.lock`). Lo que falta del origen (etiquetas, lockfile o la imagen entera) queda como desconocido; una herramienta sin entrada en el lockfile aparece sin versión.
- [x] Tests: internal/experience/diff_test.go
- [x] 2.4 Retención: dados los identificadores que salieron de `previous` (con su digest, si lo tienen), los registros de los workspaces de la raíz actual (o que alguno es ilegible) y la experiencia actual de yoby, qué identificadores se borran. Casos: imagen que otro workspace usa como actual o como anterior, construcción local (nunca se borra) y registro ilegible.
- [x] Tests: internal/experience/retention_test.go

## 3. Adaptadores y plan

- [x] 3.1 En `internal/sys/local`, `internal/sys/docker` e `internal/plan`, según lo que confirme el spike:
  - leer un archivo de una imagen con un contenedor temporal sin arrancar, que se borra también si la copia falla o se cancela (limpieza con `context.WithoutCancel`);
  - los `RepoDigests` de una imagen, y `.Config.Image` y los `Mounts` de un contenedor;
  - un paso del plan para eliminar un contenedor por identificador (`docker rm --force`);
  - otro para borrar una imagen por identificador (`--no-prune`, sin `--force`, con un fallo que se pueda clasificar como aviso).
- [x] Tests: internal/plan/plan_test.go
- [x] Tests: internal/sys/local/executor_test.go

## 4. `open` con la experiencia del workspace

- [x] 4.1 `ensureExperienceImage` devuelve una identidad que no cambia: lee el identificador una vez, y las etiquetas, el lockfile y los `RepoDigests` por ese identificador, y devuelve como referencia ejecutable el digest o el identificador. Solo cuenta un digest del repositorio publicado, también al adoptar la imagen de un contenedor; un `RepoDigests` con `localhost/yoby/experience@sha256:…` deja la imagen solo por su identificador (caso de test). `open`, `project|profile lock` y los agentes ejecutan esa referencia, no la etiqueta del canal. Los tests existentes pasan sin cambiar sus aserciones, salvo la referencia que reciben los planes.
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/commands/lock_test.go
- [x] Tests: internal/commands/agent_test.go
- [x] Tests: internal/cli/e2e_test.go
- [x] 4.2 `open` usa la experiencia registrada del workspace:
  - el candado se llama por el proyecto de compose (`yoby-<UID>-<ws>.lock`), vive en la carpeta fija `/tmp/yoby-<UID>/locks/` (sin depender de `XDG_RUNTIME_DIR` ni `TMPDIR`), se toma después de los permisos de la raíz y antes de Docker, y con él tomado se lee el registro, se resuelve la imagen y se comprueba el perfil; dos raíces con el mismo workspace, distinto `this_target` y distintos `XDG_RUNTIME_DIR` y `TMPDIR` se excluyen;
  - observa los contenedores por proyecto y servicio de compose, sin filtrar por el proyecto del catálogo, y comprueba que el contenedor es del workspace (`Mounts` de `/workspace/repositories`) antes del aviso de desactualizado, las capas, la adopción y `--recreate`; si no, `workspace.foreign_container` sin registrar nada ni tocar el contenedor (casos: otra raíz con el mismo proyecto del catálogo y con otro, con registro ausente y existente, y `open --recreate`);
  - vuelve a comprobarlo sobre el contenedor reobservado después de compose; si ya no es suyo, `workspace.foreign_container` sin aplicar mise ni conectar la terminal, y el registro confirmado antes de compose queda (caso con un doble de Docker que cambia el contenedor entre las dos observaciones);
  - `attach` usa la misma búsqueda y comprobación, y con un contenedor ajeno falla con `workspace.foreign_container` sin conectar;
  - la registra si falta, adoptando la del contenedor o, sin contenedor, la actual de yoby, en un plan propio después del de la estructura y antes del de compose; si después falla (compose o las capas), el registro queda y el siguiente `open` lo usa;
  - falla con `experience.image_incompatible` y sugiere `yoby experience upgrade <ws>` si no cumple el contrato;
  - la descarga por su digest si falta, y sin digest falla con `experience.image_missing` y sugiere `yoby experience upgrade <ws>`;
  - compose recibe el digest o el identificador.
- [x] Tests: internal/commands/open_test.go
- [x] 4.3 Avisos y capas:
  - «desactualizado» solo si el contenedor tiene otro identificador de imagen o cambió la configuración, con el hash sin `image:` y el cálculo anterior para los contenedores previos a este cambio;
  - «otra experiencia disponible» según las reglas de la spec, sin descargar ni consultar registros;
  - las capas se aplican con la imagen del workspace aunque no sea la actual;
  - la detección de choques separada de la decisión, con el mismo orden de errores de hoy.
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/workspace/open_test.go
- [x] 4.4 Integración: un workspace en una construcción local sigue en ella después de reconstruir la imagen y de `--recreate`, con las capas aplicadas y el aviso de otra experiencia disponible; un contenedor creado antes del registro no se marca como desactualizado.
- [x] Tests: internal/cli/testdata/integration-open/experiencia.txtar
- [x] 4.5 Ajustar `open-recreate.txtar`, que hoy espera el aviso de `--recreate` al reconstruir `:dev`: ahora espera el aviso de otra experiencia disponible, y el de `--recreate` solo ante un cambio de configuración.
- [x] Tests: internal/cli/testdata/integration-open/open-recreate.txtar
- [x] 4.6 Harness de integración: un candado entre procesos en una ruta fija que no depende de `TMPDIR`, retenido desde antes de guardar `:dev` hasta después de restaurarla, para que dos suites no corran a la vez; guardar el identificador de `localhost/yoby/experience:dev` antes de la primera construcción de la suite, mantenerlo referenciado con una etiqueta propia y restaurarlo al final, también si una prueba falla, o quitar la etiqueta si no existía.
- [x] Tests: internal/cli/open_integration_test.go
- [x] Tests: internal/sys/docker/docker_test.go

## 5. `experience upgrade` y `experience rollback`

- [x] 5.1 `ExperienceUpgrade` en `internal/commands`: los nombres deduplicados, las comprobaciones de la spec en su orden (con los mismos errores de target que `open` y los permisos de la raíz) y la revisión (origen efectivo, identidad del destino, diferencias, todos los choques y contenedores) sin tomar candados ni modificar nada, sin dejar contenedores temporales aunque falle una lectura. Un origen incompatible o ausente no impide actualizar.
- [x] Tests: internal/commands/experience_test.go
- [x] 5.2 Con `--yes`, el orden de `design.md`:
  - todos los candados primero (`workspace.busy` sin modificar nada, también si `open` tiene uno tomado), y la revisión repetida con ellos;
  - choques → falla con el primer tipo y todos en el mensaje, sin modificar nada;
  - por cada workspace: antes de todo y antes de leer el registro, `.yoby/` que no es una carpeta del workspace (también un enlace hacia afuera con un `experience.json` legible, o colgante) → `workspace.invalid`, y un contenedor ajeno → `workspace.foreign_container`, los dos sin tocar registro ni contenedor; después, en planes separados, el origen registrado y confirmado si no lo estaba (con `.yoby/` creada si falta), `docker rm --force` del contenedor observado y el registro nuevo;
  - los cuatro estados de corte de la spec «Fallo al aplicar» (antes del origen, entre origen y `rm`, entre `rm` y destino, y después del destino con la respuesta perdida): un `rm` que falla con el contenedor presente conserva el origen confirmado; si el contenedor ya no está, se sigue; repetir `upgrade --yes` completa el trabajo (también en un workspace anterior a este cambio) o informa al día; los demás siguen;
  - pertenencia: un contenedor propio anterior a este cambio se reconoce; uno de otra raíz con el mismo identificador no se adopta ni se elimina, con el registro ausente y con registro existente;
  - `experience.upgrade_failed` con el resultado en el detalle;
  - la limpieza al final, y el escenario «Imagen retirada durante otra apertura» con dobles de Docker: el `open` concurrente falla sin crear un contenedor, su registro queda y el siguiente `open` descarga la imagen por su digest.
- [x] Tests: internal/commands/experience_test.go
- [x] 5.3 `ExperienceRollback`: sin anterior (`experience.no_previous`), anterior de otro contrato (`experience.image_incompatible`, que dice que no se puede volver con esta versión de yoby), anterior local borrada (`experience.image_missing`), los tres sin tocar el registro ni el contenedor; intercambio al aplicar, sin borrar imágenes, con los mismos cortes que 5.2, y un segundo rollback que vuelve a intercambiar.
- [x] Tests: internal/commands/experience_test.go
- [x] 5.4 CLI `yoby experience upgrade [ws…] [--yes] [--json]` y `yoby experience rollback <ws> [--yes] [--json]`: el texto de la revisión y del resultado, el fallo parcial en texto (workspaces `updated` y `failed` en la salida de error) y en JSON (en el detalle del error), y los errores sin Docker.
- [x] Tests: internal/cli/testdata/script/experience-errores.txtar
- [x] Tests: internal/cli/cli_test.go
- [x] 5.5 Integración con imágenes de prueba derivadas de `:dev`, cada una con una herramienta distinta y etiquetada como `:dev` por turno: revisión, upgrade de un workspace en marcha (queda sin contenedor y el siguiente `open` lo crea con la nueva, con las carpetas intactas), otro workspace intacto, rollback, y que una construcción local que sale de la anterior no se borra. El borrado de imágenes publicadas se prueba en 5.2 con dobles de Docker.
- [x] Tests: internal/cli/testdata/integration-open/experience-upgrade.txtar

## 6. Documentación

- [x] 6.1 `docs/ARCHITECTURE.md`, sin pasar de dos páginas:
  - el flujo «Actualizar la experiencia (`yoby experience upgrade` / `rollback`)» y el cambio en el de `open`;
  - en §4, que el canal resuelve la experiencia actual de yoby, que cada workspace conserva la suya y que su registro en `.yoby/` es estado que yoby mantiene en el target.

  `docs/GLOSARIO.md`: "experiencia del workspace".

## 7. Verificación

- [x] 7.1 Correr `gofmt -l $(git ls-files -co --exclude-standard '*.go')` (vacío), `go vet ./...`, `CGO_ENABLED=0 go build ./...`, `go test -count=1 ./...`, `YOBY_INTEGRATION=1 go test -count=1 ./...` y `mise exec -- openspec validate experience-upgrade --strict`; anotar los resultados en `handoff.md`.
- [x] 7.2 Revisión independiente del código, en una sesión nueva, por el revisor asignado.
- [x] 7.3 Verificación en vivo, **a cargo del usuario**: con su workspace en la `experience-v1`, cambiar a `experience = "local"` con una construcción que agregue o quite una herramienta, y probar la revisión, `--yes`, el `open` siguiente, el rollback y el aviso de otra experiencia en `open`. El implementador deja los pasos en `handoff.md` y en el chat, y se detiene hasta que el usuario lo confirme.

## 8. Cierre

- [x] 8.1 Estados de los ADRs al archivar (solo con la autorización del usuario):
  - ADR-0018 → `Aceptado`;
  - ADR-0005 → `Aceptado · Reemplazado en parte por ADR-0014, ADR-0016 y ADR-0018`;
  - ADR-0016 → `Aceptado · Reemplazado en parte por ADR-0018`;
  - ADR-0014 → `Aceptado · Reemplazado en parte por ADR-0018`, si su estado no lo dice ya;
  - ADR-0013 → `Aceptado · Reemplazado en parte por ADR-0018`, si su estado no lo dice ya.

  Quitar "(propuesto)" en `docs/ARCHITECTURE.md` §6 y en `AGENTS.md` §1.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
