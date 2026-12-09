# Handoff: mise-repo-import

## Estado

- **Tarea:** todas cerradas; archivado el 2026-12-09 con autorización del usuario (ADR-0019 aceptado, ADR-0014 reemplazado en parte, `AGENTS.md` §1, ROADMAP y hallazgos promovidos). 0.1–3.3 (código en `internal/misetools`, `catalog/mise_{import,effective,review}.go`, `commands/mise_import.go`, `commands/{open,lock}.go`, `workspace/{checkout,mise_import,mise_observe}.go`, CLI `project import-mise`). 4.1 cerrada: `gofmt`, `go vet ./...`, `CGO_ENABLED=0 go build ./...`, `go test -count=1 ./...`, `TMPDIR=/var/tmp YOBY_INTEGRATION=1 go test -count=1 ./...` (internal/cli 478 s) y `openspec validate --strict` en verde el 2026-12-06. `docs/ARCHITECTURE.md` actualizado; `docs/ROADMAP.md` marca H3d como implementado pendiente de archivo. Rama `main`: no se commitea.
- **Agente y fecha:** claude-code/opus-5.5:implementador, 2026-12-09 (revisión de la implementación aprobada en la quinta ronda). `go test ./...` en verde al retomar (fuera del sandbox: los tests de `ssh-agent` necesitan sockets Unix).

## Roles

- **Planificador:** codex.
- **Implementador:** claude-code/opus-5.5 (el usuario lo invocó con `/openspec-apply-change`).
- **Revisor de planificación:** Agy, asignado por el usuario.
- **Revisor de implementación:** asignado por el usuario (veredicto pegado en la sesión del implementador, 2026-12-06).

## Próximo paso

Ninguno: el cambio está archivado. El siguiente trabajo lo elige el usuario en `docs/ROADMAP.md`.

## Hallazgos

- En mise 2026.12.1, TOML único, `conf.d` y dos includes dieron el mismo lockfile sin solapamientos. Ante un choque, `conf.d` fijó ambas versiones y activó solo la manual. El `include` fijó la manual y rechazó un fragmento con tareas. El TOML único efectivo se decidió para ambos flujos. → ADR-0019 (opción 2) y `design.md`
- El spike fijó herramientas con una tarea `file` cuyo script no existía en `/lock`. El guard de directorio ejecutó correctamente `run`, listas y `file` con argumentos separados. Las tres formas rechazaron un directorio redirigido y mise no descubrió los artefactos de `imported/`. → test `internal/cli/testdata/integration-open/mise-import.txtar`
- La integración necesita ~5 GB en `TMPDIR`: con `/tmp` chico, correrla con `TMPDIR=/var/tmp` (lo dice el propio test). → ya documentado en el test
- mise muestra en stderr el comando con el guard delante (`[lista] $ '/workspace/.mise/imported/guard-…'`) en vez del comando del repo. Es cosmético; no afecta la salida ni los argumentos. → aceptado como limitación cosmética; no se promueve
- En el sandbox de Claude Code, la caché de Go queda de solo lectura: usar `GOCACHE=$TMPDIR/gocache` para correr dentro del sandbox. → solo de esta herramienta, no se promueve
- La revisión de Agy precisó el cierre concurrente de `project lock`, la preparación y el clonado antes de observar, el contrato de selección e identidad de git, la validación compartida y las pruebas de casos límite. El diseño incluye el retiro de un lock huérfano y la emisión de los avisos de importación antes de `--here`. → specs delta (`capas`, `catalogo`) y tests de `commands`

- Con `O_DIRECTORY|O_NOFOLLOW`, Linux devuelve `ENOTDIR` (no `ELOOP`) ante un enlace, y `$(…)` en sh quita los saltos de línea finales. → tests `internal/workspace/checkout_test.go` y `TestImportedGuardScript`
- Las escrituras por ruta de la preparación de `open`, el clonado y `.yoby/` (tercera revisión). → `docs/ROADMAP.md` (H3e) e invariante en `docs/ARCHITECTURE.md` §4
- Ninguno es una trampa transversal de entorno: `AGENTS.md` §4 no cambia.

## Revisión de la planificación

Agy confirmó el cierre de los seis hallazgos importantes y cinco menores de r3. Cotejó r4 con las specs vigentes de capas, catálogo, workspaces y experiencia. Verificó la concurrencia de `project lock`, el orden de clonado y observación de `open`, los directorios y argumentos de las tareas, y los contratos de selección, validación, avisos y pruebas. Al publicar, se reorganizaron los requisitos largos para la validación estricta de OpenSpec. Se conservaron el comportamiento aprobado y todos los escenarios de r4.


## Revisión de la implementación

**Primera revisión** (requiere cambios): seis hallazgos. Se corrigieron; la segunda revisión dio por cerrados el 5 (cascada de dependencias y ciclos) y el 6 (flags persistentes).

**Segunda revisión** (requiere cambios), corregida por el implementador, cada punto con su test:
1. Bloqueante — publicación y limpieza fuera del workspace por un padre enlazado o un reemplazo entre fases → pasos `AnchoredMkdirStep`/`AnchoredWriteStep`/`AnchoredRemoveStep` (`internal/plan`, ejecutados en `internal/sys/local/anchored.go` con `openat` desde la raíz del target, sin seguir enlaces, también al deshacer). Toda la capa `mise/` se publica con ellos; `ObserveImportedDir` también recorre anclado. Tests: `TestAnchoredSteps` (`internal/sys/local/executor_test.go`), `TestImportedDirAnchored` (`internal/workspace/mise_test.go`).
2. Importante — `imported/` enlazado se perdía al revertir → ya no se reemplaza: cualquier componente enlazado se rechaza al observar y al publicar, antes de modificar nada. Mismos tests.
3. Importante — formas válidas del TOML manual (`tools.yq = …`, `tools = {…}`, ídem `tasks`) y `NaN` → `mergeMiseConfig` inserta según la forma (encabezado, subtablas, claves con puntos en la raíz, tabla en línea) y compara con `NaN` normalizado; `import-mise --yes` compone la capa propuesta antes del commit (`mise.config_invalid`). Tests: `TestComposeProjectMiseKeepsManualText`, `TestImportMiseChecksEffectiveLayer`.
4. Importante — entrada del checkout y permiso de solo búsqueda → `workspace.Checkout` recorre `workspaces/<ws>/repositories/<repo>` desde la raíz con `O_PATH`. Tests: `TestCheckoutEntryAnchored`, `TestCheckoutReadFileAnchored`.
7. Importante — cambio de procedencia → `source_changed`, `source` y `previous_source` en JSON y una línea en texto; ya no dice «al día». Test: `TestImportMiseSourceChange`.
8. Menor — `run` con `file = ""` → rechazado en el origen y en el registro. Tests en `validate_test.go`.
9. Menor — `--clear --from=` → `FromSet` desde la CLI; `--from` vacío es `cli.usage`. Tests: `TestImportMiseUsage`, `TestProjectImportMiseCLI`.
Cobertura pedida: la integración `mise-import.txtar` ahora verifica la versión importada sin fijar (`mise.install_failed` que guía a `project lock`) y `open` tras `--clear` y antes de `project lock` (capa vacía, sin lockfile en el workspace y lockfile conservado en el catálogo).
Tras las correcciones: `gofmt`, `go vet`, build estático amd64 y arm64, `go test -count=1 ./...` y la integración `mise-import` con Docker en verde.

**Tercera revisión** (requiere cambios). Cerrados de la segunda: 2, 4 (casos originales), 7, 8 y 9. Hallazgos nuevos:
1. Bloqueante — la preparación, el clonado y `.yoby/` (`experience.json`, `compose.json`, `compose.env`) siguen usando rutas: un `workspaces/` o `workspaces/<ws>` enlazado puede recibir directorios o un clon antes de que la publicación anclada lo rechace. **Excede el alcance de H3d (código de H2/H3c y Compose lee por ruta): pendiente de decisión del usuario.**
2. Importante — `restoreAnchored` reabre el padre por nombre y puede revertir sobre un directorio sustituto; `statAnchored` comprueba el tipo en un descriptor y lee por otro.
3. Importante — tablas en línea de TOML 1.1 (coma final, vacía con comentario) fallan al insertar.
4. Importante — `SameToolRequests` no normaliza `NaN`: falso `mise.lock_stale`.
5. Importante — `CheckDir` acepta un directorio final sin permiso de búsqueda.
6. Importante — el guard pierde saltos de línea finales de `pwd -P`.
7. Menor — precisiones en `docs/ARCHITECTURE.md` (copia solo para `file`; relectura bajo candado solo en `project lock`).
Sugerencia: cubrir el origen reemplazado con `--here`.
Correcciones del implementador (2026-12-07), cada una con su test:
2. Las acciones de deshacer conservan un `dup` del descriptor del padre y solo revierten si la entrada sigue siendo la que dejó el paso (dispositivo e inodo, o ausente tras un borrado); `statAnchored` verifica tipo e inodo en el descriptor que lee. Tests: `TestAnchoredRollbackKeepsParentIdentity`, `TestAnchoredRollbackSkipsChangedEntry`.
3. Tablas en línea: inserción antes de la primera entrada (o tras la llave si está vacía), según el nodo del parser. Tests: formas con coma final, vacía con comentario y multilínea en `TestComposeProjectMiseKeepsManualText`; `import-mise --yes` con coma final en `TestImportMiseChecksEffectiveLayer`.
4. `SameToolRequests` normaliza `NaN`. Tests en `internal/catalog/lock_test.go` y `internal/commands/lock_test.go`.
5. `CheckDir` exige permiso de búsqueda en la carpeta final (`openat(fd, ".")`). Test: `TestCheckoutEntryAnchored`.
6. El guard conserva los saltos de línea finales de la ruta física. Tests: `TestImportedGuardScript` y la integración (`run` y `file`).
7. `docs/ARCHITECTURE.md` corregido.
1. Decisión del usuario (opción «mitigar y separar»): `open` rechaza con `workspace.symlink`, antes de modificar nada, un `workspaces/`, `workspaces/<ws>` o una subcarpeta del workspace (ADR-0004) que sea un enlace o no sea carpeta (`workspace.CheckWorkspacePaths`). Queda una ventana entre esa comprobación y las escrituras por ruta de la preparación, el clonado y `.yoby/`; anclarlas, junto con `experience upgrade`/`rollback` y la entrega a Compose, pasa a **H3e** en `docs/ROADMAP.md`. Tests: `TestCheckWorkspacePaths`, `TestOpenRejectsLinkedWorkspaceDir`.
Más: `TestOpenHereReplacedOriginWarning`.

**Cuarta revisión** (requiere cambios). Cerrados de la tercera: 3, 4, 5, 6, 7 y el test de `--here`; 1 y 2 parciales. Hallazgos (todos de H3d):
1. Importante — dos pasos sobre el mismo archivo: el deshacer posterior restaura en un inodo nuevo y el anterior lo toma por una sustitución externa.
2. Importante — un `dup` por paso agota los descriptores (84 escrituras en una carpeta).
3. Importante — `project lock` solo revalida `[tools]`: un cambio en `[vars]` usado por una plantilla pasa.
4. Importante — `file = "ausente/../script.sh"` se normaliza antes de comprobar `ausente/`.
5. Menor — un `workspaces/`, `workspaces/<ws>` o `repositories/` que es un archivo da `workspace.observe_failed` en vez de `workspace.symlink`.
6. Menor — el aviso de origen no verificable no enumera las entradas afectadas.
7. Menor — notas desactualizadas en el handoff y en el ROADMAP.
Además: falta un test de la segunda comprobación de `statAnchored` y una aserción de `[hooks]` en la integración.
Correcciones del implementador (2026-12-07), cada una con su test:
1. El estado de la ejecución lleva la identidad esperada de cada archivo; cada deshacer la comprueba y la actualiza al reponer, así los pasos sobre el mismo archivo se revierten en cadena. Test: `TestAnchoredRollbackSameFileTwice` (escribir-escribir, escribir-borrar y borrar-escribir).
2. Un descriptor por carpeta (dispositivo e inodo), compartido por todos sus pasos y liberado al terminar `Apply`. Test: `TestAnchoredStepsShareDirDescriptor` (400 pasos con 64 descriptores).
3. `SameToolRequests` compara el TOML efectivo completo salvo `[tasks]`. Tests: `TestSameToolRequests` y el caso de `[vars]` en `TestProjectLockWithImport`.
4. `cleanRepoPath` rechaza componentes `..` antes de normalizar. Tests: `TestValidateMiseImport`, `TestNewImportedTaskFromSource`, `TestImportMiseReview`.
5. `CheckWorkspacePaths` corre antes de observar los repositorios y tolera una raíz inválida (la informa `ValidateRootObservation`). Test: `TestOpenRejectsFileInWorkspacePath`.
6. El aviso de origen no verificable enumera las herramientas y tareas sin contrastar. Tests: `TestObserveAndAssessImport`, `TestOpenWithMiseImport`.
7. Handoff y ROADMAP actualizados.
Más: `TestStatAnchoredDetectsSwapBeforeRead` y la aserción de `[hooks]` en `mise-import.txtar`. Verificación: `gofmt`, `go vet`, build amd64 y arm64, `go test -count=1 ./...`, `openspec validate --strict` e integración (`mise-import`, `open`, `open-clonado`, `capas`, `experiencia`, `experience-upgrade`) en verde.

**Quinta revisión: aprobada** (2026-12-09). Cerrados los siete hallazgos de la cuarta. Tres menores, resueltos por el implementador antes de archivar: `Checkout` rechaza `..` antes de normalizar (`TestCheckoutReadFile`); `open` comprueba los permisos de la raíz antes que las carpetas del workspace (`TestOpenInsecureRootBeforeWorkspacePaths`); erratas del handoff corregidas. Nota del revisor sin hallazgo: `SameToolRequests` no detecta un reordenamiento puro de claves dentro de `[env]`.

## Decisiones menores

- La configuración aprobada pertenece al proyecto. La observación usa el checkout de cada workspace.
- Para las lecturas de importación y apertura se adopta el mismo límite de rutas, sin enlaces simbólicos en los componentes observados. Se documentó el alcance de las copias verificadas en el ADR propuesto.

- Registro: `format`, `[source]` (`repository`, `url_sha256`, `file`), `[tools]` con cadena o lista y `[tasks.<n>]` con `run` siempre en lista, `file` + `file_sha256`, `dir` normalizado (vacío = raíz) y `depends` en lista. — forma determinista para comparar y releer.
- El subconjunto de tareas excluye `alias`, `env`, `shell` y cualquier campo fuera de `run`, `file`, `dir`, `description`, `depends`. — design.md §4.
- `experience.ToolName` se movió a `misetools.Name` (sin alias). — evita duplicar la normalización.

- La capa efectiva con importación inserta las entradas en el texto del TOML manual, según la forma de `[tools]` y `[tasks]` (encabezado, subtablas, claves con puntos o tabla en línea), sin reescribir nada del manual; sin entradas importadas activas se conservan los bytes. El renderizado de cada tarea lo inyecta quien conoce las rutas del contenedor (`TaskRenderer`). — un solo TOML (ADR-0019) que conserva el orden de evaluación de mise.

- Códigos nuevos: `mise.import_source_invalid` (origen), `mise.import_incompatible` (selección explícita con entradas no importables o dependencias ausentes), `mise.import_conflict` (choque con lo manual), ambos con la revisión en `details`. — la spec solo fija `selection_invalid` y `empty`.
- El candado del proyecto es `<locks>/_catalogo-<proyecto>.lock` y espera (no falla con `busy`). — serializa confirmaciones y `project lock`.
- La identidad de git se comprueba solo si la aplicación cambia el registro. — un retiro sin registro termina con 0 sin commit.

- Tareas `run` importadas: `shell = "sh -c -o errexit"` (el default de mise) y cada comando con la línea del guard delante (`'<guard>' '<dir>' || exit 1`). Artefactos en `mise/imported/`: `guard-<sha16>`, `task-<sha16 del lanzador>`, `script-<sha16 del script>`, en 0755. — nombres ligados al contenido; confirmado en la integración (`mise-import.txtar`).
- Con `--here`, los avisos de importación salen por `opts.Progress` (stderr; `--here` no admite `--json`) antes de `PlanAttach`. — los demás avisos siguen sin imprimirse con `--here`, como antes.

- `github.com/spf13/pflag` pasa a dependencia directa (ya estaba como indirecta de cobra) para reiniciar los flags. — no agrega módulos nuevos.

- La publicación de `mise/` no reemplaza un `imported/` enlazado: lo rechaza y pide borrarlo. — una reversión no puede restaurar un enlace con los pasos anclados.
- Con `O_DIRECTORY|O_NOFOLLOW`, Linux devuelve `ENOTDIR` (no `ELOOP`) ante un enlace; se distingue con un `openat(O_PATH|O_NOFOLLOW)` y `fstat`. — cubierto en `checkout_test.go`.

- Código nuevo `workspace.symlink` para una carpeta del workspace enlazada. — mitigación del hallazgo 1 de la tercera revisión; el anclaje completo es H3e.

## Descartado

- Cargar la configuración completa del repo. Usar fragmentos como composición efectiva del workspace.
