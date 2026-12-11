# Delta de workspaces

## ADDED Requirements

### Requirement: Compatibilidad de los repositorios con lanes
Los comandos `lane` y `attach --lane` MUST comprobar que Git en el target admite worktrees relativos. `lane open` MUST verificar la imagen seleccionada y la observada si reutiliza un contenedor, antes de arrancar o conectar. `open` y `attach` MUST verificar la imagen que usarán si un repo ya usa el formato relativo. Ante incompatibilidad MUST devolver código 1 y `lane.git_incompatible`, e indicar cómo actualizar Git o la experiencia, o recrear el contenedor.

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
- **WHEN** Git en el target es 2.47 y se ejecuta un comando `lane` o `attach --lane` sobre un workspace con un repo de formato relativo
- **THEN** devuelve `lane.git_incompatible` e indica que debe actualizar Git en el target, sin modificar el workspace

### Requirement: Contenedor anterior al montaje de lanes
Antes de arrancar o reutilizar un contenedor propio existente, `lane open` MUST verificar que `/workspace/lanes` sea un montaje escribible de `lanes/` de ese workspace. `open` y `attach` MUST comprobar lo mismo cuando reutilicen un contenedor con lanes registradas. Si el montaje falta o es incorrecto, MUST fallar con código 1 y `lane.mount_missing` e indicar `yoby open <ws> --recreate`, sin recrearlo por su cuenta.

#### Scenario: Contenedor propio sin montaje
- **WHEN** el workspace tiene un contenedor detenido que se creó sin el montaje de `lanes/`, y se ejecuta `lane open`
- **THEN** el error `lane.mount_missing` indica la recreación explícita, el contenedor conserva su ID y sigue detenido, y no se crean ramas ni worktrees

#### Scenario: Montaje incorrecto con lanes registradas
- **WHEN** el contenedor en marcha monta `/workspace/lanes` en solo lectura o desde otra carpeta, y Git tiene lanes registradas
- **THEN** `open` sin `--recreate` y `attach` fallan con `lane.mount_missing` sin reutilizar ni recrear ese contenedor

## MODIFIED Requirements

### Requirement: Estructura del workspace
`yoby workspace create` SHALL crear, con el usuario del target, la raíz de yoby, `user/mise/`, `user/profile/`, `user/agents/` y `user/identities/<perfil>/agent/` con permisos `700` si no existen, y `workspaces/<id>/` con `.yoby/`, `repositories/`, `lanes/`, `inbox/`, `sandbox/`, `state/`, `mise/` y `services/`. Si la raíz ya existe y otros usuarios pueden acceder a ella (siguiendo un enlace simbólico, si lo es), MUST fallar sin modificar nada.

#### Scenario: Primera vez en la máquina
- **WHEN** la raíz de yoby no existe y el usuario crea un workspace
- **THEN** la raíz existe con permisos `700` y el workspace tiene sus ocho carpetas, incluida `lanes/`
- **AND** existen `user/mise/`, `user/profile/` y `user/agents/`

#### Scenario: Raíz accesible por otros
- **WHEN** la raíz de yoby existe con permisos `755`
- **THEN** el comando falla con código 1, indica la raíz y sus permisos, y no crea nada

### Requirement: Estructura verificada antes de cada arranque
Antes de levantar el contenedor, `yoby open` SHALL crear lo que falte de la estructura del workspace, con las mismas carpetas y permisos que `yoby workspace create`, y MUST fallar sin modificar nada si la raíz es accesible por otros usuarios. MUST NOT borrar ni cambiar el contenido que ya existe.

#### Scenario: Carpeta del workspace borrada
- **WHEN** `api-fix` existe en el catálogo pero no existe `<raíz>/workspaces/api-fix/`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el workspace tiene sus ocho carpetas, sus repositorios clonados y su contenedor en marcha

#### Scenario: Contenido existente
- **WHEN** `sandbox/` tiene archivos y el usuario ejecuta `yoby open api-fix`
- **THEN** los archivos de `sandbox/` siguen iguales

#### Scenario: Workspace creado antes de las lanes
- **WHEN** un workspace existente carece de `lanes/` y se abre
- **THEN** yoby crea `lanes/` con los permisos de la estructura del workspace y conserva el contenido existente de las demás carpetas

### Requirement: Montajes del workspace
El contenedor SHALL montar `repositories/` en `/workspace/repositories`, `lanes/` en `/workspace/lanes`, `inbox/` en `/workspace/inbox`, `sandbox/` en `/workspace/sandbox`, `state/` en `/persistent/state`, `user/identities/<perfil>/agent/` en `/run/yoby/agent`, con `SSH_AUTH_SOCK=/run/yoby/agent/agent.sock`, y los montajes de capas de mise y agentes. MUST NOT montar nada más (home del host, `~/.ssh`, socket de Docker, `.yoby/`, carpetas de otros workspaces e identidades de otros perfiles).

#### Scenario: Montajes exactos
- **WHEN** el contenedor de `api-fix` se crea con la configuración de L1
- **THEN** sus montajes son exactamente esos seis, los tres de las capas de mise y los dos de los agentes, y `SSH_AUTH_SOCK` vale `/run/yoby/agent/agent.sock`

### Requirement: Recrear el contenedor
Con `--recreate`, `yoby open` SHALL eliminar el contenedor del workspace, si existe, y crear uno nuevo. Las carpetas del workspace y su contenido MUST NOT cambiar.

#### Scenario: Recrear
- **WHEN** el contenedor de `api-fix` está en marcha y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** hay un contenedor nuevo, con otro identificador, y el contenido de `repositories/`, `lanes/`, `inbox/`, `sandbox/` y `state/` no cambió

#### Scenario: Recrear con una lane
- **WHEN** `yoby open <ws> --recreate` reemplaza un contenedor con montaje incorrecto por otro con la experiencia compatible registrada
- **THEN** el nuevo contenedor tiene el montaje correcto y los worktrees siguen siendo utilizables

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

### Requirement: Conectarse a un workspace en marcha
`yoby attach <ws>` SHALL comprobar el catálogo, `local.toml`, el workspace, su target local, la terminal interactiva y Docker. Sin `--lane`, SHALL conectar a la sesión principal, creándola si falta. Con `--lane`, SHALL conectar solo a la sesión viva de la lane. Si el contenedor del proyecto de Compose no está listo, MUST fallar con código 1 y `workspace.not_running`, sugerir `yoby open <ws>` o `yoby lane open <ws> <nombre>` y MUST NOT arrancarlo. Al desconectarse, termina con código 0.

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
