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
  - `EvalSymlinks` sobre rutas que informa Git o que están debajo de `repositories/` y `lanes/`:
    - `canonicalLocalPath` en `verifyRepoCheckoutIdentity` (`sys/local/lane_integrate.go`), sobre `TopLevel`, `GitDir` y `CommonDir`;
    - `canonicalHostPath` (`commands/lane.go`) en `verifyExpectedMainRepo`, `observeSingleRepoForIntegration` (sobre `wt.Path`) y `toWorkspaceWorktrees`;
    - `canonicalPath` de `sys/local/executor.go`.
  - Lecturas sin anclar debajo de `repositories/` y `lanes/`, por ruta y en varios pasos:
    - `os.Stat(repoDir)` y los `os.Lstat` de `repoDir/.git`, `lanes/<lane>` y `lanes/<lane>/<repo>` (`commands/lane.go`, `commands/lane_integration.go`);
    - `statCheckoutPair`, que hace un `Lstat` por ruta;
    - los `os.Lstat(s.WorktreeDir)` de `GitWorktreeAddStep` y `reportPartialGitWorktreeAdd` (`sys/local/executor.go`), con el contenedor del workspace en marcha;
    - los `ReadDir` sobre `repositories/` (`listObservedRepoDirs`) y `lanes/<lane>` (`observeLaneDirEntries`).
- **Lo que el ADR sí permite y se queda en el target:**
  - las lecturas ancladas de `internal/workspace/repo_format.go` y `checkout.go`, a las que se agrega un tope;
  - los pasos `Anchored*` de la estructura;
  - resolver enlaces en la estructura que el contenedor del workspace no puede reemplazar: la raíz, la carpeta del workspace y las propias `repositories/` y `lanes/`, que son puntos de montaje. Por eso se quedan `canonicalLanesDir`, `ownsWorkspaceContainer`, `hasValidLanesMount` y el `os.Stat(lanesDir)` de `checkLanesMount` (`commands/workspace_experience.go`), que además comparan con lo que informa Docker. Compose monta la ruta sin resolver y Docker la guarda tal cual, así que quitar esa resolución rechazaría el propio contenedor con una raíz enlazada.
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

**Lo que queda en el target:**
- **Rutas:** `commands` resuelve con `EvalSymlinks` las rutas de `repositories/` y `lanes/`, que son estructura. Esas rutas resueltas se montan en el relevo, se comparan con las salidas de Git y van a los pasos de `PlanLane*`. `yoby.root` es el hash de la raíz resuelta.
  - **Carpeta que falta:** si no existe, se resuelve su ancestro más cercano y se le agrega el resto, como hoy hace `canonicalLanesDir`. `lane open` vuelve a resolverlas después de preparar los clones y crear `lanes/`.
  - **Ruta cruda:** `observeWorkspaceContainers`, `PlanOpen` e `IsStale` siguen usando la carpeta del workspace sin resolver.
  - **`lanes/` como enlace:** `CheckWorkspacePaths` lo sigue rechazando (`workspace.symlink`). Montado en su ruta resuelta rompería los worktrees relativos dentro del contenedor del workspace.
- **Comparación como texto:** las rutas de `rev-parse` y de `worktree list` se comparan con `filepath.Clean` contra esas rutas. Se quitan `canonicalLocalPath`, `canonicalHostPath` y `canonicalPath`.
- **Lecturas ancladas debajo de `repositories/` y `lanes/`:** un solo observador en `internal/workspace`, sobre `openAnchored` de `checkout.go`, que solo usa `internal/commands`.
  - Abre `repositories/` y `lanes/` por su ruta resuelta y, desde ahí, cada componente con `O_NOFOLLOW`.
  - Responde, con `fstatat(AT_SYMLINK_NOFOLLOW)` y `ReadDir` sobre el descriptor, por la existencia de `repositories/` y `lanes/` y por `repositories/<repo>`, su `.git`, `lanes/<lane>` y `lanes/<lane>/<repo>`.
  - Lo usan `listObservedRepoDirs`, `observeLaneDirEntries`, los `Stat`/`Lstat` de `lane.go` y `lane_integration.go` y la decisión de qué montar: `commands` le pasa a `sys/local` qué carpetas existen.
- **Al relevo, como operaciones de `sys/git`:**
  - `verifyRepoCheckoutIdentity` completa, incluido `statCheckoutPair`, con `openat(O_DIRECTORY|O_NOFOLLOW)` y `fstat`. El `dev:ino` de un *bind mount* es el mismo dentro y fuera del contenedor (verificado en la ronda 4), así que la identidad anclada sigue valiendo.
  - La comprobación de existencia de `WorktreeDir` en `GitWorktreeAddStep` y `reportPartialGitWorktreeAdd`.

  `sys/local` no importa `internal/workspace` (ADR-0009).

**El test `R3-A2`** de `executor_test.go` pasa a probar el rechazo antes y después de la operación. Que un `.git` redirigido no escriba en otro repo se probará con Docker al retomar las lanes: con las lanes congeladas, quedó diferido (`tasks.md`, "Diferido").

### El protocolo

- **Marco:** 4 bytes de tamaño y un JSON. Un mensaje de más de 64 MiB se rechaza y cierra la sesión.
- **Saludo:** versión del protocolo, identidad y las rutas montadas.
  - Si la versión no coincide, la sesión falla.
  - El relevo comprueba que, dentro del contenedor, `EvalSymlinks` de cada ruta montada es la misma ruta. Si no lo es, porque la imagen tiene un enlace en el camino, la sesión falla con `ErrRelay` y el mensaje nombra la ruta.
- **Operaciones:**
  - `git`: directorio, argumentos, entorno extra y stdin opcional. Responde stdout, stderr y código de salida. Si el directorio no existe en el contenedor, responde un error de directorio ausente, no `ErrRelay`, y el repo figura como no disponible.
  - `proc.start`, `proc.write`, `proc.read`, `proc.close_stdin`, `proc.wait` (devuelve el resto de stdout, stderr y el código) y `proc.kill`, para `update-ref --stdin`. Mientras un proceso está abierto se pueden enviar otras operaciones, como las de `checkUnderPrepare`.
  - Las operaciones sobre archivos, por su nombre, incluidos `worktree.pin` y `worktree.release`.
- **Ejecución:** sin shell y con `Setpgid`. Una gorutina lee stdin: con EOF, mata los grupos de todos los hijos con SIGKILL y termina. El `--init` del contenedor recoge lo que quede.
- **`HOME`:** el relevo lo crea con `os.MkdirTemp("/tmp", ".yoby-relay-home-*")` (`0700`) y lo pasa a sus hijos. Escribe la identidad del saludo con `git config --file`, más `user.useConfigOnly=true`. Al salir, también con EOF, lo borra, porque en los testscripts el relevo corre en el target.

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
  - `repositories/` y `lanes/` se montan solo si existen, según lo que `commands` observó, en su ruta resuelta.
  - Se rechaza una ruta de workspace bajo `/proc`, `/sys`, `/dev` u `/opt/yoby`. Docker ordena los montajes por profundidad, así que una raíz bajo `/tmp` queda sobre el tmpfs (verificado en la ronda 2).
- **Etiquetas:**
  - `yoby.relay=1`, `yoby.root` (hash de la raíz con sus enlaces resueltos) y `yoby.workspace`.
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
- **Errores:** `ErrRelay` llega hasta `mapLaneError`, que lo traduce a `docker.unavailable` si el daemon no responde, o a `lane.git_container_failed` si no. `lane.git_incompatible` deja de nombrar el Git del target.
  - **Regla:** ningún punto convierte un error que envuelve `ErrRelay` en un estado de repo, un código de lane o un mensaje propio. Se envuelve siempre con `%w`, y se mira `ErrRelay` **antes** de comparar estados (por ejemplo, en `buildPublishError`, antes de `divergedBetweenChecks` o de `matchesExpected`).
  - **`lane apply`:**
    - sin repos integrados, `lane.git_container_failed` con el detalle del resultado;
    - con algún repo integrado, el código de la integración parcial con la causa;
    - en los dos casos, un repo que avanzó y no se pudo verificar figura sin verificar, con la sugerencia de `lane diff`.
  - **`lane close`:** si ya detuvo la sesión o retiró worktrees, conserva su detalle parcial.
  - **Puntos conocidos hoy**, como guía para el implementador y no como lista cerrada:
    - en la observación: `markRepoUnavailableOrFatal`, `observeSingleRepoForListIntegration`, `observeSingleRepoForIntegration`, `observeLaneRepos`, `verifyExpectedMainRepo`, `GitCheckCommitIdentity`, `worktreeCheckoutMissing` y los `workspace.observe_failed` de `lane.go`;
    - en `lane_integrate.go`: `PrecheckError`, `PublishError`, los `return err` de `runGitLaneIntegrateStep`, la causa `nil` de `buildPublishError`, `inspectPostIntegrateState`, y los `errors.New` que reemplazan `idxBeforeErr`/`idxAfterErr` en `checkUnderPrepare` y `checkUnderCASPrepare`;
    - el `pinErr` de `worktree.pin` en `lane open --resume` (`executor.go`), que hoy solo se mira en el *undo*;
    - el `detail != ""` de `UpdateRefCASIfHead` y `VerifyHeadLocked`.
  - **El control es el test de fallo del relevo** (Tests), no esta lista.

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
  - **Qué es local:** una ruta, `file://`, o un texto cuyo primer `:` va después de un `/`. Es la regla de Git, que solo trata como `host:ruta` un `:` anterior a toda `/`.
  - **`file://`:** se interpreta como URL. La autoridad es vacía o `localhost`, sin usuario, consulta ni fragmento: una `?` o una `#` de la ruta van codificadas. Se comprueba la ruta decodificada, y Git recibe un `file://` reconstruido desde esa misma ruta. Cualquier otra forma, incluido un `file://` relativo, es un error de plan.
    - Una `?` o una `#` literales se rechazan en cualquier posición, también al final.
    - El error nunca incluye la URL ni el texto de `net/url`, que la repite: en `yoby init` puede llevar credenciales («URL con credenciales» de `catalogo`).
    - En `create`, `open` y `lane open`, una URL del catálogo con `?` ya la rechaza antes la validación del catálogo, con `catalog.invalid` («URLs de repositorio sin secretos»). `workspace.plan_failed` solo llega a lo que el catálogo admite.
  - **Ruta que no existe:** se resuelve su ancestro más cercano que exista y se le agrega el resto.
  - **`yoby init [url]`:** su origen relativo también se resuelve contra la carpeta actual (`commands/catalog.go`), porque Git ya no corre en ella.
- **La identidad global** se lee con `git config --global --includes --null --get-regexp '^(user|author|committer)\.(name|email)$'` desde `/`, con ese entorno. `--includes` hace falta porque Git no sigue los `include` con `--global`, y la identidad suele vivir en un archivo incluido. Por clave vale la última coincidencia, y el código 1 cuenta como "sin identidad". Un fallo al leerla da `git.check_failed` con el detalle de Git: todavía no hay contenedor.
  - **Límite:** un `includeIf "gitdir:…"` no se puede evaluar desde `/`, así que la identidad que depende de la carpeta del repo no se aplica. La que esté en la config del propio repo sí.

### Clonado privado

- **Anclaje:** desde el descriptor de la raíz, con `openat(O_DIRECTORY|O_NOFOLLOW)` por componente, hasta `workspaces/<id>/`.
- **Plan:**
  1. `PrepareClonesStep` crea `.yoby/clones/` con `0700`, anclado, y borra lo que haya quedado ahí. Va antes de clonar, así que Git nunca sigue un enlace en `.yoby`.
  2. `GitCloneStep` y `GitSwitchBranchStep`, en `.yoby/clones/<nombre>-<aleatorio>`, con el ejecutor del target.
  3. `PublishRepoStep`: `unix.Renameat2(clonesFD, "<nombre>-<aleatorio>", reposFD, "<nombre>", unix.RENAME_NOREPLACE)`, que existe en amd64 y arm64.
- **Si falla:** se borra la carpeta privada y se conserva lo que haya en el destino. Con `EEXIST`, no se toca el destino.
- **Reversión:**
  - Si falla un paso posterior, el *undo* de `PublishRepoStep` retira el repo a `.yoby/retirados/<nombre>-<aleatorio>`, solo si conserva el inodo del clon tomado **antes** del rename, y lo borra ahí. En `open` y `lane open` el contenedor está vivo durante la reversión.
  - `.yoby/retirados/` (`0700`, anclada) está fuera de `.yoby/clones/`: ninguna preparación ni reversión la barre, en esta aplicación ni en las siguientes. Si no se puede abrir o crear, no se retira nada y el repo publicado queda en su sitio.
  - Tras borrar el clon, el mismo *undo* quita `retirados/` con `unlinkat(AT_REMOVEDIR)`, que solo la quita si está vacía. Con algo dentro, el `ENOTEMPTY` la conserva y no es error. Así una reversión limpia no deja rastro, y la de `create` puede retirar `.yoby/`.
  - Si lo retirado no es el clon, se repone sin reemplazar; si no se puede, queda en `.yoby/retirados/` y el error informa la ruta. No hace falta recordar nada en memoria entre aplicaciones.
  - **Alcance de la protección (criterio de revisión).** Sigue el ADR-0021: lo peor que puede lograr el contenedor es lo que ya puede hacer por sí mismo. Una reversión debe garantizar dos cosas: que no actúa fuera de `repositories/<nombre>` (sin seguir enlaces, anclada por descriptores) y que no borra ni reemplaza nada que existiera antes del comando (`RENAME_NOREPLACE`). Lo que el contenedor escriba en `repositories/` durante el comando ya está a su alcance. Que una carrera del contenedor (reemplazar el clon, reutilizar un inodo) haga que yoby borre algo creado ahí por el propio contenedor **no** es un defecto: no le da al contenedor ningún poder nuevo. La comparación de identidad y la zona de retiro son una protección de mejor esfuerzo contra accidentes, no un invariante.
  - La reversión de `create` retira también `.yoby/clones/`.
- **Reserva de `create`:** la carpeta del workspace se crea en exclusiva. Un `EEXIST` da `workspace.dir_exists`, así que dos `create` del mismo ID no comparten `.yoby/clones/`.
- **Rama:** el ejecutor la lee en la carpeta privada, antes de publicar, y la entrega por un observador en el contexto, solo donde hay quien la consuma (`create`). El plan sigue siendo puro.
- **`ObserveForOpen`:** observa `repositories/<nombre>` sin seguir enlaces y anclado al descriptor de `repositories/`. Cualquier entrada cuenta como ocupada.

### Tests

- **Unitarios de `commands`:** las dependencias del comando reciben un abridor de sesiones, y los tests inyectan uno que corre el servidor del relevo en el proceso, sobre tuberías.
- **`cli_test.go`** (`package cli`): `newLaneCmd` recibe sus manejadores, como `newExperienceCmd`, y el test inyecta manejadores falsos para probar los flags, el reinicio entre ejecuciones y el JSON. No se exportan ganchos de `commands`. El relevo en el proceso se prueba en los tests de `commands`.
- **`archtest`:** las aristas de `gitrelay` se registran al crear el paquete (1.2 y 1.4), porque `archtest` falla con cualquier paquete sin registrar.
- **Controles mecánicos**, para no depender de listas de sitios:
  - **Regla de `archtest` sobre el target**, por AST:
    - **Archivos:** `commands/lane*.go`, `commands/workspace_experience.go`, `sys/local/lane_integrate.go` y `sys/local/worktree_steps.go`, donde pasan los pasos de worktrees de `sys/local`.
    - **Lista blanca, no lista negra.** En esos archivos:
      - **Importaciones prohibidas:** `syscall`, `golang.org/x/sys/unix`, `io/ioutil` y `os/exec`.
      - **De `os`:** solo se usan los símbolos que el test enumera, que no reciben rutas: `Getuid`, `Getgid`, `Getpid`, `Getenv`, `LookupEnv`, `UserHomeDir`, `TempDir`, `Stdin`, `Stdout`, `Stderr`, `ErrNotExist`, `ErrExist`, `IsNotExist`, `IsExist`, las constantes `Mode*` y los tipos `File`, `FileInfo` y `FileMode`. Cualquier otro símbolo de `os`, incluido uno que agregue una versión futura de Go, hace fallar el test.
      - **De `path/filepath`:** se prohíben `EvalSymlinks`, `Walk`, `WalkDir` y `Glob`. El resto solo opera sobre texto.
      - **De `io/fs`:** se prohíben `ReadDir`, `ReadFile`, `Stat`, `Lstat`, `ReadLink`, `Sub`, `Glob` y `WalkDir`.
      - **Cómo se identifica el paquete:** por su ruta de importación, no por el nombre local, así que un alias no lo esconde. Se rechazan los *dot imports* (`import . "os"`). No se revisan los `_test.go`.

      En los dos archivos de `sys/local`, toda operación sobre archivos va por el relevo. En `commands`, va por el observador anclado o por el relevo.
    - **Excepción por función**, con los símbolos de `os` y `filepath` necesarios, solo dentro de las funciones que nombra el test:
      - la estructura: la resolución de `repositories/` y `lanes/`, `canonicalLanesDir`, `ownsWorkspaceContainer`, `hasValidLanesMount` y `checkLanesMount`;
      - lo que no es un repo expuesto: `workspaceExperienceDir` y `readWorkspaceExperience` (`.yoby/`, que no se monta) y `checkTargetRootAndPaths` (la raíz).

      Las importaciones prohibidas no tienen excepción.
    - **Lo que sale de esos archivos antes de aplicar la regla:**
      - `checkIdentityKeys`, la comprobación de llaves SSH que hoy repiten `lane.go`, `open.go` y `workspace.go`;
      - `releaseWorkspaceLock`, el `syscall.Flock(…, LOCK_UN)` de `laneOpenAt`, `laneCloseAt` y `laneApplyAt`, junto a `acquireWorkspaceLock` en `commands/open.go`;
      - `fileDevIno`, el `info.Sys().(*syscall.Stat_t)` de `checkLanesMount`, también en `commands/open.go`.

      El observador anclado devuelve el `dev:ino` de lo que observa, así que `verifyExpectedMainRepo` no necesita `syscall`.
  - **Test de fallo del relevo:** un abridor de sesiones de prueba envuelve el relevo en el proceso, cuenta los mensajes que envía el cliente y mata el relevo al recibir el mensaje número k.
    - **Dos cortes por k:** antes de reenviar el mensaje k y después de reenviarlo, sin entregar la respuesta. El segundo es el caso en que el paso ocurrió y yoby no lo sabe, como un `merge` que avanzó la rama.
    - **N estable:** la cantidad de `proc.read` depende de los tiempos, así que N cambia entre ejecuciones. El proxy registra si el corte ocurrió. Una ejecución que terminó antes de llegar a k no cuenta como fallo: se repite, y N es el máximo observado.
    - **N:** todos los mensajes del protocolo hasta que el comando decide su resultado, es decir cada `git`, cada `proc.*`, cada operación sobre archivos y `worktree.pin`.
    - **Limpieza:** `worktree.release` y el cierre de la sesión no entran en N. Un caso aparte mata el relevo durante la limpieza de una ejecución correcta y espera el mismo resultado correcto, sin relevos que queden vivos.
    - **Dos modos.** El barrido completo, con cada k de 1 a N, crea cientos de workspaces con Git real por escenario, y la suite de `commands` llegó a 358 s. Por eso hay dos modos:
      - **Por defecto:** una sola ejecución base, que registra la secuencia de mensajes (operación y, en `git`, el subcomando). Se corta en el k=1, en el último y en el primero de cada tipo de mensaje. Los `proc.read` repetidos no se cortan: su cantidad depende de los tiempos, y cortar uno posterior no prueba nada distinto. Los k se eligen de forma mecánica, a partir de la ejecución base, y no con una lista escrita a mano. Cada k elegido se corta por su tipo y su número de aparición en la base, no por su posición absoluta: la cantidad de `proc.read` varía entre ejecuciones y correría las posiciones siguientes. Si el último mensaje es un `proc.read` repetido, el último elegido es el anterior que no lo sea.
      - **Exhaustivo,** con `YOBY_EXHAUSTIVE=1`: k de 1 a N con N estable, como se describe arriba. Se corre al cerrar un cambio que toque el relevo o los comandos de lanes.
    - **Escenarios,** en los dos modos:
      - `lane list` con lanes abiertas y cerradas;
      - `lane diff`;
      - `lane apply` con uno y con dos repos;
      - `lane apply` con recuperación del *lock*. Antes del primer `merge --ff-only`, el relevo de prueba planta `<repo>/.git/refs/heads/<rama>.lock`, deja correr el `merge` real (que actualiza el índice) y borra el `.lock` antes de responder, como `executor_test.go`. Con k = 0 se comprueba que corrió `UpdateRefCASIfHead`;
      - `lane close` con la sesión activa y dos repos;
      - `lane open` nuevo y `lane open --resume`;
      - `attach --lane`.
    - **Criterio:** con cualquier k en que el corte ocurrió, el comando nunca termina bien.
      - El estado de cada repo que no llegó a integrarse es el mismo que en k = 0. En `lane apply`, `Skipped` es igual al de k = 0 y los repos sin integrar figuran como pendientes. En `lane close`, lo retirado en disco (`git worktree list`) coincide con lo que informa el resultado.
      - El código es `lane.git_container_failed` o `docker.unavailable`, salvo en `lane apply` con al menos un repo ya integrado, que da el código de la integración parcial con la causa en el contenedor.
      - Con cero repos integrados, nunca `lane.publish_failed` ni otro código de `lane apply`.
      - Ningún repo figura `bloqueada`, `desconocida`, cambiado o no disponible por el corte. Un repo que avanzó figura integrado o sin verificar, y `lane close` conserva su detalle parcial.
- **Testscripts:** `fakedocker relevo` (en `e2e_test.go`) agrega un `run` que comprueba los flags y los montajes, y ejecuta `<binario> <subcomando-oculto>` en el target. Con las mismas rutas no hace falta traducir nada. No hay ninguna variable ni flag de producción que evite el contenedor.
- **Integración:** con Docker real, bajo `YOBY_INTEGRATION=1`.

## Riesgos / Trade-offs

- **[Unos 300 ms por comando]** → Un relevo por comando. La TUI (H8) mantendrá uno vivo.
- **[Bug de Docker 29 con imágenes locales retaggeadas (roadmap)]** → Ahora también rompe `lane list`, `diff` y `apply` con `experience.image_missing` después de reconstruir `:dev`. El mensaje indica cómo recuperarla, y el bug sigue pendiente en el roadmap.
- **[Workspaces sin experiencia registrada]** → Usan la imagen de su contenedor. Sin contenedor, las lanes piden `yoby open`. Con la copia local de `main` (Git 2.47.3), fallan con `lane.git_incompatible`.
- **[Rutas del workspace que la imagen restringe]** → Una raíz bajo `/root` puede no ser accesible con el UID del dueño, y una bajo un enlace de la imagen (`/var/run`) no pasa la comprobación del saludo. En los dos casos, el relevo falla con `lane.git_container_failed`, que nombra la ruta, en vez de dar un "no coincide" falso.
- **[Tope de 64 MiB por mensaje]** → Una salida de Git más grande, como un `diff-tree` enorme, hace fallar el comando con `lane.git_container_failed`, en vez de cortarla en silencio.
- **[Binario del relevo en un target remoto]** → Hasta H4, los comandos de lanes siguen rechazando un target remoto con `target.remote_unsupported`. La versión del protocolo en el saludo protege el día en que el relevo venga de `user/bin/`.
- **[El contenedor puede devolver resultados falsos]** → Aceptado: ya puede escribir los repos directamente. El ADR-0021 protege el target, no la integridad de los repos.
- **[Tests que necesitan Docker]** → Los unitarios y los testscripts corren el relevo en el target. Solo la integración usa Docker.

## Plan de migración

No hay datos que migrar. Los workspaces existentes siguen igual. La primera operación de lanes después del cambio exige que la imagen del workspace esté en Docker; si no, el error indica cómo recuperarla. Las carpetas `.yoby/clones/` se crean cuando hacen falta.
