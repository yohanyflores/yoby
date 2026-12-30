# Spec Delta

## ADDED Requirements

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

## MODIFIED Requirements

### Requirement: Lo que muestra la revisión del borrado
La revisión SHALL mostrar lo que se borraría: el estado del contenedor, los repositorios, las lanes, las entradas ignoradas por Git, las carpetas con contenido, los servicios cuyos datos se perderían, si quedan restos de un borrado cortado, y el trabajo que se perdería, con la rama y la cantidad de commits sin subir.

#### Scenario: Ver qué se borra
- **WHEN** el usuario elige borrar `api-fix`, en marcha, con dos archivos en el inbox y un `.env` ignorado por Git
- **THEN** la ventana dice que revisa, y después que el contenedor está en marcha, sus repositorios, una entrada ignorada, `inbox/ (2)`, y que no hay trabajo en riesgo

#### Scenario: Base que se pierde
- **WHEN** `postgres` de `api-fix` tiene datos y el usuario elige borrar `api-fix`
- **THEN** la ventana nombra `postgres` entre los datos que se borrarían, antes de confirmar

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

## RENAMED Requirements

- FROM: `### Requirement: Red en la ficha`
- TO: `### Requirement: Puertos en la ficha`
