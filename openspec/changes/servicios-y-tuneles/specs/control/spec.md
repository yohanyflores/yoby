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
