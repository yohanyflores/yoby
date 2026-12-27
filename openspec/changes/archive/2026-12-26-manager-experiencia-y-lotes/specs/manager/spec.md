## MODIFIED Requirements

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

## ADDED Requirements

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
