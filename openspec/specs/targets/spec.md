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

### Requirement: Runtime fijado del target
Para crear y operar contenedores en un target, yoby SHALL usar Node y el CLI de devcontainer en las versiones que fija su propia versión de yoby, instalados en `<raíz>/user/runtime/` del target. MUST NOT usar un Node ni un CLI de devcontainer instalados en el sistema o en el `PATH`.

#### Scenario: CLI de devcontainer en el PATH
- **WHEN** el `PATH` tiene un `devcontainer` de otra versión y el usuario ejecuta `yoby open api-fix`
- **THEN** yoby levanta el contenedor con el CLI de devcontainer de `<raíz>/user/runtime/` y no ejecuta el del `PATH`

### Requirement: Instalación del runtime al primer uso
Si el runtime fijado no está instalado en el target, `yoby open` SHALL descargarlo e instalarlo antes de levantar el contenedor, e informarlo en su resultado. Si ya está instalado, SHALL usarlo sin descargar nada.

#### Scenario: Primera apertura en la máquina
- **WHEN** `<raíz>/user/runtime/` no tiene el runtime fijado y el usuario ejecuta `yoby open api-fix`
- **THEN** el runtime queda instalado en `<raíz>/user/runtime/` y el resultado indica que se instaló

#### Scenario: Runtime ya instalado
- **WHEN** el runtime fijado ya está instalado y el usuario ejecuta `yoby open api-fix`
- **THEN** yoby no descarga nada y el resultado no indica ninguna instalación

### Requirement: Runtime instalado sin cambios
Yoby MUST NOT modificar, actualizar ni borrar un runtime ya instalado. Una versión de yoby que fija otras versiones SHALL instalarlas junto a las existentes, sin tocarlas.

#### Scenario: Otra versión ya instalada
- **WHEN** `<raíz>/user/runtime/` tiene un runtime de otras versiones y el usuario ejecuta `yoby open api-fix`
- **THEN** yoby instala sus versiones fijadas junto a las existentes, y el contenido de las existentes no cambia

### Requirement: Descargas verificadas
Yoby SHALL verificar cada archivo del runtime que descarga contra un checksum fijado en su versión antes de instalarlo. Si no coincide, MUST fallar con código 1 y el código de error `runtime.checksum_mismatch`, sin instalar nada y sin conservar el archivo descargado. Si la descarga falla, MUST fallar con código 1 y el código de error `runtime.download_failed`, indicando la URL.

#### Scenario: Checksum distinto
- **WHEN** el archivo descargado no coincide con su checksum fijado
- **THEN** el comando falla con código 1 y `error.code` vale `runtime.checksum_mismatch`
- **AND** `<raíz>/user/runtime/` no tiene ninguna versión nueva y el archivo descargado no se conserva

#### Scenario: Sin red
- **WHEN** no se puede descargar el runtime
- **THEN** el comando falla con código 1, `error.code` vale `runtime.download_failed` y el mensaje indica la URL

### Requirement: Sin runtimes a medio instalar
Si la instalación del runtime falla o se interrumpe, yoby MUST NOT dejar en `<raíz>/user/runtime/` una versión incompleta: un `yoby open` posterior SHALL instalarla desde cero.

#### Scenario: Instalación interrumpida
- **WHEN** la instalación del runtime falla después de empezar a extraer los archivos
- **THEN** `<raíz>/user/runtime/` no tiene esa versión, y un nuevo `yoby open api-fix` la instala completa

### Requirement: Arquitectura no soportada
Si yoby no fija un runtime para la arquitectura del target, MUST fallar con código 1 y el código de error `runtime.unsupported_arch` antes de modificar nada, indicando la arquitectura y las soportadas.

#### Scenario: Arquitectura sin runtime
- **WHEN** la arquitectura del target no está entre las que yoby soporta
- **THEN** el comando falla con código 1, `error.code` vale `runtime.unsupported_arch` y el mensaje indica las arquitecturas soportadas
