## ADDED Requirements

### Requirement: Nuevo workspace
`n` en la lista, y «nuevo workspace» en el menú de `espacio`, SHALL abrir el formulario de un workspace nuevo con proyecto, target, identidad, rama opcional y nombre. Sin proyectos, `n` SHALL empezar por el formulario de proyecto. Sin targets que ofrecer, el formulario SHALL decirlo y nombrar `yoby target add`.

#### Scenario: Sin proyectos
- **WHEN** el catálogo no tiene proyectos y el usuario pulsa `n`
- **THEN** se abre el formulario de proyecto, y al crearlo sigue el del workspace con ese proyecto puesto

#### Scenario: Sin targets
- **WHEN** el catálogo no tiene targets y el usuario pulsa `n`
- **THEN** el formulario dice que hace falta uno y nombra `yoby target add`, y no se puede aceptar

### Requirement: Valores sugeridos del workspace nuevo
El proyecto SHALL empezar en el del workspace elegido, y el target, en el de esta máquina si se puede ofrecer. Si el proyecto permite una sola identidad de las que se pueden ofrecer, SHALL quedar puesta sin poder cambiarse; si no permite ninguna, el campo SHALL decirlo y el formulario MUST NOT aceptarse. El nombre SHALL sugerirse a partir del proyecto y la rama, sin repetir uno en uso, y SHALL dejar de seguirlos en cuanto el usuario lo escribe.

#### Scenario: Con un workspace elegido
- **WHEN** `api-fix`, del proyecto `api`, está elegido, `api` permite solo la identidad `cliente`, y el usuario pulsa `n` y escribe `login` como rama
- **THEN** el formulario tiene `api`, el target de esta máquina, `cliente` fija y el nombre `api-login`

#### Scenario: Nombre escrito a mano
- **WHEN** el usuario escribe `pruebas` como nombre y después cambia la rama
- **THEN** el nombre sigue siendo `pruebas`

#### Scenario: Proyecto sin identidades
- **WHEN** el proyecto `docs`, creado con el CLI, no permite ninguna identidad y el usuario lo elige en el formulario
- **THEN** el campo identidad dice que `docs` no permite ninguna, y el formulario no se acepta

### Requirement: Crear sin bloquear
Al aceptar el formulario, el manager SHALL quitar la búsqueda puesta y crear el workspace como `yoby workspace create`, sin bloquearse: la fila nueva SHALL aparecer enseguida, elegida, diciendo que se crea. Al terminar SHALL abrirlo como `enter`, si sigue a la vista. Si la llave del perfil pide su passphrase, SHALL ceder la terminal como al abrir, salvo que el workspace ya no esté a la vista. Mientras se crea, la fila MUST NOT ofrecer otra acción.

#### Scenario: Crear y abrir
- **WHEN** el usuario acepta el formulario de `api-login`
- **THEN** `api-login` aparece elegida diciendo que se crea, el usuario puede moverse y abrir otros mientras tanto, y al terminar se abre su ventana

#### Scenario: Llave con passphrase
- **WHEN** la llave de `cliente` tiene passphrase, su agente no está en marcha, y el usuario acepta el formulario de `api-login`
- **THEN** la terminal muestra la pregunta sin restos del manager, y al responderla se crea `api-login` y vuelve el manager con `api-login` elegida

#### Scenario: Cambia el filtro mientras se crea
- **WHEN** el usuario crea `api-login`, de `acme`, y cambia el filtro a `globex` antes de que termine
- **THEN** al terminar no se abre ninguna ventana, no se cede la terminal, y la pantalla no nombra `api-login`

### Requirement: Creación fallida
Si la creación falla y el workspace no quedó en el catálogo, la fila SHALL quedar con el error completo en la vista previa: `⏎` SHALL volver al formulario con los mismos datos, `t` SHALL repetirla con la terminal si falló la conexión SSH, y el menú de `espacio` SHALL ofrecer quitarla de la lista. Esa fila MUST NOT ofrecer abrir otra ventana, la ficha, las cuentas, apagar ni borrar.

#### Scenario: Falla el clonado
- **WHEN** no se puede clonar un repositorio de `api` al crear `api-login`
- **THEN** la vista previa de `api-login` muestra el error, `api-login` no queda en el catálogo, y `⏎` vuelve al formulario con `api`, el target, la rama y el nombre que tenía

#### Scenario: Quitarla
- **WHEN** la creación de `api-login` falló y el usuario elige quitarla en el menú de `espacio`
- **THEN** `api-login` sale de la lista y queda elegido otro a la vista

### Requirement: Creación sin registrar y el filtro
Una fila de una creación que todavía no quedó en el catálogo, en curso o fallida, SHALL verse solo si, con el filtro puesto, se ven su proyecto y su target, que se calcula con los workspaces del catálogo, sin contar esa fila. Mientras no se ve, MUST NOT nombrarse, ceder la terminal por ella, consultar su target por ella ni ofrecer reintentar o volver al formulario; vuelve a verse si el filtro la deja de nuevo a la vista.

#### Scenario: Servidor de otro cliente mientras se crea
- **WHEN** sin filtro empieza la creación de `pagos-vps`, del proyecto `pagos` con la label `acme`, en `vps`, que solo tiene workspaces de `globex`, y antes de que termine el usuario elige el filtro `acme`
- **THEN** la lista no muestra `pagos-vps` ni nombra `vps`, el manager no consulta `vps` ni cede la terminal por esa creación, y al quitar el filtro vuelve la fila

#### Scenario: Servidor de otro cliente después del fallo
- **WHEN** sin filtro falla la creación de `pagos-vps`, del proyecto `pagos` con la label `acme`, en `vps`, que solo tiene workspaces de `globex`, y el usuario elige el filtro `acme`
- **THEN** la lista no muestra `pagos-vps` ni nombra `vps`, y al quitar el filtro vuelve la fila con su error

### Requirement: Creación cortada después de registrarse
Si la creación falla y el workspace sí quedó en el catálogo, la fila SHALL ser la de ese workspace, con el error y lo que dice el comando para completarlo, y MUST NOT ofrecer quitarla ni volver al formulario.

#### Scenario: Se cortó después de registrarse
- **WHEN** la conexión con el servidor se corta al confirmar la creación de `api-login`, que ya quedó en el catálogo
- **THEN** la fila de `api-login` es la de un workspace del catálogo, su vista previa muestra el error y cómo completarlo, y el menú no ofrece quitarla ni volver al formulario

### Requirement: Nuevo proyecto
«nuevo proyecto» en el menú de `espacio`, también sin workspaces, SHALL abrir el formulario de un proyecto nuevo con nombre, labels, identidades, repositorios e ícono. Las labels SHALL poder marcarse entre las existentes o escribirse nuevas, que se agregan con `⏎`. SHALL hacer falta al menos una identidad; sin identidades que ofrecer, el formulario SHALL decirlo, nombrar `yoby identity add` y MUST NOT aceptarse. Al aceptar, SHALL crearlo como `yoby project create` y decir que se creó.

#### Scenario: Crear un proyecto
- **WHEN** el usuario elige «nuevo proyecto», escribe `pagos`, marca la identidad `cliente` y la label `acme`, y acepta
- **THEN** `yoby project list` muestra `pagos` con `cliente` y `acme`, y el manager dice que se creó

#### Scenario: Sin identidades
- **WHEN** el catálogo no tiene identidades y el usuario abre el formulario de proyecto
- **THEN** el formulario dice que no hay identidades que ofrecer y nombra `yoby identity add`, y no se puede aceptar

### Requirement: Proyecto nuevo desde el formulario de workspace
El campo proyecto del formulario de workspace SHALL tener, al final, la opción «nuevo proyecto…». Elegida, la barra SHALL decir que `⏎` la abre; solo `⏎` la abre, y el formulario de workspace MUST NOT aceptarse con ella puesta. Al crear el proyecto, SHALL volver al formulario de workspace con el proyecto nuevo puesto y sin perder lo demás; si se cancela, SHALL volver sin cambios.

#### Scenario: Desde el formulario de workspace
- **WHEN** en el formulario de workspace, con la rama `login` escrita, el usuario elige «nuevo proyecto…», pulsa `⏎` y crea `pagos` con la identidad `cliente`
- **THEN** vuelve el formulario de workspace con `pagos`, la rama `login` y el nombre `pagos-login`

#### Scenario: Pasar por la opción
- **WHEN** el usuario recorre los proyectos con `→` y pasa por «nuevo proyecto…» sin pulsar `⏎`
- **THEN** el formulario de proyecto no se abre

### Requirement: Repositorios del proyecto en el formulario
El campo de repositorios SHALL aceptar una lista ordenada, donde el primero es el principal: cada uno se agrega escribiendo su URL y `⏎`, o con `ctrl+f`, eligiendo una carpeta de este host en el selector de carpetas, que se agrega como ruta absoluta. Junto al campo SHALL decir que un servidor remoto clona desde esa misma ruta en el servidor. `backspace` con la entrada vacía SHALL quitar el último. Un proyecto sin repositorios SHALL ser válido.

#### Scenario: Una carpeta local
- **WHEN** en el campo de repositorios el usuario pulsa `ctrl+f`, entra en `~/src/pagos` y la elige
- **THEN** la lista suma la ruta absoluta de `~/src/pagos`, sin `~`

### Requirement: Repositorio que no se puede agregar
Un repositorio no válido o con un nombre repetido SHALL quedar como error en el campo al agregarlo, sin cambiar la lista.

#### Scenario: Nombre repetido
- **WHEN** el usuario agrega `git@host:org/api.git` y después `https://otro/api`
- **THEN** el campo dice que ya hay un repositorio `api`, y la lista no cambia

### Requirement: Ícono en el formulario de proyecto
El formulario de proyecto SHALL mostrar el ícono que tendrá el proyecto, con su nombre como semilla, y permitir cambiar su estilo entre los que yoby admite, con la vista previa al día. Sin cambiarlo, el proyecto SHALL llevar el ícono por defecto.

#### Scenario: Cambiar el estilo
- **WHEN** el usuario escribe `pagos` como nombre y cambia el estilo a `rings`
- **THEN** la vista previa muestra `rings:pagos`, y el proyecto creado lo declara

### Requirement: Teclas de los formularios
En un formulario, solo `tab`, `⏎` o un clic SHALL cambiar de campo; `shift+tab` SHALL volver al anterior. En un campo de varias opciones, `↑` y `↓` SHALL moverse dentro del campo, sin salir de él, y cada opción SHALL verse como una casilla, `[ ]` o `[x]`, como en el filtro de labels. `←` y `→` SHALL cambiar una opción de una línea, y `espacio` o `x`, marcar o desmarcar la opción bajo el cursor. La barra de abajo SHALL decir las teclas del campo elegido.

#### Scenario: Elegir con el teclado
- **WHEN** en el campo labels del formulario de proyecto el usuario pulsa `↓` y `espacio`
- **THEN** queda marcada la segunda label, y la barra dice que `espacio` y `x` marcan

#### Scenario: Las flechas no sacan del campo
- **WHEN** el usuario pulsa `↑` en la primera opción de labels, o `↓` en la fila donde se escribe una label nueva
- **THEN** sigue en el campo labels; y en el campo nombre, `↑` y `↓` no cambian de campo

#### Scenario: Escribir una label nueva
- **WHEN** con el cursor sobre una opción de labels el usuario escribe `nueva` y pulsa `⏎`, y después escribe `xtra` y pulsa `⏎`
- **THEN** la primera letra lleva el cursor a la fila de una nueva, donde `x` se escribe como letra, y `nueva` y `xtra` quedan agregadas y marcadas; sobre una opción, `x` la marca

#### Scenario: A 80×24
- **WHEN** a 80×24 el formulario de proyecto tiene cuatro repositorios y el usuario pasa al campo ícono
- **THEN** el formulario se desplaza para mostrar el campo elegido, y el campo ícono y su vista previa se ven

### Requirement: Aceptar o cancelar un formulario
Cada formulario SHALL terminar en una fila «crear»: `⏎` SHALL pasar al campo siguiente y, en esa fila, aceptar. `esc` SHALL cerrar el formulario sin crear nada. Al aceptar, un dato que falta o no es válido SHALL quedar como error en su campo, que queda elegido; las reglas SHALL ser las mismas que aplica el comando que crea.

#### Scenario: Nombre no válido
- **WHEN** el usuario escribe `Mi API` como nombre de un workspace y acepta
- **THEN** el campo nombre dice que van minúsculas, números y guiones, queda elegido, y no se creó nada

#### Scenario: Cancelar
- **WHEN** el usuario completa el formulario de proyecto y pulsa `esc`
- **THEN** no se creó nada, y vuelve a donde estaba

### Requirement: Formularios dentro del filtro
Con un filtro, los formularios y sus errores MUST NOT nombrar otras labels ni proyectos, targets o identidades que solo son de ellas. SHALL ofrecer los targets que tienen un workspace a la vista y los que no tienen ninguno, también si es el de esta máquina, y las identidades que permite un proyecto a la vista y las que no permite ninguno. Un nombre en uso por algo oculto, o por una fila que se está creando, SHALL rechazarse sin decir de qué es.

#### Scenario: Servidor de otro cliente
- **WHEN** con el filtro `acme`, `vps` y el target de esta máquina solo tienen workspaces de `globex`, y el usuario abre el formulario de workspace
- **THEN** el campo target no ofrece ninguno de los dos

#### Scenario: Nombre de algo oculto
- **WHEN** con el filtro `acme` el usuario intenta crear el workspace `infra`, que existe y es de `globex`
- **THEN** el campo nombre dice que ese nombre no se puede usar, sin nombrar `globex` ni decir de qué proyecto es

### Requirement: Labels de un proyecto nuevo con el filtro
Con un filtro, un proyecto nuevo SHALL empezar con las labels del filtro y MUST llevar al menos una de ellas.

#### Scenario: Proyecto nuevo con el filtro
- **WHEN** con el filtro `acme` el usuario abre el formulario de proyecto, quita `acme` y acepta
- **THEN** el campo labels dice que hace falta una del filtro, y no se creó nada

### Requirement: Borrar un workspace
«borrar» (`d`) en el menú de `espacio` SHALL abrir enseguida la ventana del borrado, que dice que revisa mientras revisa el workspace como `yoby workspace delete`, sin bloquear el manager; `esc` SHALL cerrarla y cancelar la revisión. Si la revisión falla, SHALL decir por qué sin borrar nada. MUST NOT ofrecerse mientras el workspace se abre, se apaga, se crea o se borra. Si el workspace deja de verse, la ventana SHALL cerrarse sin nombrarlo.

#### Scenario: Mientras se abre
- **WHEN** `api-fix` se está abriendo y el usuario abre el menú de `espacio`
- **THEN** el menú no ofrece borrar `api-fix`

### Requirement: Lo que muestra la revisión del borrado
La revisión SHALL mostrar lo que se borraría: el estado del contenedor, los repositorios, las lanes, las entradas ignoradas por Git, las carpetas con contenido, si quedan restos de un borrado cortado, y el trabajo que se perdería, con la rama y la cantidad de commits sin subir.

#### Scenario: Ver qué se borra
- **WHEN** el usuario elige borrar `api-fix`, en marcha, con dos archivos en el inbox y un `.env` ignorado por Git
- **THEN** la ventana dice que revisa, y después que el contenedor está en marcha, sus repositorios, una entrada ignorada, `inbox/ (2)`, y que no hay trabajo en riesgo

### Requirement: Confirmar el borrado
Si no hay trabajo en riesgo, la ventana SHALL ofrecer «cancelar» y «borrar», con «cancelar» elegida: `←`/`→` o `h`/`l` cambian la elección y `⏎` la hace. Si hay trabajo en riesgo, SHALL decir que escribir el nombre descarta todo, también lo que aparezca después, y solo el nombre del workspace seguido de `⏎` confirma. `esc` SHALL cancelar sin cambiar nada.

#### Scenario: Sin trabajo en riesgo
- **WHEN** el usuario elige borrar `api-fix`, que no tiene trabajo sin subir, pulsa `→` y `⏎`
- **THEN** `api-fix` se borra, sale de la lista y queda elegido otro a la vista

#### Scenario: Un ⏎ distraído
- **WHEN** se abre la ventana del borrado de `api-fix`, sin trabajo en riesgo, y el usuario pulsa `⏎`
- **THEN** la ventana se cierra y `api-fix` no cambió

#### Scenario: Con trabajo en riesgo
- **WHEN** `api-fix` tiene dos commits sin subir en `login` y el usuario elige borrarlo
- **THEN** la ventana dice `login` y 2 commits, `⏎` sin escribir nada no borra, y escribir `api-fix` y pulsar `⏎` lo borra

#### Scenario: Cancelar
- **WHEN** el usuario elige borrar `api-fix` y pulsa `esc`
- **THEN** `api-fix` no cambió

### Requirement: Borrar sin bloquear
Al confirmar, el manager SHALL borrar el workspace sin bloquearse, con la fila diciendo que se borra, y MUST NOT preguntar nada en su terminal. Si la revisión no tenía trabajo en riesgo y aparece trabajo antes de borrar, MUST NOT borrar nada, y la vista previa SHALL decirlo con el estado en que quedó el contenedor. Un error, como `workspace.busy` o un target que no responde, SHALL quedar en la vista previa con la fila en la lista.

#### Scenario: Trabajo que aparece después
- **WHEN** el usuario confirma borrar `api-fix`, sin trabajo en riesgo en la revisión, y antes de que empiece el borrado se hace un commit en `api-fix`
- **THEN** `api-fix` sigue en la lista, y su vista previa dice que no se borró y en qué estado quedó su contenedor

#### Scenario: Otro comando sobre el workspace
- **WHEN** `yoby open api-fix` corre en otra terminal y el usuario confirma borrar `api-fix`
- **THEN** la vista previa de `api-fix` dice que está ocupado, y `api-fix` no cambió

### Requirement: Un workspace borrado no vuelve
Una respuesta de una consulta anterior al borrado MUST NOT devolver a la lista un workspace borrado.

#### Scenario: Consulta tardía
- **WHEN** una consulta del target de `api-fix` empezó antes de borrarlo y responde después
- **THEN** `api-fix` no vuelve a la lista

## MODIFIED Requirements

### Requirement: Filtrar por labels
`f` SHALL abrir la lista de labels para elegir una o varias: `espacio` o `x` marca, `enter` aplica y `esc` descarta. Con un filtro, el manager SHALL mostrar solo los workspaces de proyectos con alguna de esas labels y decir arriba cuáles están elegidas. SHALL recordar el último filtro en este host y arrancar con él. Si ninguna de las recordadas existe, SHALL decirlo en vez de mostrar todo.

#### Scenario: Un cliente
- **WHEN** el usuario elige `acme`
- **THEN** solo se ven sus workspaces, arriba dice `acme`, y al volver a abrir el manager sigue elegida

#### Scenario: Cancelar
- **WHEN** con `acme` puesta el usuario pulsa `f`, marca otra y pulsa `esc`
- **THEN** el filtro sigue siendo `acme`

#### Scenario: Marcar con x
- **WHEN** el usuario pulsa `f`, `x` sobre `acme` y `enter`
- **THEN** el filtro es `acme`, como con `espacio`

### Requirement: Pantallas sin lista
Sin proyectos, el manager SHALL ofrecer `n` para crear el primero y después su primer workspace; con proyectos y sin workspaces, `n` para el primero. En los dos casos, `espacio` SHALL ofrecer «nuevo proyecto», y `f`, cambiar el filtro puesto. Con un catálogo que falta o no es válido, SHALL decirlo y remitir a `yoby init` o a `yoby catalog validate`. En una terminal de menos de 80×24 SHALL pedir agrandarla. Las teclas de la barra inferior SHALL ser siempre las que valen en ese momento.

#### Scenario: Catálogo vacío
- **WHEN** el catálogo no tiene proyectos y el usuario abre el manager
- **THEN** la pantalla ofrece `n` para crear el primer proyecto

#### Scenario: Proyectos sin workspaces
- **WHEN** el catálogo tiene el proyecto `api` y ningún workspace, y el usuario abre el manager y pulsa `n`
- **THEN** se abre el formulario de workspace con `api` puesto

#### Scenario: Borrar el último con un filtro
- **WHEN** con el filtro `acme` el usuario borra el único workspace a la vista
- **THEN** la pantalla ofrece `n`, `espacio` y `f`, y con `f` puede cambiar el filtro

### Requirement: Salir
`q` SHALL cerrar el manager y dejar la terminal como estaba. Si hay aperturas, creaciones o borrados en curso, o se espera un inicio de sesión, SHALL preguntar si esperarlos o cancelarlos, y MUST NOT salir hasta que terminen de una de las dos formas. Una creación que termina mientras se sale MUST NOT abrir el workspace ni ceder la terminal.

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

### Requirement: Ayuda
`?` SHALL mostrar las teclas del día a día, de la ficha y de los formularios, cada una con lo que hace, y `esc` o `?` la SHALL cerrar y volver a donde se estaba. La ayuda SHALL nombrar solo teclas: nunca workspaces, proyectos, targets, labels ni cuentas.

#### Scenario: Ver las teclas
- **WHEN** el usuario pulsa `?`
- **THEN** ve `enter`, `espacio`, `/`, `f`, `r`, `→`, `c`, `n` y `q` con lo que hace cada una, y `esc` vuelve a la lista

#### Scenario: Desde la ficha
- **WHEN** en la ficha de `api` el usuario pulsa `?` y después `esc`
- **THEN** vuelve la ficha de `api` en la misma pestaña

### Requirement: Mouse
El manager SHALL responder al mouse además de al teclado: un clic en una fila de la lista la elige, un doble clic la abre como `enter`, y la rueda mueve lo elegido en la lista, el menú y el filtro. En el menú, un clic SHALL hacer lo que hace `enter` sobre esa fila, y en el filtro, marcar o desmarcar la label. Un clic en una tecla de la barra de abajo SHALL hacer lo que hace esa tecla, y fuera de una ventana abierta, lo que hace `esc`. Apagar y borrar MUST NOT quedar a un solo clic.

#### Scenario: Elegir y abrir con el mouse
- **WHEN** el usuario hace clic en la fila de `web` y después doble clic en ella
- **THEN** el primer clic elige `web` sin abrirlo, y el doble clic lo abre en una ventana

#### Scenario: Apagar con el mouse
- **WHEN** el usuario abre el menú con un clic en `espacio` de la barra y hace clic en «apagar api»
- **THEN** el manager pregunta «¿Apagar api?» y no apaga nada hasta que se confirme

#### Scenario: Borrar con el mouse
- **WHEN** el usuario abre el menú con un clic y hace clic en «borrar api»
- **THEN** el manager muestra la revisión de `api` y no borra nada hasta que se confirme con el teclado
