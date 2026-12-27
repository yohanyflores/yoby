# Handoff: filas-de-dos-lineas

## Estado
- **Tarea:** cerrado: validado en vivo por el usuario, revisado, archivado con sync de specs; commit y push en `main` por pedido del usuario (2026-12-27).
- **Agente y fecha:** Claude Code/Opus 5.5:implementador, 2026-12-27

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** Claude Code (Claude), asignado por el usuario el 2026-12-27
- **Revisor:** Agy, asignado por el usuario el 2026-12-27

## Próximo paso
Nada: cambio archivado.

## Hallazgos
- En el sandbox de Claude Code, la caché de Go puede quedar de solo lectura («open …/go-build/…: read-only file system»): correr con `GOCACHE=$TMPDIR/gocache`. Los tests de sockets, agentes SSH y docker fallan en el sandbox y pasan fuera. Propio de la sesión, no del repo: no se promueve.

## Decisiones menores
- Dos líneas solo en workspaces y proyectos — decisión del usuario con la maqueta (2026-12-27).
- Regla de alto (lista entera en dos líneas, o terminal de 36 filas o más) e ícono de 4×2 — propuestos en la maqueta; el usuario no los objetó, se confirman en la validación en vivo.
- La forma se decide con los elementos a la vista sin la búsqueda — para que buscar no haga saltar la lista.
- Proyecto sin repositorios dice «sin repos» — en 80 columnas «sin repositorios» no entra.
- `scrollRows` (en `admin_view.go`) en vez de pasarle `room/2` a `scroll`: `scroll` reserva dos filas para las líneas de «más», que con filas de dos líneas serían cuatro líneas; `scrollRows` reserva dos líneas y delega en `scroll` con una línea por fila.
- Tests que suponían una línea (`TestAdminProjectList`, `TestAdminViewSizes`) ahora esperan dos: sus listas son cortas.
- El ícono intermedio es imagen solo con imágenes nítidas (como el chico), no con medios bloques como el grande: en 4×2 los medios bloques no se distinguen del bloque de color.

## Descartado
- Dos líneas en servidores, agentes e identidades — sin ícono ganan poco y en 80 columnas la segunda línea se corta casi siempre (maqueta).

## Revisión del código
- **Ronda 1 (Agy · gemini-4-neon, medium, 2026-12-27):** aprobado. Un hallazgo bajo, corregido: el test de la cuenta a la derecha (`admin_rows_test.go`) podía pasar sin encontrar la fila; ahora falla si no la encuentra.

## Preguntas para el usuario
- (ninguna)
