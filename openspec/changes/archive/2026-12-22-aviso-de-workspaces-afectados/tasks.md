# Tasks

## 1. Aviso

- [x] 1.1 `use` y `use --new` devuelven los otros workspaces del mismo perfil y target, desde el catálogo ya cargado y por nombre, en el texto y en `also_affected`. Verificar en local y en remoto: otro perfil, otro target, cuenta ya activa, `save`, y `--new` con espera, sin espera y sin sesión previa.
- [x] Tests: internal/commands/agent_account_test.go
- [x] Tests: internal/cli/testdata/script/agent-account.txtar

## 2. Verificación

- [x] 2.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1 y `mise exec -- openspec validate aviso-de-workspaces-afectados --strict`. Los tests fallan si se deja de filtrar por perfil o por target.

## 3. Cierre

- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [ ] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
