## ADDED Requirements

### Requirement: Cerrar las ventanas al apagar
`yoby workspace stop <ws>`, también desde el manager, SHALL cerrar después las ventanas de `<ws>` abiertas en este host: la principal con su control y sus reenvíos, las abiertas con `--new-window` y las ventanas aparte de los reenvíos, también si el contenedor ya estaba apagado. `yoby workspace delete <ws>` SHALL cerrarlas al terminar de borrar, y MUST NOT cerrarlas si no se confirmó. Las de kitty SHALL cerrarse por su control remoto, solo las de una ventana del SO con la clase del workspace; con Hyprland, las demás de esa clase, terminando su proceso solo si es su única ventana y yoby lo lanzó para ese workspace. MUST NOT terminar la terminal desde la que corre el propio comando, ni cerrar ninguna otra ventana: un proceso con varias ventanas queda abierto, porque una ventana nueva de ghostty hereda la clase, y el comando lo avisa. Las ventanas en otro host MUST NOT cerrarse. Si no puede cerrarlas, o no puede listar las ventanas del escritorio, el comando SHALL terminar igual con código 0 y avisarlo; MUST NOT avisar que cerró ventanas si no había ninguna. El manager SHALL mostrar esos avisos y, con un workspace ya apagado cuya ventana sigue abierta en este host, SHALL ofrecer apagarlo para cerrarla ([ADR-0045](../../../docs/adr/0045-control-del-workspace.md)).

#### Scenario: Apagar cierra el control y los reenvíos
- **WHEN** la ventana de kitty de `api` tiene el control y un panel de reenvío, y el usuario apaga `api` desde el manager
- **THEN** el contenedor se detiene y la ventana de `api` se cierra entera, con su control y su reenvío, que borra su registro

#### Scenario: Una terminal compartida
- **WHEN** una ventana de ghostty de un reenvío de `api` pertenece al mismo proceso que otra ventana de ghostty que no es de yoby, y el usuario apaga `api`
- **THEN** ninguna de las dos se cierra, y la salida avisa que esa terminal quedó abierta

#### Scenario: Una ventana del usuario en la instancia de kitty
- **WHEN** el usuario abrió una ventana del SO nueva desde la ventana de kitty de `api`, y apaga `api`
- **THEN** se cierra la ventana de `api` y la suya queda abierta

#### Scenario: Ya estaba apagado
- **WHEN** el contenedor de `api` está detenido pero su ventana sigue abierta con el control, y el usuario ejecuta `yoby workspace stop api`
- **THEN** la ventana se cierra y la salida dice que ya estaba apagado y que se cerraron sus ventanas en este host

### Requirement: Estado de los repos
`yoby workspace repos <ws>` SHALL mostrar, sin modificar nada y sin necesitar el contenedor en marcha, cada checkout de `repositories/` y de `worktrees/` con su rama actual (o HEAD separado), sus cambios sin commitear y los commits sin subir de esa rama o de ese HEAD. Por repositorio SHALL mostrar además las otras ramas locales con commits sin subir y sus stashes. Con `--json` SHALL dar lo mismo como datos.

#### Scenario: Repos y un worktree
- **WHEN** `api` está en `main` con un archivo sin commitear, el worktree `fix-login` de `api` tiene un commit sin subir en `fix-login`, y el usuario ejecuta `yoby workspace repos api-fix --json`
- **THEN** la salida trae el checkout `api` en `main` con un cambio y sin commits sin subir, y el checkout `fix-login/api` en `fix-login` con un commit sin subir

#### Scenario: Stash y otra rama
- **WHEN** `api` tiene un stash y una rama `vieja` con un commit sin subir que ningún checkout tiene activa
- **THEN** la salida trae, en el repositorio `api`, el stash y la rama `vieja` con su commit, y no los atribuye a ningún checkout

#### Scenario: Contenedor apagado
- **WHEN** el contenedor de `api-fix` está detenido y el usuario ejecuta `yoby workspace repos api-fix`
- **THEN** el comando termina con código 0 y muestra los repos

#### Scenario: No se pudo revisar
- **WHEN** `repositories/api/.git` está dañado y el usuario ejecuta `yoby workspace repos api-fix`
- **THEN** la salida informa que `api` no se pudo revisar, sin darlo por limpio

## MODIFIED Requirements

### Requirement: Apagar un workspace que no está en marcha
Si el contenedor del workspace ya está detenido o no existe, `yoby workspace stop` SHALL terminar con código 0, sin modificar nada salvo cerrar sus ventanas en este host, e informar cuál de los dos casos encontró.

#### Scenario: Ya estaba apagado
- **WHEN** el contenedor de `api-fix` está detenido y el usuario ejecuta `yoby workspace stop api-fix`
- **THEN** el comando termina con código 0 e informa que ya estaba apagado

### Requirement: Conectarse a un workspace en marcha
`yoby attach <ws>` SHALL comprobar el catálogo, `local.toml`, el workspace, su target, la terminal interactiva y Docker. Sin `--lane` ni `--worktree`, SHALL conectar a la sesión principal, creándola si falta. Con `--lane`, SHALL conectar solo a la sesión viva de la lane. Con `--worktree`, SHALL conectar a la sesión del worktree, creándola si falta, como fijan los requisitos de los worktrees. `--lane` y `--worktree` son excluyentes. Si el contenedor del proyecto de Compose no está listo, MUST fallar con código 1 y `workspace.not_running`, sugerir `yoby open <ws>` o `yoby lane open <ws> <nombre>` y MUST NOT arrancarlo. Al desconectarse, termina con código 0.

#### Scenario: Contenedor detenido
- **WHEN** el contenedor de `api-fix` no está en marcha y el usuario ejecuta `yoby attach api-fix` en una terminal
- **THEN** el comando falla con código 1, `error.code` vale `workspace.not_running` y el mensaje sugiere `yoby open api-fix`

#### Scenario: Contenedor arrancando
- **WHEN** el contenedor de `api-fix` está en marcha pero todavía ajusta su usuario, y el usuario ejecuta `yoby attach api-fix` en una terminal
- **THEN** el comando falla con código 1, `error.code` vale `workspace.not_running` y no ejecuta nada en el contenedor

#### Scenario: Volver a la sesión
- **WHEN** el usuario dejó un proceso corriendo en la sesión de `api-fix`, cerró la ventana y ejecuta `yoby attach api-fix`
- **THEN** está otra vez en la misma sesión, con el proceso todavía corriendo

#### Scenario: Desconectarse
- **WHEN** el usuario está conectado con `yoby attach api-fix` y se desconecta de la sesión de zellij
- **THEN** `yoby attach` termina con código 0 y el contenedor y la sesión siguen en marcha

#### Scenario: Conectarse a una lane con el contenedor detenido
- **WHEN** el contenedor de `api-fix` está detenido y el usuario ejecuta `yoby attach api-fix --lane fix-login`
- **THEN** falla con código 1 y `workspace.not_running`, sugiere `yoby lane open api-fix fix-login` y deja el contenedor detenido

#### Scenario: Conectarse a un worktree
- **WHEN** el contenedor de `api-fix` está en marcha y el usuario ejecuta `yoby attach api-fix --worktree fix-login` en una terminal
- **THEN** está en la sesión de `fix-login`, distinta de la sesión principal de `api-fix`

### Requirement: Compatibilidad de los repositorios con lanes
Los comandos `lane` y `attach --lane` MUST comprobar que la imagen que ejecuta su Git admite worktrees relativos. `lane open` MUST verificar la imagen seleccionada y la observada si reutiliza un contenedor, antes de arrancar o conectar. `open` y `attach` MUST verificar la imagen que usarán si un repo ya usa el formato relativo. Ante incompatibilidad MUST devolver código 1 y `lane.git_incompatible`, e indicar cómo actualizar la experiencia o recrear el contenedor. La excepción es `open` y `attach` cuando el workspace tiene worktrees y ninguna lane: entonces el código es `worktree.git_incompatible`, con la misma comprobación de la imagen seleccionada y de la observada.

#### Scenario: Imagen anterior al soporte de lanes
- **WHEN** un workspace conserva una experiencia con Git 2.47 y el usuario intenta abrir su primera lane
- **THEN** el diagnóstico `lane.git_incompatible` indica que debe actualizar la experiencia y el comando no arranca el workspace ni cambia ramas, worktrees o el formato de los repositorios

#### Scenario: Experiencia incompatible seleccionada después de usar lanes
- **WHEN** `open` va a crear o recrear el contenedor con una experiencia sin Git compatible, un repositorio ya usa worktrees relativos y el workspace tiene lanes o no tiene worktrees
- **THEN** falla con `lane.git_incompatible` e indica `yoby experience upgrade <ws>` antes de usar la imagen

#### Scenario: Imagen observada antigua y registro compatible
- **WHEN** un repo ya usa el formato relativo, el workspace tiene lanes o no tiene worktrees, el contenedor observado usa Git antiguo y el registro apunta a una imagen compatible
- **THEN** `open` sin `--recreate`, `attach` y `lane open` fallan con `lane.git_incompatible` e indican `yoby open <ws> --recreate`
- **AND** el contenedor y el registro quedan intactos

#### Scenario: Git del target antiguo con un repositorio ya convertido
- **WHEN** Git en el target es 2.47, la imagen del workspace admite worktrees relativos y se ejecuta un comando `lane` o `attach --lane` sobre un workspace con un repo de formato relativo
- **THEN** el comando no falla por la versión de Git del target

#### Scenario: Imagen observada antigua con un worktree
- **WHEN** `api-fix` tiene el worktree `fix-login` y ninguna lane, su contenedor usa Git 2.47 y el registro apunta a una imagen compatible
- **THEN** `open` sin `--recreate` y `attach` fallan con `worktree.git_incompatible` e indican `yoby open api-fix --recreate`, y el contenedor y el registro quedan intactos

### Requirement: Aperturas simultáneas
`yoby open`, `lane open` y `lane close` MUST usar la misma exclusión por workspace que los cambios de experiencia. Si otro de esos comandos ya está mutando ese workspace, el siguiente MUST fallar con código 1 y `workspace.busy`, sin modificar nada. El mismo workspace es el mismo proyecto de compose, aunque lo abran dos raíces de yoby distintas. Ir a la ventana abierta sin preparar el workspace no toma la exclusión. Si a la ventana le falta el tab del workspace y `open` hace el arranque normal para abrirlo, MUST tomar la misma exclusión que cualquier otra apertura.

#### Scenario: Dos aperturas a la vez
- **WHEN** un `yoby open api-fix` está en curso y el usuario ejecuta otro `yoby open api-fix`
- **THEN** el segundo falla con código 1 y `error.code` vale `workspace.busy`

#### Scenario: Dos raíces a la vez
- **WHEN** un `yoby open api-fix` de una raíz de yoby está en curso y el mismo usuario ejecuta `yoby open api-fix` desde otra raíz, con otro `this_target`
- **THEN** el segundo falla con código 1 y `error.code` vale `workspace.busy`

#### Scenario: Una actualización y el cierre de una lane
- **WHEN** una actualización con `--yes` tiene el candado del workspace y se ejecuta `lane close`
- **THEN** falla con `workspace.busy` y conserva los worktrees y la sesión

#### Scenario: Ir a la ventana durante una actualización
- **WHEN** en Hyprland hay una ventana de `api-fix` con el tab del workspace, una actualización con `--yes` tiene el candado del workspace, y el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana de `api-fix` queda enfocada y el comando termina con código 0

#### Scenario: Recuperar el tab durante una actualización
- **WHEN** en Hyprland la ventana de `api-fix` quedó solo con el control, su socket responde, una actualización con `--yes` tiene el candado del workspace y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1 y `workspace.busy`, sin arrancar el contenedor ni abrir el tab del workspace

### Requirement: Estructura del workspace
`yoby workspace create` SHALL crear, con el usuario del target y permisos `700` si faltan, la raíz y, en `user/`, `mise/`, `profile/`, `agents/`, `home/` e `identity-home/`, `identities/` y `ssh-agents/` con su `<perfil>/`. SHALL crear `workspaces/<id>/` con `.yoby/`, `repositories/`, `lanes/`, `worktrees/`, `inbox/`, `sandbox/`, `state/`, `mise/`, `services/`, `home/`, `git/` y `ssh/`. Si otros usuarios acceden a una raíz existente, también por un enlace simbólico, MUST fallar sin modificar nada.

#### Scenario: Primera vez en la máquina
- **WHEN** la raíz de yoby no existe y el usuario crea un workspace
- **THEN** la raíz existe con permisos `700` y el workspace tiene sus doce carpetas, incluidas `lanes/`, `worktrees/`, `home/`, `git/` y `ssh/`
- **AND** existen `user/mise/`, `user/profile/`, `user/agents/`, `user/home/` y `user/identity-home/<perfil>/`

#### Scenario: Raíz accesible por otros
- **WHEN** la raíz de yoby existe con permisos `755`
- **THEN** el comando falla con código 1, indica la raíz y sus permisos, y no crea nada

### Requirement: Estructura verificada antes de cada arranque
Antes de levantar el contenedor, `yoby open` SHALL crear lo que falte de la estructura del workspace, con las mismas carpetas y permisos que `yoby workspace create`, y MUST fallar sin modificar nada si la raíz es accesible por otros usuarios. MUST NOT borrar ni cambiar el contenido que ya existe, salvo los archivos que yoby genera en cada apertura: `git/config`, `ssh/known_hosts` y `ssh/yoby.conf`.

#### Scenario: Carpeta del workspace borrada
- **WHEN** `api-fix` existe en el catálogo pero no existe `<raíz>/workspaces/api-fix/`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el workspace tiene sus doce carpetas, sus repositorios clonados y su contenedor en marcha

#### Scenario: Contenido existente
- **WHEN** `sandbox/` tiene archivos y el usuario ejecuta `yoby open api-fix`
- **THEN** los archivos de `sandbox/` siguen iguales

#### Scenario: Workspace creado antes de las lanes
- **WHEN** un workspace existente carece de `lanes/` y se abre
- **THEN** yoby crea `lanes/` con los permisos de la estructura del workspace y conserva el contenido existente de las demás carpetas

#### Scenario: Workspace creado antes de las carpetas persistentes
- **WHEN** un workspace existente carece de `home/` y `git/`, y se abre
- **THEN** yoby crea `home/`, `git/` y `user/home/` con los permisos de la estructura, y conserva el contenido existente de las demás carpetas

#### Scenario: Workspace creado antes de las claves
- **WHEN** un workspace existente carece de `ssh/` y se abre
- **THEN** yoby crea `ssh/` con sus dos archivos, y conserva el contenido existente de las demás carpetas

#### Scenario: Workspace creado antes de los worktrees
- **WHEN** un workspace existente carece de `worktrees/` y se abre
- **THEN** yoby crea `worktrees/` con los permisos de la estructura, y conserva el contenido existente de las demás carpetas

### Requirement: Montajes del workspace
El contenedor SHALL montar solo: `repositories/`, `lanes/`, `worktrees/`, `inbox/` y `sandbox/` en `/workspace/<carpeta>`; `state/` en `/persistent/state`; `user/ssh-agents/<perfil>/` en `/run/yoby/agent`, con `SSH_AUTH_SOCK=/run/yoby/agent/agent.sock`; en solo lectura, `git/` en `/etc/yoby/git` y `ssh/` en `/etc/ssh/ssh_config.d`; las capas de mise; los agentes, y cada carpeta persistente del perfil.

#### Scenario: Montajes exactos
- **WHEN** el perfil no declara carpetas persistentes y se crea el contenedor de `api-fix`
- **THEN** sus montajes son exactamente esos nueve, los tres de las capas de mise y los dos de los agentes, y `SSH_AUTH_SOCK` vale `/run/yoby/agent/agent.sock`

#### Scenario: Montajes con carpetas persistentes
- **WHEN** el perfil declara `"~/.local/share/nvim" = "user"` y `"~/.local/state/nvim" = "workspace"`, y se crea el contenedor de `api-fix`
- **THEN** además de los anteriores, `<raíz>/user/home/.local/share/nvim` está montada con escritura en `~/.local/share/nvim` y `<raíz>/workspaces/api-fix/home/.local/state/nvim`, en `~/.local/state/nvim`

#### Scenario: Contenedor creado antes del montaje de claves
- **WHEN** el contenedor de `api-fix` se creó sin el montaje de `ssh/` y el usuario ejecuta `yoby open api-fix`
- **THEN** el resultado incluye el aviso de contenedor desactualizado, y después de `yoby open api-fix --recreate` el contenedor tiene el montaje

#### Scenario: Contenedor creado antes del montaje de worktrees
- **WHEN** el contenedor de `api-fix` se creó sin el montaje de `worktrees/`, `api-fix` no tiene worktrees, y el usuario ejecuta `yoby open api-fix`
- **THEN** el resultado incluye el aviso de contenedor desactualizado, y después de `yoby open api-fix --recreate` el contenedor tiene el montaje

### Requirement: Git de yoby sobre los repositorios expuestos
Un repositorio está expuesto desde que está en `repositories/`, en `lanes/` o en `worktrees/`. Sobre un repositorio expuesto, yoby MUST NOT ejecutar Git en el target ni seguir en el target una ruta que salga de su contenido. En el target solo SHALL hacer lecturas ancladas y acotadas y escrituras ancladas de la estructura. Lo demás SHALL hacerlo en un contenedor de Git desechable. Ningún comando definido por la configuración, los atributos o los archivos `.git` de esos repositorios MUST ejecutarse en el target.

#### Scenario: Filtro plantado desde el contenedor
- **WHEN** desde el contenedor se define en `repositories/api` un filtro `smudge` y `clean` para `*.txt`, la lane agrega un `.gitattributes` que lo usa, y el usuario ejecuta `lane apply`
- **THEN** ninguno de los comandos del filtro se ejecuta en el target

#### Scenario: Driver de merge plantado
- **WHEN** desde el contenedor se define un `merge.<driver>.driver` que los atributos del repo asignan a un archivo en conflicto, y el usuario ejecuta `lane diff`
- **THEN** el comando del driver no se ejecuta en el target

#### Scenario: Worktree de lane redirigido
- **WHEN** desde el contenedor se reescribe el `.git` de `lanes/fix-login/api` para que apunte a un directorio con una configuración plantada, y el usuario ejecuta `lane list`
- **THEN** ningún comando de esa configuración se ejecuta en el target

#### Scenario: Registro de worktree redirigido al deshacer
- **WHEN** `lane open` falla después de crear `lanes/fix-login/api`, y desde el contenedor se reescribió su `.git` para que apunte fuera de `repositories/api/.git/worktrees/`
- **THEN** yoby no lee, renombra ni borra nada fuera de ese registro, y no toca nada del target fuera de `repositories/` y `lanes/`

#### Scenario: Origen local dentro de un workspace
- **WHEN** el proyecto declara un repo cuya URL es una ruta local dentro de `workspaces/` y el usuario ejecuta `yoby workspace create`
- **THEN** el comando falla con código 1 y `workspace.plan_failed` antes de ejecutar Git sobre ese origen

### Requirement: Contenedor de Git desechable
El contenedor de Git SHALL usar la imagen del workspace, sin red y con el usuario dueño de la raíz de yoby. Del target SHALL montar solo `repositories/`, `lanes/` y `worktrees/`, cada uno si existe y en su misma ruta, y el binario de yoby en solo lectura. MUST NOT montar nada más del target. SHALL eliminarse al terminar el comando, también si yoby muere. Un comando posterior SHALL eliminar los que haya dejado una ejecución cortada, sin tocar los de otra raíz de yoby ni los de un proceso vivo.

#### Scenario: Montajes exactos
- **WHEN** `lane diff` arranca el contenedor de Git de `api-fix`, que tiene `lanes/` y `worktrees/`
- **THEN** sus únicos montajes del target son `repositories/`, `lanes/` y `worktrees/`, en sus mismas rutas, y el binario de yoby en solo lectura, sin red

#### Scenario: Workspace sin lanes
- **WHEN** `api-fix` no tiene `lanes/` ni `worktrees/` y el usuario ejecuta `lane list`
- **THEN** el contenedor de Git monta solo `repositories/` y el binario, y `lanes/` y `worktrees/` siguen sin existir

#### Scenario: Workspace sin repositories
- **WHEN** a `api-fix` le falta `repositories/` y el usuario ejecuta `lane list`
- **THEN** el contenedor de Git arranca sin montar `repositories/`, `repositories/` sigue sin existir y la lista no tiene lanes

#### Scenario: Sin restos al terminar
- **WHEN** termina `lane apply`, bien o con error
- **THEN** no queda ningún contenedor de Git de ese workspace

#### Scenario: yoby terminado a mitad de una operación
- **WHEN** yoby recibe SIGKILL mientras el contenedor de Git ejecuta una operación larga de `lane diff`
- **THEN** el contenedor termina esa operación y se elimina sin esperar a que acabe

#### Scenario: Ejecución cortada
- **WHEN** un `lane list` anterior se cortó y dejó su contenedor de Git, y el usuario ejecuta otro comando de lanes en ese workspace
- **THEN** ese comando elimina el contenedor que quedó

#### Scenario: Consulta simultánea
- **WHEN** un `lane diff` de `api-fix` está en curso y otro proceso de yoby ejecuta `lane list` en `api-fix`
- **THEN** el segundo comando no elimina el contenedor de Git del primero

#### Scenario: Dueño de los archivos escritos
- **WHEN** `lane open` crea los worktrees de una lane
- **THEN** sus archivos pertenecen al usuario dueño de la raíz de yoby en el target

### Requirement: Revisión antes de borrar
Antes de confirmar, `yoby workspace delete` SHALL mostrar el workspace, su target, si tiene contenedor y si está en marcha, los repositorios, las lanes y los worktrees que se borrarían, cuántos archivos hay en `inbox/`, si `sandbox/` o `services/` tienen contenido, y el trabajo en riesgo de cada repositorio. SHALL indicar también cuántas entradas ignoradas por Git tiene cada checkout, donde una carpeta ignorada entera cuenta como una, sin contarlas como trabajo en riesgo.

#### Scenario: Archivo ignorado
- **WHEN** el único archivo de `api` que no está en su remoto es un `.env` ignorado por Git, y el usuario ejecuta `yoby workspace delete api-fix`
- **THEN** la revisión indica una entrada ignorada en `api`, y pide confirmar con un sí o no

#### Scenario: Carpeta ignorada
- **WHEN** `api` ignora `node_modules/`, que tiene dos archivos
- **THEN** la revisión indica una entrada ignorada en `api`

#### Scenario: Worktree que se borraría
- **WHEN** `api-fix` tiene el worktree `fix-login` y el usuario ejecuta `yoby workspace delete api-fix`
- **THEN** la revisión lista el worktree `fix-login` entre lo que se borraría

### Requirement: Revisión sin escrituras
La revisión MUST NOT modificar nada del workspace, aunque la configuración de un repositorio pida a Git ejecutar un programa: el contenedor de Git SHALL montar `repositories/`, `lanes/` y `worktrees/` en solo lectura.

#### Scenario: Filtro que escribe
- **WHEN** `api` tiene configurado un filtro `clean` que escribe un archivo en `repositories/web`, y el usuario ejecuta `yoby workspace delete api-fix`, en local o en un target remoto
- **THEN** ese archivo no existe después de la revisión

### Requirement: Trabajo en riesgo
En cada repositorio de `repositories/`, cada worktree de `lanes/` y cada worktree de `worktrees/`, la revisión SHALL considerar en riesgo los cambios sin commitear, incluidos los archivos sin rastrear y los que ocultan la configuración o el índice de Git; los commits de una rama local o de un HEAD que no están en ninguna rama remota conocida, sin conectarse a los remotos; y los stashes. SHALL indicar el repositorio, la lane o el worktree, la rama y la cantidad, según corresponda.

#### Scenario: Cambios y commits sin subir
- **WHEN** `api` tiene tres archivos sin commitear, y `web` tiene dos commits en `arreglo-login` que no están en ninguna rama remota
- **THEN** la revisión informa tres archivos en `api` y dos commits de `arreglo-login` en `web`

#### Scenario: Trabajo en una lane
- **WHEN** la copia principal de `api` está limpia y su worktree de la lane `fix-login` tiene un archivo sin rastrear
- **THEN** la revisión informa ese archivo con la lane `fix-login`

#### Scenario: Trabajo en un worktree
- **WHEN** la copia principal de `api` está limpia y `worktrees/arreglo/api` tiene un archivo sin rastrear
- **THEN** la revisión informa ese archivo con el worktree `arreglo`

#### Scenario: Stash olvidado
- **WHEN** `api` está limpio, sus commits están en el remoto y tiene un stash
- **THEN** la revisión informa el stash como trabajo en riesgo

#### Scenario: Repositorio sin remoto
- **WHEN** `api` no tiene remotos y tiene commits
- **THEN** la revisión informa esos commits como no subidos
