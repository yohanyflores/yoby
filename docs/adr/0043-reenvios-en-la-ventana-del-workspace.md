# ADR-0043: Reenvíos en una pestaña de la ventana del workspace

- **Estado:** Reemplazado en parte por [ADR-0045](./0045-control-del-workspace.md)
- **Fecha:** 2026-12-27

## Contexto

Reenviar un puerto (ADR-0030) es un proceso de larga vida que alguien tiene que sostener y dejar cortar. El manager se usa un rato y se cierra, así que no sirve para eso. El lugar natural es el panel del workspace, que todavía no existe. Mientras tanto, abrir una ventana del escritorio por cada reenvío las multiplica sin orden. kitty tiene control remoto por un socket propio de cada proceso (`--listen-on`), y cada ventana de un workspace es su propio proceso de kitty. ghostty no tiene control remoto en Linux.

## Opciones Consideradas

1. **Una ventana nueva por reenvío** — No necesita nada de la terminal / llena el escritorio; se probó en vivo y se descartó.
2. **Una pestaña en la ventana del workspace, con el control remoto de kitty** — Queda junto al workspace, con su nombre, y se cierra con él / solo kitty; la ventana tiene que abrirse con el socket, así que las ya abiertas se reabren una vez.
3. **En segundo plano, sostenido por yoby** — Sin ventanas / exige un supervisor que liste y corte los reenvíos: es el trabajo del panel.

## Decisión

Elegimos la **opción 2**, como paso hasta que exista el panel del workspace, que es quien debe administrar los reenvíos y los túneles.

- **El socket:** con kitty, `yoby open` lanza la ventana con `--listen-on unix:$XDG_RUNTIME_DIR/yoby/kitty/<ws>-{kitty_pid}.sock` y `allow_remote_control=socket-only`. El PID en el nombre evita chocar con un socket viejo o con otra ventana del mismo workspace. Sin `XDG_RUNTIME_DIR` no hay socket.
- **La pestaña:** `yoby forward --window` busca un socket vivo del workspace (el más reciente que acepta conexiones; borra los muertos). Con él, enfoca la pestaña del reenvío si ya existe (título `reenvío <puertos>`) o abre una nueva con `kitty @ launch --type=tab`. Sin socket, falla con `forward.no_window` y pide abrir, o reabrir, la ventana del workspace.
- **Se levanta al caerse:** la pestaña corre `yoby forward --keep`. Si el reenvío termina con error, lo muestra, espera unos segundos y vuelve a empezar, con los mismos puertos locales que tuvo. Ctrl+C o cerrar la pestaña lo terminan.
- **ghostty:** sin control remoto, `--window` abre una ventana aparte con la clase del workspace, como antes, también con `--keep`.

## Consecuencias

- **Positivas:** un reenvío queda dentro de la ventana de su workspace, con un nombre que lo identifica, y no se duplica: pedirlo otra vez lo enfoca.
- **Negativas / Trade-offs:** cualquier proceso del mismo usuario en el host puede controlar esa ventana de kitty por su socket; el contenedor no lo ve, porque no se monta. Las ventanas abiertas antes de esta versión no tienen socket y se reabren una vez. En ghostty sigue siendo una ventana aparte. Cuando exista el panel del workspace, este ADR se reemplaza.
