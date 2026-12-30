# Design

## Context

Ver [proposal.md](./proposal.md). Lo que sigue vigente después de archivar está en el [ADR-0048](../../../../docs/adr/0048-vista-previa-y-acciones-del-inbox.md).

- La sección `inbox` del control ya es la pestaña de la ficha: comparte su modelo, sus filas y sus ventanas.
- La TUI ya dibuja imágenes (íconos) y tiene un selector con un modo para elegir un archivo, hecho para llaves SSH.
- `send` y `receive` nunca se llamaron desde la TUI. Su `ssh` propio (`internal/sys/remote/transfer.go`) no pasa `BatchMode=yes`, así que preguntaría en la terminal que ocupa la TUI.

## Goals / Non-Goals

**Goals:** una sola implementación para la ficha y el control, y que la TUI siga sin lógica propia.

**Non-Goals:** un visor con desplazamiento, y precargar las vistas previas de los archivos vecinos.

## Decisions

1. **`commands.InboxPreview`** recibe el `InboxFile` elegido y devuelve su clase (`image`, `text` u `other`), el tipo, el tamaño y el contenido listo para mostrar: la imagen decodificada o las líneas escapadas. Usa una operación nueva del puerto, `ReadInbox(raíz, workspace, entrada, tope)`, y la llama otra vez con el tope de las imágenes solo si las firmas dicen que lo es. Un archivo que cambió falla con `inbox.changed`.
2. **`commands.InboxCopyPath`** resuelve las dos rutas. La local en un target local sale de la raíz del target, después de comprobar que el archivo sigue ahí. En uno remoto llama a `receive --downloads`. La TUI no distingue local de remoto.
3. **Subir en dos pasos.** `commands.HostClipboard` dice qué hay: archivos con su ruta real, o una imagen. `SendOptions` suma tres campos que la CLI no expone, como `InboxOptions.Files`: la lista ya confirmada, que se abre sin seguir enlaces; «solo una imagen», que falla si el portapapeles ya tiene otra cosa; y «sin entregar las rutas». *Alternativa:* una función de confirmación que `send` llame a mitad de camino. Bloquearía el comando mientras la TUI espera al usuario.
4. **El archivo que da el selector** va por `SendOptions.Files`. El modo de archivos oculta los `.pub`: eso pasa a ser una opción que solo usa la llave SSH.
5. **Pedidos de la vista previa.** Se piden 150 ms después de la última tecla, con un número de pedido que descarta las respuestas viejas y cancela el anterior. Las ya vistas se guardan mientras dura la visita, por la identidad del archivo, hasta 20.
6. **Disposición.** Con 60 celdas o más para la pestaña, la vista previa va al lado, con la mitad del ancho. Con menos, debajo, si la lista conserva 4 filas y a ella le quedan 6. Si no, no hay. La ficha ocupa 9/20 de la terminal, así que al lado se ve desde unas 145 columnas; el control usa todo el ancho.
7. **Teclas.** `⏎` abrir, `y` ruta interna, `Y` ruta local, `u` subir, `p` subir el portapapeles, y el menú con todas. En la ficha, `c` ya va a las cuentas: ahí limpiar queda solo en el menú.
8. **`t` después de una acción** repite esa acción cediendo la terminal, con el mecanismo que ya usa el control.

## Risks / Trade-offs

- [Cada vista previa remota abre una conexión] → la espera de 150 ms, la caché de la visita, y la conexión maestra de SSH si el usuario la tiene.
- [Una imagen hecha para agotar la memoria] → los topes del ADR se comprueban con el encabezado, antes de decodificar.
- [`⏎` en la ficha deja de limpiar] → la barra lo dice, y abrir no borra nada.
- [Una copia de yoby vieja en el target no conoce la lectura nueva] → cada versión del host usa su propia copia, como hoy.
