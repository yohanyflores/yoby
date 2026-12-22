## ADDED Requirements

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

## MODIFIED Requirements

### Requirement: Montajes del workspace
El contenedor SHALL montar solo: `repositories/`, `lanes/`, `inbox/` y `sandbox/` en `/workspace/<carpeta>`; `state/` en `/persistent/state`; `user/ssh-agents/<perfil>/` en `/run/yoby/agent`, con `SSH_AUTH_SOCK=/run/yoby/agent/agent.sock`; en solo lectura, `git/` en `/etc/yoby/git` y `ssh/` en `/etc/ssh/ssh_config.d`; las capas de mise; los agentes, y cada carpeta persistente del perfil.

#### Scenario: Montajes exactos
- **WHEN** el perfil no declara carpetas persistentes y se crea el contenedor de `api-fix`
- **THEN** sus montajes son exactamente esos ocho, los tres de las capas de mise y los dos de los agentes, y `SSH_AUTH_SOCK` vale `/run/yoby/agent/agent.sock`

#### Scenario: Montajes con carpetas persistentes
- **WHEN** el perfil declara `"~/.local/share/nvim" = "user"` y `"~/.local/state/nvim" = "workspace"`, y se crea el contenedor de `api-fix`
- **THEN** además de los anteriores, `<raíz>/user/home/.local/share/nvim` está montada con escritura en `~/.local/share/nvim` y `<raíz>/workspaces/api-fix/home/.local/state/nvim`, en `~/.local/state/nvim`

#### Scenario: Contenedor creado antes del montaje de claves
- **WHEN** el contenedor de `api-fix` se creó sin el montaje de `ssh/` y el usuario ejecuta `yoby open api-fix`
- **THEN** el resultado incluye el aviso de contenedor desactualizado, y después de `yoby open api-fix --recreate` el contenedor tiene el montaje

### Requirement: Estructura del workspace
`yoby workspace create` SHALL crear, con el usuario del target y permisos `700` si faltan, la raíz y, en `user/`, `mise/`, `profile/`, `agents/`, `home/` e `identity-home/`, `identities/` y `ssh-agents/` con su `<perfil>/`. SHALL crear `workspaces/<id>/` con `.yoby/`, `repositories/`, `lanes/`, `inbox/`, `sandbox/`, `state/`, `mise/`, `services/`, `home/`, `git/` y `ssh/`. Si otros usuarios acceden a una raíz existente, también por un enlace simbólico, MUST fallar sin modificar nada.

#### Scenario: Primera vez en la máquina
- **WHEN** la raíz de yoby no existe y el usuario crea un workspace
- **THEN** la raíz existe con permisos `700` y el workspace tiene sus once carpetas, incluidas `lanes/`, `home/`, `git/` y `ssh/`
- **AND** existen `user/mise/`, `user/profile/`, `user/agents/`, `user/home/` y `user/identity-home/<perfil>/`

#### Scenario: Raíz accesible por otros
- **WHEN** la raíz de yoby existe con permisos `755`
- **THEN** el comando falla con código 1, indica la raíz y sus permisos, y no crea nada


### Requirement: Estructura verificada antes de cada arranque
Antes de levantar el contenedor, `yoby open` SHALL crear lo que falte de la estructura del workspace, con las mismas carpetas y permisos que `yoby workspace create`, y MUST fallar sin modificar nada si la raíz es accesible por otros usuarios. MUST NOT borrar ni cambiar el contenido que ya existe, salvo los archivos que yoby genera en cada apertura: `git/config`, `ssh/known_hosts` y `ssh/yoby.conf`.

#### Scenario: Carpeta del workspace borrada
- **WHEN** `api-fix` existe en el catálogo pero no existe `<raíz>/workspaces/api-fix/`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el workspace tiene sus once carpetas, sus repositorios clonados y su contenedor en marcha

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

### Requirement: Recrear el contenedor
Con `--recreate`, `yoby open` SHALL eliminar el contenedor del workspace, si existe, y crear uno nuevo. Las carpetas del workspace y su contenido MUST NOT cambiar, salvo los archivos que yoby genera en cada apertura: `git/config`, `ssh/known_hosts` y `ssh/yoby.conf`.

#### Scenario: Recrear
- **WHEN** el contenedor de `api-fix` está en marcha y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** hay un contenedor nuevo, con otro identificador, y el contenido de `repositories/`, `lanes/`, `inbox/`, `sandbox/`, `state/` y `home/` no cambió

#### Scenario: Recrear con una lane
- **WHEN** `yoby open <ws> --recreate` reemplaza un contenedor con montaje incorrecto por otro con la experiencia compatible registrada
- **THEN** el nuevo contenedor tiene el montaje correcto y los worktrees siguen siendo utilizables
