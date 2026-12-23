# Handoff: aviso-de-workspaces-afectados

## Estado
- **Tarea:** implementado, verificado y archivado con sync de specs. Va en la rama `change/cuentas-de-agentes`, encima de ese cambio.
- **Agente y fecha:** Claude Code/Opus 5.6:implementador, 2026-12-22

## Roles
- **Planificador:** Claude Code/Opus 5.6
- **Implementador:** Claude Code/Opus 5.6 (subagente)
- **Revisor:** ninguno independiente. El planificador revisó el diff del subagente, sin hallazgos; el usuario pidió integrar al terminar.

## Próximo paso
El usuario integra en `main` desde la copia principal, con `close` del skill `worktree`.

## Hallazgos
- Ninguno.

## Verificación (implementador, 2026-12-22)
`CGO_ENABLED=0 go build ./...`, `go vet ./...`, `gofmt`, `openspec validate --strict` y `go test ./...`, en verde. Los tests fallan si se quita el filtro por perfil o por target, si el workspace se nombra a sí mismo, si no van en orden, si avisa sin haber quitado una sesión o si no lo dice antes de esperar.

## Decisiones menores
- El usuario pidió que se avise, sin confirmación.
- Los workspaces salen del catálogo, no del target: se nombran aunque estén apagados, porque al abrirlos usarán esa cuenta.
- Al terminar la espera de `--new` se avisa siempre que cambió, también si antes no había sesión: la cuenta nueva les llega igual.
- No hubo que cambiar la ayuda del CLI, que ya dice que el cambio vale para todos los workspaces del perfil.
- El ADR-0036 no cambia: el alcance es el mismo. Tampoco se altera ningún hito del roadmap.

## Descartado
- Nada.

## Preguntas para el usuario
- Ninguna.
