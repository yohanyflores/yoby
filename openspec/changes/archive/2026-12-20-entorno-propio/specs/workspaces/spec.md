## MODIFIED Requirements

### Requirement: Estructura del workspace
`yoby workspace create` SHALL crear, con el usuario del target y permisos `700` si no existen, la raíz de yoby y, en `user/`, `mise/`, `profile/`, `agents/`, `home/`, `identities/<perfil>/` y `ssh-agents/<perfil>/`. SHALL crear `workspaces/<id>/` con `.yoby/`, `repositories/`, `lanes/`, `inbox/`, `sandbox/`, `state/`, `mise/`, `services/`, `home/` y `git/`. Si la raíz ya existe y otros usuarios pueden acceder a ella, siguiendo un enlace simbólico si lo es, MUST fallar sin modificar nada.

#### Scenario: Primera vez en la máquina
- **WHEN** la raíz de yoby no existe y el usuario crea un workspace
- **THEN** la raíz existe con permisos `700` y el workspace tiene sus diez carpetas, incluidas `lanes/`, `home/` y `git/`
- **AND** existen `user/mise/`, `user/profile/`, `user/agents/` y `user/home/`

#### Scenario: Raíz accesible por otros
- **WHEN** la raíz de yoby existe con permisos `755`
- **THEN** el comando falla con código 1, indica la raíz y sus permisos, y no crea nada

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

### Requirement: Montajes del workspace
El contenedor SHALL montar solo: `repositories/`, `lanes/`, `inbox/` y `sandbox/` en `/workspace/<carpeta>`; `state/` en `/persistent/state`; `user/ssh-agents/<perfil>/` en `/run/yoby/agent`, con `SSH_AUTH_SOCK=/run/yoby/agent/agent.sock`; `git/` en `/etc/yoby/git`, en solo lectura; las capas de mise; los agentes, y cada carpeta persistente del perfil. MUST NOT montar el home del host, `~/.ssh`, el socket de Docker, `.yoby/`, carpetas de otros workspaces ni identidades de otros perfiles.

#### Scenario: Montajes exactos
- **WHEN** el perfil no declara carpetas persistentes y se crea el contenedor de `api-fix`
- **THEN** sus montajes son exactamente esos siete, los tres de las capas de mise y los dos de los agentes, y `SSH_AUTH_SOCK` vale `/run/yoby/agent/agent.sock`

#### Scenario: Montajes con carpetas persistentes
- **WHEN** el perfil declara `"~/.local/share/nvim" = "user"` y `"~/.local/state/nvim" = "workspace"`, y se crea el contenedor de `api-fix`
- **THEN** además de los anteriores, `<raíz>/user/home/.local/share/nvim` está montada con escritura en `~/.local/share/nvim` y `<raíz>/workspaces/api-fix/home/.local/state/nvim`, en `~/.local/state/nvim`

### Requirement: Recrear el contenedor
Con `--recreate`, `yoby open` SHALL eliminar el contenedor del workspace, si existe, y crear uno nuevo. Las carpetas del workspace y su contenido MUST NOT cambiar, salvo `git/config`, que yoby genera en cada apertura.

#### Scenario: Recrear
- **WHEN** el contenedor de `api-fix` está en marcha y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** hay un contenedor nuevo, con otro identificador, y el contenido de `repositories/`, `lanes/`, `inbox/`, `sandbox/`, `state/` y `home/` no cambió

#### Scenario: Recrear con una lane
- **WHEN** `yoby open <ws> --recreate` reemplaza un contenedor con montaje incorrecto por otro con la experiencia compatible registrada
- **THEN** el nuevo contenedor tiene el montaje correcto y los worktrees siguen siendo utilizables

## ADDED Requirements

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
Una carpeta persistente de nivel `user` SHALL guardarse bajo `<raíz>/user/home/` y ser la misma para todos los workspaces del usuario en ese target. Una de nivel `workspace` SHALL guardarse bajo `<raíz>/workspaces/<id>/home/` y ser solo de ese workspace.

#### Scenario: Compartida entre workspaces
- **WHEN** el perfil declara `"~/.local/share/nvim" = "user"`, y `api-fix` y `web` están en el mismo target
- **THEN** un archivo creado en `~/.local/share/nvim` del contenedor de `api-fix` se ve en el de `web`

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
