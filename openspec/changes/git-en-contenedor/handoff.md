# Handoff: git-en-contenedor

## Estado
- **Tarea:** 1.1 — En curso (desbloqueada por el usuario): diseñando e implementando el ejecutor en contexto, errores y endurecimiento del Git del target en `internal/sys/git`, más adaptaciones autorizadas en `sys/local`, `signal_test.go` e `init-falla-commit.txtar`.
- **Agente y fecha:** Antigravity/Gemini 4 Neon:implementador, 2026-12-15
- **Rama:** `main` (sin commitear cambios locales).

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** Antigravity/Gemini 4 Neon (asignado por el usuario el 2026-12-15)
- **Revisor:** de la planificación (0.1), Antigravity/Gemini 4 Neon, que reemplazó a OpenCode/GPT-6.3 Astra. De las tareas de implementación, Claude Code/Opus 5.5 o Codex, según el usuario elija en cada tarea; nunca el implementador.

## Próximo paso
implementador: implementar `runner.go` y actualizar `git.go`, `worktree.go`, `integrate.go` en `internal/sys/git` (tarea 1.1).

## Hallazgos
### 1.1 · Hallazgos resueltos (2026-12-15)
- **B1 (`init-falla-commit.txtar`):** usa `GIT_CONFIG_COUNT` para inyectar `core.hooksPath`; se migra a `GIT_CONFIG_GLOBAL` (autorizado por el usuario). → pendiente de verificar en test
- **B2 (`signal_test.go`):** usa `ext::sleep 30` + `GIT_ALLOW_PROTOCOL=ext:file`; se adelanta su cambio a `ssh` falso en `PATH` desde 4.1 (autorizado por el usuario). → pendiente de verificar en test
- **B3 (`internal/sys/local`):** llamadores del target reciben permiso explícito y caminos de lanes usan puente temporal al ejecutor del target hasta 2.3 (autorizado por el usuario). → retirar puente en 2.3 y blindar en 3.4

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
- Autorizado por el usuario (2026-12-15) para mantener `go test ./...` en verde en 1.1: migrar `init-falla-commit.txtar` a `GIT_CONFIG_GLOBAL`, adelantar `signal_test.go` (falso `ssh` en `PATH`) desde 4.1, otorgar permiso del target a los llamadores del target en `sys/local` y mantener un puente temporal para lanes en `sys/local` hasta 2.3.

## Descartado
- Lista permitida + pausa de Compose (incompleta); `docker exec` al workspace (no sirve apagado ni es confiable) o por llamada (lento); montar en `/workspace/...` con traducción de rutas (rompe operandos y worktrees externos); clonar en contenedor desechable (sin red ni agente).

## Preguntas para el usuario
- Ninguna abierta.
