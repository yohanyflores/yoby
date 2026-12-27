## MODIFIED Requirements

### Requirement: Modo administrar
`tab` SHALL pasar del día a día a administrar y de administrar al día a día, también sin proyectos ni workspaces, conservando en cada uno lo elegido y su búsqueda. Donde `tab` cambia de modo, un clic en `día a día` o en `administrar` de la barra de arriba SHALL pasar a ese modo, y un clic en `tab`, al otro. Administrar SHALL mostrar tres cosas:
- un panel con las entidades, sin cantidades, agrupadas en `trabajo` (workspaces y proyectos), `máquinas` (servidores y agentes) y `tuyo` (identidades);
- la lista de la entidad elegida, con cuántos muestra (`2 de 5`);
- la ficha de la fila elegida.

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
- **THEN** el panel muestra, en este orden, workspaces, proyectos, servidores, agentes e identidades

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

### Requirement: Administrar con un filtro
Con un filtro de labels, administrar SHALL mostrar lo mismo que `--label` en el CLI:
- los proyectos con alguna label del filtro, y de cada uno solo las labels del filtro;
- los workspaces de esos proyectos;
- los servidores con algún workspace a la vista;
- las identidades que permite algún proyecto a la vista;
- todos los agentes, con sus versiones solo en los servidores a la vista.

MUST NOT nombrar lo demás en listas, fichas, sugerencias, avisos, errores ni resultados, tampoco en los que llegan después de cambiar el filtro: lo oculto se cuenta («y 1 más fuera del filtro») o se calla. Un servidor o una identidad que se crea o se edita y queda fuera del filtro con el que se guardó SHALL decirse una vez, al guardar, nombrándolo, sin dejarlo en la lista. Si al llegar el resultado el filtro cambió y lo oculta, el aviso MUST NOT nombrarlo ni mostrar sus rutas o avisos. Lo mismo vale para el resultado de guardar o borrar un proyecto y de instalar o actualizar un agente en un servidor: la visibilidad se decide con el filtro del momento en que llega. Un servidor que quedó oculto MUST NOT volver a consultarse, y su resultado no ofrece repetir con la terminal.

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

### Requirement: Salir
`q` SHALL cerrar el manager y dejar la terminal como estaba. SHALL preguntar si esperar o cancelar lo que esté en curso, y MUST NOT salir hasta que termine de una de las dos formas. Esto vale para:
- aperturas, creaciones, borrados y apagados de a varios;
- cambios de experiencia;
- pruebas de conexión;
- guardados o borrados de un servidor, una identidad o un proyecto;
- consultas, instalaciones o actualizaciones de agentes;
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

## ADDED Requirements

### Requirement: Lista de proyectos
La entidad `proyectos` SHALL listar los proyectos a la vista, por identificador, cada uno con su ícono, sus labels a la vista y cuántos workspaces tiene a la vista. Sin proyectos, SHALL ofrecer `n` para crear el primero.

#### Scenario: Proyecto sin workspaces
- **WHEN** sin filtro, `facturas` no tiene workspaces y el usuario elige proyectos
- **THEN** la lista muestra `facturas` sin workspaces

### Requirement: Ficha de un proyecto
La ficha de un proyecto SHALL tener tres pestañas:
- `repositorios`: cada repositorio con su nombre y su URL, con el principal marcado;
- `identidades`: las identidades que permite;
- `workspaces`: sus workspaces a la vista, con su estado y su servidor.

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
