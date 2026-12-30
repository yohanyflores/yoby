# control Specification

## Purpose

El control es el lugar fijo de un workspace en el host. Corre en un tab de su ventana de kitty, muestra su estado y desde ahí se lanza y se vigila lo que el workspace tiene corriendo: reenvíos, tareas y worktrees.

## Requirements

### Requirement: Abrir el control
`yoby control <ws>` SHALL mostrar el control del workspace en la terminal actual hasta que el usuario lo cierre con Ctrl+C o cierre el tab. Un workspace que no existe en el catálogo MUST fallar con código 1 y `workspace.not_found`, sin mostrar nada. El control SHALL presentar solo lo que dan los comandos de yoby, igual que el manager.

#### Scenario: Control de un workspace
- **WHEN** el usuario ejecuta `yoby control api-fix` y `api-fix` existe
- **THEN** la terminal muestra el control de `api-fix` hasta que el usuario pulsa Ctrl+C

#### Scenario: Workspace que no existe
- **WHEN** el usuario ejecuta `yoby control nada`
- **THEN** el comando falla con código 1 y `workspace.not_found`

#### Scenario: Con --json
- **WHEN** el usuario ejecuta `yoby control api-fix --json`
- **THEN** el comando falla con código 2 sin mostrar nada

#### Scenario: Sin terminal
- **WHEN** el usuario ejecuta `yoby control api-fix` con la entrada estándar redirigida desde `/dev/null`
- **THEN** el comando falla con código 1 y `terminal.required`

#### Scenario: Fuera de kitty
- **WHEN** el usuario ejecuta `yoby control api-fix` en una ventana de ghostty
- **THEN** el comando falla con código 1 y `control.kitty_required`

### Requirement: Un control por workspace
En un host, cada workspace SHALL tener como máximo un control vivo, sea cual sea el entorno de cada proceso (con o sin `XDG_RUNTIME_DIR`). Si ya hay uno, `yoby control <ws>` MUST fallar con código 1 y `control.already_running`, sin mostrar el control. Cuando el control termina, de cualquier forma, SHALL dejar de contar como vivo.

#### Scenario: Segundo control
- **WHEN** el control de `api-fix` corre en su ventana y el usuario ejecuta `yoby control api-fix` en otra terminal
- **THEN** el comando falla con código 1 y `control.already_running`

#### Scenario: Control que se cerró de golpe
- **WHEN** el proceso del control de `api-fix` terminó con SIGKILL y el usuario ejecuta `yoby control api-fix`
- **THEN** el control se abre

### Requirement: Alternar el control
`yoby control --toggle` SHALL actuar sobre la ventana de kitty de yoby desde la que se lanzó y su workspace (`YOBY_WORKSPACE`): enfocar el control, volver al tab anterior si el control ya tenía el foco, o abrir el control en un tab nuevo si no existe y el candado está libre. Si el control vive en otra ventana, SHALL avisarlo con una notificación sin abrir otro. Fuera de una ventana de yoby con socket, MUST fallar con código 1 y `control.no_window`.

#### Scenario: Fuera de una ventana de yoby
- **WHEN** el usuario ejecuta `yoby control --toggle` en una terminal que no abrió yoby
- **THEN** el comando falla con código 1 y `control.no_window`

### Requirement: Encabezado del control
El control SHALL mostrar arriba el ícono, el nombre y el proyecto del workspace, su servidor, si el contenedor está en marcha y la versión de su experiencia. Si el contenedor no está en marcha o se corta la conexión con el servidor, SHALL decirlo, seguir consultando, y las acciones que lo necesitan SHALL avisar en vez de intentarlo.

#### Scenario: Contenedor apagado
- **WHEN** el contenedor de `api-fix` se detiene con el control abierto
- **THEN** el encabezado dice que está apagado y, al volver a arrancar, lo muestra en marcha sin reabrir el control

### Requirement: Puertos y reenvíos en el control
El control SHALL mostrar los puertos del workspace como la pestaña `puertos` de la ficha, con sus mismas acciones: reenviar (en un panel de la pestaña de reenvíos de la ventana, como `yoby forward --window`), abrir en el navegador, cortar y configurar cada puerto. SHALL volver a consultarlos cada 5 s mientras el control está abierto, aunque muestre otra sección o el usuario esté en otro tab.

#### Scenario: Reenviar desde el control
- **WHEN** el 5173 de `api-fix` escucha y el usuario lo reenvía desde el control
- **THEN** el reenvío se abre en un panel de la pestaña de reenvíos de la ventana de `api-fix` y el control lo muestra reenviado

### Requirement: Puertos que aparecen en el control
Mientras el control está abierto, un puerto que empieza a escuchar SHALL tratarse según su `on_appear`, como en la pestaña `puertos` de la ficha, aunque el control muestre otra sección o el usuario esté en otro tab. Los puertos que ya escuchaban en la primera consulta del control MUST NOT disparar nada. Lo que hace el control con un puerto que aparece (avisar con `notify`, reenviar, abrir el navegador, o el error si falla) SHALL decirlo además en una notificación del escritorio, porque el usuario puede estar en otro tab; sin `notify-send`, solo lo dice el control.

#### Scenario: Abrir al aparecer con el usuario en el workspace
- **WHEN** el 5173 de `api-fix` tiene `on_appear = "open"`, el usuario está en el tab del workspace y la aplicación empieza a escuchar en el 5173
- **THEN** dentro de 5 s se abre el panel del reenvío y, cuando está listo, el navegador, y una notificación del escritorio dice que el 5173 se reenvía y que su reenvío abre el navegador al quedar listo

#### Scenario: Ya escuchaba al abrir el control
- **WHEN** el 5173 tiene `on_appear = "forward"` y ya escuchaba cuando se abrió el control
- **THEN** no se reenvía solo

### Requirement: Repos en el control
El control SHALL mostrar lo que da `yoby workspace repos`: cada repositorio y cada worktree con su rama, sus cambios sin commitear y sus commits sin subir. SHALL consultarlo al abrirse, con una tecla y después de crear o borrar un worktree, y MUST NOT consultarlo periódicamente.

#### Scenario: Commits sin subir
- **WHEN** `api` tiene dos commits en `main` que no están en ninguna rama remota y el usuario abre el control de `api-fix`
- **THEN** el control muestra `api` en `main` con dos commits sin subir

### Requirement: Inbox y ajustes en el control
El control SHALL mostrar la cantidad de archivos de `inbox/` y el último que llegó. Su sección `inbox` SHALL ofrecer lo mismo que la pestaña de la ficha, con las mismas teclas: la lista, la vista previa, abrir, copiar las rutas y subir; las acciones con `m` o `espacio`, y `c` para limpiar. Los ajustes del workspace SHALL estar en una vista aparte que se abre con una tecla y ofrece lo mismo que la pestaña de ajustes de la ficha.

#### Scenario: Limpiar el inbox
- **WHEN** `inbox/` de `api-fix` tiene archivos viejos y el usuario pulsa la tecla de limpiar en el control
- **THEN** los archivos viejos se borran y el control muestra la cantidad nueva

#### Scenario: Subir una captura
- **WHEN** el portapapeles del host tiene una imagen PNG y el usuario pulsa `p` en la sección `inbox` del control
- **THEN** la imagen queda en `inbox/` de `api-fix` y elegida, con su vista previa al lado, y no se escribe nada en la sesión

#### Scenario: Copiar la ruta interna
- **WHEN** el usuario elige `captura.png` en la sección `inbox` del control y pulsa `y`
- **THEN** el portapapeles del host tiene `/workspace/inbox/captura.png`

### Requirement: Tareas en el control
El control SHALL listar lo que da `yoby task list` con el último resultado de cada tarea (código, duración y cuándo). `⏎` sobre una tarea SHALL correrla como `yoby task run`. El resultado de una tarea que termina SHALL aparecer en el control dentro de 5 s.

#### Scenario: Correr las pruebas
- **WHEN** el proyecto de `api-fix` declara la tarea `test` y el usuario pulsa `⏎` sobre ella en el control
- **THEN** se abre un tab de zellij `tarea test` en la sesión de `api-fix`
- **AND** cuando la tarea termina con código 1, el control muestra `test` con código 1 y su duración

### Requirement: Worktrees en el control
El control SHALL listar lo que da `yoby worktree list` y ofrecer crear un worktree (pidiendo su nombre), abrirlo como `yoby worktree open` y borrarlo con la misma revisión y confirmación que `yoby worktree delete`.

#### Scenario: Crear y abrir un worktree
- **WHEN** el usuario crea desde el control el worktree `fix-login` en `api-fix` y lo abre
- **THEN** la ventana de `api-fix` tiene un tab `fix-login` conectado a la sesión de ese worktree

#### Scenario: Borrar con trabajo en riesgo
- **WHEN** el worktree `fix-login` tiene un archivo sin commitear y el usuario lo borra desde el control
- **THEN** el control muestra la revisión y solo lo borra si el usuario escribe `fix-login`

### Requirement: Control con el mouse
El control SHALL responder al mouse además de al teclado, como la ficha: un clic en una sección SHALL mostrarla, un clic en una fila SHALL elegirla y un doble clic SHALL hacer lo que hace `⏎` sobre ella, la rueda SHALL recorrer lo que está a la vista, y un clic en una tecla de la barra de abajo SHALL hacer lo que hace esa tecla. En una ventana, un clic en una opción SHALL elegirla y un clic fuera SHALL cerrarla. Borrar un worktree MUST NOT quedar a un clic: siempre se confirma con el teclado.

#### Scenario: Abrir un worktree con el mouse
- **WHEN** el usuario hace clic en la sección `worktrees` y doble clic en `fix-login`
- **THEN** se abre el tab de `fix-login`, como con `⏎`

#### Scenario: Borrar con el mouse
- **WHEN** el usuario hace clic en `fix-login` y en la tecla `d` de la barra
- **THEN** el control muestra la revisión del borrado y no borra nada hasta que se confirme con el teclado

### Requirement: Nada pregunta detrás del control
Lo que el control lanza en segundo plano MUST NOT pedir nada por la terminal: `ssh`, `ssh-add` y `git` SHALL fallar en vez de preguntar. Si hace falta una passphrase, el control SHALL ceder la terminal y repetir la acción, como el manager.

#### Scenario: Servidor con llave protegida
- **WHEN** `api-fix` está en el target remoto `server`, la llave para conectarse a `server` tiene passphrase y no está cargada, y el usuario corre una tarea desde el control
- **THEN** el control cede la terminal, se pide la passphrase y, al terminar, el control vuelve y corre la tarea

### Requirement: Servicios en el control
El control SHALL tener una sección `servicios` con lo que da `yoby service list`, que vuelve a consultar cada 5 s. SHALL permitir encender, apagar, reiniciar, reenviar, ver la salida y vaciar los datos del elegido. Un servicio con fallas o desactualizado SHALL distinguirse por su forma y su color. Sin servicios declarados, SHALL decir cómo declararlos.

#### Scenario: Encender uno a pedido
- **WHEN** `oracle` está apagado y el usuario lo elige en `servicios` y pulsa `⏎`
- **THEN** la fila pasa a arrancando y después a encendido, sin bloquear el control

#### Scenario: Reenviar la base
- **WHEN** el usuario elige `postgres`, encendido, y lo reenvía
- **THEN** el reenvío se abre en la pestaña de reenvíos, y la fila muestra su dirección local

### Requirement: Acciones de un servicio en el control
Para reenviar un servicio con varios puertos, el control SHALL preguntar cuál, y si no conoce ninguno, pedir el número. La salida SHALL verse en el control, con las últimas líneas al día cada 5 s y sin dejar de vigilar los puertos ni los túneles. Vaciar SHALL confirmarse solo con el teclado, en una ventana que nombra el servicio.

#### Scenario: Vaciar
- **WHEN** el usuario pide vaciar `postgres` y hace clic fuera de la ventana de confirmación
- **THEN** los datos siguen, y solo se borran si confirma con el teclado

#### Scenario: Dos puertos
- **WHEN** `s3` tiene los puertos 9000 y 9001 y el usuario lo reenvía
- **THEN** el control pregunta cuál de los dos

#### Scenario: Producción mientras se ve una salida
- **WHEN** el control muestra la salida de `postgres` y el usuario abre `pedidos`, de producción, desde otra terminal
- **THEN** en 5 s el encabezado lo muestra en rojo

### Requirement: Cambiar los servicios desde el control
En la sección `servicios`, el control SHALL permitir editar `services.yaml` como `yoby project edit-services`, cediendo la terminal al editor, también si el proyecto no declara ninguno; y cambiar cuándo arranca el elegido como `yoby project service`. La lista SHALL decir cuáles son a pedido.

#### Scenario: Declarar el primero
- **WHEN** `api` no declara servicios y el usuario pulsa `e`, agrega `postgres` y cierra el editor
- **THEN** el control vuelve a la sección, dice que se guardó y muestra `postgres`

#### Scenario: Dejar uno a pedido
- **WHEN** `oracle` arranca con el workspace, está encendido, y el usuario pulsa `p` sobre él
- **THEN** la fila dice «a pedido» y `oracle` sigue encendido

### Requirement: Ver el compose desde el control
En la sección `servicios`, `c` SHALL mostrar lo que da `yoby service config`, para recorrerlo con el teclado o el mouse, también si el proyecto no declara servicios. SHALL leerlo al abrirlo y con `r`, no solo.

#### Scenario: Ver qué va a correr
- **WHEN** el usuario pulsa `c` en `servicios`
- **THEN** ve `compose.json` y `services.json`, cada uno con su ruta, y `esc` vuelve a la lista

### Requirement: Copiar la salida o el compose
Mientras el control muestra la salida de un servicio o el compose, `y` SHALL copiarlo entero al portapapeles del host, no solo lo que entra en la pantalla, sin secuencias de control. SHALL decir si se copió.

#### Scenario: Pasar un error a otra persona
- **WHEN** `oracle` falló, el usuario mira su salida y pulsa `y`
- **THEN** el portapapeles tiene toda la salida que leyó el control, y un aviso lo dice

### Requirement: Administrar los túneles desde el control
La sección `túneles` SHALL agrupar los que comparten puerto, con el que está abierto a la vista, y permitir crear, editar y borrar túneles del proyecto. El formulario SHALL pedir el nombre, el puerto, el tipo (un servicio del proyecto, otro destino directo, por un bastión, o un comando propio), los datos de ese tipo y si es de producción. SHALL ofrecer los servicios declarados.

#### Scenario: Crear uno hacia la base local
- **WHEN** el usuario crea en el control `pedidos-local`, con el puerto 15432, tipo servicio y `postgres` en el 5432
- **THEN** la sección lo muestra cerrado, junto a los otros del 15432, y `⏎` lo abre

#### Scenario: Cambiar de destino
- **WHEN** `pedidos-qa` está abierto y el usuario pulsa `⏎` sobre `pedidos-prod`, del mismo puerto
- **THEN** la confirmación dice que es de producción, adónde lleva y que reemplaza a `pedidos-qa`

### Requirement: Guardar y borrar en el formulario de túneles
Un valor inválido SHALL mostrarse en su campo, sin perder lo escrito. Al editar, el nombre MUST NOT cambiar. El formulario SHALL decir que el cambio vale para todos los workspaces del proyecto. Borrar SHALL confirmarse con el teclado, y decir si el túnel sigue abierto.

#### Scenario: Error en un campo
- **WHEN** el usuario escribe `99999` como puerto y acepta
- **THEN** el error aparece en el puerto, los demás campos siguen escritos y el catálogo no cambia

### Requirement: Destino de un puerto reenviado
El control SHALL permitir reenviar el puerto de un túnel abierto desde su sección. En `puertos`, un puerto que sirve un túnel SHALL mostrar el nombre del túnel, y en rojo si es de producción. El reenvío SHALL seguir vivo al cambiar de túnel y llevar al nuevo, sin volver a abrirlo.

#### Scenario: Cliente gráfico en el host
- **WHEN** el 15432 se reenvía al host con `pedidos-local` abierto, y el usuario abre `pedidos-qa`, del mismo puerto
- **THEN** una conexión nueva a la misma dirección del host llega a QA, y `puertos` muestra `pedidos-qa` en ese puerto

### Requirement: Notificar el destino de un puerto
Con el control abierto, una notificación del escritorio SHALL decir el puerto del host, el túnel y su destino cuando cambia el túnel de un puerto reenviado, y cuando empieza a reenviarse el puerto de un túnel de producción. SHALL ser urgente si el destino es de producción. Sin `notify-send`, solo lo dice el control. Lo que ya estaba así en la primera consulta MUST NOT notificarse, salvo producción.

#### Scenario: Pasar a producción
- **WHEN** el 15432 se reenvía al host y el usuario pasa de `pedidos-qa` a `pedidos-prod` desde otra terminal
- **THEN** en 5 s una notificación urgente dice que `127.0.0.1:15432` ahora lleva a `pedidos-prod`, de producción

#### Scenario: Puerto sin reenviar
- **WHEN** el usuario cambia de túnel en un puerto que no se reenvía
- **THEN** no hay ninguna notificación

### Requirement: Túneles en el control
El control SHALL tener una sección `túneles` con lo que da `yoby tunnel list`, que vuelve a consultar cada 5 s. `⏎` SHALL abrir el elegido, o llevar a su panel si está abierto, y otra tecla, cerrarlo. Uno de producción SHALL confirmarse en una ventana con el teclado antes de abrirse. Con uno de producción abierto, el encabezado SHALL decirlo en rojo en cualquier sección.

#### Scenario: Producción desde el control
- **WHEN** el usuario elige `pedidos`, de producción, pulsa `⏎` y confirma
- **THEN** el túnel se abre y el encabezado muestra en rojo que `pedidos` está abierto

#### Scenario: Cancelar
- **WHEN** el usuario pulsa `⏎` sobre `pedidos` y después `esc`
- **THEN** no se abre nada

#### Scenario: Panel cerrado a mano
- **WHEN** el usuario cierra en zellij el panel de `pedidos`
- **THEN** en 5 s el control lo muestra cerrado y quita la señal roja

### Requirement: Aviso de un túnel que espera una respuesta
La fila de un túnel que puede estar esperando una respuesta SHALL decirlo, y `⏎` SHALL llevar a su panel, sin esperar a que `tunnel up` termine sus 30 s. El aviso SHALL irse cuando el túnel conecta. Si el control lo volvió a abrir solo, SHALL decirlo además en una notificación del escritorio.

#### Scenario: Pregunta al conectar
- **WHEN** el usuario abre `ami` desde el control y `ssh` pregunta en su panel por la clave del bastión
- **THEN** a los pocos segundos la fila de `ami` dice que puede estar esperando una respuesta, y `⏎` lleva a su panel
