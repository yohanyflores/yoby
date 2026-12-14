# Handoff: git-en-contenedor

## Estado
- **Tarea:** 0.1 · Ronda 6 lista para revisar. La ronda 5 quedó RECHAZADA sin altos (2 medios en la definición de los dos controles y 2 bajos de guía), y el planificador precisó los controles.
- **Agente y fecha:** Claude Code/Opus 5.5:planificador, 2026-12-14
- **Rama:** `main`. La planificación se commitea por pedido explícito del usuario.

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** pendiente de asignar
- **Revisor:** Antigravity/Gemini 4 Neon (reemplazó a OpenCode/GPT-6.3 Astra).

## Próximo paso
Revisor: ronda 6 de la tarea 0.1, con el mismo criterio de aprobación. Si no hay altos ni medios de diseño, APROBADO, y el próximo paso es "implementador: tarea 1.1".

## Hallazgos
### 0.1 · Rondas 1–4 (compactadas)
- **Rondas 1–3 (2026-12-13/14, RECHAZADO):** cerraron diseño del relevo, `proc.*`, `HOME` con `MkdirTemp`, entorno limpio del Git del target, clonado privado, 8 deltas MODIFIED y frontera ADR ↔ diseño; quedaron `R3-A1`, `R3-A2`, `R3-M1` y `R3-B1..B3`.
- **Ronda 4 (2026-12-14, RECHAZADO):** cerraron `R3-A2` y `R3-B1..B3`; quedaron `R4-A1`, `R4-A2`, `R4-M1`, `R4-M2`, `R4-B1` y `R4-B2`, atendidos en `6568f5f` (reemplazando listas por dos controles mecánicos).

### 0.1 · Ronda 5: RECHAZADO (Antigravity/Gemini 4 Neon, 2026-12-14)
- **Dictamen:** RECHAZADO (0 altos, 2 medios de diseño en los dos controles mecánicos; 2 bajos como guía para el implementador).
- **Estado de `R4-*`:**
  - `R4-A1` → **cerrado**: el grafo cierra sin `sys/local` → `internal/workspace`; `verifyRepoCheckoutIdentity` completa (con `statCheckoutPair` por `openat`+`fstat`) corre en el relevo conservando la revalidación post-operación (`dev:ino` idéntico verificado en Docker).
  - `R4-A2` → **cerrado**: la regla de `docs/adr/0021-git-del-workspace-en-un-contenedor-desechable.md:32` es segura (verificado en Docker: `mv`/`rmdir`/`rm -rf` sobre `/workspace/lanes` y `/workspace/repositories` dan `EBUSY` y ni la raíz ni el workspace se montan); raíz enlazada y contenedor pre-H9/ruta cruda funcionan; un `lanes/` enlazado ya lo rechaza `CheckWorkspacePaths` (`workspace.symlink`).
  - `R4-M1` → **cerrado en parte**: `WorktreeDir` al relevo y `checkLanesMount` como estructura cierran, pero la regla AST de `archtest` tiene contradicción y brecha de cobertura (`R5-M1`).
  - `R4-M2` → **cerrado en parte**: la regla de `ErrRelay` es coherente, pero el test de fallo del relevo no ejerce 2 de los 3 casos de R4-M2 ni `attach --lane` y deja ambiguo `N`/`k` (`R5-M2`).
  - `R4-B1` → **cerrado**: `yoby init [url]` en `design.md:181` y `tasks.md:122,126` coincide con `internal/cli/catalog.go:11`.
  - `R4-B2` → **cerrado**: `specs/lanes/spec.md:99` incluye "Docker, imagen o contenedor de Git".
- **Hallazgos nuevos:**
  - **Alta:** ninguno.
  - **Media:**
    - `R5-M1` *(diseño — regla contradictoria y brecha de cobertura en `archtest`)* · `openspec/changes/git-en-contenedor/design.md:204`, `tasks.md:139`: (1) la regla AST en `commands/lane*.go` y `commands/workspace_experience.go` solo permite 5 funciones, pero en esos archivos existen 4 usos legítimos fuera de repos expuestos que harían fallar 3.4: `workspaceExperienceDir` (`commands/workspace_experience.go:25,30,34,38`), `readWorkspaceExperience` (`commands/workspace_experience.go:58,68`), `checkTargetRootAndPaths` (`commands/lane.go:286`) y `os.Stat(k)` de llaves SSH dentro de `laneOpenAt` (`commands/lane.go:746`; no se debe permitir `laneOpenAt` entero); (2) la lista prohibida omite `os.Readlink`, `os.DirFS`, `syscall.Open*`/`Stat`/`Lstat` (y `unix.*`) y mutaciones por ruta (`os.Rename`, `os.Remove*`, `os.Mkdir*`, `os.WriteFile`, `os.Create*`, `syscall.Rmdir`, `syscall.Unlink`), usados hoy en `sys/local/executor.go:742-1202` y `sys/local/lane_integrate.go:218-255`. **Corrección:** añadir `workspaceExperienceDir`, `readWorkspaceExperience` y `checkTargetRootAndPaths` a la lista permitida; extraer el chequeo de llaves SSH (`lane.go:746`, duplicado en `open.go:296` y `workspace.go:179`) a un helper fuera de `lane*.go`; y ampliar las llamadas prohibidas con `os.Readlink`, `os.DirFS`, `syscall.Open*`/`Stat`/`Lstat` (y mutaciones por ruta en `sys/local/{lane_integrate,worktree_steps}.go`).
    - `R5-M2` *(diseño — control del test de fallo no cubre 2 casos de R4-M2 ni `attach --lane`, y ambigüedad de `N`/`k`)* · `openspec/changes/git-en-contenedor/design.md:205-208`, `tasks.md:101`: (1) sin `lane open --resume`, `WriteLaneBase` (`sys/local/executor.go:558`) enmascara el `pinErr` tragado de `executor.go:545-555` en el último repo; (2) un `lane apply` limpio nunca entra a recuperación de lock (`canRecoverLock` → `UpdateRefCASIfHead` y `checkUnderCASPrepare`, `sys/local/lane_integrate.go:696-758`, `sys/git/integrate.go:545,601`), así que no detecta sus fugas de `ErrRelay`; (3) falta `attach --lane` (`commands/lane.go:1166-1278`), que abre sesión del relevo (`design.md:146`); (4) falta fijar que `N` cuenta todas las operaciones del protocolo (`git`, cada `proc.*` y cada op de archivo), aclarar qué ocurre con `worktree.release` en `defer state.release` (`executor.go:232-236`: si se mata en limpieza tras éxito, `defer` lo ignora y devuelve éxito rompiendo el test), y precisar que `lane.publish_failed` solo aplica como integración parcial cuando `len(applied) > 0` (con 0, `specs/lanes/spec.md:33-35` exige `lane.git_container_failed`). **Corrección:** sumar `lane open --resume`, `lane apply` con recuperación de lock y `attach --lane` (con `lane list` sobre lane abierta y `lane close` con sesión activa y 2 repos), y precisar `N`/`k` (incluidas `proc.*`, excluyendo `worktree.release` en limpieza) y el criterio para 0 vs ≥1 repos integrados.
  - **Baja:**
    - `R5-B1` *(guía implementador)* · `design.md:73`: al resolver `repositories/` y `lanes/` en `commands`, tolerar `ENOENT` con fallback al ancestro resuelto (como `canonicalLanesDir`, `lane.go:320-329`) y re-resolver tras preparar clones/`lanes/` en `lane open`, para no romper `Workspace sin lanes/repositories`, `Workspace nunca abierto` (`experience.image_missing`) ni `lane open` en raíz nueva. Conservar `lc.wsDir` crudo en `observeWorkspaceContainers` (`workspace_experience.go:127`) y `PlanOpen`/`IsStale`, usando las rutas resueltas solo en el relevo y en los pasos de `PlanLane*`.
    - `R5-B2` *(guía implementador)* · `internal/workspace/open.go:95-121`: mantener `CheckWorkspacePaths` rechazando `lanes/` enlazado (`workspace.symlink`, `open_test.go:2749`); reproducido en Docker que montar un `lanes/` enlazado a otra carpeta en su ruta resuelta rompe `--relative-paths` dentro de `/workspace/lanes` (`prunable` y `git status` exit 128).
- **Resolución en la ronda 6:**
  - **R5-M1** → Regla de `archtest`:
    - prohíbe importar `syscall`/`unix`, toda función de `os` que reciba una ruta (lista mínima en el diseño) y `EvalSymlinks`, `Walk*` y `Glob`;
    - permite `workspaceExperienceDir`, `readWorkspaceExperience` y `checkTargetRootAndPaths`;
    - las llaves SSH pasan a un helper fuera de `lane*.go`;
    - 3.4 prueba que la regla falla a propósito.
  - **R5-M2** → Test de fallo:
    - N son todos los mensajes del protocolo hasta decidir el resultado. `worktree.release` y el cierre quedan aparte, con un caso propio.
    - Escenarios nuevos: `open --resume`, `apply` con recuperación del *lock* inducida por el relevo de prueba, `attach --lane`, `list` con lanes abiertas y `close` con sesión y dos repos.
    - Criterio: con cualquier k, el comando nunca termina bien. Con cero repos integrados, solo `git_container_failed` o `docker.unavailable`.
  - **R5-B1** → En el diseño: ancestro resuelto si falta la carpeta, nueva resolución en `lane open`, ruta cruda para `observeWorkspaceContainers`, `PlanOpen` e `IsStale`.
  - **R5-B2** → `CheckWorkspacePaths` sigue rechazando un `lanes/` enlazado.
- **Verificado bien** (Docker 29.10.1, Git 2.56.1 host, `:dev` Git 2.53.0, Go 1.27.4):
  - Docker real: `mv`/`rmdir`/`rm -rf` sobre `/workspace/lanes` y `/workspace/repositories` fallan con `EBUSY`; el host no cambia.
  - Docker real: raíz enlazada (`link-root -> real-root`) con relevo en rutas resueltas y contenedor del workspace montado por `link-root` crudo mantiene worktrees relativos y reconocimiento de pertenencia (`ownsWorkspaceContainer`, `hasValidLanesMount`).
  - Docker real: `stat -c %d:%i` coincide exactamente entre host y bind mount del relevo (`59:8985983 / 59:8985984`).
  - `mise exec -- openspec validate git-en-contenedor --strict` y `go test ./...` en verde; lo cerrado en R3/R4 sigue cerrado; 8 deltas MODIFIED sin contradicciones con `openspec/specs/`; orden de 3.4 tras 1.3, 2.3 y 3.2 y todas las rutas `Tests:` (incluida `internal/commands/lane_relayfault_test.go`) válidas.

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
