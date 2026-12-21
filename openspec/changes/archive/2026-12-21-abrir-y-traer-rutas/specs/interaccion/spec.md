## MODIFIED Requirements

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

## ADDED Requirements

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
En `yoby view`, y en `yoby receive` con `--from-pane` o `--from-clipboard`, una ruta señalada SHALL resolverse en el contenedor. Una ruta absoluta se usa tal cual. Una relativa se busca en la carpeta del panel con foco del único cliente de la sesión, si lo hay y no es una lane: si ahí es un archivo regular, se usa ese. Si no, se busca dentro de cada repositorio del workspace.

#### Scenario: Relativa a la carpeta del panel
- **WHEN** el panel con foco está en `/workspace/repositories/api` y el usuario ejecuta `yoby view internal/x.go`
- **THEN** se abre `/workspace/repositories/api/internal/x.go`

#### Scenario: Relativa encontrada en un repositorio
- **WHEN** el panel con foco está en `/workspace` y solo el repositorio `api` tiene `internal/x.go`
- **THEN** `yoby view internal/x.go` abre `/workspace/repositories/api/internal/x.go`

#### Scenario: La carpeta del panel gana a los repositorios
- **WHEN** el panel con foco está en `/workspace/repositories/api`, y `api` y `web` tienen `README.md`
- **THEN** `yoby view README.md` abre `/workspace/repositories/api/README.md`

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
