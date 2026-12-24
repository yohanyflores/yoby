# manager Specification

## Purpose
El manager es la pantalla interactiva de yoby. Su día a día muestra qué workspaces están encendidos y cuáles se usaron por última vez, y permite abrirlos y apagarlos sin recordar comandos.

## Requirements

### Requirement: Lista del día a día
El manager SHALL mostrar los workspaces en dos grupos: `encendidos`, los que están en marcha o abriéndose, y `últimos`, los demás. Cada grupo SHALL ir por última apertura en este host, de la más reciente a la más antigua, y al final los que nunca se abrieron, por identificador. Cada fila SHALL mostrar el estado, el proyecto con su ícono, el target y hace cuánto se abrió.

#### Scenario: Volver a lo último
- **WHEN** `api` y `web` están en marcha, `api` se abrió hace una hora y `web` ayer, y el usuario abre el manager
- **THEN** `api` va primero y elegido, y `web`, después, los dos en `encendidos`

#### Scenario: Estados que no son apagado
- **WHEN** `docs` nunca tuvo contenedor y el target de `infra` no responde
- **THEN** las dos filas están en `últimos`, y cada una dice su estado

### Requirement: Estados sin esperar
Al abrir, el manager SHALL mostrar la lista del catálogo antes de consultar los targets, y completar el estado de cada target cuando responde: uno lento o caído MUST NOT demorar a los demás ni bloquear las teclas. SHALL volver a consultar cada cierto tiempo y con `r`. Si un target no responde, SHALL decirlo arriba y mostrar la causa en la vista previa de sus workspaces.

#### Scenario: Un servidor caído
- **WHEN** `server` no responde y el usuario abre el manager
- **THEN** los workspaces de `laptop` muestran su estado y se pueden abrir mientras `server` sigue consultándose, y después el aviso nombra `server`

#### Scenario: Cambio hecho afuera
- **WHEN** el manager está abierto y el usuario apaga `api` desde otra terminal
- **THEN** sin tocar nada, `api` pasa a `últimos`

### Requirement: Lo elegido no cambia solo
Una acción SHALL recaer siempre sobre el workspace que la pantalla muestra elegido. Cuando la lista se reordena o cambia, SHALL seguir elegido el mismo workspace, y en el menú, la misma acción. Si lo elegido deja de existir, SHALL quedar elegido otro a la vista, y en el menú, ninguna acción.

#### Scenario: La lista se reordena
- **WHEN** `api` está elegido y termina de abrirse `web`, que pasa a ser el primero
- **THEN** `api` sigue elegido, y `enter` actúa sobre `api`

#### Scenario: El menú cambia
- **WHEN** el menú tiene elegido «apagar» y una apertura termina, que agrega otra acción arriba
- **THEN** sigue elegido «apagar»

### Requirement: Vista previa
Junto a la lista, el manager SHALL mostrar del workspace elegido el ícono de su proyecto, su estado, su proyecto, su target, su identidad, sus repositorios declarados y su última apertura. Mientras se abre SHALL mostrar el avance, y si algo falló, el error completo y cómo reintentar. Si no entra en la pantalla, SHALL poder recorrerse con `avpág` y `repág` y con la rueda sobre ella.

#### Scenario: Falló al abrir
- **WHEN** `yoby` no pudo clonar un repositorio de `api`
- **THEN** la vista previa de `api` muestra el mensaje del error, y `enter` reintenta

#### Scenario: Un error que no entra
- **WHEN** a 80×24 el error de `api` tiene más filas de las que entran en la vista previa
- **THEN** la vista previa dice cuántas filas faltan, y `avpág` muestra el final del error sin cambiar lo elegido

### Requirement: Abrir sin bloquear
`enter` SHALL ir a la ventana del workspace elegido o, si no tiene, abrirla, como `yoby open`, sin cerrar el manager ni bloquearlo: mientras tanto se SHALL poder mover, buscar y abrir otros. `o` SHALL abrir otra ventana, como `yoby open --new-window`. Las ventanas abiertas MUST NOT depender del manager. Los avisos de la apertura SHALL quedar en la vista previa.

#### Scenario: Dos a la vez
- **WHEN** el usuario abre `api`, que tarda, y mientras tanto abre `web`
- **THEN** los dos se abren, cada fila muestra su avance, y el manager sigue respondiendo

#### Scenario: Cerrar el manager
- **WHEN** el usuario abrió `api` desde el manager y sale con `q`
- **THEN** la ventana de `api` sigue abierta

#### Scenario: Ir a la ventana
- **WHEN** en Hyprland `api` ya tiene una ventana y el usuario la elige y pulsa `enter`
- **THEN** esa ventana queda enfocada, no se abre otra, y el manager sigue abierto

#### Scenario: Otra ventana
- **WHEN** `api` ya tiene una ventana y el usuario la elige y pulsa `o`
- **THEN** se abre una segunda ventana de `api`

### Requirement: Preguntas en la terminal
Mientras el manager está en pantalla, ningún proceso que lance MUST preguntar en su terminal. Si abrir necesita la passphrase de una llave, el manager SHALL ceder la terminal, dejar que se pregunte ahí, y volver a la misma selección al terminar o cancelar; MUST NOT abrir la ventana sin el agente en vez de preguntar. Si la conexión SSH a un target necesita preguntar algo, SHALL ofrecer `t` para conectar en la terminal.

#### Scenario: Llave con passphrase
- **WHEN** la llave del perfil de `api` tiene passphrase, su agente no está en marcha, y el usuario pulsa `enter`
- **THEN** la terminal muestra la pregunta sin restos del manager, y al responderla se abre `api` y vuelve el manager con `api` elegido

#### Scenario: Pregunta cancelada
- **WHEN** en esa pregunta el usuario pulsa `Ctrl+C`
- **THEN** vuelve el manager, `api` no se abrió, y su vista previa lo dice

### Requirement: Filtrar por labels
`f` SHALL abrir la lista de labels para elegir una o varias: `espacio` marca, `enter` aplica y `esc` descarta. Con un filtro, el manager SHALL mostrar solo los workspaces de proyectos con alguna de esas labels y decir arriba cuáles están elegidas. SHALL recordar el último filtro en este host y arrancar con él. Si ninguna de las recordadas existe, SHALL decirlo en vez de mostrar todo.

#### Scenario: Un cliente
- **WHEN** el usuario elige `acme`
- **THEN** solo se ven sus workspaces, arriba dice `acme`, y al volver a abrir el manager sigue elegida

#### Scenario: Cancelar
- **WHEN** con `acme` puesta el usuario pulsa `f`, marca otra y pulsa `esc`
- **THEN** el filtro sigue siendo `acme`

### Requirement: El filtro no nombra lo demás
Con un filtro, el manager MUST NOT nombrar en ningún lugar, salvo en la lista que abre `f`, otras labels ni proyectos, workspaces o targets que solo son de ellas: tampoco en avisos, errores, el menú, ni en respuestas que llegan después de cambiarlo. MUST NOT consultar los targets que no quedan a la vista.

#### Scenario: Servidor de otro cliente
- **WHEN** `vps` solo tiene workspaces de `globex`, no responde, y el filtro es `acme`
- **THEN** no hay ningún aviso de `vps` ni se intenta conectar

#### Scenario: Respuesta tardía
- **WHEN** el usuario abre `infra`, de `globex`, cambia el filtro a `acme`, y la apertura falla después
- **THEN** la pantalla no nombra `infra`

### Requirement: Buscar
`/` SHALL reducir la lista mientras se escribe, por workspace, proyecto y target, dentro del filtro puesto, y lo buscado SHALL verse en el título de la lista. Mientras se escribe, `enter` SHALL abrir el elegido, que es el primero que coincide, y `esc`, quitar la búsqueda y volver a lo que estaba elegido. `↑` o `↓` SHALL dejar de escribir: la lista sigue reducida, se mueve lo elegido y valen todas las teclas. Con la búsqueda puesta, `esc` SHALL quitarla, y `/`, seguir escribiendo.

#### Scenario: Abrir por nombre
- **WHEN** el usuario escribe `/pag` y pulsa `enter`
- **THEN** se abre el primer workspace que coincide

#### Scenario: Cancelar
- **WHEN** `api` está elegido y el usuario escribe `/web` y pulsa `esc`
- **THEN** la lista vuelve completa, con `api` elegido

#### Scenario: Buscar y actuar
- **WHEN** el usuario escribe `/mig`, pulsa `↓` y después `espacio`
- **THEN** la lista sigue reducida a lo que coincide con `mig`, el menú es el del workspace elegido, y `esc`, ya fuera del menú, devuelve la lista completa

### Requirement: Menú de acciones
`espacio` SHALL abrir un menú con las acciones posibles en ese momento, cada una con su tecla si la tiene. Escribir SHALL filtrarlo, también con el nombre de un workspace, para elegirlo; si lo escrito es la tecla de una acción, esa SHALL quedar primera. MUST NOT ofrecer una acción que no se puede hacer.

#### Scenario: Por tecla
- **WHEN** `api` está en marcha y el usuario pulsa `espacio`, `x`, `enter`
- **THEN** el manager pregunta si apagar `api`

#### Scenario: Por nombre
- **WHEN** el usuario pulsa `espacio`, escribe `web` y pulsa `enter`
- **THEN** `web` queda elegido, sin abrirse

### Requirement: Apagar con confirmación
Apagar SHALL estar solo en el menú, y SHALL preguntar antes, diciendo que se cierran las sesiones y lo que esté corriendo. Se confirma con `enter` y se cancela con `esc`. Un error, como `workspace.busy`, SHALL quedar en la vista previa.

#### Scenario: Cancelar
- **WHEN** el usuario elige apagar `api` y pulsa `esc`
- **THEN** `api` sigue en marcha

### Requirement: Íconos en la terminal
El manager SHALL mostrar el ícono de cada proyecto, grande en la vista previa y chico en la lista, como imagen donde la terminal lo permita. Donde no, el grande SHALL dibujarse con bloques de color, y el chico, como un cuadro del color del proyecto. Si falta `rsvg-convert`, los dos SHALL ser ese cuadro. Los íconos MUST NOT demorar la lista ni hacer fallar el manager, y al salir MUST NOT quedar imágenes en la terminal.

#### Scenario: Terminal sin imágenes
- **WHEN** el usuario abre el manager en una terminal que no dibuja imágenes
- **THEN** la vista previa muestra el ícono en bloques de color, la lista, un cuadro del color de cada proyecto, y todo lo demás funciona igual

#### Scenario: Sin rsvg-convert
- **WHEN** `rsvg-convert` no está instalado
- **THEN** cada proyecto se ve con un cuadro de su color, y el manager abre sin errores

### Requirement: Ayuda
`?` SHALL mostrar las teclas del día a día, cada una con lo que hace, y `esc` o `?` la SHALL cerrar. La ayuda SHALL nombrar solo teclas: nunca workspaces, proyectos, targets ni labels.

#### Scenario: Ver las teclas
- **WHEN** el usuario pulsa `?`
- **THEN** ve `enter`, `espacio`, `/`, `f`, `r` y `q` con lo que hace cada una, y `esc` vuelve a la lista

### Requirement: Mouse
El manager SHALL responder al mouse además de al teclado: un clic en una fila de la lista la elige, un doble clic la abre como `enter`, y la rueda mueve lo elegido en la lista, el menú y el filtro. En el menú, un clic SHALL hacer lo que hace `enter` sobre esa fila, y en el filtro, marcar o desmarcar la label. Un clic en una tecla de la barra de abajo SHALL hacer lo que hace esa tecla, y fuera de una ventana abierta, lo que hace `esc`. Apagar MUST NOT quedar a un solo clic.

#### Scenario: Elegir y abrir con el mouse
- **WHEN** el usuario hace clic en la fila de `web` y después doble clic en ella
- **THEN** el primer clic elige `web` sin abrirlo, y el doble clic lo abre en una ventana

#### Scenario: Apagar con el mouse
- **WHEN** el usuario abre el menú con un clic en `espacio` de la barra y hace clic en «apagar api»
- **THEN** el manager pregunta «¿Apagar api?» y no apaga nada hasta que se confirme

### Requirement: Salir
`q` SHALL cerrar el manager y dejar la terminal como estaba. Si hay aperturas en curso, SHALL preguntar si esperarlas o cancelarlas, y MUST NOT salir hasta que terminen de una de las dos formas.

#### Scenario: Apertura en curso
- **WHEN** `api` se está abriendo, el usuario pulsa `q` y elige cancelar
- **THEN** el manager espera a que la apertura se detenga y termina; `yoby open api` funciona después

### Requirement: Pantallas sin lista
Sin workspaces, el manager SHALL decir con qué comandos se crea el primero. Con un catálogo que falta o no es válido, SHALL decirlo y remitir a `yoby init` o a `yoby catalog validate`. En una terminal de menos de 80×24 SHALL pedir agrandarla. Las teclas de la barra inferior SHALL ser siempre las que valen en ese momento.

#### Scenario: Catálogo vacío
- **WHEN** el catálogo no tiene proyectos y el usuario abre el manager
- **THEN** la pantalla nombra `yoby project create` y `yoby workspace create`

### Requirement: Señal de ventana
La fila y la vista previa de un workspace con una ventana abierta en este host SHALL mostrar `▣`, aparte de su estado. El manager SHALL tomarlo de `workspace list` y de una apertura que terminó bien, y quitarlo cuando una consulta posterior diga que ya no la tiene.

#### Scenario: Con ventana
- **WHEN** en Hyprland `api` tiene una ventana abierta y `web` no, y el usuario abre el manager
- **THEN** la fila de `api` tiene `▣` y la de `web` no, y la vista previa de `api` dice que tiene ventana

#### Scenario: La ventana se cerró afuera
- **WHEN** el usuario cierra la ventana de `api` con el manager abierto
- **THEN** al volver a consultar, la fila de `api` ya no tiene `▣`
