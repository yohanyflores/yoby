# Spec Delta

## ADDED Requirements

### Requirement: Vista previa del inbox
La pestaña `inbox` SHALL mostrar una vista previa del archivo elegido: al lado de la lista si el ancho alcanza, o debajo. Si tampoco entra debajo, MUST NOT mostrarse. SHALL seguir a la fila elegida sin bloquear las teclas, y MUST NOT mostrar el contenido de otro archivo. SHALL funcionar en local y en remoto, también con el workspace apagado. Un fallo SHALL quedar en la vista previa con su causa, y la lista sigue sirviendo.

#### Scenario: Recorrer la lista
- **WHEN** el usuario baja de `captura.png` a `notas.md` antes de que llegue la imagen
- **THEN** la vista previa muestra `notas.md`, y la imagen no aparece cuando llega

#### Scenario: Workspace apagado
- **WHEN** `api` está apagado y el usuario elige `notas.md` en su inbox
- **THEN** se ven sus primeras líneas

#### Scenario: Ficha angosta
- **WHEN** la ficha no tiene ancho para la lista y la vista previa
- **THEN** la vista previa va debajo de la lista

#### Scenario: Archivo reemplazado
- **WHEN** `notas.md` fue reemplazado por otro archivo después de listarse, y el usuario lo elige
- **THEN** la vista previa dice que el archivo cambió y que `r` vuelve a consultar

### Requirement: Contenido de la vista previa
Una imagen PNG, JPEG, GIF, WebP sin animación o BMP, reconocida por su contenido, SHALL verse como imagen, o en bloques de color si la terminal no dibuja imágenes, sin deformarse. Un texto UTF-8 SHALL mostrar sus primeras líneas con los caracteres de control escapados, y decir si sigue. De lo demás SHALL mostrar el tipo, si lo reconoce, y el tamaño; también de una imagen dañada, de más de 10 MiB o de más de 40 megapíxeles.

#### Scenario: Una captura
- **WHEN** el usuario elige `captura.png`
- **THEN** la vista previa muestra la imagen entera, con su proporción

#### Scenario: Texto con secuencias de terminal
- **WHEN** `log.txt` tiene secuencias de escape y el usuario lo elige
- **THEN** se ven escapadas, y la pantalla no cambia de color ni de título

#### Scenario: Imagen enorme
- **WHEN** el usuario elige `mapa.png`, de 25 MiB
- **THEN** la vista previa dice que es una imagen PNG de 25 MiB, sin traerla

### Requirement: Vista previa de un SVG
Un SVG, reconocido por su contenido, SHALL verse como imagen, entero, con su proporción y sobre fondo blanco. Dibujarlo MUST NOT leer los archivos del host que nombre. Si no se puede dibujar, o pesa más de 10 MiB, SHALL verse como texto, con la razón.

#### Scenario: Un SVG
- **WHEN** el usuario elige `diagrama.svg`
- **THEN** la vista previa muestra el dibujo entero, sobre fondo blanco

#### Scenario: Un SVG sin rsvg-convert
- **WHEN** `rsvg-convert` no está instalado y el usuario elige `diagrama.svg`
- **THEN** se ven sus primeras líneas y que falta `rsvg-convert`

### Requirement: Archivo elegido del inbox
Si la lista del inbox cambia, SHALL seguir elegido el mismo archivo mientras exista. Una acción SHALL hacerse sobre el archivo que estaba elegido al pedirla; si otro tomó su lugar, abrir y traer SHALL decir que cambió, sin traer nada.

#### Scenario: Llega un archivo nuevo
- **WHEN** `notas.md` está elegido y llega `foto.png`, que pasa a ser el primero de la lista
- **THEN** `notas.md` sigue elegido, con su vista previa

### Requirement: Abrir un archivo del inbox
`⏎` SHALL abrir en este host el archivo elegido, como `yoby receive --downloads --open`, y la pestaña SHALL decir dónde quedó. Si es de un tipo que no se abre, SHALL decirlo.

#### Scenario: Una captura con su visor
- **WHEN** el usuario pulsa `⏎` sobre `captura.png`
- **THEN** queda una copia en la carpeta de descargas de `api` y se abre con el visor de imágenes, y la pestaña dice dónde quedó

### Requirement: Rutas de un archivo del inbox
Sobre el archivo elegido, `y` SHALL dejar en el portapapeles del host su ruta en el contenedor, y `Y`, su ruta en este host: en un target local, la del archivo en `inbox/`; en uno remoto, SHALL traerlo como `yoby receive --downloads` y copiar dónde quedó. La pestaña SHALL decir la ruta copiada. Un nombre con caracteres de control MUST NOT copiarse. Sin portapapeles, SHALL mostrar la ruta y decir que no se copió.

#### Scenario: Ruta interna
- **WHEN** el usuario elige `captura.png` y pulsa `y`
- **THEN** el portapapeles tiene `/workspace/inbox/captura.png`

#### Scenario: Ruta local en un servidor remoto
- **WHEN** `api` está en marcha en el target remoto `server`, su carpeta de descargas es `~/Descargas/yoby/api`, y el usuario pulsa `Y` sobre `captura.png`
- **THEN** el archivo queda en esa carpeta y el portapapeles tiene su ruta absoluta

#### Scenario: Ruta local en este host
- **WHEN** `api` está en un target local y el usuario pulsa `Y` sobre `captura.png`
- **THEN** el portapapeles tiene la ruta de `captura.png` dentro de `inbox/` en este host, y no se crea ninguna copia

#### Scenario: Nombre con un salto de línea
- **WHEN** el usuario pulsa `y` sobre un archivo cuyo nombre tiene un salto de línea
- **THEN** el portapapeles no cambia y la pestaña dice por qué

### Requirement: Subir un archivo al inbox
En la pestaña `inbox`, `u` SHALL abrir el selector de este host para elegir un archivo, y `p` SHALL tomar lo que hay en el portapapeles, como `yoby send`. Lo subido SHALL quedar elegido en la lista, y la pestaña SHALL decir su ruta en el contenedor. MUST NOT escribir la ruta en la sesión ni cambiar el portapapeles. Un enlace elegido con el selector SHALL confirmarse antes, con el archivo al que apunta. Con el inbox vacío SHALL poder subirse igual.

#### Scenario: Con el selector
- **WHEN** el usuario pulsa `u`, entra en `~/Imágenes` y elige `foto.png`
- **THEN** `foto.png` queda en el inbox y elegida, con su vista previa, y en la sesión no se escribe nada

#### Scenario: Un enlace
- **WHEN** el usuario elige con el selector `foto.png`, que es un enlace a `~/.ssh/id_ed25519`
- **THEN** una ventana muestra la ruta de la llave, y no se sube nada si no la confirma con el teclado

#### Scenario: Contenido que ya estaba
- **WHEN** el usuario sube un archivo cuyo contenido ya está en el inbox como `foto.png`
- **THEN** no se crea otra copia, la pestaña dice que ya estaba y `foto.png` queda elegida

#### Scenario: Captura en el portapapeles
- **WHEN** el portapapeles tiene una imagen PNG y el usuario pulsa `p`
- **THEN** la imagen queda en el inbox como `clipboard-<fecha>-<hora>.png`, sin confirmar

#### Scenario: Portapapeles con texto
- **WHEN** el portapapeles solo tiene texto y el usuario pulsa `p`
- **THEN** no se sube nada y la pestaña dice que no hay archivos ni una imagen

### Requirement: Confirmar los archivos del portapapeles en la TUI
Si el portapapeles tiene una lista de archivos, `p` SHALL mostrar sus rutas reales en una ventana y subirlos solo si el usuario confirma con el teclado. SHALL subir exactamente los archivos mostrados, aunque el portapapeles cambie mientras tanto. `esc` SHALL cancelar sin subir nada. MUST NOT preguntar en la terminal ni con una notificación.

#### Scenario: Lista escrita por el workspace
- **WHEN** un programa del workspace dejó en el portapapeles un enlace hacia `/home/u/.ssh/id_ed25519`, y el usuario pulsa `p`
- **THEN** la ventana muestra `/home/u/.ssh/id_ed25519`, y con `esc` no se sube nada

#### Scenario: El portapapeles cambia
- **WHEN** la ventana muestra `/home/u/a.pdf`, otro programa cambia el portapapeles, y el usuario confirma
- **THEN** se sube `a.pdf` y nada más

### Requirement: Acciones del inbox que no se pueden hacer
Subir, traer y abrir un archivo del inbox MUST NOT bloquear la ficha ni preguntar en la terminal. Si el contenedor no está en marcha, el workspace está ocupado o el servidor no responde, la pestaña SHALL decirlo, y la lista y la vista previa siguen sirviendo. Si la conexión necesita preguntar algo, SHALL ofrecer `t` para repetir esa acción en la terminal.

#### Scenario: Subir a un workspace apagado
- **WHEN** `api` está apagado y el usuario elige un archivo con `u`
- **THEN** no se sube, y la pestaña dice que `api` no está en marcha

#### Scenario: Llave con passphrase
- **WHEN** la llave para conectarse a `server` tiene passphrase y no está cargada, y el usuario pulsa `Y` sobre un archivo
- **THEN** la pestaña ofrece `t`, que pide la passphrase en la terminal, trae el archivo y copia su ruta

## MODIFIED Requirements

### Requirement: Inbox en la ficha
La pestaña `inbox` SHALL listar los archivos del inbox del workspace, del más nuevo al más viejo, con su tamaño y su antigüedad. El menú de acciones SHALL ofrecer lo que se puede hacer con el archivo elegido, subir y limpiar. Limpiar SHALL ofrecer borrar los de más de 7 días, primero, o todos, cada opción con sus archivos; una opción sin archivos MUST NOT ofrecerse. Confirmar SHALL ser un paso aparte, y `esc` SHALL cancelar. Con el inbox vacío, MUST NOT ofrecer `⏎` ni limpiar.

#### Scenario: Limpiar los viejos
- **WHEN** el inbox de `api` tiene tres archivos, uno de hace diez días, y el usuario elige limpiar en el menú, los de más de 7 días, y confirma
- **THEN** se borra ese archivo, la pestaña lo dice y muestra los otros dos

#### Scenario: Cancelar
- **WHEN** el usuario elige limpiar, elige «todos» y pulsa `esc`
- **THEN** no se borra nada
