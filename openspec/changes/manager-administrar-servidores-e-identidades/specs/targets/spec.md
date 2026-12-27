## ADDED Requirements

### Requirement: Probar la conexión de un target
`yoby target check <id>` SHALL comprobar, en orden, lo que yoby necesita del target: `conexión` (en un target remoto, la conexión SSH con su alias, la copia del binario y el formato de la raíz; en la máquina actual, el formato de la raíz), `docker` (que responde y su motor es soportado), `compose` (su plugin) y `git`. El resultado SHALL traer cada comprobación con su nombre y si pasó, falló (con el código y el mensaje de su error) o no se comprobó. MUST NOT modificar nada en el target, salvo la copia del binario (ver «Binario de yoby en el target remoto»), ni en el catálogo, y MUST NOT preguntar nada por la terminal cuando se lanza sin preguntas.

#### Scenario: Servidor listo
- **WHEN** `vps-1` declara `ssh = "vps-1"`, responde, y tiene Docker con compose y git, y el usuario ejecuta `yoby target check vps-1`
- **THEN** el comando termina con código 0 y muestra las cuatro comprobaciones como pasadas

#### Scenario: Target que no existe
- **WHEN** el usuario ejecuta `yoby target check nada`
- **THEN** el comando falla con código 1 y `error.code` vale `target.not_found`

#### Scenario: Otra máquina sin alias
- **WHEN** `local.toml` declara `this_target = "laptop"`, `desktop` no declara `ssh`, y el usuario ejecuta `yoby target check desktop`
- **THEN** el comando falla con código 1 y `error.code` vale `target.unreachable`, sin intentar conectarse

### Requirement: Comprobaciones que dependen de otras
Si falla `conexión`, `yoby target check` MUST NOT hacer las demás, que SHALL figurar como no comprobadas. Si falla `docker`, `compose` SHALL figurar como no comprobada. `git` SHALL comprobarse aunque fallen `docker` o `compose`. Si la conexión SSH se corta durante cualquier comprobación, el comando MUST NOT hacer las que faltan, que SHALL figurar como no comprobadas, y el resultado SHALL atribuir el corte a `conexión` con `target.ssh_failed`. Si el target no tiene git, `git` SHALL fallar con `git.unavailable`.

#### Scenario: Servidor apagado
- **WHEN** `vps-1` no responde y el usuario ejecuta `yoby target check vps-1 --json`
- **THEN** el comando falla con código 1, `error.code` vale `target.ssh_failed`, el mensaje nombra el alias, y `error.details` trae `conexión` fallida y `docker`, `compose` y `git` no comprobadas

#### Scenario: Sin plugin de compose
- **WHEN** la máquina actual es `laptop`, su Docker responde sin el plugin de compose, tiene git, y el usuario ejecuta `yoby target check laptop`
- **THEN** el comando falla con código 1, `error.code` vale `docker.compose_unavailable`, `docker` y `git` figuran como pasadas y `compose` como fallida

#### Scenario: Docker que no responde
- **WHEN** el Docker de `vps-1` no responde y tiene git
- **THEN** `docker` figura como fallida con `docker.unavailable`, `compose` como no comprobada y `git` como pasada

#### Scenario: Sin git
- **WHEN** `vps-1` tiene Docker con compose y no tiene git
- **THEN** el comando falla con código 1, `error.code` vale `git.unavailable`, y las otras tres figuran como pasadas

#### Scenario: Corte después de un fallo de Docker
- **WHEN** el Docker de `vps-1` no responde y la conexión se corta al comprobar git
- **THEN** el comando falla con código 1, `error.code` vale `target.ssh_failed`, `conexión` figura como fallida y `git` como no comprobada

### Requirement: Resultado de la prueba de conexión
Si todas las comprobaciones pasan, `yoby target check` SHALL terminar con código 0. Si no, SHALL terminar con código 1 y el código de la primera comprobación que falló, salvo un corte de la conexión, que siempre da `target.ssh_failed`. En `--json`, el error SHALL traer las cuatro comprobaciones en `error.details`, y en la salida legible, el mensaje del error SHALL mostrar el resumen de las cuatro. En un target remoto, la conexión SSH SHALL esperar como mucho lo mismo que `yoby workspace list` por target.

#### Scenario: Resumen en la salida legible
- **WHEN** la máquina actual es `laptop`, su Docker no tiene el plugin de compose, y el usuario ejecuta `yoby target check laptop`
- **THEN** la salida de error muestra `conexión`, `docker` y `git` como pasadas y `compose` como fallida con su mensaje
