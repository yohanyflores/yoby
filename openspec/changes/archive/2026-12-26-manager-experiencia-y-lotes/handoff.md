# Handoff: manager-experiencia-y-lotes

## Estado
- **Tarea:** implementación completa (1.1–5.1 en verde: build, gofmt, vet, `go test ./...` fuera del sandbox y `-race` en internal/tui). 5.2 validada en vivo por el usuario el 2026-12-26 (apagar todos con y sin filtro, actualizar todos, y actualizar y volver desde la pestaña experiencia). Pendiente: la revisión independiente.
- **Agente y fecha:** Claude Code/Opus 5.5:implementador, 2026-12-26, en `main` (sin commits). Punto de partida: `go test ./internal/tui/` en verde; en el sandbox fallan solo los tests que abren sockets del agente SSH (`internal/commands`, `internal/sys/...`).

## Roles
- **Planificador:** Claude Code (Opus 5.5)
- **Implementador:** Claude Code (Opus 5.5), sesión nueva del 2026-12-26 (`/openspec-apply-change`)
- **Revisor del código:** Agy · gemini-4-neon (medium), asignado por el usuario el 2026-12-26; el usuario autorizó archivar, sincronizar specs, commitear y pushear tras su revisión
- **Revisores de la propuesta:** OpenCode · openai/gpt-6.3-astra (medio) y Agy · gemini-4-neon (medio), asignados por el usuario el 2026-12-26

## Próximo paso
Archivar (autorizado por el usuario, con sync de specs, commit y push): arquitectura, hallazgos, roadmap.

## Revisión de la propuesta

### Ronda 1 (2026-12-26): cambios necesarios en las dos

OpenCode (sesión ses_d4bae6f57ffeWIJEcrfSag56Ed): 2 altos, 4 medios, 5 bajos. Agy (sesión e35ef40c-2728-4244-bc5a-2ac068316741): 2 altos, 4 medios, 2 bajos. Todo verificado contra la spec de experiencia y el código, y corregido:

| Hallazgo | Corrección |
|---|---|
| Aplicar no «recrea»: **elimina** el contenedor y el siguiente `open` lo crea (las dos) | Specs, diseño y propuesta lo dicen así; la confirmación lo nombra |
| «Sin cambiar nada» ante un fallo contradice los estados intermedios de la spec de experiencia (OpenCode, alto) | Al terminar, con éxito o error, se vuelve a consultar; escenario «Falla al aplicar» |
| La TUI no puede usar tipos de `internal/experience`, ni en tests (`archtest`), y hay tipos y estados no exportados (Agy, alto) | Tarea 1: exportaciones mínimas en `internal/commands`, sin cambiar comportamiento ni JSON (design.md, decisión 1) |
| Rollback al abrir la pestaña descarga la imagen anterior y tiene más errores y choques que `no_previous` (las dos) | Volver se revisa al elegir esa fila; `no_previous` dice que no hay anterior, lo demás se muestra sin confirmar |
| Resultado junto con error, target ocupado sin resultados, filas `pending` no confiables, reintento (las dos) | design.md, decisión 3, y escenarios del balance |
| Creaciones en curso en el lote; «a la vista» ambiguo; servidor caído no observable (las dos) | Requisito «Lo que tocan las acciones de a varios»: filas registradas de la lista con filtro y búsqueda; servidores con error nombrados |
| Salir y `esc` con un lote en curso; refresco de la lista (Agy) | MODIFIED «Salir», requisito «Ventana de una acción de a varios», consulta de los targets al terminar |
| Errores y avisos que nombran lo oculto (Agy) | Requisito «Errores de las acciones nuevas y el filtro» |
| Bajos: secuencial, aviso de sesiones en `X`, mouse, menú «experiencia de», orden de tareas, tests por posición de pestañas | Incorporados en specs, design.md y tasks.md |

### Ronda 2 (2026-12-26): cambios necesarios en las dos, sin altos

Las dos dieron resueltos los hallazgos de la ronda 1 (OpenCode, dos en parte). OpenCode (sesión ses_d4acbac4cffevYgk927GSsn0xp): 3 medios, 1 bajo. Agy (sesión 3c42c5d6-1b85-4cfd-bef9-48946cee8d14): 2 medios, 2 bajos. Corregido:

| Hallazgo | Corrección |
|---|---|
| Al aplicar, el resultado puede venir con filas `pending` sin error, o todas hechas junto con un error del servidor (las dos) | Requisito «Resultado de un servidor con error» y design.md, decisión 3: lo pendiente sin error recibe el error del servidor, que se muestra aunque todo esté hecho; sin reintento vacío |
| Cambiar el filtro con un lote en curso nombraría y consultaría lo oculto (las dos) | Requisito «Acción de a varios y cambio de filtro»: lo oculto se cuenta sin nombrarlo, solo se consultan los servidores a la vista, el reintento no lo incluye y el filtro no cancela |
| Un lote que termina con la ventana cerrada pierde el balance y el reintento (OpenCode) | El menú ofrece «ver el resultado» hasta cerrarlo o empezar otro |
| Aplicar desde la ficha no puede apoyarse en `m.act` (Agy, bajo) | design.md, decisión 6, y tarea 3.3: se sigue en la entrada del workspace |
| `archtest` no verifica la tabla en los tests (las dos, bajo) | Redacción corregida en design.md |

## Hallazgos
- En el sandbox, `go test` de `internal/commands` y `internal/sys/...` falla por los sockets del agente SSH, y la caché de Go del HOME es de solo lectura (usar `GOCACHE=$TMPDIR/gocache`). Fuera del sandbox la suite pasa.
- El menú filtra las acciones por nombre: «experiencia de» coincide con «experiencia de <ws>» y con «actualizar la experiencia de todos»; se elige con las flechas.
- Hoy el menú compara la tecla en minúsculas: `X` pondría primero «apagar» de uno. → tarea 2.1.

## Decisiones menores
- A 80 columnas las cuatro pestañas no entran con su margen: van sin él (`fichaBox`).
- La pestaña `experiencia` muestra primero el resumen y las filas de actualizar y volver, y debajo el detalle (choques, contenedor, cambios): con la fila elegida a la vista, a 80×24 el resumen se perdía arriba.
- Reintentar apagar todos apaga directamente lo no hecho (la `r` ya es explícita); reintentar la experiencia hace una revisión nueva.
- El error `experience.upgrade_failed` de un target no se muestra aparte en el balance: resume los errores de cada workspace, que ya se muestran.
- Las imágenes se muestran por los primeros 12 dígitos de su ID o digest (`shortImage`).
- La revisión de todos muestra primero lo que impide actualizar (errores y choques por servidor) y al final la lista de lo que se actualizaría.
- La ayuda suma un grupo «de a varios» después de «q salir», para no empujar las teclas de siempre fuera de la primera vista a 80×24.
- Lo de a varios excluye también las filas con una acción en curso; si una la toma entre revisar y aplicar, queda con «tiene otra acción en curso».
- Exportado en `commands`: `Experience{UpToDate,Pending,Updated,Failed}`, `ProfileExperienceConflicts`, y en `ExperienceWorkspaceResult` los métodos `SourceText`, `DestinationText`, `DiffLines`, `HasConflicts` y `ConflictLines` (que ahora usa `Text()`), más `NewExperienceImage` y `NewExperienceDiff` para armar resultados en los tests.
- Alcance acordado con el usuario el 2026-12-26: apagar todos (`X`), actualizar todos (`U`) y la pestaña `experiencia` con aplicar y volver; fuera la marca `↑`.
- Sin ADR: no hay decisiones que sigan vigentes fuera del manager; las tácticas están en design.md.
- Los lotes de experiencia nombran siempre los workspaces (design.md, decisión 2), para respetar el filtro.
- Decisiones del usuario del mismo día: el menú `espacio` sigue mostrando las teclas (escribirlas pone la acción primera), y una mayúscula en el nombre de un workspace se deja como está.

## Descartado
- Ocultar las teclas del menú: son el camino a apagar y borrar (`espacio x ⏎`).

## Preguntas para el usuario
- (ninguna)

## Revisión del código

### Ronda 1 (2026-12-26): aprobado
Agy · gemini-4-neon (medium), sesión 86552717-e7f7-49b1-b383-cdf0a9a607e5. Sin altos ni medios; verificó escenarios y tests, `internal/commands` (texto y JSON sin cambios), la regla del filtro, el resultado por workspace con error del servidor, salir y la frontera de imports (`go test -race ./internal/tui/` en verde). Tres bajos, verificados y corregidos por el implementador:
- `closeBatch`: bloque inalcanzable después de `dropBatch` → quitado.
- «Y N más fuera del filtro» contaba también lo no aplicado (`itemSkipped`) → ya no lo cuenta.
- Un fallo de catálogo en el balance sugería el comando del workspace → sugiere `yoby catalog validate`.

## Cierre (2026-12-26)
- Arquitectura: sí altera `internal/tui` (pestaña experiencia y acciones de a varios); actualizados el estado y la fila de `internal/tui` en docs/ARCHITECTURE.md.
- Hallazgos: ninguno durable que promover. Los del sandbox son del entorno del agente, no del proyecto; las decisiones menores quedan en este archivo, archivado con el cambio, y los casos están cubiertos por tests.
- Roadmap: nueva fila «Manager: experiencia y acciones de a varios» y la tercera entrega de H8 marcada como hecha.
