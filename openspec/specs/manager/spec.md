# manager Specification

## Purpose
El manager es la pantalla interactiva de yoby. Su día a día muestra qué workspaces están encendidos y cuáles se usaron por última vez, y permite abrirlos y apagarlos sin recordar comandos.

## Requirements

### Requirement: Lista del día a día
El manager SHALL mostrar los workspaces en dos grupos: `encendidos`, los que están en marcha o abriéndose, y `últimos`, los demás. Cada grupo SHALL ir por última apertura en este host, de la más reciente a la más antigua, y al final los que nunca se abrieron, por identificador. Cada fila SHALL mostrar el estado, el workspace con su ícono, el proyecto con su ícono, el target y hace cuánto se abrió.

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
Junto a la lista, el manager SHALL mostrar del workspace elegido su ícono, su estado, su proyecto con el ícono del proyecto, su target, su identidad, sus repositorios declarados y su última apertura. Mientras se abre SHALL mostrar el avance, y si algo falló, el error completo y cómo reintentar. Si no entra en la pantalla, SHALL poder recorrerse con `avpág` y `repág` y con la rueda sobre ella.

#### Scenario: Falló al abrir
- **WHEN** `yoby` no pudo clonar un repositorio de `api`
- **THEN** la vista previa de `api` muestra el mensaje del error, y `enter` reintenta

#### Scenario: Un error que no entra
- **WHEN** a 80×24 el error de `api` tiene más filas de las que entran en la vista previa
- **THEN** la vista previa dice cuántas filas faltan, y `avpág` muestra el final del error sin cambiar lo elegido

#### Scenario: Dos workspaces del mismo proyecto
- **WHEN** el usuario elige `pr-32` y después `pr-32-srv`, del mismo proyecto y sin ícono propio
- **THEN** la vista previa muestra el ícono `dogs:pr-32` y después `dogs:pr-32-srv`, si el proyecto tiene `dogs:pr-32`, y en los dos el del proyecto junto a su nombre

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
`f` SHALL abrir la lista de labels para elegir una o varias: `espacio` o `x` marca, `enter` aplica y `esc` descarta. Con un filtro, el manager SHALL mostrar solo los workspaces de proyectos con alguna de esas labels y decir arriba cuáles están elegidas. SHALL recordar el último filtro en este host y arrancar con él. Si ninguna de las recordadas existe, SHALL decirlo en vez de mostrar todo.

#### Scenario: Un cliente
- **WHEN** el usuario elige `acme`
- **THEN** solo se ven sus workspaces, arriba dice `acme`, y al volver a abrir el manager sigue elegida

#### Scenario: Cancelar
- **WHEN** con `acme` puesta el usuario pulsa `f`, marca otra y pulsa `esc`
- **THEN** el filtro sigue siendo `acme`

#### Scenario: Marcar con x
- **WHEN** el usuario pulsa `f`, `x` sobre `acme` y `enter`
- **THEN** el filtro es `acme`, como con `espacio`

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
`espacio` SHALL abrir un menú con las acciones posibles en ese momento, cada una con su tecla si la tiene. Escribir SHALL filtrarlo, también con el nombre de un workspace, para elegirlo; si lo escrito es la tecla de una acción, esa SHALL quedar primera. La tecla SHALL distinguir mayúsculas: `x` y `X` son acciones distintas. MUST NOT ofrecer una acción que no se puede hacer.

#### Scenario: Por tecla
- **WHEN** `api` está en marcha y el usuario pulsa `espacio`, `x`, `enter`
- **THEN** el manager pregunta si apagar `api`

#### Scenario: Por nombre
- **WHEN** el usuario pulsa `espacio`, escribe `web` y pulsa `enter`
- **THEN** `web` queda elegido, sin abrirse

#### Scenario: Mayúscula y minúscula
- **WHEN** `api` y `web` están en marcha y el usuario pulsa `espacio`, `X`, `enter`
- **THEN** el manager pregunta si apagar todos los encendidos, no solo `api`

### Requirement: Apagar con confirmación
Apagar SHALL estar solo en el menú, y SHALL preguntar antes, diciendo que se cierran las sesiones y lo que esté corriendo. Se confirma con `enter` y se cancela con `esc`. Un error, como `workspace.busy`, SHALL quedar en la vista previa.

#### Scenario: Cancelar
- **WHEN** el usuario elige apagar `api` y pulsa `esc`
- **THEN** `api` sigue en marcha

### Requirement: Íconos en la terminal
El manager SHALL mostrar el ícono del workspace, grande en la vista previa y la ficha y chico delante de su nombre en la lista, y el del proyecto, chico junto a su nombre en la lista y la vista previa, como imagen si la terminal lo permite. Si no, el grande SHALL ir en bloques de color y el chico, en un cuadro del color de su ícono; sin `rsvg-convert`, todos en ese cuadro. Los íconos MUST NOT demorar la lista ni hacer fallar el manager, y al salir MUST NOT quedar imágenes en la terminal.

#### Scenario: Terminal sin imágenes
- **WHEN** el usuario abre el manager en una terminal que no dibuja imágenes
- **THEN** la vista previa muestra el ícono del workspace en bloques de color, cada fila de la lista, un cuadro del color del workspace y otro del de su proyecto, y todo lo demás funciona igual

#### Scenario: Dos íconos en cada fila
- **WHEN** a 80×24 la lista muestra `pr-32` y `pr-32-srv`, del mismo proyecto y sin ícono propio
- **THEN** cada fila lleva delante del nombre del workspace su ícono (`dogs:pr-32` y `dogs:pr-32-srv`, si el proyecto tiene `dogs:pr-32`), y junto al nombre del proyecto, el del proyecto

#### Scenario: Sin rsvg-convert
- **WHEN** `rsvg-convert` no está instalado
- **THEN** cada workspace y cada proyecto se ven con un cuadro de su color, y el manager abre sin errores

### Requirement: Ayuda
`?` SHALL mostrar las teclas del día a día, de la ficha y de los formularios, cada una con lo que hace, y `esc` o `?` la SHALL cerrar y volver a donde se estaba. La ayuda SHALL nombrar solo teclas: nunca workspaces, proyectos, targets, labels ni cuentas.

#### Scenario: Ver las teclas
- **WHEN** el usuario pulsa `?`
- **THEN** ve `enter`, `espacio`, `/`, `f`, `r`, `→`, `c`, `n` y `q` con lo que hace cada una, y `esc` vuelve a la lista

#### Scenario: Desde la ficha
- **WHEN** en la ficha de `api` el usuario pulsa `?` y después `esc`
- **THEN** vuelve la ficha de `api` en la misma pestaña

### Requirement: Mouse
El manager SHALL responder al mouse además de al teclado: un clic en una fila de la lista la elige, un doble clic la abre como `enter`, y la rueda mueve lo elegido en la lista, el menú y el filtro. En el menú, un clic SHALL hacer lo que hace `enter` sobre esa fila, y en el filtro, marcar o desmarcar la label. Un clic en una tecla de la barra de abajo SHALL hacer lo que hace esa tecla, y fuera de una ventana abierta, lo que hace `esc`. Apagar y borrar MUST NOT quedar a un solo clic.

#### Scenario: Elegir y abrir con el mouse
- **WHEN** el usuario hace clic en la fila de `web` y después doble clic en ella
- **THEN** el primer clic elige `web` sin abrirlo, y el doble clic lo abre en una ventana

#### Scenario: Apagar con el mouse
- **WHEN** el usuario abre el menú con un clic en `espacio` de la barra y hace clic en «apagar api»
- **THEN** el manager pregunta «¿Apagar api?» y no apaga nada hasta que se confirme

#### Scenario: Borrar con el mouse
- **WHEN** el usuario abre el menú con un clic y hace clic en «borrar api»
- **THEN** el manager muestra la revisión de `api` y no borra nada hasta que se confirme con el teclado

### Requirement: Salir
`q` SHALL cerrar el manager y dejar la terminal como estaba. Si hay aperturas, creaciones, borrados, apagados de a varios o cambios de experiencia en curso, o se espera un inicio de sesión, SHALL preguntar si esperarlos o cancelarlos, y MUST NOT salir hasta que terminen de una de las dos formas. Una creación que termina mientras se sale MUST NOT abrir el workspace ni ceder la terminal. Cancelar apagar todos MUST NOT empezar a apagar ninguno más.

#### Scenario: Apertura en curso
- **WHEN** `api` se está abriendo, el usuario pulsa `q` y elige cancelar
- **THEN** el manager espera a que la apertura se detenga y termina; `yoby open api` funciona después

#### Scenario: Creación en curso
- **WHEN** `api-login` se está creando, el usuario pulsa `q` y elige cancelar
- **THEN** el manager espera el resultado de la creación y termina sin abrir nada; si la creación no llegó a registrarse, `api-login` no queda en el catálogo

#### Scenario: Esperando un inicio de sesión
- **WHEN** el manager espera el inicio de sesión de una cuenta nueva, el usuario pulsa `q` y elige cancelar
- **THEN** el manager deja de esperar y termina, y `yoby agent account use` vuelve a la cuenta anterior sin pedir un inicio de sesión

#### Scenario: Desistir de salir
- **WHEN** el manager espera un inicio de sesión, el usuario pulsa `q` y después `esc`
- **THEN** el manager sigue abierto y la espera continúa

#### Scenario: Apagar todos en curso
- **WHEN** apagar todos va por el segundo de cinco workspaces, el usuario pulsa `q` y elige cancelar
- **THEN** el manager espera a que termine el apagado en curso, no empieza los que faltan y termina

### Requirement: Pantallas sin lista
Sin proyectos, el manager SHALL ofrecer `n` para crear el primero y después su primer workspace; con proyectos y sin workspaces, `n` para el primero. En los dos casos, `espacio` SHALL ofrecer «nuevo proyecto», y `f`, cambiar el filtro puesto. Con un catálogo que falta o no es válido, SHALL decirlo y remitir a `yoby init` o a `yoby catalog validate`. En una terminal de menos de 80×24 SHALL pedir agrandarla. Las teclas de la barra inferior SHALL ser siempre las que valen en ese momento.

#### Scenario: Catálogo vacío
- **WHEN** el catálogo no tiene proyectos y el usuario abre el manager
- **THEN** la pantalla ofrece `n` para crear el primer proyecto

#### Scenario: Proyectos sin workspaces
- **WHEN** el catálogo tiene el proyecto `api` y ningún workspace, y el usuario abre el manager y pulsa `n`
- **THEN** se abre el formulario de workspace con `api` puesto

#### Scenario: Borrar el último con un filtro
- **WHEN** con el filtro `acme` el usuario borra el único workspace a la vista
- **THEN** la pantalla ofrece `n`, `espacio` y `f`, y con `f` puede cambiar el filtro

### Requirement: Señal de ventana
La fila y la vista previa de un workspace con una ventana abierta en este host SHALL mostrar `▣`, aparte de su estado. El manager SHALL tomarlo de `workspace list` y de una apertura que terminó bien, y quitarlo cuando una consulta posterior diga que ya no la tiene.

#### Scenario: Con ventana
- **WHEN** en Hyprland `api` tiene una ventana abierta y `web` no, y el usuario abre el manager
- **THEN** la fila de `api` tiene `▣` y la de `web` no, y la vista previa de `api` dice que tiene ventana

#### Scenario: La ventana se cerró afuera
- **WHEN** el usuario cierra la ventana de `api` con el manager abierto
- **THEN** al volver a consultar, la fila de `api` ya no tiene `▣`

### Requirement: Ficha del workspace
`→` o `l` SHALL convertir la vista previa del workspace elegido en su ficha: arriba, su ícono, estado, proyecto, target, identidad y, si cabe, último uso, y debajo las pestañas `cuentas`, `experiencia`, `inbox` y `ajustes`. `→`/`l` y `←`/`h` SHALL recorrer las pestañas; `←` en la primera, o `esc`, SHALL volver a la lista con el mismo workspace elegido. `↑`/`↓` SHALL mover dentro de la pestaña, y `avpág`/`repág`, desplazarla.

#### Scenario: Entrar y volver
- **WHEN** `api` está elegido y el usuario pulsa `→`, `→` y `esc`
- **THEN** la ficha de `api` muestra `cuentas` y después `experiencia`, y vuelve la lista con `api` elegido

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
Las pestañas `cuentas`, `experiencia` e `inbox` SHALL consultar el target cada vez que se muestran, sin bloquear: mientras tanto, dicen que consultan y las teclas siguen respondiendo. Un error SHALL quedar en la pestaña con su causa, y `r` SHALL repetir la consulta. Si la conexión necesita preguntar algo, SHALL ofrecer `t` para conectar en la terminal y repetir solo la consulta. Después de cada acción SHALL mostrar lo que quedó. Una respuesta MUST NOT mostrarse en otra visita a la ficha.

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

### Requirement: Nuevo workspace
`n` en la lista, y «nuevo workspace» en el menú de `espacio`, SHALL abrir el formulario de un workspace nuevo con proyecto, target, identidad, rama opcional, nombre e ícono. Sin proyectos, `n` SHALL empezar por el formulario de proyecto. Sin targets que ofrecer, el formulario SHALL decirlo y nombrar `yoby target add`.

#### Scenario: Sin proyectos
- **WHEN** el catálogo no tiene proyectos y el usuario pulsa `n`
- **THEN** se abre el formulario de proyecto, y al crearlo sigue el del workspace con ese proyecto puesto

#### Scenario: Sin targets
- **WHEN** el catálogo no tiene targets y el usuario pulsa `n`
- **THEN** el formulario dice que hace falta uno y nombra `yoby target add`, y no se puede aceptar

### Requirement: Valores sugeridos del workspace nuevo
El proyecto SHALL empezar en el del workspace elegido, y el target, en el de esta máquina si se puede ofrecer. Si el proyecto permite una sola identidad de las que se pueden ofrecer, SHALL quedar puesta sin poder cambiarse; si no permite ninguna, el campo SHALL decirlo y el formulario MUST NOT aceptarse. El nombre SHALL sugerirse a partir del proyecto y la rama, sin repetir uno en uso, y SHALL dejar de seguirlos en cuanto el usuario lo escribe.

#### Scenario: Con un workspace elegido
- **WHEN** `api-fix`, del proyecto `api`, está elegido, `api` permite solo la identidad `cliente`, y el usuario pulsa `n` y escribe `login` como rama
- **THEN** el formulario tiene `api`, el target de esta máquina, `cliente` fija y el nombre `api-login`

#### Scenario: Nombre escrito a mano
- **WHEN** el usuario escribe `pruebas` como nombre y después cambia la rama
- **THEN** el nombre sigue siendo `pruebas`

#### Scenario: Proyecto sin identidades
- **WHEN** el proyecto `docs`, creado con el CLI, no permite ninguna identidad y el usuario lo elige en el formulario
- **THEN** el campo identidad dice que `docs` no permite ninguna, y el formulario no se acepta

### Requirement: Crear sin bloquear
Al aceptar el formulario, el manager SHALL quitar la búsqueda puesta y crear el workspace como `yoby workspace create`, sin bloquearse: la fila nueva SHALL aparecer enseguida, elegida, diciendo que se crea. Al terminar SHALL abrirlo como `enter`, si sigue a la vista. Si la llave del perfil pide su passphrase, SHALL ceder la terminal como al abrir, salvo que el workspace ya no esté a la vista. Mientras se crea, la fila MUST NOT ofrecer otra acción.

#### Scenario: Crear y abrir
- **WHEN** el usuario acepta el formulario de `api-login`
- **THEN** `api-login` aparece elegida diciendo que se crea, el usuario puede moverse y abrir otros mientras tanto, y al terminar se abre su ventana

#### Scenario: Llave con passphrase
- **WHEN** la llave de `cliente` tiene passphrase, su agente no está en marcha, y el usuario acepta el formulario de `api-login`
- **THEN** la terminal muestra la pregunta sin restos del manager, y al responderla se crea `api-login` y vuelve el manager con `api-login` elegida

#### Scenario: Cambia el filtro mientras se crea
- **WHEN** el usuario crea `api-login`, de `acme`, y cambia el filtro a `globex` antes de que termine
- **THEN** al terminar no se abre ninguna ventana, no se cede la terminal, y la pantalla no nombra `api-login`

### Requirement: Creación fallida
Si la creación falla y el workspace no quedó en el catálogo, la fila SHALL quedar con el error completo en la vista previa: `⏎` SHALL volver al formulario con los mismos datos, `t` SHALL repetirla con la terminal si falló la conexión SSH, y el menú de `espacio` SHALL ofrecer quitarla de la lista. Esa fila MUST NOT ofrecer abrir otra ventana, la ficha, las cuentas, apagar ni borrar.

#### Scenario: Falla el clonado
- **WHEN** no se puede clonar un repositorio de `api` al crear `api-login`
- **THEN** la vista previa de `api-login` muestra el error, `api-login` no queda en el catálogo, y `⏎` vuelve al formulario con `api`, el target, la rama y el nombre que tenía

#### Scenario: Quitarla
- **WHEN** la creación de `api-login` falló y el usuario elige quitarla en el menú de `espacio`
- **THEN** `api-login` sale de la lista y queda elegido otro a la vista

### Requirement: Creación sin registrar y el filtro
Una fila de una creación que todavía no quedó en el catálogo, en curso o fallida, SHALL verse solo si, con el filtro puesto, se ven su proyecto y su target, que se calcula con los workspaces del catálogo, sin contar esa fila. Mientras no se ve, MUST NOT nombrarse, ceder la terminal por ella, consultar su target por ella ni ofrecer reintentar o volver al formulario; vuelve a verse si el filtro la deja de nuevo a la vista.

#### Scenario: Servidor de otro cliente mientras se crea
- **WHEN** sin filtro empieza la creación de `pagos-vps`, del proyecto `pagos` con la label `acme`, en `vps`, que solo tiene workspaces de `globex`, y antes de que termine el usuario elige el filtro `acme`
- **THEN** la lista no muestra `pagos-vps` ni nombra `vps`, el manager no consulta `vps` ni cede la terminal por esa creación, y al quitar el filtro vuelve la fila

#### Scenario: Servidor de otro cliente después del fallo
- **WHEN** sin filtro falla la creación de `pagos-vps`, del proyecto `pagos` con la label `acme`, en `vps`, que solo tiene workspaces de `globex`, y el usuario elige el filtro `acme`
- **THEN** la lista no muestra `pagos-vps` ni nombra `vps`, y al quitar el filtro vuelve la fila con su error

### Requirement: Creación cortada después de registrarse
Si la creación falla y el workspace sí quedó en el catálogo, la fila SHALL ser la de ese workspace, con el error y lo que dice el comando para completarlo, y MUST NOT ofrecer quitarla ni volver al formulario.

#### Scenario: Se cortó después de registrarse
- **WHEN** la conexión con el servidor se corta al confirmar la creación de `api-login`, que ya quedó en el catálogo
- **THEN** la fila de `api-login` es la de un workspace del catálogo, su vista previa muestra el error y cómo completarlo, y el menú no ofrece quitarla ni volver al formulario

### Requirement: Nuevo proyecto
«nuevo proyecto» en el menú de `espacio`, también sin workspaces, SHALL abrir el formulario de un proyecto nuevo con nombre, labels, identidades, repositorios e ícono. Las labels SHALL poder marcarse entre las existentes o escribirse nuevas, que se agregan con `⏎`. SHALL hacer falta al menos una identidad; sin identidades que ofrecer, el formulario SHALL decirlo, nombrar `yoby identity add` y MUST NOT aceptarse. Al aceptar, SHALL crearlo como `yoby project create` y decir que se creó.

#### Scenario: Crear un proyecto
- **WHEN** el usuario elige «nuevo proyecto», escribe `pagos`, marca la identidad `cliente` y la label `acme`, y acepta
- **THEN** `yoby project list` muestra `pagos` con `cliente` y `acme`, y el manager dice que se creó

#### Scenario: Sin identidades
- **WHEN** el catálogo no tiene identidades y el usuario abre el formulario de proyecto
- **THEN** el formulario dice que no hay identidades que ofrecer y nombra `yoby identity add`, y no se puede aceptar

### Requirement: Proyecto nuevo desde el formulario de workspace
El campo proyecto del formulario de workspace SHALL tener, al final, la opción «nuevo proyecto…». Elegida, la barra SHALL decir que `⏎` la abre; solo `⏎` la abre, y el formulario de workspace MUST NOT aceptarse con ella puesta. Al crear el proyecto, SHALL volver al formulario de workspace con el proyecto nuevo puesto y sin perder lo demás; si se cancela, SHALL volver sin cambios.

#### Scenario: Desde el formulario de workspace
- **WHEN** en el formulario de workspace, con la rama `login` escrita, el usuario elige «nuevo proyecto…», pulsa `⏎` y crea `pagos` con la identidad `cliente`
- **THEN** vuelve el formulario de workspace con `pagos`, la rama `login` y el nombre `pagos-login`

#### Scenario: Pasar por la opción
- **WHEN** el usuario recorre los proyectos con `→` y pasa por «nuevo proyecto…» sin pulsar `⏎`
- **THEN** el formulario de proyecto no se abre

### Requirement: Repositorios del proyecto en el formulario
El campo de repositorios SHALL aceptar una lista ordenada, donde el primero es el principal: cada uno se agrega escribiendo su URL y `⏎`, o con `ctrl+f`, eligiendo una carpeta de este host en el selector de carpetas, que se agrega como ruta absoluta. Junto al campo SHALL decir que un servidor remoto clona desde esa misma ruta en el servidor. `backspace` con la entrada vacía SHALL quitar el último. Un proyecto sin repositorios SHALL ser válido.

#### Scenario: Una carpeta local
- **WHEN** en el campo de repositorios el usuario pulsa `ctrl+f`, entra en `~/src/pagos` y la elige
- **THEN** la lista suma la ruta absoluta de `~/src/pagos`, sin `~`

### Requirement: Repositorio que no se puede agregar
Un repositorio no válido o con un nombre repetido SHALL quedar como error en el campo al agregarlo, sin cambiar la lista.

#### Scenario: Nombre repetido
- **WHEN** el usuario agrega `git@host:org/api.git` y después `https://otro/api`
- **THEN** el campo dice que ya hay un repositorio `api`, y la lista no cambia

### Requirement: Ícono en el formulario de proyecto
El formulario de proyecto SHALL mostrar el ícono que tendrá el proyecto, con su nombre como semilla, y permitir cambiar su estilo entre los que yoby admite, con la vista previa al día. Sin cambiarlo, el proyecto SHALL llevar el ícono por defecto.

#### Scenario: Cambiar el estilo
- **WHEN** el usuario escribe `pagos` como nombre y cambia el estilo a `rings`
- **THEN** la vista previa muestra `rings:pagos`, y el proyecto creado lo declara

### Requirement: Teclas de los formularios
En un formulario, solo `tab`, `⏎` o un clic SHALL cambiar de campo; `shift+tab` SHALL volver al anterior. En un campo de varias opciones, `↑` y `↓` SHALL moverse dentro del campo, sin salir de él, y cada opción SHALL verse como una casilla, `[ ]` o `[x]`, como en el filtro de labels. `←` y `→` SHALL cambiar una opción de una línea, y `espacio` o `x`, marcar o desmarcar la opción bajo el cursor. La barra de abajo SHALL decir las teclas del campo elegido.

#### Scenario: Elegir con el teclado
- **WHEN** en el campo labels del formulario de proyecto el usuario pulsa `↓` y `espacio`
- **THEN** queda marcada la segunda label, y la barra dice que `espacio` y `x` marcan

#### Scenario: Las flechas no sacan del campo
- **WHEN** el usuario pulsa `↑` en la primera opción de labels, o `↓` en la fila donde se escribe una label nueva
- **THEN** sigue en el campo labels; y en el campo nombre, `↑` y `↓` no cambian de campo

#### Scenario: Escribir una label nueva
- **WHEN** con el cursor sobre una opción de labels el usuario escribe `nueva` y pulsa `⏎`, y después escribe `xtra` y pulsa `⏎`
- **THEN** la primera letra lleva el cursor a la fila de una nueva, donde `x` se escribe como letra, y `nueva` y `xtra` quedan agregadas y marcadas; sobre una opción, `x` la marca

#### Scenario: A 80×24
- **WHEN** a 80×24 el formulario de proyecto tiene cuatro repositorios y el usuario pasa al campo ícono
- **THEN** el formulario se desplaza para mostrar el campo elegido, y el campo ícono y su vista previa se ven

### Requirement: Aceptar o cancelar un formulario
Cada formulario SHALL terminar en una fila «crear»: `⏎` SHALL pasar al campo siguiente y, en esa fila, aceptar. `esc` SHALL cerrar el formulario sin crear nada. Al aceptar, un dato que falta o no es válido SHALL quedar como error en su campo, que queda elegido; las reglas SHALL ser las mismas que aplica el comando que crea.

#### Scenario: Nombre no válido
- **WHEN** el usuario escribe `Mi API` como nombre de un workspace y acepta
- **THEN** el campo nombre dice que van minúsculas, números y guiones, queda elegido, y no se creó nada

#### Scenario: Cancelar
- **WHEN** el usuario completa el formulario de proyecto y pulsa `esc`
- **THEN** no se creó nada, y vuelve a donde estaba

### Requirement: Formularios dentro del filtro
Con un filtro, los formularios y sus errores MUST NOT nombrar otras labels ni proyectos, targets o identidades que solo son de ellas. SHALL ofrecer los targets que tienen un workspace a la vista y los que no tienen ninguno, también si es el de esta máquina, y las identidades que permite un proyecto a la vista y las que no permite ninguno. Un nombre en uso por algo oculto, o por una fila que se está creando, SHALL rechazarse sin decir de qué es.

#### Scenario: Servidor de otro cliente
- **WHEN** con el filtro `acme`, `vps` y el target de esta máquina solo tienen workspaces de `globex`, y el usuario abre el formulario de workspace
- **THEN** el campo target no ofrece ninguno de los dos

#### Scenario: Nombre de algo oculto
- **WHEN** con el filtro `acme` el usuario intenta crear el workspace `infra`, que existe y es de `globex`
- **THEN** el campo nombre dice que ese nombre no se puede usar, sin nombrar `globex` ni decir de qué proyecto es

### Requirement: Labels de un proyecto nuevo con el filtro
Con un filtro, un proyecto nuevo SHALL empezar con las labels del filtro y MUST llevar al menos una de ellas.

#### Scenario: Proyecto nuevo con el filtro
- **WHEN** con el filtro `acme` el usuario abre el formulario de proyecto, quita `acme` y acepta
- **THEN** el campo labels dice que hace falta una del filtro, y no se creó nada

### Requirement: Borrar un workspace
«borrar» (`d`) en el menú de `espacio` SHALL abrir enseguida la ventana del borrado, que dice que revisa mientras revisa el workspace como `yoby workspace delete`, sin bloquear el manager; `esc` SHALL cerrarla y cancelar la revisión. Si la revisión falla, SHALL decir por qué sin borrar nada. MUST NOT ofrecerse mientras el workspace se abre, se apaga, se crea o se borra. Si el workspace deja de verse, la ventana SHALL cerrarse sin nombrarlo.

#### Scenario: Mientras se abre
- **WHEN** `api-fix` se está abriendo y el usuario abre el menú de `espacio`
- **THEN** el menú no ofrece borrar `api-fix`

### Requirement: Lo que muestra la revisión del borrado
La revisión SHALL mostrar lo que se borraría: el estado del contenedor, los repositorios, las lanes, las entradas ignoradas por Git, las carpetas con contenido, si quedan restos de un borrado cortado, y el trabajo que se perdería, con la rama y la cantidad de commits sin subir.

#### Scenario: Ver qué se borra
- **WHEN** el usuario elige borrar `api-fix`, en marcha, con dos archivos en el inbox y un `.env` ignorado por Git
- **THEN** la ventana dice que revisa, y después que el contenedor está en marcha, sus repositorios, una entrada ignorada, `inbox/ (2)`, y que no hay trabajo en riesgo

### Requirement: Confirmar el borrado
Si no hay trabajo en riesgo, la ventana SHALL ofrecer «cancelar» y «borrar», con «cancelar» elegida: `←`/`→` o `h`/`l` cambian la elección y `⏎` la hace. Si hay trabajo en riesgo, SHALL decir que escribir el nombre descarta todo, también lo que aparezca después, y solo el nombre del workspace seguido de `⏎` confirma. `esc` SHALL cancelar sin cambiar nada.

#### Scenario: Sin trabajo en riesgo
- **WHEN** el usuario elige borrar `api-fix`, que no tiene trabajo sin subir, pulsa `→` y `⏎`
- **THEN** `api-fix` se borra, sale de la lista y queda elegido otro a la vista

#### Scenario: Un ⏎ distraído
- **WHEN** se abre la ventana del borrado de `api-fix`, sin trabajo en riesgo, y el usuario pulsa `⏎`
- **THEN** la ventana se cierra y `api-fix` no cambió

#### Scenario: Con trabajo en riesgo
- **WHEN** `api-fix` tiene dos commits sin subir en `login` y el usuario elige borrarlo
- **THEN** la ventana dice `login` y 2 commits, `⏎` sin escribir nada no borra, y escribir `api-fix` y pulsar `⏎` lo borra

#### Scenario: Cancelar
- **WHEN** el usuario elige borrar `api-fix` y pulsa `esc`
- **THEN** `api-fix` no cambió

### Requirement: Borrar sin bloquear
Al confirmar, el manager SHALL borrar el workspace sin bloquearse, con la fila diciendo que se borra, y MUST NOT preguntar nada en su terminal. Si la revisión no tenía trabajo en riesgo y aparece trabajo antes de borrar, MUST NOT borrar nada, y la vista previa SHALL decirlo con el estado en que quedó el contenedor. Un error, como `workspace.busy` o un target que no responde, SHALL quedar en la vista previa con la fila en la lista.

#### Scenario: Trabajo que aparece después
- **WHEN** el usuario confirma borrar `api-fix`, sin trabajo en riesgo en la revisión, y antes de que empiece el borrado se hace un commit en `api-fix`
- **THEN** `api-fix` sigue en la lista, y su vista previa dice que no se borró y en qué estado quedó su contenedor

#### Scenario: Otro comando sobre el workspace
- **WHEN** `yoby open api-fix` corre en otra terminal y el usuario confirma borrar `api-fix`
- **THEN** la vista previa de `api-fix` dice que está ocupado, y `api-fix` no cambió

### Requirement: Un workspace borrado no vuelve
Una respuesta de una consulta anterior al borrado MUST NOT devolver a la lista un workspace borrado.

#### Scenario: Consulta tardía
- **WHEN** una consulta del target de `api-fix` empezó antes de borrarlo y responde después
- **THEN** `api-fix` no vuelve a la lista

### Requirement: Ícono en el formulario de workspace
El formulario de workspace SHALL tener un campo ícono con la familia, que empieza en la del ícono del proyecto elegido y sigue al proyecto mientras el usuario no la cambie, y la semilla, que empieza en el nombre y lo sigue mientras el usuario no la escriba. La cabecera del formulario SHALL mostrar el ícono que tendrá el workspace, al día. Al crear, el workspace SHALL quedar con ese ícono, y su archivo MUST NOT declararlo si coincide con el valor por defecto.

#### Scenario: Valores por defecto
- **WHEN** el usuario elige el proyecto `pr-32`, con el ícono `dogs:pr-32`, y escribe el nombre `pr-32-srv`
- **THEN** el campo ícono tiene la familia `dogs` y la semilla `pr-32-srv`, la cabecera muestra ese ícono, y al crear el archivo no declara `icon`

#### Scenario: Otra familia
- **WHEN** en el formulario de `pr-32-srv` el usuario cambia la familia a `rings` con `→` y crea el workspace
- **THEN** el workspace queda con el ícono `rings:pr-32-srv` y su archivo lo declara

#### Scenario: Semilla inválida
- **WHEN** el usuario escribe la semilla `Mi Semilla` o la deja vacía y pulsa ⏎ en «crear»
- **THEN** el formulario no se acepta, el campo semilla queda elegido con el error, y no se crea nada

#### Scenario: Otra semilla
- **WHEN** el usuario escribe la semilla `remoto` y después cambia el nombre
- **THEN** la semilla sigue siendo `remoto`

### Requirement: Experiencia en la ficha
La pestaña `experiencia` SHALL mostrar la revisión de `yoby experience upgrade` del workspace: si está al día o de qué experiencia pasaría a cuál, las diferencias, los choques con el perfil, y si tiene contenedor y está encendido. Debajo SHALL ofrecer dos filas: actualizar, solo con una actualización pendiente y sin choques, y volver a la anterior. Volver MUST NOT consultarse al abrir la pestaña, porque puede descargar la imagen anterior: SHALL revisarse al elegir esa fila.

#### Scenario: Al día
- **WHEN** `api` tiene la experiencia actual de yoby y el usuario abre su pestaña `experiencia`
- **THEN** la pestaña dice que está al día y no ofrece actualizar

#### Scenario: Choque con el perfil
- **WHEN** la revisión de `api` informa un choque con el perfil
- **THEN** la pestaña muestra el choque y no ofrece actualizar

#### Scenario: Sin anterior
- **WHEN** `api` no tiene experiencia anterior y el usuario elige volver a la anterior
- **THEN** la pestaña dice que no tiene una anterior y nada cambia

### Requirement: Aplicar o volver la experiencia de uno
Elegir actualizar, o volver a la anterior una vez revisada, SHALL pedir confirmación con lo que cambia y, si tiene contenedor, que se eliminará y se creará de nuevo la próxima vez que se abra, cerrando sus sesiones si está encendido. Un choque en la revisión de volver SHALL mostrarse y no ofrecer confirmar. La aplicación SHALL correr sin bloquear y, al terminar, con éxito o con error, la pestaña SHALL volver a consultar y mostrar lo que quedó, y la lista, el nuevo estado del workspace.

#### Scenario: Actualizar uno encendido
- **WHEN** `api` está en marcha con la `v1`, yoby trae la `v2`, y el usuario elige actualizar
- **THEN** la confirmación muestra `v1 → v2` con sus diferencias y dice que el contenedor de `api` se eliminará y sus sesiones se cerrarán, y `esc` no cambia nada

#### Scenario: Confirmar
- **WHEN** el usuario confirma actualizar `api`
- **THEN** la pestaña muestra `api` al día con la `v2`, y la lista, `api` sin contenedor

#### Scenario: Volver a la anterior
- **WHEN** `api` tiene una experiencia anterior y el usuario elige volver a ella y confirma
- **THEN** la pestaña muestra la revisión de la vuelta antes de confirmar, y después, `api` con la anterior

#### Scenario: Falla al aplicar
- **WHEN** la actualización de `api` falla después de eliminar su contenedor
- **THEN** la pestaña muestra el error con su causa y vuelve a consultar, sin decir que nada cambió

### Requirement: Lo que tocan las acciones de a varios
Apagar todos y actualizar la experiencia de todos SHALL tocar solo los workspaces registrados que muestra la lista en ese momento, con el filtro de labels y la búsqueda puestos; nunca una creación en curso o fallida. La acción MUST NOT ofrecerse si no hay ninguno. Antes de confirmar, SHALL nombrar los servidores a la vista cuya última consulta falló, sin nombrar sus workspaces, como lo que no puede tocar.

#### Scenario: Con un filtro
- **WHEN** con el filtro `acme`, `api` (de `acme`) e `infra` (de `globex`) están en marcha y el usuario apaga todos
- **THEN** solo `api` queda apagado, y nada nombra `infra`

#### Scenario: Un servidor caído
- **WHEN** `api` está en marcha en la máquina actual, la última consulta a `vps` falló, y el usuario pulsa `espacio`, `X`, `enter`
- **THEN** la confirmación dice que apagará `api` y que no puede tocar los de `vps`

#### Scenario: Una creación en la lista
- **WHEN** `api` está en marcha y `api-nuevo` se está creando en el mismo servidor, y el usuario actualiza la experiencia de todos
- **THEN** la revisión incluye `api` y no `api-nuevo`

### Requirement: Apagar todos los encendidos
El menú `espacio` SHALL ofrecer, con la tecla `X`, apagar todos los encendidos de los que tocan las acciones de a varios. La confirmación SHALL decir cuántos apagará y que se cierran sus sesiones y lo que esté corriendo. Confirmado, SHALL apagarlos de a uno, sin bloquear; el fallo de uno MUST NOT detener a los demás.

#### Scenario: Al final del día
- **WHEN** `api` y `web` están en marcha, `docs` está apagado, y el usuario pulsa `espacio`, `X`, `enter` y `enter`
- **THEN** `api` y `web` quedan apagados y `docs` no se tocó

#### Scenario: Cancelar
- **WHEN** el usuario pulsa `espacio`, `X`, `enter` y `esc`
- **THEN** ningún workspace se apagó

### Requirement: Actualizar la experiencia de todos
El menú `espacio` SHALL ofrecer, con la tecla `U`, actualizar la experiencia de los workspaces que tocan las acciones de a varios. Primero SHALL revisar, por servidor y sin bloquear, con `yoby experience upgrade` sin `--yes`, y mostrar cuántos están al día, cuáles se actualizarían, cuáles de esos tienen contenedor que se eliminará y están encendidos, y qué choques o errores impiden hacerlo en cada servidor.

#### Scenario: Revisar
- **WHEN** `api` está al día y `web` tiene una experiencia anterior a la de yoby, los dos en la máquina actual, y el usuario pulsa `espacio`, `U`, `enter`
- **THEN** la revisión dice que `api` está al día y que `web` se actualizaría

#### Scenario: Todos al día
- **WHEN** todos los que toca están al día y el usuario pulsa `espacio`, `U`, `enter`
- **THEN** la revisión dice que todos están al día y no ofrece aplicar

### Requirement: Aplicar la experiencia de todos
Con algo para actualizar en la revisión de todos, `enter` SHALL aplicar, por servidor, solo los workspaces que esa revisión dio para actualizar, y solo en los servidores cuya revisión terminó sin choques ni errores. Un servidor que falla MUST NOT detener a los demás. Al terminar, SHALL volver a consultar los servidores tocados.

#### Scenario: Solo lo revisado
- **WHEN** la revisión de todos dio `web` para actualizar y `api` al día, y el usuario pulsa `enter`
- **THEN** se actualiza solo `web`

#### Scenario: Choque en un servidor
- **WHEN** la revisión de `vps` informa un choque con el perfil y la de la máquina actual da `web` para actualizar
- **THEN** la revisión nombra el choque de `vps`, y aplicar actualiza solo `web`

#### Scenario: Revisión que falla en un servidor
- **WHEN** la revisión de `vps` falla con un error, aunque traiga workspaces para actualizar
- **THEN** la revisión muestra el error de `vps` y aplicar no toca ninguno de `vps`

### Requirement: Balance de una acción de a varios
Apagar todos y aplicar la experiencia de todos SHALL mostrar, mientras corren y al terminar, cómo le fue a cada workspace: hecho, en curso, sin empezar o con su error. Al terminar con algo no hecho, SHALL ofrecer reintentar solo eso; en la experiencia, con una revisión nueva antes de aplicar.

#### Scenario: Uno falla
- **WHEN** al apagar todos, `web` falla con `workspace.busy` y `api` se apaga
- **THEN** el balance muestra `api` apagado y `web` con su error, y reintentar intenta solo `web`

### Requirement: Resultado de un servidor con error
Al aplicar la experiencia de todos, el resultado de un servidor SHALL tomarse por workspace aunque traiga un error: actualizado o al día es hecho, y fallido queda con su error. Un workspace pedido que no aparece en el resultado, o sigue pendiente sin error propio, SHALL quedar con el error del servidor. Ese error SHALL mostrarse aunque todos hayan quedado hechos.

#### Scenario: Fallo parcial en un servidor
- **WHEN** al aplicar la experiencia en la máquina actual, `api` queda actualizado y `web` falla
- **THEN** el balance muestra `api` hecho y `web` con su error, y reintentar revisa solo `web`

#### Scenario: Servidor ocupado
- **WHEN** al aplicar la experiencia, el servidor `vps` responde `workspace.busy` sin resultados por workspace
- **THEN** el balance muestra con ese error todos los de `vps` que se le pidieron

#### Scenario: Corte después de aplicar
- **WHEN** al aplicar la experiencia en `vps`, `api` y `web` quedan actualizados y después se corta la conexión
- **THEN** el balance muestra los dos hechos y el error de `vps`, y no ofrece reintentar

### Requirement: Ventana de una acción de a varios
`esc` SHALL cerrar la ventana de una acción de a varios sin detener lo que corre. Mientras corre, el menú SHALL ofrecer ver su progreso en vez de empezar otra acción de a varios. Al terminar con la ventana cerrada, el menú SHALL ofrecer ver el resultado, con su reintento, hasta que se cierre la ventana del resultado o empiece otra acción de a varios.

#### Scenario: Cerrar mientras corre
- **WHEN** apagar todos está en curso y el usuario pulsa `esc` y después `espacio`
- **THEN** los apagados siguen, y el menú ofrece ver el progreso y no ofrece apagar todos

#### Scenario: Termina con la ventana cerrada
- **WHEN** el usuario cierra la ventana de apagar todos, `web` falla y el lote termina, y el usuario pulsa `espacio`
- **THEN** el menú ofrece ver el resultado, y desde ahí reintentar `web`

### Requirement: Acción de a varios y cambio de filtro
Si el filtro cambia mientras una acción de a varios corre o tiene un resultado para ver, su ventana MUST NOT nombrar workspaces ni servidores que el filtro nuevo oculta, y solo SHALL contar cuántos más hay. Al terminar, SHALL volver a consultar solo los servidores tocados que sigan a la vista. Reintentar MUST NOT incluir workspaces ocultos. Lo que ya estaba confirmado SHALL seguir, también lo oculto: el filtro no cancela.

#### Scenario: Cambiar de cliente a mitad
- **WHEN** con el filtro `acme` apagar todos va por `api`, de cinco, el usuario cambia el filtro a `globex` y después abre el progreso
- **THEN** los cinco se siguen apagando, y la ventana no nombra ninguno de `acme`, solo cuántos hay ocultos

### Requirement: Errores de las acciones nuevas y el filtro
Los errores y avisos de la pestaña `experiencia` y de las acciones de a varios SHALL pasar por la regla del filtro: uno que nombra algo oculto MUST NOT mostrarse entero, y SHALL remitir al comando del CLI que lo muestra.

#### Scenario: Aviso que nombra un workspace oculto
- **WHEN** con el filtro `acme`, aplicar la experiencia en la máquina actual devuelve un aviso que nombra `infra`, de `globex`
- **THEN** el balance dice que hubo un aviso que se ve con `yoby experience upgrade`, sin nombrar `infra`
