# tareas Specification

## Purpose

Listar y correr las tareas de mise de un workspace. Cada tarea corre dentro del contenedor, en un tab de su sesión de zellij, y yoby recuerda su último resultado.

## Requirements

### Requirement: Listar las tareas
`yoby task list <ws>` SHALL listar las tareas de mise que ve el workspace (las del perfil, el proyecto y el workspace, incluidas las importadas), con su descripción y su último resultado en el contenedor actual: código de salida, inicio y duración, o si está corriendo. Las tareas de los repositorios MUST NOT listarse. Con `--json` SHALL dar lo mismo como datos.

#### Scenario: Tareas del proyecto y del perfil
- **WHEN** el proyecto de `api-fix` declara `test` y el perfil declara `fmt`, y el usuario ejecuta `yoby task list api-fix --json`
- **THEN** la salida trae `test` y `fmt` con su descripción y sin resultado

#### Scenario: Contenedor apagado
- **WHEN** el contenedor de `api-fix` no está en marcha y el usuario ejecuta `yoby task list api-fix`
- **THEN** el comando falla con código 1 y `workspace.not_running`, y sugiere `yoby open api-fix`

### Requirement: Correr una tarea
`yoby task run <ws> <tarea>` SHALL abrir un tab `tarea <tarea>` en la sesión de zellij del workspace, que corre `mise run <tarea>` en el repositorio principal (en `/workspace/repositories` si el proyecto no tiene repositorios), y terminar sin esperar a la tarea. Una tarea que el workspace no ve MUST fallar con código 1 y `task.not_found` sin abrir nada. Cada tarea SHALL tener como máximo un tab: si ya corre, `task run` SHALL enfocarlo; si su tab quedó abierto con una ejecución terminada, SHALL cerrarlo y abrir uno nuevo, pero solo si ese tab tiene únicamente el panel que abrió yoby para esa tarea. El panel se reconoce dentro de la misma instancia de la sesión de zellij en que se creó. Si el tab tiene otros paneles, si la sesión es otra instancia, o si yoby no puede comprobar que es el suyo, MUST NOT cerrarlo y MUST fallar con código 1 y `task.tab_in_use`, sugiriendo cerrarlo a mano.

#### Scenario: Correr las pruebas
- **WHEN** el usuario ejecuta `yoby task run api-fix test`
- **THEN** la sesión de `api-fix` tiene un tab `tarea test` que corre `mise run test` en el repositorio principal, y el comando termina con código 0

#### Scenario: Tarea desconocida
- **WHEN** el usuario ejecuta `yoby task run api-fix desplegar` y nadie declara `desplegar`
- **THEN** el comando falla con código 1 y `task.not_found`

#### Scenario: Ya corre
- **WHEN** `test` corre en su tab y el usuario ejecuta otra vez `yoby task run api-fix test`
- **THEN** no se abre otro tab y el tab `tarea test` queda con el foco

#### Scenario: Ya terminó
- **WHEN** `test` terminó y su tab sigue abierto, y el usuario ejecuta `yoby task run api-fix test`
- **THEN** la sesión tiene un solo tab `tarea test`, con una ejecución nueva

#### Scenario: Tab con otro panel
- **WHEN** `test` terminó, el usuario abrió otro panel en el tab `tarea test` y ejecuta `yoby task run api-fix test`
- **THEN** el comando falla con código 1 y `task.tab_in_use`, y el tab sigue con sus dos paneles

#### Scenario: Sesión recreada
- **WHEN** `test` corrió, la sesión de `api-fix` terminó y se creó otra, que tiene un tab `tarea test` abierto a mano, y el usuario ejecuta `yoby task run api-fix test`
- **THEN** el comando falla con código 1 y `task.tab_in_use`, y ese tab no se cierra

### Requirement: Exclusión al correr una tarea
`yoby task run` SHALL tomar el candado del workspace mientras decide si enfoca o lanza la tarea y hasta que su tab existe, y soltarlo sin esperar a la tarea. Si otro comando lo tiene, MUST fallar con código 1 y `workspace.busy`.

#### Scenario: Dos veces a la vez
- **WHEN** dos `yoby task run api-fix test` se ejecutan a la vez desde dos hosts
- **THEN** la sesión tiene un solo tab `tarea test`, y el comando que no lo abrió falla con `workspace.busy` o lo enfoca

### Requirement: Sesión necesaria
Para correr una tarea, la sesión de zellij del workspace SHALL existir con al menos un cliente conectado. Si no, `yoby task run` MUST fallar con código 1 y `task.no_session`, sin abrir nada, y sugerir abrir la ventana del workspace.

#### Scenario: Ventana cerrada
- **WHEN** nadie está conectado a la sesión de `api-fix` y el usuario ejecuta `yoby task run api-fix test`
- **THEN** el comando falla con código 1 y `task.no_session`

### Requirement: Tab de la tarea al terminar
Cuando la tarea termina, su tab SHALL quedar abierto con la salida y el código de salida. Desde ahí, `⏎` SHALL volver a correrla y Ctrl+C SHALL cerrar el tab.

#### Scenario: Repetir desde el tab
- **WHEN** `test` terminó con código 1 y el usuario pulsa `⏎` en su tab
- **THEN** `test` vuelve a correr en el mismo tab

### Requirement: Último resultado
Cada vez que una tarea lanzada por `yoby task run` termina, también al repetirla desde su tab, yoby SHALL registrar su código de salida, su inicio y su duración, y `yoby task list` SHALL mostrar el último. Una ejecución que no llegó a terminar (se cerró su tab o se detuvo el contenedor) SHALL mostrarse como interrumpida, nunca como en curso. El registro vive en el contenedor y MAY perderse al recrearlo.

#### Scenario: Resultado de una tarea que falló
- **WHEN** `test` termina con código 1 después de 12 s y el usuario ejecuta `yoby task list api-fix --json`
- **THEN** `test` trae código 1 y una duración de 12 s

#### Scenario: Tab cerrado mientras corre
- **WHEN** el usuario cierra el tab `tarea test` mientras `test` corre, y después ejecuta `yoby task list api-fix`
- **THEN** `test` aparece como interrumpida

### Requirement: Tareas en un target remoto
`yoby task list` y `yoby task run` SHALL funcionar igual en un workspace de un target remoto.

#### Scenario: Tarea en remoto
- **WHEN** `api-fix` está en el target remoto `server`, su ventana está abierta y el usuario ejecuta `yoby task run api-fix test`
- **THEN** la sesión de `api-fix` en `server` tiene el tab `tarea test`
