# Handoff: git-en-contenedor

## Estado
- **Tarea:** 0.1 · Ronda 5 lista para revisar. La ronda 4 quedó RECHAZADA (2 altos, 2 medios y 2 bajos), y el planificador corrigió los artefactos. Desde esta ronda, los sitios del código se controlan con mecanismos (regla de `archtest` y test de fallo del relevo), no con listas.
- **Agente y fecha:** Claude Code/Opus 5.5:planificador, 2026-12-14
- **Rama:** `main`. La planificación se commitea por pedido explícito del usuario.

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** pendiente de asignar
- **Revisor:** Antigravity/Gemini 4 Neon (reemplazó a OpenCode/GPT-6.3 Astra).

## Próximo paso
Revisor: ronda 5 de la tarea 0.1, con el criterio de aprobación del prompt (rechazar solo por errores de diseño, no por sitios del código que cubren los dos controles mecánicos).

## Hallazgos
### 0.1 · Rondas 1–3 (compactadas)
- **Ronda 1 (2026-12-13, RECHAZADO):** A1–A9, M1–M6, B1–B3; en ronda 2 cerraron A3, M2–M4, M6 y B1–B3.
- **Ronda 2 (2026-12-14, RECHAZADO):** `R2-A1..A6`, `R2-M1..M8`, `R2-B1..B4`; verificado con Docker real (raíz `/tmp`, worktree relativo, `git config --file` UID 1234, SIGKILL+`--init`, `--mount` CSV, `commit-tree` por stdin).
- **Ronda 3 (2026-12-14, RECHAZADO):** cerraron R2-A3, A4, A6, M1–M5, M7, M8 y B1–B4 (aceptadas `GIT_CONFIG_SYSTEM`/`GIT_TEMPLATE_DIR` y origen relativo contra `cwd`); quedaron `R3-A1`, `R3-A2`, `R3-M1` y `R3-B1..B3`. Verificado con Docker real: sin `repositories/`, `/tmp/home` con `MkdirTemp`, `update-ref --stdin`, `--get-regexp --null`, campo 22 de `stat`, 8 deltas MODIFIED y frontera ADR ↔ diseño.

### 0.1 · Ronda 4: RECHAZADO (Antigravity/Gemini 4 Neon, 2026-12-14)
- **Dictamen:** RECHAZADO (2 altos y 2 medios bloquean la implementación; 2 bajos los puede resolver el implementador o en la misma corrección).
- **Estado de `R3-*`:**
  - `R3-A1` → **cerrado en parte**: `filepath.Clean` sobre `rev-parse`/`worktree list` y el saludo `EvalSymlinks` en contenedor funcionan, pero quedan `R4-A1`, `R4-A2` y `R4-M1`.
  - `R3-A2` → **cerrado**: `Workspace sin repositories` es coherente y verificable (`repositories/` sigue ausente y `lane list` devuelve lista vacía).
  - `R3-M1` → **cerrado en parte**: el escenario nuevo es coherente con `Integración parcial y reintento` (1er repo) y precedencia, pero quedan 3 fugas/mensajes erróneos (`R4-M2`).
  - `R3-B1` → **cerrado**: manejadores falsos en `cli_test.go` (con `lane apply`) y relevo en proceso en `commands`.
  - `R3-B2` → **cerrado**: aristas de `archtest` en 1.2 y 1.4 mantienen `go test ./...` en verde.
  - `R3-B3` → **cerrado**: los 7 puntos están en diseño y tareas (salvo `yoby init --from` → `yoby init [url]`, `R4-B1`).
- **Resolución en la ronda 5:**
  - **R4-A2 (regresión de la ronda 4)** → Se revierte la parte que quitaba la resolución de enlaces de la estructura. La regla del ADR-0021 (Montajes) es que yoby resuelve enlaces solo en lo que el contenedor del workspace no puede reemplazar: la raíz, el workspace y las propias `repositories/` y `lanes/`, que son puntos de montaje. `workspace_experience.go` y `canonicalLanesDir` se quedan. `repositories/` y `lanes/` se montan en su ruta resuelta, y Git se compara con `filepath.Clean` contra ella. Una raíz inexistente es un workspace inexistente.
  - **R4-A1** → `verifyRepoCheckoutIdentity` completa, con `statCheckoutPair` por `openat`+`fstat`, pasa al relevo (`dev:ino` igual en el *bind mount*). El observador anclado de `internal/workspace` lo usa solo `commands`, que también decide qué montar y se lo pasa a `sys/local`.
  - **R4-M1** → `WorktreeDir` de `GitWorktreeAddStep` y `reportPartialGitWorktreeAdd` al relevo. `checkLanesMount` es estructura. Además: **regla de `archtest` por AST** (3.4) que prohíbe `os.Stat`, `Lstat`, `ReadDir`, `Open*`, `ReadFile`, `EvalSymlinks` y `Walk*` en los archivos de lanes, salvo las funciones de estructura que nombra.
  - **R4-M2** → **Regla:** `ErrRelay` se mira antes que los estados y nunca se convierte en un estado ni en otro código. `lane apply`: sin repos integrados, `git_container_failed` con detalle; con alguno, la parcial con la causa; un repo avanzado sin verificar figura así. Los puntos citados quedan como guía. **El control es el test de fallo del relevo** (2.3, `lane_relayfault_test.go`): lo mata en cada operación k de 1 a N en cada escenario.
  - **R4-B1** → `yoby init [url]`. **R4-B2** → En la precedencia: "Docker, imagen o contenedor de Git".
- **Verificado bien en la ronda 4** (Docker 29.10.1, Git 2.56.1 en el host, `:dev` con Git 2.53.0, Go 1.27.4):
  - `rev-parse --path-format=absolute` y `worktree list` en `:dev` con raíz enlazada (`link-root -> real-root`, worktrees relativos de host y de `/workspace/lanes`): coinciden con `filepath.Clean` desde la raíz resuelta; `repositories/sym-repo -> other` falla por texto sin `EvalSymlinks` en el target.
  - Saludo `EvalSymlinks(mount)==filepath.Clean(mount)` (binario Go estático en `:dev` con `--read-only --tmpfs /tmp`): rechaza `/var/run/yoby-r4/repositories` (`-> /run/...`) y pasa en `/tmp/...`, `/mnt/...` y `/home/yoby/sub/...` (UID 1234).
  - `mise exec -- openspec validate git-en-contenedor --strict` OK; 8 deltas `MODIFIED` completas y sin contradicciones con `openspec/specs/{lanes,workspaces,experiencia}/spec.md`.
  - Cerrado de R3 sigue cerrado: montajes en mismas rutas, `proc.*`, `HOME` con `MkdirTemp` y borrado al salir, imagen sin descarga, entorno limpio del Git del target.
  - Todas las rutas `Tests:` de `tasks.md` (incluidas las 3 nuevas, ya existentes: `checkout_test.go`, `lane_test.go`, `catalog_test.go`) son válidas; `archtest` en verde en 1.2 y 1.4.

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
