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
`?` SHALL mostrar las teclas del día a día y de la ficha, cada una con lo que hace, y `esc` o `?` la SHALL cerrar y volver a donde se estaba. La ayuda SHALL nombrar solo teclas: nunca workspaces, proyectos, targets, labels ni cuentas.

#### Scenario: Ver las teclas
- **WHEN** el usuario pulsa `?`
- **THEN** ve `enter`, `espacio`, `/`, `f`, `r`, `→`, `c` y `q` con lo que hace cada una, y `esc` vuelve a la lista

#### Scenario: Desde la ficha
- **WHEN** en la ficha de `api` el usuario pulsa `?` y después `esc`
- **THEN** vuelve la ficha de `api` en la misma pestaña

### Requirement: Mouse
El manager SHALL responder al mouse además de al teclado: un clic en una fila de la lista la elige, un doble clic la abre como `enter`, y la rueda mueve lo elegido en la lista, el menú y el filtro. En el menú, un clic SHALL hacer lo que hace `enter` sobre esa fila, y en el filtro, marcar o desmarcar la label. Un clic en una tecla de la barra de abajo SHALL hacer lo que hace esa tecla, y fuera de una ventana abierta, lo que hace `esc`. Apagar MUST NOT quedar a un solo clic.

#### Scenario: Elegir y abrir con el mouse
- **WHEN** el usuario hace clic en la fila de `web` y después doble clic en ella
- **THEN** el primer clic elige `web` sin abrirlo, y el doble clic lo abre en una ventana

#### Scenario: Apagar con el mouse
- **WHEN** el usuario abre el menú con un clic en `espacio` de la barra y hace clic en «apagar api»
- **THEN** el manager pregunta «¿Apagar api?» y no apaga nada hasta que se confirme

### Requirement: Salir
`q` SHALL cerrar el manager y dejar la terminal como estaba. Si hay aperturas en curso o se espera un inicio de sesión, SHALL preguntar si esperarlas o cancelarlas, y MUST NOT salir hasta que terminen de una de las dos formas.

#### Scenario: Apertura en curso
- **WHEN** `api` se está abriendo, el usuario pulsa `q` y elige cancelar
- **THEN** el manager espera a que la apertura se detenga y termina; `yoby open api` funciona después

#### Scenario: Esperando un inicio de sesión
- **WHEN** el manager espera el inicio de sesión de una cuenta nueva, el usuario pulsa `q` y elige cancelar
- **THEN** el manager deja de esperar y termina, y `yoby agent account use` vuelve a la cuenta anterior sin pedir un inicio de sesión

#### Scenario: Desistir de salir
- **WHEN** el manager espera un inicio de sesión, el usuario pulsa `q` y después `esc`
- **THEN** el manager sigue abierto y la espera continúa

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

### Requirement: Ficha del workspace
`→` o `l` SHALL convertir la vista previa del workspace elegido en su ficha: arriba, su ícono, estado, proyecto, target, identidad y, si cabe, último uso, y debajo las pestañas `cuentas`, `inbox` y `ajustes`. `→`/`l` y `←`/`h` SHALL recorrer las pestañas; `←` en la primera, o `esc`, SHALL volver a la lista con el mismo workspace elegido. `↑`/`↓` SHALL mover dentro de la pestaña, y `avpág`/`repág`, desplazarla.

#### Scenario: Entrar y volver
- **WHEN** `api` está elegido y el usuario pulsa `→`, `→` y `esc`
- **THEN** la ficha de `api` muestra `cuentas` y después `inbox`, y vuelve la lista con `api` elegido

#### Scenario: La lista cambia detrás
- **WHEN** la ficha de `api` está abierta y termina de abrirse `web`, que pasa primero en la lista
- **THEN** la ficha sigue siendo la de `api`, y lo que se haga en ella recae sobre `api`

#### Scenario: Elegir otro con el mouse
- **WHEN** la ficha de `api` está abierta y el usuario hace clic en la fila de `web` en la lista
- **THEN** la ficha se cierra y queda elegido `web`

#### Scenario: El workspace deja de verse
- **WHEN** la ficha de `api` está abierta y `api` desaparece del catálogo, o el filtro cambia y lo deja fuera
- **THEN** el manager vuelve a la lista sin nombrar `api`

#### Scenario: El último del filtro
- **WHEN** con un filtro la ficha de `api` está abierta, `api` es el único workspace a la vista, y desaparece del catálogo mientras la ayuda está abierta
- **THEN** al cerrar la ayuda vuelve la lista, sin la ficha y sin nombrar `api`

#### Scenario: Un aviso largo a 80×24
- **WHEN** a 80×24 la pestaña `cuentas` muestra un aviso que no entra
- **THEN** `avpág` muestra el resto, y la última fila se puede elegir

### Requirement: Teclas dentro de la ficha
En la ficha, `f` y `espacio` SHALL funcionar como en la lista y volver a la ficha si su workspace sigue a la vista. La barra de abajo SHALL decir qué hace `⏎` en la fila elegida. Mientras se espera un inicio de sesión en `cuentas`, `esc` SHALL dejar de esperar en vez de volver a la lista, y la barra SHALL decirlo junto a `←` para volver.

#### Scenario: Filtrar desde la ficha
- **WHEN** en la ficha de `api`, de `acme`, el usuario pulsa `f` y elige `acme` y `globex`
- **THEN** vuelve la ficha de `api`, en la misma pestaña

#### Scenario: esc durante la espera
- **WHEN** el manager espera un inicio de sesión en `cuentas` de `api`
- **THEN** la barra ofrece `esc` para dejar de esperar y `←` para volver a la lista

### Requirement: Pestañas que consultan el target
Las pestañas `cuentas` e `inbox` SHALL consultar el target cada vez que se muestran, sin bloquear: mientras tanto, dicen que consultan y las teclas siguen respondiendo. Un error SHALL quedar en la pestaña con su causa, y `r` SHALL repetir la consulta. Si la conexión necesita preguntar algo, SHALL ofrecer `t` para conectar en la terminal y repetir solo la consulta. Después de cada acción SHALL mostrar lo que quedó. Una respuesta MUST NOT mostrarse en otra visita a la ficha.

#### Scenario: Servidor caído
- **WHEN** el target de `api` no responde y el usuario abre su pestaña `cuentas`
- **THEN** la pestaña dice que no responde y por qué, se puede pasar a `ajustes` mientras tanto, y `r` vuelve a intentarlo

#### Scenario: Respuesta tardía
- **WHEN** el usuario abre `inbox` en la ficha de `api`, vuelve a la lista y abre otra vez la ficha de `api` antes de que llegue la respuesta
- **THEN** la pestaña muestra solo la respuesta de la consulta nueva

#### Scenario: La conexión pregunta
- **WHEN** la conexión al target de `api` necesita confirmar su llave de host y el usuario pulsa `t` en la pestaña `cuentas`
- **THEN** la pregunta se hace en la terminal, y al volver la pestaña muestra las cuentas sin haber cambiado ninguna

### Requirement: Lo que muestra la ficha
La ficha SHALL mostrar tal cual los datos del workspace que tiene a la vista: los nombres de sus cuentas, los de los archivos de su inbox y sus carpetas, con los caracteres de control escapados. Los demás nombres SHALL pasar por la regla del filtro: un mensaje o un error que nombra algo oculto MUST NOT mostrarse entero.

#### Scenario: Un nombre con caracteres de control
- **WHEN** el inbox de `api` tiene un archivo cuyo nombre lleva un salto de línea
- **THEN** la pestaña lo muestra en una sola fila, con el salto escapado

#### Scenario: Un error que nombra lo oculto
- **WHEN** con el filtro `acme`, `local.toml` no es válido por una entrada de `infra`, de `globex`, y el usuario abre `ajustes` de `api`
- **THEN** la pestaña dice que hay un error que se ve con el CLI, sin nombrar `infra`

### Requirement: Cuentas en la ficha
La pestaña `cuentas` SHALL mostrar cada agente con cuentas, aunque no tenga ninguna guardada, con las guardadas, la activa, las dañadas y si su sesión no está guardada. Sobre una cuenta SHALL decir en qué otros workspaces cambiaría. `⏎` SHALL dejarla activa, como `yoby agent account use`, sin otra confirmación, y decir lo que el agente necesita para tomarla. MUST NOT ofrecer `⏎` sobre la activa, sobre una dañada ni con la sesión sin guardar.

#### Scenario: Cambiar de cuenta
- **WHEN** en la ficha de `api` el usuario elige la cuenta `trabajo` de `codex` y pulsa `⏎`
- **THEN** `trabajo` queda activa, y la pestaña dice que un `codex` abierto sigue con la anterior y cómo retomar la conversación

#### Scenario: Antes de cambiar
- **WHEN** `api`, `docs` y `web` usan el mismo perfil en el mismo target y el usuario elige una cuenta en la ficha de `api`
- **THEN** antes de pulsar `⏎`, la pestaña dice que el cambio vale también en `docs` y `web`

#### Scenario: Otros que el filtro oculta
- **WHEN** con el filtro `acme`, `api` comparte el perfil con `infra`, de `globex`, y el usuario elige una cuenta en la ficha de `api`
- **THEN** la pestaña dice que el cambio vale también en workspaces fuera del filtro, sin nombrar `infra` ni decir cuántos son

#### Scenario: Sesión sin guardar
- **WHEN** la sesión de `claude` no está guardada y el usuario abre la pestaña `cuentas`
- **THEN** la pestaña lo dice, ofrece `s` para guardarla, y no ofrece `⏎` ni `+` en `claude`

### Requirement: Ir a las cuentas
`c` en la lista SHALL abrir la ficha del workspace elegido en la pestaña `cuentas`. MUST NOT ofrecerse si la última consulta de su target falló; `→` SHALL abrir la ficha igual.

#### Scenario: Desde la lista
- **WHEN** `api` está elegido y el usuario pulsa `c`
- **THEN** se abre la ficha de `api` en la pestaña `cuentas`

#### Scenario: Servidor que no responde
- **WHEN** el último intento de consultar el target de `api` dijo que no responde
- **THEN** ni la barra ni el menú ofrecen `c` para `api`, y `→` abre igual la ficha

### Requirement: Guardar una sesión
En `cuentas`, `s` SHALL ofrecerse solo en un agente con una sesión sin guardar: SHALL pedir un nombre y guardarla con él, como `yoby agent account save`. Si al guardar la sesión ya está guardada, MUST NOT renombrar esa cuenta. Un nombre vacío SHALL cancelar. Los errores SHALL quedar en la pestaña.

#### Scenario: Guardar la primera
- **WHEN** `claude` tiene una sesión sin guardar y ninguna cuenta, y el usuario pulsa `s`, escribe `personal` y pulsa `⏎`
- **THEN** la pestaña muestra `personal` como activa

#### Scenario: Ya se guardó desde otro lado
- **WHEN** el usuario pulsa `s` y, mientras escribe `personal`, guarda esa sesión como `trabajo` desde el CLI, y después pulsa `⏎`
- **THEN** la cuenta sigue llamándose `trabajo`, y la pestaña la muestra como activa

### Requirement: Agregar una cuenta
En `cuentas`, `+` SHALL pedir un nombre para otra cuenta del agente elegido, diciendo antes que el agente quedará sin sesión y en qué otros workspaces. Al aceptar, como `yoby agent account use --new`, SHALL decir cómo iniciar la sesión recién cuando el agente quedó sin ella, y esperarla sin bloquear el manager para guardarla. Mientras tanto, `esc` en la pestaña SHALL dejar de esperar sin perder ninguna sesión, y decir cómo volver a la anterior si la había.

#### Scenario: Agregar otra
- **WHEN** `personal` está activa, el usuario pulsa `+`, escribe `trabajo`, pulsa `⏎` e inicia sesión en `claude` dentro de `api` con otra cuenta
- **THEN** mientras espera, el manager responde y la pestaña dice que espera; después, `personal` y `trabajo` están guardadas y `trabajo` activa

#### Scenario: Dejar de esperar
- **WHEN** el manager espera el inicio de sesión de `trabajo` y el usuario pulsa `esc` en la pestaña
- **THEN** la pestaña dice cómo volver a `personal`, y `⏎` sobre `personal` la deja activa sin pedir un inicio de sesión

#### Scenario: Nombre en uso
- **WHEN** el usuario pulsa `+` y escribe `personal`, que ya existe
- **THEN** la pestaña muestra el error, no dice que se inicie sesión, y la sesión de `claude` no cambió

### Requirement: Una espera por workspace
Cada workspace SHALL tener como mucho una espera de inicio de sesión. Mientras dura, su pestaña `cuentas` MUST NOT ofrecer `⏎`, `+` ni `s`, y salir de la ficha MUST NOT cortarla.

#### Scenario: Salir de la ficha mientras espera
- **WHEN** el manager espera el inicio de sesión de `trabajo`, el usuario vuelve a la lista y después abre otra vez la ficha de `api`
- **THEN** la espera siguió todo el tiempo, y la pestaña `cuentas` la muestra

#### Scenario: Otro agente mientras espera
- **WHEN** el manager espera el inicio de sesión de una cuenta de `claude` en `api`, y el usuario elige `codex` en la misma pestaña
- **THEN** la pestaña no ofrece `+`, `s` ni `⏎`, y `esc` sigue cortando la espera de `claude`

### Requirement: Inbox en la ficha
La pestaña `inbox` SHALL listar los archivos del inbox del workspace, del más nuevo al más viejo, con su tamaño y su antigüedad. `⏎` SHALL ofrecer borrar los de más de 7 días, primero, o todos, cada opción con sus archivos; una opción sin archivos MUST NOT ofrecerse. Confirmar SHALL ser un paso aparte, y `esc` SHALL cancelar. Con el inbox vacío, MUST NOT ofrecer `⏎`.

#### Scenario: Limpiar los viejos
- **WHEN** el inbox de `api` tiene tres archivos, uno de hace diez días, y el usuario pulsa `⏎`, elige los de más de 7 días y confirma
- **THEN** se borra ese archivo, la pestaña lo dice y muestra los otros dos

#### Scenario: Cancelar
- **WHEN** el usuario pulsa `⏎`, elige «todos» y pulsa `esc`
- **THEN** no se borra nada

### Requirement: Borrar lo confirmado del inbox
Al confirmar, la ficha SHALL borrar solo los archivos de la opción elegida, y solo los que siguen siendo los mismos. Después SHALL decir cuántos se borraron y nombrar los que se omitieron o fallaron, con el motivo.

#### Scenario: Llegó otro archivo
- **WHEN** el usuario eligió «todos» con dos archivos a la vista, llega un tercero por `yoby send`, y el usuario confirma
- **THEN** se borran los dos que vio, y el tercero queda

#### Scenario: Reemplazado con el mismo nombre
- **WHEN** el usuario eligió `datos.csv` para borrar y, antes de confirmar, un proceso lo reemplaza por otro archivo con el mismo nombre, tamaño y fecha
- **THEN** el reemplazo no se borra, y la pestaña lo nombra como omitido

### Requirement: Ajustes en la ficha
La pestaña `ajustes` SHALL mostrar dónde se abren las rutas y la carpeta de descargas del workspace, cada uno con su origen: por defecto, de este host o del workspace. `⏎` sobre uno SHALL cambiarlo para el workspace, como `yoby workspace settings`: el lugar, eligiendo entre los posibles por su nombre en español y su valor del CLI, y la carpeta, eligiéndola en el selector de carpetas o escribiéndola.

#### Scenario: Cambiar el lugar
- **WHEN** en `ajustes` de `api` el usuario elige el lugar, pulsa `⏎` y elige «pestaña (tab)»
- **THEN** la pestaña muestra «pestaña» con origen del workspace, y `yoby workspace settings api` dice `tab`

### Requirement: Heredar y valores no válidos
Si un ajuste es del workspace, `⏎` sobre él SHALL ofrecer también volver a heredar. Una carpeta vacía SHALL cancelar, y un valor no válido SHALL quedar como error en la pestaña, sin cambiar nada.

#### Scenario: Volver a heredar
- **WHEN** la carpeta de descargas de `api` es del workspace y el usuario elige heredar
- **THEN** la pestaña muestra la carpeta general, con su origen

#### Scenario: Carpeta relativa
- **WHEN** el usuario escribe `descargas` como carpeta
- **THEN** la pestaña dice que tiene que ser absoluta o empezar con `~/`, y la carpeta no cambia

### Requirement: Selector de carpetas
El manager SHALL tener un selector de carpetas de este host, que sirva a cualquier ajuste que pida una carpeta. SHALL mostrar las carpetas dentro de la actual, por nombre, y permitir entrar en una, subir a la de arriba, mostrar u ocultar las ocultas y elegir la actual. SHALL empezar en la carpeta del ajuste, o en la más cercana que exista hacia arriba, o en el home. Desde el selector SHALL poder escribirse la ruta. `esc` SHALL cerrarlo sin cambiar nada.

#### Scenario: Elegir navegando
- **WHEN** en `ajustes` de `api`, con la carpeta de descargas heredada, el usuario pulsa `⏎`, entra en `~/Descargas`, después en `trabajo`, y elige esta carpeta
- **THEN** la pestaña muestra `~/Descargas/trabajo` con origen del workspace

#### Scenario: Cerrar sin elegir
- **WHEN** el usuario abre el selector, entra en otra carpeta y pulsa `esc`
- **THEN** el ajuste no cambia

#### Scenario: Carpeta que no se puede leer
- **WHEN** el usuario entra en una carpeta sin permiso de lectura
- **THEN** el selector lo dice y sigue en la carpeta de antes

### Requirement: Crear una carpeta en el selector
En el selector SHALL poder crearse una carpeta nueva dentro de la actual, escribiendo su nombre, y quedar elegida en la lista. Un nombre vacío SHALL cancelar. Un nombre con `/`, `.` o `..`, o uno que ya existe, SHALL quedar como error en el selector, sin crear nada.

#### Scenario: Crear y elegir
- **WHEN** en `~/Descargas` el usuario crea la carpeta `capturas`, entra en ella y la elige
- **THEN** `~/Descargas/capturas` existe y es la carpeta de descargas de `api`

#### Scenario: Ya existe
- **WHEN** el usuario crea `trabajo` en `~/Descargas`, donde ya existe
- **THEN** el selector dice que ya existe, y no cambia nada

### Requirement: Ficha con el mouse
En la ficha, un clic en una pestaña SHALL mostrarla, un clic en una fila SHALL elegirla y un doble clic SHALL hacer lo que hace `⏎` sobre ella. Borrar archivos del inbox MUST NOT quedar a un solo clic ni a un doble clic: siempre pide confirmar.

#### Scenario: Cambiar de cuenta con el mouse
- **WHEN** el usuario hace clic en la pestaña `cuentas` y doble clic en `trabajo`
- **THEN** `trabajo` queda activa
