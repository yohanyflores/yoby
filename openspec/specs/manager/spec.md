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
`?` SHALL mostrar las teclas del día a día, de administrar, de la ficha y de los formularios, cada una con lo que hace, y `esc` o `?` la SHALL cerrar y volver a donde se estaba. La ayuda SHALL nombrar solo teclas: nunca workspaces, proyectos, targets, labels ni cuentas.

#### Scenario: Ver las teclas
- **WHEN** el usuario pulsa `?`
- **THEN** ve `enter`, `espacio`, `/`, `f`, `r`, `→`, `c`, `n`, `tab` y `q` con lo que hace cada una, y `esc` vuelve a la lista

#### Scenario: Desde la ficha
- **WHEN** en la ficha de `api` el usuario pulsa `?` y después `esc`
- **THEN** vuelve la ficha de `api` en la misma pestaña

#### Scenario: Desde administrar
- **WHEN** en administrar, con la lista de servidores, el usuario pulsa `?`
- **THEN** ve `tab`, `J K`, `n`, `e` y `r` con lo que hace cada una, y `esc` vuelve a la lista de servidores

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
`q` SHALL cerrar el manager y dejar la terminal como estaba. SHALL preguntar si esperar o cancelar lo que esté en curso, y MUST NOT salir hasta que termine de una de las dos formas. Esto vale para:
- aperturas, creaciones, borrados y apagados de a varios;
- cambios de experiencia;
- pruebas de conexión;
- guardados o borrados de un servidor, una identidad o un proyecto;
- consultas, instalaciones o actualizaciones de agentes;
- fijar herramientas, y revisar, aplicar o retirar una importación de mise (editar la configuración de mise tiene la terminal, así que no cuenta);
- la espera de un inicio de sesión.

Una creación que termina mientras se sale MUST NOT abrir el workspace ni ceder la terminal. Cancelar apagar todos MUST NOT empezar a apagar ninguno más. Cancelar la actualización de un agente MUST dejarlo usable en ese servidor: con la versión que estaba en uso o, si la activación de la nueva ya había terminado, con la nueva. Cancelar una primera instalación puede dejar el agente sin instalar, y MUST poder repetirse.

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

#### Scenario: Prueba de conexión en curso
- **WHEN** la prueba de `vps-1` espera la conexión, el usuario pulsa `q` y elige cancelar
- **THEN** el manager corta la prueba y termina

#### Scenario: Actualización de un agente en curso
- **WHEN** `claude` se está actualizando en `vps-1`, el usuario pulsa `q` y elige cancelar
- **THEN** el manager corta la actualización y termina, y `claude` funciona en `vps-1`, con la versión que tenía o, si ya se había activado, con la nueva

#### Scenario: Fijar herramientas en curso
- **WHEN** se están fijando las herramientas de `pagos`, el usuario pulsa `q` y elige cancelar
- **THEN** el manager corta la operación y termina, y el catálogo queda como antes o con el commit del lockfile completo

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
`→` o `l` SHALL convertir la vista previa del workspace elegido en su ficha: arriba, su ícono, estado, proyecto, target, identidad y, si cabe, último uso, y debajo las pestañas `cuentas`, `experiencia`, `puertos`, `inbox` y `ajustes`. `→`/`l` y `←`/`h` SHALL recorrer las pestañas; `←` en la primera, o `esc`, SHALL volver a la lista con el mismo workspace elegido. `↑`/`↓` SHALL mover dentro de la pestaña, y `avpág`/`repág`, desplazarla.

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
Las pestañas `cuentas`, `experiencia`, `puertos` e `inbox` SHALL consultar el target cada vez que se muestran, salvo `puertos` de un workspace que el manager sabe apagado, sin bloquear: mientras tanto, dicen que consultan y las teclas siguen respondiendo. Un error SHALL quedar en la pestaña con su causa, y `r` SHALL repetir la consulta. Si la conexión necesita preguntar algo, SHALL ofrecer `t` para conectar en la terminal y repetir solo la consulta. Después de cada acción SHALL mostrar lo que quedó. Una respuesta MUST NOT mostrarse en otra visita a la ficha.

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
La pestaña `inbox` SHALL listar los archivos del inbox del workspace, del más nuevo al más viejo, con su tamaño y su antigüedad. El menú de acciones SHALL ofrecer lo que se puede hacer con el archivo elegido, subir y limpiar. Limpiar SHALL ofrecer borrar los de más de 7 días, primero, o todos, cada opción con sus archivos; una opción sin archivos MUST NOT ofrecerse. Confirmar SHALL ser un paso aparte, y `esc` SHALL cancelar. Con el inbox vacío, MUST NOT ofrecer `⏎` ni limpiar.

#### Scenario: Limpiar los viejos
- **WHEN** el inbox de `api` tiene tres archivos, uno de hace diez días, y el usuario elige limpiar en el menú, los de más de 7 días, y confirma
- **THEN** se borra ese archivo, la pestaña lo dice y muestra los otros dos

#### Scenario: Cancelar
- **WHEN** el usuario elige limpiar, elige «todos» y pulsa `esc`
- **THEN** no se borra nada

### Requirement: Borrar lo confirmado del inbox
Al confirmar, la ficha SHALL borrar solo los archivos de la opción elegida, y solo los que siguen siendo los mismos. Después SHALL decir cuántos se borraron y nombrar los que se omitieron o fallaron, con el motivo.

#### Scenario: Llegó otro archivo
- **WHEN** el usuario eligió «todos» con dos archivos a la vista, llega un tercero por `yoby send`, y el usuario confirma
- **THEN** se borran los dos que vio, y el tercero queda

#### Scenario: Reemplazado con el mismo nombre
- **WHEN** el usuario eligió `datos.csv` para borrar y, antes de confirmar, un proceso lo reemplaza por otro archivo con el mismo nombre, tamaño y fecha
- **THEN** el reemplazo no se borra, y la pestaña lo nombra como omitido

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
La revisión SHALL mostrar lo que se borraría: el estado del contenedor, los repositorios, las lanes, las entradas ignoradas por Git, las carpetas con contenido, los servicios cuyos datos se perderían, si quedan restos de un borrado cortado, y el trabajo que se perdería, con la rama y la cantidad de commits sin subir.

#### Scenario: Ver qué se borra
- **WHEN** el usuario elige borrar `api-fix`, en marcha, con dos archivos en el inbox y un `.env` ignorado por Git
- **THEN** la ventana dice que revisa, y después que el contenedor está en marcha, sus repositorios, una entrada ignorada, `inbox/ (2)`, y que no hay trabajo en riesgo

#### Scenario: Base que se pierde
- **WHEN** `postgres` de `api-fix` tiene datos y el usuario elige borrar `api-fix`
- **THEN** la ventana nombra `postgres` entre los datos que se borrarían, antes de confirmar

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

### Requirement: Modo administrar
`tab` SHALL pasar del día a día a administrar y de administrar al día a día, también sin proyectos ni workspaces, conservando en cada uno lo elegido y su búsqueda. Donde `tab` cambia de modo, un clic en `día a día` o en `administrar` de la barra de arriba SHALL pasar a ese modo, y un clic en `tab`, al otro. Administrar SHALL mostrar tres cosas:
- un panel con las entidades, sin cantidades, agrupadas en `trabajo` (workspaces y proyectos), `máquinas` (servidores y agentes) y `tuyo` (identidades y perfil);
- la lista de la entidad elegida, con cuántos muestra (`2 de 5`);
- la ficha de la fila elegida.

El perfil es uno solo: su lista tiene una sola fila, `perfil`, y las teclas de administrar valen igual que en las demás entidades.

La barra inferior SHALL mostrar `ADMIN` y las teclas que valen en ese momento.

#### Scenario: Ir y volver
- **WHEN** en el día a día está elegido `web`, el usuario pulsa `tab`, elige servidores y pulsa `tab` otra vez
- **THEN** vuelve el día a día con `web` elegido, y otro `tab` muestra de nuevo la lista de servidores

#### Scenario: Cambiar de modo con el mouse
- **WHEN** en el día a día está elegido `web`, el usuario hace clic en `administrar` de la barra de arriba y después en `día a día`
- **THEN** el primer clic muestra administrar, y el segundo vuelve al día a día con `web` elegido

#### Scenario: Catálogo sin proyectos
- **WHEN** el catálogo no tiene proyectos, tiene el target `laptop`, y el usuario pulsa `tab`
- **THEN** administrar muestra `laptop` en la lista de servidores

#### Scenario: Terminal chica
- **WHEN** la terminal mide 80×24 y el usuario está en administrar
- **THEN** el panel, la lista y la ficha entran sin cortar las filas elegidas

#### Scenario: Orden del panel
- **WHEN** el usuario entra en administrar
- **THEN** el panel muestra, en este orden, workspaces, proyectos, servidores, agentes, identidades y perfil

### Requirement: Teclas de administrar
En administrar, `j k` y `↑ ↓` SHALL moverse dentro de la columna; `h l` y `← →` SHALL cambiar de columna y, en la ficha, de pestaña; `⏎` en el panel SHALL ir a la lista, y en la lista, a la ficha; `J K` SHALL cambiar de entidad sin salir de la lista; `/` SHALL buscar en la lista por el identificador, aparte de la búsqueda del día a día; y `esc` SHALL volver a la columna anterior y, desde el panel, al día a día. `espacio` SHALL ofrecer solo las acciones de la entidad elegida y de su fila elegida; apagar todos y actualizar la experiencia de todos SHALL quedar en el día a día.

#### Scenario: Cambiar de entidad desde la lista
- **WHEN** en la lista de servidores el usuario pulsa `J`
- **THEN** se muestra la lista de agentes, con el primero elegido

#### Scenario: Búsquedas aparte
- **WHEN** en el día a día el usuario buscó `api`, pulsa `tab`, elige workspaces y busca `docs`
- **THEN** la lista de administrar muestra `docs`, y al volver con `tab` el día a día sigue buscando `api`

#### Scenario: Menú de un servidor
- **WHEN** en la lista de servidores el usuario pulsa `espacio`
- **THEN** el menú ofrece probar, editar y crear un servidor, y no ofrece apagar todos

### Requirement: Workspaces al administrar
La entidad `workspaces` SHALL listar los workspaces del catálogo a la vista, sin las creaciones que todavía no se registraron, por identificador, con su estado, su proyecto y su target. Su ficha y sus acciones SHALL ser las del día a día y actuar sobre el workspace elegido en administrar.

#### Scenario: Uno que no está entre los últimos
- **WHEN** `docs` nunca se abrió en este host y el usuario elige workspaces en administrar
- **THEN** `docs` está en la lista, y `→` muestra su ficha

#### Scenario: Apagar desde administrar
- **WHEN** en el día a día está elegido `api`, en administrar está elegido `web`, los dos en marcha, y el usuario pulsa `espacio`, `x`, `⏎` en administrar
- **THEN** el manager pregunta si apagar `web`, y al confirmar apaga `web`, no `api`, y en el día a día sigue elegido `api`

### Requirement: Lista de servidores
La entidad `servidores` SHALL listar los servidores a la vista, por identificador, cada uno con su estado, si es esta máquina y su alias SSH. El estado SHALL ser el de la última prueba de su conexión en esta sesión del manager (`listo` si pasaron todas, `incompleto` si conectó pero falló otra, `no responde` si falló la conexión) o, sin prueba, el de la última consulta de sus workspaces (`responde` o `no responde`), o `sin consultar`. Cambiar su alias, su raíz o si es esta máquina SHALL olvidar la prueba anterior. Sin servidores, SHALL ofrecer `n` para crear el primero.

#### Scenario: Servidor sin workspaces
- **WHEN** sin filtro, `vps-2` no tiene workspaces y el usuario elige servidores
- **THEN** `vps-2` está en la lista como `sin consultar`, y el manager no se conectó a `vps-2`

#### Scenario: Servidor que no responde
- **WHEN** la consulta de los workspaces de `vps-1` falló
- **THEN** `vps-1` figura como `no responde`

#### Scenario: Alias cambiado
- **WHEN** `vps-1` figura como `listo` y el usuario le cambia el alias
- **THEN** `vps-1` deja de figurar como `listo` y su pestaña `conexión` dice `sin probar`

### Requirement: Ficha de un servidor
La ficha de un servidor SHALL mostrar si es esta máquina, su alias SSH y su raíz, y las pestañas `conexión`, con el resultado de la última prueba (cada comprobación pasada, fallida con su mensaje, o no comprobada) o `sin probar`, y `workspaces`, con sus workspaces a la vista y su estado. Abrirla MUST NOT conectarse al servidor. En `workspaces`, `⏎` SHALL llevar a la ficha de ese workspace en administrar, y `esc`, de vuelta. Sin workspaces, la pestaña SHALL decirlo.

#### Scenario: Ir a un workspace del servidor
- **WHEN** en la ficha de `vps-1`, pestaña `workspaces`, el usuario elige `api-fix` y pulsa `⏎`
- **THEN** se muestra la ficha de `api-fix`, y `esc` vuelve a la ficha de `vps-1`

### Requirement: Probar la conexión desde el manager
En la ficha o la lista de servidores, `r` SHALL probar la conexión del servidor elegido en segundo plano, sin preguntas, con la misma prueba que `yoby target check`, y mostrar `probando…` hasta el resultado. Una segunda `r` sobre el mismo servidor mientras prueba MUST NOT lanzar otra. Si la conexión pide una passphrase o algo por la terminal, la pestaña SHALL ofrecer `t` para repetir la prueba cediendo la terminal. Una respuesta que llega cuando el servidor ya no está a la vista MUST NOT mostrarse.

#### Scenario: Servidor listo
- **WHEN** el usuario pulsa `r` en la ficha de `vps-1`, que tiene todo lo necesario
- **THEN** la pestaña `conexión` muestra `probando…` y después las cuatro comprobaciones como pasadas, y `vps-1` figura en la lista como `listo`

#### Scenario: Sin plugin de compose
- **WHEN** el usuario prueba `laptop`, cuyo Docker no tiene el plugin de compose
- **THEN** la pestaña muestra `conexión`, `docker` y `git` como pasadas y `compose` fallida con su mensaje, y `laptop` figura como `incompleto`

#### Scenario: Llave con passphrase
- **WHEN** la conexión a `vps-1` necesita la passphrase de una llave y el usuario pulsa `r`
- **THEN** la pestaña muestra el error y ofrece `t`, y `t` repite la prueba con la terminal

### Requirement: Lista de identidades
La entidad `identidades` SHALL listar las identidades a la vista, por identificador, cada una con su nombre y correo de git si los declara, y una marca si le falta en esta máquina alguna de sus llaves o no tiene ninguna. Sin identidades, SHALL ofrecer `n` para crear la primera.

#### Scenario: Llave que falta
- **WHEN** `local.toml` declara para `cliente` la llave `~/.ssh/cliente` y ese archivo no existe
- **THEN** `cliente` aparece en la lista con la marca de la llave que falta

### Requirement: Ficha de una identidad
La ficha de una identidad SHALL mostrar su identidad de git, y las pestañas `llaves`, con las rutas que `local.toml` declara para ella en esta máquina y si cada una existe, y `proyectos`, con los proyectos a la vista que la permiten y los workspaces a la vista que la usan.

#### Scenario: Identidad sin llaves
- **WHEN** `personal` no tiene llaves en `local.toml` y el usuario abre su ficha
- **THEN** la pestaña `llaves` dice que no tiene llaves en esta máquina y que `e` permite agregarlas

### Requirement: Formulario de servidor
En servidores, `n` SHALL abrir el formulario de servidor nuevo, con nombre, alias SSH, raíz y si es esta máquina, y `e`, el mismo formulario con los valores del elegido y el nombre fijo. Un alias vacío SHALL significar sin alias. Al crear, la raíz vacía SHALL dejar la de por defecto; al editar, la raíz empieza con la actual y MUST NOT quedar vacía. «Esta máquina» SHALL ofrecerse solo si `local.toml` no declara otra, y una ya declarada MUST NOT poder desmarcarse. El formulario SHALL validarse con los mismos comandos que el CLI (`target add` y `target edit`), y un error SHALL mostrarse en su campo, sin escribir nada. Aceptar una edición sin cambios SHALL cerrar el formulario diciendo que no había nada que cambiar.

#### Scenario: Servidor nuevo
- **WHEN** sin filtro, el usuario crea `vps-3` con el alias `vps-3`
- **THEN** existe `targets/vps-3.toml` y la lista muestra `vps-3` elegido

#### Scenario: Alias inválido
- **WHEN** el usuario escribe un alias que empieza con `-` y acepta
- **THEN** el error se muestra en el campo del alias y no se escribió nada

#### Scenario: Raíz de un servidor con workspaces
- **WHEN** `vps-1` tiene workspaces y el usuario cambia su raíz en el formulario y acepta
- **THEN** el campo raíz muestra que no se puede cambiar mientras tenga workspaces, y `targets/vps-1.toml` no cambia

### Requirement: Sugerencias del alias SSH
Sin filtro, el campo del alias SSH SHALL sugerir los `Host` de `~/.ssh/config`, y de los archivos que incluye, que empiezan por lo escrito, sin los que tienen comodines; y aceptar un alias que no está entre ellos. Con un filtro, MUST NOT sugerir nada. Si `~/.ssh/config` no existe o no se puede leer, el campo SHALL funcionar sin sugerencias.

#### Scenario: Alias sugerido
- **WHEN** sin filtro, `~/.ssh/config` declara `Host vps-1`, `Host vps-2` y `Host *`, y en el formulario el usuario escribe `vps` en el alias
- **THEN** el formulario sugiere `vps-1` y `vps-2`, y no `*`

#### Scenario: Con un filtro
- **WHEN** con el filtro `acme`, `~/.ssh/config` declara `Host globex-prod`, y el usuario escribe `g` en el alias
- **THEN** el formulario no sugiere nada

### Requirement: Probar al crear un servidor
Al crear un servidor con alias que queda a la vista, el manager SHALL probar su conexión como con `r`. Si queda fuera de la vista, MUST NOT probarla.

#### Scenario: Servidor nuevo a la vista
- **WHEN** sin filtro, el usuario crea `vps-3` con el alias `vps-3`
- **THEN** la pestaña `conexión` de `vps-3` muestra `probando…`

#### Scenario: Servidor nuevo con filtro
- **WHEN** con el filtro `acme` el usuario crea el servidor `vps-3` con el alias `vps-3`, sin workspaces
- **THEN** el manager dice que `vps-3` se creó y queda fuera del filtro, la lista de servidores no lo muestra, y no hubo conexión a `vps-3`

### Requirement: Formulario de identidad
En identidades, `n` SHALL abrir el formulario de identidad nueva, con nombre, nombre y correo de git, y llaves SSH de esta máquina, una por fila, y `e`, el mismo formulario con los valores de la elegida y el nombre fijo. Nombre y correo de git SHALL ir juntos. El formulario SHALL validarse con los mismos comandos que el CLI (`identity add` y `identity edit`), y un error SHALL mostrarse en su campo, sin escribir nada. Al guardar, el manager SHALL mostrar los avisos del resultado. Aceptar una edición sin cambios SHALL cerrar el formulario diciendo que no había nada que cambiar. En el campo de llaves, `ctrl+f` SHALL abrir el selector de este host para elegir un archivo, empezando en `~/.ssh`, con las carpetas para recorrer y los archivos sin los `.pub`; elegir un archivo SHALL agregar su ruta a las llaves.

#### Scenario: Elegir la llave con el selector
- **WHEN** en el campo de llaves el usuario pulsa `ctrl+f`, y `~/.ssh` tiene `id_ed25519` e `id_ed25519.pub`
- **THEN** el selector muestra `id_ed25519` y no `id_ed25519.pub`, y elegirlo agrega `~/.ssh/id_ed25519` a las llaves

#### Scenario: Cambiar la llave
- **WHEN** el usuario edita `cliente`, reemplaza su llave por `~/.ssh/nueva`, que existe, y acepta
- **THEN** `local.toml` declara esa llave para `cliente` y el manager avisa que se usa desde que el agente del perfil vuelve a arrancar

#### Scenario: Llave que no existe
- **WHEN** el usuario escribe la llave `~/.ssh/nada`, que no existe, y acepta
- **THEN** el campo de llaves muestra el error con esa ruta y nada cambió

#### Scenario: Correo de git vacío
- **WHEN** el usuario escribe el nombre de git y deja vacío el correo, y acepta
- **THEN** el error se muestra en los campos de git y nada cambió

### Requirement: Borrar un servidor o una identidad
`espacio` SHALL ofrecer borrar el servidor o la identidad elegida solo si nada la usa: un servidor sin workspaces, o una identidad que ningún proyecto permite y ningún workspace usa, contando también los que el filtro oculta. Si algo lo usa, la ficha SHALL decirlo. La confirmación SHALL decir que se borra del catálogo y no toca la máquina, y empezar en «cancelar». Al terminar, el manager SHALL mostrar lo que queda: la raíz y la copia del binario de un servidor; las llaves quitadas, las carpetas de cada target a la vista y el aviso de reutilización de una identidad.

#### Scenario: Servidor retirado
- **WHEN** sin filtro, `vps-2` no tiene workspaces y el usuario pulsa `espacio`, elige borrar `vps-2` y confirma
- **THEN** no existe `targets/vps-2.toml`, la lista no muestra `vps-2`, y el manager dice que su raíz y la copia del binario quedan en esa máquina

#### Scenario: Identidad permitida por un proyecto oculto
- **WHEN** con el filtro `acme`, `personal` la permiten `pagos`, de `acme`, e `infra`, de `globex`, y el usuario abre `espacio` sobre `personal`
- **THEN** el menú no ofrece borrar `personal`, y la ficha dice que la permiten `pagos` y uno más fuera del filtro, sin nombrar `infra`

### Requirement: Administrar con un filtro
Con un filtro de labels, administrar SHALL mostrar lo mismo que `--label` en el CLI:
- los proyectos con alguna label del filtro, y de cada uno solo las labels del filtro;
- los workspaces de esos proyectos;
- los servidores con algún workspace a la vista;
- las identidades que permite algún proyecto a la vista;
- todos los agentes, con sus versiones solo en los servidores a la vista;
- el perfil, siempre, porque no tiene labels.

MUST NOT nombrar lo demás en listas, fichas, sugerencias, avisos, errores ni resultados, tampoco en los que llegan después de cambiar el filtro: lo oculto se cuenta («y 1 más fuera del filtro») o se calla. Un servidor o una identidad que se crea o se edita y queda fuera del filtro con el que se guardó SHALL decirse una vez, al guardar, nombrándolo, sin dejarlo en la lista. Si al llegar el resultado el filtro cambió y lo oculta, el aviso MUST NOT nombrarlo ni mostrar sus rutas o avisos. Lo mismo vale para el resultado de guardar o borrar un proyecto, de fijar sus herramientas o de importar o retirar su importación, y de instalar o actualizar un agente en un servidor: la visibilidad se decide con el filtro del momento en que llega. Un servidor que quedó oculto MUST NOT volver a consultarse, y su resultado no ofrece repetir con la terminal.

#### Scenario: Error que nombra workspaces ocultos
- **WHEN** con el filtro `acme`, `vps-1` tiene `api-pagos`, de `acme`, e `infra`, de `globex`, y el usuario intenta cambiar su raíz
- **THEN** el error nombra `api-pagos` y cuenta uno más fuera del filtro, sin nombrar `infra`

#### Scenario: Edición que termina con otro filtro
- **WHEN** sin filtro, el usuario edita el servidor `globex-prod`, solo con workspaces de `globex`, y antes del resultado pone el filtro `acme`
- **THEN** el manager avisa que se guardó un servidor fuera del filtro, sin nombrar `globex-prod`

#### Scenario: Resultado después de cambiar el filtro
- **WHEN** sin filtro, el catálogo tiene `vps-1`, con un workspace de `acme`, y `vps-2`, solo con workspaces de `globex`; el usuario borra la identidad `vieja` y, antes del resultado, pone el filtro `acme`
- **THEN** el manager no nombra `vieja` ni `vps-2`, y cuenta las carpetas de los servidores ocultos sin nombrarlos

#### Scenario: Proyecto con labels de dos clientes
- **WHEN** con el filtro `acme`, `pagos` tiene las labels `acme` y `globex`, y el usuario elige `pagos` en la lista de proyectos
- **THEN** la lista y la ficha muestran la label `acme` y no nombran `globex`

#### Scenario: Instalación que termina con otro filtro
- **WHEN** sin filtro, el usuario instala `claude` en `vps-2`, solo con workspaces de `globex`, y antes del resultado pone el filtro `acme`
- **THEN** el manager dice que terminó una instalación en un servidor fuera del filtro, sin nombrar `vps-2`, y no vuelve a consultar `vps-2`

#### Scenario: Agente en un servidor oculto
- **WHEN** con el filtro `acme`, `claude` está instalado en `laptop`, con workspaces de `acme`, y en `vps-2`, solo con workspaces de `globex`, y el usuario elige `claude`
- **THEN** la ficha muestra la versión en `laptop` y cuenta un servidor más fuera del filtro, sin nombrar `vps-2`

#### Scenario: Lockfile que termina con otro filtro
- **WHEN** sin filtro, el usuario fija las herramientas de `infra`, de `globex`, y antes del resultado pone el filtro `acme`
- **THEN** el manager dice que se fijaron las herramientas de un proyecto fuera del filtro, sin nombrar `infra`

### Requirement: Administrar con el mouse
En administrar, un clic SHALL elegir una entidad del panel, una fila de la lista o una pestaña de la ficha, y la rueda SHALL recorrer la lista bajo el puntero.

#### Scenario: Elegir con un clic
- **WHEN** en administrar el usuario hace clic en `identidades` del panel
- **THEN** se muestra la lista de identidades

### Requirement: Edición de texto en las entradas
Toda entrada de texto del manager (campos de los formularios, búsquedas, menú de acciones, selector de carpetas, diálogos y confirmación de un borrado) SHALL mostrar el cursor y permitir moverlo con `←` y `→`, ir al principio o al final con `inicio` y `fin` (también `ctrl+a` y `ctrl+e`), borrar hacia atrás con `⌫` y hacia adelante con `supr`, y escribir o pegar donde está el cursor.

#### Scenario: Corregir el principio de un campo
- **WHEN** el usuario edita un servidor cuyo alias es `vps`, pulsa `inicio` en ese campo y escribe `mi-`
- **THEN** el alias queda `mi-vps`, sin haber borrado lo que tenía

### Requirement: Lista de proyectos
La entidad `proyectos` SHALL listar los proyectos a la vista, por identificador, cada uno con su ícono, sus labels a la vista y cuántos workspaces tiene a la vista; en dos líneas, también cuántos repositorios tiene. Sin proyectos, SHALL ofrecer `n` para crear el primero.

#### Scenario: Proyecto sin workspaces
- **WHEN** sin filtro, `facturas` no tiene workspaces y el usuario elige proyectos
- **THEN** la lista muestra `facturas` sin workspaces

#### Scenario: Proyecto sin repositorios
- **WHEN** en dos líneas, `notas` no tiene repositorios
- **THEN** su fila dice que no tiene repositorios

### Requirement: Ficha de un proyecto
La ficha de un proyecto SHALL tener cuatro pestañas:
- `repositorios`: cada repositorio con su nombre y su URL, con el principal marcado;
- `identidades`: las identidades que permite;
- `workspaces`: sus workspaces a la vista, con su estado y su servidor;
- `herramientas`: sus herramientas y sus tareas importadas.

En `workspaces`, `⏎` SHALL abrir la ficha del workspace elegido, y `esc`, volver a la del proyecto. Abrir la ficha de un proyecto MUST NOT conectarse a ningún servidor.

#### Scenario: Ir a un workspace
- **WHEN** en la ficha de `pagos`, pestaña `workspaces`, el usuario elige `api-fix` y pulsa `⏎`
- **THEN** se abre la ficha de `api-fix`, y `esc` vuelve a la ficha de `pagos`

#### Scenario: Repositorio principal
- **WHEN** `pagos` declara los repositorios `api` y `shared`, en ese orden, y el usuario abre su pestaña `repositorios`
- **THEN** la pestaña muestra `api` marcado como principal y `shared`, con sus URLs

### Requirement: Editar un proyecto desde administrar
En proyectos, `n` SHALL abrir el formulario de proyecto nuevo, y `e`, el mismo formulario con los valores del elegido y el nombre fijo. El formulario SHALL guardar como `yoby project edit`, y cada error SHALL mostrarse en su campo, sin escribir nada:
- una identidad que usa un workspace SHALL rechazarse en el campo de identidades, nombrando los workspaces a la vista y contando los ocultos;
- si cambian los repositorios de un proyecto con workspaces, al guardar el manager SHALL dar el aviso de `project edit` (lo que se clona al abrir, lo que se conserva), nombrando los workspaces a la vista y contando los ocultos;
- dejar el proyecto sin identidades SHALL rechazarse en su campo. Un proyecto sin identidades que no se tocan SHALL poder guardar los demás cambios.

Con un filtro, las labels fuera del filtro MUST NOT mostrarse y SHALL conservarse al guardar, y el proyecto MUST conservar al menos una label del filtro, como uno nuevo. Aceptar sin cambios SHALL cerrar el formulario diciendo que no había nada que cambiar.

#### Scenario: Cambiar la identidad permitida
- **WHEN** `pr-32` permite `prueba`, ningún workspace la usa, y el usuario edita `pr-32`, desmarca `prueba`, marca `personal` y acepta
- **THEN** `yoby project list` muestra `pr-32` con `personal`, y hay un commit nuevo en el catálogo

#### Scenario: Identidad en uso
- **WHEN** `pagos` permite `cliente` y `personal`, el workspace `api-fix` de `pagos` usa `cliente`, y el usuario edita `pagos`, desmarca `cliente` y acepta
- **THEN** el campo de identidades dice que `api-fix` la usa, y nada cambió

#### Scenario: Labels ocultas
- **WHEN** con el filtro `acme`, `pagos` tiene las labels `acme` y `globex`, y el usuario edita `pagos`, cambia su ícono y acepta
- **THEN** el formulario no mostró `globex`, y `pagos` sigue con las labels `acme` y `globex`

#### Scenario: Quitar la label del filtro
- **WHEN** con el filtro `acme` el usuario edita `pagos`, quita `acme` y acepta
- **THEN** el campo labels dice que hace falta una del filtro, y nada cambió

### Requirement: Borrar un proyecto desde administrar
`espacio` SHALL ofrecer borrar el proyecto elegido solo si no tiene workspaces. Si tiene, la ficha SHALL decirlo. La confirmación SHALL decir que se borra del catálogo con sus capas de mise, sin tocar ninguna máquina, y empezar en «cancelar».

#### Scenario: Proyecto retirado
- **WHEN** sin filtro, `facturas` no tiene workspaces y el usuario pulsa `espacio`, elige borrar `facturas` y confirma
- **THEN** no existe `projects/facturas/`, la lista no muestra `facturas`, y el manager dice que se borró

#### Scenario: Proyecto con workspaces
- **WHEN** `pagos` tiene el workspace `api-fix`, cuyo servidor no responde, y el usuario abre `espacio` sobre `pagos`
- **THEN** el menú no ofrece borrar `pagos`, y la ficha dice que tiene un workspace

#### Scenario: Borrado que termina con otro filtro
- **WHEN** sin filtro, el usuario borra `viejo`, con la label `globex`, y antes del resultado pone el filtro `acme`
- **THEN** el manager dice que se borró un proyecto fuera del filtro, sin nombrar `viejo`

### Requirement: Lista de agentes
La entidad `agentes` SHALL listar los agentes definidos, de yoby y del catálogo, por identificador, con su nombre y su origen. La ficha de un agente SHALL tener la pestaña `servidores`, con cada servidor a la vista y la versión instalada allí, o que no está instalado, que no responde o que se está consultando, y contar los servidores ocultos.

La lista SHALL salir de las definiciones del catálogo y de yoby, sin conectarse, también sin servidores a la vista o si ninguno responde. Al entrar en la entidad, el manager SHALL consultar en segundo plano, sin preguntas, los agentes de cada servidor a la vista, como `yoby agent list --target`, una consulta por servidor. `r` SHALL volver a consultar. Las consultas MUST NOT bloquear el manager ni ejecutar Docker.

#### Scenario: Versión en cada servidor
- **WHEN** sin filtro, `claude` está instalado en `laptop` y no en `vps-1`, y el usuario elige `claude`
- **THEN** la pestaña `servidores` muestra la versión de `claude` en `laptop` y que no está instalado en `vps-1`

#### Scenario: Catálogo sin servidores a la vista
- **WHEN** con el filtro `acme` ningún servidor tiene workspaces a la vista, el catálogo define el agente `mi-agente`, y el usuario elige agentes
- **THEN** la lista muestra los agentes de yoby y `mi-agente`, y sus fichas no muestran ningún servidor

#### Scenario: Servidor apagado
- **WHEN** `vps-2` no responde y el usuario elige un agente
- **THEN** la pestaña `servidores` dice que `vps-2` no responde, y los demás servidores muestran su versión

### Requirement: Instalar o actualizar un agente desde administrar
En la pestaña `servidores` de un agente, `espacio` sobre un servidor SHALL ofrecer instalar el agente allí si no está instalado, o actualizarlo si lo está, como `yoby agent install` o `yoby agent upgrade` con `--target`. La operación SHALL correr en segundo plano, sin preguntas, con el servidor diciendo que se instala o se actualiza. Al terminar, SHALL mostrar la versión nueva, que ya estaba en la última, o el error. No SHALL empezar una segunda operación del mismo agente en el mismo servidor mientras corre la primera. Si falla porque la conexión necesita algo de la terminal, `t` SHALL repetirla con la terminal.

#### Scenario: Instalar en un servidor
- **WHEN** `claude` no está instalado en `vps-1` y el usuario, en la ficha de `claude`, elige `vps-1`, pulsa `espacio` y elige instalar
- **THEN** `vps-1` dice que se instala, el manager sigue respondiendo, y al terminar muestra la versión instalada

#### Scenario: Actualizar sin cambios
- **WHEN** `claude` está en la última versión en `laptop` y el usuario elige actualizarlo allí
- **THEN** al terminar, el manager dice que ya estaba en la última versión

### Requirement: Cuándo administrar usa dos líneas
En administrar, las listas de workspaces y de proyectos SHALL usar filas de dos líneas cuando la lista, con todos sus elementos a la vista, entra entera así, o cuando la terminal tiene 36 filas o más; si no, SHALL usar una línea por fila. Cuentan los elementos a la vista con el filtro de labels: buscar MUST NOT cambiar la forma. Servidores, agentes, identidades y el día a día SHALL seguir en una línea.

#### Scenario: Terminal alta
- **WHEN** a 120×36 hay 12 proyectos a la vista y el usuario elige proyectos en administrar
- **THEN** cada proyecto ocupa dos líneas y la lista no se desplaza

#### Scenario: Terminal baja con una lista larga
- **WHEN** a 80×24 hay 12 proyectos a la vista
- **THEN** cada proyecto ocupa una línea, como antes

#### Scenario: Terminal baja con una lista corta
- **WHEN** a 80×24 hay 5 workspaces a la vista
- **THEN** cada workspace ocupa dos líneas

#### Scenario: Buscar no cambia la forma
- **WHEN** a 80×24 hay 12 proyectos a la vista, la lista está en una línea y el usuario busca `pa`, que deja 2
- **THEN** la lista sigue en una línea

#### Scenario: Servidores en una línea
- **WHEN** a 120×36 hay 4 servidores y el usuario elige servidores en administrar
- **THEN** cada servidor ocupa una línea

### Requirement: Filas de dos líneas
Una fila de dos líneas SHALL llevar el ícono intermedio, de 4×2 celdas, en vez del chico; sin imágenes, un bloque de su color. Un workspace SHALL decir arriba su estado, su nombre y `▣` si tiene ventana, y abajo su proyecto y su target; un proyecto, arriba su nombre y sus workspaces a la vista, y abajo sus labels a la vista y sus repositorios. Lo que no entra SHALL cortarse con «…». La fila elegida SHALL marcarse en las dos líneas, y el mouse SHALL actuar igual sobre las dos.

#### Scenario: Datos de un workspace
- **WHEN** en dos líneas, `api`, de `pagos` en `laptop`, está en marcha y tiene ventana
- **THEN** su fila dice `● api ▣` arriba y `pagos · laptop` abajo

#### Scenario: Datos de un proyecto
- **WHEN** en dos líneas, `pagos` tiene las labels `acme` y `globex`, 2 workspaces a la vista y 2 repositorios, sin filtro
- **THEN** su fila dice `pagos` y `2 ws` arriba, y `acme, globex · 2 repos` abajo, o cortado con «…» si no entra

#### Scenario: Labels con un filtro
- **WHEN** con el filtro `acme` y en dos líneas, el usuario mira la fila de `pagos`, con las labels `acme` y `globex`
- **THEN** la fila muestra `acme` y no nombra `globex`

#### Scenario: Clic en la segunda línea
- **WHEN** en dos líneas el usuario hace clic en la línea de abajo de `web` y después doble clic en ella
- **THEN** queda elegido `web` y se abre su ficha, como con la línea de arriba

#### Scenario: Ícono intermedio sin imágenes
- **WHEN** en una terminal que no dibuja imágenes la lista de proyectos está en dos líneas
- **THEN** cada proyecto lleva un bloque de 4×2 celdas del color de su ícono

### Requirement: Puertos en la ficha
La pestaña `puertos` SHALL mostrar lo que da `yoby forward --list`: los puertos que escuchan en el contenedor, los reenviados y los configurados, salvo los de `on_appear = "ignore"`, que SHALL contarse sin listarse; uno de esos que está reenviado SHALL listarse, para poder detenerlo. Cada puerto SHALL mostrar su nombre si lo tiene, su alcance o que no escucha, y si está reenviado, su dirección local y su estado, en el color del reenvío ([ADR-0044](../../../docs/adr/0044-puertos-del-workspace.md)). Cada fila SHALL leerse como el reenvío, bajo una leyenda `contenedor → este host`: el punto del origen, el puerto, su nombre y dónde escucha; una flecha, y el punto del reenvío con su dirección local y su estado. Cada punto tiene una forma y un color, para distinguirlos también sin el color. El del origen, en el contenedor:
- `●` verde: escucha donde `forward` llega;
- `◐` amarillo: escucha en otra dirección, adonde `forward` no llega;
- `○` gris: no escucha.

El del reenvío, en este host:
- `●` verde: reenviado, con una aplicación escuchando detrás;
- `◐` amarillo: reenviado, pero sin aplicación detrás, o reintentando;
- `✕` rojo: definido en el proyecto o el workspace y sin reenviar, escuche o no; o reenviado, pero la aplicación escucha donde `forward` no llega;
- `○` gris: sin definir ni reenviar.

El puerto elegido SHALL mostrar su detalle: el puerto local configurado, qué hace al aparecer, de dónde sale cada campo (proyecto o workspace) y, si está reenviado, su PID. Si el último estado que conoce el manager es apagado (detenido o sin crear), SHALL decirlo sin conectarse, y `r` SHALL consultar igual. Si la consulta responde que el contenedor no está en marcha y listo, SHALL decir eso, sin llamarlo apagado, porque puede estar arrancando, y `r` SHALL volver a consultar. Si no hay ningún puerto, SHALL decirlo. Mientras la pestaña está a la vista y el workspace no figura apagado, SHALL volver a consultar cada 5 s, sin bloquear el manager.

#### Scenario: Puertos de un workspace encendido
- **WHEN** en el contenedor de `api` escuchan el 8000 en todas las interfaces y el 5173 solo en `localhost`, y el usuario abre la pestaña `puertos`
- **THEN** la pestaña muestra los dos puertos con su alcance, el origen `●` verde y el reenvío `○` gris, y `⏎` se ofrece en los dos

#### Scenario: Puerto definido sin reenviar
- **WHEN** el workspace `api` define el 3000, nada escucha en él y ningún `forward` lo reenvía
- **THEN** la pestaña muestra el 3000 con el origen `○` gris y el reenvío `✕` rojo, definido y sin reenviar, y `⏎` lo reenvía; el reenvío espera a que escuche

#### Scenario: Reenvío vivo y aplicación caída
- **WHEN** un panel reenvía el 5173 de `api` en el 5174 y la aplicación del 5173 se detiene
- **THEN** dentro de 5 s el 5173 figura con el origen `○` gris y el reenvío `◐` amarillo, reenviado a `127.0.0.1:5174` y sin aplicación detrás

#### Scenario: Workspace apagado
- **WHEN** `api` está apagado y el usuario abre su pestaña `puertos`
- **THEN** la pestaña dice que `api` está apagado y no hay puertos que ver, sin conectarse al target

#### Scenario: Contenedor que todavía no está listo
- **WHEN** `api` figura encendido pero su healthcheck sigue en `starting`, y el usuario abre su pestaña `puertos`
- **THEN** la pestaña dice que el contenedor no está en marcha y listo, y `r` vuelve a consultar

#### Scenario: Puerto que no se alcanza
- **WHEN** en el contenedor de `api` una app escucha en `127.0.0.2:9000` y el usuario elige ese puerto
- **THEN** la pestaña dice que `forward` no llega a esa dirección, y `⏎` no hace nada

### Requirement: Reenviar desde la ficha
En la pestaña `puertos`, `⏎` sobre un puerto alcanzable sin reenviar SHALL reenviarlo como `yoby forward --window`, y sobre uno reenviado SHALL abrirlo en el navegador, sin bloquear el manager. `espacio` SHALL ofrecer, según el puerto: reenviar, reenviar en otro puerto local (con una entrada que propone el configurado o el mismo número), detener el reenvío y abrirlo en el navegador. El manager SHALL decir dónde quedó el reenvío (un panel de la pestaña de reenvíos de la ventana del workspace, o una ventana aparte en ghostty), o mostrar el error si no se pudo, incluido `forward.no_window` con lo que hay que hacer. El reenvío MUST NOT depender de que el manager siga abierto.

#### Scenario: Reenviar un puerto
- **WHEN** en la pestaña `puertos` de `api` el usuario elige el 5173 y pulsa `⏎`
- **THEN** la pestaña de reenvíos de la ventana de `api` tiene un panel que reenvía el 5173, el manager lo dice y sigue respondiendo, y al salir del manager el reenvío sigue

#### Scenario: Otro puerto local
- **WHEN** el usuario elige el 5173, pulsa `espacio`, elige reenviar en otro puerto local y escribe 9000
- **THEN** el panel reenvía el 5173 en `127.0.0.1:9000`

#### Scenario: Detener y abrir
- **WHEN** el 5173 está reenviado en el 5174
- **THEN** `⏎` abre `http://127.0.0.1:5174` en el navegador, y `espacio` → detener termina el reenvío y cierra su panel

#### Scenario: Sin terminal configurada
- **WHEN** no hay ninguna terminal disponible para abrir ventanas y el usuario pulsa `⏎` sobre el 5173
- **THEN** la pestaña muestra el error de la terminal y no se abre nada

### Requirement: Configurar los puertos desde la ficha
En la pestaña `puertos`, `espacio` SHALL ofrecer agregar un puerto, aunque no escuche y aunque no haya ninguno en la lista, que queda definido en el workspace; y para el puerto elegido, cambiar el nombre, el puerto local y qué hacer al aparecer, y quitarlo del workspace. Lo que se cambia SHALL guardarse en el workspace, como `yoby workspace port`. En administrar, la ficha de un proyecto SHALL ofrecer, con `espacio`, editar `ports.toml` con el editor, como `yoby project edit-ports`.

#### Scenario: Agregar un puerto
- **WHEN** no escucha nada en `api`, y el usuario pulsa `espacio`, elige agregar un puerto y escribe `3000`
- **THEN** la ficha de `api` define el 3000, y la pestaña lo muestra en rojo, sin reenviar

#### Scenario: Dar un nombre
- **WHEN** el usuario elige el 5173, pulsa `espacio`, elige el nombre y escribe `web`
- **THEN** la ficha de `api` guarda `label = "web"` para el 5173 y la pestaña lo muestra

#### Scenario: Quitar lo del workspace
- **WHEN** el 5173 tiene `local = 9000` en el workspace y `label = "web"` en el proyecto, y el usuario quita lo del workspace
- **THEN** el 5173 queda con `web` y sin puerto local fijo

### Requirement: Puertos que aparecen
Mientras la pestaña `puertos` vuelve a consultar, un puerto que empieza a escuchar SHALL tratarse según su `on_appear`: `notify` lo marca como nuevo y avisa, `silent` solo lo lista, `forward` lo reenvía como `⏎`, `open` lo reenvía y abre el navegador cuando está listo (si ya estaba reenviado, solo abre el navegador), e `ignore` no lo lista. Los puertos que ya escuchaban en la primera consulta de la pestaña MUST NOT disparar nada, ni una respuesta que llega con otra pestaña a la vista. Los avisos de los que aparecen juntos SHALL mostrarse todos. Si el workspace tiene un control vivo en este host, `forward` y `open` SHALL solo marcar el puerto como nuevo, porque los aplica el control; `notify`, `silent` e `ignore` no cambian.

#### Scenario: Abrir al aparecer
- **WHEN** el 5173 de `api` tiene `on_appear = "open"`, la pestaña `puertos` está a la vista, y la aplicación empieza a escuchar en el 5173
- **THEN** dentro de 5 s se abre el panel del reenvío y, cuando está listo, el navegador

#### Scenario: Ya escuchaba
- **WHEN** el 5173 tiene `on_appear = "forward"` y ya escuchaba cuando el usuario abrió la pestaña `puertos`
- **THEN** no se reenvía solo, y `⏎` lo reenvía

#### Scenario: Con el control abierto
- **WHEN** el 5173 de `api` tiene `on_appear = "open"`, el control de `api` está abierto, la pestaña `puertos` de la ficha está a la vista, y la aplicación empieza a escuchar en el 5173
- **THEN** se abre un solo panel del reenvío y una sola vez el navegador, y la ficha marca el 5173 como nuevo

#### Scenario: Reenviar a mano con el control abierto
- **WHEN** el control de `api` está abierto y el usuario reenvía el 3000 desde la pestaña `puertos` de la ficha
- **THEN** el reenvío se abre en un panel de la pestaña de reenvíos de la ventana de `api`, como sin el control

### Requirement: Herramientas en la ficha de un proyecto
La pestaña `herramientas` de un proyecto SHALL mostrar, sin conectarse, lo que da `yoby project list --json`: el estado de su lockfile (completo, con herramientas que no figuran, o sin lockfile), cada herramienta efectiva con su origen (manual o importada), las versiones de las importadas y si figura en el lockfile (fijada), y las tareas importadas con su descripción. Las entradas importadas que `mise.toml` desplaza o que quedan fuera en cascada SHALL mostrarse como tales. «Fijada» SHALL entenderse como en `open`: la herramienta figura en el lockfile, sin comprobar su versión. Sin herramientas ni tareas, SHALL decirlo. SHALL aclarar que las tareas escritas a mano en `mise.toml` no se listan.

#### Scenario: Herramienta sin fijar
- **WHEN** `pagos` declara `jq` y `yq`, su lockfile solo contiene `jq`, y el usuario abre la pestaña `herramientas` de `pagos`
- **THEN** la pestaña dice que hay herramientas sin fijar, y muestra `jq` fijada y `yq` sin fijar

#### Scenario: Importación aprobada
- **WHEN** `pagos` importó `node = "22"` y la tarea `test` de su repositorio, y el usuario abre su pestaña `herramientas`
- **THEN** la pestaña muestra `node` como importada con la versión `22`, y la tarea `test` con su descripción

### Requirement: Fijar herramientas desde el manager
`espacio` SHALL ofrecer fijar las herramientas de un proyecto si declara alguna o tiene lockfile, como `yoby project lock`, y las del perfil si existe `profile/config.toml`, como `yoby profile lock`. La operación SHALL correr en segundo plano, con la ficha diciendo que se fijan, y no SHALL empezar otra sobre el mismo proyecto, o sobre el perfil, mientras corre. Al terminar SHALL decir si el lockfile se creó, se actualizó, se borró o no cambió, o mostrar el error con su causa, y la ficha SHALL mostrar el estado nuevo.

#### Scenario: Fijar un proyecto
- **WHEN** `pagos` tiene `yq` sin fijar y el usuario pulsa `espacio` y elige fijar
- **THEN** la ficha dice que se fijan, el manager sigue respondiendo, y al terminar dice que el lockfile se actualizó y muestra `yq` fijada

#### Scenario: Docker no responde
- **WHEN** Docker no responde en este host y el usuario fija las herramientas de `pagos`
- **THEN** el manager muestra el error de Docker, y el catálogo no cambia

#### Scenario: Sin nada que fijar
- **WHEN** `notas` no declara herramientas ni tiene lockfile, y el usuario pulsa `espacio` sobre `notas`
- **THEN** el menú no ofrece fijar

#### Scenario: Perfil sin config.toml
- **WHEN** existe `profile/mise.lock` pero no `profile/config.toml`, y el usuario pulsa `espacio` sobre el perfil
- **THEN** el menú no ofrece fijar

### Requirement: Importar de mise desde el manager
En un proyecto, `espacio` SHALL ofrecer importar herramientas y tareas de mise desde un workspace, como `yoby project import-mise --from`. Primero SHALL pedir el workspace, entre los del proyecto a la vista; sin ninguno, SHALL decir que hace falta uno. La revisión SHALL correr en segundo plano y mostrar lo mismo que el CLI: altas, cambios con los valores anterior y propuesto, bajas, conflictos y omitidas con su motivo. Cada entrada compatible SHALL tener una casilla, marcada al empezar, también las que ya estaban importadas sin cambios. Aceptar SHALL revisar otra vez con la selección marcada, sin aplicar, y mostrar lo que quedaría: las altas, los cambios y las bajas, incluidas las entradas aprobadas antes que se desmarcaron, y las omitidas con su motivo. Una tarea marcada cuya dependencia quedó desmarcada y tampoco la declara `mise.toml` hace incompatible la selección: la revisión SHALL decirlo, MUST NOT permitir confirmar, y SHALL dejar volver a las casillas. Solo confirmar esa segunda revisión SHALL aplicar la selección, como `--yes`, que vuelve a leer el origen. Con un conflicto en la selección, o con nada marcado, MUST NOT aplicar y SHALL decir por qué: con nada marcado, sin llamar al comando, porque una selección vacía es la implícita, que lo importa todo. Para quitar todo está retirar la importación. Si la conexión necesita algo de la terminal, en la revisión o en la aplicación, `t` SHALL repetir ese paso con la terminal, con la misma selección. Si la importación cambia las herramientas, el resultado SHALL decir que falta fijarlas.

#### Scenario: Importar dos de tres
- **WHEN** el `mise.toml` del repositorio de `pagos` en `api-fix` declara `node`, `jq` y la tarea `test`, y el usuario elige importar desde `api-fix`, desmarca `jq` y acepta
- **THEN** la segunda revisión muestra `node` y `test` como altas, y al confirmarla la pestaña `herramientas` muestra `node` y `test` como importadas, no `jq`, y el manager dice que falta fijar las herramientas

#### Scenario: Nada marcado
- **WHEN** el usuario desmarca todas las entradas y acepta
- **THEN** el manager dice que no hay nada marcado y sugiere retirar la importación, sin importar nada

#### Scenario: Desmarcar una dependencia
- **WHEN** la tarea `test` depende de `build`, y el usuario deja `test` marcada, desmarca `build` y acepta
- **THEN** la segunda revisión dice que `test` necesita `build`, no permite confirmar, y `esc` vuelve a las casillas

#### Scenario: Dependencia que declara mise.toml
- **WHEN** `projects/pagos/mise.toml` declara la tarea `build`, la tarea `test` del repositorio depende de `build`, y el usuario deja `test` marcada, desmarca el `build` del repositorio y acepta
- **THEN** la segunda revisión permite confirmar, y `test` queda importada

#### Scenario: Desmarcar una entrada ya aprobada
- **WHEN** `pagos` ya importó `node` y `jq`, y el usuario vuelve a importar desde `api-fix` y desmarca `jq`
- **THEN** la segunda revisión muestra la baja de `jq` antes de aplicar nada

#### Scenario: La aplicación necesita la terminal
- **WHEN** la revisión desde el workspace remoto `api-vps` terminó bien, y al confirmar la conexión necesita confirmar la llave de host
- **THEN** el manager ofrece `t`, y al pulsarlo la pregunta se hace en la terminal y se aplica la misma selección

#### Scenario: Conflicto con una herramienta manual
- **WHEN** `pagos` declara `node` en su `mise.toml` y el repositorio también, y el usuario revisa la importación desde `api-fix`
- **THEN** la revisión muestra el conflicto de `node`, y aceptar con `node` marcada no aplica nada y dice por qué

#### Scenario: Proyecto sin workspaces
- **WHEN** `facturas` no tiene workspaces y el usuario elige importar de mise
- **THEN** el manager dice que hace falta un workspace del proyecto para leer su repositorio

### Requirement: Retirar la importación desde el manager
Si el proyecto tiene una importación aprobada, aunque todas sus entradas estén desplazadas, `espacio` SHALL ofrecer retirarla, como `yoby project import-mise --clear`. La confirmación SHALL listar las entradas que salen y empezar en «cancelar». Al terminar, si salieron herramientas, SHALL decir que falta fijarlas.

#### Scenario: Retirar
- **WHEN** `pagos` importó `node` y `test`, y el usuario elige retirar la importación y confirma
- **THEN** la pestaña `herramientas` ya no muestra `node` ni `test`, y el manager dice que falta fijar las herramientas

### Requirement: Editar la configuración de mise desde el manager
En la ficha de un proyecto, `espacio` SHALL ofrecer editar su `mise.toml`, como `yoby project edit-mise`, y en la del perfil, editar `profile/config.toml`, como `yoby profile edit-mise`, salvo que haya otra operación de mise en curso sobre ese proyecto o sobre el perfil. El manager SHALL ceder la terminal al editor. Al volver, SHALL releer la ficha y decir qué pasó: guardado, sin cambios o descartado, y si cambiaron las herramientas, que falta fijarlas. Un error SHALL mostrarse con su causa.

#### Scenario: Editar y volver
- **WHEN** en la pestaña `herramientas` de `pagos` el usuario pulsa `espacio`, elige editar, agrega `yq` y cierra el editor
- **THEN** el manager vuelve, la pestaña muestra `yq` sin fijar, y dice que falta fijar las herramientas

#### Scenario: Editar el perfil sin cambios
- **WHEN** en la ficha del perfil el usuario elige editar y cierra el editor sin cambiar nada
- **THEN** el manager vuelve y dice que no hubo cambios

#### Scenario: Con fijar en curso
- **WHEN** se están fijando las herramientas de `pagos` y el usuario pulsa `espacio` sobre `pagos`
- **THEN** el menú no ofrece editar su `mise.toml`

### Requirement: Ficha del perfil
La ficha del perfil SHALL tener tres pestañas, con lo que da `yoby profile show` y sin conectarse:
- `herramientas`: el estado de su lockfile y cada herramienta, con si está fijada;
- `dotfiles`: cada archivo que el perfil edita o reemplaza, con cuál de las dos;
- `carpetas`: cada carpeta persistente con su nivel.

Una pestaña vacía SHALL decir que el perfil no declara nada de eso.

#### Scenario: Perfil con dotfiles
- **WHEN** el perfil reemplaza `~/.config/nvim/init.lua`, y el usuario elige perfil y pasa a `dotfiles`
- **THEN** la pestaña muestra `~/.config/nvim/init.lua` como reemplazado

#### Scenario: Llegar al perfil con el teclado
- **WHEN** en la lista de identidades el usuario pulsa `J`
- **THEN** se muestra la lista del perfil, con su única fila elegida, y `K` vuelve a identidades

#### Scenario: Perfil sin carpetas
- **WHEN** `profile/yoby.toml` no declara carpetas, y el usuario abre la pestaña `carpetas`
- **THEN** la pestaña dice que el perfil no declara carpetas persistentes

### Requirement: Producción en la lista
La fila de un workspace en marcha con un túnel de producción abierto SHALL llevar una señal roja, y su vista previa SHALL nombrar el túnel. Consultarlo MUST NOT entrar al contenedor. Un workspace apagado MUST NOT llevar la señal.

#### Scenario: Ver la señal
- **WHEN** `pedidos`, de producción, está abierto en `api-fix`, y el usuario abre el manager
- **THEN** la fila de `api-fix` lleva la señal roja, y su vista previa nombra `pedidos`

### Requirement: Editar servicios y túneles desde administrar
El menú de acciones de un proyecto SHALL ofrecer editar sus servicios y sus túneles, como `yoby project edit-services` y `edit-tunnels`, cediendo la terminal al editor. Un error SHALL mostrarse al volver, sin cambiar el catálogo.

#### Scenario: Fragmento que no se admite
- **WHEN** el usuario edita los servicios de `api` desde el manager y agrega `build: .` a `postgres`
- **THEN** al volver ve que `build` no se admite en `postgres`, y `services.yaml` no cambia

### Requirement: Túneles de un proyecto en administrar
El menú de acciones de un proyecto SHALL ofrecer sus túneles: la lista, y crear, editar y borrar, con el mismo formulario que el control. MUST NOT abrir ni cerrar túneles desde ahí.

#### Scenario: Agregar el de QA
- **WHEN** el usuario agrega en administrar `pedidos-qa` al proyecto `api`, con el puerto 15432 y un bastión
- **THEN** hay un commit en el catálogo, y el control de `api-fix` lo muestra en 5 s
