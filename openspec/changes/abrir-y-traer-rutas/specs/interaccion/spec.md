## MODIFIED Requirements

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
`yoby view [--workspace <ws>] [--in <lugar>] <ruta>[:<línea>[:<columna>]]` SHALL abrir un archivo regular del contenedor con el editor de la sesión de zellij del workspace, en la línea indicada si la hay. El workspace se elige como en `send` y `receive`, con la misma exclusión.

#### Scenario: Abrir en un panel flotante
- **WHEN** la ventana de `api-fix` es el único cliente y el usuario ejecuta `yoby view internal/commands/inbox.go:42` con `YOBY_WORKSPACE=api-fix`
- **THEN** en la sesión aparece un panel flotante con el editor en la línea 42 de ese archivo

### Requirement: Lugar donde abre view
`--in` SHALL valer `floating`, `right`, `down` o `tab`. Sin `--in`, `yoby view` SHALL usar el lugar configurado para el workspace, que por defecto es `floating`. `right` y `down` abren junto al panel con foco, y `tab`, en una pestaña nueva con el nombre del archivo.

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

### Requirement: Rutas señaladas
En `yoby view`, y en `yoby receive` con `--from-pane` o `--from-clipboard`, una ruta señalada SHALL resolverse en el contenedor. Una ruta absoluta se usa tal cual. Una relativa se busca primero en la carpeta del panel con foco del único cliente de la sesión, si lo hay y no es una lane, y después dentro de cada repositorio del workspace. Si ningún candidato es un archivo regular, MUST fallar con `path.not_found`, y si lo es más de uno, con `path.ambiguous`, nombrando los candidatos.

#### Scenario: Relativa a la carpeta del panel
- **WHEN** el panel con foco está en `/workspace/repositories/api` y el usuario ejecuta `yoby view internal/x.go`
- **THEN** se abre `/workspace/repositories/api/internal/x.go`

#### Scenario: Relativa encontrada en un repositorio
- **WHEN** el panel con foco está en `/workspace` y solo el repositorio `api` tiene `internal/x.go`
- **THEN** `yoby view internal/x.go` abre `/workspace/repositories/api/internal/x.go`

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
Antes de conectarse al target o leer el catálogo, el texto del portapapeles MUST tener forma de ruta: una sola línea sin caracteres de control, de 4096 bytes o menos, y con una `/` o una extensión (`.algo`) en el nombre. Si no, MUST fallar con `path.invalid` sin enviar el texto a ningún lado.

#### Scenario: Texto que no es una ruta
- **WHEN** el portapapeles tiene `hunter2` o un texto de dos líneas, y el usuario ejecuta `yoby view --from-clipboard`
- **THEN** el comando falla con `path.invalid` sin conectarse al target

### Requirement: Descargar al host
Con `--downloads`, `yoby receive` SHALL guardar el archivo en la carpeta de descargas del workspace, y la crea si falta. Por defecto es `<descargas>/yoby/<ws>`, donde `<descargas>` es `XDG_DOWNLOAD_DIR` de `~/.config/user-dirs.dirs` o, si no está, `~/Downloads`. Si el nombre está ocupado, SHALL usar otro libre con `-1`, `-2`… antes de la extensión, y MUST NOT reemplazar ningún archivo. Un `<destino>` junto con `--downloads` es un error de uso.

#### Scenario: Primera descarga
- **WHEN** el usuario ejecuta `yoby receive --downloads out.png` en `api-fix`, y `XDG_DOWNLOAD_DIR` es `~/Descargas`
- **THEN** queda `~/Descargas/yoby/api-fix/out.png`

#### Scenario: Nombre ocupado
- **WHEN** ya existe `~/Descargas/yoby/api-fix/out.png` y el usuario vuelve a ejecutar `yoby receive --downloads out.png`
- **THEN** queda `~/Descargas/yoby/api-fix/out-1.png` y `out.png` no cambia

### Requirement: Abrir en el host
Con `--open`, `yoby receive` SHALL abrir con su visor, con `xdg-open`, el archivo ya guardado si su contenido es de un tipo de esta lista y su extensión corresponde a ese tipo: imagen PNG, JPEG, GIF, WebP o BMP; PDF; audio MP3, OGG, FLAC o WAV; video MP4, WebM o MKV. Si no se puede abrir, MUST fallar con `open.failed`, con la ruta del archivo guardado en el mensaje. La salida y `--json` SHALL informar cómo se abrió: `viewer`, `text` o `none`.

#### Scenario: Una imagen
- **WHEN** el usuario ejecuta `yoby receive --downloads --open out.png` y `out.png` es un PNG
- **THEN** el archivo queda descargado y se abre con `xdg-open`

### Requirement: Texto abierto como texto
Con `--open`, un archivo de texto en UTF-8 sin bytes nulos SHALL abrirse con la aplicación de `text/plain` del escritorio, sea cual sea su extensión, y MUST NOT abrirse con `xdg-open`.

#### Scenario: Un script
- **WHEN** el usuario ejecuta `yoby receive --downloads --open deploy.sh`
- **THEN** el archivo queda descargado con permisos `0644` y se abre con la aplicación de `text/plain`, nunca con `xdg-open`

### Requirement: Tipos que no se abren en el host
Con `--open`, un archivo que no es texto ni está en la lista de tipos con visor MUST NOT abrirse, aunque su extensión parezca la de un tipo con visor: un ejecutable, un `.jar`, un comprimido, un documento de oficina o un formato que no se reconoce. El archivo queda guardado, y una notificación SHALL decirlo y ofrecer los botones «Abrir como texto» y «Mostrar carpeta». Si el escritorio no muestra botones, solo se avisa.

#### Scenario: Un ejecutable
- **WHEN** el usuario ejecuta `yoby receive --downloads --open herramienta` y `herramienta` es un ELF
- **THEN** el archivo queda descargado sin abrirse, y una notificación ofrece abrirlo como texto o mostrar la carpeta

#### Scenario: Extensión que no coincide
- **WHEN** el archivo `foto.desktop` tiene el contenido de un PNG y el usuario lo descarga con `--open`
- **THEN** no se abre con `xdg-open`, y una notificación ofrece abrirlo como texto o mostrar la carpeta

### Requirement: Atajos de rutas en kitty
La ventana de kitty que abre yoby SHALL traer los atajos de rutas, que corren en segundo plano, con `--notify`, el binario que abrió la ventana, sin modificar la configuración de kitty del usuario. Con hints, el usuario elige una ruta visible en esa ventana, que se usa como ruta señalada. Por defecto:
- `ctrl+alt+o`: `yoby view`, en el lugar configurado.
- `ctrl+alt+d`: `yoby receive --from-pane --downloads --open`.
- `ctrl+alt+c`: `yoby receive --from-pane --downloads --clipboard`.

#### Scenario: Abrir una ruta que imprimió un agente
- **WHEN** un agente imprimió `internal/x.go:12` en la ventana de kitty de `api-fix`, y el usuario pulsa `ctrl+alt+o` y elige esa ruta
- **THEN** el archivo se abre en un panel flotante, en la línea 12

### Requirement: Atajos de lugar en kitty
La ventana de kitty que abre yoby SHALL traer, con hints, los atajos para abrir en un lugar sin cambiar la configuración: `ctrl+alt+f` (`floating`), `ctrl+alt+right` (`right`), `ctrl+alt+down` (`down`) y `ctrl+alt+t` (`tab`), que ejecutan `yoby view --in <lugar>`.

#### Scenario: Abrir en una pestaña
- **WHEN** el usuario pulsa `ctrl+alt+t` en la ventana de `api-fix` y elige `README.md`
- **THEN** `README.md` se abre en una pestaña nueva de la sesión

### Requirement: Atajos desde el portapapeles en kitty
La ventana de kitty que abre yoby SHALL traer `ctrl+alt+shift+o`, `ctrl+alt+shift+d` y `ctrl+alt+shift+c`, que hacen lo mismo que sin `shift` pero toman la ruta con `--from-clipboard`, sin hints.

#### Scenario: Descargar la ruta copiada
- **WHEN** el portapapeles tiene `/workspace/out/informe.pdf` y el usuario pulsa `ctrl+alt+shift+d` en la ventana de `api-fix`
- **THEN** el PDF queda en la carpeta de descargas de `api-fix` y se abre con su visor

### Requirement: Atajos de rutas configurables
Cada atajo de rutas SHALL poder cambiarse o desactivarse en `[interaction.keys]` de `local.toml`.

#### Scenario: Atajo desactivado
- **WHEN** `local.toml` declara `view_tab = ""` en `[interaction.keys]`
- **THEN** la ventana de kitty no trae el atajo para abrir en una pestaña

#### Scenario: Atajo cambiado
- **WHEN** `local.toml` declara `view = "ctrl+alt+e"` en `[interaction.keys]`
- **THEN** la ventana de kitty abre con `ctrl+alt+e` y no con `ctrl+alt+o`

### Requirement: Resultado como notificación
Con `--notify`, `yoby view` y `yoby receive` SHALL mostrar el resultado y los errores como notificación del escritorio si `notify-send` está disponible, como `yoby send --notify`.

#### Scenario: Error con un atajo
- **WHEN** el usuario elige con `ctrl+alt+o` una ruta que no existe
- **THEN** aparece una notificación con el error `path.not_found`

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
