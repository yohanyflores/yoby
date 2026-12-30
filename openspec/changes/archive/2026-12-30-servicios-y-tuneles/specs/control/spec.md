# Spec Delta

## ADDED Requirements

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

## MODIFIED Requirements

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
