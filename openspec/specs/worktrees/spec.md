# worktrees Specification

## Purpose

Trabajar en otra copia de todos los repositorios de un workspace sin tocar la principal. Un worktree es una rama nueva en cada repositorio, con su propia sesión de zellij, que se abre en un tab de la ventana del workspace. Su trabajo vuelve a la copia principal con git, a mano.

## Requirements

### Requirement: Crear un worktree
`yoby worktree create <ws> <nombre>` SHALL crear, en cada repositorio del proyecto, que MUST estar clonado en `repositories/`, un worktree en `worktrees/<nombre>/<repo>` con una rama nueva `<nombre>` que parte del commit actual de la copia principal, sin fetch ni push. En cada repositorio SHALL escribir la marca de la rama para ese worktree antes de crear la rama, así una rama creada por yoby nunca queda sin marca. Si falla en un repositorio, MUST deshacer lo que creó en los demás.

#### Scenario: Dos repositorios
- **WHEN** `api-fix` tiene `api` en `main` y `web` en `develop`, y el usuario ejecuta `yoby worktree create api-fix fix-login`
- **THEN** existen `worktrees/fix-login/api` y `worktrees/fix-login/web`, en ramas `fix-login` que parten de `main` y de `develop`

#### Scenario: Proyecto sin repositorios
- **WHEN** el proyecto de `notas` no tiene repositorios y el usuario ejecuta `yoby worktree create notas borrador`
- **THEN** el comando falla con código 1 y `worktree.no_repositories`, y no crea nada

#### Scenario: Falta el clon de un repositorio
- **WHEN** el proyecto de `api-fix` declara `api` y `web`, falta `repositories/api`, y el usuario ejecuta `yoby worktree create api-fix fix-login`
- **THEN** el comando falla con código 1 y `worktree.missing_repository`, nombra `api`, sugiere `yoby open api-fix`, y no marca ni crea nada

#### Scenario: Repositorio sin commits
- **WHEN** `web` no tiene ningún commit y el usuario ejecuta `yoby worktree create api-fix fix-login`
- **THEN** el comando falla con código 1 y `worktree.empty_repository`, nombra `web`, y no crea nada en ningún repositorio

#### Scenario: Falla en un repositorio
- **WHEN** `web` está dañado y el usuario ejecuta `yoby worktree create api-fix fix-login`
- **THEN** el comando falla con código 1 y no queda `worktrees/fix-login/` ni la rama `fix-login` en `api`

### Requirement: Nombre del worktree
El nombre SHALL seguir las reglas de los identificadores del catálogo. Un nombre inválido MUST fallar con `worktree.invalid_name`; un worktree que ya existe, con `worktree.exists`; y una rama `<nombre>` que ya existe en algún repositorio sin la marca de ese worktree, o una rama que impide crearla (como `<nombre>/otra`), con `worktree.branch_exists`, nombrando el repositorio y la rama. En todos los casos, con código 1 y sin crear nada.

#### Scenario: La rama ya existe
- **WHEN** `web` ya tiene una rama `fix-login` creada a mano y el usuario ejecuta `yoby worktree create api-fix fix-login`
- **THEN** el comando falla con código 1 y `worktree.branch_exists`, nombra `web`, y no crea nada

#### Scenario: Rama que ocupa el nombre como prefijo
- **WHEN** `api` tiene una rama `fix-login/otra`, que impide crear `fix-login`, y el usuario ejecuta `yoby worktree create api-fix fix-login`
- **THEN** el comando falla con código 1 y `worktree.branch_exists`, nombra `api` y la rama `fix-login/otra`, y no crea nada

### Requirement: Git de la imagen para los worktrees
`yoby worktree create` MUST comprobar que la imagen del workspace admite worktrees relativos antes de crear nada. Si no los admite, MUST fallar con código 1 y `worktree.git_incompatible`, indicando `yoby experience upgrade <ws>`, sin crear ramas ni worktrees ni cambiar el formato de los repositorios.

#### Scenario: Imagen anterior a los worktrees relativos
- **WHEN** `api-fix` usa una experiencia con Git 2.47 y el usuario ejecuta `yoby worktree create api-fix fix-login`
- **THEN** el comando falla con código 1 y `worktree.git_incompatible`, y ningún repositorio cambia

### Requirement: Restos de un worktree incompleto
Un worktree del que quedan solo algunas de sus partes (carpetas, ramas marcadas para él o marcas sin rama) SHALL listarse como incompleto, y `yoby worktree delete` SHALL terminar de quitarlo. `yoby worktree create` con ese nombre MUST fallar con `worktree.exists` hasta que se borre. Una rama sin la marca de yoby MUST NOT tratarse nunca como resto. Una carpeta `worktrees/<nombre>/<repo>` que no es un worktree completo de un repositorio marcado para `<nombre>` (por ejemplo, con un `.git` a medias) SHALL contar como resto, y sus entradas como trabajo en riesgo, así que borrarla exige el nombre. Al quitarla, yoby SHALL quitar solo los registros de worktree de ese repositorio que apuntan a esa carpeta, sin tocar los demás. Un registro sin un vínculo utilizable MUST NOT borrarse, y no impide dar el borrado por completo. Si Git no deja borrar la rama por ese registro, MUST fallar con código 1 y `worktree.diverged`, nombrándolo, sin haber perdido nada.

#### Scenario: Corte al crear
- **WHEN** `yoby worktree create api-fix fix-login` se cortó después de crear la rama `fix-login` en `api` y antes de su carpeta, y el usuario ejecuta `yoby worktree list api-fix`
- **THEN** la lista muestra `fix-login` como incompleto, y `yoby worktree delete api-fix fix-login` quita la rama y su marca

#### Scenario: Corte a mitad del checkout
- **WHEN** `yoby worktree create api-fix fix-login` se cortó mientras Git creaba `worktrees/fix-login/api`, y el usuario ejecuta `yoby worktree delete api-fix fix-login`
- **THEN** la revisión muestra las entradas de esa carpeta como trabajo en riesgo y exige escribir `fix-login`, y al confirmar no quedan la carpeta, su registro en `api`, la rama ni su marca

#### Scenario: Corte antes de la rama
- **WHEN** `yoby worktree create api-fix fix-login` se cortó después de marcar `fix-login` en `api` y antes de crear la rama
- **THEN** la lista muestra `fix-login` como incompleto, y `yoby worktree delete api-fix fix-login` quita la marca

### Requirement: Formato de la raíz con worktrees
Antes de crear el primer worktree en una raíz de formato 1, `yoby worktree create` SHALL declarar el formato 2 en esa raíz, para que un yoby que no conoce los worktrees no la use y no borre un workspace sin revisarlos. Un yoby con formato 2 SHALL seguir aceptando las raíces de formato 1.

#### Scenario: Primer worktree
- **WHEN** la raíz del target declara el formato 1 y el usuario crea el primer worktree
- **THEN** la raíz declara el formato 2, y un yoby que solo conoce el formato 1 falla en esa raíz con `target.format_unsupported` sin modificar nada

### Requirement: Estado del contenedor para los worktrees
`worktree create`, `list` y `delete` SHALL funcionar con el contenedor apagado o sin crear. `attach --worktree` y `worktree open` SHALL necesitar el contenedor en marcha y listo, como `attach`, y si no lo está MUST fallar con código 1 y `workspace.not_running`, sugiriendo `yoby open <ws>`, sin abrir ningún tab. Un contenedor que no es del workspace MUST hacer fallar todos los comandos de worktrees con `workspace.foreign_container`, sin tocarlo.

#### Scenario: Crear con el contenedor apagado
- **WHEN** el contenedor de `api-fix` está detenido, se creó con la carpeta de worktrees, y el usuario ejecuta `yoby worktree create api-fix fix-login`
- **THEN** el comando termina con código 0 y el contenedor sigue detenido

#### Scenario: Conectarse con el contenedor apagado
- **WHEN** el contenedor de `api-fix` está detenido y el usuario ejecuta `yoby attach api-fix --worktree fix-login`
- **THEN** el comando falla con código 1 y `workspace.not_running`

#### Scenario: Abrir con el contenedor apagado
- **WHEN** el contenedor de `api-fix` está detenido y el usuario ejecuta `yoby worktree open api-fix fix-login`
- **THEN** el comando falla con código 1 y `workspace.not_running`, y no se abre ningún tab

### Requirement: Contenedor anterior al montaje de worktrees
`worktree create` MUST verificar que, si el workspace tiene un contenedor, monte con escritura la carpeta `worktrees/` del workspace en `/workspace/worktrees`. `open` y `attach` MUST comprobar lo mismo al reutilizar un contenedor si hay worktrees. Si el montaje falta o es incorrecto, MUST fallar con código 1 y `worktree.needs_recreate`, indicando `yoby open <ws> --recreate`, sin recrear nada por su cuenta. Con lanes y worktrees a la vez, las comprobaciones de las lanes van primero y conservan sus errores.

#### Scenario: Contenedor viejo
- **WHEN** el contenedor de `api-fix` se creó sin la carpeta de worktrees y el usuario ejecuta `yoby worktree create api-fix fix-login`
- **THEN** el comando falla con `worktree.needs_recreate`, sugiere `yoby open api-fix --recreate`, y no crea nada

#### Scenario: Montaje incorrecto con worktrees
- **WHEN** `api-fix` tiene el worktree `fix-login` y su contenedor monta `/workspace/worktrees` en solo lectura
- **THEN** `open` sin `--recreate` y `attach` fallan con `worktree.needs_recreate` sin reutilizar ni recrear el contenedor

### Requirement: Imagen compatible con los worktrees existentes
Si el workspace tiene worktrees y ninguna lane, `open` y `attach` MUST fallar con código 1 y `worktree.git_incompatible` cuando la imagen registrada o la observada no admite worktrees relativos (con lanes, el error es el de las lanes), y `experience upgrade` y `experience rollback` MUST rechazar ese destino con `experience.image_incompatible`, como con las lanes.

#### Scenario: Volver a una imagen sin worktrees relativos
- **WHEN** `api-fix` tiene el worktree `fix-login` y el usuario ejecuta `yoby experience rollback api-fix` hacia una imagen con Git 2.47
- **THEN** el comando falla con código 1 y `experience.image_incompatible`, y conserva el registro y el contenedor

### Requirement: Listar los worktrees
`yoby worktree list <ws>` SHALL listar los worktrees del workspace con sus repositorios, su rama, si están completos y si su sesión de zellij está viva (esto último solo con el contenedor en marcha). Con `--json` SHALL dar lo mismo como datos.

#### Scenario: Un worktree con sesión viva
- **WHEN** `fix-login` existe y su tab está abierto, y el usuario ejecuta `yoby worktree list api-fix --json`
- **THEN** la salida trae `fix-login` completo, con `api` y `web`, la rama `fix-login` y la sesión viva

### Requirement: Conectarse a un worktree
`yoby attach <ws> --worktree <nombre>` SHALL conectar la terminal a la sesión de zellij propia del worktree, en `worktrees/<nombre>/<repo-principal>`, y crearla si no existe. Esa sesión MUST ser distinta de la del workspace y de la de cualquier otro worktree, y cerrar la terminal MUST NOT terminarla. Como `attach`, SHALL sostener el agente SSH del perfil y exigir una terminal (`terminal.required`), y con `--json` o junto con `--lane` MUST fallar con código 2 antes de hacer nada.

#### Scenario: Volver a un worktree
- **WHEN** el usuario cierra el tab de `fix-login` y ejecuta otra vez `yoby attach api-fix --worktree fix-login`
- **THEN** vuelve a la misma sesión, con los mismos paneles

#### Scenario: Worktree que no existe
- **WHEN** el usuario ejecuta `yoby attach api-fix --worktree nada`
- **THEN** el comando falla con código 1 y `worktree.not_found`

#### Scenario: Sin terminal
- **WHEN** el usuario ejecuta `yoby attach api-fix --worktree fix-login` con la entrada estándar redirigida desde `/dev/null`
- **THEN** el comando falla con código 1 y `terminal.required`

#### Scenario: Con --json
- **WHEN** el usuario ejecuta `yoby attach api-fix --worktree fix-login --json`
- **THEN** el comando falla con código 2 y no se conecta

### Requirement: Exclusión al conectarse a un worktree
`attach --worktree` SHALL tomar el candado del workspace mientras comprueba el worktree y prepara su sesión, y soltarlo antes de conectar la terminal. Si otro comando lo tiene, MUST fallar con código 1 y `workspace.busy`.

#### Scenario: Conectarse mientras se borra
- **WHEN** `yoby worktree delete api-fix fix-login` espera la confirmación con el candado tomado y el usuario ejecuta `yoby attach api-fix --worktree fix-login` en otro host
- **THEN** el segundo comando falla con código 1 y `workspace.busy`

### Requirement: Abrir un worktree en la ventana
`yoby worktree open <ws> <nombre>` SHALL abrir, en la ventana de kitty del workspace, un tab `<nombre>` que corre `yoby attach <ws> --worktree <nombre>`, o enfocarlo si ya existe. Con ghostty SHALL abrir una ventana aparte con la clase del workspace y el título `yoby · <ws> · <nombre>`, que no cuenta como ventana principal. Con kitty y sin una ventana del workspace con socket, MUST fallar con código 1 y `worktree.no_window`.

#### Scenario: Ya abierto
- **WHEN** el tab `fix-login` ya está en la ventana de `api-fix` y el usuario ejecuta `yoby worktree open api-fix fix-login`
- **THEN** no se abre otro tab y el de `fix-login` queda con el foco

#### Scenario: Sin ventana
- **WHEN** la terminal es kitty, la ventana de `api-fix` está cerrada y el usuario ejecuta `yoby worktree open api-fix fix-login`
- **THEN** el comando falla con código 1 y `worktree.no_window`, y sugiere `yoby open api-fix`

### Requirement: Atajos en el tab de un worktree
Para `yoby send`, `yoby view` y `yoby receive` lanzados desde la ventana de kitty del workspace, el tab de un worktree enfocado SHALL contar como una ventana de lane: `send` no escribe en la sesión principal y `view` falla como en una lane. `receive` rechaza las rutas relativas, como fija «Rutas señaladas». yoby SHALL reconocer el tab enfocado por el socket de la ventana.

#### Scenario: Enviar desde el tab de un worktree
- **WHEN** la sesión principal de `api-fix` tiene un cliente, el usuario está en el tab `fix-login` y pulsa el atajo de `yoby send` con un archivo copiado
- **THEN** las rutas quedan en el portapapeles del host y no se escriben en la sesión principal

### Requirement: Trabajo en riesgo al borrar un worktree
Al borrar un worktree SHALL considerarse en riesgo lo que se perdería: en cada checkout del worktree, los cambios sin commitear (con los archivos sin rastrear y los que ocultan la configuración o el índice), una operación de Git a medias, y los commits de su rama `<nombre>` que no están en ninguna rama remota ni en otra rama local. Los stashes, que son del repositorio, MUST NOT contarse. Un checkout que no se puede revisar entero SHALL contar como riesgo. Las entradas ignoradas por Git, que `git worktree remove` borra, SHALL mostrarse en la revisión contadas como en `workspace delete`, sin contarlas como riesgo.

#### Scenario: Commit sin subir
- **WHEN** `api` tiene en `fix-login` un commit que no está en ningún remoto ni en otra rama, y el usuario ejecuta `yoby worktree delete api-fix fix-login`
- **THEN** la revisión informa ese commit en `api` y exige escribir `fix-login`

#### Scenario: Archivo ignorado en un worktree
- **WHEN** lo único que tiene `worktrees/fix-login/api` fuera de Git es un `.env` ignorado, y el usuario ejecuta `yoby worktree delete api-fix fix-login`
- **THEN** la revisión indica una entrada ignorada en `api` y pide un sí o no

#### Scenario: Rama ya integrada
- **WHEN** el usuario hizo merge de `fix-login` en `main` en todos los repos, y no hay cambios sin commitear
- **THEN** la revisión no informa riesgo y pide un sí o no

### Requirement: Worktree que no coincide con lo que creó yoby
Antes de borrar, yoby SHALL comprobar en cada repositorio que la carpeta `worktrees/<nombre>/<repo>` esté registrada en Git como worktree de ese repositorio y siga en su rama marcada `<nombre>`. Si un checkout cambió de rama o quedó en HEAD separado, si la rama está en otro checkout, o si la carpeta del worktree tiene entradas que no son sus repositorios, MUST fallar con código 1 y `worktree.diverged`, nombrando qué no coincide, sin modificar nada.

#### Scenario: Cambió de rama
- **WHEN** en `worktrees/fix-login/web` el usuario hizo `git switch main` y ejecuta `yoby worktree delete api-fix fix-login`
- **THEN** el comando falla con código 1 y `worktree.diverged`, nombra `web` y su rama, y no borra nada

### Requirement: Borrar un worktree
`yoby worktree delete <ws> <nombre>` SHALL revisar el worktree, pedir la confirmación con las reglas de `workspace delete` (un sí o no sin riesgo, el nombre exacto del worktree si lo hay, `--yes` y `--discard-work <nombre>`), y tomar el candado del workspace desde la revisión hasta el final. Después SHALL terminar su sesión de zellij y quitar sus worktrees, sus ramas marcadas y su carpeta.

#### Scenario: Sin trabajo en riesgo
- **WHEN** `fix-login` no tiene trabajo en riesgo y el usuario responde que sí
- **THEN** no quedan `worktrees/fix-login/`, las ramas `fix-login` ni su sesión

#### Scenario: Responder sí con riesgo
- **WHEN** `api` tiene un commit en `fix-login` que no está en ningún remoto y el usuario escribe `s`
- **THEN** el comando falla con `worktree.delete_cancelled` y nada cambia

#### Scenario: Sin preguntar
- **WHEN** `fix-login` tiene un archivo sin commitear y se ejecuta `yoby worktree delete api-fix fix-login --yes --json`
- **THEN** falla con código 1 y `worktree.unsaved_work`, `error.details` trae la revisión, y nada cambia

### Requirement: Trabajo que aparece después de la revisión del worktree
Si el borrado se confirmó sin trabajo en riesgo, yoby SHALL terminar la sesión del worktree, esperar a que haya terminado y revisar otra vez antes de quitar nada. Si entonces hay trabajo en riesgo o la revisión queda incompleta, MUST fallar con código 1 y `worktree.unsaved_work`, informarlo y conservar todo, salvo la sesión ya terminada.

#### Scenario: Un agente escribe durante la confirmación
- **WHEN** la revisión de `fix-login` no encontró riesgo, un agente crea `nuevo.go` en `worktrees/fix-login/api` antes de que el usuario responda, y el usuario responde que sí
- **THEN** el comando falla con `worktree.unsaved_work`, informa el archivo, y `nuevo.go` sigue ahí

### Requirement: Borrado de un worktree interrumpido
Si `yoby worktree delete` falla o se corta después de confirmar, repetir el borrado SHALL completarlo, revisando y confirmando otra vez lo que queda. Si ya falta alguna de sus partes, `yoby worktree list` SHALL mostrarlo como incompleto; si el corte fue antes de quitar nada, el worktree sigue completo.

#### Scenario: Corte después del último checkout
- **WHEN** el borrado de `fix-login` se cortó después de quitar los dos checkouts y antes de borrar las ramas, y el usuario repite el comando
- **THEN** el comando quita las ramas marcadas `fix-login`, termina con código 0 y no queda nada de `fix-login`

### Requirement: Git de los worktrees en el contenedor desechable
Todo el Git de `yoby worktree` y de `yoby workspace repos` sobre los repositorios y los worktrees SHALL correr en el contenedor desechable con la imagen del workspace, como el de las lanes. Si ese contenedor no puede correr, el comando MUST fallar con código 1, sin modificar nada.

#### Scenario: Falta la imagen
- **WHEN** la imagen de la experiencia de `api-fix` no está en Docker y el usuario ejecuta `yoby worktree create api-fix fix-login`
- **THEN** el comando falla con código 1 y no crea nada

### Requirement: Exclusión al crear un worktree
`yoby worktree create` SHALL tomar el candado del workspace. Si otro comando lo tiene, MUST fallar con código 1 y `workspace.busy` sin modificar nada.

#### Scenario: Workspace ocupado
- **WHEN** `yoby experience upgrade api-fix --yes` tiene el candado y el usuario ejecuta `yoby worktree create api-fix fix-login`
- **THEN** el comando falla con código 1 y `workspace.busy`

### Requirement: Worktrees en un target remoto
Los comandos de worktrees y `attach --worktree` SHALL funcionar igual en un workspace de un target remoto.

#### Scenario: Crear en remoto
- **WHEN** `api-fix` está en el target remoto `server` y el usuario ejecuta `yoby worktree create api-fix fix-login`
- **THEN** existen los worktrees de `fix-login` en la carpeta de `api-fix` en `server`
