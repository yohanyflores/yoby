# Tareas

## 0. Revisión

- [x] 0.1 El revisor revisa la propuesta, las deltas de `lanes`, `workspaces` y `experiencia`, el diseño y el ADR-0021 contra el código de L1 y L2 y contra el spike del 2026-12-13, anotado en `handoff.md`. Registra su dictamen en `handoff.md`. Se verifica con los hallazgos altos y medios cerrados antes de implementar.

## 1. Relevo y ejecutor de Git

- [x] 1.1 En `internal/sys/git`, agregar el ejecutor en el contexto y endurecer el Git del target.
  - **Ejecutor:** la interfaz, el ejecutor del target con un permiso explícito en el contexto, y error sin ejecutor sobre un repo expuesto.
  - **Errores:** `ErrRelay` y `ExitError{Code int}`, con `exitCodeOf` sobre `ExitError`. `%w` en `ResolveCommit`, `ResolveTree` y el resto de `sys/git`.
  - **Git del target:** `cmd.Dir = "/"` cuando no hay directorio, quitar del entorno las variables del diseño (incluida `GIT_ALLOW_PROTOCOL`) y clonar con `-c protocol.ext.allow=never`.
  - **Probar:**
    - los tests actuales siguen en verde con el ejecutor del target;
    - error sin ejecutor;
    - `ExitError` con `isAllowedExit`;
    - `errors.Is(err, ErrRelay)` a través de `ResolveCommit` e `IsCommitAncestor`;
    - `check-ref-format` con `GIT_DIR` en el entorno no lo usa;
    - un `ext::` con `GIT_ALLOW_PROTOCOL=ext` en el entorno no se ejecuta.
- [x] Tests: internal/sys/git/git_test.go
- [x] Tests: internal/sys/git/runner_test.go
- [x] 1.2 Implementar en `internal/sys/gitrelay` el protocolo, el servidor y el cliente.
  - **Protocolo:** marco con 4 bytes de tamaño y JSON, tope de 64 MiB, y saludo con la versión y la identidad.
  - **Operaciones:**
    - `git`, con un error propio de directorio ausente;
    - `proc.start`, `proc.write`, `proc.read`, `proc.close_stdin`, `proc.wait` y `proc.kill`, con otras operaciones permitidas mientras un proceso sigue abierto;
    - las operaciones sobre archivos, por su nombre, con *handles* que se liberan con `worktree.release` o al final de la sesión.
  - **Ejecución:** sin shell y con `Setpgid`. Una gorutina lee stdin y, con EOF, mata los grupos de los hijos y termina.
  - **`HOME`:** creado con `os.MkdirTemp` en `/tmp` (`0700`), con la identidad escrita por `git config --file` y `user.useConfigOnly=true`.
  - **Saludo:** el relevo comprueba que `EvalSymlinks` de cada ruta montada es la misma ruta, y si no, la sesión falla con `git.ErrRelay`.
  - **Al salir**, también con EOF, borra su `HOME`.
  - **Errores:** el cliente devuelve `git.ExitError` y envuelve todo fallo de proceso o de protocolo en `git.ErrRelay`.
  - **`archtest`:** registrar la arista `internal/sys/gitrelay` → `internal/sys/git` al crear el paquete, para que `go test ./...` siga en verde.
  - **Probar en proceso:**
    - argumentos con espacios, NUL y comillas que no se interpretan;
    - un mensaje demasiado grande, rechazado;
    - otra versión de protocolo, rechazada;
    - stdin, un código de salida distinto de cero y un directorio ausente;
    - el ciclo completo de `update-ref --stdin`: `start`, `prepare`, otra operación `git` en medio, `abort` o `commit`, cierre de stdin, y `wait` con stdout, stderr y código;
    - EOF con un hijo ocupado (`sleep`), que mata al hijo;
    - un *handle* liberado al cerrar la sesión;
    - un valor de identidad con `]`, `"` y saltos de línea, guardado tal cual;
    - la identidad local por encima de la global;
    - una ruta montada que pasa por un enlace, rechazada en el saludo;
    - el `HOME` borrado al terminar;
    - `ErrRelay` cuando el servidor muere.
- [x] Tests: internal/sys/gitrelay/relay_test.go
- [x] 1.3 Mover a `internal/sys/git`, como operaciones con nombre que corren en el relevo, todo lo que el diseño saca del target.
  - **Qué se mueve:** `resolveWorktreeAdminDir` (con `repoDir` y `O_NOFOLLOW`), `pinWorktreeIdentity` (con *handle*), `undoGitWorktreeAdd`, `worktreeCheckoutMissing`, `CheckTargetCollisions` (con `collectUntrackedUnderDir`), `detectInProgressOps`, `ReadIndexHash` y `WriteIndexTree`, separadas, y el `EvalSymlinks` de `allowedGitDirs`.
  - **Confinamiento:** el `gitdir:` debe quedar bajo `repositories/<repo>/.git/worktrees/`.
  - **`commit-tree`:** `CommitTreeWithMessage` pasa el mensaje por stdin.
  - **Lo que se quita:** `openAnchoredRepo`, `anchoredDir` y `/proc/self/fd/3` de `integrate.go` y de `lane_integrate.go`.
  - **También al relevo:** `verifyRepoCheckoutIdentity` completa, con `statCheckoutPair` por `openat(O_NOFOLLOW)` y `fstat`, y la comprobación de `WorktreeDir` de `GitWorktreeAddStep` y `reportPartialGitWorktreeAdd`. Los pasos de worktrees pasan a `sys/local/worktree_steps.go`.
  - **En el target (`commands`):**
    - un observador anclado en `internal/workspace`, sobre `openAnchored`, que abre `repositories/` y `lanes/` por su ruta resuelta y debajo usa `O_NOFOLLOW`;
    - lo usan `listObservedRepoDirs`, `observeLaneDirEntries` y los `Stat`/`Lstat` de `commands/lane.go` y `commands/lane_integration.go`;
    - las rutas de Git se comparan con `filepath.Clean` contra `repositories/` y `lanes/` resueltas, y se quitan `canonicalLocalPath`, `canonicalHostPath` y `canonicalPath`;
    - `canonicalLanesDir` y `workspace_experience.go` siguen resolviendo la estructura.
  - **Probar:**
    - que la revalidación, la publicación, el *lock* recuperado y las operaciones en curso de L2 se comportan igual;
    - `R3-A2` acotado al rechazo antes y después de la operación;
    - un `gitdir:` que apunta a otro repo o fuera de las raíces no se lee ni se borra;
    - `WriteIndexTree` sobre el índice copiado devuelve el árbol real, y `ReadIndexHash`, el hash del índice;
    - una raíz de yoby que es un enlace, con las lanes y la integración iguales;
    - un `lanes/<lane>` o un `repositories/<repo>/.git` reemplazados por un enlace, que no se siguen;
    - un contenedor del workspace creado con la raíz enlazada sin resolver, que sigue siendo propio;
    - un `TopLevel` informado a través de un enlace, que no coincide y no se resuelve en el target.
- [x] Tests: internal/sys/git/repofiles_test.go
- [x] Tests: internal/workspace/checkout_test.go
- [x] Tests: internal/commands/lane_test.go
- [x] Tests: internal/sys/local/executor_test.go
- [x] 1.4 Implementar en `internal/sys/docker` los argumentos del relevo y, en `internal/sys/local`, la sesión y el servidor expuesto.
  - **Arranque:** los flags del diseño, `--mount` armado con `encoding/csv`, `repositories/` y `lanes/` solo si existen, el binario resuelto con `EvalSymlinks` y las etiquetas, con `pid_start` leído desde el último `)` y `yoby.root` como hash de la raíz resuelta.
  - **`archtest`:** registrar la arista `internal/sys/local` → `internal/sys/gitrelay`.
  - **Qué montar:** lo decide `commands` con el observador y se lo pasa a `sys/local`, que no importa `internal/workspace`.
  - **Rutas rechazadas:** una ruta de workspace bajo `/proc`, `/sys`, `/dev` u `/opt/yoby`.
  - **Limpieza:** por raíz, workspace y espacio de PID, si el PID no existe o arrancó en otro momento. Ignora `No such container` y `removal … in progress`.
  - **Clasificación:** `docker.unavailable` frente a `ErrRelay`.
  - **Probar:**
    - los argumentos exactos, con una ruta con comas, espacios y comillas, otra sin `lanes/` y otra sin `repositories/`;
    - un `stat` cuyo nombre de proceso lleva `)` y espacios;
    - que la limpieza no toca un relevo con el PID vivo, de otra raíz o de otro espacio de PID, y sí uno con el PID reutilizado.
- [x] Tests: internal/sys/docker/docker_test.go
- [x] Tests: internal/sys/local/relay_test.go

## 2. Lanes sobre el relevo

- [x] 2.1 Leer en el target la identidad global con el ejecutor del target, desde `/`, con el entorno limpio y `--null` (`user`, `author` y `committer`, nombre y correo; vale la última por clave; el código 1 cuenta como vacío), y pasarla en el saludo. Probar los tres escenarios de identidad de la delta de `lanes`, un valor con salto de línea, sin config global y `lane.identity_missing` sin identidad en ningún lado.
- [x] Tests: internal/commands/lane_integration_test.go
- **Con 4.1:** 2.2 y 2.3 adelantan de 4.1 lo que necesitan los tests de `internal/cli` que rompen, para cerrar cada tarea con `go test ./...` en verde: `newLaneCmd` con manejadores falsos en `cli_test.go`, el subcomando oculto del relevo, `fakedocker relevo` en `e2e_test.go` y los scripts `lanes.txtar` y `lane-integracion.txtar`. Lo adelantado se marca en 4.1.
- [x] 2.2 Resolver la imagen de las lanes como dice el diseño. `lane open` usa la de `open`. Los demás solo miran el Docker local: el registro y, si no hay, el contenedor observado con `observeWorkspaceContainers`. No hacen `pull` ni `observeExperienceVersions`, y exigen la capacidad de worktrees relativos. Probar los escenarios de imagen de la delta de `lanes`, el de `experiencia`, un contenedor ajeno y que `lane open` reutiliza la imagen del workspace.
- [x] Tests: internal/commands/lane_test.go
- [x] 2.3 Abrir la sesión en `internal/commands` para `lane open`, `list`, `diff`, `apply` y `close` y para `attach --lane`.
  - **Orden:** después del candado, si lo hay. `lane open` prepara los clones y crea `lanes/` antes, y cierra la sesión apenas crea los worktrees. `attach --lane` la cierra antes de `PlanLaneAttach`.
  - **Dependencias:** agregar a las de cada comando un abridor de sesiones; los tests inyectan uno que corre el relevo en el proceso.
  - **Lo que se quita:**
    - `gitCheckRelative` y el texto de `lane.git_incompatible` que culpa al Git del target;
    - el puente `ensureLaneGitRunner` de `sys/local/git.go` y el ejecutor del target como `RepoFileRunner` (con `targetPins`), que quedan solo en `_test.go` si hacen falta. Después, `AllowTargetExecution` solo aparece en el clonado, la identidad y el catálogo.
  - **Errores:** se aplica la regla de `ErrRelay` del diseño. Sus puntos conocidos son una guía, y el control es el test de fallo del relevo.
  - **Probar:**
    - cada escenario nuevo y modificado de la delta de `lanes`, con la precedencia;
    - Git 2.47 en el target con la imagen compatible;
    - `R3-A2` de `executor_test.go`, con el relevo en el proceso, prueba el rechazo antes y después de la operación. Que un `.git` redirigido no escriba en otro repo no se puede probar en el proceso, porque el relevo comparte el espacio de montajes del host: se prueba en 5.1, con Docker;
    - la sesión cerrada antes de conectar;
    - **test de fallo del relevo**, con N, los escenarios y el criterio del diseño (Tests → Controles mecánicos): `list`, `diff`, `apply` con uno y dos repos y con recuperación del *lock*, `close` con sesión y dos repos, `open` nuevo, `open --resume` y `attach --lane`, matando el relevo en cada mensaje k de 1 a N, más un caso de corte durante la limpieza.
- [x] Tests: internal/commands/lane_test.go
- [x] Tests: internal/commands/lane_integration_test.go
- [x] Tests: internal/commands/lane_relayfault_test.go

## 3. Clonado privado

- [x] 3.1 Agregar `PrepareClonesStep` y `PublishRepoStep` a `internal/plan` y su efecto en el ejecutor.
  - **Anclaje:** desde el descriptor de la raíz con `O_DIRECTORY|O_NOFOLLOW`. `PrepareClonesStep` crea y limpia `.yoby/clones/` (`0700`) antes de clonar.
  - **Publicación:** `unix.Renameat2(…, unix.RENAME_NOREPLACE)` hacia `repositories/`. Si falla, se borra la carpeta privada.
  - **Reversión:** el *undo* de la publicación retira el repo a `.yoby/retirados/`, fuera de `.yoby/clones/`, solo si conserva el inodo del clon, y lo borra ahí. Una entrada ajena se repone o queda en `.yoby/retirados/`, que nada barre (`B3R-A1`). La reversión de `create` retira `.yoby/clones/`.
  - **Probar:**
    - la publicación;
    - un destino ocupado por una carpeta y otro por un enlace, que se conservan;
    - un `.yoby` reemplazado por un enlace antes de clonar;
    - el *undo* con el repo intacto y con el repo reemplazado;
    - una entrada ajena que no se puede reponer sobrevive a una segunda aplicación del mismo plan de `open`;
    - sin `.yoby/retirados/` utilizable, el *undo* no retira nada;
    - el `MkdirStep` exclusivo cuando la carpeta aparece entre la observación y el `Mkdir` (`B3R-B1`).
- [x] Tests: internal/plan/plan_test.go
- [x] Tests: internal/sys/local/executor_test.go
- [x] Tests: internal/sys/local/clones_test.go
- [x] 3.2 Hacer que los planes de `create`, `open` y `lane open` clonen y cambien de rama en la carpeta privada antes de publicar. La rama se lee ahí, antes de publicar, solo donde hay quien la consuma: hoy, `create`, que la informa (`B3-M4`).
  - **Rama:** la entrega el ejecutor por un observador en el contexto, no `CurrentBranch` sobre `repositories/`.
  - **`ObserveForOpen`:** pasa a `os.Lstat`.
  - **Origen local:** lo comprueba `internal/commands` a través de `sys/local`. Un origen relativo se resuelve contra la carpeta actual y llega absoluto al plan, y uno dentro de `workspaces/` da `workspace.plan_failed`. Es local una ruta, `file://` o un texto cuyo primer `:` va después de un `/`. Una ruta que no existe se resuelve por su ancestro más cercano. `yoby init [url]` también resuelve un origen relativo contra la carpeta actual.
  - **Probar:**
    - los escenarios de `Rama inicial`, `Sin workspaces a medio crear`, `Clonado fallido al abrir` y los nuevos de `Clonado aislado del contenedor`;
    - `Origen local dentro de un workspace`, también a través de un enlace;
    - un origen local relativo, que sigue funcionando, también en `yoby init [url]`;
    - `file://`, una ruta que no existe dentro de `workspaces/` y un `:` después de `/`.
- [x] Tests: internal/workspace/create_test.go
- [x] Tests: internal/workspace/open_test.go
- [x] Tests: internal/commands/workspace_test.go
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/commands/lane_test.go
- [x] Tests: internal/commands/catalog_test.go
- [x] Tests: internal/sys/local/origin_test.go
- [x] 3.3 Acotar las lecturas de `.git/config` y `gitdir` en `internal/workspace/repo_format.go` y la de `Checkout.ReadFile` en `checkout.go`: leer el tope más un byte y fallar si se supera, sin truncar. Probar archivos más grandes que el tope.
- [x] Tests: internal/workspace/repo_format_test.go
- [x] Tests: internal/workspace/checkout_test.go
- [x] 3.4 Extender `archtest`, con 3.2 ya hecha.
  - **Aristas:** ya registradas en 1.2 y 1.4. El control de `os/exec` ya existente cubre `gitrelay` sin cambios.
  - **Regla de accesos en el target:** la del diseño (AST, con lista blanca de `os`, sin `syscall`, `unix`, `io/ioutil` ni `os/exec`, y sin `EvalSymlinks`, `Walk*`, `Glob` ni las lecturas de `io/fs`, salvo en las funciones que nombra). Antes, mover a `commands/open.go` o a un archivo propio `checkIdentityKeys`, `releaseWorkspaceLock` y `fileDevIno`, y hacer que el observador anclado devuelva el `dev:ino`.
  - **Probar** que la regla falla con un `os.Readlink`, un `os.OpenRoot`, un `os.Stat` dentro de `laneOpenAt`, un `ioutil.ReadFile` y un `syscall.Open` agregados a propósito.
  - **Regla nueva:** el permiso del ejecutor del target solo se da en los archivos de clonado, identidad y catálogo que nombra el test.
  - **Se verifica** con el test en verde y fallando si se agrega un uso a propósito.
- [x] Tests: internal/archtest/archtest_test.go
- [x] Tests: internal/archtest/target_access_test.go

## 4. CLI y scripts

- [x] 4.1 (Adelantado en 2.2/2.3 por `B2-BLQ1`: subcomando oculto `__git-relay`, `newLaneCmd` con manejadores falsos en `cli_test.go`, `fakedocker relevo` en `e2e_test.go` y los scripts `lanes.txtar` y `lane-integracion.txtar`; `signal_test.go` ya adelantado en 1.1. `workspace-create.txtar` se completó en la sección 3: `.yoby/clones` con `privdir`, origen relativo y origen dentro de `workspaces/`.) Registrar el subcomando oculto del relevo en `internal/cli`, a través de `internal/commands` y `sys/local`, sin listarlo en la ayuda.
  - **`newLaneCmd`:** recibe sus manejadores, como `newExperienceCmd`, y `cli_test.go` inyecta manejadores falsos para probar los flags, el reinicio entre ejecuciones y el JSON de `lane list`, `lane diff` y `lane apply`. El relevo en el proceso se prueba en `commands` (2.3). *(Adelantado en 2.2.)*
  - **`fakedocker relevo`:** agregar este modo en `e2e_test.go`. Comprueba los flags y los montajes de `run` y ejecuta el binario con el subcomando en el target. Responde también a la limpieza (`ps` y `rm`). *(Adelantado en 2.2.)*
  - **Scripts:** adaptar los de lanes *(adelantado en 2.2)* y de `workspace create` *(pendiente tras sección 3)*.
  - **`signal_test.go`:** reemplazar `ext::sleep 30` y `GIT_ALLOW_PROTOCOL` por un `ssh` falso en su `PATH` que duerme. *(Adelantado en 1.1.)*
  - **Sin vía de escape:** no hay ninguna variable ni flag de producción que evite el contenedor.
  - **Se verifica** con los scripts y `signal_test.go` en verde, y con la ayuda sin el subcomando.
- [x] Tests: internal/cli/cli_test.go
- [x] Tests: internal/cli/e2e_test.go
- [x] Tests: internal/cli/signal_test.go
- [x] Tests: internal/cli/testdata/script/lanes.txtar
- [x] Tests: internal/cli/testdata/script/lane-integracion.txtar
- [x] Tests: internal/cli/testdata/script/workspace-create.txtar

## 5. Integración de punta a punta

> **Lanes congeladas (decisión del usuario, 2026-12-17):** las lanes siguen en el código y funcionando, pero no se invierte más en ellas hasta retomarlas. Las pruebas de lanes con Docker real que tenía esta sección pasan a "Diferido", al final.

- [x] 5.1 Acelerar el test de fallo del relevo (`TestLaneRelayFaultMechanicalControl`) como dice el diseño ("Test de fallo del relevo").
  - **Medir antes y después:** los 15 tests más lentos del repo con `go test -count=1 -json ./...`, y el tiempo de cada paquete. Anotar ambas tablas en el handoff. Si aparece otro test lento fuera de este, anotarlo y no tocarlo: lo decide el planificador.
  - **Modo por defecto:** una sola ejecución base por escenario, que registra la secuencia de mensajes del relevo. Se corta solo en los k representativos que se eligen a partir de ella, en los dos modos (antes y después de reenviar).
  - **Modo exhaustivo,** con `YOBY_EXHAUSTIVE=1`: el comportamiento actual, con k de 1 a N y N estable.
  - **Se mantienen en los dos modos:**
    - `lane.partial_apply` en `lane apply`;
    - la recuperación del *lock*;
    - el caso aparte de corte durante la limpieza;
    - cero relevos vivos;
    - que cada modo corte al menos una vez.
  - **Probar:**
    - que el conjunto de k representativos incluye cada tipo de mensaje de la ejecución base;
    - con `-overlay`, que una mutación conocida falla por aserción en el modo por defecto. Por ejemplo, que `lane apply` no reconozca un `merge` que avanzó la rama tras un corte después de reenviar.
- [x] Tests: internal/commands/lane_relayfault_test.go
- [x] 5.2 Con el Docker real, bajo `YOBY_INTEGRATION=1`, volver a pasar `open-clonado` con el clonado privado: el clon se hace en `.yoby/clones` y se publica en `repositories/`, con el dueño correcto, también con el workspace bajo `/tmp`.
- [x] Tests: internal/cli/testdata/integration-open/open-clonado.txtar
- [x] 5.3 Ejecutar `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, el control de `gofmt` del repositorio, la suite de integración optativa y `mise exec -- openspec validate git-en-contenedor --strict`. Correr una vez el test de fallo del relevo con `YOBY_EXHAUSTIVE=1`. Anotar los resultados en el handoff. Si falla un script de lanes de la suite de integración (`integration-open/lanes.txtar`), anotarlo en el handoff y detenerse: lo decide el planificador.

### Diferido: lanes congeladas

No son tareas de este cambio. Es lo primero que se hace al retomar las lanes:

- Con el Docker real, bajo `YOBY_INTEGRATION=1`, probar con marcadores fuera de lo montado los escenarios de `Git de yoby sobre los repositorios expuestos`, en `integration-open/git-aislado.txtar`:
  - un filtro plantado con `lane apply`;
  - un driver con `lane diff`;
  - el `.git` de una lane redirigido con `lane list`;
  - un registro redirigido al deshacer un `lane open` fallido;
  - un `repositories/<repo>/.git` que apunta fuera de lo montado, con `lane apply` (lo que `R3-A2` no puede probar en el proceso).
- Los montajes exactos del relevo, con y sin `lanes/`; que no queden relevos tras un SIGKILL ni una consulta simultánea, y el dueño de los archivos escritos por el relevo.
- Medir el tiempo de `lane list` y de `lane apply` con el relevo.

## 6. Cierre

- [x] 6.1 Pasar el ADR-0021 a `Aceptado`. Agregarlo a la lista de `AGENTS.md` §1, al índice y a los invariantes (§4) de `docs/ARCHITECTURE.md`, y describir el relevo en los flujos de lanes y de `open`. Se verifica con la revisión de los tres documentos.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [ ] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [ ] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
