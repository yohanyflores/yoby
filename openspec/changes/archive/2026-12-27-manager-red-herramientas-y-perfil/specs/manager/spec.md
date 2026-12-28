## ADDED Requirements

### Requirement: Red en la ficha
La pestaña `red` SHALL mostrar lo que da `yoby forward --list`: los puertos que escuchan en el contenedor, los reenviados y los configurados, salvo los de `on_appear = "ignore"`, que SHALL contarse sin listarse; uno de esos que está reenviado SHALL listarse, para poder detenerlo. Cada puerto SHALL mostrar su nombre si lo tiene, su alcance o que no escucha, y si está reenviado, su dirección local y su estado, con un color ([ADR-0044](../../../../../docs/adr/0044-puertos-del-workspace.md)):
- verde: reenviado, con una aplicación escuchando detrás;
- amarillo: reenviado, pero sin aplicación detrás, o reintentando;
- rojo: definido en el proyecto o el workspace y sin reenviar, escuche o no; o reenviado, pero la aplicación escucha donde `forward` no llega;
- sin color: escucha, sin definir ni reenviar.

El puerto elegido SHALL mostrar su detalle: el puerto local configurado, qué hace al aparecer, de dónde sale cada campo (proyecto o workspace) y, si está reenviado, su PID. Si el último estado que conoce el manager es apagado (detenido o sin crear), SHALL decirlo sin conectarse, y `r` SHALL consultar igual. Si la consulta responde que el contenedor no está en marcha y listo, SHALL decir eso, sin llamarlo apagado, porque puede estar arrancando, y `r` SHALL volver a consultar. Si no hay ningún puerto, SHALL decirlo. Mientras la pestaña está a la vista y el workspace no figura apagado, SHALL volver a consultar cada 5 s, sin bloquear el manager.

#### Scenario: Puertos de un workspace encendido
- **WHEN** en el contenedor de `api` escuchan el 8000 en todas las interfaces y el 5173 solo en `localhost`, y el usuario abre la pestaña `red`
- **THEN** la pestaña muestra los dos puertos con su alcance, sin color, y `⏎` se ofrece en los dos

#### Scenario: Puerto definido sin reenviar
- **WHEN** el workspace `api` define el 3000, nada escucha en él y ningún `forward` lo reenvía
- **THEN** la pestaña muestra el 3000 en rojo, definido y sin reenviar, y `⏎` lo reenvía; el reenvío espera a que escuche

#### Scenario: Reenvío vivo y aplicación caída
- **WHEN** una pestaña reenvía el 5173 de `api` en el 5174 y la aplicación del 5173 se detiene
- **THEN** dentro de 5 s el 5173 figura en amarillo, reenviado a `127.0.0.1:5174` y sin aplicación detrás

#### Scenario: Workspace apagado
- **WHEN** `api` está apagado y el usuario abre su pestaña `red`
- **THEN** la pestaña dice que `api` está apagado y no hay puertos que ver, sin conectarse al target

#### Scenario: Contenedor que todavía no está listo
- **WHEN** `api` figura encendido pero su healthcheck sigue en `starting`, y el usuario abre su pestaña `red`
- **THEN** la pestaña dice que el contenedor no está en marcha y listo, y `r` vuelve a consultar

#### Scenario: Puerto que no se alcanza
- **WHEN** en el contenedor de `api` una app escucha en `127.0.0.2:9000` y el usuario elige ese puerto
- **THEN** la pestaña dice que `forward` no llega a esa dirección, y `⏎` no hace nada

### Requirement: Reenviar desde la ficha
En la pestaña `red`, `⏎` sobre un puerto alcanzable sin reenviar SHALL reenviarlo como `yoby forward --window`, y sobre uno reenviado SHALL abrirlo en el navegador, sin bloquear el manager. `espacio` SHALL ofrecer, según el puerto: reenviar, reenviar en otro puerto local (con una entrada que propone el configurado o el mismo número), detener el reenvío y abrirlo en el navegador. El manager SHALL decir dónde quedó el reenvío (una pestaña de la ventana del workspace, o una ventana aparte en ghostty), o mostrar el error si no se pudo, incluido `forward.no_window` con lo que hay que hacer. El reenvío MUST NOT depender de que el manager siga abierto.

#### Scenario: Reenviar un puerto
- **WHEN** en la pestaña `red` de `api` el usuario elige el 5173 y pulsa `⏎`
- **THEN** la ventana de `api` tiene una pestaña que reenvía el 5173, el manager lo dice y sigue respondiendo, y al salir del manager el reenvío sigue

#### Scenario: Otro puerto local
- **WHEN** el usuario elige el 5173, pulsa `espacio`, elige reenviar en otro puerto local y escribe 9000
- **THEN** la pestaña reenvía el 5173 en `127.0.0.1:9000`

#### Scenario: Detener y abrir
- **WHEN** el 5173 está reenviado en el 5174
- **THEN** `⏎` abre `http://127.0.0.1:5174` en el navegador, y `espacio` → detener termina el reenvío y cierra su pestaña

#### Scenario: Sin terminal configurada
- **WHEN** no hay ninguna terminal disponible para abrir ventanas y el usuario pulsa `⏎` sobre el 5173
- **THEN** la pestaña muestra el error de la terminal y no se abre nada

### Requirement: Configurar los puertos desde la ficha
En la pestaña `red`, `espacio` SHALL ofrecer agregar un puerto, aunque no escuche y aunque no haya ninguno en la lista, que queda definido en el workspace; y para el puerto elegido, cambiar el nombre, el puerto local y qué hacer al aparecer, y quitarlo del workspace. Lo que se cambia SHALL guardarse en el workspace, como `yoby workspace port`. En administrar, la ficha de un proyecto SHALL ofrecer, con `espacio`, editar `ports.toml` con el editor, como `yoby project edit-ports`.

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
Mientras la pestaña `red` vuelve a consultar, un puerto que empieza a escuchar SHALL tratarse según su `on_appear`: `notify` lo marca como nuevo y avisa, `silent` solo lo lista, `forward` lo reenvía como `⏎`, `open` lo reenvía y abre el navegador cuando está listo (si ya estaba reenviado, solo abre el navegador), e `ignore` no lo lista. Los puertos que ya escuchaban en la primera consulta de la pestaña MUST NOT disparar nada, ni una respuesta que llega con otra pestaña a la vista. Los avisos de los que aparecen juntos SHALL mostrarse todos.

#### Scenario: Abrir al aparecer
- **WHEN** el 5173 de `api` tiene `on_appear = "open"`, la pestaña `red` está a la vista, y la aplicación empieza a escuchar en el 5173
- **THEN** dentro de 5 s se abre la pestaña del reenvío y, cuando está listo, el navegador

#### Scenario: Ya escuchaba
- **WHEN** el 5173 tiene `on_appear = "forward"` y ya escuchaba cuando el usuario abrió la pestaña `red`
- **THEN** no se reenvía solo, y `⏎` lo reenvía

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

## MODIFIED Requirements

### Requirement: Ficha del workspace
`→` o `l` SHALL convertir la vista previa del workspace elegido en su ficha: arriba, su ícono, estado, proyecto, target, identidad y, si cabe, último uso, y debajo las pestañas `cuentas`, `experiencia`, `red`, `inbox` y `ajustes`. `→`/`l` y `←`/`h` SHALL recorrer las pestañas; `←` en la primera, o `esc`, SHALL volver a la lista con el mismo workspace elegido. `↑`/`↓` SHALL mover dentro de la pestaña, y `avpág`/`repág`, desplazarla.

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
Las pestañas `cuentas`, `experiencia`, `red` e `inbox` SHALL consultar el target cada vez que se muestran, salvo `red` de un workspace que el manager sabe apagado, sin bloquear: mientras tanto, dicen que consultan y las teclas siguen respondiendo. Un error SHALL quedar en la pestaña con su causa, y `r` SHALL repetir la consulta. Si la conexión necesita preguntar algo, SHALL ofrecer `t` para conectar en la terminal y repetir solo la consulta. Después de cada acción SHALL mostrar lo que quedó. Una respuesta MUST NOT mostrarse en otra visita a la ficha.

#### Scenario: Servidor caído
- **WHEN** el target de `api` no responde y el usuario abre su pestaña `cuentas`
- **THEN** la pestaña dice que no responde y por qué, se puede pasar a `ajustes` mientras tanto, y `r` vuelve a intentarlo

#### Scenario: Respuesta tardía
- **WHEN** el usuario abre `inbox` en la ficha de `api`, vuelve a la lista y abre otra vez la ficha de `api` antes de que llegue la respuesta
- **THEN** la pestaña muestra solo la respuesta de la consulta nueva

#### Scenario: La conexión pregunta
- **WHEN** la conexión al target de `api` necesita confirmar su llave de host y el usuario pulsa `t` en la pestaña `cuentas`
- **THEN** la pregunta se hace en la terminal, y al volver la pestaña muestra las cuentas sin haber cambiado ninguna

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
