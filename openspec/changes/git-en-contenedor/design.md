# Diseño

## Contexto

Las reglas que duran están en el [ADR-0021](../../../docs/adr/0021-git-del-workspace-en-un-contenedor-desechable.md): qué es un repo expuesto y qué se puede hacer con él en el target, la imagen, el aislamiento, los montajes en las mismas rutas, el ciclo de vida, el relevo, la identidad, el clonado privado y la compatibilidad. Aquí solo va cómo se construye este cambio.

Lo que hay hoy y que este cambio toca:

- **`internal/sys/git`** arma los argumentos y ejecuta Git en el target, con tres variantes:
  - `runGit`, sin protección, para el clonado, `switch`, `symbolic-ref`, `check-ref-format` y el catálogo. Hereda la carpeta actual y el entorno.
  - `runGitSafe`, con anulaciones `-c`, para las lanes.
  - Dos `exec.Command` directos con `update-ref --stdin` y el gitdir anclado en `/proc/self/fd/3` (`integrate.go`).
  - `exitCodeOf` reconoce solo `*exec.ExitError`, y `ResolveCommit` y `ResolveTree` envuelven la causa con `%v`.
- **Lo que yoby hace en el target con los repos expuestos** y que el ADR ya no permite:
  - `resolveWorktreeAdminDir`, `pinWorktreeIdentity` (que retiene descriptores hasta el final de `Apply`) y `undoGitWorktreeAdd` (`internal/sys/local/executor.go`) siguen el `gitdir:` de un `.git` y renombran o borran a partir de él.
  - `worktreeCheckoutMissing` y `CheckTargetCollisions` (con `collectUntrackedUnderDir`) recorren el checkout. `detectInProgressOps` lee el gitdir.
  - `WriteIndexTree` copia `.git/index` a un temporal del target. `readAnchoredIndexBytes` lo lee para calcular su hash. `CommitTreeWithMessage` escribe el mensaje en un temporal y lo pasa con `-F`.
  - `openAnchoredRepo`, `anchoredDir` (`/proc/self/fd/<fd>`) y `allowedGitDirs` en `MergeFFOnly`, que usan `EvalSymlinks` sobre la ruta que informa Git.
  - Comprobaciones que siguen enlaces o leen carpetas sin anclar: `os.Stat(repoDir)` y `ReadDir` sobre `lanes/<lane>` y `repositories/<repo>/.git` (`commands/lane.go`, `commands/lane_integration.go`).
- **Lo que el ADR sí permite y se queda en el target:** las lecturas ancladas de `internal/workspace/repo_format.go` y `checkout.go` (a las que se agrega un tope), los `lstat` de identidad sin seguir enlaces (`statCheckoutPair`, `verifyRepoCheckoutIdentity`) y los pasos `Anchored*` de la estructura.
- **El clonado** son pasos del plan (`GitCloneStep`, `GitSwitchBranchStep`) que escriben directo en `repositories/<nombre>`, desde `create.go`, `open.go` y `lane open`. `commands/workspace.go` lee la rama con `CurrentBranch` después de aplicar el plan, y `ObserveForOpen` usa `os.Stat`.

## Objetivos y límites del diseño

- **Una sola costura:** cada operación conserva sus argumentos. Solo cambia quién la ejecuta: el ejecutor del target o el relevo.
- **No es un objetivo** cambiar la semántica de L1 ni de L2: el núcleo puro y los planes no se tocan, salvo los pasos nuevos del clonado privado.

## Decisiones

### Paquetes

| Paquete | Qué agrega | Importa |
| :--- | :--- | :--- |
| `internal/sys/git` | La interfaz del ejecutor en el contexto, el ejecutor del target, `ErrRelay`, `ExitError` y las operaciones sobre archivos de los repos que hoy viven en `sys/local` | — |
| `internal/sys/gitrelay` | El protocolo, el servidor (el subcomando oculto) y el cliente, que implementa el ejecutor | `internal/sys/git` |
| `internal/sys/local` | Abre el proceso del relevo con `sys/docker`, lo entrega como cliente y expone el servidor | `internal/sys/gitrelay` y los de hoy |

`internal/commands` sigue importando solo `internal/sys/local`, e `internal/cli` registra el subcomando a través de `commands`. `archtest` agrega dos aristas: `sys/gitrelay` → `sys/git` y `sys/local` → `sys/gitrelay`.

### El ejecutor

`internal/sys/git` recibe por el contexto un ejecutor, igual que hoy recibe el gitdir anclado. Tiene dos implementaciones:

- **El del target**, solo para el clonado privado, la lectura de la identidad global y el catálogo.
- **El del relevo**, para todo lo que toca un repo expuesto.

**Sin ejecutor en el contexto, una operación sobre un repo expuesto devuelve error.** El ejecutor del target exige un permiso explícito en el contexto, que solo dan los pasos de clonado, la identidad y el catálogo. Se descartó pasar el ejecutor como parámetro: toca todas las firmas sin ganar seguridad.

**Errores y códigos:**
- `ErrRelay` y `ExitError{Code int}` se definen en `sys/git`, para que no haya ciclo. Los dos ejecutores devuelven `ExitError`, y `exitCodeOf` lo reconoce.
- `ResolveCommit`, `ResolveTree` y todo `sys/git` envuelven con `%w`, y devuelven `ErrRelay` tal cual antes de clasificar el error como `ErrRevisionNotFound`.

**Operaciones sobre archivos.** Lo que el ADR ya no permite en el target (Contexto) se mueve a `internal/sys/git` como operaciones con nombre. El cliente del relevo las envía por su nombre, y el servidor ejecuta dentro del contenedor la misma función de Go. Los cambios:
- `resolveWorktreeAdminDir` recibe el `repoDir`, lee el `.git` con `O_NOFOLLOW` y exige que el `gitdir:` quede bajo `repositories/<repo>/.git/worktrees/`, comparando por componentes después de `filepath.Clean`.
- `pinWorktreeIdentity` devuelve un *handle* del relevo, que guarda los descriptores hasta `worktree.release` o el final de la sesión. `undoGitWorktreeAdd` recibe ese *handle*.
- `CommitTreeWithMessage` pasa el mensaje por stdin de `commit-tree`.
- `ReadIndexHash` (el hash de `.git/index`, que hoy calcula `readAnchoredIndexBytes`) y `WriteIndexTree` (copia el índice a `/tmp` del contenedor y devuelve el OID del árbol) quedan como dos operaciones separadas.
- `allowedGitDirs` usa la ruta de `rev-parse` y su `EvalSymlinks`, los dos calculados en el relevo.
- Se quitan `openAnchoredRepo`, `anchoredDir` y el gitdir por `/proc/self/fd/3`.
- **En el target**, `os.Stat(repoDir)` pasa a `os.Lstat`. Los `ReadDir` sobre `lanes/<lane>` y `repositories/<repo>/.git` pasan a lecturas ancladas o al relevo.

**El test `R3-A2`** de `executor_test.go` pasa a probar el rechazo antes y después de la operación. Que un `.git` redirigido no escriba en otro repo se prueba en 5.1, con Docker.

### El protocolo

- **Marco:** 4 bytes de tamaño y un JSON. Un mensaje de más de 64 MiB se rechaza y cierra la sesión.
- **Saludo:** versión del protocolo e identidad. Si la versión no coincide, la sesión falla.
- **Operaciones:**
  - `git`: directorio, argumentos, entorno extra y stdin opcional. Responde stdout, stderr y código de salida. Si el directorio no existe en el contenedor, responde un error de directorio ausente, no `ErrRelay`, y el repo figura como no disponible.
  - `proc.start`, `proc.write`, `proc.read`, `proc.close_stdin`, `proc.wait` (devuelve el resto de stdout, stderr y el código) y `proc.kill`, para `update-ref --stdin`. Mientras un proceso está abierto se pueden enviar otras operaciones, como las de `checkUnderPrepare`.
  - Las operaciones sobre archivos, por su nombre, incluidos `worktree.pin` y `worktree.release`.
- **Ejecución:** sin shell y con `Setpgid`. Una gorutina lee stdin: con EOF, mata los grupos de todos los hijos con SIGKILL y termina. El `--init` del contenedor recoge lo que quede.
- **`HOME`:** el relevo lo crea con `os.MkdirTemp("/tmp", ".yoby-relay-home-*")` (`0700`) y lo pasa a sus hijos. Escribe la identidad del saludo con `git config --file`, más `user.useConfigOnly=true`.

### Arranque del contenedor

```text
docker run -i --rm --pull never --init --network none
  --user <uid>:<gid> --read-only --tmpfs /tmp
  --cap-drop ALL --security-opt no-new-privileges
  [--mount type=bind,"src=<ws>/repositories","dst=<ws>/repositories"]
  [--mount type=bind,"src=<ws>/lanes","dst=<ws>/lanes"]
  --mount type=bind,"src=<binario>",dst=/opt/yoby/yoby-relay,readonly
  -e GIT_CONFIG_NOSYSTEM=1 -e LC_ALL=C -e GIT_TERMINAL_PROMPT=0
  --label … --name yoby-relay-<ws>-<aleatorio>
  --entrypoint /opt/yoby/yoby-relay <imagen> <subcomando-oculto>
```

- **El binario:** `filepath.EvalSymlinks(os.Executable())`. Funciona porque el launcher es estático (`CGO_ENABLED=0`).
- **Montajes:**
  - Cada valor de `--mount` se arma con `encoding/csv`.
  - `repositories/` y `lanes/` se montan solo si existen, según `os.Lstat`.
  - Se rechaza una ruta de workspace bajo `/proc`, `/sys`, `/dev` u `/opt/yoby`. Docker ordena los montajes por profundidad, así que una raíz bajo `/tmp` queda sobre el tmpfs (verificado en la ronda 2).
- **Etiquetas:**
  - `yoby.relay=1`, `yoby.root` (hash de la raíz) y `yoby.workspace`.
  - `yoby.pid` y `yoby.pid_start`: el campo 22 de `/proc/<pid>/stat`, contado después del último `)`.
  - `yoby.pid_ns`: el inodo de `/proc/self/ns/pid`.
- **Limpieza de respaldo:** al abrir una sesión, yoby elimina con `docker rm -f` los relevos de la misma raíz, el mismo workspace y el mismo espacio de PID cuyo PID no existe o arrancó en otro momento. Ignora `No such container` y `removal … in progress`.

### La sesión en los comandos

```mermaid
sequenceDiagram
  participant C as commands
  participant L as sys/local
  participant R as relevo (contenedor)
  participant G as sys/git
  C->>C: candado, si lo hay
  C->>L: resolver la imagen y abrir la sesión
  L->>L: limpiar relevos huérfanos
  L->>R: docker run -i --rm … y saludo
  C->>G: operaciones con el ejecutor del relevo en el contexto
  G->>R: git, proc.* u operaciones sobre archivos
  R-->>G: resultado
  C->>L: cerrar stdin al terminar el Git del comando
  R->>R: EOF, mata los hijos y termina; --rm lo elimina
```

- **Quién la abre:** `internal/commands`, después del candado, si lo hay. Hay una sola sesión por comando.
- **`lane open`:** antes de abrir la sesión, resuelve la imagen como `open`, prepara los clones que falten y crea `lanes/` con escrituras ancladas. La sesión dura el preflight, el arranque del workspace y la creación de los worktrees, y se cierra apenas se crean, antes de `PlanLaneAttach`.
- **`attach --lane`:** cierra la sesión antes de `PlanLaneAttach`.
- **Errores:** `ErrRelay` llega hasta `mapLaneError`, que lo traduce a `docker.unavailable` si el daemon no responde, o a `lane.git_container_failed` si no. `lane.git_incompatible` deja de nombrar el Git del target. Hoy hay puntos que tragan o reclasifican ese error y pasan a dejarlo pasar:
  - En la observación: `markRepoUnavailableOrFatal`, `observeSingleRepoForListIntegration`, los tres `gitResolveCommit` de `observeSingleRepoForIntegration`, `observeLaneRepos`, `verifyExpectedMainRepo`, `GitCheckCommitIdentity` y `worktreeCheckoutMissing`.
  - En las mutaciones: `lane.open_failed` de `lane open`, `lane.close_failed` de `lane close`, y `PrecheckError` y `PublishError` de `lane_integrate.go`.
  - En `lane apply`, si ya integró algún repo, conserva el código y el detalle de la integración parcial, con la causa.

### La imagen de las lanes

- **`lane open`** resuelve la imagen como hoy, con las reglas de `open`, y el relevo usa esa misma.
- **`lane list`, `diff`, `apply` y `close` y `attach --lane`**, siempre con `docker image inspect` local y sin `pull` ni `observeExperienceVersions`:
  1. La experiencia registrada, por su ID.
  2. Si no hay registro, la imagen del contenedor del workspace, observado con `observeWorkspaceContainers` (un contenedor ajeno se rechaza como hoy).
  3. Si no hay ninguna, `experience.image_missing` con `yoby open <ws>`.

  Si la imagen no está en Docker: `yoby open <ws>` si tiene digest, o `yoby experience upgrade <ws>` si era una construcción local. Las etiquetas se leen del `inspect`, y se exige la capacidad de worktrees relativos.

### El Git que sigue en el target

- **Carpeta de trabajo:** `cmd.Dir = "/"` cuando no hay directorio.
- **Entorno:** se quitan `GIT_DIR`, `GIT_WORK_TREE`, `GIT_COMMON_DIR`, `GIT_INDEX_FILE`, `GIT_OBJECT_DIRECTORY`, `GIT_ALTERNATE_OBJECT_DIRECTORIES`, `GIT_NAMESPACE`, `GIT_CONFIG_PARAMETERS`, `GIT_CONFIG_COUNT`, `GIT_CONFIG_KEY_*`, `GIT_CONFIG_VALUE_*`, `GIT_CONFIG` y `GIT_ALLOW_PROTOCOL`, que anula `protocol.ext.allow`.
  - Se conservan `GIT_CONFIG_GLOBAL`, `GIT_CONFIG_SYSTEM`, `GIT_CONFIG_NOSYSTEM` y `GIT_TEMPLATE_DIR`. Eligen la config y las plantillas del propio usuario, como sus archivos, y el contenedor no puede fijarlas.
  - `signal_test.go` deja de usar `ext::sleep 30` y pasa a un `ssh` falso en su `PATH` que duerme.
- **Clonado:** con `-c protocol.ext.allow=never`.
- **Origen local:** lo comprueba `internal/commands`, a través de `sys/local`, antes de planificar, porque los planes son puros. Un origen relativo se resuelve contra la carpeta actual del proceso, como hoy lo resolvía Git, y se pasa absoluto al plan. Uno dentro de `<raíz>/workspaces/`, también por enlaces, falla con `workspace.plan_failed`.
- **La identidad global** se lee con `git config --global --null --get-regexp '^(user|author|committer)\.(name|email)$'` desde `/`, con ese entorno. Por clave vale la última coincidencia, y el código 1 cuenta como "sin identidad".

### Clonado privado

- **Anclaje:** desde el descriptor de la raíz, con `openat(O_DIRECTORY|O_NOFOLLOW)` por componente, hasta `workspaces/<id>/`.
- **Plan:**
  1. `PrepareClonesStep` crea `.yoby/clones/` con `0700`, anclado, y borra lo que haya quedado ahí. Va antes de clonar, así que Git nunca sigue un enlace en `.yoby`.
  2. `GitCloneStep` y `GitSwitchBranchStep`, en `.yoby/clones/<nombre>-<aleatorio>`, con el ejecutor del target.
  3. `PublishRepoStep`: `unix.Renameat2(clonesFD, "<nombre>-<aleatorio>", reposFD, "<nombre>", unix.RENAME_NOREPLACE)`, que existe en amd64 y arm64.
- **Si falla:** se borra la carpeta privada y se conserva lo que haya en el destino. Con `EEXIST`, no se toca el destino.
- **Reversión:**
  - Si falla un paso posterior de `create`, el *undo* de `PublishRepoStep` devuelve el repo a la carpeta privada, solo si conserva el inodo publicado, y lo borra ahí.
  - La reversión de `create` retira también `.yoby/clones/`.
- **Rama:** el ejecutor la lee en la carpeta privada y la entrega por un observador en el contexto. El plan sigue siendo puro.
- **`ObserveForOpen`:** pasa de `os.Stat` a `os.Lstat`.

### Tests

- **Unitarios de `commands`:** las dependencias del comando reciben un abridor de sesiones, y los tests inyectan uno que corre el servidor del relevo en el proceso, sobre tuberías.
- **`cli_test.go`** (`package cli`): `newLaneCmd` recibe sus manejadores, como `newExperienceCmd`, y el test inyecta los que usan esas dependencias. No se exportan ganchos de `commands`.
- **Testscripts:** `fakedocker relevo` (en `e2e_test.go`) agrega un `run` que comprueba los flags y los montajes, y ejecuta `<binario> <subcomando-oculto>` en el target. Con las mismas rutas no hace falta traducir nada. No hay ninguna variable ni flag de producción que evite el contenedor.
- **Integración:** con Docker real, bajo `YOBY_INTEGRATION=1`.

## Riesgos / Trade-offs

- **[Unos 300 ms por comando]** → Un relevo por comando. La TUI (H8) mantendrá uno vivo.
- **[Bug de Docker 29 con imágenes locales retaggeadas (roadmap)]** → Ahora también rompe `lane list`, `diff` y `apply` con `experience.image_missing` después de reconstruir `:dev`. El mensaje indica cómo recuperarla, y el bug sigue pendiente en el roadmap.
- **[Workspaces sin experiencia registrada]** → Usan la imagen de su contenedor. Sin contenedor, las lanes piden `yoby open`. Con la copia local de `main` (Git 2.47.3), fallan con `lane.git_incompatible`.
- **[Rutas del workspace que la imagen restringe]** → Una raíz bajo `/root` o bajo un enlace de la imagen (`/var/run`) puede no ser accesible con el UID del dueño. El relevo falla con `lane.git_container_failed`, que nombra la ruta.
- **[Tope de 64 MiB por mensaje]** → Una salida de Git más grande, como un `diff-tree` enorme, hace fallar el comando con `lane.git_container_failed`, en vez de cortarla en silencio.
- **[Binario del relevo en un target remoto]** → Hasta H4, los comandos de lanes siguen rechazando un target remoto con `target.remote_unsupported`. La versión del protocolo en el saludo protege el día en que el relevo venga de `user/bin/`.
- **[El contenedor puede devolver resultados falsos]** → Aceptado: ya puede escribir los repos directamente. El ADR-0021 protege el target, no la integridad de los repos.
- **[Tests que necesitan Docker]** → Los unitarios y los testscripts corren el relevo en el target. Solo la integración usa Docker.

## Plan de migración

No hay datos que migrar. Los workspaces existentes siguen igual. La primera operación de lanes después del cambio exige que la imagen del workspace esté en Docker; si no, el error indica cómo recuperarla. Las carpetas `.yoby/clones/` se crean cuando hacen falta.
