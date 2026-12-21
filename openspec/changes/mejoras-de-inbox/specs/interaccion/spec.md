## MODIFIED Requirements

### Requirement: Enviar archivos
`yoby send <archivo>…` SHALL copiar cada archivo regular a `/workspace/inbox/` del workspace, en local y en remoto, con el nombre original reducido a letras, dígitos, `.`, `_` y `-`. Si ese nombre está ocupado y el contenido no se reusa, SHALL usar otro libre con `-1`, `-2`… antes de la extensión. MUST NOT sobrescribir, seguir enlaces ni escribir fuera de `inbox/`. Una carpeta o un archivo que falta MUST fallar con `send.invalid_file` antes de enviar nada.

#### Scenario: Nombre libre
- **WHEN** el usuario ejecuta `yoby send "mi captura.png"`, `inbox/` ya tiene `mi-captura.png` con otro contenido y ningún archivo reusable con el mismo
- **THEN** el archivo queda como `/workspace/inbox/mi-captura-1.png` y `mi-captura.png` no cambia

#### Scenario: Enlace plantado en inbox
- **WHEN** un proceso del contenedor dejó en `inbox/` un enlace `nota.txt` hacia un archivo del target, y el usuario ejecuta `yoby send nota.txt`
- **THEN** el archivo queda como `nota-1.txt` y el destino del enlace no cambia

#### Scenario: Carpeta
- **WHEN** el usuario ejecuta `yoby send foto.png docs/`, donde `docs/` es una carpeta
- **THEN** el comando falla con `send.invalid_file` y no envía ningún archivo

### Requirement: Enviar el portapapeles del host
Sin archivos, `yoby send` SHALL leer la selección `CLIPBOARD` del host: `wl-paste` con `WAYLAND_DISPLAY`, o `xclip -selection clipboard` con `DISPLAY`. Con una lista solo de `file://`, SHALL enviar esos archivos tras la confirmación del requisito siguiente. Si no, con una imagen, SHALL enviarla sin confirmar como `clipboard-<fecha>-<hora>.<ext>`, salvo contenido repetido. Sin ninguna falla con `clipboard.empty`, y sin portapapeles accesible con `clipboard.unavailable`.

#### Scenario: Captura de pantalla
- **WHEN** el portapapeles tiene solo una imagen PNG y el usuario ejecuta `yoby send`
- **THEN** la imagen queda en `/workspace/inbox/clipboard-<fecha>-<hora>.png` sin pedir confirmación

#### Scenario: Archivos copiados en el gestor de archivos
- **WHEN** el portapapeles tiene la lista `file:///home/u/a.pdf` y `file:///home/u/b.png`, el usuario ejecuta `yoby send` y confirma
- **THEN** quedan `/workspace/inbox/a.pdf` y `/workspace/inbox/b.png`

#### Scenario: Imagen copiada del navegador
- **WHEN** el portapapeles tiene una imagen PNG y una lista con una URL `https://`
- **THEN** `yoby send` envía la imagen

#### Scenario: X11
- **WHEN** no hay `WAYLAND_DISPLAY`, hay `DISPLAY`, y la selección `CLIPBOARD` tiene una imagen
- **THEN** `yoby send` la lee con `xclip -selection clipboard` y la envía

## ADDED Requirements

### Requirement: Contenido repetido en inbox
Si un archivo regular de primer nivel de `inbox/` que se puede leer ya tiene el contenido de uno enviado, `yoby send` SHALL reusarlo aunque tenga otro nombre, siempre que ese nombre sea solo de letras, dígitos, `.`, `_` y `-` y no empiece con `.`: no queda copia nueva y se usa su ruta. En un envío, cada contenido SHALL tener una sola ruta. yoby MUST NOT modificar ni borrar un archivo que ya estaba, ni seguir enlaces. La salida y `--json` SHALL marcar los reusados.

#### Scenario: La misma captura dos veces
- **WHEN** el usuario pulsa `ctrl+alt+v` con una captura en el portapapeles, y vuelve a pulsarlo con la misma captura
- **THEN** `inbox/` tiene un solo archivo con ese contenido, y en las dos veces se pega su ruta

#### Scenario: Mismo contenido con otro nombre
- **WHEN** `inbox/` tiene `clipboard-20261220-101500.png`, y el usuario ejecuta `yoby send captura.png` con el mismo contenido
- **THEN** no queda `captura.png`, la ruta informada es `/workspace/inbox/clipboard-20261220-101500.png` y `--json` la marca como reusada

#### Scenario: Enlace con el mismo contenido
- **WHEN** un proceso del contenedor dejó en `inbox/` un enlace `foto.png` hacia un archivo del target con el mismo contenido que el enviado
- **THEN** yoby no reusa el enlace y crea el archivo con otro nombre

#### Scenario: Nombre que yoby no crearía
- **WHEN** un proceso del contenedor dejó en `inbox/` un archivo `mi foto.png` con el mismo contenido que el enviado
- **THEN** yoby no lo reusa: crea el archivo con su propio nombre, y la ruta pegada no tiene espacios ni saltos de línea

#### Scenario: Repetidos en un mismo envío
- **WHEN** el usuario ejecuta `yoby send a.png b.png`, y los dos tienen el mismo contenido, que no está en `inbox/`
- **THEN** queda solo `/workspace/inbox/a.png`, y esa ruta aparece una sola vez

#### Scenario: Dos iguales ya en inbox
- **WHEN** `inbox/` ya tiene `a.png` y `b.png` con el mismo contenido, y el usuario ejecuta `yoby send a.png b.png` con ese contenido
- **THEN** los dos se informan con la misma ruta `/workspace/inbox/a.png`, que aparece una sola vez

#### Scenario: Primer envío de un contenido
- **WHEN** `inbox/` está vacía y el usuario ejecuta `yoby send foto.png`
- **THEN** queda `/workspace/inbox/foto.png`, no marcado como reusado

### Requirement: Envío fallido con contenido repetido
Si falla la escritura de un envío, `yoby send` SHALL borrar todo lo que ese envío creó en `inbox/`, también un archivo que otras entradas del mismo envío reusaron, y MUST NOT borrar ni modificar lo que ya estaba. Si no puede descartar una copia repetida, SHALL fallar con `send.failed` sin informar un reuso. Un corte de la conexión al pegar las rutas, cuando la escritura ya terminó, conserva lo enviado.

#### Scenario: Envío que falla después de un reuso
- **WHEN** `yoby send a.png b.png` reusa para `a.png` un archivo que ya estaba en `inbox/` y falla al copiar `b.png`
- **THEN** el archivo reusado sigue en `inbox/` sin cambios, y no queda nada creado por ese envío

#### Scenario: Reuso dentro del envío y fallo
- **WHEN** `yoby send a.png b.png c.png` crea `a.png`, `b.png` tiene su mismo contenido y la copia de `c.png` falla
- **THEN** no queda `a.png` ni nada creado por ese envío

### Requirement: Workspace de inbox
`yoby inbox list` y `yoby inbox clean` SHALL actuar sobre el workspace que reciben como argumento, o el de `YOBY_WORKSPACE` si no reciben ninguno, en el target del workspace en el catálogo. Sin ninguno, MUST fallar con código 1 y `workspace.not_specified`. SHALL funcionar con el contenedor detenido o ausente. Sin la carpeta `inbox/`, `list` devuelve una lista vacía y `clean` no borra nada.

#### Scenario: Contenedor detenido
- **WHEN** el contenedor de `api-fix` está detenido y el usuario ejecuta `yoby inbox list api-fix`
- **THEN** el comando lista los archivos de `inbox/` de `api-fix`

#### Scenario: Workspace por la ventana
- **WHEN** el usuario ejecuta `yoby inbox list` con `YOBY_WORKSPACE=api-fix`
- **THEN** el comando lista `inbox/` de `api-fix`

### Requirement: Listar inbox
`yoby inbox list` SHALL mostrar cada archivo regular de primer nivel de `inbox/`, con su ruta en el contenedor, su tamaño y su fecha de modificación, del más nuevo al más viejo. SHALL omitir las carpetas, los enlaces y lo que no sea un archivo regular, y MUST NOT seguir enlaces. Un nombre con caracteres de control SHALL mostrarse escapado en el texto, sin alterar la terminal; `--json` SHALL informar el nombre real. No toma la exclusión del workspace.

#### Scenario: Listar
- **WHEN** `inbox/` tiene `foto.png` y `notas.txt`, y una carpeta `tmp/`, y el usuario ejecuta `yoby inbox list api-fix --json`
- **THEN** la salida trae `/workspace/inbox/foto.png` y `/workspace/inbox/notas.txt` con su tamaño y su fecha, y no trae `tmp/`

#### Scenario: Nombre con un salto de línea
- **WHEN** un proceso del contenedor dejó en `inbox/` un archivo cuyo nombre tiene un salto de línea, y el usuario ejecuta `yoby inbox list api-fix`
- **THEN** ese nombre aparece en una sola línea, con el salto escapado

### Requirement: Limpiar inbox
`yoby inbox clean` SHALL borrar los archivos regulares de primer nivel de `inbox/` modificados hace más de 7 días. `--older-than <n>d|h|m` SHALL cambiar el plazo y `--all` SHALL borrar todos; los dos juntos, o un plazo inválido, MUST fallar como error de uso. SHALL tomar la exclusión del workspace (`workspace.busy`). MUST NOT seguir enlaces, borrar carpetas ni borrar fuera de `inbox/`.

#### Scenario: Plazo inválido
- **WHEN** el usuario ejecuta `yoby inbox clean api-fix --older-than 7x`
- **THEN** el comando falla como error de uso y no borra nada

#### Scenario: Otro comando en curso
- **WHEN** `yoby send --workspace api-fix foto.png` está en curso y el usuario ejecuta `yoby inbox clean api-fix --yes`
- **THEN** el comando falla con `workspace.busy` sin borrar nada

#### Scenario: Plazo por defecto
- **WHEN** `inbox/` tiene `vieja.png`, modificada hace 10 días, y `nueva.png`, de hoy, y el usuario ejecuta `yoby inbox clean api-fix --yes`
- **THEN** se borra `vieja.png` y `nueva.png` sigue

#### Scenario: Todo
- **WHEN** el usuario ejecuta `yoby inbox clean api-fix --all --yes`
- **THEN** no queda ningún archivo regular de primer nivel en `inbox/`

#### Scenario: Enlace plantado
- **WHEN** un proceso del contenedor dejó en `inbox/` un enlace viejo `datos` hacia un archivo del target, y el usuario ejecuta `yoby inbox clean api-fix --all --yes`
- **THEN** el destino del enlace no cambia

### Requirement: Borrado parcial de inbox
Un archivo que ya no es el elegido cuando `yoby inbox clean` lo comprueba, justo antes de borrarlo, MUST NOT borrarse y SHALL informarse como omitido. Si algunos archivos no se pueden borrar, SHALL borrar los demás y fallar con `inbox.clean_failed`, informando los borrados, los omitidos y los fallidos; repetir el comando reintenta los que quedan.

#### Scenario: Archivo reemplazado
- **WHEN** después de elegir `vieja.png` para borrar, y antes de borrarla, un proceso del contenedor la reemplaza por otro archivo con el mismo nombre
- **THEN** yoby no lo borra y lo informa como omitido

#### Scenario: Fallo parcial
- **WHEN** `inbox clean --all --yes` borra `a.png` pero no puede borrar `b.png`
- **THEN** el comando falla con `inbox.clean_failed`, informa `a.png` como borrado y `b.png` como fallido, y repetirlo intenta borrar `b.png`

### Requirement: Confirmación de la limpieza
Sin `--yes`, con terminal interactiva, `yoby inbox clean` SHALL mostrar los archivos, con los nombres escapados como en `inbox list`, y su tamaño total, y preguntar antes de borrar; si el usuario no confirma, falla con `inbox.cancelled` sin borrar nada. Sin `--yes`, sin terminal o con `--json`, SHALL informar qué borraría sin borrar nada. Con `--yes` SHALL borrar sin preguntar. La salida y `--json` SHALL informar los archivos y si se borraron.

#### Scenario: Sin confirmar
- **WHEN** el usuario ejecuta `yoby inbox clean api-fix --json` sin `--yes`
- **THEN** la salida trae los archivos que se borrarían, marcados como no borrados, y `inbox/` no cambia

#### Scenario: El usuario no confirma
- **WHEN** el usuario ejecuta `yoby inbox clean api-fix` en una terminal y responde que no
- **THEN** el comando falla con `inbox.cancelled` y `inbox/` no cambia

### Requirement: Recibir al portapapeles
`yoby receive --clipboard` SHALL guardar el archivo como `yoby receive` y dejarlo en la selección `CLIPBOARD` del host: una imagen PNG, JPEG, GIF, WebP o BMP, reconocida por su contenido, con sus bytes y su tipo; otro archivo, como `text/uri-list` con su ruta `file://`. Sin portapapeles, MUST fallar con `clipboard.unavailable`, con el archivo guardado y su ruta en el mensaje. La salida y `--json` SHALL informar el tipo.

#### Scenario: Una imagen
- **WHEN** el usuario ejecuta `yoby receive --clipboard --workspace api-fix out.png` en `~/Descargas`
- **THEN** queda `~/Descargas/out.png`, y el portapapeles tiene sus bytes como `image/png`

#### Scenario: Otro archivo
- **WHEN** el usuario ejecuta `yoby receive --clipboard informe.pdf` en `~/Descargas`
- **THEN** queda `~/Descargas/informe.pdf`, y el portapapeles tiene `file:///home/u/Descargas/informe.pdf` como `text/uri-list`

#### Scenario: Sin portapapeles
- **WHEN** no hay `wl-copy` ni `xclip`, y el usuario ejecuta `yoby receive --clipboard out.png`
- **THEN** el comando falla con `clipboard.unavailable`, `out.png` queda guardado y el mensaje dice dónde
