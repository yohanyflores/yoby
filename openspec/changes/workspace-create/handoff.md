# Handoff: workspace-create

## Estado
- **Tarea:** implementación completa (1.2 a 10.3, 51/52 casillas; pendiente únicamente "Revisión independiente"). Sin commits (en `main`).
- **Verificación 10.1 (2026-11-29):** `gofmt -l .` (limpio), `go vet ./...` (OK), `CGO_ENABLED=0 go build ./...` (OK), `go test -count=1 ./...` (todos los paquetes en verde), `YOBY_INTEGRATION=1 go test -count=1 ./internal/cli/ -run Integration` (PASS contra `sshd` real en `127.0.0.1`), `grep -n Propuesto docs/adr/0010* docs/adr/0011*` (sin coincidencias), `mise exec -- openspec validate workspace-create --strict` (válido).
- **Agente y fecha:** antigravity/gemini:implementador, 2026-11-29

## Roles
- **Planificador:** claude-code/opus
- **Revisor de la planificación:** antigravity/gemini (aprobada en 3.ª revisión, 2026-11-29)
- **Implementador:** antigravity/gemini
- **Revisor de la implementación:** claude-code/opus

## Próximo paso
El revisor de la implementación (`claude-code/opus`) revisa el árbol en `main` (incluyendo `YOBY_INTEGRATION=1 go test -count=1 ./internal/cli/ -run Integration`), marca la casilla de revisión independiente y registra su resultado aquí. Luego el usuario commitea y archiva con `/openspec-archive-change` (actualizando el enlace de H2a en `docs/ROADMAP.md` al directorio archivado).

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
- Ninguna; listo para revisión independiente y commit en `main`.
