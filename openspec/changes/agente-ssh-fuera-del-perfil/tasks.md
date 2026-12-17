# Tareas

## 0. Revisión

- [x] 0.1 El revisor revisa la propuesta, las deltas de `identidades`, `workspaces` y `catalogo`, el diseño y el ADR-0022 contra el código y contra las pruebas del 2026-12-17 anotadas en `handoff.md`. Registra su dictamen en `handoff.md`. Se verifica con los hallazgos altos y medios cerrados antes de implementar. Un hallazgo que no le da al contenedor un poder que no tenga ya queda fuera del modelo (ADR-0022, «Alcance»).

## 1. Carpeta del agente

- [ ] 1.1 Cambiar la ruta del agente y los montajes.
  - `target.Resolved.IdentityAgentDir` pasa a `SSHAgentDir` y devuelve `<raíz>/user/ssh-agents/<perfil>`. Consumidores: `internal/commands/workspace.go`, `open.go` y `lane.go`, e `internal/workspace/create.go` y `compose.go` (`PlanOpen` y `PlanOpenPublish`).
  - `ComposeConfigInput` recibe la carpeta del perfil como un campo propio. `/run/yoby/agent` se monta en solo lectura.
  - `addUserDirs` y `PlanCreate` crean `user/identities/<perfil>/` y `user/ssh-agents/<perfil>/` con `700`.
  - El motivo de `agent` en `ReservedIDs` habla de la carpeta vieja. El test de la reserva comprueba el literal `agent`, no el nombre de la carpeta del agente.
  - Actualizar los tests, *goldens* y testscripts que nombran la ruta vieja. Los tres `internal/workspace/testdata/compose_*.golden.json` cambian en la fuente, en `read_only` y en el hash. En los testscripts, `checkmounts` debe aceptar `/run/yoby/agent` de solo lectura; la ruta dentro del contenedor no cambia.
  - **Probar:** los *goldens* de compose tienen la fuente nueva con `read_only`, y la carpeta del perfil sigue montada con escritura en `/persistent/identities/<perfil>`. Con `applyUserDirs`, que comparten `create` y `open`, existen `user/identities/<perfil>/` y `user/ssh-agents/<perfil>/`, las dos con `0700`.
- [ ] Tests: internal/target/resolve_test.go
- [ ] Tests: internal/workspace/mise_test.go
- [ ] Tests: internal/workspace/open_test.go
- [ ] Tests: internal/identity/identity_test.go
- [ ] Tests: internal/agent/agent_test.go
- [ ] Tests: internal/commands/catalog_test.go
- [ ] Tests: internal/commands/workspace_test.go
- [ ] Tests: internal/commands/open_test.go
- [ ] Tests: internal/cli/signal_test.go
- [ ] Tests: internal/cli/open_integration_test.go
- [ ] Tests: internal/plan/plan_test.go
- [ ] Tests: internal/sys/local/executor_test.go
- [ ] 1.2 La función que detecta montajes anidados y el test de la regla, como dice el diseño («Detectar montajes anidados» y «Test de la regla»).
  - **Probar que detecta:** con la ruta vieja restaurada temporalmente (montaje y escrituras del agente dentro de `user/identities/<perfil>/`), el test falla por las dos reglas. Una constante `StepKind` agregada sin clasificar también lo hace fallar. Anotar en el handoff cómo se comprobó.
- [ ] Tests: internal/workspace/mount_rule_test.go
- [ ] 1.3 `open` y `lane open` rechazan un contenedor existente con montajes anidados (`workspace.unsafe_mounts`), en marcha o detenido, antes de aplicar ningún paso. `open --recreate` lo reemplaza.
  - **Probar:** con un contenedor observado que tiene los montajes de la versión anterior, en marcha y detenido, los dos comandos fallan con ese código, sin pasos aplicados ni `compose up`. Con `--recreate`, `open` sigue.
- [ ] Tests: internal/commands/open_test.go
- [ ] Tests: internal/commands/lane_test.go

## 2. Docker real

- [ ] 2.1 Con el Docker real, bajo `YOBY_INTEGRATION=1`, los cuatro casos del diseño («Test con Docker real»): el agente publicado y de solo lectura, la carpeta vieja ausente, el enlace plantado con la carpeta testigo intacta, y el contenedor de la versión anterior rechazado y después recreado sin un `start` del ID viejo.
- [ ] Tests: internal/cli/testdata/integration-open/open.txtar
- [ ] 2.2 Ejecutar `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, el control de `gofmt` del repositorio, la suite de integración optativa y `mise exec -- openspec validate agente-ssh-fuera-del-perfil --strict`. Anotar los resultados en el handoff.

## 3. Cierre

- [ ] 3.1 Pasar el ADR-0022 a `Aceptado`. Agregarlo a la lista de `AGENTS.md` §1 y al índice de `docs/ARCHITECTURE.md`. En `docs/ARCHITECTURE.md`, cambiar la fila «Agentes SSH por perfil» y la frase de «Capas de mise» (§4) que dice que la preparación, el clonado y `.yoby/` todavía escriben por ruta. En `docs/ROADMAP.md`, el hito de escrituras ancladas pasa a ser este cambio, con el motivo de lo que quedó fuera.
- [ ] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [ ] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [ ] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [ ] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
