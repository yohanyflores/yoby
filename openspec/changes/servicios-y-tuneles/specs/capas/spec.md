# Spec Delta

## ADDED Requirements

### Requirement: Fijar herramientas con la contraseña de los servicios
`yoby project lock` SHALL funcionar en un proyecto cuyo `mise.toml` usa `YOBY_PASSWORD`, con un valor ficticio y sin consultar ningún workspace. El valor ficticio MUST NOT llegar al lockfile ni a un workspace: si la versión de una herramienta depende de la contraseña, SHALL fallar con `mise.lock_failed` sin cambiar el lockfile.

#### Scenario: Proyecto con base de datos
- **WHEN** `api` declara servicios, su `mise.toml` arma `DATABASE_URL` con `YOBY_PASSWORD` y declara `jq`, y el usuario ejecuta `yoby project lock api`
- **THEN** `mise.lock` queda fijado con `jq`

#### Scenario: Versión que depende de la contraseña
- **WHEN** `mise.toml` declara `jq = "{{ env.YOBY_PASSWORD }}"` y el usuario ejecuta `yoby project lock api`
- **THEN** falla con `mise.lock_failed`, y `mise.lock` no cambia

### Requirement: Contraseña disponible sin recrear
La contraseña de los servicios SHALL llegar a la capa del workspace sin recrear el contenedor, también con `yoby service start` si el proyecto declaró su primer servicio con el workspace abierto.

#### Scenario: Primer servicio con el workspace abierto
- **WHEN** `api-fix` está abierto, el usuario agrega `postgres` a `api` y ejecuta `yoby service start api-fix postgres`
- **THEN** una shell nueva del workspace tiene `YOBY_PASSWORD`, en el mismo contenedor

## MODIFIED Requirements

### Requirement: Capa del workspace
yoby SHALL generar la capa del workspace con las variables `YOBY_WORKSPACE` y `YOBY_PROJECT`, que valen el identificador del workspace y el de su proyecto. Si el proyecto declara servicios, SHALL traer además `YOBY_PASSWORD`, la contraseña de los servicios del workspace, y el `mise.toml` del proyecto SHALL poder usarla para armar otras variables.

#### Scenario: Variables del workspace
- **WHEN** el usuario abre un panel en la sesión de `api-fix`, del proyecto `api`
- **THEN** `YOBY_WORKSPACE` vale `api-fix` y `YOBY_PROJECT` vale `api`

#### Scenario: Dirección de la base
- **WHEN** `api` declara el servicio `postgres`, y en su `mise.toml`, `DATABASE_URL = "postgres://app:{{ env.YOBY_PASSWORD }}@postgres:5432/app"`
- **THEN** `DATABASE_URL` trae la contraseña de los servicios de `api-fix`, en su shell y en sus tareas

#### Scenario: Proyecto sin servicios
- **WHEN** `api` no declara servicios
- **THEN** `YOBY_PASSWORD` no existe en el workspace

### Requirement: Capas del workspace
Dentro del contenedor SHALL haber cuatro capas de mise: la experiencia en `/etc/mise/`, el perfil en `~/.config/mise/`, el proyecto en `/workspace/.mise/config.toml` y el workspace en `/workspace/.mise/config.local.toml` y, si hay servicios, en `/workspace/.mise/conf.d/00-yoby.toml`, que mise lee antes que la del proyecto. Las del perfil, el proyecto y el workspace MUST estar en solo lectura. En cualquier carpeta bajo `/workspace`, mise SHALL combinar las cuatro.

#### Scenario: Entorno combinado
- **WHEN** el perfil declara la variable `EDITOR=nvim`, el proyecto declara `PUERTO=8080`, y el usuario ejecuta `mise env` en el repositorio principal
- **THEN** la salida incluye `EDITOR=nvim` y `PUERTO=8080`

#### Scenario: Capas en solo lectura
- **WHEN** dentro del contenedor se intenta escribir en `/workspace/.mise/config.toml` o en `~/.config/mise/config.toml`
- **THEN** la escritura falla
