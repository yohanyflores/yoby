# capas Specification

## Purpose

Define las capas de mise de un workspace (experiencia, perfil, proyecto y workspace): de dónde sale cada una, cuándo se aplican, cómo se fijan sus herramientas y qué valida yoby antes de usarlas (ADR-0005 y ADR-0014).

## Requirements

### Requirement: Capas del workspace
Dentro del contenedor SHALL haber cuatro capas de mise: la experiencia en `/etc/mise/`, el perfil en `~/.config/mise/`, el proyecto en `/workspace/.mise/config.toml` y el workspace en `/workspace/.mise/config.local.toml`. Las del perfil, el proyecto y el workspace MUST estar en solo lectura. En cualquier carpeta bajo `/workspace`, mise SHALL combinar las cuatro.

#### Scenario: Entorno combinado
- **WHEN** el perfil declara la variable `EDITOR=nvim`, el proyecto declara `PUERTO=8080`, y el usuario ejecuta `mise env` en el repositorio principal
- **THEN** la salida incluye `EDITOR=nvim` y `PUERTO=8080`

#### Scenario: Capas en solo lectura
- **WHEN** dentro del contenedor se intenta escribir en `/workspace/.mise/config.toml` o en `~/.config/mise/config.toml`
- **THEN** la escritura falla

### Requirement: Capa del proyecto
La capa del proyecto SHALL ser una copia de `projects/<proyecto>/mise.toml` del catálogo y de su `mise.lock`. Si el proyecto no tiene `mise.toml`, la capa SHALL existir vacía, y si no tiene `mise.lock`, la capa MUST NOT tener uno.

#### Scenario: Proyecto sin herramientas
- **WHEN** el proyecto de `api-fix` no tiene `mise.toml` y el usuario ejecuta `yoby open api-fix`
- **THEN** el workspace se abre y `/workspace/.mise/config.toml` no declara ninguna herramienta

### Requirement: Capa del workspace
yoby SHALL generar la capa del workspace con las variables `YOBY_WORKSPACE` y `YOBY_PROJECT`, que valen el identificador del workspace y el de su proyecto.

#### Scenario: Variables del workspace
- **WHEN** el usuario abre un panel en la sesión de `api-fix`, del proyecto `api`
- **THEN** `YOBY_WORKSPACE` vale `api-fix` y `YOBY_PROJECT` vale `api`

### Requirement: Perfil sincronizado al abrir
Antes de aplicar las capas, `yoby open` SHALL dejar `<raíz>/user/profile/` igual que `profile/` del catálogo, sin sus `.gitkeep`: copia lo nuevo o cambiado, con su contenido exacto y su permiso de ejecución, y borra lo que ya no está en el catálogo.

#### Scenario: Archivo quitado del perfil
- **WHEN** `<raíz>/user/profile/` tiene `nvim/init.lua`, `profile/` del catálogo ya no lo tiene, y el usuario ejecuta `yoby open api-fix`
- **THEN** `<raíz>/user/profile/nvim/init.lua` no existe

#### Scenario: Script del perfil que pasa a ser ejecutable
- **WHEN** `<raíz>/user/profile/bin/hola` existe sin permiso de ejecución, en el catálogo `profile/bin/hola` lo tiene, y el usuario ejecuta `yoby open api-fix`
- **THEN** `<raíz>/user/profile/bin/hola` es ejecutable y tiene el mismo contenido que en el catálogo

### Requirement: Capas aplicadas al abrir
Cada `yoby open`, con el contenedor listo y antes de conectar la terminal, SHALL instalar las herramientas de las capas según sus lockfiles y aplicar los dotfiles. Si el contenedor ya estaba en marcha, MUST aplicarlas sin recrearlo.

#### Scenario: Herramienta del proyecto
- **WHEN** el proyecto declara `jq` con su lockfile y el usuario ejecuta `yoby open api-fix`
- **THEN** en un panel nuevo, en el repositorio principal, `jq --version` termina con código 0

#### Scenario: Proyecto cambiado con el contenedor en marcha
- **WHEN** el contenedor de `api-fix` está en marcha, el usuario agrega `jq` al proyecto, ejecuta `yoby project lock api` y después `yoby open api-fix`
- **THEN** `jq` está disponible en un panel nuevo y el identificador del contenedor no cambió

#### Scenario: Dotfile del perfil
- **WHEN** el perfil declara un dotfile para `~/.config/demo/demo.toml` y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** `~/.config/demo/demo.toml` existe en el contenedor nuevo con el contenido del perfil

#### Scenario: Dotfile del perfil cambiado con el contenedor en marcha
- **WHEN** el perfil declara `~/.config/demo/demo.toml` con `mode = "copy"`, el workspace ya se abrió una vez, el usuario cambia el archivo fuente en `profile/` y ejecuta `yoby open api-fix`
- **THEN** el comando termina con código 0, el identificador del contenedor no cambió y `~/.config/demo/demo.toml` tiene el contenido nuevo

#### Scenario: Dotfile que reemplaza un archivo de la imagen
- **WHEN** el perfil declara `~/.bashrc` en el modo por defecto, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando termina con código 0 y `~/.bashrc` tiene el contenido del perfil

### Requirement: Capas que no se pueden aplicar
Si la instalación de las herramientas falla, `yoby open` MUST fallar con código 1 y `mise.install_failed`, y el mensaje MUST sugerir `yoby project lock` o `yoby profile lock`; si fallan los dotfiles, con `mise.apply_failed`. El mensaje MUST incluir el diagnóstico de mise, y la terminal MUST NOT conectarse. El contenedor sigue en marcha, y la siguiente apertura vuelve a intentarlo.

#### Scenario: Sin red en la primera instalación
- **WHEN** el proyecto declara una herramienta que no está instalada en el target, no hay acceso a la red, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `mise.install_failed` y no se abre ninguna terminal

#### Scenario: Dotfile del perfil sin su archivo fuente
- **WHEN** el perfil declara un dotfile cuyo `source` no existe en `profile/`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `mise.apply_failed`, el mensaje incluye el diagnóstico de mise y no se abre ninguna terminal

### Requirement: Capas con un contenedor desactualizado
Si el contenedor que `yoby open` usa no tiene la imagen de la experiencia actual del workspace, yoby MUST NOT aplicar las capas, y SHALL conectar la terminal con un aviso que dice que las capas no se aplicaron y sugiere `--recreate`, además del aviso de contenedor desactualizado. Con la imagen de la experiencia del workspace, las capas SHALL aplicarse aunque no sea la experiencia actual de yoby.

#### Scenario: Contenedor con la imagen anterior
- **WHEN** el contenedor de `api-fix` está en marcha con una imagen que no es la experiencia registrada de `api-fix`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando termina con código 0 y no ejecuta mise en el contenedor
- **AND** el resultado incluye un aviso que dice que las capas no se aplicaron y sugiere `yoby open api-fix --recreate`

#### Scenario: Experiencia anterior a la de yoby
- **WHEN** el contenedor de `api-fix` está en marcha con la experiencia registrada de `api-fix`, la `v1`, compatible, yoby trae fijada la `v2`, y el usuario ejecuta `yoby open api-fix`
- **THEN** yoby aplica las capas en el contenedor y el resultado no incluye el aviso de capas no aplicadas

### Requirement: Sin instalaciones por cuenta de mise
Dentro del contenedor, mise MUST NOT instalar herramientas ni escribir lockfiles por su cuenta: ni al ejecutar un comando, ni al ejecutar una tarea, ni ante un comando que no encuentra. Solo instala yoby al abrir.

#### Scenario: Herramienta declarada pero no instalada
- **WHEN** la capa del proyecto declara `jq`, `jq` no está instalado, y el usuario ejecuta `mise exec -- jq --version` en el repositorio principal
- **THEN** el comando falla y `jq` sigue sin instalarse

### Requirement: Instalaciones simultáneas
Dos `yoby open` de workspaces distintos del mismo target que instalan a la vez las mismas herramientas SHALL terminar bien los dos, con las herramientas utilizables en ambos workspaces.

#### Scenario: Dos aperturas a la vez
- **WHEN** los workspaces `api-fix` y `api-feat` del proyecto `api`, que declara `jq`, se abren a la vez y `jq` no está instalado en el target
- **THEN** los dos comandos terminan con código 0, y `jq` funciona en los dos workspaces

### Requirement: Configuración de los repositorios ignorada
mise MUST ignorar la configuración y las tareas de archivo que haya bajo `/workspace/repositories` y `/workspace/lanes`, aunque el usuario las marque como confiables: sus herramientas, su entorno, sus hooks y sus tareas no se aplican, no se listan ni se ejecutan.

#### Scenario: Repositorio con su propio mise.toml
- **WHEN** el repositorio principal trae un `mise.toml` con la variable `DEL_REPO=1` y la tarea `deploy`, y el usuario ejecuta `mise trust` sobre ese archivo y después `mise env` y `mise tasks ls` en el repositorio
- **THEN** la salida de `mise env` no incluye `DEL_REPO` y la de `mise tasks ls` no incluye `deploy`

#### Scenario: Tarea de archivo del repositorio
- **WHEN** el repositorio principal trae un `mise-tasks/build` ejecutable, sin ningún `mise.toml`, y el usuario ejecuta `mise tasks ls` y `mise run build` en el repositorio
- **THEN** `mise tasks ls` no incluye `build`, y `mise run build` falla sin ejecutar el script

#### Scenario: Tarea del repositorio con el nombre de una del proyecto
- **WHEN** el proyecto declara la tarea `saludo`, que imprime `hola`, el repositorio principal trae un `mise-tasks/saludo` ejecutable que imprime `repo`, y el usuario ejecuta `mise run saludo` en el repositorio
- **THEN** la salida incluye `hola` y no incluye `repo`

### Requirement: Tareas del proyecto
Las tareas que declara `projects/<proyecto>/mise.toml` SHALL poder listarse y ejecutarse con `mise run` desde cualquier carpeta bajo `/workspace`.

#### Scenario: Tarea desde el repositorio
- **WHEN** el proyecto declara la tarea `saludo`, que imprime `hola`, y el usuario ejecuta `mise run saludo` en el repositorio principal
- **THEN** la salida incluye `hola` y el comando termina con código 0

### Requirement: Lockfile al día
Si el proyecto o el perfil declaran herramientas y el catálogo no tiene su `mise.lock`, o el `mise.lock` no tiene alguna de esas herramientas, `yoby open` MUST fallar con código 1 y `mise.lock_missing`, después de la comprobación de `profile.experience_tool` y antes de modificar nada, indicando el archivo y las herramientas que faltan, y sugiriendo `yoby project lock <proyecto>` o `yoby profile lock`.

#### Scenario: Proyecto sin lockfile
- **WHEN** `projects/api/mise.toml` declara `jq`, no existe `projects/api/mise.lock`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `mise.lock_missing`, el mensaje sugiere `yoby project lock api` y no se crea ninguna carpeta

#### Scenario: Herramienta agregada sin actualizar el lockfile
- **WHEN** `projects/api/mise.lock` tiene `jq`, el usuario agrega `yq` a `projects/api/mise.toml` sin ejecutar `yoby project lock api`, y ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `mise.lock_missing` y el mensaje nombra `yq`

#### Scenario: Perfil sin lockfile
- **WHEN** `profile/config.toml` declara `fd`, no existe `profile/mise.lock`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `mise.lock_missing` y el mensaje sugiere `yoby profile lock`

### Requirement: Fijar las herramientas de un proyecto
`yoby project lock <proyecto>` SHALL resolver las versiones de las herramientas de `projects/<proyecto>/mise.toml` para las plataformas en que cada una publica binarios, escribir `projects/<proyecto>/mise.lock` y registrarlo en un commit local. MUST NOT modificar ningún workspace. Si mise no puede resolverlas, MUST fallar con código 1 y `mise.lock_failed`, con su diagnóstico, sin modificar el catálogo.

#### Scenario: Lockfile nuevo
- **WHEN** `projects/api/mise.toml` declara `jq = "1.7.1"` y el usuario ejecuta `yoby project lock api`
- **THEN** existe `projects/api/mise.lock` con `jq` para Linux en amd64 y arm64
- **AND** hay un commit nuevo que solo incluye ese archivo

#### Scenario: Sin cambios
- **WHEN** el lockfile ya está al día y el usuario vuelve a ejecutar `yoby project lock api`
- **THEN** el comando termina con código 0 y no hay ningún commit nuevo

#### Scenario: Proyecto sin mise.toml
- **WHEN** `projects/api/` no tiene `mise.toml` y el usuario ejecuta `yoby project lock api`
- **THEN** el comando falla con código 1, `error.code` vale `mise.no_config` y el catálogo no cambia

### Requirement: Fijar las herramientas del perfil
`yoby profile lock` SHALL hacer lo mismo con `profile/config.toml`: escribir `profile/mise.lock` y registrarlo en un commit local, sin commit si no cambió. Sin `profile/config.toml`, MUST fallar con código 1 y `mise.no_config`.

#### Scenario: Lockfile del perfil
- **WHEN** `profile/config.toml` declara `fd` y el usuario ejecuta `yoby profile lock`
- **THEN** existe `profile/mise.lock` con `fd` y hay un commit nuevo que solo incluye ese archivo

### Requirement: Comprobaciones antes de fijar herramientas
`yoby project lock` y `yoby profile lock` MUST comprobar, antes de modificar nada y en este orden: catálogo válido (si no, código 3) y `local.toml` válido, que el proyecto existe (`project.not_found`, solo en `project lock`), que existe su configuración (`mise.no_config`) e identidad de git (`git.identity_missing`). Solo si la configuración declara herramientas, MUST comprobar además que Docker responde, que la imagen de experiencia está presente o se pudo descargar, y que es compatible.

#### Scenario: Sin identidad de git
- **WHEN** git no tiene `user.name` y el usuario ejecuta `yoby project lock api`
- **THEN** el comando falla con código 1, `error.code` vale `git.identity_missing`, no existe `projects/api/mise.lock` y no hay ningún commit nuevo

#### Scenario: Catálogo inválido
- **WHEN** el catálogo tiene una referencia rota y el usuario ejecuta `yoby profile lock`
- **THEN** el comando falla con código 3 y el catálogo no cambia

#### Scenario: Proyecto inexistente
- **WHEN** el catálogo no tiene el proyecto `apu` y el usuario ejecuta `yoby project lock apu`
- **THEN** el comando falla con código 1, `error.code` vale `project.not_found` y no se ejecuta Docker

#### Scenario: Canal inválido en local.toml
- **WHEN** `local.toml` declara `experience = "beta"` y el usuario ejecuta `yoby project lock api`
- **THEN** el comando falla con código 1, `error.code` vale `config.local_invalid` y no se ejecuta Docker

### Requirement: Configuración sin herramientas
Si `projects/<proyecto>/mise.toml` o `profile/config.toml` no declara herramientas, `yoby project lock` o `yoby profile lock` MUST NOT crear un lockfile. Si había un `mise.lock`, SHALL borrarlo y registrarlo en un commit local.

#### Scenario: Sin herramientas ni lockfile
- **WHEN** `projects/api/mise.toml` solo declara tareas, no existe `projects/api/mise.lock`, y el usuario ejecuta `yoby project lock api`
- **THEN** el comando termina con código 0, no existe `projects/api/mise.lock` y no hay ningún commit nuevo

#### Scenario: Se quitaron todas las herramientas
- **WHEN** existe `projects/api/mise.lock`, el usuario quita todas las herramientas de `projects/api/mise.toml` y ejecuta `yoby project lock api`
- **THEN** no existe `projects/api/mise.lock` y hay un commit nuevo que solo incluye su borrado

### Requirement: Resultado de fijar herramientas
Al terminar bien, `yoby project lock` y `yoby profile lock` SHALL informar el proyecto (solo el primero), la ruta del lockfile dentro del catálogo y si se creó, se actualizó, se borró o no cambió. Con `--json`, esos datos SHALL ir en el documento JSON del resultado.

#### Scenario: Resultado en JSON
- **WHEN** el usuario ejecuta `yoby project lock api --json` y el lockfile no existía
- **THEN** el JSON incluye el proyecto `api`, la ruta `projects/api/mise.lock` y que el lockfile se creó

### Requirement: Perfil sin herramientas de la experiencia
Después de comprobar que la imagen es compatible, antes de la comprobación de `mise.lock_missing` y antes de modificar nada, `yoby open` MUST fallar con código 1 y `profile.experience_tool` si el perfil declara una herramienta que declara la experiencia, indicando cuál. Dos herramientas son la misma según la regla de nombres del ADR-0014, aunque se declaren con otro *backend*.

#### Scenario: Perfil que redeclara zellij
- **WHEN** la experiencia declara `zellij`, el perfil declara `"aqua:zellij-org/zellij" = "0.40.0"`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `profile.experience_tool`, el mensaje nombra `zellij` y no se crea ninguna carpeta

### Requirement: Herramienta del perfil y del proyecto
Si el perfil y el proyecto declaran la misma herramienta, bajo `/workspace` SHALL usarse la versión del proyecto, y `yoby open` SHALL incluir un aviso que la nombra.

#### Scenario: Misma herramienta en las dos capas
- **WHEN** el perfil declara `jq = "1.6"`, el proyecto declara `jq = "1.7.1"`, y el usuario ejecuta `yoby open api-fix`
- **THEN** `jq --version` en el repositorio principal imprime `jq-1.7.1`
- **AND** el resultado incluye un aviso que nombra `jq`

### Requirement: Dotfiles del perfil sin choques entre sí
`yoby catalog validate` MUST rechazar, con código 3, un perfil que declara para el mismo archivo un reemplazo completo y una edición parcial (`block`, `line` o `merge`), indicando `profile/config.toml` y el archivo. Es reemplazo completo una entrada con `source` o `content` en cualquier modo que despliega el archivo, la forma abreviada con solo el origen y `mode = "absent"`; no lo son `mode = "track"` ni una entrada que solo fija `permissions`.

#### Scenario: Bloque sobre un archivo reemplazado
- **WHEN** el perfil declara `[dotfiles."~/.bashrc"]` con `source = "bashrc"` y también `"~/.bashrc/alias" = { block = "alias ll='ls -l'" }`
- **THEN** `yoby catalog validate` falla con código 3 e indica `profile/config.toml` y `~/.bashrc`

#### Scenario: Forma abreviada y bloque
- **WHEN** el perfil declara `"~/.bashrc" = "bashrc"` y también un bloque para `~/.bashrc`
- **THEN** `yoby catalog validate` falla con código 3 e indica `~/.bashrc`

#### Scenario: Ediciones parciales del mismo archivo
- **WHEN** el perfil declara dos bloques con distinto identificador para `~/.bashrc`
- **THEN** `yoby catalog validate` lo considera válido

### Requirement: Dotfiles del perfil sobre los defaults de la experiencia
Después de la comprobación de `profile.experience_tool`, antes de la de `mise.lock_missing` y antes de modificar nada, `yoby open` MUST fallar con código 1 y `profile.dotfile_conflict` si el perfil reemplaza por completo un archivo al que la experiencia aplica defaults, indicando el archivo y sugiriendo `merge = true`.

#### Scenario: Perfil que reemplaza la configuración de lazygit
- **WHEN** la experiencia aplica defaults a la configuración de lazygit, el perfil la declara con `source = "lazygit.yml"` en el modo por defecto, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `profile.dotfile_conflict`, el mensaje nombra ese archivo y sugiere `merge = true`, y no se crea ninguna carpeta

#### Scenario: Perfil que ajusta la configuración de lazygit
- **WHEN** la experiencia aplica defaults a la configuración de lazygit y el perfil la declara con `merge = true`
- **THEN** `yoby open api-fix` no falla por los dotfiles del perfil
