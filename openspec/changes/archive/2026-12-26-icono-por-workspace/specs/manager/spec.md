## ADDED Requirements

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

## MODIFIED Requirements

### Requirement: Lista del día a día
El manager SHALL mostrar los workspaces en dos grupos: `encendidos`, los que están en marcha o abriéndose, y `últimos`, los demás. Cada grupo SHALL ir por última apertura en este host, de la más reciente a la más antigua, y al final los que nunca se abrieron, por identificador. Cada fila SHALL mostrar el estado, el workspace con su ícono, el proyecto con su ícono, el target y hace cuánto se abrió.

#### Scenario: Volver a lo último
- **WHEN** `api` y `web` están en marcha, `api` se abrió hace una hora y `web` ayer, y el usuario abre el manager
- **THEN** `api` va primero y elegido, y `web`, después, los dos en `encendidos`

#### Scenario: Estados que no son apagado
- **WHEN** `docs` nunca tuvo contenedor y el target de `infra` no responde
- **THEN** las dos filas están en `últimos`, y cada una dice su estado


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

### Requirement: Nuevo workspace
`n` en la lista, y «nuevo workspace» en el menú de `espacio`, SHALL abrir el formulario de un workspace nuevo con proyecto, target, identidad, rama opcional, nombre e ícono. Sin proyectos, `n` SHALL empezar por el formulario de proyecto. Sin targets que ofrecer, el formulario SHALL decirlo y nombrar `yoby target add`.

#### Scenario: Sin proyectos
- **WHEN** el catálogo no tiene proyectos y el usuario pulsa `n`
- **THEN** se abre el formulario de proyecto, y al crearlo sigue el del workspace con ese proyecto puesto

#### Scenario: Sin targets
- **WHEN** el catálogo no tiene targets y el usuario pulsa `n`
- **THEN** el formulario dice que hace falta uno y nombra `yoby target add`, y no se puede aceptar
