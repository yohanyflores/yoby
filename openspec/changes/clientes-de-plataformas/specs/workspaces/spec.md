## MODIFIED Requirements

### Requirement: Estructura del workspace
`yoby workspace create` SHALL crear, con el usuario del target y permisos `700` si no existen, la raíz de yoby y, en `user/`, `mise/`, `profile/`, `agents/`, `home/` e `identity-home/`, `identities/` y `ssh-agents/` con su `<perfil>/`. SHALL crear `workspaces/<id>/` con `.yoby/`, `repositories/`, `lanes/`, `inbox/`, `sandbox/`, `state/`, `mise/`, `services/`, `home/` y `git/`. Si otros usuarios pueden acceder a una raíz existente, también por un enlace simbólico, MUST fallar sin modificar nada.

#### Scenario: Primera vez en la máquina
- **WHEN** la raíz de yoby no existe y el usuario crea un workspace
- **THEN** la raíz existe con permisos `700` y el workspace tiene sus diez carpetas, incluidas `lanes/`, `home/` y `git/`
- **AND** existen `user/mise/`, `user/profile/`, `user/agents/`, `user/home/` y `user/identity-home/<perfil>/`

#### Scenario: Raíz accesible por otros
- **WHEN** la raíz de yoby existe con permisos `755`
- **THEN** el comando falla con código 1, indica la raíz y sus permisos, y no crea nada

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
