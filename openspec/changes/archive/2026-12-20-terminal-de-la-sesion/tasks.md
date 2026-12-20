## 1. Implementación

- [x] 1.1 `internal/workspace`: `TerminalEnv` con un parser puro (`ParseTerminalEnv(term, colorterm)`) según el requisito, y `PlanAttach` recibe el entorno y lo agrega al `Env` del paso (junto a `ZELLIJ_CONFIG_FILE` si corresponde).
- [x] Tests: internal/workspace/open_test.go
- [x] 1.2 `internal/commands`: `openDeps.terminalEnv` lee `TERM` y `COLORTERM` en el borde (por defecto, `os.Getenv`); `open --here`, `open` y `attach` lo pasan a `PlanAttach`. Probar local y remoto (el paso codificado lleva los valores).
- [x] Tests: internal/commands/open_test.go

## 2. Verificación y cierre

- [x] 2.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1 y `mise exec -- openspec validate terminal-de-la-sesion --strict`. Comprobar con una sesión nueva, en un workspace aislado (no en `mig`, para no cerrar las sesiones del usuario), que zellij y sus paneles reciben `TERM=xterm-kitty` y `COLORTERM=truecolor`.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
