## MODIFIED Requirements

### Requirement: Listar los proyectos
`yoby project list` SHALL mostrar todos los proyectos del catálogo, ordenados por identificador, con sus labels, sus identidades permitidas, sus repositorios y sus workspaces, también los que no tienen ninguno. Con `--json` SHALL incluir además:
- el ícono y la URL de cada repositorio, con el principal primero;
- sus herramientas efectivas, de su `mise.toml` y de su importación aprobada, cada una con su origen (`manual` o `imported`), las versiones pedidas si es importada, y si figura en el lockfile del proyecto;
- su importación aprobada, si la tiene: sus herramientas y sus tareas, cada tarea con su descripción, y las entradas que una declaración de `mise.toml` desplaza o que quedan fuera en cascada, marcadas como tales;
- el estado de su lockfile: la ruta dentro del catálogo, si existe y si todas las herramientas efectivas figuran en él. Es la misma comprobación por nombre que hace `yoby open` antes de `mise.lock_missing`, y no acredita que las versiones del lockfile sigan siendo las pedidas.

Sobre un catálogo válido, el listado MUST NOT fallar por la combinación de la configuración manual con la importación, aunque `yoby open` no pueda combinarlas. MUST NOT conectarse a ningún target ni modificar nada. Sin proyectos, SHALL terminar con código 0 e informarlo.

#### Scenario: Proyecto sin workspaces
- **WHEN** `facturas` no tiene workspaces, `pagos` tiene `api-pagos` y `pagos-local`, y el usuario ejecuta `yoby project list --json`
- **THEN** la salida trae `facturas` con una lista de workspaces vacía y `pagos` con los dos

#### Scenario: Servidor apagado
- **WHEN** el único workspace de `infra` está en un target que no responde y el usuario ejecuta `yoby project list`
- **THEN** el comando muestra `infra` sin intentar conectarse

#### Scenario: Herramienta sin fijar
- **WHEN** `projects/api/mise.toml` declara `jq` y `yq`, `projects/api/mise.lock` contiene solo `jq`, y el usuario ejecuta `yoby project list --json`
- **THEN** `api` trae `jq` en el lockfile y `yq` fuera de él, las dos con origen `manual`, y su lockfile figura como incompleto

#### Scenario: Herramientas y tareas importadas
- **WHEN** `api` tiene una importación aprobada con `node = "22"` y la tarea `test`, sin `mise.toml` manual ni lockfile, y el usuario ejecuta `yoby project list --json`
- **THEN** `api` trae `node` con origen `imported`, la versión `22` y fuera del lockfile, la importación con `node` y la tarea `test`, y su lockfile figura como inexistente

#### Scenario: Proyecto sin herramientas
- **WHEN** `notas` no tiene `mise.toml`, importación ni lockfile, y el usuario ejecuta `yoby project list --json`
- **THEN** `notas` trae una lista de herramientas vacía, ninguna importación, y su lockfile figura como completo

#### Scenario: Importación desplazada por completo
- **WHEN** `api` importó `node`, y después `projects/api/mise.toml` declaró `node` a mano, y el usuario ejecuta `yoby project list --json`
- **THEN** `api` trae `node` con origen `manual`, y su importación con `node` marcada como desplazada

#### Scenario: Configuración que open no puede combinar
- **WHEN** `projects/api/mise.toml` declara `tasks = 1`, `api` importó la tarea `test`, y el usuario ejecuta `yoby project list --json`
- **THEN** el comando termina con código 0 y `api` trae sus herramientas y su importación

## ADDED Requirements

### Requirement: Mostrar el perfil
`yoby profile show` SHALL mostrar el perfil del usuario en el catálogo:
- si existe `profile/config.toml`, y sus herramientas, cada una con su indicación de si figura en `profile/mise.lock`, y el estado del lockfile, con la misma comprobación por nombre que en `project list`;
- los dotfiles, uno por archivo afectado, como lo escribió el perfil, con si lo edita o lo reemplaza; varias ediciones del mismo archivo SHALL salir una sola vez;
- las carpetas persistentes de `profile/yoby.toml`, cada una con su ruta y su nivel.

Sale en texto y, con `--json`, en un documento con esos datos. MUST NOT conectarse a ningún target, ejecutar Docker ni modificar nada. Sin perfil, SHALL terminar con código 0 con las tres listas vacías. Si el catálogo no es válido, SHALL fallar con código 3.

#### Scenario: Perfil completo
- **WHEN** `profile/config.toml` declara `fd` y `ripgrep`, `profile/mise.lock` contiene solo `fd`, reemplaza `~/.config/nvim/init.lua` y edita `~/.bashrc`, `profile/yoby.toml` persiste `~/.local/share/atuin` con nivel `user`, y el usuario ejecuta `yoby profile show --json`
- **THEN** la salida trae `fd` en el lockfile y `ripgrep` fuera de él, el lockfile como incompleto, los dos dotfiles con su tipo y la carpeta con su nivel

#### Scenario: Sin perfil
- **WHEN** `profile/` no tiene `config.toml` ni `yoby.toml`, y el usuario ejecuta `yoby profile show`
- **THEN** el comando termina con código 0 e informa que el perfil no declara herramientas, dotfiles ni carpetas

#### Scenario: Catálogo inválido
- **WHEN** `profile/config.toml` no es TOML válido y el usuario ejecuta `yoby profile show`
- **THEN** el comando falla con código 3

### Requirement: Editar la configuración de mise
`yoby project edit-mise <proyecto>` SHALL abrir `projects/<proyecto>/mise.toml`, y `yoby profile edit-mise`, `profile/config.toml`, con el editor de `$VISUAL`, o de `$EDITOR`, o `nvim`, en la terminal donde corre. El editor SHALL trabajar sobre una copia fuera del catálogo, vacía si el archivo no existe. Al cerrarse:
- si la copia no cambió, el comando MUST NOT escribir ni commitear nada, y SHALL decirlo;
- si cambió y el catálogo resultante es válido, como lo juzga `yoby catalog validate`, SHALL guardarla en el catálogo con un commit propio y decir si cambiaron las herramientas declaradas, porque entonces falta fijarlas;
- si cambió y no es válida, MUST NOT guardarla, SHALL mostrar el error y SHALL ofrecer volver al editor con lo escrito o descartarlo.

Si el archivo ya tiene cambios sin commitear en el catálogo, el comando SHALL fallar con `catalog.uncommitted` sin abrir el editor. Si el editor no existe, SHALL decirlo sin cambiar nada. Con `--json` SHALL rechazarse (`cli.usage`), porque necesita la terminal. MUST NOT conectarse a ningún target ni ejecutar Docker.

#### Scenario: Agregar una herramienta
- **WHEN** `projects/api/mise.toml` declara `jq`, el usuario ejecuta `yoby project edit-mise api`, agrega `yq` y cierra el editor
- **THEN** el catálogo tiene un commit con `projects/api/mise.toml` declarando `jq` y `yq`, y el comando dice que falta fijar las herramientas

#### Scenario: Sin cambios
- **WHEN** el usuario ejecuta `yoby profile edit-mise` y cierra el editor sin cambiar nada
- **THEN** el catálogo no cambia y el comando dice que no hubo cambios

#### Scenario: Archivo inválido
- **WHEN** el usuario ejecuta `yoby project edit-mise api`, deja `[tools` sin cerrar y cierra el editor
- **THEN** el comando muestra el error y ofrece volver al editor con lo escrito o descartarlo; si descarta, el catálogo no cambia

#### Scenario: Cambios sin commitear
- **WHEN** `projects/api/mise.toml` tiene cambios sin commitear y el usuario ejecuta `yoby project edit-mise api`
- **THEN** el comando falla con `catalog.uncommitted` sin abrir el editor

### Requirement: Configuración de los puertos
Un proyecto MAY declarar la configuración de sus puertos en `projects/<id>/ports.toml`, y un workspace en su ficha, `workspaces/<id>.toml`, con una tabla `[ports.<puerto>]` por puerto del contenedor ([ADR-0044](../../../../../docs/adr/0044-puertos-del-workspace.md)). Cada tabla MAY tener `label` (hasta 40 caracteres, sin caracteres de control), `local` (puerto local fijo, 1–65535) y `on_appear` (`notify`, `silent`, `forward`, `open` o `ignore`; por defecto `notify`). Un puerto con una tabla, aunque esté vacía, SHALL quedar definido. La configuración efectiva de un puerto SHALL tomar cada campo del workspace si lo declara, y si no, del proyecto. Un valor inválido o una clave desconocida SHALL hacer inválido el catálogo, con el archivo y el campo.

`yoby workspace port <ws> <puerto> [--label <texto>] [--local <puerto>] [--on-appear <valor>]` SHALL guardar en la ficha del workspace los campos dados y hacer un commit. Sin campos, SHALL definir el puerto en el workspace con una tabla vacía. Un valor vacío SHALL borrar ese campo del workspace y dejar el puerto definido, y `--reset` SHALL borrar toda la tabla del puerto en el workspace. `yoby project edit-ports <proyecto>` SHALL editar `projects/<id>/ports.toml` como `edit-mise` edita `mise.toml`: con el editor, sobre una copia, validando y con un commit.

#### Scenario: El workspace gana campo por campo
- **WHEN** el proyecto declara `[ports.5173]` con `label = "web"` y `on_appear = "open"`, y el workspace `api` declara `[ports.5173]` con `local = 9000`
- **THEN** la configuración efectiva del 5173 en `api` es `web`, puerto local 9000 y abrir al aparecer

#### Scenario: Cambiar el puerto local de un workspace
- **WHEN** el usuario ejecuta `yoby workspace port api 5173 --local 9000`
- **THEN** la ficha de `api` tiene `[ports.5173]` con `local = 9000`, el resto de la ficha no cambia, y hay un commit

#### Scenario: Definir un puerto que no escucha
- **WHEN** el usuario ejecuta `yoby workspace port api 3000` y nada escucha en el 3000
- **THEN** la ficha de `api` tiene `[ports.3000]` sin campos, el 3000 queda definido, y hay un commit

#### Scenario: Valor inválido
- **WHEN** `projects/demo/ports.toml` declara `on_appear = "siempre"`
- **THEN** el catálogo es inválido y el error nombra `projects/demo/ports.toml` y `on_appear`

#### Scenario: Editar la receta
- **WHEN** el usuario ejecuta `yoby project edit-ports demo`, agrega `[ports.8000]` con `label = "api"` y cierra el editor
- **THEN** `projects/demo/ports.toml` queda guardado y hay un commit
