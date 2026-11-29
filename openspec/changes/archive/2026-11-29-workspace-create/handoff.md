# Handoff: workspace-create

## Estado
- **Tarea:** **archivado** (2026-11-29). Specs sincronizadas en `openspec/specs/` (`catalogo` ampliada; `identidades`, `targets` y `workspaces` nuevas; `openspec validate --specs --strict` válido), H2a marcado como archivado en `docs/ROADMAP.md` y gate de §3.4 cumplido (invariante de ADR-0011 en `docs/ARCHITECTURE.md` §4, D4). Todos los hallazgos tienen destino.
- **Revisión:** independiente **aprobada** (claude-code/opus:revisor, 2026-11-29). R1–R8, D1–D4 y N1–N5 corregidos por el implementador y verificados por el revisor: checks de 10.1 en verde, integración incluida, y los tests de señales y cancelación pasan en 10 y 5 corridas repetidas sin dejar agentes huérfanos. 52/52 casillas. Implementación commiteada en `main` (`dd88b46`, `395d9dc`).
- **Verificación 10.1 tras N1–N5 (2026-11-29):** `gofmt -l .` (limpio), `go vet ./...` (OK), `CGO_ENABLED=0 go build ./...` (OK), `go test -count=1 ./...` (todos los paquetes en verde, incluido `cmd/yoby`), `YOBY_INTEGRATION=1 go test -count=1 ./internal/cli/ -run Integration` (PASS contra `sshd` real en `127.0.0.1`), `mise exec -- openspec validate workspace-create --strict` (válido).
- **Agente y fecha:** claude-code/opus:revisor, 2026-11-29

## Roles
- **Planificador:** claude-code/opus
- **Revisor de la planificación:** antigravity/gemini (aprobada en 3.ª revisión, 2026-11-29)
- **Implementador:** antigravity/gemini
- **Revisor de la implementación:** claude-code/opus

## Próximo paso
Ninguno en este cambio: el usuario commitea el archivado en `main`. El siguiente hito es H2b (`docs/ROADMAP.md`).

## Hallazgos
- `ssh` acumula `IdentityFile` y prueba `~/.ssh/id_*` salvo con `-F` → promovido a `docs/adr/0011-configuracion-ssh-generada-por-perfil.md` y test `internal/cli/testdata/integration/aislamiento.txtar`.
- `/dev/null` tiene `os.ModeCharDevice` en Linux y los hijos de `go test` heredan `/dev/tty` → promovido a `AGENTS.md` §4 y tests `internal/sys/local/executor_test.go` (`TestIsTerminalRejectsDevNull`, `TestNoTerminalProcessHasNoControllingTTY`) e `internal/identity/identity_test.go`.
- OpenSSH resuelve `UserKnownHostsFile` por defecto y `~` con `/etc/passwd`, no con `$HOME` → promovido a `AGENTS.md` §4 y `docs/adr/0011-configuracion-ssh-generada-por-perfil.md`.
- Después de `git clone`, `git switch -c` sobre la rama por defecto falla (salida 128) → promovido a tests `internal/commands/workspace_test.go` e `internal/cli/testdata/script/workspace-create-rama.txtar`.
- `ssh-agent -k` retorna tras enviar `SIGTERM` antes de que salga el daemon → promovido a `internal/sys/sshagent/sshagent.go` (espera hasta `ESRCH`) y test `internal/sys/sshagent/sshagent_test.go`.

## Decisiones menores
- H2 dividido en H2a (`workspace-create`) y H2b (`open`) en `docs/ROADMAP.md`; H2b usará runtime fijado también en local y `experience/build.sh` (CI en H3).
- Trabajo en `main` por decisión del usuario (el agente no commitea); tests con `sshd`/Docker solo con `YOBY_INTEGRATION=1`.
- Todos los errores de `local.toml` salen con código 1 (`config.local_invalid`); código 3 queda para el catálogo (`catalog.Load` corre primero).
- El campo `terminal` de `local.toml` llega en H2b; el repositorio principal es el primero de `[[repositories]]`.
- Un fallo de clonado deshace todo el `workspace create` (el reintento al abrir llega en H2b); `git.CommitFiles` deshace el stage (`git reset -q HEAD --`) si `git commit` falla tras `git add`.
- `IsAbsOrHome` y `ExpandHome` viven en `internal/config/paths.go` para compartirlos entre `config`, `catalog`, `target`, `identity` y `commands`.

## Descartado
- `local` como target implícito (no portable entre PCs); usar solo `SSH_AUTH_SOCK` para clonar (deja pasar llaves en archivos); construir/publicar la experiencia desde el binario; usar `os.ModeCharDevice` solo para detectar terminal (falso positivo con `/dev/null`).

## Preguntas para el usuario
- Ninguna.

## Revisión de la implementación
Hallazgos del revisor (claude-code/opus); el implementador corrigió R1–R8 y D1–D4. Cómo reproducir: entre paréntesis.
- **R1 (importante) — CORREGIDO:** añadido manejo de `SIGINT`/`SIGTERM` (`signal.NotifyContext` en `cmd/yoby/main.go`, `RunContext`/`ExecuteContext` en `internal/cli/cli.go`, cancelación del grupo de procesos `-pid` en `internal/sys/git/git.go` y chequeo de `ctx.Err()` en `Executor.Apply`). Verificado con `internal/cli/signal_test.go` (fallaba antes del arreglo).
- **R2 (importante) — CORREGIDO:** reemplazado `strconv.Quote` por `config.QuoteTOMLString` (escapes válidos de TOML v1.0) en `internal/config/edit.go` e `internal/catalog/entities.go`, y rechazados caracteres de control en `IsAbsOrHome`, `ValidateRepoURL`, `ValidateSSHAlias` (`target add` y `catalog.Load`). Verificado con `TestEntityCommandsRejectControlCharsWithoutCorruptingCatalog` y `TestQuoteTOMLStringValidEscapes`.
- **R3 (media) — CORREGIDO:** `Executor.Apply` devuelve `*local.CleanupError` si `AlwaysSteps` falla tras completarse `Steps` sin deshacer lo creado, y `WorkspaceCreate` informa esos fallos en `WorkspaceCreateResult.Warnings` (texto y JSON) devolviendo éxito en lugar de `workspace.create_failed`. Verificado con `TestExecutorAlwaysFailureAfterSuccessReturnsCleanupError` y `TestWorkspaceCreateWarnsInsteadOfFailingOnPostCommitCleanupError`.
- **R4 (media, diseño) — CORREGIDO:** añadido `Atomic` a `plan.WriteFileStep` (con escritura atómica y deshacer en `local.Executor`), `catalog.PlanWriteEntityAndLocal`, y unificado `commands/entities.go` para ejecutar entidad + `local.toml` + commit en un único plan del ejecutor sin `os.Remove`/`WriteLocalAtomic` directos; eliminados `SetThisTarget`/`AddIdentityKeys` sin uso. Verificado con `TestTargetAddThisMachineRunsSinglePlanThroughExecutor` y rollback real con hook `pre-commit`.
- **R5 (menor) — CORREGIDO:** `workspaceCreateAt` exige siempre llaves declaradas y existentes en `local.toml` incluso cuando ya responde un agente en `agent.sock` (cumpliendo "Perfil sin llaves utilizables"). Verificado con `TestWorkspaceCreateRequiresLocalKeysEvenWithLiveAgent`.
- **R6 (menor) — CORREGIDO:** añadido `git.CheckBranchName` (`git check-ref-format --branch` más rechazo de controles y guion inicial), reexportado en `local.CheckBranchName` y ejecutado en fase 1 de `workspaceCreateAt` antes de tocar el disco. Verificado con `TestWorkspaceCreateRejectsInvalidBranchBeforeTouchingDisk`.
- **R7 (menor, tests) — CORREGIDO:** `internal/identity/identity_test.go` ahora inspecciona el agente en vivo durante `Apply` (`ssh-add -l` solo tiene la llave del perfil, `readlink` confirma `agent-local.sock` relativo) y captura el PID real del `ssh-agent` para confirmar `ESRCH` tras éxito y tras error.
- **R8 (menor) — CORREGIDO:** quitado `"error loading key"` de `isPassphraseFailure` en `internal/sys/sshagent/sshagent.go` para que una llave corrupta no se informe como falta de passphrase. Verificado en `TestAgentLifecycleAndKeys`.
- **D1 (docs) — CORREGIDO:** actualizado H4 y la nota de worktree (H2b) en `docs/ROADMAP.md`.
- **D2 (docs) — CORREGIDO:** actualizada la entrada **Target** en `docs/GLOSARIO.md` (dónde corre un workspace + inalcanzable sin alias según ADR-0010).
- **D3 (docs) — CORREGIDO:** actualizado `design.md` §Terminal y passphrases (`ioctl(TCGETS)` en lugar de `os.Stdin.Stat()`).
- **D4 (opcional) — CORREGIDO:** añadido el invariante de aislamiento SSH por perfil (ADR-0011) en `docs/ARCHITECTURE.md` §4.
- **Verificado sin problemas:** las tres fases y el orden `Always` antes del deshacer; que el deshacer no borra lo que ya existía; `Setsid` y `SSH_ASKPASS_REQUIRE=never`; el config `-F` (rutas absolutas entre comillas, `IdentityFile none`); la edición textual de `local.toml` y su reparseo; la lista blanca del test de fronteras igual a `design.md`; los ADRs en *Aceptado*; ARCHITECTURE §3 y §6.
- **Verificación de las correcciones (revisor):** R1–R8 y D1–D4 resueltos. Quedan estos detalles:
  - **N1 (menor) — CORREGIDO:** `GitCommitStep` corre con `context.WithoutCancel(ctx)` en `internal/sys/local/executor.go` (y el `git reset` de `CommitFiles` en `internal/sys/git/git.go` también usa `WithoutCancel`). Verificado con `TestExecutorGitCommitCompletesIfCancelledMidCommit`.
  - **N2 (menor) — CORREGIDO:** `newSignalContext` en `cmd/yoby/main.go` llama a `stop()` en cuanto se cierra `ctx.Done()`, restaurando el comportamiento por defecto para que una segunda señal fuerce la salida. Verificado con `cmd/yoby/main_test.go` (`TestSecondSignalForcesExit`).
  - **N3 (test) — CORREGIDO:** `internal/cli/signal_test.go` ahora captura el PID del `ssh-agent` desde `/proc` antes de `SIGTERM` y verifica `syscall.Kill(agentPID, 0) == syscall.ESRCH` (además de comprobar la eliminación de `agent-local.sock` y `agent.sock`).
  - **N4 (nit) — CORREGIDO:** eliminada `config.WriteLocalAtomic` de `internal/config/edit.go` (sin uso en producción; la escritura atómica vive en `local.Executor` y tiene `TestExecutorAtomicWriteLeavesNoTempFiles`).
  - **N5 (nit) — CORREGIDO:** añadido `config.ValidateAbsOrHome` en `internal/config/paths.go` y usado en `--root`, `--key`, `local.toml` y `targets/<id>.toml` para distinguir caracteres de control del error de ruta absoluta/`~/`. Verificado en `TestEntityCommandsRejectControlCharsWithoutCorruptingCatalog`.
