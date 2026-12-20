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
`yoby send <archivo>…` SHALL copiar cada archivo regular a `/workspace/inbox/` del workspace, en local y en remoto, con el nombre original reducido a letras, dígitos, `.`, `_` y `-`. Si ese nombre ya existe, SHALL usar otro libre agregando `-1`, `-2`… antes de la extensión. MUST NOT sobrescribir, seguir enlaces ni escribir fuera de `inbox/`. Una carpeta o un archivo que falta MUST fallar con `send.invalid_file` antes de enviar nada.

#### Scenario: Nombre libre
- **WHEN** el usuario ejecuta `yoby send "mi captura.png"` y `inbox/` ya tiene `mi-captura.png`
- **THEN** el archivo queda como `/workspace/inbox/mi-captura-1.png` y `mi-captura.png` no cambia

#### Scenario: Enlace plantado en inbox
- **WHEN** un proceso del contenedor dejó en `inbox/` un enlace `nota.txt` hacia un archivo del target, y el usuario ejecuta `yoby send nota.txt`
- **THEN** el archivo queda como `nota-1.txt` y el destino del enlace no cambia

#### Scenario: Carpeta
- **WHEN** el usuario ejecuta `yoby send foto.png docs/`, donde `docs/` es una carpeta
- **THEN** el comando falla con `send.invalid_file` y no envía ningún archivo

### Requirement: Enviar el portapapeles del host
Sin archivos, `yoby send` SHALL leer la selección `CLIPBOARD` del host: `wl-paste` con `WAYLAND_DISPLAY`, o `xclip -selection clipboard` con `DISPLAY`. Con una lista solo de `file://`, SHALL enviar esos archivos tras la confirmación del requisito siguiente. Si no, con una imagen, SHALL enviarla sin confirmar como `clipboard-<fecha>-<hora>.<ext>`. Sin ninguna falla con `clipboard.empty`, y sin portapapeles accesible con `clipboard.unavailable`.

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
