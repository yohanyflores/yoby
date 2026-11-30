# Spec Delta

## ADDED Requirements

### Requirement: Abrir un workspace
`yoby open <ws>` SHALL preparar el workspace en su target, levantar su contenedor si no está en marcha y abrir una ventana de terminal conectada a su sesión (ver capacidad `terminal`). Si el workspace no existe en el catálogo, MUST fallar con código 1 y el código de error `workspace.not_found` sin modificar nada.

#### Scenario: Abrir un workspace creado
- **WHEN** `api-fix` existe en el catálogo, su target es la máquina actual y el usuario ejecuta `yoby open api-fix`
- **THEN** el contenedor de `api-fix` está en marcha y se abre una ventana conectada a su sesión

#### Scenario: Workspace inexistente
- **WHEN** no existe `workspaces/nada.toml` y el usuario ejecuta `yoby open nada`
- **THEN** el comando falla con código 1 y `error.code` vale `workspace.not_found`

### Requirement: Comprobaciones antes de abrir
`yoby open` MUST comprobar, antes de modificar nada y en este orden: catálogo y `local.toml` válidos, que el workspace existe, que su target es la máquina actual, la terminal (la gráfica, o una terminal interactiva con `--here`), los permisos de la raíz, el largo de la ruta del socket del agente, las llaves del perfil si faltan repositorios, que Docker responde y que existe la imagen de experiencia. Sin Docker, MUST fallar con código 1 y `docker.unavailable`.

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

### Requirement: Estructura verificada antes de cada arranque
Antes de levantar el contenedor, `yoby open` SHALL crear lo que falte de la estructura del workspace, con las mismas carpetas y permisos que `yoby workspace create`, y MUST fallar sin modificar nada si la raíz es accesible por otros usuarios. MUST NOT borrar ni cambiar el contenido que ya existe.

#### Scenario: Carpeta del workspace borrada
- **WHEN** `api-fix` existe en el catálogo pero no existe `<raíz>/workspaces/api-fix/`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el workspace tiene sus siete carpetas, sus repositorios clonados y su contenedor en marcha

#### Scenario: Contenido existente
- **WHEN** `sandbox/` tiene archivos y el usuario ejecuta `yoby open api-fix`
- **THEN** los archivos de `sandbox/` siguen iguales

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
`yoby open` SHALL generar en `.yoby/` del workspace la configuración del contenedor y usar solo esa. MUST NOT leer ni aplicar la configuración de devcontainer que traiga un repositorio del workspace.

#### Scenario: Repositorio con su propio devcontainer
- **WHEN** el repositorio principal trae `.devcontainer/devcontainer.json` con otra imagen y un `postCreateCommand`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el contenedor usa la imagen de experiencia y ese `postCreateCommand` no se ejecuta

### Requirement: Montajes del workspace
El contenedor SHALL montar `repositories/` en `/workspace/repositories`, `inbox/` en `/workspace/inbox`, `sandbox/` en `/workspace/sandbox`, `state/` en `/persistent/state` y `user/identities/<perfil>/agent/` en `/run/yoby/agent`, con `SSH_AUTH_SOCK=/run/yoby/agent/agent.sock`. MUST NOT montar nada más: ni el home del host, ni `~/.ssh`, ni el socket de Docker, ni `.yoby/`, ni carpetas de otros workspaces.

#### Scenario: Montajes exactos
- **WHEN** el contenedor de `api-fix` está en marcha
- **THEN** sus montajes son exactamente esos cinco, y `SSH_AUTH_SOCK` vale `/run/yoby/agent/agent.sock`

### Requirement: Historial de la shell persistente
La shell del workspace SHALL guardar cada comando en su historial, en `/persistent/state/`, en cuanto se ejecuta, para que sobreviva a recrear el contenedor aunque la shell no haya terminado.

#### Scenario: Historial tras recrear
- **WHEN** el usuario ejecuta un comando en la shell del workspace y, sin cerrar esa shell, ejecuta `yoby open api-fix --recreate`
- **THEN** el comando aparece en el historial de la shell del contenedor nuevo

### Requirement: Contenedor identificado por etiquetas
El contenedor SHALL llevar las etiquetas `yoby.workspace=<ws>`, `yoby.project=<proyecto>` y `yoby.owner=<UID del usuario del target>`, y yoby SHALL encontrarlo por ellas. Su estado se consulta en Docker y MUST NOT guardarse en el catálogo.

#### Scenario: Un contenedor por workspace
- **WHEN** el usuario ejecuta `yoby open api-fix` dos veces
- **THEN** hay un solo contenedor con la etiqueta `yoby.workspace=api-fix`
- **AND** el catálogo no cambia

### Requirement: Sin política de reinicio
El contenedor del workspace MUST NOT tener política de reinicio: solo `yoby open` lo arranca, después de verificar sus carpetas.

#### Scenario: Política de reinicio
- **WHEN** el contenedor de `api-fix` está en marcha
- **THEN** `docker inspect` informa que no tiene política de reinicio

### Requirement: Contenedor existente
Si el contenedor del workspace ya está en marcha, `yoby open` SHALL usarlo sin recrearlo. Si existe pero está detenido, SHALL arrancarlo de nuevo, sin crear otro.

#### Scenario: Contenedor detenido
- **WHEN** el contenedor de `api-fix` existe detenido y el usuario ejecuta `yoby open api-fix`
- **THEN** ese mismo contenedor queda en marcha y no se crea otro

### Requirement: Recrear el contenedor
Con `--recreate`, `yoby open` SHALL eliminar el contenedor del workspace, si existe, y crear uno nuevo. Las carpetas del workspace y su contenido MUST NOT cambiar.

#### Scenario: Recrear
- **WHEN** el contenedor de `api-fix` está en marcha y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** hay un contenedor nuevo, con otro identificador, y el contenido de `repositories/`, `inbox/`, `sandbox/` y `state/` no cambió

### Requirement: Aviso de contenedor desactualizado
Si el contenedor existente se creó con otra imagen de experiencia o con una configuración distinta de la que generaría yoby, `yoby open` SHALL usarlo igual y avisar en su resultado que está desactualizado, sugiriendo `--recreate`. MUST NOT recrearlo por su cuenta. Las imágenes que derive el motor para ajustar el UID MUST NOT contar como otra imagen.

#### Scenario: Imagen reconstruida
- **WHEN** el contenedor de `api-fix` está en marcha, el usuario cambia una fuente de la experiencia, la reconstruye con `experience/build.sh` y ejecuta `yoby open api-fix`
- **THEN** el contenedor es el mismo y el resultado incluye un aviso que sugiere `--recreate`

#### Scenario: UID distinto del de la imagen
- **WHEN** el UID del usuario del target no coincide con el del usuario de la imagen, nada cambió desde que se creó el contenedor de `api-fix`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el resultado no incluye ningún aviso de contenedor desactualizado

### Requirement: Aperturas simultáneas
Si otro `yoby open` del mismo workspace está en curso, `yoby open` MUST fallar con código 1 y el código de error `workspace.busy`, sin modificar nada.

#### Scenario: Dos aperturas a la vez
- **WHEN** un `yoby open api-fix` está en curso y el usuario ejecuta otro `yoby open api-fix`
- **THEN** el segundo falla con código 1 y `error.code` vale `workspace.busy`

### Requirement: Sesión del workspace
La sesión de zellij del workspace SHALL llamarse como el workspace, y sus shells SHALL abrirse en el repositorio principal, `/workspace/repositories/<principal>`, o en `/workspace/repositories` si el proyecto no tiene repositorios.

#### Scenario: Directorio inicial
- **WHEN** el repositorio principal de `api-fix` es `api` y el usuario se conecta a su sesión
- **THEN** la shell abre en `/workspace/repositories/api`

### Requirement: Conectarse a un workspace en marcha
`yoby attach <ws>` SHALL comprobar el catálogo, `local.toml`, que el workspace existe, que su target es la máquina actual, la terminal interactiva y Docker, y conectarse a la sesión, creándola si no existe. Si el contenedor no está en marcha o falta su configuración generada o el runtime, MUST fallar con código 1 y `workspace.not_running`, sugerir `yoby open <ws>` y MUST NOT arrancarlo. Al desconectarse, termina con código 0.

#### Scenario: Contenedor detenido
- **WHEN** el contenedor de `api-fix` no está en marcha y el usuario ejecuta `yoby attach api-fix` en una terminal
- **THEN** el comando falla con código 1, `error.code` vale `workspace.not_running` y el mensaje sugiere `yoby open api-fix`

#### Scenario: Volver a la sesión
- **WHEN** el usuario dejó un proceso corriendo en la sesión de `api-fix`, cerró la ventana y ejecuta `yoby attach api-fix`
- **THEN** está otra vez en la misma sesión, con el proceso todavía corriendo

#### Scenario: Desconectarse
- **WHEN** el usuario está conectado con `yoby attach api-fix` y se desconecta de la sesión de zellij
- **THEN** `yoby attach` termina con código 0 y el contenedor y la sesión siguen en marcha

### Requirement: Abrir en la terminal actual
Con `--here`, `yoby open <ws>` SHALL hacer lo mismo que sin la opción, salvo abrir la ventana: al final SHALL conectar la terminal actual a la sesión, como `yoby attach`. No necesita kitty ni ghostty.

#### Scenario: Sin terminal gráfica
- **WHEN** ni kitty ni ghostty están instaladas y el usuario ejecuta `yoby open api-fix --here` en una terminal
- **THEN** el contenedor queda en marcha y la terminal actual se conecta a la sesión de `api-fix`

### Requirement: Resultado de la apertura
Al terminar bien sin `--here`, `yoby open` SHALL informar el workspace, el target, el identificador del contenedor, si se creó, se arrancó o ya estaba en marcha, los repositorios clonados en esa ejecución, si se instaló el runtime, la terminal usada y los avisos. Con `--json`, esos datos SHALL ir en el documento JSON del resultado.

#### Scenario: Resultado en JSON
- **WHEN** el usuario ejecuta `yoby open api-fix --json`
- **THEN** el JSON incluye el workspace, el target, el contenedor con su estado, los repositorios clonados, la instalación del runtime, la terminal y los avisos
