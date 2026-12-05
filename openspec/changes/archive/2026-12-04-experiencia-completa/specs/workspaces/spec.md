## ADDED Requirements

### Requirement: Montajes de los agentes
El contenedor SHALL montar en solo lectura `user/agents/` del target en `~/.local/share/yoby/agents`, la misma ruta en la que se instalan, y `user/identities/<perfil>/` del perfil del workspace en `/persistent/identities/<perfil>`, con escritura.

#### Scenario: Agentes y sesión montados
- **WHEN** el contenedor de `api-fix`, cuyo perfil es `cliente`, está en marcha
- **THEN** `~/.local/share/yoby/agents` es un montaje de solo lectura de `user/agents/` y `/persistent/identities/cliente` es un montaje escribible de `user/identities/cliente/`

## MODIFIED Requirements

### Requirement: Estructura del workspace
`yoby workspace create` SHALL crear, con el usuario del target, la raíz de yoby, `user/mise/`, `user/profile/`, `user/agents/` y `user/identities/<perfil>/agent/` con permisos `700` si no existen, y `workspaces/<id>/` con `.yoby/`, `repositories/`, `inbox/`, `sandbox/`, `state/`, `mise/` y `services/`. Si la raíz ya existe y otros usuarios pueden acceder a ella (siguiendo un enlace simbólico, si lo es), MUST fallar sin modificar nada.

#### Scenario: Primera vez en la máquina
- **WHEN** la raíz de yoby no existe y el usuario crea un workspace
- **THEN** la raíz existe con permisos `700` y el workspace tiene sus siete carpetas
- **AND** existen `user/mise/`, `user/profile/` y `user/agents/`

#### Scenario: Raíz accesible por otros
- **WHEN** la raíz de yoby existe con permisos `755`
- **THEN** el comando falla con código 1, indica la raíz y sus permisos, y no crea nada

### Requirement: Montajes del workspace
El contenedor SHALL montar `repositories/` en `/workspace/repositories`, `inbox/` en `/workspace/inbox`, `sandbox/` en `/workspace/sandbox`, `state/` en `/persistent/state`, `user/identities/<perfil>/agent/` en `/run/yoby/agent`, con `SSH_AUTH_SOCK=/run/yoby/agent/agent.sock`, los montajes de las capas de mise y los de los agentes. MUST NOT montar nada más: ni el home del host, ni `~/.ssh`, ni el socket de Docker, ni `.yoby/`, ni carpetas de otros workspaces, ni identidades de otros perfiles.

#### Scenario: Montajes exactos
- **WHEN** el contenedor de `api-fix` está en marcha
- **THEN** sus montajes son exactamente esos cinco, los tres de las capas de mise y los dos de los agentes, y `SSH_AUTH_SOCK` vale `/run/yoby/agent/agent.sock`

### Requirement: Comprobaciones antes de abrir
`yoby open` MUST comprobar, antes de modificar nada y en este orden: catálogo y `local.toml` válidos, que el workspace existe, que su target es la máquina actual, la terminal (la gráfica, o una terminal interactiva con `--here`), los permisos de la raíz, el largo de la ruta del socket del agente, las llaves del perfil si faltan repositorios, que Docker responde y que la imagen de experiencia está presente o se pudo descargar. Sin Docker, MUST fallar con código 1 y `docker.unavailable`.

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

### Requirement: Sin imágenes por workspace
`yoby open` MUST NOT crear imágenes de Docker. El contenedor del workspace SHALL usar la imagen de experiencia tal cual, también cuando el UID o el GID del usuario del target no coinciden con los de la imagen.

#### Scenario: Imágenes después de abrir
- **WHEN** la imagen de experiencia ya está en el Docker del target y el usuario ejecuta `yoby open api-fix` por primera vez
- **THEN** la lista de imágenes de Docker es la misma que antes del comando
- **AND** el contenedor de `api-fix` usa la imagen de experiencia
