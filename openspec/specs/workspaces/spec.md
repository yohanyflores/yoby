# workspaces Specification

## Purpose

Materializa un proyecto en un target: define el workspace en el catálogo, crea su estructura de carpetas en el target y clona sus repositorios con la identidad elegida, sin dejar nada a medias si algo falla.

## Requirements

### Requirement: Crear un workspace
`yoby workspace create <id> --project <p>` SHALL crear `workspaces/<id>.toml` con el proyecto, el target, la identidad y la rama inicial (`--branch`, opcional), crear la estructura del workspace en el target y clonar los repositorios del proyecto. El commit local SHALL hacerse al final e incluir solo `workspaces/<id>.toml`.

#### Scenario: Workspace en la máquina actual
- **WHEN** `laptop` es la máquina actual, el proyecto `api` permite solo `cliente`, y el usuario ejecuta `yoby workspace create api-fix --project api`
- **THEN** existe `workspaces/api-fix.toml` con `project = "api"`, `target = "laptop"` e `identity = "cliente"`
- **AND** los repositorios del proyecto están clonados en el workspace
- **AND** hay un commit nuevo que solo incluye `workspaces/api-fix.toml`

### Requirement: Target por defecto
Sin `--target`, `yoby workspace create` SHALL usar el target que `local.toml` declara como `this_target`. Si no hay ninguno, MUST fallar con código 1 sin modificar nada y sugerir `yoby target add <id> --this-machine`.

#### Scenario: Sin máquina actual declarada
- **WHEN** `local.toml` no declara `this_target` y el usuario ejecuta `yoby workspace create api-fix --project api`
- **THEN** el comando falla con código 1 y sugiere `yoby target add <id> --this-machine`

### Requirement: Identidad por defecto
Sin `--identity`, `yoby workspace create` SHALL usar la única identidad que permite el proyecto. Si el proyecto permite más de una, MUST fallar con código 2 sin modificar nada, listando las identidades permitidas. Si no permite ninguna, MUST fallar con código 1 sin modificar nada, indicándolo.

#### Scenario: Proyecto sin identidades
- **WHEN** el proyecto `api` no permite ninguna identidad y el usuario no indica `--identity`
- **THEN** el comando falla con código 1 e indica que el proyecto no permite ninguna identidad

#### Scenario: Proyecto con dos identidades
- **WHEN** el proyecto `api` permite `cliente` y `personal`, y el usuario no indica `--identity`
- **THEN** el comando falla con código 2 y lista `cliente` y `personal`

### Requirement: No sobrescribir un workspace
`yoby workspace create` MUST fallar con código 1 sin modificar nada si el workspace ya existe en el catálogo, o si su carpeta ya existe en el target, indicando cuál de los dos.

#### Scenario: Carpeta existente en el target
- **WHEN** no existe `workspaces/api-fix.toml` pero existe `<raíz>/workspaces/api-fix/` en el target
- **THEN** el comando falla con código 1, indica la ruta, y su contenido no cambia

### Requirement: Estructura del workspace
`yoby workspace create` SHALL crear, con el usuario del target y permisos `700` si faltan, la raíz y, en `user/`, `mise/`, `profile/`, `agents/`, `home/` e `identity-home/`, `identities/` y `ssh-agents/` con su `<perfil>/`. SHALL crear `workspaces/<id>/` con `.yoby/`, `repositories/`, `lanes/`, `worktrees/`, `inbox/`, `sandbox/`, `state/`, `mise/`, `services/`, `home/`, `git/` y `ssh/`. Si otros usuarios acceden a una raíz existente, también por un enlace simbólico, MUST fallar sin modificar nada.

#### Scenario: Primera vez en la máquina
- **WHEN** la raíz de yoby no existe y el usuario crea un workspace
- **THEN** la raíz existe con permisos `700` y el workspace tiene sus doce carpetas, incluidas `lanes/`, `worktrees/`, `home/`, `git/` y `ssh/`
- **AND** existen `user/mise/`, `user/profile/`, `user/agents/`, `user/home/` y `user/identity-home/<perfil>/`

#### Scenario: Raíz accesible por otros
- **WHEN** la raíz de yoby existe con permisos `755`
- **THEN** el comando falla con código 1, indica la raíz y sus permisos, y no crea nada

### Requirement: Clonado de los repositorios
Cada repositorio del proyecto SHALL clonarse en `workspaces/<id>/repositories/<nombre>/` del target, con la identidad del workspace (ver capacidad `identidades`). Los repositorios auxiliares SHALL quedar en la rama por defecto de su remoto.

#### Scenario: Proyecto con dos repositorios
- **WHEN** el proyecto declara `api` y `shared` y el usuario crea un workspace
- **THEN** existen `repositories/api/` y `repositories/shared/`, cada uno con su remoto `origin`

### Requirement: Rama inicial
Con `--branch <rama>`, el repositorio principal SHALL quedar en esa rama: si es la rama por defecto del remoto, se queda en ella; si existe en el remoto, la sigue; si no, la crea localmente desde la rama por defecto del remoto, sin hacer push. Sin `--branch`, queda en la rama por defecto del remoto.

#### Scenario: Rama que ya existe en el remoto
- **WHEN** el remoto del repositorio principal tiene la rama `fix-login` y el usuario indica `--branch fix-login`
- **THEN** el repositorio principal está en `fix-login`, siguiendo a `origin/fix-login`

#### Scenario: Rama por defecto
- **WHEN** la rama por defecto del remoto es `main` y el usuario indica `--branch main`
- **THEN** el repositorio principal está en `main` y el comando termina bien

#### Scenario: Rama nueva
- **WHEN** el remoto no tiene la rama `fix-login` y el usuario indica `--branch fix-login`
- **THEN** el repositorio principal está en una rama local `fix-login` creada desde la rama por defecto del remoto
- **AND** no se hizo push

### Requirement: Sin workspaces a medio crear
Si `yoby workspace create` falla en cualquier paso, SHALL eliminar lo que creó del workspace (`<raíz>/workspaces/<id>/`, clones parciales y `workspaces/<id>.toml`), sin commit, y MUST NOT eliminar nada previo. La raíz, su formato y `user/` SHALL quedar, aunque los haya creado, si su preparación terminó. Si la limpieza falla, SHALL fallar con código 1 e informar la causa y la ruta a medias. Excepciones remotas: «Creación remota interrumpida» y «Limpieza remota sin conexión».

#### Scenario: Falla el segundo clonado
- **WHEN** el primer repositorio se clona bien y el segundo falla
- **THEN** no existe `<raíz>/workspaces/<id>/` ni `workspaces/<id>.toml`, y no hay commit nuevo
- **AND** la raíz de yoby y `user/` siguen existiendo si ya existían antes del comando

#### Scenario: Falla en una raíz nueva
- **WHEN** la raíz de yoby del target no existe y el clonado del primer repositorio falla
- **THEN** no existe `<raíz>/workspaces/<id>/` ni `workspaces/<id>.toml`, y no hay commit nuevo
- **AND** la raíz existe con su declaración de formato y las carpetas de `user/`

### Requirement: Resultado de la creación
Al terminar bien, `yoby workspace create` SHALL informar el workspace, el target, la ruta del workspace en el target y, por cada repositorio, su nombre, su ruta y su rama. Con `--json`, esos datos SHALL ir en el documento JSON del resultado.

#### Scenario: Resultado en JSON
- **WHEN** el usuario ejecuta `yoby workspace create api-fix --project api --json`
- **THEN** el JSON incluye el workspace, el target, la ruta del workspace y la lista de repositorios con nombre, ruta y rama

### Requirement: Abrir un workspace
`yoby open <ws>` SHALL preparar el workspace en su target, levantar su contenedor si no está en marcha y abrir una ventana de terminal conectada a su sesión (ver capacidad `terminal`). Si el workspace ya tiene una ventana abierta, SHALL ir a ella en vez de preparar y abrir otra, salvo con `--new-window` (ver capacidad `terminal`, «Ir a la ventana abierta»). Si el workspace no existe en el catálogo, MUST fallar con código 1 y el código de error `workspace.not_found` sin modificar nada.

#### Scenario: Abrir un workspace creado
- **WHEN** `api-fix` existe en el catálogo, su target es la máquina actual y el usuario ejecuta `yoby open api-fix`
- **THEN** el contenedor de `api-fix` está en marcha y se abre una ventana conectada a su sesión

#### Scenario: Workspace inexistente
- **WHEN** no existe `workspaces/nada.toml` y el usuario ejecuta `yoby open nada`
- **THEN** el comando falla con código 1 y `error.code` vale `workspace.not_found`

### Requirement: Comprobaciones antes de abrir
`yoby open` MUST comprobar, antes de modificar nada y en este orden: catálogo y `local.toml` válidos, que el workspace existe, que su target es alcanzable, la terminal (gráfica, o interactiva con `--here`), los permisos de la raíz, el largo de la ruta del socket del agente, las llaves del perfil si faltan repositorios, que Docker responde y que la imagen de experiencia está o se pudo descargar. Para ir a la ventana, las tres primeras. Sin Docker MUST fallar con código 1 y `docker.unavailable`.

#### Scenario: Docker no disponible
- **WHEN** hay una terminal utilizable, `docker` no está en el `PATH` o su daemon no responde, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `docker.unavailable` y no se crea ninguna carpeta

#### Scenario: Terminal antes que Docker
- **WHEN** ni `docker` ni kitty ni ghostty están en el `PATH`, `local.toml` no declara `terminal`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1 y `error.code` vale `terminal.not_configured`

#### Scenario: Llaves faltantes con repositorios por clonar
- **WHEN** falta `repositories/api/`, `local.toml` no declara llaves para la identidad del workspace, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1 y `error.code` vale `identity.no_keys`
- **AND** no se crea ninguna carpeta ni se descarga nada

#### Scenario: Docker no disponible en el servidor
- **WHEN** `api-fix` está en el target remoto `server`, la laptop tiene Docker y `server` no
- **THEN** `yoby open api-fix` falla con código 1, `error.code` vale `docker.unavailable` y la raíz de yoby de `server` no cambió

#### Scenario: Ir a la ventana sin Docker
- **WHEN** en Hyprland hay una ventana de `api-fix`, `docker` no responde y el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana de `api-fix` queda enfocada y el comando termina con código 0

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

### Requirement: Repositorios faltantes al abrir
`yoby open` SHALL clonar cada repositorio del proyecto que no exista en `repositories/`, con la identidad del workspace (ver capacidad `identidades`). Si falta el principal, SHALL dejarlo en la rama del workspace, como `yoby workspace create`. MUST NOT hacer `pull`, `reset` ni cambios de rama en un repositorio que ya existe.

#### Scenario: Repositorio agregado al proyecto
- **WHEN** el proyecto de `api-fix` declara un repositorio `docs` que no existe en `repositories/` y el usuario ejecuta `yoby open api-fix`
- **THEN** existe `repositories/docs/`, clonado con la identidad del workspace

#### Scenario: Repositorio existente
- **WHEN** `repositories/api/` existe en otra rama y con cambios sin commitear, y el usuario ejecuta `yoby open api-fix`
- **THEN** `repositories/api/` sigue en esa rama y con los mismos cambios

#### Scenario: Sin repositorios que clonar
- **WHEN** todos los repositorios existen y `local.toml` no declara llaves para la identidad del workspace
- **THEN** `yoby open api-fix` no inicia ningún agente y no falla por las llaves

### Requirement: Clonado fallido al abrir
Si falla el clonado de un repositorio durante `yoby open`, SHALL eliminar solo el clon parcial de ese repositorio y fallar con código 1, sin levantar el contenedor ni abrir la ventana. Los repositorios clonados bien y las carpetas de la estructura SHALL conservarse.

#### Scenario: Falla el segundo clonado
- **WHEN** faltan `api` y `shared`, `api` se clona bien y `shared` falla
- **THEN** el comando falla con código 1, existe `repositories/api/`, no existe `repositories/shared/` y no hay contenedor nuevo
- **AND** un nuevo `yoby open api-fix` intenta clonar solo `shared`

### Requirement: Configuración generada por yoby
`yoby open` SHALL generar en `.yoby/` del workspace la configuración del contenedor y usar solo esa. MUST NOT leer ni aplicar la configuración de devcontainer ni de compose que traiga un repositorio del workspace.

#### Scenario: Repositorio con su propio devcontainer
- **WHEN** el repositorio principal trae `.devcontainer/devcontainer.json` con otra imagen y un `postCreateCommand`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el contenedor usa la imagen de experiencia y ese `postCreateCommand` no se ejecuta

#### Scenario: Repositorio con su propio compose
- **WHEN** el repositorio principal trae un `compose.yaml` con un servicio `db`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el proyecto de compose del workspace no tiene el servicio `db` y no se crea ningún contenedor para él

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

### Requirement: Historial de la shell persistente
La shell del workspace SHALL guardar cada comando en su historial, en `/persistent/state/`, en cuanto se ejecuta, para que sobreviva a recrear el contenedor aunque la shell no haya terminado.

#### Scenario: Historial tras recrear
- **WHEN** el usuario ejecuta un comando en la shell del workspace y, sin cerrar esa shell, ejecuta `yoby open api-fix --recreate`
- **THEN** el comando aparece en el historial de la shell del contenedor nuevo

### Requirement: Contenedor identificado por etiquetas
El contenedor SHALL llevar las etiquetas `yoby.workspace=<ws>`, `yoby.project=<proyecto>` y `yoby.owner=<UID del usuario del target>`. yoby SHALL encontrarlo por el proyecto de compose del workspace y su servicio `workspace`, sin filtrar por esas etiquetas, y usarlo solo si es del workspace (spec `experiencia`, «Contenedor de otro workspace»). Su estado se consulta en Docker y MUST NOT guardarse en el catálogo.

#### Scenario: Un contenedor por workspace
- **WHEN** el usuario ejecuta `yoby open api-fix` dos veces
- **THEN** hay un solo contenedor con la etiqueta `yoby.workspace=api-fix`
- **AND** el catálogo no cambia

#### Scenario: Conectarse al contenedor de otra raíz
- **WHEN** otra raíz de yoby del mismo usuario tiene en marcha y listo el contenedor de un workspace `api-fix` del mismo proyecto del catálogo, la raíz actual también define `api-fix`, y el usuario ejecuta `yoby attach api-fix` en una terminal
- **THEN** el comando falla con código 1, `error.code` vale `workspace.foreign_container`, y la terminal no se conecta a ese contenedor

### Requirement: Sin política de reinicio
El contenedor del workspace MUST NOT tener política de reinicio: solo `yoby open` lo arranca, después de verificar sus carpetas.

#### Scenario: Política de reinicio
- **WHEN** el contenedor de `api-fix` está en marcha
- **THEN** `docker inspect` informa que no tiene política de reinicio

### Requirement: Contenedor existente
Si el contenedor del proyecto de compose del workspace es del workspace y ya está en marcha, `yoby open` SHALL usarlo sin recrearlo. Si existe detenido, SHALL arrancarlo de nuevo, sin crear otro. Si no es del workspace, `yoby open` MUST fallar con `workspace.foreign_container` sin usarlo. Un contenedor con montajes anidados sigue «Contenedor con montajes anidados».

#### Scenario: Contenedor detenido
- **WHEN** el contenedor del proyecto de compose de `api-fix` existe detenido y el usuario ejecuta `yoby open api-fix`
- **THEN** ese mismo contenedor queda en marcha y no se crea otro

### Requirement: Recrear el contenedor
Con `--recreate`, `yoby open` SHALL eliminar el contenedor del workspace, si existe, y crear uno nuevo. Las carpetas del workspace y su contenido MUST NOT cambiar, salvo los archivos que yoby genera en cada apertura: `git/config`, `ssh/known_hosts` y `ssh/yoby.conf`.

#### Scenario: Recrear
- **WHEN** el contenedor de `api-fix` está en marcha y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** hay un contenedor nuevo, con otro identificador, y el contenido de `repositories/`, `lanes/`, `inbox/`, `sandbox/`, `state/` y `home/` no cambió

#### Scenario: Recrear con una lane
- **WHEN** `yoby open <ws> --recreate` reemplaza un contenedor con montaje incorrecto por otro con la experiencia compatible registrada
- **THEN** el nuevo contenedor tiene el montaje correcto y los worktrees siguen siendo utilizables

### Requirement: Aviso de contenedor desactualizado
Si el contenedor del proyecto de compose, ya comprobado como del workspace y sin montajes anidados, tiene otra imagen que la experiencia actual del workspace, comparadas por su identificador, o una configuración distinta de la que generaría yoby, sin contar cómo se escribe la referencia de la imagen, `yoby open` SHALL usarlo igual y avisar en su resultado que está desactualizado, sugiriendo `--recreate`. MUST NOT recrearlo por su cuenta.

#### Scenario: Configuración cambiada
- **WHEN** el contenedor de `api-fix` está en marcha, el usuario cambia algo del catálogo que altera la configuración generada del workspace y ejecuta `yoby open api-fix`
- **THEN** el contenedor es el mismo y el resultado incluye un aviso que sugiere `--recreate`

#### Scenario: Imagen reconstruida
- **WHEN** `local.toml` declara `experience = "local"`, el contenedor de `api-fix` está en marcha con la experiencia registrada de `api-fix`, el usuario cambia una fuente de la experiencia, la reconstruye con `experience/build.sh` y ejecuta `yoby open api-fix`
- **THEN** el contenedor es el mismo y el resultado no incluye el aviso de contenedor desactualizado, sino el de otra experiencia disponible, que sugiere `yoby experience upgrade api-fix`

#### Scenario: Contenedor creado antes de registrar la experiencia
- **WHEN** el contenedor de `api-fix` se creó con `localhost/yoby/experience:dev` antes de que `api-fix` tuviera experiencia registrada, nada más cambió, y el usuario ejecuta `yoby open api-fix`
- **THEN** yoby registra esa imagen por su identificador y el resultado no incluye ningún aviso de contenedor desactualizado

#### Scenario: UID distinto del de la imagen
- **WHEN** el UID del usuario del target no coincide con el del usuario de la imagen, nada cambió desde que se creó el contenedor de `api-fix`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el resultado no incluye ningún aviso de contenedor desactualizado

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

### Requirement: Sesión del workspace
La sesión de zellij del workspace SHALL llamarse como el workspace, y sus shells SHALL abrirse en el repositorio principal, `/workspace/repositories/<principal>`, o en `/workspace/repositories` si el proyecto no tiene repositorios.

#### Scenario: Directorio inicial
- **WHEN** el repositorio principal de `api-fix` es `api` y el usuario se conecta a su sesión
- **THEN** la shell abre en `/workspace/repositories/api`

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

### Requirement: Abrir en la terminal actual
Con `--here`, `yoby open <ws>` SHALL hacer lo mismo que sin la opción, salvo abrir la ventana: al final SHALL conectar la terminal actual a la sesión, como `yoby attach`. No necesita kitty ni ghostty.

#### Scenario: Sin terminal gráfica
- **WHEN** ni kitty ni ghostty están instaladas y el usuario ejecuta `yoby open api-fix --here` en una terminal
- **THEN** el contenedor queda en marcha y la terminal actual se conecta a la sesión de `api-fix`

#### Scenario: Recrear y conectarse
- **WHEN** el contenedor de `api-fix` está en marcha y el usuario ejecuta `yoby open api-fix --here --recreate` en una terminal
- **THEN** la terminal actual se conecta a la sesión del contenedor nuevo, no a la del anterior

### Requirement: Resultado de la apertura
Al terminar bien sin `--here`, `yoby open` SHALL informar el workspace, el target, si abrió una ventana o fue a la que ya estaba, y los avisos. Si abrió una, SHALL informar también el identificador del contenedor, si se creó, se arrancó o ya estaba en marcha, los repositorios clonados en esa ejecución y la terminal usada. Con `--json`, esos datos SHALL ir en el documento JSON del resultado.

#### Scenario: Resultado en JSON
- **WHEN** el usuario ejecuta `yoby open api-fix --json`
- **THEN** el JSON incluye el workspace, el target, el contenedor con su estado, los repositorios clonados, la terminal y los avisos
- **AND** no incluye ningún dato de instalación de runtime

#### Scenario: Fue a la ventana
- **WHEN** en Hyprland hay una ventana de `api-fix` y el usuario ejecuta `yoby open api-fix --json`
- **THEN** el JSON dice que fue a la ventana que ya estaba, con el workspace, el target y los avisos

### Requirement: Plugin de compose
Después de comprobar que Docker responde, y antes de comprobar la imagen de experiencia, `yoby open` MUST comprobar que responde el plugin de compose de Docker. Si no responde, MUST fallar con código 1 y el código de error `docker.compose_unavailable`, sin modificar nada.

#### Scenario: Docker sin el plugin de compose
- **WHEN** Docker responde, `docker compose` no está disponible y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `docker.compose_unavailable` y no se crea ninguna carpeta ni contenedor

### Requirement: Un proyecto de compose por workspace
El contenedor de cada workspace SHALL pertenecer a un proyecto de `docker compose` propio, cuya configuración genera yoby en `.yoby/`, con el nombre `yoby-<UID del usuario del target>-<ws>`. Crear, arrancar y recrear el contenedor del workspace SHALL hacerse sobre ese proyecto, y `yoby open` y `yoby attach` SHALL considerar contenedor del workspace solo al de ese proyecto.

#### Scenario: Proyecto después de abrir
- **WHEN** el UID del usuario del target es `1000` y el usuario ejecuta `yoby open api-fix`
- **THEN** `docker compose ls` muestra el proyecto `yoby-1000-api-fix` en marcha
- **AND** el contenedor con la etiqueta `yoby.workspace=api-fix` pertenece a ese proyecto

### Requirement: Sin imágenes por workspace
`yoby open` MUST NOT crear imágenes de Docker. El contenedor del workspace SHALL usar la imagen de experiencia tal cual, también cuando el UID o el GID del usuario del target no coinciden con los de la imagen.

#### Scenario: Imágenes después de abrir
- **WHEN** la imagen de experiencia ya está en el Docker del target y el usuario ejecuta `yoby open api-fix` por primera vez
- **THEN** la lista de imágenes de Docker es la misma que antes del comando
- **AND** el contenedor de `api-fix` usa la imagen de experiencia

### Requirement: Montajes de las capas de mise
El contenedor SHALL montar `user/mise/` del target en `~/.local/share/mise`, y en solo lectura `mise/` del workspace en `/workspace/.mise` y `user/profile/` en `~/.config/mise`.

#### Scenario: Capas montadas
- **WHEN** el contenedor de `api-fix` está en marcha
- **THEN** `/workspace/.mise` y `~/.config/mise` son montajes de solo lectura, y `~/.local/share/mise` es un montaje escribible de `user/mise/`

### Requirement: Montajes de los agentes
El contenedor SHALL montar en solo lectura `user/agents/` del target en `~/.local/share/yoby/agents`, la misma ruta en la que se instalan, y `user/identities/<perfil>/` del perfil del workspace en `/persistent/identities/<perfil>`, con escritura.

#### Scenario: Agentes y sesión montados
- **WHEN** el contenedor de `api-fix`, cuyo perfil es `cliente`, está en marcha
- **THEN** `~/.local/share/yoby/agents` es un montaje de solo lectura de `user/agents/` y `/persistent/identities/cliente` es un montaje escribible de `user/identities/cliente/`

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

### Requirement: Contenedor anterior al montaje de lanes
Antes de arrancar o reutilizar un contenedor propio existente, `lane open` MUST verificar que `/workspace/lanes` sea un montaje escribible de `lanes/` de ese workspace. `open` y `attach` MUST comprobar lo mismo cuando reutilicen un contenedor con lanes registradas. Si el montaje falta o es incorrecto, MUST fallar con código 1 y `lane.mount_missing` e indicar `yoby open <ws> --recreate`, sin recrearlo por su cuenta.

#### Scenario: Contenedor propio sin montaje
- **WHEN** el workspace tiene un contenedor detenido que se creó sin el montaje de `lanes/`, y se ejecuta `lane open`
- **THEN** el error `lane.mount_missing` indica la recreación explícita, el contenedor conserva su ID y sigue detenido, y no se crean ramas ni worktrees

#### Scenario: Montaje incorrecto con lanes registradas
- **WHEN** el contenedor en marcha monta `/workspace/lanes` en solo lectura o desde otra carpeta, y Git tiene lanes registradas
- **THEN** `open` sin `--recreate` y `attach` fallan con `lane.mount_missing` sin reutilizar ni recrear ese contenedor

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

### Requirement: Clonado aislado del contenedor
Al clonar un repositorio, `yoby workspace create`, `yoby open` y `yoby lane open` SHALL hacer el clonado, la rama inicial y la lectura de esa rama en una carpeta que el contenedor no ve. El repositorio SHALL aparecer en `repositories/<nombre>` solo completo y en su rama. MUST NOT reemplazar nada que encuentre en esa ruta.

#### Scenario: Clonado con el contenedor en marcha
- **WHEN** el contenedor de `api-fix` está en marcha, el proyecto declara `docs`, que falta en `repositories/`, y el usuario ejecuta `yoby open api-fix`
- **THEN** desde el contenedor no se ve `repositories/docs/` hasta que el clon está completo y en su rama

#### Scenario: Destino ocupado durante el clonado
- **WHEN** mientras yoby clona `docs`, aparece `repositories/docs` creado desde el contenedor
- **THEN** el comando falla con código 1, conserva lo que encontró en `repositories/docs` y elimina el clon de la carpeta privada

#### Scenario: Clonado de un repo nuevo al abrir una lane
- **WHEN** el proyecto declara `docs`, que falta en `repositories/`, y el usuario ejecuta `yoby lane open api-fix fix-login`
- **THEN** `docs` se clona en la carpeta privada y aparece en `repositories/docs` completo y en su rama antes de crear los worktrees

#### Scenario: Fallo después de publicar
- **WHEN** `yoby workspace create` publica `repositories/api` y después falla un paso posterior
- **THEN** el workspace no queda a medio crear, y yoby borra `repositories/api` solo si es el mismo repo que publicó

### Requirement: Agente del perfil en solo lectura
El contenedor SHALL montar `/run/yoby/agent` en solo lectura. Desde el contenedor se SHALL poder usar el agente publicado ahí, y MUST NOT poder crear, reemplazar ni borrar nada en esa carpeta.

#### Scenario: Agente del perfil desde el contenedor
- **WHEN** hay un agente de prueba con una llave conocida publicado en `user/ssh-agents/<perfil>/` de `api-fix` y, dentro del contenedor, se listan sus llaves y se intenta crear o reemplazar un archivo en `/run/yoby/agent`
- **THEN** la lista muestra la huella de esa llave, y la escritura falla sin cambiar nada en `user/ssh-agents/<perfil>/`

### Requirement: Carpetas que el contenedor puede escribir
Ninguna carpeta que yoby monta en el contenedor del workspace MUST estar dentro de otra que el contenedor monta con escritura. Dentro de una carpeta que el contenedor monta con escritura, yoby MUST NOT crear, escribir, borrar ni enlazar nada siguiendo un enlace simbólico que el contenedor haya podido dejar ahí.

#### Scenario: Carpeta del perfil con enlaces plantados
- **WHEN** desde el contenedor se crea en `/persistent/identities/<perfil>/` un enlace simbólico llamado `agent` hacia una carpeta testigo del target que yoby no usa, y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** el contenedor nuevo no tiene la carpeta testigo montada
- **AND** los nombres, el contenido y los enlaces de la carpeta testigo no cambiaron

#### Scenario: Montajes generados
- **WHEN** yoby genera la configuración de compose de cualquier workspace
- **THEN** ninguna fuente de montaje está dentro de otra fuente montada con escritura

### Requirement: Contenedor con montajes anidados
Si el contenedor existente del workspace, en marcha o detenido, monta una carpeta dentro de otra que monta con escritura, `yoby open` y `yoby lane open` MUST fallar con código 1 y `workspace.unsafe_mounts`, sin arrancarlo ni usarlo y sin tocar sus carpetas, y sugerir `yoby open <ws> --recreate`. Con `--recreate`, `yoby open` SHALL reemplazarlo sin arrancarlo antes.

#### Scenario: Contenedor de una versión anterior
- **WHEN** el contenedor de `api-fix` se creó con `user/identities/<perfil>/agent/` montado en `/run/yoby/agent` y `user/identities/<perfil>/` montado con escritura, está detenido, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1 y `workspace.unsafe_mounts`, el contenedor sigue detenido y el mensaje sugiere `yoby open api-fix --recreate`

#### Scenario: Recrear un contenedor con montajes anidados
- **WHEN** el contenedor de `api-fix` tiene montajes anidados y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** hay un contenedor nuevo, sin montajes anidados, y el anterior nunca volvió a arrancar

### Requirement: Abrir un workspace en un target remoto
Si el target del workspace es remoto, `yoby open <ws>` SHALL preparar el workspace, clonar lo que falte y levantar el contenedor en ese target, y abrir la ventana de terminal en la máquina actual, conectada a la sesión del workspace por SSH. Con `--here`, SHALL conectar la terminal actual de la misma forma.

#### Scenario: Abrir en un servidor
- **WHEN** `api-fix` está en el target remoto `server` y el usuario ejecuta `yoby open api-fix` en la laptop
- **THEN** el contenedor de `api-fix` está en marcha en `server` y en la laptop se abre una ventana conectada a su sesión

#### Scenario: Abrir en la terminal actual
- **WHEN** `api-fix` está en el target remoto `server` y el usuario ejecuta `yoby open api-fix --here` en una terminal de la laptop
- **THEN** la terminal actual queda conectada a la sesión de `api-fix` en `server`

#### Scenario: Ventana cerrada
- **WHEN** el usuario cierra la ventana conectada a `api-fix` en `server`
- **THEN** el contenedor y la sesión siguen en marcha en `server`

### Requirement: Conectarse a un workspace de un target remoto
Si el target del workspace es remoto, `yoby attach <ws>` SHALL conectar la terminal actual a la sesión del workspace por SSH, con una terminal interactiva en el target, y terminar con código 0 al desconectarse. Las comprobaciones de Docker y del contenedor listo SHALL hacerse en el target.

#### Scenario: Conectarse a un servidor
- **WHEN** el contenedor de `api-fix` está en marcha y listo en `server` y el usuario ejecuta `yoby attach api-fix` en una terminal de la laptop
- **THEN** la terminal queda conectada a la sesión de `api-fix`, y al desconectarse el comando termina con código 0

#### Scenario: Contenedor detenido en el servidor
- **WHEN** el contenedor de `api-fix` está detenido en `server` y el usuario ejecuta `yoby attach api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.not_running` y el contenedor sigue detenido

### Requirement: Origen local de un repositorio en un target remoto
Un repositorio cuyo origen es una ruta local o `file://` SHALL clonarse, en un target remoto, desde esa ruta en el target. Si hay que clonarlo, un origen local relativo MUST fallar con código 1 y `workspace.plan_failed` en un target remoto, y uno que en el target está dentro de `<raíz>/workspaces/`, también a través de enlaces, MUST fallar igual que en local, antes de ejecutar Git sobre él.

#### Scenario: Origen relativo en un servidor
- **WHEN** el proyecto declara un repositorio con origen `../api.git` y el usuario crea un workspace en el target remoto `server`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.plan_failed` y no se clonó nada

#### Scenario: Origen relativo de un repositorio ya clonado
- **WHEN** el proyecto de `api-fix` declara un repositorio con origen `../api.git`, `api-fix` está en el target remoto `server` y su repositorio ya existe
- **THEN** `yoby open api-fix` termina con código 0 sin clonar nada

#### Scenario: Origen que apunta a un workspace del servidor
- **WHEN** el proyecto declara un repositorio con origen `/srv/espejo/api`, que en `server` es un enlace hacia `<raíz>/workspaces/otro/repositories/api` y en la laptop no existe, y el usuario crea un workspace en `server`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.plan_failed` y en `server` no se ejecutó Git sobre ese repo

### Requirement: Creación remota interrumpida
Si la conexión con un target remoto se corta durante `yoby workspace create`, el comando MUST fallar con `target.ssh_failed`. El resultado SHALL depender de si el commit del catálogo terminó bien, no del momento del corte. Si no terminó bien, SHALL quedar como un fallo de la creación (ver «Sin workspaces a medio crear»). Si terminó bien, el workspace SHALL quedar registrado, el commit MUST NOT deshacerse y el mensaje SHALL sugerir `yoby open <ws>`.

#### Scenario: Corte durante el clonado
- **WHEN** la conexión con `server` se corta mientras se clona el segundo repositorio de `api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `target.ssh_failed`, no existe `workspaces/api-fix.toml` ni hay commit nuevo, y en `server` no existe `<raíz>/workspaces/api-fix/`

#### Scenario: Corte mientras se hace el commit
- **WHEN** la conexión con `server` se corta mientras la laptop hace el commit de `workspaces/api-fix.toml`, y el commit termina
- **THEN** el comando falla con código 1, `error.code` vale `target.ssh_failed`, el commit sigue en el catálogo y el mensaje sugiere `yoby open api-fix`
- **AND** `yoby open api-fix` deja el workspace con su estructura y sus repositorios

#### Scenario: Acuse de la confirmación perdido
- **WHEN** `server` confirma la creación de `api-fix` y la conexión se corta antes de que el acuse llegue a la laptop
- **THEN** el comando falla con código 1 y `error.code` vale `target.ssh_failed`, el commit sigue en el catálogo, y `yoby open api-fix` termina con código 0

### Requirement: Limpieza remota sin conexión
Si `workspace create` falla, la conexión con el target remoto está cortada y la limpieza del target no se pudo confirmar, el mensaje SHALL decirlo, indicar si el workspace quedó registrado y nombrar el registro del target. Si la limpieza falla en el target y no hay canal para informarlo, el registro SHALL contener la causa, la ruta que pudo quedar a medias y las dos recuperaciones: si quedó registrado, `yoby open <ws>`; si no, apartar esa carpeta y repetir la orden original.

#### Scenario: Limpieza que falla después de un corte
- **WHEN** la conexión con `server` se corta durante el clonado de `api-fix` y en `server` la limpieza no puede borrar `<raíz>/workspaces/api-fix/`
- **THEN** el comando falla con código 1 y `error.code` vale `target.ssh_failed`
- **AND** el mensaje indica que `api-fix` no quedó registrado y nombra el registro, que contiene la causa, la ruta `<raíz>/workspaces/api-fix/` y las dos recuperaciones
- **AND** después de apartar esa carpeta, `yoby workspace create api-fix --project api --target server` termina con código 0 y la carpeta apartada conserva su contenido

#### Scenario: Limpieza que falla después del commit
- **WHEN** la conexión con `server` se corta después del commit de `workspaces/api-fix.toml` y antes de confirmar, y en `server` la limpieza no puede borrar `<raíz>/workspaces/api-fix/`
- **THEN** el comando falla con código 1, `error.code` vale `target.ssh_failed` y el mensaje indica que `api-fix` quedó registrado y sugiere `yoby open api-fix`
- **AND** `yoby open api-fix` termina con código 0

### Requirement: Carpetas del home persistentes
Por cada carpeta que declara `[persist]` en `profile/yoby.toml`, `yoby open` SHALL crear, si falta, su carpeta en el target, con la misma ruta relativa al home, y montarla con escritura en esa carpeta del home del contenedor. Lo que el contenedor escriba ahí MUST sobrevivir a `yoby open --recreate` y a `yoby experience upgrade`. Un cambio en la declaración SHALL dar el aviso de contenedor desactualizado.

#### Scenario: Plugins tras recrear
- **WHEN** el perfil declara `"~/.local/share/nvim" = "user"`, el usuario crea `~/.local/share/nvim/prueba` en el contenedor de `api-fix` y ejecuta `yoby open api-fix --recreate`
- **THEN** `~/.local/share/nvim/prueba` existe en el contenedor nuevo

#### Scenario: Plugins tras actualizar la experiencia
- **WHEN** el perfil declara `"~/.local/share/nvim" = "user"`, existe `~/.local/share/nvim/prueba` en el contenedor de `api-fix`, y el usuario ejecuta `yoby experience upgrade api-fix --yes` y después `yoby open api-fix`
- **THEN** `~/.local/share/nvim/prueba` existe en el contenedor nuevo

#### Scenario: Declaración cambiada con el contenedor en marcha
- **WHEN** el contenedor de `api-fix` está en marcha, el perfil agrega una carpeta persistente y el usuario ejecuta `yoby open api-fix`
- **THEN** el resultado incluye el aviso de contenedor desactualizado, que sugiere `yoby open api-fix --recreate`

### Requirement: Nivel de las carpetas persistentes
Una carpeta persistente de nivel `user` SHALL guardarse bajo `<raíz>/user/home/` y ser la misma para todos los workspaces del usuario en ese target. Una de nivel `identity` SHALL guardarse bajo `<raíz>/user/identity-home/<perfil>/`, donde `<perfil>` es el perfil de identidad del workspace, y ser la misma para los workspaces de ese perfil en ese target. Una de nivel `workspace` SHALL guardarse bajo `<raíz>/workspaces/<id>/home/` y ser solo de ese workspace.

#### Scenario: Compartida entre workspaces
- **WHEN** el perfil declara `"~/.local/share/nvim" = "user"`, y `api-fix` y `web` están en el mismo target
- **THEN** un archivo creado en `~/.local/share/nvim` del contenedor de `api-fix` se ve en el de `web`

#### Scenario: Compartida entre workspaces del mismo perfil de identidad
- **WHEN** el perfil declara `"~/.config/gh" = "identity"`, y `api-fix` y `api-docs` usan el perfil de identidad `cliente` en el mismo target
- **THEN** un archivo creado en `~/.config/gh` del contenedor de `api-fix` se ve en el de `api-docs`

#### Scenario: Separada entre perfiles de identidad
- **WHEN** el perfil declara `"~/.config/gh" = "identity"`, `api-fix` usa el perfil de identidad `cliente` y `web` usa `personal`, en el mismo target
- **THEN** un archivo creado en `~/.config/gh` del contenedor de `api-fix` no se ve en el de `web`

#### Scenario: Sesión tras recrear
- **WHEN** el perfil declara `"~/.config/gh" = "identity"`, el usuario inició sesión con `gh auth login` en `api-fix` y ejecuta `yoby open api-fix --recreate`
- **THEN** en el contenedor nuevo `gh auth status` informa la sesión sin pedir un nuevo inicio de sesión

#### Scenario: Propia del workspace
- **WHEN** el perfil declara `"~/.local/state/nvim" = "workspace"`, y `api-fix` y `web` están en el mismo target
- **THEN** un archivo creado en `~/.local/state/nvim` del contenedor de `api-fix` no se ve en el de `web`

### Requirement: Carpeta persistente que se deja de declarar
Cuando el perfil deja de declarar una carpeta persistente, el contenedor que se cree después MUST NOT montarla, y yoby MUST NOT borrar su contenido en el target.

#### Scenario: Carpeta quitada del perfil
- **WHEN** el perfil deja de declarar `"~/.local/share/nvim" = "user"` y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** el contenedor nuevo no monta esa carpeta y `<raíz>/user/home/.local/share/nvim` conserva su contenido

### Requirement: Carpetas persistentes que la experiencia no admite
Después de la comprobación de `profile.dotfile_conflict` y antes de modificar nada, `yoby open` MUST fallar con código 1, indicando la carpeta: con `profile.persist_unsupported` si la experiencia del workspace no declara que prepara su base, sugiriendo `yoby experience upgrade <id>` (con `--target <target>` en un target remoto); y con `profile.persist_conflict` si la experiencia aplica defaults a esa misma ruta o a un archivo dentro de ella, comparando por componentes.

#### Scenario: Experiencia anterior a las carpetas persistentes
- **WHEN** el perfil declara `"~/.local/state/nvim" = "workspace"`, la experiencia registrada de `api-fix` no declara bases persistibles, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `profile.persist_unsupported`, el mensaje nombra la carpeta y sugiere `yoby experience upgrade api-fix`, y no se crea ninguna carpeta

#### Scenario: Carpeta con defaults de la experiencia
- **WHEN** el perfil declara `"~/.config/lazygit" = "workspace"`, la experiencia aplica defaults a `~/.config/lazygit/config.yml`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `profile.persist_conflict` y el mensaje nombra la carpeta y ese archivo

#### Scenario: Carpeta igual a un archivo con defaults
- **WHEN** el perfil declara `"~/.config/starship.toml" = "user"` y la experiencia aplica defaults a `~/.config/starship.toml`
- **THEN** `yoby open api-fix` falla con código 1 y `error.code` vale `profile.persist_conflict`

#### Scenario: Prefijo que no es la misma carpeta
- **WHEN** el perfil declara `"~/.config/lazy" = "user"` y la experiencia aplica defaults solo a `~/.config/lazygit/config.yml`
- **THEN** `yoby open api-fix` no falla por esa carpeta

#### Scenario: Sugerencia en un target remoto
- **WHEN** `api-fix` está en el target remoto `server`, su experiencia no declara bases persistibles y el perfil declara una carpeta persistente
- **THEN** el mensaje de `profile.persist_unsupported` sugiere `yoby experience upgrade api-fix --target server`

### Requirement: Origen de la identidad de git del workspace
La identidad de git del workspace SHALL ser el `[git]` de su perfil de identidad o, si el perfil no lo declara, el `user.name` y el `user.email` globales de git del host que ejecuta yoby, también para un target remoto. Si no hay ninguna, SHALL quedar vacía y git dentro del contenedor no tendrá identidad puesta por yoby.

#### Scenario: Identidad del perfil de identidad
- **WHEN** el perfil de identidad de `api-fix` declara `[git]` con `name = "Ana Pérez"` y `email = "ana@cliente.com"`, y el usuario ejecuta `yoby open api-fix`
- **THEN** `git config user.email` en un repositorio del contenedor sin identidad propia devuelve `ana@cliente.com`

#### Scenario: Identidad del host
- **WHEN** el perfil de identidad no declara `[git]`, el host tiene `user.email = "yo@personal.dev"` en su configuración global de git, y el usuario ejecuta `yoby open api-fix`
- **THEN** `git config user.email` en el contenedor devuelve `yo@personal.dev`

#### Scenario: Sin identidad en ningún lado
- **WHEN** el perfil de identidad no declara `[git]` y el host no tiene identidad global de git
- **THEN** `yoby open api-fix` termina con código 0 y `git config user.email` en el contenedor no devuelve ningún valor

### Requirement: Identidad de git aplicada al abrir
En cada `yoby open`, yoby SHALL escribir la identidad de git del workspace en `git/` del workspace. En un contenedor con el montaje de `git/` y una experiencia que incluye la identidad, esa identidad SHALL tener menos prioridad que `~/.gitconfig` y que la configuración de cada repositorio, y un cambio SHALL aplicarse en el siguiente `yoby open`, sin recrear el contenedor ni dar el aviso de contenedor desactualizado.

#### Scenario: Cambio sin recrear
- **WHEN** el contenedor de `api-fix` está en marcha, el perfil de identidad cambia su `email` y el usuario ejecuta `yoby open api-fix`
- **THEN** `git config user.email` en el mismo contenedor devuelve el correo nuevo, y no hay aviso de contenedor desactualizado

#### Scenario: Repositorio con identidad propia
- **WHEN** el perfil de identidad declara `ana@cliente.com`, `~/.gitconfig` declara `yo@perfil.dev` y un repositorio del workspace tiene `user.email = "bot@cliente.com"` en su configuración
- **THEN** `git config user.email` devuelve `bot@cliente.com` en ese repositorio y `yo@perfil.dev` en otro sin identidad propia

#### Scenario: Identidad retirada
- **WHEN** el perfil de identidad deja de declarar `[git]`, el host no tiene identidad global y el usuario ejecuta `yoby open api-fix`
- **THEN** `git config user.email` en el contenedor ya no devuelve el correo anterior

#### Scenario: Contenedor creado antes del montaje
- **WHEN** el contenedor de `api-fix` se creó sin el montaje de `git/` y el usuario ejecuta `yoby open api-fix`
- **THEN** el resultado incluye el aviso de contenedor desactualizado y git dentro del contenedor no tiene identidad puesta por yoby hasta `yoby open api-fix --recreate`

### Requirement: Experiencia que no incluye la identidad de git
Si la identidad de git del workspace no está vacía y su experiencia no declara que la incluye, `yoby open` SHALL terminar igual y avisar que la identidad de git no se aplica, sugiriendo `yoby experience upgrade <id>`, con `--target <target>` en un target remoto. Con `--here`, el aviso SHALL escribirse en la salida de error antes de conectar la terminal.

#### Scenario: Experiencia anterior a la identidad
- **WHEN** el perfil de identidad de `api-fix` declara `[git]`, la experiencia registrada de `api-fix` no declara que incluye la identidad de git, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando termina con código 0 e incluye un aviso que dice que la identidad de git no se aplica y sugiere `yoby experience upgrade api-fix`

#### Scenario: Experiencia anterior conservada al recrear
- **WHEN** la experiencia registrada de `api-fix` es la `v2`, sin la identidad ni bases persistibles, yoby trae fijada una posterior, el perfil no declara carpetas persistentes, el perfil de identidad declara `[git]`, y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** el contenedor nuevo usa la `v2` y el resultado incluye el aviso de identidad no aplicada

#### Scenario: Sin identidad que aplicar
- **WHEN** la experiencia registrada de `api-fix` no incluye la identidad, el perfil de identidad no declara `[git]` y el host no tiene identidad global
- **THEN** `yoby open api-fix` no incluye el aviso de identidad no aplicada

#### Scenario: Aviso con la terminal actual
- **WHEN** se da el caso del aviso y el usuario ejecuta `yoby open api-fix --here`
- **THEN** el aviso aparece en la salida de error antes de conectar la sesión de zellij

### Requirement: Entorno de la terminal en la sesión

Al conectarse a la sesión de zellij del workspace con `yoby open` (con o sin `--here`) o `yoby attach`, en local o en remoto, el sistema SHALL pasar a la conexión el `TERM` y el `COLORTERM` de la terminal, leídos en la máquina que ejecuta yoby. Un `TERM` no utilizable MUST reemplazarse por `xterm-256color`, y `COLORTERM` MUST pasarse solo si indica color real. Las sesiones de las lanes quedan fuera.

#### Scenario: Terminal con color real
- **WHEN** el usuario ejecuta `yoby attach api-fix` desde una terminal con `TERM=xterm-kitty` y `COLORTERM=truecolor`
- **THEN** la sesión de zellij se conecta con `TERM=xterm-kitty` y `COLORTERM=truecolor`, y un panel nuevo de una sesión creada en esa conexión los tiene

#### Scenario: TERM ausente o inválido
- **WHEN** `TERM` está vacío, vale `dumb` o tiene un carácter fuera de `[A-Za-z0-9._+-]`, como un espacio
- **THEN** la sesión se conecta con `TERM=xterm-256color`

#### Scenario: COLORTERM que no indica color real
- **WHEN** `COLORTERM` está vacío o vale `yes` (solo `truecolor` y `24bit` indican color real)
- **THEN** la conexión no define `COLORTERM`

#### Scenario: Target remoto
- **WHEN** `api-fix` está en el target remoto `remoto` y el usuario ejecuta `yoby attach api-fix` desde una terminal con `TERM=xterm-ghostty` y `COLORTERM=truecolor`
- **THEN** el yoby del target conecta la sesión con esos dos valores, leídos en el host

### Requirement: Apagar un workspace
`yoby workspace stop <ws>` SHALL detener el contenedor del workspace y los de sus servicios, también los encendidos a pedido, en su target, local o remoto, sin eliminarlos ni preguntar, y MUST NOT cambiar las carpetas del workspace, los datos de los servicios ni el catálogo. La salida SHALL avisar que se cerraron las sesiones y los procesos que tenía. `yoby open <ws>` lo vuelve a arrancar. Si Docker no detiene alguno, MUST fallar con código 1 y `workspace.stop_failed`.

#### Scenario: Apagar y volver a abrir
- **WHEN** el contenedor de `api-fix` está en marcha, el usuario creó `~/nota` dentro de él, y ejecuta `yoby workspace stop api-fix` y después `yoby open api-fix`
- **THEN** `stop` termina con código 0 y deja el contenedor detenido
- **AND** `open` arranca el mismo contenedor, donde `~/nota` existe

#### Scenario: Apagar en un target remoto
- **WHEN** el contenedor de `api-fix` está en marcha en el target remoto `server` y el usuario ejecuta `yoby workspace stop api-fix`
- **THEN** el comando termina con código 0 y el contenedor queda detenido en `server`

#### Scenario: Servicio a pedido encendido
- **WHEN** `api-fix` tiene encendidos `postgres` y `oracle`, que es a pedido, y el usuario ejecuta `yoby workspace stop api-fix`
- **THEN** quedan detenidos los tres contenedores, y los datos de los dos servicios siguen

### Requirement: Apagar un workspace que no está en marcha
Si el contenedor del workspace ya está detenido o no existe, `yoby workspace stop` SHALL terminar con código 0, sin modificar nada salvo detener los servicios que sigan encendidos y cerrar sus ventanas en este host, e informar cuál de los dos casos encontró.

#### Scenario: Ya estaba apagado
- **WHEN** el contenedor de `api-fix` está detenido y el usuario ejecuta `yoby workspace stop api-fix`
- **THEN** el comando termina con código 0 e informa que ya estaba apagado

#### Scenario: Servicios que quedaron encendidos
- **WHEN** el contenedor de `api-fix` ya no existe, `postgres` sigue encendido, y el usuario ejecuta `yoby workspace stop api-fix`
- **THEN** `postgres` queda detenido, y el comando termina con código 0 y lo informa

### Requirement: Listar los workspaces
`yoby workspace list` SHALL mostrar todos los workspaces del catálogo, ordenados por identificador, con su proyecto, las labels de su proyecto, su target, su perfil de identidad, su última apertura en este host y su estado: `running`, `stopped`, `not_created` si no tiene contenedor, `foreign` si el que hay es de otra raíz, o `unknown`. Con `--json` SHALL incluir además su ícono. MUST NOT modificar nada, salvo la copia del binario en un target remoto, ni esperar la exclusión de un workspace.

#### Scenario: Estados distintos
- **WHEN** `api-fix` está en marcha, `web` está detenido, `docs` nunca se abrió, y el usuario ejecuta `yoby workspace list --json`
- **THEN** la salida trae los tres con estado `running`, `stopped` y `not_created`

#### Scenario: Labels heredadas
- **WHEN** el proyecto `pagos` tiene la label `acme`, `infra` no tiene ninguna, y el usuario ejecuta `yoby workspace list --json`
- **THEN** los workspaces de `pagos` traen `acme` y los de `infra`, una lista vacía

#### Scenario: Ícono de cada workspace
- **WHEN** el proyecto `pr-32` tiene el ícono `dogs:pr-32`, `pr-32-srv` no declara uno y `otro` declara `rings:remoto`, y el usuario ejecuta `yoby workspace list --json`
- **THEN** `pr-32-srv` trae `icon` `dogs:pr-32-srv` y `otro`, `rings:remoto`

#### Scenario: Catálogo sin workspaces
- **WHEN** el catálogo no tiene workspaces y el usuario ejecuta `yoby workspace list`
- **THEN** el comando termina con código 0 e informa que no hay ninguno

### Requirement: Estado que no se puede consultar
Si `yoby workspace list` no puede consultar un target, porque es inalcanzable, no acepta la conexión en 10 segundos, se corta o su Docker no está disponible, SHALL mostrar sus workspaces con estado `unknown`, incluir un aviso con el target y la causa, y terminar con código 0. Los demás targets SHALL consultarse igual.

#### Scenario: Servidor apagado
- **WHEN** `api-fix` está en la máquina actual, `web` está en el target remoto `server`, que no responde, y el usuario ejecuta `yoby workspace list`
- **THEN** el comando termina con código 0, `api-fix` muestra su estado real, `web` muestra `unknown` y hay un aviso que nombra `server`

#### Scenario: Primera conexión con una subida lenta
- **WHEN** `server` acepta la conexión, todavía no tiene la copia de yoby, y subirla tarda más de 10 segundos
- **THEN** `yoby workspace list` espera la subida y muestra el estado real de sus workspaces

### Requirement: Borrar un workspace
`yoby workspace delete <ws>`, una vez confirmado, SHALL eliminar el contenedor del workspace, los de sus servicios con sus datos, y su red, la carpeta `<raíz>/workspaces/<ws>/` con todo su contenido, y `workspaces/<ws>.toml`, con un commit local. MUST NOT tocar `user/`, los demás workspaces ni nada fuera de esa carpeta, aunque dentro haya enlaces simbólicos. El nombre SHALL ser siempre un argumento, sin tomarlo de `YOBY_WORKSPACE`.

#### Scenario: Borrar y volver a crear
- **WHEN** el usuario confirma el borrado de `api-fix` y después ejecuta `yoby workspace create api-fix --project api`
- **THEN** el borrado termina con código 0, no quedan su contenedor, su red, su carpeta ni su archivo del catálogo, y hay un commit que registra el borrado
- **AND** la creación termina con código 0

#### Scenario: Enlace hacia afuera
- **WHEN** `sandbox/` de `api-fix` tiene un enlace simbólico a una carpeta fuera del workspace y el usuario confirma el borrado
- **THEN** la carpeta enlazada conserva su contenido

#### Scenario: Carpetas de solo lectura
- **WHEN** `sandbox/` de `api-fix` tiene archivos dentro de una carpeta del usuario con permisos `0555` y el usuario confirma el borrado
- **THEN** el borrado termina con código 0 y la carpeta del workspace no existe

#### Scenario: Ya se borró desde otro host
- **WHEN** `api-fix` está en el catálogo de este host, en el target no quedan ni su contenedor ni su carpeta, y el usuario confirma el borrado
- **THEN** el comando termina con código 0 y `workspaces/api-fix.toml` no existe

#### Scenario: Workspace con una base
- **WHEN** `api-fix` tiene el servicio `postgres` con datos, `api-main`, del mismo proyecto, también, y el usuario confirma el borrado de `api-fix`
- **THEN** no quedan el contenedor ni los datos de `postgres` de `api-fix`, y los de `api-main` siguen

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

### Requirement: Repositorio que no se puede revisar
Un repositorio o worktree que no se puede revisar entero SHALL informarse como trabajo en riesgo, con su causa: está dañado, no es un repositorio de Git, Git no pudo leer una parte o avisó de un problema, su configuración apunta a otro checkout, tiene una operación de Git a medias, submódulos con contenido o archivos con un filtro de Git, o falta la imagen con la que yoby corre Git. MUST NOT tratarse como limpio.

#### Scenario: Repositorio dañado
- **WHEN** `repositories/api/.git` está dañado y el usuario ejecuta `yoby workspace delete api-fix`
- **THEN** la revisión informa que `api` no se pudo revisar y exige escribir el nombre

#### Scenario: Carpeta ilegible
- **WHEN** `api` tiene una carpeta sin rastrear que Git no puede leer, y todo lo demás está limpio
- **THEN** la revisión informa que `api` no se pudo revisar entero

#### Scenario: Configuración que apunta a otra copia
- **WHEN** `api` tiene un cambio sin commitear y su `core.worktree` apunta a otra carpeta que está limpia
- **THEN** la revisión informa que `api` no se pudo revisar

#### Scenario: Submódulo con una rama sin subir
- **WHEN** un submódulo de `api` tiene commits sin subir en una rama local, y está de vuelta en el commit que registra `api`, que está limpio
- **THEN** la revisión informa que `api` tiene submódulos sin revisar y exige escribir el nombre

#### Scenario: Rebase a medias
- **WHEN** `api` tiene un `git rebase --autostash` detenido a la mitad, que apartó un cambio sin commitear, y el resto está limpio
- **THEN** la revisión informa que `api` tiene una operación a medias y exige escribir el nombre

#### Scenario: Ramas ilegibles
- **WHEN** `api` tiene una rama con un commit sin subir, dentro de una carpeta de `.git/refs/heads/` que no se puede leer
- **THEN** la revisión informa que `api` no se pudo revisar entero

#### Scenario: Filtro que oculta un cambio
- **WHEN** un archivo rastreado de `api` tiene un cambio, y un filtro de Git hace que `git status` lo dé por limpio
- **THEN** la revisión informa que `api` tiene archivos con un filtro y exige escribir el nombre

#### Scenario: Falta la imagen
- **WHEN** la imagen de la experiencia de `api-fix` no está en Docker y el usuario ejecuta `yoby workspace delete api-fix`
- **THEN** la revisión informa sus repositorios como no revisados, sin descargar nada

### Requirement: Revisión que falla
Si Docker deja de responder, o el contenedor de Git no arranca o se cae, `yoby workspace delete` MUST fallar con código 1, sin borrar nada, en vez de informarlo como estado de los repositorios: con `docker.unavailable` o `workspace.review_failed`. Si se corta la conexión con el target, MUST fallar con `target.ssh_failed`.

#### Scenario: El contenedor de Git se cae
- **WHEN** el contenedor de Git termina a mitad de la revisión de `api-fix`
- **THEN** el comando falla con código 1 y `workspace.review_failed`, no pide confirmar y nada cambia

### Requirement: Confirmación del borrado
En una terminal interactiva y sin `--json`, `yoby workspace delete` SHALL mostrar la revisión y pedir un sí o no si no hay trabajo en riesgo; si lo hay, SHALL exigir el nombre exacto del workspace. `--yes` SHALL reemplazar solo el sí o no, y `--yes --discard-work <ws>` también el nombre. Otra respuesta, una línea sin terminar o Ctrl+C MUST dejar todo como estaba y fallar con código 1 y `workspace.delete_cancelled`.

#### Scenario: Todo a salvo
- **WHEN** `api-fix` no tiene trabajo en riesgo y el usuario responde que sí
- **THEN** `api-fix` se borra

#### Scenario: Nombre correcto
- **WHEN** `api-fix` tiene cambios sin commitear y el usuario escribe `api-fix`
- **THEN** `api-fix` se borra con esos cambios

#### Scenario: Nombre con espacios o sin terminar
- **WHEN** `api-fix` tiene cambios sin commitear y el usuario escribe ` api-fix ` y Enter, o `api-fix` y Ctrl+D en vez de Enter
- **THEN** el comando falla con `workspace.delete_cancelled` y nada cambia

#### Scenario: --yes en una terminal
- **WHEN** el usuario ejecuta `yoby workspace delete api-fix --yes` en una terminal
- **THEN** si no hay trabajo en riesgo se borra sin preguntar, y si lo hay se pide el nombre

#### Scenario: Responder sí con trabajo en riesgo
- **WHEN** `api-fix` tiene cambios sin commitear y el usuario escribe `s`
- **THEN** el comando falla con `workspace.delete_cancelled`, y el contenedor, la carpeta y el catálogo no cambian

### Requirement: Borrado sin preguntar
Sin terminal interactiva o con `--json`, `yoby workspace delete` MUST NOT preguntar. Sin `--yes`, SHALL informar la revisión, con código 0 y sin borrar nada. Con `--yes` SHALL borrar si no hay trabajo en riesgo; si lo hay, MUST fallar con código 1 y `workspace.unsaved_work` sin modificar nada, salvo que `--discard-work <ws>` repita el nombre. `--discard-work` sin `--yes`, o con otro nombre, MUST fallar como error de uso antes de tocar el target.

#### Scenario: Solo la revisión
- **WHEN** el usuario ejecuta `yoby workspace delete api-fix --json`
- **THEN** la salida trae la revisión con `deleted` en `false`, y nada cambia

#### Scenario: Trabajo en riesgo con --yes
- **WHEN** `api-fix` tiene un commit sin subir y se ejecuta `yoby workspace delete api-fix --yes --json`
- **THEN** falla con código 1 y `workspace.unsaved_work`, `error.details` trae la revisión, y nada cambia

#### Scenario: Descartar repitiendo el nombre
- **WHEN** `api-fix` tiene un commit sin subir y se ejecuta `yoby workspace delete api-fix --yes --discard-work api-fix --json`
- **THEN** `api-fix` se borra y la salida trae `deleted` en `true`

### Requirement: Trabajo que aparece después de la revisión
Si el borrado se confirmó sin trabajo en riesgo, `yoby workspace delete` SHALL detener el contenedor y revisar otra vez antes de eliminar nada. Si entonces hay trabajo en riesgo, MUST fallar con código 1 y `workspace.unsaved_work`, informarlo, y conservar el contenedor detenido, la carpeta y el catálogo.

#### Scenario: Un agente escribe durante la confirmación
- **WHEN** la revisión de `api-fix` no encontró trabajo en riesgo, un agente crea `nuevo.go` en `api` antes de que el usuario responda, y el usuario responde que sí
- **THEN** el comando falla con `workspace.unsaved_work`, informa el cambio en `api`, y `nuevo.go` sigue ahí

#### Scenario: La segunda revisión queda incompleta
- **WHEN** la primera revisión no encontró trabajo en riesgo, el usuario responde que sí, y en la segunda Git no puede leer una carpeta de `api`
- **THEN** el comando falla con `workspace.unsaved_work` y conserva el contenedor detenido, la carpeta y el catálogo

### Requirement: Borrado interrumpido
Si `yoby workspace delete` falla o se corta después de confirmar, el workspace SHALL seguir en el catálogo hasta que ya no estén su contenedor, su red y su carpeta, y repetir el comando SHALL completar el borrado. MUST NOT quedar una carpeta a medio borrar en `<raíz>/workspaces/<ws>/`. Si algo no se puede borrar, MUST fallar con código 1 y `workspace.delete_failed`, indicando qué y la causa.

#### Scenario: Carpeta que no se puede borrar
- **WHEN** `api-fix` tiene archivos de otro usuario del sistema que yoby no puede borrar, y el usuario confirma el borrado
- **THEN** el comando falla con `workspace.delete_failed` e indica una ruta, y `workspaces/api-fix.toml` sigue en el catálogo
- **AND** cuando el usuario corrige los permisos y repite el comando, termina con código 0

#### Scenario: Commit que falla
- **WHEN** el contenedor y la carpeta ya se borraron y falla el commit del catálogo
- **THEN** el comando falla con código 1, `workspaces/api-fix.toml` sigue en el catálogo, y repetirlo completa el borrado

#### Scenario: Corte antes del commit
- **WHEN** yoby termina de golpe después de quitar `workspaces/api-fix.toml` del disco y antes de su commit, y el usuario repite `yoby workspace delete api-fix`
- **THEN** yoby toma el workspace del último commit del catálogo, vuelve a revisar y confirmar, y termina con código 0 y el borrado registrado

### Requirement: Red del workspace al borrar
`yoby workspace delete` SHALL eliminar la red del proyecto de compose del workspace antes que su carpeta. Si no existe, SHALL seguir. Una red con ese nombre que no es de ese proyecto de compose MUST NOT tocarse.

#### Scenario: Red en uso
- **WHEN** el usuario conectó otro contenedor a la red de `api-fix` y confirma el borrado
- **THEN** el comando falla con `workspace.delete_failed`, nombra la red, y la carpeta y `workspaces/api-fix.toml` siguen
- **AND** cuando el usuario desconecta ese contenedor y repite el comando, termina con código 0

### Requirement: Restos de un borrado cortado
Lo que quedó de un borrado confirmado y cortado SHALL borrarse al repetir el comando, sin revisarlo otra vez, y la revisión SHALL informarlo. Si en el lugar que yoby reserva para esos restos hay algo que no es una carpeta real, MUST fallar con `workspace.delete_failed` sin tocarlo.

#### Scenario: Repetir un borrado cortado
- **WHEN** un borrado confirmado de `api-fix` se cortó a la mitad de quitar su carpeta, y el usuario lo repite y confirma
- **THEN** el comando termina con código 0 y no queda nada de la carpeta de `api-fix` en el target

#### Scenario: Enlace en el lugar reservado
- **WHEN** el lugar reservado para los restos de `api-fix` es un enlace simbólico a `user/`
- **THEN** el comando falla con `workspace.delete_failed`, y el enlace y `user/` no cambian

### Requirement: Exclusión al apagar y borrar
`yoby workspace stop` y `yoby workspace delete` MUST tomar la misma exclusión por workspace que `yoby open`; `delete`, desde antes de la revisión hasta terminar. Si otro comando la tiene, MUST fallar con código 1 y `workspace.busy` sin modificar nada.

#### Scenario: Borrar mientras se abre
- **WHEN** un `yoby open api-fix` está en curso y el usuario ejecuta `yoby workspace delete api-fix`
- **THEN** falla con código 1 y `workspace.busy`, y nada cambia

### Requirement: Contenedor ajeno al apagar y borrar
Si el contenedor del proyecto de compose del workspace es de otra raíz de yoby, `yoby workspace stop` y `yoby workspace delete` MUST fallar con código 1 y `workspace.foreign_container`, sin modificar nada.

#### Scenario: Contenedor de otra raíz
- **WHEN** otra raíz del mismo usuario tiene en marcha el contenedor de su propio `api-fix`, y el usuario ejecuta `yoby workspace delete api-fix` en la raíz actual
- **THEN** falla con `workspace.foreign_container`, y ese contenedor sigue en marcha

### Requirement: Claves de los servidores Git del workspace
En cada `yoby open`, yoby SHALL escribir en `ssh/` del workspace, para cada host de los repositorios del proyecto con URL SSH, las claves que el `known_hosts` del usuario en el target tiene para ese host, con una configuración que hace que `ssh` dentro del contenedor las use como claves conocidas. yoby MUST NOT agregar claves que no estén en ese `known_hosts`.

#### Scenario: Solo los servidores del proyecto
- **WHEN** el proyecto de `api-fix` tiene un repositorio `git@github.com:…`, el `known_hosts` del usuario en el target tiene claves de `github.com` y de `gitlab.com`, y el usuario ejecuta `yoby open api-fix`
- **THEN** dentro del contenedor, sin terminal, `ssh -T git@github.com` pasa la verificación del host
- **AND** `ssh -o BatchMode=yes git@gitlab.com` falla por la verificación del host

#### Scenario: known_hosts con hosts cifrados
- **WHEN** el `known_hosts` del target tiene la entrada de `github.com` en forma cifrada (`HashKnownHosts`) y el usuario ejecuta `yoby open api-fix`
- **THEN** dentro del contenedor `ssh -T git@github.com` pasa la verificación del host

#### Scenario: Repositorios sin SSH
- **WHEN** todos los repositorios del proyecto usan HTTPS o una ruta local
- **THEN** `yoby open api-fix` termina con código 0 sin avisos de hosts, y `ssh/` del workspace no tiene claves

### Requirement: Forma de las claves copiadas
Cada línea copiada SHALL llevar como único nombre el host consultado (`[host]:puerto` si el puerto no es 22), con su marcador, su tipo y su clave, y sin comentario.

#### Scenario: Línea con varios nombres
- **WHEN** el `known_hosts` del target tiene la línea `github.com,privado.example ssh-ed25519 <clave> nota`, y el proyecto solo usa `github.com`
- **THEN** `ssh/known_hosts` tiene `github.com ssh-ed25519 <clave>` y no menciona `privado.example` ni `nota`

#### Scenario: Autoridad con comodín
- **WHEN** el `known_hosts` del target tiene `@cert-authority *.com ssh-ed25519 <clave de la CA>` y el proyecto usa `github.com`
- **THEN** `ssh/known_hosts` tiene `@cert-authority github.com ssh-ed25519 <clave de la CA>` y ningún comodín

### Requirement: Host que falta en el known_hosts del target
Si un host de los repositorios del proyecto no está en el `known_hosts` del usuario en el target, el resultado de `yoby open` SHALL incluir un aviso que lo nombre y sugiera conectarse una vez a él desde el target. Esto MUST NOT hacer fallar la apertura por sí solo; un clonado desde ese host falla como dice «Clonado fallido al abrir».

#### Scenario: Host que falta sin nada que clonar
- **WHEN** el proyecto tiene un repositorio `git@git.cliente.com:…` que ya existe en `repositories/` y el `known_hosts` del usuario en el target no tiene `git.cliente.com`
- **THEN** `yoby open api-fix` termina con código 0 y el resultado incluye un aviso que nombra `git.cliente.com`

#### Scenario: Host que falta con un clonado pendiente
- **WHEN** el repositorio de `git.cliente.com` falta en `repositories/` y el `known_hosts` del usuario en el target no tiene ese host
- **THEN** `yoby open api-fix` falla con código 1 porque el clonado no pasa la verificación del host

### Requirement: Claves aplicadas sin recrear
En un contenedor que ya tiene el montaje de `ssh/`, un cambio en las claves SHALL aplicarse en el siguiente `yoby open`, sin recrear el contenedor ni dar el aviso de contenedor desactualizado.

#### Scenario: Clave cambiada en el target
- **WHEN** el contenedor de `api-fix` tiene el montaje de `ssh/`, el usuario reemplaza en el `known_hosts` del target la clave de `github.com` y ejecuta `yoby open api-fix`
- **THEN** el mismo contenedor ve la clave nueva, y no hay aviso de contenedor desactualizado

### Requirement: Claves al abrir una lane
`yoby lane open`, cuando levanta el contenedor, MUST NOT vaciar ni cambiar `ssh/` del workspace, y SHALL crear la carpeta vacía si falta, para que el montaje tenga su origen.

#### Scenario: Lane después de abrir el workspace
- **WHEN** `yoby open api-fix` escribió las claves de `github.com` en `ssh/`, el contenedor está detenido y el usuario ejecuta `yoby lane open api-fix fix-1`
- **THEN** el contenedor arranca y `ssh/known_hosts` sigue teniendo las claves de `github.com`

### Requirement: Montajes que el workspace nunca tiene
El contenedor MUST NOT montar el home del host, `~/.ssh`, el socket de Docker, `.yoby/`, carpetas de otros workspaces ni identidades de otros perfiles.

#### Scenario: Sin carpetas del usuario
- **WHEN** se crea el contenedor de `api-fix`
- **THEN** ninguno de sus montajes es el home del host, `~/.ssh` del target, el socket de Docker ni `.yoby/`

### Requirement: Listar workspaces por label
Con `--label <label>`, repetible, `yoby workspace list` SHALL mostrar solo los workspaces cuyo proyecto tiene al menos una de esas labels. MUST NOT consultar los targets donde no queda ninguno, ni nombrar en la salida o en los avisos otros workspaces, otros targets ni las demás labels de los que muestra. Sin resultados, SHALL terminar con código 0 e informarlo.

#### Scenario: Un cliente
- **WHEN** `api-pagos` es de un proyecto con la label `acme`, `infra` es de uno con `globex` y está en el target `vps-1`, que no responde, y el usuario ejecuta `yoby workspace list --label acme`
- **THEN** la salida muestra `api-pagos`, no nombra `infra`, `globex` ni `vps-1`, y no espera a `vps-1`

#### Scenario: Proyecto con otra label
- **WHEN** el proyecto de `api-pagos` tiene las labels `acme` e `interno`, y el usuario ejecuta `yoby workspace list --label acme --json`
- **THEN** `api-pagos` trae solo la label `acme`

#### Scenario: Dos labels
- **WHEN** el usuario ejecuta `yoby workspace list --label acme --label globex`
- **THEN** la salida muestra los workspaces que tienen cualquiera de las dos

#### Scenario: Label sin workspaces
- **WHEN** ningún workspace tiene la label `otra` y el usuario ejecuta `yoby workspace list --label otra`
- **THEN** el comando termina con código 0 e informa que ninguno la tiene

### Requirement: Filtro por label que no se puede aplicar
Con `--label`, `yoby workspace list` MUST fallar con código 1 si la label no está en kebab-case, y si el catálogo o `local.toml` no son válidos, el error SHALL remitir a `yoby catalog validate` sin nombrar lo que está mal, porque puede ser algo que el filtro deja fuera.

#### Scenario: Error en el proyecto de otro cliente
- **WHEN** `projects/infra/project.toml` repite la label `globex` y el usuario ejecuta `yoby workspace list --label acme`
- **THEN** el comando falla con código 3 y remite a `yoby catalog validate`, sin nombrar `infra` ni `globex`

### Requirement: Última apertura
`yoby open` SHALL registrar en este host cuándo abrió bien un workspace, en una ventana o con `--here`, o fue a su ventana, desde el CLI o desde el manager. El registro MUST NOT ir al catálogo. Si no se puede escribir, `yoby open` SHALL terminar igual, con un aviso. `yoby workspace delete` SHALL quitarlo.

#### Scenario: Apertura correcta
- **WHEN** el usuario ejecuta `yoby open api-fix`, que abre su ventana, y después `yoby workspace list --json`
- **THEN** `api-fix` trae en `last_opened` la hora de esa apertura, y el catálogo no tiene cambios

#### Scenario: Ir a la ventana
- **WHEN** en Hyprland hay una ventana de `api-fix` y el usuario ejecuta `yoby open api-fix`, y después `yoby workspace list --json`
- **THEN** `api-fix` trae en `last_opened` la hora de ese `open`

#### Scenario: Apertura fallida
- **WHEN** `yoby open api-fix` falla al clonar
- **THEN** la última apertura de `api-fix` no cambia

#### Scenario: Otro host
- **WHEN** `api-fix` se abrió desde otro host y nunca desde este
- **THEN** en este host `last_opened` es nulo

### Requirement: Listado parcial de workspaces
Con `--target <t>`, `yoby workspace list` SHALL mostrar solo los workspaces de ese target y consultar solo ese; MUST fallar con código 1 y `target.not_found` si no existe. Con `--no-state`, SHALL mostrar los workspaces sin conectarse a ningún target, con estado `unchecked`. Las dos SHALL poder combinarse con `--label`.

#### Scenario: Un solo target
- **WHEN** `web` está en el target `server`, que no responde, y el usuario ejecuta `yoby workspace list --target laptop`
- **THEN** la salida trae los de `laptop` con su estado, sin esperar a `server`

#### Scenario: Sin consultar
- **WHEN** el usuario ejecuta `yoby workspace list --no-state --json`
- **THEN** la salida trae todos los workspaces con estado `unchecked`, sin ninguna conexión

### Requirement: Ventanas en la lista
En Hyprland, `yoby workspace list` SHALL decir si cada workspace tiene su ventana principal abierta en este host, sea cual sea su target. Fuera de Hyprland, o si no se pudo buscar, MUST NOT decir nada de las ventanas ni agregar avisos por eso.

#### Scenario: Con ventana abierta
- **WHEN** en Hyprland hay una ventana de `api-fix`, solo la de una lane de `web`, y el usuario ejecuta `yoby workspace list --json`
- **THEN** `api-fix` dice que tiene ventana, y `web`, que no

#### Scenario: Fuera de Hyprland
- **WHEN** no hay Hyprland y el usuario ejecuta `yoby workspace list --json`
- **THEN** ningún workspace dice nada de ventanas, y no hay avisos por eso

### Requirement: Ícono al crear un workspace
`yoby workspace create` SHALL aceptar `--icon <estilo>:<semilla>`, con las reglas del ícono de un workspace, y escribirlo en `workspaces/<id>.toml` salvo que coincida con el valor por defecto. Un `--icon` que no es válido MUST hacer fallar el comando con código 1 antes de crear nada.

#### Scenario: Con un ícono propio
- **WHEN** el usuario ejecuta `yoby workspace create pr-32-srv --project pr-32 --target srv --icon rings:remoto`
- **THEN** `workspaces/pr-32-srv.toml` declara `icon = "rings:remoto"`

#### Scenario: El de por defecto
- **WHEN** el proyecto `pr-32` tiene el ícono `dogs:pr-32` y el usuario crea `pr-32-srv` con `--icon dogs:pr-32-srv`
- **THEN** `workspaces/pr-32-srv.toml` no declara `icon`

#### Scenario: Ícono inválido
- **WHEN** el usuario ejecuta `yoby workspace create web --project pagos --icon acuarela:web`
- **THEN** el comando falla con código 1, lista los estilos admitidos y no crea nada

### Requirement: Editar el ícono de un workspace
`yoby workspace edit <id>` SHALL cambiar el ícono de `workspaces/<id>.toml` con `--icon <estilo>:<semilla>`, o volver al valor por defecto con `--no-icon` o con un `--icon` igual a él, quitando `icon` del archivo, sin tocar el resto del archivo ni el target, en un commit local que incluya solo ese archivo. Si no hay nada que cambiar y el archivo está registrado, SHALL terminar con código 0 sin commit.

#### Scenario: Cambiar el ícono
- **WHEN** el usuario ejecuta `yoby workspace edit pr-32-srv --icon rings:remoto`
- **THEN** `workspaces/pr-32-srv.toml` declara `icon = "rings:remoto"`, conserva lo demás, y hay un commit que solo incluye ese archivo

#### Scenario: Volver al de por defecto
- **WHEN** `pr-32-srv` declara `icon = "rings:remoto"` y el usuario ejecuta `yoby workspace edit pr-32-srv --no-icon`
- **THEN** el archivo ya no declara `icon` y el ícono de `pr-32-srv` vuelve a ser el estilo de su proyecto con `pr-32-srv` como semilla

#### Scenario: Elegir el de por defecto
- **WHEN** el proyecto `pr-32` tiene el ícono `dogs:pr-32`, `pr-32-srv` declara `icon = "rings:remoto"` y el usuario ejecuta `yoby workspace edit pr-32-srv --icon dogs:pr-32-srv`
- **THEN** el archivo ya no declara `icon`

#### Scenario: Edición cortada antes del commit
- **WHEN** `yoby workspace edit pr-32-srv --icon rings:remoto` se corta después de escribir el archivo y antes del commit, y el usuario lo repite
- **THEN** el comando registra el cambio en un commit local

#### Scenario: Sin cambios
- **WHEN** `pr-32-srv` declara `icon = "rings:remoto"`, registrado, y el usuario ejecuta `yoby workspace edit pr-32-srv --icon rings:remoto`
- **THEN** el comando termina con código 0, informa que no había nada que cambiar y no hay commit nuevo

### Requirement: Edición de un workspace rechazada
`yoby workspace edit` MUST fallar sin modificar nada: con código 2 si no se pide ningún cambio o se combinan `--icon` y `--no-icon`; con código 1 y `workspace.not_found` si el workspace no existe; con código 1 si el ícono no es válido; y con código 1 y `workspace.edit_unsupported` si el archivo declara `icon` de una forma que yoby no sabe editar; y con código 1 y `workspace.busy` si otro comando de este host está creando, editando o borrando ese workspace.

#### Scenario: Nada que editar
- **WHEN** el usuario ejecuta `yoby workspace edit pr-32-srv` sin opciones
- **THEN** el comando falla con código 2 y nombra `--icon` y `--no-icon`

#### Scenario: Workspace que no existe
- **WHEN** el usuario ejecuta `yoby workspace edit nada --icon rings:x`
- **THEN** el comando falla con código 1 y `workspace.not_found`, y no hay commit

#### Scenario: Ícono inválido
- **WHEN** el usuario ejecuta `yoby workspace edit pr-32-srv --icon acuarela:x`
- **THEN** el comando falla con código 1, lista los estilos admitidos, y el archivo no cambia

#### Scenario: Mientras se borra
- **WHEN** `yoby workspace delete pr-32-srv` está en curso en este host y el usuario ejecuta `yoby workspace edit pr-32-srv --icon rings:x`
- **THEN** el comando falla con código 1 y `workspace.busy`, y no deja la ficha escrita

#### Scenario: Mientras se crea
- **WHEN** `yoby workspace create pr-32-srv` ya escribió la ficha y todavía no hizo su commit, y el usuario ejecuta `yoby workspace edit pr-32-srv --icon rings:x`
- **THEN** el comando falla con código 1 y `workspace.busy`, y la ficha no cambia

#### Scenario: Borrar mientras se edita
- **WHEN** `yoby workspace edit pr-32-srv` está en curso en este host y el usuario ejecuta `yoby workspace delete pr-32-srv`
- **THEN** `delete` falla con `workspace.busy` antes de revisar el trabajo o tocar el target, y no cambia nada

#### Scenario: Forma que yoby no sabe editar
- **WHEN** `pr-32-srv` declara `icon` en varias líneas y el usuario ejecuta `yoby workspace edit pr-32-srv --icon rings:x`
- **THEN** el comando falla con código 1 y `workspace.edit_unsupported`, indica el archivo para editarlo a mano, y el archivo no cambia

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

### Requirement: Datos de los servicios en la revisión
La revisión de `yoby workspace delete` SHALL nombrar los servicios cuyos datos se borrarían, sin contarlos como trabajo en riesgo.

#### Scenario: Base con datos
- **WHEN** `postgres` de `api-fix` tiene datos, no hay trabajo en riesgo, y el usuario ejecuta `yoby workspace delete api-fix`
- **THEN** la revisión dice que se borrarían los datos de `postgres`, y pide confirmar con un sí o no
