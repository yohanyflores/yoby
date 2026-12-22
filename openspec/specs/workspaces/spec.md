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
`yoby workspace create` SHALL crear, con el usuario del target y permisos `700` si no existen, la raíz de yoby y, en `user/`, `mise/`, `profile/`, `agents/`, `home/` e `identity-home/`, `identities/` y `ssh-agents/` con su `<perfil>/`. SHALL crear `workspaces/<id>/` con `.yoby/`, `repositories/`, `lanes/`, `inbox/`, `sandbox/`, `state/`, `mise/`, `services/`, `home/` y `git/`. Si otros usuarios pueden acceder a una raíz existente, también por un enlace simbólico, MUST fallar sin modificar nada.

#### Scenario: Primera vez en la máquina
- **WHEN** la raíz de yoby no existe y el usuario crea un workspace
- **THEN** la raíz existe con permisos `700` y el workspace tiene sus diez carpetas, incluidas `lanes/`, `home/` y `git/`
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
`yoby open <ws>` SHALL preparar el workspace en su target, levantar su contenedor si no está en marcha y abrir una ventana de terminal conectada a su sesión (ver capacidad `terminal`). Si el workspace no existe en el catálogo, MUST fallar con código 1 y el código de error `workspace.not_found` sin modificar nada.

#### Scenario: Abrir un workspace creado
- **WHEN** `api-fix` existe en el catálogo, su target es la máquina actual y el usuario ejecuta `yoby open api-fix`
- **THEN** el contenedor de `api-fix` está en marcha y se abre una ventana conectada a su sesión

#### Scenario: Workspace inexistente
- **WHEN** no existe `workspaces/nada.toml` y el usuario ejecuta `yoby open nada`
- **THEN** el comando falla con código 1 y `error.code` vale `workspace.not_found`

### Requirement: Comprobaciones antes de abrir
`yoby open` MUST comprobar, antes de modificar nada y en este orden: catálogo y `local.toml` válidos, que el workspace existe, que su target no es inalcanzable, la terminal (la gráfica, o una terminal interactiva con `--here`), los permisos de la raíz, el largo de la ruta del socket del agente, las llaves del perfil si faltan repositorios, que Docker responde y que la imagen de experiencia está presente o se pudo descargar. Sin Docker, MUST fallar con código 1 y `docker.unavailable`.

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

### Requirement: Estructura verificada antes de cada arranque
Antes de levantar el contenedor, `yoby open` SHALL crear lo que falte de la estructura del workspace, con las mismas carpetas y permisos que `yoby workspace create`, y MUST fallar sin modificar nada si la raíz es accesible por otros usuarios. MUST NOT borrar ni cambiar el contenido que ya existe, salvo `git/config`, que yoby genera en cada apertura.

#### Scenario: Carpeta del workspace borrada
- **WHEN** `api-fix` existe en el catálogo pero no existe `<raíz>/workspaces/api-fix/`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el workspace tiene sus diez carpetas, sus repositorios clonados y su contenedor en marcha

#### Scenario: Contenido existente
- **WHEN** `sandbox/` tiene archivos y el usuario ejecuta `yoby open api-fix`
- **THEN** los archivos de `sandbox/` siguen iguales

#### Scenario: Workspace creado antes de las lanes
- **WHEN** un workspace existente carece de `lanes/` y se abre
- **THEN** yoby crea `lanes/` con los permisos de la estructura del workspace y conserva el contenido existente de las demás carpetas

#### Scenario: Workspace creado antes de las carpetas persistentes
- **WHEN** un workspace existente carece de `home/` y `git/`, y se abre
- **THEN** yoby crea `home/`, `git/` y `user/home/` con los permisos de la estructura, y conserva el contenido existente de las demás carpetas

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
El contenedor SHALL montar solo: `repositories/`, `lanes/`, `inbox/` y `sandbox/` en `/workspace/<carpeta>`; `state/` en `/persistent/state`; `user/ssh-agents/<perfil>/` en `/run/yoby/agent`, con `SSH_AUTH_SOCK=/run/yoby/agent/agent.sock`; `git/` en `/etc/yoby/git`, en solo lectura; las capas de mise; los agentes, y cada carpeta persistente del perfil. MUST NOT montar el home del host, `~/.ssh`, el socket de Docker, `.yoby/`, carpetas de otros workspaces ni identidades de otros perfiles.

#### Scenario: Montajes exactos
- **WHEN** el perfil no declara carpetas persistentes y se crea el contenedor de `api-fix`
- **THEN** sus montajes son exactamente esos siete, los tres de las capas de mise y los dos de los agentes, y `SSH_AUTH_SOCK` vale `/run/yoby/agent/agent.sock`

#### Scenario: Montajes con carpetas persistentes
- **WHEN** el perfil declara `"~/.local/share/nvim" = "user"` y `"~/.local/state/nvim" = "workspace"`, y se crea el contenedor de `api-fix`
- **THEN** además de los anteriores, `<raíz>/user/home/.local/share/nvim` está montada con escritura en `~/.local/share/nvim` y `<raíz>/workspaces/api-fix/home/.local/state/nvim`, en `~/.local/state/nvim`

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
Con `--recreate`, `yoby open` SHALL eliminar el contenedor del workspace, si existe, y crear uno nuevo. Las carpetas del workspace y su contenido MUST NOT cambiar, salvo `git/config`, que yoby genera en cada apertura.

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
`yoby open`, `lane open` y `lane close` MUST usar la misma exclusión por workspace que los cambios de experiencia. Si otro de esos comandos ya está mutando ese workspace, el siguiente MUST fallar con código 1 y `workspace.busy`, sin modificar nada. El mismo workspace es el mismo proyecto de compose, aunque lo abran dos raíces de yoby distintas.

#### Scenario: Dos aperturas a la vez
- **WHEN** un `yoby open api-fix` está en curso y el usuario ejecuta otro `yoby open api-fix`
- **THEN** el segundo falla con código 1 y `error.code` vale `workspace.busy`

#### Scenario: Dos raíces a la vez
- **WHEN** un `yoby open api-fix` de una raíz de yoby está en curso y el mismo usuario ejecuta `yoby open api-fix` desde otra raíz, con otro `this_target`
- **THEN** el segundo falla con código 1 y `error.code` vale `workspace.busy`

#### Scenario: Una actualización y el cierre de una lane
- **WHEN** una actualización con `--yes` tiene el candado del workspace y se ejecuta `lane close`
- **THEN** falla con `workspace.busy` y conserva los worktrees y la sesión

### Requirement: Sesión del workspace
La sesión de zellij del workspace SHALL llamarse como el workspace, y sus shells SHALL abrirse en el repositorio principal, `/workspace/repositories/<principal>`, o en `/workspace/repositories` si el proyecto no tiene repositorios.

#### Scenario: Directorio inicial
- **WHEN** el repositorio principal de `api-fix` es `api` y el usuario se conecta a su sesión
- **THEN** la shell abre en `/workspace/repositories/api`

### Requirement: Conectarse a un workspace en marcha
`yoby attach <ws>` SHALL comprobar el catálogo, `local.toml`, el workspace, su target, la terminal interactiva y Docker. Sin `--lane`, SHALL conectar a la sesión principal, creándola si falta. Con `--lane`, SHALL conectar solo a la sesión viva de la lane. Si el contenedor del proyecto de Compose no está listo, MUST fallar con código 1 y `workspace.not_running`, sugerir `yoby open <ws>` o `yoby lane open <ws> <nombre>` y MUST NOT arrancarlo. Al desconectarse, termina con código 0.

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

### Requirement: Abrir en la terminal actual
Con `--here`, `yoby open <ws>` SHALL hacer lo mismo que sin la opción, salvo abrir la ventana: al final SHALL conectar la terminal actual a la sesión, como `yoby attach`. No necesita kitty ni ghostty.

#### Scenario: Sin terminal gráfica
- **WHEN** ni kitty ni ghostty están instaladas y el usuario ejecuta `yoby open api-fix --here` en una terminal
- **THEN** el contenedor queda en marcha y la terminal actual se conecta a la sesión de `api-fix`

#### Scenario: Recrear y conectarse
- **WHEN** el contenedor de `api-fix` está en marcha y el usuario ejecuta `yoby open api-fix --here --recreate` en una terminal
- **THEN** la terminal actual se conecta a la sesión del contenedor nuevo, no a la del anterior

### Requirement: Resultado de la apertura
Al terminar bien sin `--here`, `yoby open` SHALL informar el workspace, el target, el identificador del contenedor, si se creó, se arrancó o ya estaba en marcha, los repositorios clonados en esa ejecución, la terminal usada y los avisos. Con `--json`, esos datos SHALL ir en el documento JSON del resultado.

#### Scenario: Resultado en JSON
- **WHEN** el usuario ejecuta `yoby open api-fix --json`
- **THEN** el JSON incluye el workspace, el target, el contenedor con su estado, los repositorios clonados, la terminal y los avisos
- **AND** no incluye ningún dato de instalación de runtime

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
Los comandos `lane` y `attach --lane` MUST comprobar que la imagen que ejecuta su Git admite worktrees relativos. `lane open` MUST verificar la imagen seleccionada y la observada si reutiliza un contenedor, antes de arrancar o conectar. `open` y `attach` MUST verificar la imagen que usarán si un repo ya usa el formato relativo. Ante incompatibilidad MUST devolver código 1 y `lane.git_incompatible`, e indicar cómo actualizar la experiencia o recrear el contenedor.

#### Scenario: Imagen anterior al soporte de lanes
- **WHEN** un workspace conserva una experiencia con Git 2.47 y el usuario intenta abrir su primera lane
- **THEN** el diagnóstico `lane.git_incompatible` indica que debe actualizar la experiencia y el comando no arranca el workspace ni cambia ramas, worktrees o el formato de los repositorios

#### Scenario: Experiencia incompatible seleccionada después de usar lanes
- **WHEN** `open` va a crear o recrear el contenedor con una experiencia sin Git compatible y un repositorio ya usa worktrees relativos
- **THEN** falla con `lane.git_incompatible` e indica `yoby experience upgrade <ws>` antes de usar la imagen

#### Scenario: Imagen observada antigua y registro compatible
- **WHEN** un repo ya usa el formato relativo, el contenedor observado usa Git antiguo y el registro apunta a una imagen compatible
- **THEN** `open` sin `--recreate`, `attach` y `lane open` fallan con `lane.git_incompatible` e indican `yoby open <ws> --recreate`
- **AND** el contenedor y el registro quedan intactos

#### Scenario: Git del target antiguo con un repositorio ya convertido
- **WHEN** Git en el target es 2.47, la imagen del workspace admite worktrees relativos y se ejecuta un comando `lane` o `attach --lane` sobre un workspace con un repo de formato relativo
- **THEN** el comando no falla por la versión de Git del target

### Requirement: Contenedor anterior al montaje de lanes
Antes de arrancar o reutilizar un contenedor propio existente, `lane open` MUST verificar que `/workspace/lanes` sea un montaje escribible de `lanes/` de ese workspace. `open` y `attach` MUST comprobar lo mismo cuando reutilicen un contenedor con lanes registradas. Si el montaje falta o es incorrecto, MUST fallar con código 1 y `lane.mount_missing` e indicar `yoby open <ws> --recreate`, sin recrearlo por su cuenta.

#### Scenario: Contenedor propio sin montaje
- **WHEN** el workspace tiene un contenedor detenido que se creó sin el montaje de `lanes/`, y se ejecuta `lane open`
- **THEN** el error `lane.mount_missing` indica la recreación explícita, el contenedor conserva su ID y sigue detenido, y no se crean ramas ni worktrees

#### Scenario: Montaje incorrecto con lanes registradas
- **WHEN** el contenedor en marcha monta `/workspace/lanes` en solo lectura o desde otra carpeta, y Git tiene lanes registradas
- **THEN** `open` sin `--recreate` y `attach` fallan con `lane.mount_missing` sin reutilizar ni recrear ese contenedor

### Requirement: Git de yoby sobre los repositorios expuestos
Un repositorio está expuesto desde que está en `repositories/` o en `lanes/`. Sobre un repositorio expuesto, yoby MUST NOT ejecutar Git en el target ni seguir en el target una ruta que salga de su contenido. En el target solo SHALL hacer lecturas ancladas y acotadas y escrituras ancladas de la estructura. Lo demás SHALL hacerlo en un contenedor de Git desechable. Ningún comando definido por la configuración, los atributos o los archivos `.git` de esos repositorios MUST ejecutarse en el target.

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
El contenedor de Git SHALL usar la imagen del workspace, sin red y con el usuario dueño de la raíz de yoby. Del target SHALL montar solo `repositories/` y `lanes/`, cada uno si existe y en su misma ruta, y el binario de yoby en solo lectura. MUST NOT montar nada más del target. SHALL eliminarse al terminar el comando, también si yoby muere. Un comando posterior SHALL eliminar los que haya dejado una ejecución cortada, sin tocar los de otra raíz de yoby ni los de un proceso vivo.

#### Scenario: Montajes exactos
- **WHEN** `lane diff` arranca el contenedor de Git de `api-fix`, que tiene `lanes/`
- **THEN** sus únicos montajes del target son `repositories/` y `lanes/`, en sus mismas rutas, y el binario de yoby en solo lectura, sin red

#### Scenario: Workspace sin lanes
- **WHEN** `api-fix` no tiene `lanes/` y el usuario ejecuta `lane list`
- **THEN** el contenedor de Git monta solo `repositories/` y el binario, y `lanes/` sigue sin existir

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
