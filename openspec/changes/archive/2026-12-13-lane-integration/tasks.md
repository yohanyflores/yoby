# Tareas

## 0. Revisión y dependencias

- [x] 0.1 El revisor revisa la propuesta, la delta de `lanes`, el diseño y el ADR-0020 contra el código de L1. Registra el dictamen en `handoff.md`. Se verifica con los hallazgos altos y medios cerrados antes de implementar.
- [x] 0.2 El usuario decide cómo tratar la configuración local de Git que ejecuta comandos en el target (riesgo conocido, que ya existe en L1). Si la decisión cambia este cambio, se refleja en sus artefactos antes de implementar. Se verifica con la decisión registrada en `handoff.md`.

## 1. Contratos de los pasos y lecturas de Git

- [x] 1.1 Definir en `internal/plan` el paso de integración por repo y el registro de la base dentro del paso de creación de worktrees. Probar su serialización y su descripción.
- [x] Tests: internal/plan/plan_test.go
- [x] 1.2 Agregar al adaptador de Git las lecturas del preflight, siempre con OIDs y refs completas: base registrada, reflog de creación, ancestros, merges del tramo (`rev-list --merges`), commits que trae, marcas acotadas a `destino ^merge-base(destino, base)` (o sin límite si no hay ancestro común) y parseadas del último párrafo, `refs/remotes/origin/HEAD`, identidades de autor y committer, colisiones de rutas en disco (padres compatibles, archivo contra directorio, ignorados y sin rastrear), gitlinks entre el destino y el árbol final. Agregar el destino virtual (`commit-tree` con identidad y fecha fijas) y el `merge-tree` con `merge.renames=true` forzado, con tipos de conflicto, renombres y salida `-z`. Probar con repos reales: reflog ausente, marcas de una lane recreada, marcas incorporadas por un merge, marcas `A1`, `A2` y `X`, destino sin ancestro común, marca sin párrafo propio, `origin/HEAD` ausente, un tag con el nombre de la rama, rutas con espacios y NUL, renombre contra borrado (también con `merge.renames=false` y `diff.renames=false` en el repo), renombre doble revertido, merges cruzados con dos bases y un borrado en el destino, tres marcas no ordenables, el caso B sin la base como padre (conflicto) y con ella (limpio), `H1` y `H2` en los dos órdenes de `git log`, una integración incorporada y otra no, directamente y a través de una rama lateral `X` (sin la regla de ambigüedad, `f` queda en 0), una integración recibida antes del commit siguiente (no es ambigua), la rama nacida en `L1` y unida al destino después de `S2` (sin la guarda de bases cruzadas, `f` queda en 0, igual que con `git merge`), la rama compartida `Y` nacida antes de una integración (bloqueo de más, con salida: tras incorporar el destino hay varios ancestros comunes y una sola base, y no bloquea), frente al hotfix del caso B con bases cruzadas entre release y destino y solo marcas pendientes (no bloquea), el merge del destino en la lane con la rama nacida en `L1` (limpio y con `f=0`), conflicto estructural sin rutas individuales, un commit raíz, el submódulo agregado y quitado, `slot` contra el directorio ignorado `slot/`, un padre ignorado que no es directorio, `src/` existente con `node_modules/` ignorado y una identidad de autor inválida. Comprobar que ninguna lectura cambia refs, índice, checkout ni configuración, que el destino virtual no depende de la identidad del usuario, con resultado limpio y con conflicto.
- [x] Tests: internal/sys/git/git_test.go
- [x] 1.3 Implementar en el ejecutor los efectos de los pasos de 1.1. La integración incluye la revalidación (rama simbólica, OID, árbol del índice, `InspectWorktreeStatus` sin ignorados y colisiones), `commit-tree`, `merge --ff-only --no-overwrite-ignore --no-autostash`, la verificación posterior y la recuperación de un *lock*. Probar: el éxito; un `HEAD` que avanzó; un archivo modificado; un archivo sin rastrear con `status.showUntrackedFiles=no`; un ignorado que se sobrescribiría; `merge.autostash=true`; un cambio a `other` en el mismo commit entre la revalidación y el avance, con `other` libre y con `other` bloqueada (`publish_failed`, sin éxito); un *lock* recuperado, con la verificación repetida, y otro que no se recupera (`publish_failed` con la rama, su OID, el árbol del índice y el commit creado); y que los hooks no se ejecutan.
- [x] Tests: internal/sys/local/executor_test.go

## 2. Base registrada en `lane open`

- [x] 2.1 Registrar `branch.lane/<nombre>.yobyBase` al crear cada rama, sin tocarlo en `--resume`. Probar el registro con `--from` en el repo principal y en los auxiliares, que la reversión por fallo del segundo repo elimina la rama y su registro, que un fallo al escribir el registro revierte la creación, y que `--resume` conserva el registro original.
- [x] Tests: internal/workspace/lane_test.go
- [x] Tests: internal/commands/lane_test.go
- [x] Tests: internal/sys/local/executor_test.go

## 3. Núcleo puro de la integración

- [x] 3.1 Implementar en `internal/workspace/lane_integration.go` la base de origen (`--base`, registro, reflog), el caso A o B, las marcas pendientes (su commit integrado no está en la lane), la regla de ambigüedad (`lane.ambiguous`), los padres del destino virtual y la exigencia de linealidad del caso B, antes de cualquier `merge-tree`. Cubrir los escenarios de la spec y las reproducciones de la ronda 3: lane `--from` release, hotfix integrado con `H2`, lane del caso B con merges (`lane.unsupported`), release incorporada al destino, lane puesta al día, conflicto resuelto al incorporar el destino, conflicto después de una integración anterior, cambio revertido dentro de la lane, lane que incorporó otra rama, copia principal en otra rama, integración incremental, marcas no ordenables, base no ancestro, base desconocida y lane recreada, lane rehecha sobre el destino con `--base` y marcas viejas, merges cruzados, una integración incorporada y otra no, la rama nacida en `L1` y unida al destino (guarda de bases cruzadas), la rama compartida `Y` nacida antes de una integración, frente al hotfix del caso B con bases cruzadas y solo marcas pendientes, la sugerencia de revisar el merge aunque sea limpio, el reintento tras corregir `f=1` (conserva `g` y `x`), y su salida al incorporar el destino.
- [x] Tests: internal/workspace/lane_integration_test.go
- [x] 3.2 Implementar los estados por repo (`sin_rama`, `sin_cambios`, `pendiente`, `integrada`, `conflicto`, `bloqueada` con código, en el orden de prioridad del diseño, incluida una punta marcada con resultado igual al destino, una punta reescrita a un ancestro del destino con base inválida y una lane que solo trae la resolución de un merge, sin listar sus commits ya integrados) y `PlanLaneApply`: precedencia de errores por nivel y orden del proyecto, con todos los repos listados (incluidas combinaciones de niveles y `--strict` con conflicto). También: reglas de destino (HEAD separado, auxiliar en la rama por defecto, `lane.default_branch_unknown`), `lane.repo_unavailable`, `lane.incomplete`, `lane.dirty`, `lane.target_dirty` (incluidas las colisiones), `lane.unsupported` (submódulos y caso B con merges), `lane.ambiguous`, `lane.identity_missing`, `lane.conflict` con la sugerencia según el caso, `lane.behind` solo para pendientes con `--strict`, aviso sin `--strict`, omisión de lo integrado y mensaje por defecto (incluido un asunto que empieza con `Yoby-Lane:`). Comprobar que cualquier error deja el plan vacío y que un rechazo previo en el primer repo no integra nada.
- [x] Tests: internal/workspace/lane_integration_test.go
- [x] 3.3 Implementar la integración para `lane list` por commits, con su orden de agregación, sin cambiar su descubrimiento por worktrees ni su campo de estado. Probar una lane integrada, una con commits posteriores, una con commits que se anulan entre sí, una lane adelantada al destino sin commits propios, una lane cerrada, una con base desconocida y el estado agregado de una lane con repos en estados distintos.
- [x] Tests: internal/workspace/lane_integration_test.go

## 4. Comandos

- [x] 4.1 Implementar `LaneDiff` y `LaneApply` en `internal/commands/lane_integration.go`, con `runGitSafe` como está (0.2), bajo el candado del proyecto Compose para `apply` y sin Docker. Probar una lane cerrada con el contenedor apagado, una lane abierta con la sesión activa, una lane parcial, un `repositories/<repo>` que es un enlace simbólico o cuyo toplevel no es el esperado, el fallo del segundo repo con `lane.partial_apply`, `lane.publish_failed`, el reintento, la ausencia de pendientes con salida exitosa, y la competencia por el candado con `lane open`.
- [x] Tests: internal/commands/lane_integration_test.go
- [x] 4.2 Ampliar `LaneList` con la integración, sin invocar Docker. Probar una lane abierta y una cerrada, y que `lane close` sigue conservando las ramas y su registro de base.
- [x] Tests: internal/commands/lane_integration_test.go
- [x] Tests: internal/commands/lane_test.go

## 5. CLI

- [x] 5.1 Exponer `lane diff` (`--base`, `--json`) y `lane apply` (`-m`, `--strict`, `--base <repo>=<rev>` repetible, `--json`). Probar en el CLI un `--base` mal formado, con un repo ajeno o repetido, y un `-m` con `Yoby-Lane:` (`cli.usage`). Probar también la salida de texto y JSON de `diff`, los avisos de `apply` en texto y JSON, y los códigos estables de error.
- [x] Tests: internal/cli/cli_test.go
- [x] Tests: internal/cli/testdata/script/lane-integracion.txtar

## 6. Integración y cierre

- [x] 6.1 Probar de punta a punta, con Docker del target, un workspace con dos repos: abrir una lane, commitear dentro del contenedor, `lane diff`, `lane apply` con la sesión viva, un commit nuevo e integración incremental, `lane close` y la lista final. Verificar zellij sin abrir terminales del escritorio.
- [x] Tests: internal/cli/testdata/integration-open/lanes.txtar
- [x] 6.2 Ejecutar `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, el control de `gofmt` del repositorio, la suite de integración optativa y `mise exec -- openspec validate lane-integration --strict`. Anotar los resultados en el handoff.
- [x] 6.3 Antes de archivar, pasar el ADR-0020 a `Aceptado`. Agregar el ADR-0020 a la lista de `AGENTS.md` §1 y al índice de `docs/ARCHITECTURE.md`. Documentar el flujo de integración en la sección de lanes del mapa de arquitectura.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
