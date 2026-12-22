# Tasks

## 1. Editor por defecto en la imagen

- [x] 1.1 `yoby-editor` en la imagen y `EDITOR=yoby-editor` (ADR-0034, spec experiencia "Editor por defecto"). Verificar con `go test ./internal/experience/` y `shellcheck experience/yoby-editor.sh`.
- [x] Tests: internal/experience/experience_test.go
- [x] 1.2 Integración de los escenarios contra zellij real, en `pty_view_and_receive_from_pane`: historial con `nvim`, cambio a `micro` con la sesión abierta, `git var GIT_EDITOR` y ruta relativa.
- [x] Tests: internal/cli/view_integration_test.go

## 2. Verificación y publicación

- [x] 2.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1, la integración de 1.2 y `mise exec -- openspec validate editor-del-workspace --strict`. Anotar los resultados en el handoff.
- [ ] 2.2 El usuario publica `experience-v6` e integra el PR que fija su digest en `internal/experience/published.go`.
- [ ] 2.3 Validación en vivo con el usuario: `yoby experience upgrade` en un workspace, quitar `scrollback_editor` de su perfil, `yoby open <ws>`, y comprobar que `Ctrl g`, `Ctrl s`, `e` abre micro. Anotar el resultado en el handoff.

## 3. Cierre

- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [ ] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [ ] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [ ] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí

## Workflow follow-up

- Archivar solo con la autorización del usuario, después de la revisión.
- El ADR-0034 pasa a `Aceptado` al archivar.
