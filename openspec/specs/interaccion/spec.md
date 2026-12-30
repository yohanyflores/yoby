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
`yoby send` y `yoby receive` SHALL actuar sobre el workspace de `--workspace <ws>`, o de `YOBY_WORKSPACE` si no se indica, en su target del catálogo. Sin ninguno, MUST fallar con código 1 y `workspace.not_specified`. SHALL tomar la exclusión del workspace hasta terminar (`receive --open` la suelta antes de abrir): con otro comando en curso falla con `workspace.busy`. Con el contenedor ausente, ajeno a esa raíz o no listo, MUST fallar como `yoby attach`, sin escribir nada.

#### Scenario: Workspace por la ventana
- **WHEN** el usuario ejecuta `yoby send foto.png` con `YOBY_WORKSPACE=api-fix` y sin `--workspace`
- **THEN** el archivo va al workspace `api-fix`, en su target

#### Scenario: Sin workspace
- **WHEN** el usuario ejecuta `yoby send foto.png` sin `--workspace` ni `YOBY_WORKSPACE`
- **THEN** el comando falla con código 1 y `error.code` vale `workspace.not_specified`

#### Scenario: Otro comando en curso
- **WHEN** `yoby open --recreate api-fix` está en curso y el usuario ejecuta `yoby send --workspace api-fix foto.png`
- **THEN** el comando falla con `workspace.busy` sin escribir nada

#### Scenario: Notificación de receive --open esperando
- **WHEN** `yoby receive --downloads --open herramienta` muestra la notificación con botones y el usuario ejecuta `yoby send --workspace api-fix foto.png`
- **THEN** el envío no falla con `workspace.busy`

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
`yoby receive <ruta> [<destino>]` SHALL traer al host un archivo regular del contenedor, leído como su usuario. Una ruta relativa parte de `/workspace`, salvo una ruta señalada. Sin destino va a la carpeta actual, salvo con `--downloads`, y en una carpeta, dentro. El archivo final MUST aparecer solo completo, con su tamaño comprobado, y MUST NOT reemplazar uno existente (`receive.exists`). Una ruta que falta o no es un archivo regular falla con `receive.invalid_file`.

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

### Requirement: Abrir una ruta en el workspace
`yoby view [--workspace <ws>] [--in <lugar>] <ruta>[:<línea>[:<columna>]]` SHALL abrir un archivo regular del contenedor con el editor del workspace, en un panel nuevo de su sesión de zellij, en la línea indicada si la hay. El editor es `$VISUAL` o `$EDITOR` del entorno de mise del workspace, y si no hay ninguno, `nvim`, que trae la imagen. El workspace se elige como en `send` y `receive`, con la misma exclusión.

#### Scenario: Abrir en un panel flotante
- **WHEN** la ventana de `api-fix` es el único cliente y el usuario ejecuta `yoby view internal/commands/inbox.go:42` con `YOBY_WORKSPACE=api-fix`
- **THEN** en la sesión aparece un panel flotante con el editor en la línea 42 de ese archivo

#### Scenario: Archivo fuera de /workspace con el editor del workspace
- **WHEN** la configuración de mise del workspace define `EDITOR=micro` y el usuario ejecuta `yoby view /tmp/informe.txt`
- **THEN** `/tmp/informe.txt` se abre con `micro`

#### Scenario: Sin editor configurado
- **WHEN** ni la sesión ni el entorno de mise del workspace definen `VISUAL` ni `EDITOR`, y el usuario ejecuta `yoby view README.md`
- **THEN** `README.md` se abre con `nvim`

### Requirement: Lugar donde abre view
`--in` SHALL valer `floating`, `right`, `down` o `tab`. Sin `--in`, `yoby view` SHALL usar el lugar configurado para el workspace, que por defecto es `floating`. `right` y `down` abren junto al panel con foco, y `tab`, en una pestaña nueva con el nombre del archivo. Ningún lugar MUST cerrar ni reemplazar un panel que ya estaba.

#### Scenario: Abrir a la derecha
- **WHEN** el usuario ejecuta `yoby view --in right README.md`
- **THEN** el editor se abre en un panel nuevo a la derecha del panel con foco

### Requirement: Cuándo view no abre nada
`yoby view` MUST fallar sin cambiar la sesión en estos casos:
- La sesión no existe o no tiene exactamente un cliente conectado: `view.no_client`.
- Hay `YOBY_LANE`, o es una ventana de lane: `view.lane_unsupported`.
- El archivo es binario, con un byte nulo al principio: `view.binary`, y el mensaje sugiere descargarlo.

#### Scenario: Sin cliente conectado
- **WHEN** nadie está conectado a la sesión de `api-fix` y el usuario ejecuta `yoby view --workspace api-fix README.md`
- **THEN** el comando falla con `view.no_client` y la sesión no cambia

#### Scenario: Un archivo binario
- **WHEN** el usuario ejecuta `yoby view out/diagrama.png`
- **THEN** el comando falla con `view.binary` y la sesión no cambia

### Requirement: Editor que no abre
`yoby view` MUST fallar con `view.failed` si el editor elegido no está en el entorno de mise del workspace, si zellij no informa el panel o la pestaña nuevos, o si el panel ya no existe poco después de crearlo. MUST NOT informar éxito sin el editor abierto.

#### Scenario: Editor que no existe
- **WHEN** el entorno de mise del workspace define `EDITOR=editor-no-instalado` y el usuario ejecuta `yoby view README.md`
- **THEN** el comando falla con `view.failed` y no queda ningún panel nuevo en la sesión

### Requirement: Rutas señaladas
En `yoby view`, y en `yoby receive` con `--from-pane` o `--from-clipboard`, una ruta señalada SHALL resolverse en el contenedor. Una ruta absoluta se usa tal cual. Una relativa se busca en la carpeta del panel con foco del único cliente de la sesión, si lo hay y no es una lane: si ahí es un archivo regular, se usa ese. Si no, se busca dentro de cada repositorio del workspace. La excepción es `yoby receive` lanzado desde el tab de un worktree enfocado: ahí una ruta relativa MUST fallar con código 1 y `path.ambiguous`, pidiendo la ruta absoluta, sin buscar en la copia principal.

#### Scenario: Relativa a la carpeta del panel
- **WHEN** el panel con foco está en `/workspace/repositories/api` y el usuario ejecuta `yoby view internal/x.go`
- **THEN** se abre `/workspace/repositories/api/internal/x.go`

#### Scenario: Relativa encontrada en un repositorio
- **WHEN** el panel con foco está en `/workspace` y solo el repositorio `api` tiene `internal/x.go`
- **THEN** `yoby view internal/x.go` abre `/workspace/repositories/api/internal/x.go`

#### Scenario: La carpeta del panel gana a los repositorios
- **WHEN** el panel con foco está en `/workspace/repositories/api`, y `api` y `web` tienen `README.md`
- **THEN** `yoby view README.md` abre `/workspace/repositories/api/README.md`

#### Scenario: Relativa desde el tab de un worktree
- **WHEN** el usuario está en el tab `fix-login`, `worktrees/fix-login/api/informe.pdf` y `repositories/api/informe.pdf` existen, y el atajo lanza `yoby receive --from-pane` con `informe.pdf` señalado
- **THEN** el comando falla con código 1 y `path.ambiguous`, y no trae ningún archivo

#### Scenario: Absoluta desde el tab de un worktree
- **WHEN** el usuario está en el tab `fix-login` y el atajo lanza `yoby receive --from-clipboard` con `/workspace/worktrees/fix-login/api/informe.pdf` copiado
- **THEN** trae ese archivo

#### Scenario: Relativa del portapapeles desde el tab de un worktree
- **WHEN** el usuario está en el tab `fix-login`, `worktrees/fix-login/api/informe.pdf` y `repositories/api/informe.pdf` existen, y el atajo lanza `yoby receive --from-clipboard` con `informe.pdf` copiado
- **THEN** el comando falla con código 1 y `path.ambiguous`, y no trae ningún archivo

### Requirement: Ruta señalada que no se resuelve
Si ningún candidato de una ruta señalada es un archivo regular, MUST fallar con `path.not_found`. Si en los repositorios lo es más de uno, MUST fallar con `path.ambiguous`, nombrando los candidatos.

#### Scenario: Dos repositorios con la misma ruta
- **WHEN** los repositorios `api` y `web` tienen `README.md` y el panel con foco está en `/workspace`
- **THEN** `yoby view README.md` falla con `path.ambiguous` y nombra las dos rutas

#### Scenario: Ruta que no existe
- **WHEN** el usuario ejecuta `yoby receive --from-pane --downloads no/existe.txt`
- **THEN** el comando falla con `path.not_found` sin escribir nada en el host

### Requirement: Línea en una ruta señalada
En una ruta señalada, un sufijo `:<línea>` o `:<línea>:<columna>` de dígitos SHALL separarse de la ruta antes de resolverla, y `yoby view` SHALL abrir en esa línea. Si el nombre completo, con el sufijo, existe como archivo regular, SHALL ganar el nombre completo.

#### Scenario: Ruta con línea
- **WHEN** el usuario ejecuta `yoby view internal/x.go:12:3`
- **THEN** se abre `internal/x.go` en la línea 12

#### Scenario: Nombre con dos puntos
- **WHEN** existe el archivo `notas:12` y el usuario ejecuta `yoby view notas:12`
- **THEN** se abre el archivo `notas:12`

### Requirement: Ruta desde el portapapeles del host
Con `--from-clipboard`, `yoby view` y `yoby receive` SHALL tomar la ruta señalada del texto de la selección `CLIPBOARD` del host, en vez del argumento. Un portapapeles vacío falla con `clipboard.empty`, y sin portapapeles con `clipboard.unavailable`. Un argumento junto con `--from-clipboard` es un error de uso.

#### Scenario: Ruta copiada desde yazi
- **WHEN** el portapapeles del host tiene `/workspace/repositories/api/out.png` y el usuario ejecuta `yoby receive --from-clipboard --downloads` con `YOBY_WORKSPACE=api-fix`
- **THEN** ese archivo queda en la carpeta de descargas de `api-fix`

### Requirement: Forma de la ruta del portapapeles
Antes de conectarse al target o leer el catálogo, y quitando un salto de línea final, el texto del portapapeles MUST tener forma de ruta: una sola línea sin caracteres de control ni separadores de línea o párrafo de Unicode (U+2028, U+2029), de 4096 bytes o menos, y con una `/` o una extensión (`.algo`) en el nombre. Si no, MUST fallar con `path.invalid` sin enviar el texto a ningún lado ni repetirlo en el mensaje.

#### Scenario: Texto que no es una ruta
- **WHEN** el portapapeles tiene `hunter2` o un texto de dos líneas, y el usuario ejecuta `yoby view --from-clipboard`
- **THEN** el comando falla con `path.invalid` sin conectarse al target, y el mensaje no incluye el texto

### Requirement: Lo copiado no se repite
Si el texto del portapapeles tiene forma de ruta pero no se encuentra o es ambiguo, el mensaje y la notificación MUST NOT repetirlo.

#### Scenario: Ruta copiada que no existe
- **WHEN** el portapapeles tiene `dato/prueba`, que no está en el workspace, y el usuario ejecuta `yoby receive --from-clipboard --downloads --notify`
- **THEN** el comando falla con `path.not_found`, y ni el mensaje ni la notificación incluyen `dato/prueba`

### Requirement: Descargar al host
Con `--downloads`, `yoby receive` SHALL guardar el archivo en la carpeta de descargas del workspace, y la crea si falta. Por defecto es `<descargas>/yoby/<ws>`, donde `<descargas>` es `XDG_DOWNLOAD_DIR` de `~/.config/user-dirs.dirs` o, si no está, `~/Downloads`. Si el nombre está ocupado, SHALL usar otro libre con `-1`, `-2`… antes de la extensión, y MUST NOT reemplazar ningún archivo. Un `<destino>` junto con `--downloads` es un error de uso.

#### Scenario: Primera descarga
- **WHEN** el usuario ejecuta `yoby receive --downloads out.png` en `api-fix`, y `XDG_DOWNLOAD_DIR` es `~/Descargas`
- **THEN** queda `~/Descargas/yoby/api-fix/out.png`

#### Scenario: Nombre ocupado
- **WHEN** ya existe `~/Descargas/yoby/api-fix/out.png` y el usuario vuelve a ejecutar `yoby receive --downloads out.png`
- **THEN** queda `~/Descargas/yoby/api-fix/out-1.png` y `out.png` no cambia

### Requirement: Abrir en el host
Con `--open`, `yoby receive` SHALL abrir con su visor, con `xdg-open`, el archivo ya guardado si su contenido es de un tipo de esta lista y su extensión corresponde a ese tipo: imagen PNG, JPEG, GIF, WebP o BMP; PDF; audio MP3, OGG, FLAC o WAV; video MP4, WebM o MKV. Si no se puede abrir, MUST fallar con `open.failed`, con la ruta del archivo guardado en el mensaje. La salida y `--json` SHALL informar cómo se abrió: `viewer`, `text`, `image` o `none`.

#### Scenario: Una imagen
- **WHEN** el usuario ejecuta `yoby receive --downloads --open out.png` y `out.png` es un PNG
- **THEN** el archivo queda descargado y se abre con `xdg-open`

### Requirement: Texto abierto como texto
Con `--open`, un archivo de texto en UTF-8 sin bytes nulos que no es de un tipo con visor SHALL abrirse con la aplicación de `text/plain` del escritorio, sea cual sea su extensión, y MUST NOT abrirse con `xdg-open` ni con un navegador. Un tipo con visor va con su visor aunque su contenido sea texto, como un PDF solo en ASCII.

#### Scenario: Un script
- **WHEN** el usuario ejecuta `yoby receive --downloads --open deploy.sh`
- **THEN** el archivo queda descargado sin permiso de ejecución, como mucho con `0644`, y se abre con la aplicación de `text/plain`, nunca con `xdg-open`

### Requirement: SVG como imagen
Con `--open`, un archivo de texto con extensión `.svg` SHALL abrirse con la aplicación de `image/png` del escritorio (`gtk-launch`), y MUST NOT abrirse con `xdg-open` ni con la de `image/svg+xml`, que suele ser un navegador. Si la de `image/png` es un navegador (categoría `WebBrowser` en su `.desktop`) o no existe, MUST NOT abrirse y se trata como un tipo que no se abre.

#### Scenario: Un SVG
- **WHEN** el usuario ejecuta `yoby receive --downloads --open logo.svg` y la aplicación de `image/png` es un visor de imágenes
- **THEN** el archivo queda descargado y se abre con ese visor, y la salida dice `image`

#### Scenario: SVG con un navegador para imágenes
- **WHEN** la aplicación de `image/png` del escritorio es un navegador y el usuario descarga `logo.svg` con `--open`
- **THEN** no se abre, y una notificación ofrece abrirlo como texto o mostrar la carpeta

### Requirement: Tipos que no se abren en el host
Con `--open`, un archivo que no es texto ni está en la lista de tipos con visor MUST NOT abrirse, aunque su extensión parezca la de un tipo con visor: un ejecutable, un `.jar`, un comprimido, un documento de oficina o un formato que no se reconoce. El archivo queda guardado, y una notificación SHALL decirlo y ofrecer los botones «Abrir como texto» y «Mostrar carpeta». Si el escritorio no muestra botones, solo se avisa.

#### Scenario: Un ejecutable
- **WHEN** el usuario ejecuta `yoby receive --downloads --open herramienta` y `herramienta` es un ELF
- **THEN** el archivo queda descargado sin abrirse, y una notificación ofrece abrirlo como texto o mostrar la carpeta

#### Scenario: Extensión que no coincide
- **WHEN** el archivo `foto.desktop` tiene el contenido de un PNG y el usuario lo descarga con `--open`
- **THEN** no se abre con `xdg-open`, y una notificación ofrece abrirlo como texto o mostrar la carpeta

### Requirement: Atajos de rutas en kitty
Salvo con un binario de ruta insegura, la ventana de kitty de yoby SHALL traer los atajos de rutas, que corren en segundo plano el binario que abrió la ventana, con `--notify` y sin tocar la configuración de kitty del usuario. Con hints, el usuario elige una ruta visible, que es la ruta señalada. Por defecto:
- `ctrl+alt+o`: `yoby view`, en el lugar configurado.
- `ctrl+alt+d`: `yoby receive --from-pane --downloads --open`.
- `ctrl+alt+c`: `yoby receive --from-pane --downloads --clipboard`.

#### Scenario: Abrir una ruta que imprimió un agente
- **WHEN** un agente imprimió `internal/x.go:12` en la ventana de kitty de `api-fix`, y el usuario pulsa `ctrl+alt+o` y elige esa ruta
- **THEN** el archivo se abre en un panel flotante, en la línea 12

### Requirement: Atajos de lugar en kitty
Salvo con un binario de ruta insegura, la ventana de kitty que abre yoby SHALL traer, con hints, los atajos para abrir en un lugar sin cambiar la configuración: `ctrl+alt+f` (`floating`), `ctrl+alt+right` (`right`), `ctrl+alt+down` (`down`) y `ctrl+alt+t` (`tab`), que ejecutan `yoby view --in <lugar>`.

#### Scenario: Abrir en una pestaña
- **WHEN** el usuario pulsa `ctrl+alt+t` en la ventana de `api-fix` y elige `README.md`
- **THEN** `README.md` se abre en una pestaña nueva de la sesión

### Requirement: Atajos desde el portapapeles en kitty
Salvo con un binario de ruta insegura, la ventana de kitty que abre yoby SHALL traer `ctrl+alt+shift+o`, `ctrl+alt+shift+d` y `ctrl+alt+shift+c`, que hacen lo mismo que sin `shift` pero toman la ruta con `--from-clipboard`, sin hints.

#### Scenario: Descargar la ruta copiada
- **WHEN** el portapapeles tiene `/workspace/out/informe.pdf` y el usuario pulsa `ctrl+alt+shift+d` en la ventana de `api-fix`
- **THEN** el PDF queda en la carpeta de descargas de `api-fix` y se abre con su visor

### Requirement: Atajos sin un binario seguro
Si la ruta del binario de yoby tiene caracteres fuera de letras, dígitos, `/`, `.`, `_`, `+` y `-`, la ventana de kitty MUST abrirse sin ningún atajo de rutas, y el resto de la ventana no cambia.

#### Scenario: Binario con un espacio
- **WHEN** el binario de yoby está en `/home/ana/mis bin/yoby` y el usuario abre la ventana de `api-fix`
- **THEN** la ventana se abre sin atajos de rutas

### Requirement: Atajos de rutas configurables
Cada atajo de rutas SHALL poder cambiarse o desactivarse en `[interaction.keys]` de `local.toml`.

#### Scenario: Atajo desactivado
- **WHEN** `local.toml` declara `view_tab = ""` en `[interaction.keys]`
- **THEN** la ventana de kitty no trae el atajo para abrir en una pestaña

#### Scenario: Atajo cambiado
- **WHEN** `local.toml` declara `view = "ctrl+alt+e"` en `[interaction.keys]`
- **THEN** la ventana de kitty abre con `ctrl+alt+e` y no con `ctrl+alt+o`

### Requirement: Resultado como notificación
Con `--notify`, `yoby view` y `yoby receive` SHALL mostrar el resultado y los errores como notificación del escritorio si `notify-send` está disponible, como `yoby send --notify`. El título SHALL decir qué pasó y en qué workspace; el cuerpo, en lenguaje llano, qué archivo, dónde quedó y qué hacer, o qué falló y cómo seguir, sin códigos de error ni tipos MIME.

#### Scenario: Error con un atajo
- **WHEN** el usuario elige con `ctrl+alt+o` una ruta que no existe
- **THEN** aparece una notificación «No se pudo abrir» que dice que la ruta no está en la carpeta del panel ni en los repositorios del workspace

### Requirement: Descargar un binario desde view
Con `--notify`, un `view.binary` SHALL mostrar una notificación con el botón «Descargar y abrir», que trae el archivo como `yoby receive --downloads --open --notify`. Si el escritorio no muestra botones, solo se avisa.

#### Scenario: Un binario con el atajo del editor
- **WHEN** el usuario elige con `ctrl+alt+o` una imagen y pulsa «Descargar y abrir» en la notificación
- **THEN** la imagen queda en la carpeta de descargas del workspace y se abre con su visor

### Requirement: Configuración de rutas por workspace
`yoby workspace settings <ws>` SHALL mostrar el lugar donde abre `view` y la carpeta de descargas del workspace, cada uno con su origen (`default`, `local` o `workspace`), en texto y en `--json`. Con `--open-in <lugar>` o `--downloads <carpeta>` los SHALL cambiar solo para ese workspace en `local.toml`, y con el valor `inherit` volverán a heredar el general. Un workspace que no está en el catálogo MUST fallar con `workspace.not_found`. Una carpeta MUST ser absoluta o empezar con `~/`.

#### Scenario: Cambiar el lugar de un workspace
- **WHEN** el usuario ejecuta `yoby workspace settings api-fix --open-in right`
- **THEN** `local.toml` declara `open_in = "right"` en `[interaction.workspaces.api-fix]`, y `yoby view` en `api-fix` abre a la derecha

#### Scenario: Ver la configuración efectiva
- **WHEN** el usuario ejecuta `yoby workspace settings api-fix --json` sin nada configurado
- **THEN** la salida informa `floating` y `<descargas>/yoby/api-fix`, los dos con origen `default`

#### Scenario: Volver a heredar
- **WHEN** `api-fix` tiene `open_in = "right"` y el usuario ejecuta `yoby workspace settings api-fix --open-in inherit`
- **THEN** `[interaction.workspaces.api-fix]` ya no declara `open_in`, y el resto de `local.toml` no cambia

### Requirement: Reenviar puertos
`yoby forward <puerto>[:<local>]…` SHALL reenviar cada puerto TCP del contenedor del workspace a `127.0.0.1:<local>` del host, en local y en remoto, hasta que el usuario lo corte, y entonces salir con código 0. MUST escuchar solo en `127.0.0.1`, sin publicar puertos ni recrear el contenedor, y SHALL avisar que está listo solo cuando todo escucha. El workspace y el contenedor se eligen como en `send`. Un puerto inválido MUST fallar con código 2 y `forward.invalid_port`.

#### Scenario: Vite en un target remoto
- **WHEN** en el workspace remoto `api-fix` una app escucha en `0.0.0.0:5173` y el usuario ejecuta `yoby forward --workspace api-fix 5173` con el puerto 5173 libre en la laptop
- **THEN** `http://127.0.0.1:5173` en la laptop llega a la app, y el puerto no queda abierto en otras interfaces de la laptop

#### Scenario: Target local
- **WHEN** el workspace está en el target local y el usuario ejecuta `yoby forward 8000` desde su ventana
- **THEN** `127.0.0.1:8000` del host llega al puerto 8000 del contenedor, sin SSH de por medio

#### Scenario: Cortar el reenvío
- **WHEN** el usuario presiona Ctrl+C en la terminal donde corre `yoby forward`, con una conexión del navegador todavía abierta
- **THEN** el reenvío y los puentes que arrancó terminan, también esa conexión, el puerto local queda libre y el comando sale con código 0

#### Scenario: Falla la conexión al empezar
- **WHEN** el usuario ejecuta `yoby forward --json 5173` y `ssh` no logra autenticarse con el target
- **THEN** el comando falla con un error tipado y no escribe la línea de listo

#### Scenario: Puerto mal escrito
- **WHEN** el usuario ejecuta `yoby forward 70000` o `yoby forward abc`
- **THEN** el comando falla con código 2 y `error.code` vale `forward.invalid_port`, sin conectarse

### Requirement: Puerto local del reenvío
Sin local indicado, `forward` SHALL usar el mismo puerto si es 1024 o mayor y está libre en `127.0.0.1`; si no, el primero libre desde el siguiente, o desde 1024, hasta 49151, o fallar con `forward.no_free_port`. Los locales indicados se asignan antes. SHALL mostrar cada correspondencia, y con `--json` una sola línea al quedar listo. Si cambió, SHALL avisar que un callback de OAuth atado al puerto puede fallar. Un local indicado y ocupado MUST fallar con `forward.port_busy`.

#### Scenario: Puerto ocupado en la laptop
- **WHEN** el puerto 5173 de la laptop está ocupado, el 5174 está libre y el usuario ejecuta `yoby forward 5173`
- **THEN** el reenvío queda en `127.0.0.1:5174`, la salida muestra `5173 → 127.0.0.1:5174` y avisa que el puerto cambió

#### Scenario: Puerto privilegiado
- **WHEN** el usuario ejecuta `yoby forward 80` y el puerto 1024 de la laptop está libre
- **THEN** el reenvío queda en `127.0.0.1:1024` y la salida lo muestra con el aviso

#### Scenario: Puerto alto libre
- **WHEN** el usuario ejecuta `yoby forward 50000` y el puerto 50000 de la laptop está libre
- **THEN** el reenvío queda en `127.0.0.1:50000`, sin aviso

#### Scenario: Local indicado antes que el automático
- **WHEN** el 5173 de la laptop está ocupado, el 5174 y el 5175 libres, y el usuario ejecuta `yoby forward 5173 8000:5174`
- **THEN** el 8000 queda en `127.0.0.1:5174` y el 5173 en `127.0.0.1:5175`

#### Scenario: Puerto local indicado y ocupado
- **WHEN** el puerto 15173 de la laptop está ocupado y el usuario ejecuta `yoby forward 5173:15173`
- **THEN** el comando falla con código 1 y `error.code` vale `forward.port_busy`, sin reenviar nada

#### Scenario: Correspondencia en JSON
- **WHEN** el usuario ejecuta `yoby forward --json 5173` y el puerto queda en `127.0.0.1:5174`
- **THEN** al quedar listo se escribe una sola línea JSON con `port` 5173, `local` 5174 y si hay puente

### Requirement: Puente para aplicaciones en localhost
Si un puerto escucha en el contenedor solo en `127.0.0.1` o `::1`, `forward` SHALL arrancar en el contenedor, como su usuario, un puente en la IP del contenedor hacia esa dirección, y detenerlo al terminar. SHALL volver a mirar cada pocos segundos y arrancar, cambiar o quitar el puente según escuche la app. Si al empezar hace falta un puente y no se puede, MUST fallar con `forward.bridge_unavailable`; si falta `socat`, sugiriendo `yoby experience upgrade <ws>`. Después, solo avisa.

#### Scenario: Vite que escucha en localhost
- **WHEN** en el contenedor Vite escucha solo en `127.0.0.1:5173` y el usuario ejecuta `yoby forward 5173`
- **THEN** `127.0.0.1:5173` en la laptop llega a Vite, y al cortar el reenvío el puente ya no corre en el contenedor

#### Scenario: La app arranca después
- **WHEN** el usuario ejecuta `yoby forward 3000` sin nada escuchando en el puerto 3000, y después arranca una app en `127.0.0.1:3000` dentro del contenedor
- **THEN** `forward` avisa al empezar que el puerto no escucha, y a los pocos segundos `127.0.0.1:3000` en la laptop llega a la app

#### Scenario: La app vuelve en otra dirección
- **WHEN** `yoby forward 5173` reenvía a una app en `127.0.0.1:5173` con un puente, y la app se reinicia escuchando en `[::1]:5173`
- **THEN** a los pocos segundos el puente apunta a `[::1]:5173` y el reenvío vuelve a llegar a la app

#### Scenario: Imagen sin socat al empezar
- **WHEN** el workspace usa una imagen sin `socat`, Vite escucha solo en `127.0.0.1:5173` y el usuario ejecuta `yoby forward 5173`
- **THEN** el comando falla con código 1, `error.code` vale `forward.bridge_unavailable` y el mensaje sugiere `yoby experience upgrade` con el workspace

#### Scenario: Imagen sin socat después
- **WHEN** el workspace usa una imagen sin `socat`, el usuario ejecuta `yoby forward 3000` sin nada escuchando y después arranca una app en `127.0.0.1:3000`
- **THEN** `forward` avisa que no puede tender el puente, sugiere `yoby experience upgrade` y sigue corriendo

### Requirement: Cambios del contenedor y cortes
`forward` SHALL observar el contenedor cada pocos segundos. Si cambia de ID o de IP, o se corta la conexión con el target, SHALL avisar, dejar de enviar conexiones nuevas al destino anterior, rearmar los puentes y reconectar con una espera creciente y un tope, hasta que el usuario lo corte. MUST NOT cambiar los puertos locales ya mostrados.

#### Scenario: Contenedor recreado
- **WHEN** `yoby forward 5173` está activo y otro comando recrea el contenedor del workspace, que vuelve con otra IP
- **THEN** a los pocos segundos `forward` avisa, las conexiones nuevas van a la IP nueva y `127.0.0.1:5173` vuelve a llegar a la app cuando esta escucha de nuevo

#### Scenario: Red caída
- **WHEN** `yoby forward 5173` está activo contra un target remoto y la laptop pierde la red durante un rato
- **THEN** `forward` avisa del corte, reintenta con espera creciente y, al volver la red, el mismo `127.0.0.1:5173` vuelve a funcionar

### Requirement: Exclusión del reenvío
`forward` SHALL tomar la exclusión del workspace solo para observar el contenedor al empezar y para arrancar o cambiar puentes, y soltarla antes de seguir reenviando. Si al empezar otro comando la tiene, MUST fallar con `workspace.busy`. Mientras reenvía, los demás comandos del workspace MUST funcionar; si otro comando la tiene cuando `forward` la necesita después, SHALL esperar y reintentar.

#### Scenario: Otro comando mientras se reenvía
- **WHEN** `yoby forward 5173` está activo y el usuario ejecuta `yoby send --workspace api-fix foto.png`
- **THEN** `send` funciona, y el reenvío sigue activo

#### Scenario: Otro comando al empezar
- **WHEN** `yoby open --recreate api-fix` está en curso y el usuario ejecuta `yoby forward --workspace api-fix 5173`
- **THEN** el comando falla con `workspace.busy` sin reenviar nada

### Requirement: Listar puertos del contenedor
`yoby forward --list` SHALL mostrar los puertos TCP que escuchan en el contenedor del workspace, cada uno con su alcance: todas las interfaces, la IP del contenedor, solo `localhost`, u otra dirección, que `forward` no alcanza. Sale en texto y con `--json`. MUST NOT reenviar, arrancar nada ni tomar la exclusión.

#### Scenario: Puertos con distinto alcance
- **WHEN** en el contenedor una API escucha en `0.0.0.0:8000`, Vite en `127.0.0.1:5173`, otra app en `127.0.0.2:9000`, y el usuario ejecuta `yoby forward --list`
- **THEN** la salida muestra el 8000 con alcance «todas las interfaces», el 5173 con «solo localhost» y el 9000 con «otra dirección»

#### Scenario: Listar con otro comando en curso
- **WHEN** `yoby open --recreate api-fix` está en curso con el contenedor ya listo y el usuario ejecuta `yoby forward --list --workspace api-fix`
- **THEN** el listado se muestra sin fallar con `workspace.busy`

### Requirement: Reenviar en la ventana del workspace
`yoby forward --window <puerto>[:<local>]…` SHALL abrir el reenvío en la ventana del workspace y terminar con código 0 en cuanto lo abrió ([ADR-0043](../../../docs/adr/0043-reenvios-en-la-ventana-del-workspace.md), [ADR-0045](../../../docs/adr/0045-control-del-workspace.md)):
- con kitty, en un panel titulado `reenvío <puertos>` dentro de la pestaña `🔌 reenvíos` de la ventana del workspace, que agrupa todos sus reenvíos y se abre con el primero; si ese panel ya existe, SHALL enfocarlo en vez de abrir otro, y MUST NOT abrir una pestaña por reenvío;
- un puerto pedido que ya tiene un reenvío vivo en este host MUST NOT lanzarse otra vez: se lanzan solo los demás, y si no queda ninguno, SHALL enfocar el panel del reenvío vivo, si lo encuentra, y decir dónde se reenvía, sin afirmar que enfocó un panel que no encontró; pedirlo con otro puerto local SHALL fallar con `forward.already_forwarded`;
- con ghostty, en una ventana aparte con la clase de la ventana del workspace, que MUST NOT contar como su ventana principal.

Para eso, `yoby open` SHALL lanzar la ventana de kitty con un socket de control remoto propio. Si la ventana del workspace no está abierta o no tiene ese socket, `--window` con kitty SHALL fallar con `forward.no_window` cuando tiene que abrir un reenvío, y pedir que se abra, o se reabra, con `yoby open`; si todos los pedidos ya se reenvían, SHALL decir dónde, sin fallar. Un `yoby forward` de un puerto que otro `forward` de este host ya reenvía SHALL fallar con `forward.already_forwarded`, sin tocar el registro del primero.

El reenvío corre como `yoby forward` y SHALL volver a empezar solo si termina con error, tras unos segundos y con los mismos puertos locales, hasta que el usuario lo corte con Ctrl+C o cierre su panel o la ventana. El workspace, la terminal y los errores de uso se resuelven como en `forward` y en `open`, antes de abrir nada. `--window` con `--list` o con `--json` MUST fallar con código 2 y `cli.usage`.

#### Scenario: Reenvío en una pestaña
- **WHEN** la ventana de `api-fix` está abierta en kitty, y el usuario ejecuta `yoby forward --window --workspace api-fix 5173`
- **THEN** la ventana de `api-fix` tiene la pestaña `🔌 reenvíos` con un panel `reenvío 5173` que reenvía el 5173, y el comando termina con código 0

#### Scenario: Dos reenvíos
- **WHEN** la pestaña `🔌 reenvíos` de `api-fix` tiene el panel `reenvío 5173`, y el usuario ejecuta `yoby forward --window --workspace api-fix 8000`
- **THEN** la misma pestaña suma un panel `reenvío 8000`, y la ventana no tiene otra pestaña de reenvíos

#### Scenario: Pedirlo otra vez
- **WHEN** el panel `reenvío 5173` de `api-fix` ya existe, y el usuario vuelve a ejecutar `yoby forward --window --workspace api-fix 5173`
- **THEN** yoby enfoca ese panel y no abre otro

#### Scenario: Uno vivo y uno nuevo
- **WHEN** un `forward` reenvía el 8000 de `api-fix` en el 8001, y el usuario ejecuta `yoby forward --window --workspace api-fix 8000 5173`
- **THEN** yoby abre un panel solo para el 5173, dice que el 8000 ya se reenviaba en `127.0.0.1:8001`, y el registro del 8000 sigue siendo del primer `forward`

#### Scenario: Sin la ventana del workspace
- **WHEN** la ventana de `api-fix` no está abierta, la terminal es kitty, y el usuario ejecuta `yoby forward --window --workspace api-fix 5173`
- **THEN** el comando falla con `forward.no_window`, sin abrir nada, y dice que se abra con `yoby open api-fix`

#### Scenario: El reenvío se cae
- **WHEN** el panel reenvía el 5173 en el puerto local 5173, y el contenedor de `api-fix` se detiene
- **THEN** el panel muestra el error y vuelve a intentar cada pocos segundos, y cuando el contenedor vuelve, reenvía otra vez en el puerto local 5173

#### Scenario: Puerto mal escrito
- **WHEN** el usuario ejecuta `yoby forward --window 70000`
- **THEN** el comando falla con código 2 y `forward.invalid_port`, sin abrir nada

### Requirement: Reenvíos vivos
Cada `yoby forward` SHALL registrar, al quedar listo, cada puerto que reenvía con su puerto local, su PID y su estado (listo, o reintentando mientras `--keep` espera), y SHALL borrar el registro al terminar ([ADR-0044](../../../docs/adr/0044-puertos-del-workspace.md)). Un puerto sin puerto local en la línea de comandos SHALL usar el `local` de su configuración efectiva, como si se hubiera escrito `<puerto>:<local>`.

`yoby forward --list` SHALL listar la unión de los puertos que escuchan, los reenviados y los configurados, cada uno con su alcance (o que no escucha), su configuración efectiva y, si está reenviado, su dirección local y su estado. `yoby forward --stop <puerto>` SHALL terminar el reenvío vivo de ese puerto, y `yoby forward --open <puerto>` SHALL abrir `http://127.0.0.1:<local>` en el navegador; sin un reenvío vivo de ese puerto, los dos SHALL fallar con `forward.not_forwarded`. Un registro de un proceso que ya no existe, o que no es un `yoby forward`, SHALL descartarse.

#### Scenario: Usar el puerto local configurado
- **WHEN** el 5173 de `api` tiene `local = 9000`, y el usuario ejecuta `yoby forward --workspace api 5173`
- **THEN** el reenvío escucha en `127.0.0.1:9000`, y si ese puerto está ocupado, falla y lo dice

#### Scenario: Ver un reenvío vivo
- **WHEN** un panel reenvía el 5173 de `api` en el 5174, y el usuario ejecuta `yoby forward --list --workspace api`
- **THEN** el 5173 figura reenviado a `127.0.0.1:5174` y listo

#### Scenario: Cortar un reenvío
- **WHEN** un panel reenvía el 5173 de `api` con `--keep`, y el usuario ejecuta `yoby forward --stop --workspace api 5173`
- **THEN** el reenvío termina sin volver a intentar, su panel se cierra, y el 5173 deja de figurar reenviado

#### Scenario: Registro de un proceso muerto
- **WHEN** quedó el registro del 5173 de un `forward` que se mató con SIGKILL
- **THEN** `--list` no lo muestra reenviado y borra el registro
