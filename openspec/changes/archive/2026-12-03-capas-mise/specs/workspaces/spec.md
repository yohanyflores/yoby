## ADDED Requirements

### Requirement: Montajes de las capas de mise
El contenedor SHALL montar `user/mise/` del target en `~/.local/share/mise`, y en solo lectura `mise/` del workspace en `/workspace/.mise` y `user/profile/` en `~/.config/mise`.

#### Scenario: Capas montadas
- **WHEN** el contenedor de `api-fix` está en marcha
- **THEN** `/workspace/.mise` y `~/.config/mise` son montajes de solo lectura, y `~/.local/share/mise` es un montaje escribible de `user/mise/`

## MODIFIED Requirements

### Requirement: Estructura del workspace
`yoby workspace create` SHALL crear, con el usuario del target, la raíz de yoby, `user/mise/`, `user/profile/` y `user/identities/<perfil>/agent/` con permisos `700` si no existen, y `workspaces/<id>/` con `.yoby/`, `repositories/`, `inbox/`, `sandbox/`, `state/`, `mise/` y `services/`. Si la raíz ya existe y otros usuarios pueden acceder a ella (siguiendo un enlace simbólico, si lo es), MUST fallar sin modificar nada.

#### Scenario: Primera vez en la máquina
- **WHEN** la raíz de yoby no existe y el usuario crea un workspace
- **THEN** la raíz existe con permisos `700` y el workspace tiene sus siete carpetas
- **AND** existen `user/mise/` y `user/profile/`

#### Scenario: Raíz accesible por otros
- **WHEN** la raíz de yoby existe con permisos `755`
- **THEN** el comando falla con código 1, indica la raíz y sus permisos, y no crea nada

### Requirement: Montajes del workspace
El contenedor SHALL montar `repositories/` en `/workspace/repositories`, `inbox/` en `/workspace/inbox`, `sandbox/` en `/workspace/sandbox`, `state/` en `/persistent/state`, `user/identities/<perfil>/agent/` en `/run/yoby/agent`, con `SSH_AUTH_SOCK=/run/yoby/agent/agent.sock`, y los montajes de las capas de mise. MUST NOT montar nada más: ni el home del host, ni `~/.ssh`, ni el socket de Docker, ni `.yoby/`, ni carpetas de otros workspaces.

#### Scenario: Montajes exactos
- **WHEN** el contenedor de `api-fix` está en marcha
- **THEN** sus montajes son exactamente esos cinco y los tres de las capas de mise, y `SSH_AUTH_SOCK` vale `/run/yoby/agent/agent.sock`
