# interaccion Specification

## Purpose

Lleva contenido entre el host personal y el workspace sin salir de la terminal: copiar desde el workspace al portapapeles del host, enviar archivos o el portapapeles del host a `inbox/` del workspace con sus rutas pegadas en la sesión, y traer archivos del workspace al host, en local y en remoto.

## Requirements

### Requirement: Copiar al portapapeles del host
Con la configuración de zellij de la imagen, o una del perfil que no desactive la copia, lo que el usuario selecciona en zellij SHALL llegar al portapapeles del host por OSC 52, en un target local y en uno remoto. Lo mismo SHALL valer para un programa del workspace que emite OSC 52, como micro con `"clipboard": "terminal"`. La ventana que abre yoby, en kitty o en ghostty, SHALL permitir que la sesión escriba en el portapapeles del host y MUST NOT permitir que lo lea.

#### Scenario: Copiar en local
- **WHEN** el usuario selecciona texto en la sesión de zellij de un workspace de un target local
- **THEN** ese texto queda en el portapapeles del host

#### Scenario: Copiar en remoto desde un programa
- **WHEN** un programa de un workspace de un target remoto escribe un OSC 52 con un texto, dentro de la sesión de zellij
- **THEN** ese texto queda en el portapapeles del host

#### Scenario: El workspace pide leer el portapapeles
- **WHEN** un proceso del workspace envía una petición OSC 52 de lectura a la ventana de yoby, en kitty o en ghostty
- **THEN** la terminal no le responde con el contenido del portapapeles

### Requirement: Workspace de send y receive
`yoby send` y `yoby receive` SHALL actuar sobre el workspace de `--workspace <ws>`, o de `YOBY_WORKSPACE` si no se indica, en el target del workspace en el catálogo. Sin ninguno, MUST fallar con código 1 y `workspace.not_specified`. SHALL tomar la exclusión del workspace hasta terminar: con otro comando en curso falla con `workspace.busy`. Con el contenedor ausente, ajeno a esa raíz o no listo, MUST fallar como `yoby attach`, sin escribir nada.

#### Scenario: Workspace por la ventana
- **WHEN** el usuario ejecuta `yoby send foto.png` con `YOBY_WORKSPACE=api-fix` y sin `--workspace`
- **THEN** el archivo va al workspace `api-fix`, en su target

#### Scenario: Sin workspace
- **WHEN** el usuario ejecuta `yoby send foto.png` sin `--workspace` ni `YOBY_WORKSPACE`
- **THEN** el comando falla con código 1 y `error.code` vale `workspace.not_specified`

#### Scenario: Otro comando en curso
- **WHEN** `yoby open --recreate api-fix` está en curso y el usuario ejecuta `yoby send --workspace api-fix foto.png`
- **THEN** el comando falla con `workspace.busy` sin escribir nada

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

### Requirement: Confirmación de archivos del portapapeles
Los archivos de una lista del portapapeles MUST NOT enviarse sin que el usuario confirme en el host la lista con sus rutas reales, porque un programa del workspace puede escribir esa lista. Con terminal interactiva, `yoby send` SHALL preguntar en ella. Sin terminal, SHALL usar una notificación con botones Enviar y Cancelar. Cancelar falla con `send.cancelled` sin enviar nada. Sin una forma de confirmar, falla con `send.confirmation_unavailable` y sugiere `yoby send <archivo>`.

#### Scenario: Lista escrita por el workspace
- **WHEN** un programa del workspace dejó en el portapapeles la lista `file:///home/u/.ssh/id_ed25519` junto a una imagen PNG, y el usuario pulsa `ctrl+alt+v`
- **THEN** aparece la confirmación con `/home/u/.ssh/id_ed25519`, y si el usuario cancela, no se envía nada

#### Scenario: Sin forma de confirmar
- **WHEN** el portapapeles tiene una lista de archivos, no hay terminal interactiva y el escritorio no muestra notificaciones con botones
- **THEN** el comando falla con `send.confirmation_unavailable` sin enviar nada

### Requirement: Rutas en la sesión
Tras enviar, `yoby send` SHALL escribir las rutas, separadas y seguidas por un espacio y sin Enter, en el panel con foco de la sesión de zellij del workspace. Solo si la sesión existe, tiene un único cliente conectado y el destino no es ambiguo: con `YOBY_LANE` o una ventana de lane lo es. Si no, SHALL dejarlas en el portapapeles del host, y sin portapapeles solo las informa. La salida y `--json` SHALL informar las rutas y dónde quedaron.

#### Scenario: Con la ventana conectada
- **WHEN** la ventana de `api-fix` es el único cliente conectado y el usuario envía `foto.png`
- **THEN** en el panel con foco aparece `/workspace/inbox/foto.png ` sin ejecutarse

#### Scenario: Sin cliente conectado
- **WHEN** nadie está conectado a la sesión de `api-fix` y el usuario ejecuta `yoby send --workspace api-fix foto.png`
- **THEN** el comando muestra `/workspace/inbox/foto.png` y esa ruta queda en el portapapeles del host

#### Scenario: Dos clientes conectados
- **WHEN** la sesión de `api-fix` tiene dos clientes conectados, desde dos hosts, y el usuario envía `foto.png`
- **THEN** la ruta queda en el portapapeles del host y no se escribe en la sesión

#### Scenario: Sin cliente ni portapapeles
- **WHEN** nadie está conectado, no hay `wl-copy` ni `xclip`, y el usuario envía `foto.png`
- **THEN** el comando termina bien e informa `/workspace/inbox/foto.png` en la salida y en `--json`

### Requirement: Recibir archivos
`yoby receive <ruta> [<destino>]` SHALL traer al host un archivo regular del contenedor, leído como su usuario. Una ruta relativa parte de `/workspace`. Sin destino va a la carpeta actual, y en una carpeta, dentro. El archivo final MUST aparecer solo completo, con su tamaño comprobado, y MUST NOT reemplazar uno existente (`receive.exists`). Una ruta que falta o no es un archivo regular falla con `receive.invalid_file`.

#### Scenario: Traer un archivo
- **WHEN** el usuario ejecuta `yoby receive --workspace api-fix repositories/api/out.png` en `~/Descargas`
- **THEN** queda `~/Descargas/out.png` con el mismo contenido

#### Scenario: Destino ocupado
- **WHEN** el usuario ejecuta `yoby receive out.png informe.png` y `informe.png` ya existe en el host
- **THEN** el comando falla con `receive.exists` e `informe.png` no cambia

#### Scenario: Corte a la mitad
- **WHEN** la conexión con el target remoto se corta durante `yoby receive video.mp4`
- **THEN** el comando falla con `target.ssh_failed`, no queda `video.mp4` en el host, y repetir el comando lo trae

### Requirement: Atajo de envío en kitty
La ventana de kitty que abre yoby SHALL traer el atajo `ctrl+alt+v`, que ejecuta en segundo plano `yoby send --notify` con el binario que abrió la ventana, sin modificar la configuración de kitty del usuario. Con `--notify`, el resultado y los errores SHALL mostrarse como notificación del escritorio si `notify-send` está disponible.

#### Scenario: Pegar una captura con el atajo
- **WHEN** el portapapeles tiene una imagen y el usuario pulsa `ctrl+alt+v` en la ventana de kitty de `api-fix`
- **THEN** la imagen queda en `/workspace/inbox/` de `api-fix` y su ruta aparece en el panel con foco

#### Scenario: Error con el atajo
- **WHEN** el portapapeles está vacío y el usuario pulsa `ctrl+alt+v`
- **THEN** aparece una notificación con el error `clipboard.empty`

### Requirement: Envío desde la ventana activa
`yoby send --active-window` SHALL tomar el workspace de la clase de la ventana activa de Hyprland (`dev.yoby.ws-<ws>`), para un atajo del escritorio del usuario, por ejemplo con ghostty. Una ventana cuyo título no es el de la ventana principal (`yoby · <ws>`) cuenta como una ventana de lane. Si la ventana activa no es de yoby, SHALL terminar con código 0 sin hacer nada. Sin Hyprland, falla con `window.unavailable`. yoby MUST NOT modificar la configuración de Hyprland.

#### Scenario: Ventana de ghostty de un workspace
- **WHEN** la ventana activa es la de ghostty de `api-fix` y se ejecuta `yoby send --active-window`
- **THEN** el portapapeles se envía a `api-fix`

#### Scenario: Ventana de una lane
- **WHEN** la ventana activa tiene la clase `dev.yoby.ws-api-fix` y el título `yoby · api-fix · ui`
- **THEN** el portapapeles se envía a `api-fix` y las rutas quedan en el portapapeles del host

#### Scenario: Ventana ajena
- **WHEN** la ventana activa es un navegador y se ejecuta `yoby send --active-window`
- **THEN** el comando termina con código 0 sin enviar nada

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
