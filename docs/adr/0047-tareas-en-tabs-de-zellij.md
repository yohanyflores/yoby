# ADR-0047: Tareas en tabs de zellij

- **Estado:** Aceptado
- **Fecha:** 2026-12-27

## Contexto

Las tareas de mise de un workspace vienen de las capas del perfil, del proyecto y del workspace, incluidas las importadas ([ADR-0005](./0005-mise-como-motor-de-capas.md), [ADR-0019](./0019-importacion-mise-al-catalogo.md)). Hoy solo se corren a mano dentro de la sesión. El control ([ADR-0045](./0045-control-del-workspace.md)) tiene que poder listarlas, correrlas y mostrar su último resultado, igual en local y en remoto.

## Opciones Consideradas

1. **Un tab de zellij en la sesión del workspace, como panel de comando** — Corre donde se trabaja, igual en local y en remoto, y la salida queda a la vista con ⏎ para repetir / zellij hace fallar algunas acciones lanzadas desde afuera si no hay un cliente conectado.
2. **Un tab de kitty que corre `docker exec`** — No depende de zellij / la salida se pierde al cerrar la ventana, y cortar el cliente no termina el proceso de adentro.
3. **En segundo plano, con la salida en un archivo** — No necesita una sesión / no es interactivo y no se ve mientras corre.

## Decisión

Elegimos la **opción 1**.

- **Listar.** Con `mise tasks ls --json` dentro del contenedor, que da lo que ven las capas. Las tareas de los repositorios no aparecen, porque mise las ignora en el workspace.
- **Correr.** En la sesión de zellij del workspace, un tab `tarea <nombre>` con un panel de comando en el repositorio principal, que corre un envoltorio fijo sin interpretar texto como shell: anota el inicio, corre `mise run <nombre>` y anota el código y la duración. Como lo que zellij repite con ⏎ es el envoltorio, cada repetición también queda anotada. El tab queda abierto al terminar, como cualquier panel de comando de zellij.
- **Resultado.** Un registro por tarea en `~/.local/state/yoby/tasks/` del contenedor, fuera de los montajes, con el nombre de la tarea codificado en el nombre del archivo, porque una tarea de mise puede tener `:` o `/`. Sobrevive a apagar y arrancar, y se pierde al recrear. Cada ejecución anota un identificador propio. Una ejecución en marcha cuyo proceso ya no existe se muestra como interrumpida.
- **Un tab por tarea.** El tab se llama `tarea <nombre>`. Si la tarea corre, `task run` lo enfoca. Si terminó y su tab sigue abierto, lo cierra y abre uno nuevo, solo si el tab tiene únicamente el panel que abrió yoby, reconocido por el identificador de panel que zellij le dio y por la instancia de la sesión, que quedan en el registro. Si no lo puede comprobar, no cierra nada y falla con `task.tab_in_use`. Sin repositorios, la tarea corre en `/workspace/repositories`. `task run` toma el candado del workspace mientras decide y hasta que el tab existe, y lo suelta sin esperar a la tarea.
- **Sesión con cliente.** `task run` exige al menos un cliente conectado a la sesión, porque sin uno zellij pierde o rechaza acciones. Sin cliente falla con `task.no_session`.
- **Remoto.** Las acciones de zellij y la lectura del registro van por el puerto del target ([ADR-0023](./0023-yoby-en-el-target-remoto.md)).

## Consecuencias

- **Positivas:** las tareas corren donde ya se trabaja, con su salida a la vista y su resultado en el control. Sirven igual con kitty, con ghostty y en remoto.
- **Negativas / Trade-offs:** depende de cómo se comportan los paneles de comando de zellij, que pueden cambiar entre versiones: el spike de este cambio fija lo que se usa. Cerrar la ventana no detiene una tarea en curso. El resultado se pierde al recrear el contenedor. Correr una tarea dentro de un worktree queda para después.
