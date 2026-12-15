# Handoff: git-en-contenedor

## Estado
- **Tarea:** 0.1 · Ronda 7 — **APROBADO** (commit `6fa3555`). Revisión de la planificación cerrada sin hallazgos altos ni medios de diseño.
- **Agente y fecha:** Antigravity/Gemini 4 Neon:revisor, 2026-12-15
- **Rama:** `main`. Planificación aprobada y commiteada, con el dictamen de la ronda 7.

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** Antigravity/Gemini 4 Neon (asignado por el usuario el 2026-12-15)
- **Revisor:** Antigravity/Gemini 4 Neon (reemplazó a OpenCode/GPT-6.3 Astra).

## Próximo paso
implementador: tarea 1.1

## Hallazgos
### 0.1 · Rondas 1–6 (compactadas)
- **Rondas 1–3 (2026-12-13/14, RECHAZADO):** cerraron diseño del relevo, `proc.*`, `HOME` con `MkdirTemp`, entorno limpio del Git del target, clonado privado, 8 deltas `MODIFIED` y frontera ADR ↔ diseño.
- **Ronda 4 (2026-12-14, RECHAZADO):** cerraron `R3-A2` y `R3-B1..B3`; en `6568f5f` se reemplazaron listas por dos controles mecánicos (`archtest` y test de fallo del relevo).
- **Ronda 5 (2026-12-14, RECHAZADO):** cerraron `R4-A1`, `R4-A2`, `R4-B1` y `R4-B2` (verificados en Docker real); quedaron `R5-M1`, `R5-M2`, `R5-B1` y `R5-B2`, atendidos en `963dd60`.
- **Ronda 6 (2026-12-14, RECHAZADO):** cerraron `R5-M2`, `R5-B1` y `R5-B2`; quedó `R6-M1` (contradicción de `syscall` y brechas en lista negra de `archtest`) y los bajos `R6-B1` y `R6-B2`, atendidos en `6fa3555`.

### 0.1 · Ronda 7: APROBADO (Antigravity/Gemini 4 Neon, 2026-12-15)
- **Dictamen:** **APROBADO** (0 altos, 0 medios de diseño; 2 bajos como guía para el implementador).
- **Estado de `R6-*`:**
  - `R6-M1` → **cerrado**: `design.md:208-226` y `tasks.md:139-140` pasan `os` a lista blanca sin rutas, vetan `syscall`, `golang.org/x/sys/unix`, `io/ioutil` y `os/exec` sin excepción, prohíben `filepath.{EvalSymlinks,Walk,WalkDir,Glob}` y lecturas de `io/fs`, y sacan `checkIdentityKeys`, `releaseWorkspaceLock` y `fileDevIno` a `commands/open.go`.
  - `R6-B1` → **cerrado**: `design.md:234` planta `<repo>/.git/refs/heads/<rama>.lock`, deja correr el `merge --ff-only` real, borra el `.lock` y verifica en `k = 0` que corrió `UpdateRefCASIfHead` (alineado con `sys/local/lane_integrate.go:698-714,744` y `executor_test.go:2865-2870`).
  - `R6-B2` → **cerrado**: `design.md:226` y `tasks.md:139` hacen que el observador anclado devuelva `dev:ino`, retirando `syscall.Stat_t` de `verifyExpectedMainRepo` (`commands/lane_integration.go:484,502`).
- **Hallazgos nuevos:**
  - **Alta:** ninguno.
  - **Media:** ninguno.
  - **Baja:**
    - `R7-B1` *(guía implementador)* · `openspec/changes/git-en-contenedor/design.md:211`, `internal/commands/lane.go:856`: agregar `os.TempDir` a la lista blanca de `os` en `archtest` (`laneOpenAt` lo usa para `sshConfigDir`; no recibe rutas ni toca disco). Si quedara algún uso de `os.ModeSymlink` fuera del observador, también es constante sin ruta.
    - `R7-B2` *(guía implementador)* · `openspec/changes/git-en-contenedor/design.md:213`: en Go 1.27.4, añadir `fs.Lstat` y `fs.ReadLink` a los símbolos prohibidos de `io/fs` (aunque `os.DirFS`/`os.OpenRoot` ya quedan vetados por la lista blanca de `os`), resolver alias de importación y rechazar *dot imports* (`import .`) en los archivos de producción cubiertos (excluyendo `*_test.go`).
- **Incorporado por el planificador (2026-12-15):** `R7-B1` y `R7-B2` quedan en la regla de `archtest` de `design.md` (`TempDir` y constantes `Mode*` en la lista blanca; `fs.Lstat` y `fs.ReadLink` prohibidos; paquete por ruta de importación, sin *dot imports*).
- **Verificado bien:**
  - Lista blanca de `os` + importaciones prohibidas sin excepción + vetos de `filepath` (`Abs` solo lee cwd, el resto es texto) e `io/fs` cierran la clase de accesos por ruta en `commands/lane*.go`, `commands/workspace_experience.go`, `sys/local/lane_integrate.go` y `sys/local/worktree_steps.go`.
  - Revisado `internal/commands/workspace_experience.go:1-367` completo, más `lane.go`, `lane_integration.go`, `sys/local/lane_integrate.go` y los pasos de worktree de `sys/local/executor.go:501-565,680-1205`: no queda ningún uso legítimo de `syscall`, `unix`, `io/ioutil` u `os/exec` sin destino fuera de esos archivos.
  - Mover `releaseWorkspaceLock`, `fileDevIno` y `checkIdentityKeys` a `internal/commands/open.go` (que ya importa `syscall` y contiene `acquireWorkspaceLock` en `:11,295-305,320,957,985,998`) respeta `AGENTS.md` §3.5 y `archtest_test.go:24,151-155` sin añadir dependencias ni abrir accesos a repos expuestos.
  - `git show --stat 6fa3555` confirma que solo cambiaron `design.md`, `tasks.md` y `handoff.md`; lo cerrado en R3–R6 (`ADR-0021`, propuesta, las 3 deltas con 8 `MODIFIED` que coinciden con `openspec/specs/` y el test de fallo del relevo) sigue intacto.
  - `mise exec -- openspec validate git-en-contenedor --strict` y `go test ./...` (Go 1.27.4) pasan en verde; el orden de `tasks.md` y todas las rutas `Tests:` siguen válidas.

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
- ¿Quién revisa las tareas de implementación? El revisor asignado es el mismo agente que implementa.
