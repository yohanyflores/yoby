# Handoff: git-en-contenedor

## Estado
- **Tarea:** Bloque 1 (1.1–1.4) — **APROBADO** tras las correcciones (re-revisión de Claude Code/Opus 5.5, 2026-12-16). Quedan dos bajos de guía para el bloque 2 (`B1-B9`, `B1-B10`).
- **Agente y fecha:** Claude Code/Opus 5.5:revisor, 2026-12-16
- **Rama:** `main`, sin commitear; el usuario commitea el bloque 1. No publicar ni instalar desde `main` hasta cerrar 2.3 (`B1-M6`).

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** Antigravity/Gemini 4 Neon (asignado por el usuario el 2026-12-15)
- **Revisor:** de la planificación (0.1), Antigravity/Gemini 4 Neon, que reemplazó a OpenCode/GPT-6.3 Astra. De las tareas de implementación, Claude Code/Opus 5.5 o Codex, según el usuario elija en cada tarea; nunca el implementador.

## Próximo paso
implementador: bloque 2 (2.1–2.3), empezando por `B1-B9`.

## Hallazgos
### Bloque 1 · Re-revisión (Claude Code/Opus 5.5, 2026-12-16): APROBADO
- Cerrados, cada uno con su test: `B1-A1`, `B1-A2`, `B1-M1`…`B1-M5`, `B1-M7` y `B1-B1`…`B1-B4`, `B1-B6`…`B1-B8`. `B1-M6` y `B1-B5` siguen en 2.3, como estaba previsto.
- Suite completa y `-race` en `gitrelay`, `docker`, `local` y `git` en verde fuera del sandbox. Dentro del sandbox solo fallan los sockets de `ssh-agent` y el candado en `/tmp`, que no son de este cambio.
- **Bajos nuevos (guía para el bloque 2):**
  - `B1-B9` · `gitrelay/server.go:202-207`: la respuesta demasiado grande sale como `ErrorKindOpError`, que el cliente convierte en un error sin `ErrRelay`. Debe ser `ErrorKindProtocol`, que conserva la sesión y da `ErrRelay`. Es un cambio de una línea, más la aserción `errors.Is(err, git.ErrRelay)` en el test de `B1-M2`.
  - `B1-B10` · `gitrelay/server.go:237`: `HOME` con `os.MkdirTemp("", …)` usa el `TMPDIR` que traiga la imagen (su `ENV`). Con la raíz de solo lectura, eso solo puede fallar en el saludo, sin riesgo. Para cumplir el diseño (`/tmp` en tmpfs), el relevo puede fijar `-e TMPDIR=/tmp` en `RelayRunArgs`.

### Bloque 1 · Revisión (Claude Code/Opus 5.5, 2026-12-16): RECHAZADO → corregido (2026-12-16)
Suite completa en verde fuera del sandbox; dentro fallan los tests que crean en `/tmp` fijo (`B1-B1`). `go vet`, `gofmt` y `archtest` limpios.
- **Altos:**
  - `B1-A1` · `gitrelay/protocol.go:73-76,93-94`: `Dir`, `Args`, `Stdout` y `Stderr` viajan como `string` de JSON, que cambia los bytes no UTF-8 por U+FFFD. Un nombre de archivo Latin-1 se corrompe en `ls-files -z` → `update-index --index-info` (`git.go:206,273`), `worktree list -z`, `diff`/`merge-tree -z` y en los argumentos. Corrección: `[]byte` en esos campos, y un test con `\xe9` que haga ese ciclo por el relevo.
    - **Estado:** Corregido (`protocol.go`, `client.go`, `server.go`, `repofiles.go`: `Dir`/`Stdout`/`Stderr` como `[]byte` y `Args` como `[][]byte`). Test: `TestNonUTF8BytesRoundTripThroughRelay` en `internal/sys/gitrelay/relay_test.go`.
  - `B1-A2` · `docker/relay.go:338-357`: `StartRelay` usa `exec.CommandContext(ctx)` sin `Setsid`. Al cancelar el comando (Ctrl-C), muere el relevo, también a mitad de lo que corre con `WithoutCancel` (`lane_integrate.go:535`, `worktree_steps.go:45,60`), y el SIGINT de la terminal llega al cliente de Docker, que lo reenvía al contenedor. Corrección: `exec.Command` con `Setsid` (o `--sig-proxy=false`); la vida del relevo termina solo con `Close` (EOF) o `Kill`. Un test que cancela `ctx` y después opera con `WithoutCancel`.
    - **Estado:** Corregido (`docker/relay.go`: `exec.Command` con `SysProcAttr{Setsid: true}`, sin atar el hijo a `ctx`). Tests: `TestStartRelaySurvivesContextCancelAndStopRemovesStuckContainer/B1-A2:...` en `internal/sys/docker/docker_test.go` y `TestOpenGitRelaySessionSurvivesCancelWithWithoutCancel` en `internal/sys/local/relay_test.go`.
- **Medios:**
  - `B1-M1` · `gitrelay/server.go:696-703`, `client.go:253`: las operaciones sobre archivos devuelven `op_error`, y el cliente lo convierte en `errors.New`. Se pierden `ErrRelay` (p. ej. de `serverLocalRunner.Run`, `repofiles.go:227`) y `ExitError`. Corrección: mapear `ErrRelay` a `ErrorKindProtocol` y transportar `ExitError` con su código; agregar un test.
    - **Estado:** Corregido (`gitrelay/protocol.go`, `server.go`, `client.go`: `git.ErrRelay` → `ErrorKindProtocol`, `*git.ExitError` → `ErrorKindExit` con código/detalle y `remoteWrappedError`). Test: `TestFileOpErrorPreservesRelayAndExitError` en `internal/sys/gitrelay/relay_test.go`.
  - `B1-M2` · `gitrelay/server.go:186-188`: una respuesta de más de 64 MiB cierra toda la sesión, incluido un `update-ref --stdin` abierto. Con JSON, `\u0000` multiplica por 6 la salida `-z`. Corrección: comprobar el tamaño antes de escribir y responder un error de la operación sin cerrar la sesión (con `B1-A1` la inflación baja a 4/3).
    - **Estado:** Corregido (`gitrelay/server.go`: `writeResponseFrame` comprueba `len(payload) > MaxFrameSize` antes de escribir y responde `ErrorKindOpError` sin cerrar la sesión). Test: `TestOversizedResponseReturnsOpErrorAndKeepsSessionAlive` en `internal/sys/gitrelay/relay_test.go`.
  - `B1-M3` · `relay_test.go:330-393`: "EOF con un hijo ocupado" no cubre un `git` bloqueado en el bucle principal. Corrección: `client.Run` con un `sleep` en una gorutina, cerrar stdin y comprobar que el hijo muere y que `Serve` vuelve.
    - **Estado:** Corregido. Test: `TestEOFKillsBusyChildProcessGroup/git_bloqueado_en_el_bucle_principal_muere_con_EOF` en `internal/sys/gitrelay/relay_test.go`.
  - `B1-M4` · `relay_test.go:143-175`: el tope de 64 MiB solo se prueba al leer. Corrección: `writeRawFrame` con `MaxFrameSize+1` devuelve `ErrFrameTooLarge`, y un `Run` con stdin demasiado grande devuelve `ErrRelay`.
    - **Estado:** Corregido (`client.go` preserva `%w` de `ErrFrameTooLarge`/`git.ErrRelay`). Test: `TestOversizedFrameRejected` en `internal/sys/gitrelay/relay_test.go`.
  - `B1-M5` · `docker/relay.go:397-413`: si vence el plazo, `Stop` mata solo el cliente `docker`. Un relevo que no termina deja su contenedor vivo, y la limpieza no lo quita porque el PID sigue vivo. Corrección: después de `Kill`, `RemoveRelayContainer(WithoutCancel(ctx), nombre)` con plazo.
    - **Estado:** Corregido (`docker/relay.go`: tras `Kill` en `Stop`, llama `RemoveRelayContainer(WithoutCancel(startCtx), containerName)` con `relayForceRemoveTimeout`). Test: `TestStartRelaySurvivesContextCancelAndStopRemovesStuckContainer/B1-M5:...` en `internal/sys/docker/docker_test.go`.
  - `B1-M6` · `sys/local/git.go:27-37`, `lane_integrate.go:398`, `worktree_steps.go:14,98`, `executor_test.go:3427-3467`: se quitó el gitdir anclado y el puente corre Git en el target por ruta, así que un `.git` cambiado por un enlace a otro repo vuelve a escribir fuera, hasta 2.3. Es transitorio. El planificador agregó a 2.3 quitar el puente y el `RepoFileRunner` del target, y recuperar la aserción de `R3-A2` con el relevo. Hasta entonces, no publicar ni instalar desde `main`.
    - **Estado:** Diferido a 2.3 (transitorio por diseño; se retira el puente y `RepoFileRunner` del target al abrir la sesión real en 2.3).
  - `B1-M7` · `commands/lane.go:451,471,479,1288,1299,1307,1364,1375,1383`: un repo declarado cuyo `repositories/<repo>` o `.git` es un enlace hace fallar `lane open`, `list`, `close` y `attach` enteros con `workspace.symlink`, un código que la especificación no define para repos. Para el mismo caso, `diff` y `apply` dan `lane.repo_unavailable` por repo. Decisión del planificador: tratarlo en todos los comandos como repo no disponible, igual que un repo ausente (en `list`, lane incompleta; en `open`, el código de repo no disponible). Sin cambio de especificación.
    - **Estado:** Corregido (`commands/lane.go`: `observeMainRepoAvailable` trata repos o `.git` enlazados igual que ausentes, sin emitir `workspace.symlink`). Test: `TestLaneSymlinkRootAndAnchoredObservation/B1-M7:...` (subtests por `open`, `list`, `close`, `attach --lane`, `diff` y `apply` para enlace en repo y en `.git`) en `internal/commands/lane_test.go`.
- **Bajos (guía):**
  - `B1-B1` · `sys/git/repofiles.go:1126` (y `gitrelay/server.go:214` en los tests): `/tmp` fijo. Usar `os.MkdirTemp("", …)`, que en el relevo cae en `/tmp`, o una raíz temporal configurable en los tests.
    - **Estado:** Corregido (`os.MkdirTemp("", …)` en ambos archivos; verificado con `TMPDIR` propio y `TestIdentitySpecialCharsLocalPrecedenceAndHomeCleanup` en `internal/sys/gitrelay/relay_test.go`).
  - `B1-B2` · `repofiles.go:466-497`: `PinWorktreeIdentityLocal` vuelve a abrir el `.git` por ruta. Usar `openat(dirFD, ".git", O_NOFOLLOW)` y comparar con `gitSt`.
    - **Estado:** Corregido (`resolveWorktreeAdminDirFromFD` usa `openat(dirFD, ".git", O_RDONLY|O_NOFOLLOW)` y compara `dev`/`ino` con `gitSt`). Test: `TestResolveWorktreeAdminDirConfinement` en `internal/sys/git/repofiles_test.go`.
  - `B1-B3` · `repofiles.go:335-357`: el confinamiento acepta más de un componente bajo `worktrees/`, a diferencia de `:956`. Exigir uno solo.
    - **Estado:** Corregido (`isDirectChildPath` exige exactamente un componente bajo `.git/worktrees/`). Test: `TestResolveWorktreeAdminDirConfinement/B1-B3:...` en `internal/sys/git/repofiles_test.go`.
  - `B1-B4` · `repofiles_test.go`: faltan `.git/worktrees` como enlace intermedio y el `.git` del repo como enlace al fijar.
    - **Estado:** Corregido. Tests: `TestResolveWorktreeAdminDirConfinement/B1-B4:...` (dos subtests) en `internal/sys/git/repofiles_test.go`.
  - `B1-B5` · `commands/lane.go:1676-1680`: `ErrRelay` termina como `lane.close_failed`. Se corrige en 2.3 con la regla de `ErrRelay`.
    - **Estado:** Diferido a 2.3 (regla de `ErrRelay` en `commands`).
  - `B1-B6` · `docker/relay.go:425`: `docker run` antepone `docker: ` a sus errores, y `looksLikeDaemonError` no lo reconoce (plausible). Si la consulta al daemon vence, queda `ErrRelay` en vez de `docker.unavailable`. Quitar el prefijo y usar el formato real en el test.
    - **Estado:** Corregido (`docker/docker.go`: `looksLikeDaemonError` quita el prefijo `docker: `). Tests: `TestStartRelaySurvivesContextCancelAndStopRemovesStuckContainer/B1-B6:...` en `internal/sys/docker/docker_test.go` y `TestGitRelayErrorClassification` en `internal/sys/local/relay_test.go`.
  - `B1-B7` · `local/relay.go:244-254`: comprobar que `RepositoriesDir` y `LanesDir` son `WorkspaceDir/repositories` y `WorkspaceDir/lanes`.
    - **Estado:** Corregido (`local/relay.go`: exige coincidencia exacta con `WorkspaceDir/repositories` y `WorkspaceDir/lanes`). Test: `TestOpenGitRelaySessionAndServeGitRelay` en `internal/sys/local/relay_test.go`.
  - `B1-B8` · `gitrelay/server.go:200-211`: exigir rutas absolutas en el saludo. `server.go:318-320`: el `ExtraEnv` de un mensaje no debe pisar `HOME`, `XDG_CONFIG_HOME`, `PATH` ni `GIT_CONFIG_NOSYSTEM`.
    - **Estado:** Corregido (`gitrelay/server.go`: `filepath.IsAbs` en `handleHello` y `protectedChildEnvKeys` en `childEnv`). Test: `TestHelloRejectsRelativeMountPathAndProtectsChildEnv` en `internal/sys/gitrelay/relay_test.go`.
- **Verificado bien:**
  - 1.1: el entorno del target coincide con la lista del diseño; hay permiso explícito y error sin ejecutor.
  - 1.2: marco, saludo, `HOME` `0700`, `Setpgid`, EOF que mata los grupos y los 12 tests (salvo `B1-M3`), sin carreras con `-race`.
  - 1.3:
    - todo lo de "Qué se mueve" está como operaciones con nombre;
    - no quedan `openAnchoredRepo`, `/proc/self/fd` ni `canonical*Path`;
    - el observador devuelve `dev:ino`;
    - `sys/local` no importa `workspace`;
    - se conservan la revalidación, la publicación, el *lock* y las operaciones en curso de L2.
  - 1.4: los flags y su orden; `--mount` con `csv` (probado con comas, comillas y `=`); etiquetas y `pid_start`; limpieza por raíz, workspace, PID y espacio de PID; clasificación de Docker.

### Bloque 1 · Hallazgos del implementador (2026-12-15)
- **1.1 · B1/B2/B3 (autorizados por el usuario):** `init-falla-commit.txtar` migrado a `GIT_CONFIG_GLOBAL`; `signal_test.go` adelantado a `ssh` falso en `PATH` desde 4.1; llamadores del target en `sys/local` usan `git.AllowTargetExecution`, y caminos de lanes mantienen puente temporal `ensureLaneGitRunner` en `sys/local/git.go` hasta 2.3.
- **1.1 · `ExitError` con receptor de puntero:** `go vet` rechaza `%w` con `*ExitError` si `Error()` usa receptor de valor (`defeats errors.Is`). Usar `func (e *ExitError) Error() string`. → `internal/sys/git/runner_test.go`
- **1.2 · Entorno del servidor de relevo:** `gitrelay/server.go` limpia `GIT_*` y `EMAIL` del host y fija `HOME`/`XDG_CONFIG_HOME` en el tmpfs del relevo para evitar que `GIT_CONFIG_GLOBAL` del host pise la identidad del saludo en pruebas en el proceso. → `internal/sys/gitrelay/relay_test.go`
- **1.3 · `WriteIndexTree` vs `git write-tree`:** `git write-tree` directo reescribe la extensión *cache-tree* de `.git/index`; `WriteIndexTree` sobre copia en `/tmp` conserva intacto `.git/index` y su SHA-256 (`ReadIndexHash`). → `internal/sys/git/repofiles_test.go`
- **1.4 · Listado de relevos huérfanos en una sola llamada `docker ps`:** `ListRelayContainers` usa `docker ps -a --no-trunc --format` con `{{.Label "…"}}` separados por tabulador en vez de `ps` + `inspect`, evitando la carrera con `--rm` y alineado con `fakedocker relevo` (4.1). → `internal/sys/docker/docker_test.go`, `internal/sys/local/relay_test.go`

### 0.1 · Planificación aprobada (Rondas 1–7, compactadas)
- **Rondas 1–6 (2026-12-13/14):** cerraron relevo, `proc.*`, `HOME` con `MkdirTemp`, entorno limpio, clonado privado, 8 deltas `MODIFIED`, identidad del checkout en el relevo, `archtest` con lista blanca de `os` sin `syscall`/`unix`/`io/ioutil`/`os/exec` y test de fallo del relevo (`6fa3555`).
- **Ronda 7 (2026-12-15, APROBADO, `605ecb2`):** 0 altos, 0 medios; incorporados `R7-B1` (`os.TempDir` y `Mode*`) y `R7-B2` (`fs.Lstat`, `fs.ReadLink`, alias y sin *dot imports*) a `design.md`. `openspec validate --strict` y `go test ./...` en verde.

### Antecedentes (spike 2026-12-13, compactado)
- Relevo por stdin ~310 ms (~460 ms con 112 llamadas; arranque ~350 ms) frente a `docker exec` (~80 ms c/u) y `docker run --rm` (5–9 s).
- Con `runGitSafe` en target se ejecutaron *clean*, *smudge*, `filter.<n>.process` y *merge driver*; en contenedor desechable nada corre en target. `commit-tree` no dispara `gpg.program`. Copia local `main` (Git 2.47.3) pendiente fuera de H9.

## Decisiones menores
- Clonado privado en `.yoby/clones/` (target, con red y agente, ADR-0008); identidad por `.gitconfig` en tmpfs (`git config --file`), no `GIT_AUTHOR_*`.
- Montajes en las mismas rutas del target; `HOME` del relevo por `MkdirTemp` en `/tmp`; `update-ref --stdin` vía `proc.*` del relevo.
- Salvo `lane open`, las lanes no descargan ni usan la experiencia actual de yoby; operaciones sobre archivos expuestos como funciones Go con nombre.
- Se conservan `GIT_CONFIG_GLOBAL`, `GIT_CONFIG_SYSTEM`, `GIT_CONFIG_NOSYSTEM` y `GIT_TEMPLATE_DIR` (R3); origen local relativo contra `cwd` (R3).
- Testscripts con `docker` falso en `PATH` aislado, sin vía de escape en producción; ADR-0021 `Propuesto` hasta 6.1, ADR-0017 `Reemplazado en parte`.
- Autorizado por el usuario (2026-12-15) para mantener `go test ./...` en verde en 1.1: migrar `init-falla-commit.txtar` a `GIT_CONFIG_GLOBAL`, adelantar `signal_test.go` (falso `ssh` en `PATH`) desde 4.1, otorgar `git.AllowTargetExecution` en `sys/local` y mantener el puente temporal `ensureLaneGitRunner` en `sys/local/git.go` hasta 2.3.
- `Runner` (`Run` + `StartProc`/`Proc`) y `AllowTargetExecution` como única función de permiso del target — permite que `UpdateRefCASIfHead`/`VerifyHeadLocked` pasen por el ejecutor sin duplicar `os/exec` y deja un único símbolo que vigilar en `archtest` (3.4). `CheckIdentity` usa `dir = ""` (`cmd.Dir = "/"`).
- Subcomando oculto del relevo fijado como `__git-relay` (`docker.RelayHiddenSubcommand` / `local.GitRelayHiddenSubcommand`), a registrar en `internal/cli` en 4.1. `commands` resuelve rutas estructurales (`resolveWorkspaceStructurePaths`) y pasa las resueltas a `PlanLane*` manteniendo `lc.wsDir` crudo en `observeWorkspaceContainers`, `PlanOpen` e `IsStale`.

## Descartado
- Lista permitida + pausa de Compose (incompleta); `docker exec` al workspace (no sirve apagado ni es confiable) o por llamada (lento); montar en `/workspace/...` con traducción de rutas (rompe operandos y worktrees externos); clonar en contenedor desechable (sin red ni agente).

## Preguntas para el usuario
- Ninguna abierta.
