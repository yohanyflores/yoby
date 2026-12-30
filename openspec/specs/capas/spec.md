# capas Specification

## Purpose

Define las capas de mise de un workspace (experiencia, perfil, proyecto y workspace): de dónde sale cada una, cuándo se aplican, cómo se fijan sus herramientas y qué valida yoby antes de usarlas (ADR-0005 y ADR-0014).

## Requirements

### Requirement: Capas del workspace
Dentro del contenedor SHALL haber cuatro capas de mise: la experiencia en `/etc/mise/`, el perfil en `~/.config/mise/`, el proyecto en `/workspace/.mise/config.toml` y el workspace en `/workspace/.mise/config.local.toml` y, si hay servicios, en `/workspace/.mise/conf.d/00-yoby.toml`, que mise lee antes que la del proyecto. Las del perfil, el proyecto y el workspace MUST estar en solo lectura. En cualquier carpeta bajo `/workspace`, mise SHALL combinar las cuatro.

#### Scenario: Entorno combinado
- **WHEN** el perfil declara la variable `EDITOR=nvim`, el proyecto declara `PUERTO=8080`, y el usuario ejecuta `mise env` en el repositorio principal
- **THEN** la salida incluye `EDITOR=nvim` y `PUERTO=8080`

#### Scenario: Capas en solo lectura
- **WHEN** dentro del contenedor se intenta escribir en `/workspace/.mise/config.toml` o en `~/.config/mise/config.toml`
- **THEN** la escritura falla

### Requirement: Capa del proyecto
La capa del proyecto SHALL combinar las entradas de mise aprobadas en el catálogo con la configuración manual del proyecto en un solo `/workspace/.mise/config.toml`, junto con el `mise.lock` del proyecto si existe. Si el catálogo carece de lockfile o el proyecto carece de ambas fuentes de configuración, la capa MUST NOT copiar ni conservar un lockfile. Sin importación, la capa SHALL usar el TOML manual tal cual. Sin ambas fuentes, la capa SHALL existir vacía.

#### Scenario: Proyecto sin herramientas
- **WHEN** el proyecto de `api-fix` no tiene `mise.toml` ni una importación aprobada y el usuario ejecuta `yoby open api-fix`
- **THEN** el workspace se abre y `/workspace/.mise/config.toml` no declara ninguna herramienta

#### Scenario: Lockfile huérfano después de retirar la importación
- **WHEN** se retira la única importación de un proyecto sin TOML manual y se abre un workspace antes de ejecutar `project lock`
- **THEN** el catálogo conserva el lockfile hasta la limpieza explícita y la capa del workspace queda vacía y sin lockfile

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
Mise MUST ignorar la configuración y el descubrimiento de tareas bajo `/workspace/repositories`, `/workspace/lanes` y `/workspace/worktrees`, aunque el usuario las marque como confiables. Las herramientas, el entorno, los hooks y las tareas de esos orígenes MUST NOT aplicarse ni ofrecerse directamente. Se pueden ejecutar copias verificadas de scripts del checkout que el usuario haya aprobado como tareas de la capa del proyecto.

#### Scenario: Repositorio con su propio mise.toml
- **WHEN** el repositorio principal trae un `mise.toml` con la variable `DEL_REPO=1` y la tarea `deploy`, y el usuario ejecuta `mise trust` sobre ese archivo y después `mise env` y `mise tasks ls` en el repositorio
- **THEN** la salida de `mise env` no incluye `DEL_REPO` y la de `mise tasks ls` no incluye `deploy`

#### Scenario: Tarea de archivo del repositorio
- **WHEN** el repositorio principal trae un `mise-tasks/build` ejecutable, sin ningún `mise.toml`, y el usuario ejecuta `mise tasks ls` y `mise run build` en el repositorio
- **THEN** `mise tasks ls` no incluye `build`, y `mise run build` falla sin ejecutar el script

#### Scenario: Tarea del repositorio con el nombre de una del proyecto
- **WHEN** el proyecto declara la tarea `saludo`, que imprime `hola`, el repositorio principal trae un `mise-tasks/saludo` ejecutable que imprime `repo`, y el usuario ejecuta `mise run saludo` en el repositorio
- **THEN** la salida incluye `hola` y no incluye `repo`

#### Scenario: Repositorio dentro de un worktree
- **WHEN** el repositorio principal trae un `mise.toml` con la tarea `deploy`, el usuario crea el worktree `fix-login`, recrea el contenedor si hacía falta y ejecuta `mise tasks ls` en `/workspace/worktrees/fix-login/api`
- **THEN** la salida no incluye `deploy`, también con una imagen de experiencia anterior a los worktrees

### Requirement: Tareas del proyecto
Las tareas manuales y las tareas importadas de la capa efectiva del proyecto SHALL poder listarse y ejecutarse con `mise run` desde cualquier carpeta bajo `/workspace`.

#### Scenario: Tarea desde el repositorio
- **WHEN** el proyecto declara la tarea `saludo`, que imprime `hola`, y el usuario ejecuta `mise run saludo` en el repositorio principal
- **THEN** la salida incluye `hola` y el comando termina con código 0

### Requirement: Lockfile al día
Si la capa efectiva del proyecto o la del perfil declaran herramientas y el catálogo no tiene su `mise.lock`, o el `mise.lock` no contiene alguna de esas herramientas, `yoby open` MUST fallar con código 1 y `mise.lock_missing` después de la comprobación de `profile.experience_tool` y antes de modificar nada. SHALL indicar el archivo, las herramientas que faltan y el comando `yoby project lock <proyecto>` o `yoby profile lock`.

#### Scenario: Proyecto sin lockfile
- **WHEN** `projects/api/mise.toml` declara `jq`, no existe `projects/api/mise.lock`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `mise.lock_missing`, el mensaje sugiere `yoby project lock api` y no se crea ninguna carpeta

#### Scenario: Herramienta agregada sin actualizar el lockfile
- **WHEN** `projects/api/mise.lock` tiene `jq`, el usuario agrega `yq` a `projects/api/mise.toml` sin ejecutar `yoby project lock api`, y ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `mise.lock_missing` y el mensaje nombra `yq`

#### Scenario: Perfil sin lockfile
- **WHEN** `profile/config.toml` declara `fd`, no existe `profile/mise.lock`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `mise.lock_missing` y el mensaje sugiere `yoby profile lock`

#### Scenario: Herramienta nueva desde la importación
- **WHEN** el usuario importa una herramienta que el lockfile no contiene y ejecuta `yoby open api-fix`
- **THEN** la apertura falla con `mise.lock_missing` y sugiere `yoby project lock api`

### Requirement: Fijar las herramientas de un proyecto
`yoby project lock` SHALL fijar las mismas herramientas efectivas que usa `open` para las plataformas donde publican binarios, escribir el `mise.lock` del proyecto y registrarlo en un commit local. SHALL funcionar con una importación aprobada aunque falte el TOML manual o el checkout. MUST NOT modificar workspaces. Si mise no puede resolver la configuración, MUST fallar con código 1 y `mise.lock_failed`, incluir el diagnóstico y conservar el catálogo.

#### Scenario: Lockfile nuevo
- **WHEN** `projects/api/mise.toml` declara `jq = "1.7.1"` y el usuario ejecuta `yoby project lock api`
- **THEN** existe `projects/api/mise.lock` con `jq` para Linux en amd64 y arm64
- **AND** hay un commit nuevo que solo incluye ese archivo

#### Scenario: Sin cambios
- **WHEN** el lockfile ya está al día y el usuario vuelve a ejecutar `yoby project lock api`
- **THEN** el comando termina con código 0 y no hay ningún commit nuevo

#### Scenario: Proyecto sin mise.toml
- **WHEN** `projects/api/` no tiene `mise.toml`, importación aprobada ni lockfile y el usuario ejecuta `yoby project lock api`
- **THEN** el comando falla con código 1, `error.code` vale `mise.no_config` y el catálogo no cambia

#### Scenario: Proyecto con herramientas solamente importadas
- **WHEN** el catálogo registra una importación con herramientas, no tiene `mise.toml` manual y el usuario ejecuta `yoby project lock api` sin el checkout
- **THEN** el lockfile del proyecto incluye la herramienta importada y el siguiente `open` puede aplicarlo

### Requirement: Fijar las herramientas del perfil
`yoby profile lock` SHALL hacer lo mismo con `profile/config.toml`: escribir `profile/mise.lock` y registrarlo en un commit local, sin commit si no cambió. Sin `profile/config.toml`, MUST fallar con código 1 y `mise.no_config`.

#### Scenario: Lockfile del perfil
- **WHEN** `profile/config.toml` declara `fd` y el usuario ejecuta `yoby profile lock`
- **THEN** existe `profile/mise.lock` con `fd` y hay un commit nuevo que solo incluye ese archivo

### Requirement: Comprobaciones antes de fijar herramientas
En orden, `project lock` y `profile lock` MUST comprobar catálogo (código 3), `local.toml`, proyecto (`project.not_found`, solo en project), configuración manual o importada (`mise.no_config`, salvo retiro de un lockfile huérfano de proyecto) e identidad de git (`git.identity_missing`). Solo si hay herramientas efectivas MUST comprobar que Docker responde y que la imagen de experiencia está presente o se pudo descargar, y que es compatible. Las comprobaciones preceden a las modificaciones.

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

#### Scenario: Retirar el lockfile de un proyecto que solo tenía herramientas importadas
- **WHEN** se retira la última importación, el proyecto carece de TOML manual y todavía tiene un lockfile
- **THEN** `project lock` borra ese lockfile con un commit que solo incluye su retiro, sin ejecutar Docker

### Requirement: Configuración sin herramientas
Cuando la configuración efectiva del proyecto o la configuración del perfil no declara herramientas, `yoby project lock` o `yoby profile lock` MUST NOT crear un lockfile. Si había un `mise.lock`, SHALL borrarlo y registrarlo en un commit local.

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

### Requirement: Revisar una importación de mise
`yoby project import-mise <proyecto> --from <workspace>` SHALL revisar el `mise.toml` de la raíz del repositorio principal del proyecto en el checkout de un workspace existente del mismo proyecto, en su target, sea la máquina actual o uno remoto. La revisión MUST NOT modificar el catálogo ni sus archivos de lock, clonar, usar Docker, cargar la configuración del repositorio en mise ni ejecutar tareas.

#### Scenario: Revisar el checkout de un workspace
- **WHEN** `api-fix` tiene como principal el repo `api`, su `mise.toml` declara `node = "22"` y `[tasks.test]`, y el usuario ejecuta `yoby project import-mise api --from api-fix`
- **THEN** el resultado identifica proyecto, workspace, repositorio, archivo y las dos altas
- **AND** el catálogo y el checkout quedan iguales

#### Scenario: Revisar el checkout de un workspace remoto
- **WHEN** `api-fix` está en el target remoto `server`, su repo principal `api` tiene un `mise.toml` que declara `node = "22"`, y el usuario ejecuta `yoby project import-mise api --from api-fix` en la laptop
- **THEN** el resultado informa el alta de `node`
- **AND** el catálogo de la laptop y el checkout de `server` quedan iguales

#### Scenario: Aplicar la importación desde un workspace remoto
- **WHEN** en ese mismo caso el catálogo todavía no registra `node` y el usuario ejecuta `yoby project import-mise api --from api-fix --yes`
- **THEN** el catálogo de la laptop registra la importación de `node` con un commit local
- **AND** el checkout de `server` queda igual

#### Scenario: Origen inválido
- **WHEN** el workspace corresponde a otro proyecto, su target es inalcanzable o no tiene un checkout principal con un `mise.toml` regular y legible
- **THEN** la revisión y la aplicación fallan con código 1 indicando el origen y el motivo
- **AND** no modifican el catálogo ni el checkout

### Requirement: Resultado de la revisión de mise
La revisión SHALL mostrar altas, cambios, bajas, conflictos y entradas incompatibles o fuera de alcance. En texto y JSON SHALL distinguir la propuesta, los conflictos y la selección vacía. SHALL mostrar los valores anterior y propuesto cuando corresponda, incluidas versiones, el comando o la ruta y huella del script, el directorio y las dependencias.

#### Scenario: Una tarea cambia
- **WHEN** la tarea registrada usa `npm test` y el origen ahora declara `npm run test:ci`
- **THEN** la revisión en texto y JSON identifica la tarea y muestra ambos comandos

### Requirement: Selección de entradas de mise
`--tool` y `--task` SHALL admitir nombres repetibles. Sin selección explícita, SHALL proponer todas las entradas compatibles y enumerar las omitidas con su motivo. Si un nombre dado con `--tool` o `--task` no existe en su sección del origen, el comando MUST fallar con código 1 y `mise.import_selection_invalid`. En el detalle SHALL identificar los nombres ausentes.

#### Scenario: Selección explícita
- **WHEN** el repo declara `node`, `jq` y una tarea `test` independiente, y el usuario revisa con `--tool node --task test`
- **THEN** la propuesta de importación contiene solo `node` y `test`

#### Scenario: Selector inexistente
- **WHEN** el origen declara `node` y `test` y el usuario pasa `--tool node --task inexistente`
- **THEN** con o sin `--yes`, el comando falla con código 1 y `mise.import_selection_invalid`, identifica la tarea ausente y no aplica ninguna entrada

### Requirement: Uso del comando de importación
El comando MUST exigir exactamente uno de `--from` o `--clear`, y con `--clear` MUST rechazar selectores. El uso inválido falla con código 2 y `cli.usage`.

#### Scenario: Modos incompatibles
- **WHEN** el usuario combina `--clear` con `--from`, `--tool` o `--task`, o no indica ni `--clear` ni `--from`
- **THEN** el comando falla con código 2 y `cli.usage` sin modificar nada

### Requirement: Herramientas importables
La importación SHALL admitir herramientas con una clave simple del registro de mise (letras ASCII, números, guion, punto o guion bajo, empezando por una letra o un número) y solicitudes en forma de versión numérica, prefijo numérico, `latest` o `lts`, como cadena o lista de cadenas.

#### Scenario: Solicitud dependiente del checkout
- **WHEN** una herramienta solicita `path:./tools/node` o usa una clave con prefijo de backend, con o sin opciones
- **THEN** la revisión informa el formato incompatible y una selección explícita que la incluye falla al aplicarse

### Requirement: Tareas importables
La importación SHALL admitir tareas de `[tasks]` con un comando literal para `sh`, una lista de esos comandos o un script local por `file`, con descripción opcional, directorio relativo y dependencias literales en tareas seleccionadas o manuales. MUST excluir interpolaciones de mise, intérpretes propios en tareas inline, shebang inline, entornos de tareas y otras secciones del repositorio, incluidos entorno, hooks, plugins e includes.

#### Scenario: Entorno propio del repositorio
- **WHEN** el origen declara `[env]`, configura un `MISE_*`, declara un hook y define la tarea `test`
- **THEN** la revisión declara que se omiten las secciones ajenas a herramientas y tareas
- **AND** el entorno, el hook y el ajuste de mise del origen no se aplican al ejecutar la tarea importada

#### Scenario: Formato incompatible
- **WHEN** una tarea elegida por nombre necesita una dependencia ausente o usa una plantilla de mise o un `file` que escapa del repo
- **THEN** la revisión identifica la entrada y el motivo y la aplicación con esa selección falla sin cambiar el catálogo

### Requirement: Rutas de una importación de mise
Al revisar y abrir, el directorio de trabajo SHALL existir y el archivo fuente y los scripts referenciados SHALL ser archivos regulares dentro del checkout. El checkout y los componentes de esas rutas bajo él MUST estar libres de enlaces simbólicos, incluidos los que apuntan dentro del mismo checkout.

#### Scenario: Directorio de trabajo ausente o redirigido
- **WHEN** en el checkout que se está abriendo el directorio aprobado de una tarea ya no existe o contiene un enlace simbólico
- **THEN** `open` mantiene la importación en el catálogo, avisa y excluye esa tarea y, en cascada, las importadas que pierdan una dependencia por su exclusión

### Requirement: Ejecución de tareas de mise importadas
La ejecución SHALL recibir el entorno de las capas del workspace y comenzar en el repo de origen o en el subdirectorio aprobado. Para cada tarea de archivo, `open` SHALL preparar una copia de solo lectura del contenido con la huella aprobada. Tanto `run` como `file` SHALL comprobar el directorio de trabajo efectivo al invocarse, antes de lanzar el comando o la copia. Las listas y los argumentos SHALL conservar la semántica de mise.

#### Scenario: Tarea que referencia un script
- **WHEN** la tarea aprobada `test` referencia `scripts/test.sh`, la tarea está en el catálogo y un usuario ejecuta `mise run test` desde el workspace
- **THEN** se ejecuta la copia preparada en `open` con los bytes aprobados y el directorio aprobado
- **AND** `mise tasks ls` no ofrece otros scripts del repositorio por descubrirlos

#### Scenario: Redirección del cwd después de abrir
- **WHEN** después de `open` cambia un componente del directorio de trabajo y redirige la ejecución fuera de la ruta aprobada
- **THEN** tanto una tarea importada con `run` como otra con `file` fallan con un diagnóstico antes de ejecutar sus comandos

#### Scenario: Argumentos y orden de una tarea
- **WHEN** el usuario invoca tareas importadas con `mise run <tarea> -- arg1 "arg 2"`, una con `run` en lista y otra con `file`
- **THEN** la lista ejecuta sus comandos en orden, los argumentos llegan al último comando según la semántica de mise y el script recibe `arg1` y `arg 2` como argumentos separados

#### Scenario: El script del checkout se reemplaza después de abrir
- **WHEN** después de `open` cambian los bytes del script en el checkout
- **THEN** la tarea que ya estaba preparada ejecuta los bytes aprobados de la copia del workspace

### Requirement: Aplicar o retirar una importación de mise
Con `--yes`, el importador SHALL releer el origen y el catálogo, comprobar la selección y guardar una única importación por proyecto que sustituya a la anterior. La revisión SHALL listar las entradas que saldrían. Una selección en conflicto con una entrada manual MUST impedir la aplicación. `--clear` SHALL revisar el retiro sin exigir un checkout y `--clear --yes` SHALL aplicarlo.

#### Scenario: Confirmar la primera importación
- **WHEN** la revisión presenta `node` y `test` y el usuario repite el comando con `--yes`
- **THEN** hay un commit con el registro de importación, el TOML manual queda igual y el JSON distingue altas, cambios, bajas y conflictos

#### Scenario: Colisión con una declaración manual
- **WHEN** el candidato importa una herramienta con el mismo nombre normalizado o una tarea con el mismo nombre o alias que una declaración manual
- **THEN** la revisión identifica el conflicto y aplicar esa selección con `--yes` falla sin importar ninguna entrada de esa selección

#### Scenario: Revisión de un retiro
- **WHEN** el usuario ejecuta `yoby project import-mise api --clear` sin checkout
- **THEN** el resultado muestra las entradas que saldrían y el registro sigue en el catálogo
- **AND** con `--clear --yes` el registro se retira y el siguiente `open` deja de ofrecer las tareas retiradas

### Requirement: Selección vacía y confirmaciones sin cambios
Una selección vacía SHALL informarse en la revisión. Si la selección es vacía y falta `--clear`, aplicar con `--yes` MUST fallar con código 1 y `mise.import_empty`. Una aplicación sin cambios, incluido `--clear --yes` sin un registro previo, SHALL terminar con código 0 sin commit.

#### Scenario: Confirmar una selección vacía
- **WHEN** el origen carece de entradas elegibles y el usuario ejecuta el comando con `--yes` sin `--clear`
- **THEN** termina con código 1 y `mise.import_empty`, conserva la importación anterior si existe y no escribe un registro vacío

#### Scenario: Aplicación repetida
- **WHEN** el usuario confirma la importación de los mismos valores y huellas ya aprobados
- **THEN** se informa que está al día y no se crea un commit

#### Scenario: Confirmar un retiro que ya está aplicado
- **WHEN** el proyecto no tiene registro de importación y el usuario ejecuta `--clear --yes`
- **THEN** termina con código 0 sin crear archivo ni commit

### Requirement: Registro de cambios de una importación
Antes de aplicar un cambio de importación o retiro, el comando MUST comprobar `user.name` y `user.email` de git. Si faltan MUST fallar con código 1 y `git.identity_missing`. La revisión SHALL funcionar sin identidad. Cada cambio SHALL registrar solo el archivo de importación en un commit local. El TOML manual, el lockfile y el workspace MUST permanecer iguales. Un fallo MUST conservar el estado anterior y no crear commit.

#### Scenario: Confirmar sin identidad de git
- **WHEN** faltan los datos de identidad de git y la importación o el retiro modificarían el catálogo
- **THEN** la revisión funciona y aplicar con `--yes` falla con código 1 y `git.identity_missing` sin modificar el registro

### Requirement: Aviso de desincronización de mise
`open` SHALL comparar lo aprobado con el checkout principal del workspace. Un cambio semántico, una entrada o script ausente, un script modificado o un origen no verificable SHALL generar un aviso con el origen, las entradas afectadas y cómo revisar. Los cambios solo de formato y ajenos a lo aprobado MUST NOT generar avisos. La observación MUST NOT cambiar el catálogo, fijar herramientas ni modificar lo aprobado.

#### Scenario: Otra rama cambia una versión aprobada
- **WHEN** se aprobó `node = "22"`, el otro workspace tiene `node = "24"` en su checkout y el usuario ejecuta `yoby open` en ese otro workspace
- **THEN** la apertura informa la desincronización y mantiene la solicitud `22` y su lockfile

#### Scenario: El script de la tarea cambia
- **WHEN** cambia el contenido del script referenciado por `test`
- **THEN** `open --json` advierte qué tarea cambió
- **AND** la configuración que genera ese `open` deja de ofrecer `test` hasta que el script vuelva a coincidir o se apruebe la nueva huella

#### Scenario: Solo cambia el formato
- **WHEN** se reordenan las declaraciones, se cambian comentarios o se agrega una tarea que no fue importada
- **THEN** `open` no informa desincronización

#### Scenario: Origen no verificable
- **WHEN** el checkout sigue siendo el previsto pero falta su `mise.toml` o su contenido ya no se puede leer
- **THEN** `open` advierte que el origen no se puede verificar y conserva lo aprobado en el catálogo
- **AND** sigue usando las entradas que puede aplicar y retira las copias de scripts que no pueda comprobar

#### Scenario: El principal se clona en la misma apertura
- **WHEN** falta el repo principal de un workspace con importación y `open` logra clonarlo
- **THEN** compara ese checkout recién clonado, prepara las copias aprobadas que correspondan y evita un aviso de origen ausente debido solo a que el repositorio aún no estaba clonado

### Requirement: Presentación de avisos de importación
El aviso SHALL estar en el resultado de `open`, también con `--json`. Con `--here`, todos los avisos de importación, incluidos el origen reemplazado y las entradas desplazadas, SHALL salir por stderr antes de conectar la terminal.

#### Scenario: Abrir en la terminal actual con avisos pendientes
- **WHEN** hay desincronización, origen reemplazado o entradas desplazadas y el usuario ejecuta `yoby open api-fix --here`
- **THEN** stderr muestra los avisos pertinentes antes de conectar a la sesión

### Requirement: Prioridad de la configuración manual de mise
Si ambas fuentes declaran el mismo nombre o alias de tarea, o el mismo nombre normalizado de herramienta, SHALL tener efecto solo la declaración manual y `open` SHALL avisar qué entrada importada quedó desplazada.

#### Scenario: Una tarea manual desplaza una importada
- **WHEN** el usuario declara a mano una tarea con el mismo nombre o alias que una ya importada y abre el workspace
- **THEN** la tarea manual tiene efecto y la apertura identifica la tarea desplazada

### Requirement: Disponibilidad de las tareas de mise importadas
Cuando el repositorio principal configurado deja de corresponder al nombre y a la URL del origen registrado, `open` SHALL avisar y dejar fuera las tareas importadas que dependían de ese checkout hasta que se revise la importación. Una tarea importada con una dependencia que dejó de estar disponible SHALL quedar fuera, con aviso. La exclusión SHALL propagarse a las tareas importadas que pierdan una dependencia por ese motivo.

#### Scenario: El repo principal cambia conservando su nombre
- **WHEN** cambia la URL del repositorio principal en el catálogo y el nombre local sigue siendo el mismo
- **THEN** `open` advierte que el origen ya no corresponde y la tarea importada no ejecuta contenido del repositorio nuevo

### Requirement: Cambio de importación durante project lock
Si las solicitudes efectivas de herramientas cambian mientras se resuelve un lockfile o se prepara su retiro, el comando MUST fallar con código 1 y `mise.lock_stale`, pedir reintentar y dejar igual el lockfile y el catálogo.

#### Scenario: La importación cambia antes de publicar el lockfile
- **WHEN** la configuración efectiva de herramientas cambia mientras se resuelve un lockfile o se prepara su retiro
- **THEN** `project lock` falla con código 1 y `mise.lock_stale`, pide reintentar y conserva el lockfile anterior sin crear un commit

### Requirement: Versión de herramienta incompatible con el lock
Cuando una versión activa ya no coincide con lo fijado, la aplicación con mise SHALL fallar y guiar al usuario a fijarla de nuevo.

#### Scenario: Una versión importada cambió
- **WHEN** el catálogo pide una versión importada que el lockfile del proyecto no admite
- **THEN** la aplicación de capas falla y el diagnóstico guía al usuario a fijarla de nuevo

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
