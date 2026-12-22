## MODIFIED Requirements

### Requirement: Target inalcanzable
Un target que no es la máquina actual y no declara `ssh` MUST considerarse inalcanzable: un comando que deba operar sobre él, salvo `yoby workspace list`, SHALL fallar con código 1 y el código de error `target.unreachable`, sin modificar nada. El mensaje SHALL explicar que es otra máquina sin alias SSH y, si `local.toml` no declara `this_target`, sugerir declararlo.

#### Scenario: Otra máquina sin alias
- **WHEN** `local.toml` declara `this_target = "desktop"`, `laptop` no declara `ssh`, y el usuario crea un workspace en `laptop`
- **THEN** el comando falla con código 1, `error.code` vale `target.unreachable` y el mensaje indica que `laptop` es otra máquina sin alias SSH

#### Scenario: Máquina actual sin declarar
- **WHEN** `local.toml` no declara `this_target`, `laptop` no declara `ssh`, y el usuario crea un workspace en `laptop`
- **THEN** el comando falla con código 1 y el mensaje sugiere declarar `this_target = "laptop"` en `local.toml` si esta máquina es `laptop`

### Requirement: Target remoto inaccesible
Si yoby no puede conectarse por SSH a un target remoto durante las comprobaciones, el comando, salvo `yoby workspace list`, MUST fallar con código 1 y `target.ssh_failed`, indicando el alias y el diagnóstico de SSH, sin modificar nada. Si la conexión se corta después, también MUST fallar con `target.ssh_failed`, aunque el corte provoque otro error, y el target SHALL quedar como queda en local cuando falla el paso en curso.

#### Scenario: Servidor apagado
- **WHEN** `server` declara `ssh = "server"`, el servidor no responde y el usuario ejecuta `yoby open api-fix` sobre un workspace de `server`
- **THEN** el comando falla con código 1, `error.code` vale `target.ssh_failed`, el mensaje nombra el alias `server` y el catálogo no cambió

#### Scenario: Corte durante una consulta a Docker
- **WHEN** la conexión con `server` se corta mientras yoby consulta el contenedor de `api-fix`
- **THEN** el comando falla con código 1 y `error.code` vale `target.ssh_failed`, no `docker.error`

#### Scenario: Listar con el servidor apagado
- **WHEN** el servidor `server` no responde y el usuario ejecuta `yoby workspace list`
- **THEN** el comando termina con código 0 y los workspaces de `server` muestran `unknown`
