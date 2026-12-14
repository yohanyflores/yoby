# Handoff: git-en-contenedor

## Estado
- **Tarea:** 0.1 · Ronda 7 lista para revisar. La ronda 6 quedó RECHAZADA con un medio (`R6-M1`, la regla de `archtest`) y dos bajos de guía. La regla pasa de lista negra a lista blanca de `os`.
- **Agente y fecha:** Claude Code/Opus 5.5:planificador, 2026-12-14
- **Rama:** `main`. La planificación se commitea por pedido explícito del usuario.

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** pendiente de asignar
- **Revisor:** Antigravity/Gemini 4 Neon (reemplazó a OpenCode/GPT-6.3 Astra).

## Próximo paso
Revisor: ronda 7 de la tarea 0.1, con el mismo criterio. Si no hay altos ni medios de diseño, APROBADO, y el próximo paso es "implementador: tarea 1.1".

## Hallazgos
### 0.1 · Rondas 1–5 (compactadas)
- **Rondas 1–3 (2026-12-13/14, RECHAZADO):** cerraron diseño del relevo, `proc.*`, `HOME` con `MkdirTemp`, entorno limpio del Git del target, clonado privado, 8 deltas MODIFIED y frontera ADR ↔ diseño.
- **Ronda 4 (2026-12-14, RECHAZADO):** cerraron `R3-A2` y `R3-B1..B3`; en `6568f5f` se reemplazaron listas por dos controles mecánicos (`archtest` y test de fallo del relevo).
- **Ronda 5 (2026-12-14, RECHAZADO):** cerraron `R4-A1`, `R4-A2`, `R4-B1` y `R4-B2` (verificados en Docker real: `EBUSY` en puntos de montaje, raíz enlazada y `dev:ino` idéntico); quedaron `R5-M1`, `R5-M2`, `R5-B1` y `R5-B2`, atendidos en `963dd60`.

### 0.1 · Ronda 6: RECHAZADO (Antigravity/Gemini 4 Neon, 2026-12-14)
- **Dictamen:** RECHAZADO (0 altos, 1 medio de diseño en la regla de `archtest`; 2 bajos como guía para el implementador).
- **Estado de `R5-*`:**
  - `R5-M1` → **cerrado en parte**: se permitieron `workspaceExperienceDir`, `readWorkspaceExperience` y `checkTargetRootAndPaths`, se extrajeron llaves SSH y se ampliaron mutaciones de `os` y `Glob`, pero vetar `import "syscall"` choca con `checkLanesMount` y `syscall.Flock` en 3 archivos cubiertos, y quedan `io/ioutil` y `os/exec` en `sys/local` (`R6-M1`).
  - `R5-M2` → **cerrado**: `N` (incluidos `proc.*` y `worktree.pin`), la exclusión de `worktree.release`/cierre con caso aparte, los 8 escenarios (`open --resume`, `apply` con recuperación de *lock*, `attach --lane`, `list` y `close`) y el criterio "nunca termina bien con cualquier k" detectan los 3 casos de R4 y no toleran ningún corte indebido.
  - `R5-B1` → **cerrado**: `design.md:73-75` incorpora ancestro resuelto ante carpeta ausente, nueva resolución en `lane open` y ruta cruda para `observeWorkspaceContainers`, `PlanOpen` e `IsStale`.
  - `R5-B2` → **cerrado**: `design.md:76` mantiene el rechazo de `lanes/` enlazado en `CheckWorkspacePaths` (`internal/workspace/open.go:95-121`).
- **Hallazgos nuevos:**
  - **Alta:** ninguno.
  - **Media:**
    - `R6-M1` *(diseño — regla contradictoria y brecha de cobertura en `archtest`)* · `openspec/changes/git-en-contenedor/design.md:208-218`, `tasks.md:139`: (1) prohibir `import "syscall"` a nivel de archivo contradice 3 usos legítimos fuera de repos expuestos en los archivos cubiertos: `checkLanesMount` en `internal/commands/workspace_experience.go:11,178` (`info.Sys().(*syscall.Stat_t)`, función explícitamente conservada en `design.md:31` y permitida en `design.md:216`) y el cierre de candado `syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)` en `internal/commands/lane.go:12,775,1518` (`laneOpenAt`, `laneCloseAt`) e `internal/commands/lane_integration.go:10,315` (`laneApplyAt`), pareado con `acquireWorkspaceLock` (`commands/open.go:998`); (2) la regla no detecta `io/ioutil` (`ReadFile`, `ReadDir`, `WriteFile`, `TempDir`, `TempFile`, que compila y pasa `go vet`) ni `os/exec` en `sys/local/{lane_integrate,worktree_steps}.go` (permitido por `archtest_test.go:153` bajo `internal/sys/*`), y la lista mínima de `os` omite las funciones por ruta de Go 1.27 (`OpenRoot`, `OpenInRoot`, `MkdirTemp`, `Chdir`, `Chtimes`, `CopyFS`). **Corrección:** extraer `releaseWorkspaceLock` y `fileDevIno` fuera de `lane*.go` y `workspace_experience.go` (en `commands/open.go`, que ya importa `syscall` en `open.go:957,998`, igual que el helper de llaves SSH en `design.md:218` y `tasks.md:139`); prohibir importar `io/ioutil` y (en los dos archivos de `sys/local`) `os/exec`; y añadir `OpenRoot`, `OpenInRoot`, `MkdirTemp`, `Chdir`, `Chtimes` y `CopyFS` a la lista mínima de `os` (o usar lista blanca de símbolos de `os` sin ruta).
  - **Baja:**
    - `R6-B1` *(guía implementador)* · `design.md:226`, `internal/sys/local/lane_integrate.go:698-714`: en el escenario de recuperación de *lock* de `lane_relayfault_test.go`, el relevo de prueba debe plantar `<repoDir>/.git/refs/heads/<rama>.lock`, ejecutar el `git merge --ff-only` real (para que actualice `.git/index` a `s.TreeOID`) y borrar el `.lock` antes de devolver el error, como en `internal/sys/local/executor_test.go:2865-2870` (un stderr sintético sin ejecutar `merge` deja `post.indexTree != s.TreeOID` y nunca entra a `canRecoverLock`); afirmar en `k=0` que `UpdateRefCASIfHead` se ejecutó.
    - `R6-B2` *(guía implementador)* · `design.md:80-81`, `internal/commands/lane_integration.go:484,502`: que el observador anclado de `internal/workspace` devuelva directamente las identidades `dev:ino` (`RepoID`/`GitDirID`) para retirar `info.Sys().(*syscall.Stat_t)` de `verifyExpectedMainRepo` en `commands/lane_integration.go`.
- **Resolución en la ronda 7:**
  - **R6-M1** → La regla de `archtest` pasa a **lista blanca** de símbolos de `os`, así que una función nueva de Go 1.27 o posterior falla sola. Prohíbe importar `syscall`, `unix`, `io/ioutil` y `os/exec`, sin excepción, y las lecturas de `io/fs`. `checkIdentityKeys`, `releaseWorkspaceLock` y `fileDevIno` salen a `commands/open.go` o a un archivo propio.
  - **R6-B1** → El diseño describe cómo inducir el *lock*: `.lock` plantado, `merge` real y `.lock` borrado, comprobando con k = 0 que corrió `UpdateRefCASIfHead`.
  - **R6-B2** → El observador anclado devuelve `dev:ino`.
- **Verificado bien:**
  - Salvo los 3 `syscall` de `R6-M1`, ningún otro uso legítimo en `commands/lane*.go`, `commands/workspace_experience.go`, `sys/local/lane_integrate.go` ni los pasos de worktrees de `sys/local/executor.go` choca con 3.4 (`os.UserHomeDir`, `os.Getuid` y `os.TempDir` no reciben ruta).
  - El test de fallo del relevo (2.3) detecta `buildPublishError`/`inspectPostIntegrateState`, `idxBeforeErr`/`idxAfterErr` y `pinErr` en `lane open --resume` (`workspace/lane.go:309`, `executor.go:545-562`), y ningún mensaje `1..N` (incluidos `proc.close_stdin` y `proc.wait` en `sys/git/integrate.go:593-605,738-764`) debe tolerar un corte; `worktree.release` en `defer state.release` (`executor.go:232-236`) y el cierre son la única limpieza post-decisión.
  - `git show --stat 963dd60` confirma que lo cerrado en R3–R5 (`ADR-0021`, propuesta y las 3 deltas) sigue intacto; los 8 `MODIFIED Requirements` coinciden con `openspec/specs/`.
  - `mise exec -- openspec validate git-en-contenedor --strict` y `go test ./...` (Go 1.27.4) en verde; todas las rutas `Tests:` de `tasks.md` son válidas.

### Antecedentes (spike 2026-12-13, compactado)
- Relevo por stdin ~310 ms (~460 ms con 112 llamadas; arranque ~350 ms) frente a `docker exec` (~80 ms c/u) y `docker run --rm` (5–9 s).
- Con `runGitSafe` en target se ejecutaron *clean*, *smudge*, `filter.<n>.process` y *merge driver*; en contenedor desechable nada corre en target. `commit-tree` no dispara `gpg.program`. Copia local `main` (Git 2.47.3) pendiente fuera de H9.

## Decisiones menores
- Clonado privado en `.yoby/clones/` (target, con red y agente, ADR-0008); identidad por `.gitconfig` en tmpfs (`git config --file`), no `GIT_AUTHOR_*`.
- Montajes en las mismas rutas del target; `HOME` del relevo por `MkdirTemp` en `/tmp`; `update-ref --stdin` vía `proc.*` del relevo.
- Salvo `lane open`, las lanes no descargan ni usan la experiencia actual de yoby; operaciones sobre archivos expuestos como funciones Go con nombre.
- Se conservan `GIT_CONFIG_GLOBAL`, `GIT_CONFIG_SYSTEM`, `GIT_CONFIG_NOSYSTEM` y `GIT_TEMPLATE_DIR` (R3); origen local relativo contra `cwd` (R3).
- Testscripts con `docker` falso en `PATH` aislado, sin vía de escape en producción; ADR-0021 `Propuesto` hasta 6.1, ADR-0017 `Reemplazado en parte`.

## Descartado
- Lista permitida + pausa de Compose (incompleta); `docker exec` al workspace (no sirve apagado ni es confiable) o por llamada (lento); montar en `/workspace/...` con traducción de rutas (rompe operandos y worktrees externos); clonar en contenedor desechable (sin red ni agente).

## Preguntas para el usuario
- ¿Qué agente hace de implementador?
