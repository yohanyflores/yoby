## MODIFIED Requirements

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

### Requirement: Salir
`q` SHALL cerrar el manager y dejar la terminal como estaba. Si hay aperturas, creaciones, borrados, apagados de a varios, cambios de experiencia, pruebas de conexión o guardados de un servidor o una identidad en curso, o se espera un inicio de sesión, SHALL preguntar si esperarlos o cancelarlos, y MUST NOT salir hasta que terminen de una de las dos formas. Una creación que termina mientras se sale MUST NOT abrir el workspace ni ceder la terminal. Cancelar apagar todos MUST NOT empezar a apagar ninguno más.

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

## ADDED Requirements

### Requirement: Modo administrar
`tab` SHALL pasar del día a día a administrar y de administrar al día a día, también sin proyectos ni workspaces, conservando en cada uno lo elegido y su búsqueda. Administrar SHALL mostrar un panel con las entidades, agrupadas en `trabajo` (workspaces), `máquinas` (servidores) y `tuyo` (identidades), sin cantidades; la lista de la entidad elegida, con cuántos muestra (`2 de 5`); y la ficha de la fila elegida. La barra inferior SHALL mostrar `ADMIN` y las teclas que valen en ese momento.

#### Scenario: Ir y volver
- **WHEN** en el día a día está elegido `web`, el usuario pulsa `tab`, elige servidores y pulsa `tab` otra vez
- **THEN** vuelve el día a día con `web` elegido, y otro `tab` muestra de nuevo la lista de servidores

#### Scenario: Catálogo sin proyectos
- **WHEN** el catálogo no tiene proyectos, tiene el target `laptop`, y el usuario pulsa `tab`
- **THEN** administrar muestra `laptop` en la lista de servidores

#### Scenario: Terminal chica
- **WHEN** la terminal mide 80×24 y el usuario está en administrar
- **THEN** el panel, la lista y la ficha entran sin cortar las filas elegidas

### Requirement: Teclas de administrar
En administrar, `j k` y `↑ ↓` SHALL moverse dentro de la columna; `h l` y `← →` SHALL cambiar de columna y, en la ficha, de pestaña; `⏎` en el panel SHALL ir a la lista, y en la lista, a la ficha; `J K` SHALL cambiar de entidad sin salir de la lista; `/` SHALL buscar en la lista por el identificador, aparte de la búsqueda del día a día; y `esc` SHALL volver a la columna anterior y, desde el panel, al día a día. `espacio` SHALL ofrecer solo las acciones de la entidad elegida y de su fila elegida; apagar todos y actualizar la experiencia de todos SHALL quedar en el día a día.

#### Scenario: Cambiar de entidad desde la lista
- **WHEN** en la lista de servidores el usuario pulsa `J`
- **THEN** se muestra la lista de identidades, con la primera elegida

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
Con un filtro de labels, administrar SHALL mostrar solo los workspaces a la vista, los servidores con algún workspace a la vista, y las identidades que permite algún proyecto a la vista, como `--label` en el CLI. MUST NOT nombrar lo demás en listas, fichas, sugerencias, avisos, errores ni resultados, tampoco en los que llegan después de cambiar el filtro: lo oculto se cuenta («y 1 más fuera del filtro») o se calla. Un servidor o una identidad que se crea o se edita y queda fuera del filtro con el que se guardó SHALL decirse una vez, al guardar, nombrándolo, sin dejarlo en la lista; si al llegar el resultado el filtro cambió y lo oculta, el aviso MUST NOT nombrarlo ni mostrar sus rutas o avisos.

#### Scenario: Error que nombra workspaces ocultos
- **WHEN** con el filtro `acme`, `vps-1` tiene `api-pagos`, de `acme`, e `infra`, de `globex`, y el usuario intenta cambiar su raíz
- **THEN** el error nombra `api-pagos` y cuenta uno más fuera del filtro, sin nombrar `infra`

#### Scenario: Edición que termina con otro filtro
- **WHEN** sin filtro, el usuario edita el servidor `globex-prod`, solo con workspaces de `globex`, y antes del resultado pone el filtro `acme`
- **THEN** el manager avisa que se guardó un servidor fuera del filtro, sin nombrar `globex-prod`

#### Scenario: Resultado después de cambiar el filtro
- **WHEN** sin filtro, el catálogo tiene `vps-1`, con un workspace de `acme`, y `vps-2`, solo con workspaces de `globex`; el usuario borra la identidad `vieja` y, antes del resultado, pone el filtro `acme`
- **THEN** el manager no nombra `vieja` ni `vps-2`, y cuenta las carpetas de los servidores ocultos sin nombrarlos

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
