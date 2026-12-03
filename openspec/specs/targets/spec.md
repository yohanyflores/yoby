# targets Specification

## Purpose

Define qué es un target (una máquina concreta, registrada en el catálogo) y cómo decide yoby, en cada máquina, si un target es la máquina actual o una máquina a la que se llega por SSH.

## Requirements

### Requirement: La máquina actual
Un target SHALL ser la máquina actual si y solo si su identificador coincide con el `this_target` de `local.toml`. Yoby SHALL operar sobre la máquina actual directamente, sin SSH, aunque el target declare `ssh`.

#### Scenario: Target que es esta máquina
- **WHEN** `local.toml` declara `this_target = "laptop"` y `targets/laptop.toml` declara `ssh = "laptop"`
- **THEN** yoby opera sobre `laptop` sin usar SSH

#### Scenario: El mismo catálogo en otra máquina
- **WHEN** el catálogo de la laptop se clona en otra máquina cuyo `local.toml` declara `this_target = "desktop"`
- **THEN** en esa máquina, `laptop` no es la máquina actual

### Requirement: Targets remotos no soportados todavía
Un target que no es la máquina actual y declara `ssh` SHALL ser remoto. En esta versión, un comando que deba operar sobre un target remoto MUST fallar con código 1 y el código de error `target.remote_unsupported`, sin modificar nada.

#### Scenario: Workspace en un target remoto
- **WHEN** `server` declara `ssh = "server"`, no es la máquina actual, y el usuario crea un workspace en `server`
- **THEN** el comando falla con código 1 y `error.code` vale `target.remote_unsupported`
- **AND** no se modifica el catálogo ni ninguna carpeta

### Requirement: Target inalcanzable
Un target que no es la máquina actual y no declara `ssh` MUST considerarse inalcanzable: un comando que deba operar sobre él SHALL fallar con código 1 y el código de error `target.unreachable`, sin modificar nada. El mensaje SHALL explicar que es otra máquina sin alias SSH y, si `local.toml` no declara `this_target`, sugerir declararlo.

#### Scenario: Otra máquina sin alias
- **WHEN** `local.toml` declara `this_target = "desktop"`, `laptop` no declara `ssh`, y el usuario crea un workspace en `laptop`
- **THEN** el comando falla con código 1, `error.code` vale `target.unreachable` y el mensaje indica que `laptop` es otra máquina sin alias SSH

#### Scenario: Máquina actual sin declarar
- **WHEN** `local.toml` no declara `this_target`, `laptop` no declara `ssh`, y el usuario crea un workspace en `laptop`
- **THEN** el comando falla con código 1 y el mensaje sugiere declarar `this_target = "laptop"` en `local.toml` si esta máquina es `laptop`

### Requirement: Dependencias del target
Para crear y operar los contenedores de un target, yoby SHALL necesitar en él solo Docker con su plugin de compose, y git. MUST NOT descargar ni instalar en el target ningún runtime ni herramienta propia para levantar contenedores.

#### Scenario: Primera apertura en la máquina
- **WHEN** la máquina actual tiene Docker con el plugin de compose y git, no tiene Node, y el usuario ejecuta por primera vez `yoby open api-fix`
- **THEN** el contenedor de `api-fix` queda en marcha y yoby no descargó nada
- **AND** no existe `<raíz>/user/runtime/`
