# Handoff: git-en-contenedor

## Estado
- **Tarea:** 0.1 · Ronda 4 lista para revisar. La ronda 3 quedó RECHAZADA (2 altos, 1 medio y 3 bajos), y el planificador corrigió los artefactos.
- **Agente y fecha:** Claude Code/Opus 5.5:planificador, 2026-12-14
- **Rama:** `main`. La planificación se commitea por pedido explícito del usuario.

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** pendiente de asignar
- **Revisor:** Antigravity/Gemini 4 Neon (reemplazó a OpenCode/GPT-6.3 Astra).

## Próximo paso
Revisor: ronda 4 de la tarea 0.1. Verificar el cierre de R3-A1, R3-A2, R3-M1 y R3-B1..B3, y que la corrección no contradice lo cerrado en la ronda 3.

## Hallazgos
### 0.1 · Rondas 1–2 (compactadas)
- **Ronda 1 (2026-12-13, RECHAZADO):** A1–A9, M1–M6, B1–B3; en ronda 2 cerraron A3, M2–M4, M6 y B1–B3, el resto siguió como `R2-*`.
- **Ronda 2 (2026-12-14, RECHAZADO):** `R2-A1..A6`, `R2-M1..M8`, `R2-B1..B4`; verificado con Docker real (raíz `/tmp`, worktree relativo, `git config --file` UID 1234, SIGKILL+`--init`, `--mount` CSV, `commit-tree` por stdin).

### 0.1 · Ronda 3: RECHAZADO (Antigravity/Gemini 4 Neon, 2026-12-14), con su resolución en la ronda 4
- **Cerrados en la ronda 3:** R2-A3, A4, A6, M1–M5, M7, M8 y B1–B4. Se aceptaron las dos desviaciones (`GIT_CONFIG_SYSTEM`/`GIT_TEMPLATE_DIR`, y el origen relativo contra la carpeta actual). R2-A1, A2, A5 y M6 siguieron como R3-*.
- **R3-A1 · `EvalSymlinks` sobre rutas de Git y lecturas sin anclar en el target** → Un solo `EvalSymlinks`, el de la raíz de yoby, al cargar el contexto. De él salen el workspace, los montajes, `yoby.root` y las comparaciones con `filepath.Clean`. Se quitan `canonicalLocalPath`, `canonicalHostPath`, `canonicalLanesDir`, `canonicalPath` y los de `workspace_experience.go`. El saludo del relevo rechaza una ruta montada que pasa por un enlace de la imagen. Un observador anclado de la estructura (`internal/workspace`, sobre `openAnchored`) reemplaza los `Stat`, `Lstat` y `ReadDir` por ruta, incluido `statCheckoutPair`. Corregidas las rutas de `ReadDir` (`repositories/` y `lanes/<lane>`). ADR-0021 (Montajes), diseño y 1.3.
- **R3-A2 · `Workspace sin repositories`** → El THEN pasa a: `repositories/` sigue sin existir y la lista no tiene lanes.
- **R3-M1 · `ErrRelay` tragado en `lane apply` y `close`** → Agregados al diseño: los `return err` de `runGitLaneIntegrateStep` pasan por `mapLaneError`, `post.*Err` llega a `buildPublishError`, `lane close` conserva su detalle parcial, `observe_failed` deja pasar el error, y `detail != ""` no lo descarta. Escenario nuevo, `Contenedor de Git caído al verificar la integración` (repo sin verificar). Probado en 2.3.
- **R3-B1** → Manejadores falsos en `cli_test.go`, con `lane apply`. El relevo en proceso queda en `commands`. **R3-B2** → Aristas de `archtest` en 1.2 y 1.4. **R3-B3** → `HOME` borrado al salir, `init --from` relativo, `file://`, ancestro de rutas inexistentes, `:` después de `/`, tope más un byte, y `yoby.root` sobre la raíz resuelta.
- **Verificado bien en la ronda 3** (Docker 29.10.1, Git 2.56.1 en el host, `:dev` con Git 2.53.0, Go 1.27.4):
  - relevo sin `repositories/`, que no lo crea;
  - raíz bajo `/tmp/home` con `HOME` de `MkdirTemp`;
  - `update-ref --stdin` con `prepare`/`abort`, cierre de stdin y `wait`;
  - `--get-regexp --null`;
  - campo 22 de `stat`;
  - las 8 deltas MODIFIED completas;
  - la frontera ADR ↔ diseño;
  - el grafo sin ciclos;
  - las rutas de `Tests:`.

### Antecedentes (spike 2026-12-13, compactado)
- Relevo por stdin ~310 ms (~460 ms con 112 llamadas; arranque ~350 ms) frente a `docker exec` (~80 ms c/u) y `docker run --rm` (5–9 s).
- Con `runGitSafe` en target se ejecutaron *clean*, *smudge*, `filter.<n>.process` y *merge driver*; en contenedor desechable nada corre en target. `commit-tree` no dispara `gpg.program`. Copia local `main` (Git 2.47.3) pendiente fuera de H9.

## Decisiones menores
- Clonado privado en `.yoby/clones/` (target, con red y agente, ADR-0008); identidad por `.gitconfig` en tmpfs (`git config --file`), no `GIT_AUTHOR_*`.
- Montajes en las mismas rutas del target; `HOME` del relevo por `MkdirTemp` en `/tmp`; `update-ref --stdin` vía `proc.*` del relevo.
- Salvo `lane open`, las lanes no descargan ni usan la experiencia actual de yoby; operaciones sobre archivos expuestos como funciones Go con nombre.
- Se conservan `GIT_CONFIG_GLOBAL`, `GIT_CONFIG_SYSTEM`, `GIT_CONFIG_NOSYSTEM` y `GIT_TEMPLATE_DIR` (aceptado en R3); origen local relativo contra `cwd` (aceptado en R3).
- Testscripts con `docker` falso en `PATH` aislado, sin vía de escape en producción; ADR-0021 `Propuesto` hasta 6.1, ADR-0017 `Reemplazado en parte`.

## Descartado
- Lista permitida + pausa de Compose (incompleta ante familias nuevas); `docker exec` al workspace (no sirve apagado ni es confiable) o por llamada (lento); montar en `/workspace/...` con traducción de rutas (rompe operandos y worktrees externos); clonar en contenedor desechable (sin red ni agente).

## Preguntas para el usuario
- ¿Qué agente hace de implementador?
