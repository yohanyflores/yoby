# Handoff: nucleo-cli-y-catalogo

## Estado
- **Tarea:** ninguna iniciada. El plan está completo y pasa `openspec validate --strict`.
- **Agente y fecha:** Claude (planificación), 2026-11-28. La implementación la hará otro agente.

## Próximo paso
Seguir el protocolo de retomar del skill `handoff`, crear la rama `git switch -c change/nucleo-cli-y-catalogo main` y empezar por la tarea 1.1: crear `go.mod` con el módulo `github.com/yohanyflores/yoby` y verificar `CGO_ENABLED=0 go build ./...`.

## Último punto verde
- **Tarea cerrada:** ninguna todavía. La planificación está commiteada en `main`.
- **Dejo sin commitear (solo si el cambio de agente es voluntario):** nada.

## Hallazgos y trampas
- `openspec` se invoca como `mise exec -- openspec`, porque no está en el PATH de las shells no interactivas → promovido a `AGENTS.md` §4.
- Las trampas de los spikes ya están en `AGENTS.md` §4.

## Decisiones menores
- El módulo Go se llama `github.com/yohanyflores/yoby`, derivado de la ruta del repositorio. Si el repositorio va a vivir en otro lugar, hay que cambiarlo **antes** de la tarea 1.1.
- `internal/tui` se crea vacío (solo `doc.go`) para que el test de fronteras aplique desde el primer día.
- En este cambio solo existe el ejecutor local. El ejecutor SSH llega con el hito de targets remotos.
- Solo `internal/commands` aplica planes ([ADR-0009](../../../docs/adr/0009-organizacion-del-codigo-y-dependencias-base.md)); `internal/catalog` arma el plan de `init` sin efectos.

## Descartado
- `golang.org/x/tools/go/packages` para el test de fronteras: `go list -deps -json` alcanza sin dependencias nuevas.
- Kong y urfave/cli v3 para el CLI: ver la justificación en el ADR-0009.

## Preguntas para el usuario
- Ninguna abierta.
