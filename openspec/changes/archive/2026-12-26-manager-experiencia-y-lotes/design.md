## Context

El manager (`internal/tui`) consume `internal/commands` en el mismo proceso, y `archtest` le prohíbe importar otro paquete interno en su código (sus tests no los verifica la tabla, pero se mantienen igual). Para esta entrega ya existen `WorkspaceStop` y `ExperienceUpgrade`/`ExperienceRollback`, que revisan sin `Yes` y aplican con `Yes` sobre un lote de un solo target (`ExperienceOptions{Workspaces, Target, Yes}`).

Lo que condiciona el diseño, según la spec de experiencia y el código:

- **Aplicar elimina el contenedor**; el siguiente `open` lo crea. Un fallo puede dejar estados intermedios (origen registrado sin contenedor, destino registrado sin respuesta), y repetir lo completa.
- `ExperienceResult` puede venir **poblado junto con un error**: revisión con un workspace incompatible, fallo parcial al aplicar (`experience.upgrade_failed`), un corte SSH, o incluso todas `updated` con un corte en la limpieza. Las filas se inician como `pending` antes de terminar de revisar, así que con error pueden seguir `pending` sin error propio.
- Con `Yes`, los candados del lote se toman al empezar: un workspace ocupado hace fallar **todo el target** con `workspace.busy` y el resultado vacío.
- Un nombre inexistente hace fallar el lote del target antes de conectar.
- La revisión de upgrade puede descargar el destino, y la de rollback, la imagen anterior.
- `ExperienceWorkspaceResult` expone tipos de `internal/experience` (`Identity`, `Diff`) y uno no exportado (los choques), y los estados son constantes no exportadas.
- Hoy el menú compara la tecla en minúsculas (`menu()` en `keys.go`).

## Goals / Non-Goals

**Goals:** apagar todos, actualizar la experiencia de todos y la pestaña `experiencia`, sin comandos nuevos y sin bloquear la pantalla.

**Non-Goals:** la marca `↑` en la lista, otras acciones de a varios, y cambiar el comportamiento o el JSON de los comandos.

## Decisions

1. **Exportar lo mínimo en `internal/commands`.** Sin comandos nuevos ni cambios de comportamiento ni del JSON: exportar las constantes de estado y el tipo de los choques, y dar lo que la TUI necesita para mostrar una revisión y para que sus tests armen resultados sin importar `internal/experience` (por ejemplo, funciones de `commands` que describen origen, destino y diferencias, y que construyen esos valores). Va primero (tarea 1), con su test en `internal/commands`.
2. **Qué tocan las acciones de a varios:** las filas registradas que muestra la lista (`m.rows()`: filtro y búsqueda), sin `pending`. Se nombran siempre, agrupadas por target, para que el filtro decida y no se pase nunca una lista vacía. Los targets a la vista con error en la última consulta se informan por su nombre y no se tocan.
3. **Leer el resultado aunque haya error.** Revisión: si la de un target trae error, ese target no se aplica y se muestra su causa (por la regla del filtro), aunque traiga filas. Aplicación: `updated` y `up_to_date` son hechos; `failed`, fallido con su `Error`; un nombre pedido que falta o sigue `pending` sin `Error` recibe el error del target. El error del target se muestra aparte aunque todos estén hechos. Reintentar es solo para los no hechos y, en la experiencia, una revisión nueva con su confirmación.
4. **Apagar todos, secuencial.** Uno por vez con `Stop`, reusando el estado de apagado por fila. Cancelar (al salir) no empieza el siguiente.
5. **Una ventana para lo de a varios.** Confirmación, progreso y balance en una misma ventana sobre la lista, con su estado en el modelo. `esc` la cierra sin detener lo que corre; mientras corre, el menú ofrece «ver el progreso» en lugar de `X`/`U`, y al terminar, «ver el resultado» hasta cerrarlo o empezar otro. La ventana se dibuja con el filtro vigente: lo oculto se cuenta sin nombrarlo, y al terminar solo se consultan los targets tocados que siguen en `visibleTargets()`. Entra en `busy()`/`cancelAll()` para salir. Al terminar se consultan de nuevo los targets tocados. Confirmar pide teclado o una segunda acción, nunca un solo clic; el modo se agrega al manejo del mouse (clic fuera = `esc`, rueda).
6. **Pestaña `experiencia`, segunda.** Al mostrarse, solo la revisión de upgrade (descarga posible, en segundo plano). Debajo, dos filas: «actualizar a …» (si pendiente y sin choques) y «volver a la anterior». Volver revisa con rollback al elegirla: `experience.no_previous` dice que no hay anterior; otros errores y los choques se muestran sin ofrecer confirmar. Aplicar o volver no usa `m.act` de la ficha: se sigue en la entrada del workspace, como las demás acciones de una fila, para que cuente en `busy()`, salir y `cancelAll()`, impida abrir, apagar o borrar esa fila a la vez, y refresque el target aunque la ficha se haya cerrado. Tras aplicar o volver, se consulta de nuevo la pestaña y el target. `t` repite solo la consulta, como en las otras pestañas. El menú suma «experiencia de <ws>», como cuentas, inbox y ajustes, y `cliOf` remite a `yoby experience upgrade <ws>`.
7. **Teclas del menú con mayúsculas.** La comparación de la tecla pasa a ser exacta; el filtro por nombre sigue sin distinguir mayúsculas.
8. **Lo que se muestra pasa por `m.private`**: errores y avisos de la pestaña y de la ventana de lo de a varios.

## Risks / Trade-offs

- **La revisión descarga imágenes** (al abrir la pestaña y al revisar todos): puede tardar minutos la primera vez. Corre en segundo plano, con «revisando…», y se puede salir de la pestaña o cerrar la ventana.
- **Aplicar elimina contenedores encendidos** y cierra sus sesiones. La confirmación lo dice y los nombra.
- **El destino puede cambiar entre revisar y aplicar** (por ejemplo, si cambia el canal). La confirmación fija qué workspaces se tocan, no la imagen; el balance muestra lo que quedó.
