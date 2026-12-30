# Revisión de implementación, ronda 3: lo agregado en la validación en vivo

Revisores: Codex (gpt-6.3-astra, esfuerzo alto) y Agy (Gemini Neon, esfuerzo high), en paralelo y en solo lectura, sobre las tareas 6.4 a 6.7, 7.7 y 7.8.

## Codex: cambios requeridos

| Severidad | Hallazgo | Respuesta |
|---|---|---|
| Alta | `close-window --match all` cerraba también una ventana del SO que el usuario abrió desde la instancia de kitty del workspace. | Corregido: `KittyCloseClass` lee `kitty @ ls` y cierra solo las ventanas de una ventana del SO con la clase del workspace. Test `TestKittyCloseClass`. |
| Alta | Una ventana nueva de ghostty hereda la clase (ADR-0041): SIGTERM a un proceso con ventanas del usuario. | Corregido: solo se termina un proceso cuya única ventana es del workspace; uno con varias queda, con un aviso. `TestPlanCloseWindows`, `TestWorkspaceStopClosesWindows`. |
| Alta | El aviso de `on_appear = "open"` no decía nada del navegador, que abre después el reenvío. | Corregido el texto, honesto: «se reenvía en un panel de la pestaña de reenvíos, que abre el navegador al quedar listo», y la spec dice eso. El resultado del navegador sigue en el panel. |
| Alta | Un error de `hyprctl` al listar ventanas se descartaba sin avisar. | Corregido: un error que no es la falta de Hyprland es un aviso; el apagado sigue con código 0. |
| Alta | El manager descartaba los avisos de apagar y de borrar. | Corregido: apagar deja los avisos en la vista previa (también en apagar todos, que pasa por el mismo manejo); borrar los suma al mensaje de borrado. `TestStopClosesWindows`. |
| Alta | Las búsquedas por variable de kitty no anclaban el nombre: `yoby_forward_800` encontraba `yoby_forward_8000` (kitty usa `search`). | Corregido: `varMatch` ancla nombre y valor en todas las búsquedas. `TestVarMatchAnchored`. |
| Media | Tras apagar, la fila conservaba la marca de ventana; y un workspace ya apagado con su ventana abierta no se podía apagar para cerrarla. | Corregido: sin avisos, la marca se va; `canStop` también vale apagado con ventana. `TestStopClosesWindows`. |
| Baja | El PID propio no se excluía. | Corregido: nunca `os.Getpid()`. La reutilización de PID queda fuera de §3.8. |

## Agy: cambios requeridos

Revisó mientras se aplicaban las correcciones de Codex; coincide en los avisos del manager y en las búsquedas de kitty.

| Severidad | Hallazgo | Respuesta |
|---|---|---|
| Alta (media según §3.8) | SIGTERM sin comprobar la identidad del proceso: un PID reutilizado. | Corregido, y además refuerza la pertenencia: solo se termina un proceso cuyo entorno tiene `YOBY_WORKSPACE=<ws>` (lo pone yoby al lanzar la ventana). Uno ajeno queda, con un aviso. `TestWindowsCloseStepTerminates`. |
| Media | Podía terminar la terminal desde la que corre el comando. | Corregido: nunca un ancestro del comando (`/proc/<pid>/stat`); los procesos van antes que los sockets, y la instancia de kitty del propio comando al final. `TestAncestorPIDs`. |
| Media | `kitty @` sin plazo podía colgar el apagado. | Corregido: 5 s por llamada (`kittyWait`). |
| Media | Una instancia de kitty sin ventanas del workspace contaba como «se cerraron sus ventanas». | Corregido: antes de planear se leen sus ventanas de la clase del workspace (`KittyClassWindows`), y sin ninguna el socket no entra. `TestWorkspaceStopClosesWindows`. |
| Media | El manager ignoraba los avisos de apagar. | Ya corregido por el hallazgo de Codex. |
| Baja | El round trip del plan no cubría `KittyTabStep` con `Group`. | Agregado. |
| Baja | El test del aviso no verificaba el navegador. | Ahora verifica el texto completo. |
| Baja | `forwardNote` con una rama muerta y agramatical. | Simplificado, sin `prefix`. |
| Baja | Textos viejos en el ADR-0045 y en las specs del control y del manager («pestaña» del reenvío, cierre de kitty). | Alineados. |
| Baja | Los arneses de integración no quitaban `HYPRLAND_INSTANCE_SIGNATURE`. | Quitado en los dos. |

## Resultado

Suite completa en verde (build, gofmt, vet, `go test ./...`). `openspec validate` válido.
