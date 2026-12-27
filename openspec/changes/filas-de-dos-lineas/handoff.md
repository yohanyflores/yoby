# Handoff: filas-de-dos-lineas

## Estado
- **Tarea:** planificación cerrada; implementación sin empezar. Se trabaja en `main`, sin commits del agente.
- **Agente y fecha:** Claude Code/Opus 5.5:planificador, 2026-12-27

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** Claude Code (Claude), asignado por el usuario el 2026-12-27
- **Revisor:** Agy, asignado por el usuario el 2026-12-27

## Próximo paso
1.1: agregar el ícono intermedio (4×2) en `internal/tui/icon.go`, con `cut` generalizado al tamaño, y sus tests en `internal/tui/icon_test.go`.

## Hallazgos
- (ninguno todavía)

## Decisiones menores
- Dos líneas solo en workspaces y proyectos — decisión del usuario con la maqueta (2026-12-27).
- Regla de alto (lista entera en dos líneas, o terminal de 36 filas o más) e ícono de 4×2 — propuestos en la maqueta; el usuario no los objetó, se confirman en la validación en vivo.
- La forma se decide con los elementos a la vista sin la búsqueda — para que buscar no haga saltar la lista.
- Proyecto sin repositorios dice «sin repos» — en 80 columnas «sin repositorios» no entra.

## Descartado
- Dos líneas en servidores, agentes e identidades — sin ícono ganan poco y en 80 columnas la segunda línea se corta casi siempre (maqueta).

## Preguntas para el usuario
- (ninguna)
