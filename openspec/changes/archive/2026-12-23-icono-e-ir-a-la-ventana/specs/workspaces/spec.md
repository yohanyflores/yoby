## MODIFIED Requirements

### Requirement: Abrir un workspace
`yoby open <ws>` SHALL preparar el workspace en su target, levantar su contenedor si no está en marcha y abrir una ventana de terminal conectada a su sesión (ver capacidad `terminal`). Si el workspace ya tiene una ventana abierta, SHALL ir a ella en vez de preparar y abrir otra, salvo con `--new-window` (ver capacidad `terminal`, «Ir a la ventana abierta»). Si el workspace no existe en el catálogo, MUST fallar con código 1 y el código de error `workspace.not_found` sin modificar nada.

#### Scenario: Abrir un workspace creado
- **WHEN** `api-fix` existe en el catálogo, su target es la máquina actual y el usuario ejecuta `yoby open api-fix`
- **THEN** el contenedor de `api-fix` está en marcha y se abre una ventana conectada a su sesión

#### Scenario: Workspace inexistente
- **WHEN** no existe `workspaces/nada.toml` y el usuario ejecuta `yoby open nada`
- **THEN** el comando falla con código 1 y `error.code` vale `workspace.not_found`

### Requirement: Comprobaciones antes de abrir
`yoby open` MUST comprobar, antes de modificar nada y en este orden: catálogo y `local.toml` válidos, que el workspace existe, que su target es alcanzable, la terminal (gráfica, o interactiva con `--here`), los permisos de la raíz, el largo de la ruta del socket del agente, las llaves del perfil si faltan repositorios, que Docker responde y que la imagen de experiencia está o se pudo descargar. Para ir a la ventana, las tres primeras. Sin Docker MUST fallar con código 1 y `docker.unavailable`.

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

#### Scenario: Docker no disponible en el servidor
- **WHEN** `api-fix` está en el target remoto `server`, la laptop tiene Docker y `server` no
- **THEN** `yoby open api-fix` falla con código 1, `error.code` vale `docker.unavailable` y la raíz de yoby de `server` no cambió

#### Scenario: Ir a la ventana sin Docker
- **WHEN** en Hyprland hay una ventana de `api-fix`, `docker` no responde y el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana de `api-fix` queda enfocada y el comando termina con código 0

### Requirement: Aperturas simultáneas
`yoby open`, `lane open` y `lane close` MUST usar la misma exclusión por workspace que los cambios de experiencia. Si otro de esos comandos ya está mutando ese workspace, el siguiente MUST fallar con código 1 y `workspace.busy`, sin modificar nada. El mismo workspace es el mismo proyecto de compose, aunque lo abran dos raíces de yoby distintas. Ir a la ventana abierta no toma la exclusión.

#### Scenario: Dos aperturas a la vez
- **WHEN** un `yoby open api-fix` está en curso y el usuario ejecuta otro `yoby open api-fix`
- **THEN** el segundo falla con código 1 y `error.code` vale `workspace.busy`

#### Scenario: Dos raíces a la vez
- **WHEN** un `yoby open api-fix` de una raíz de yoby está en curso y el mismo usuario ejecuta `yoby open api-fix` desde otra raíz, con otro `this_target`
- **THEN** el segundo falla con código 1 y `error.code` vale `workspace.busy`

#### Scenario: Una actualización y el cierre de una lane
- **WHEN** una actualización con `--yes` tiene el candado del workspace y se ejecuta `lane close`
- **THEN** falla con `workspace.busy` y conserva los worktrees y la sesión

#### Scenario: Ir a la ventana durante una actualización
- **WHEN** en Hyprland hay una ventana de `api-fix`, una actualización con `--yes` tiene el candado del workspace, y el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana de `api-fix` queda enfocada y el comando termina con código 0

### Requirement: Resultado de la apertura
Al terminar bien sin `--here`, `yoby open` SHALL informar el workspace, el target, si abrió una ventana o fue a la que ya estaba, y los avisos. Si abrió una, SHALL informar también el identificador del contenedor, si se creó, se arrancó o ya estaba en marcha, los repositorios clonados en esa ejecución y la terminal usada. Con `--json`, esos datos SHALL ir en el documento JSON del resultado.

#### Scenario: Resultado en JSON
- **WHEN** el usuario ejecuta `yoby open api-fix --json`
- **THEN** el JSON incluye el workspace, el target, el contenedor con su estado, los repositorios clonados, la terminal y los avisos
- **AND** no incluye ningún dato de instalación de runtime

#### Scenario: Fue a la ventana
- **WHEN** en Hyprland hay una ventana de `api-fix` y el usuario ejecuta `yoby open api-fix --json`
- **THEN** el JSON dice que fue a la ventana que ya estaba, con el workspace, el target y los avisos

### Requirement: Última apertura
`yoby open` SHALL registrar en este host cuándo abrió bien un workspace, en una ventana o con `--here`, o fue a su ventana, desde el CLI o desde el manager. El registro MUST NOT ir al catálogo. Si no se puede escribir, `yoby open` SHALL terminar igual, con un aviso. `yoby workspace delete` SHALL quitarlo.

#### Scenario: Apertura correcta
- **WHEN** el usuario ejecuta `yoby open api-fix`, que abre su ventana, y después `yoby workspace list --json`
- **THEN** `api-fix` trae en `last_opened` la hora de esa apertura, y el catálogo no tiene cambios

#### Scenario: Ir a la ventana
- **WHEN** en Hyprland hay una ventana de `api-fix` y el usuario ejecuta `yoby open api-fix`, y después `yoby workspace list --json`
- **THEN** `api-fix` trae en `last_opened` la hora de ese `open`

#### Scenario: Apertura fallida
- **WHEN** `yoby open api-fix` falla al clonar
- **THEN** la última apertura de `api-fix` no cambia

#### Scenario: Otro host
- **WHEN** `api-fix` se abrió desde otro host y nunca desde este
- **THEN** en este host `last_opened` es nulo

## ADDED Requirements

### Requirement: Ventanas en la lista
En Hyprland, `yoby workspace list` SHALL decir si cada workspace tiene su ventana principal abierta en este host, sea cual sea su target. Fuera de Hyprland, o si no se pudo buscar, MUST NOT decir nada de las ventanas ni agregar avisos por eso.

#### Scenario: Con ventana abierta
- **WHEN** en Hyprland hay una ventana de `api-fix`, solo la de una lane de `web`, y el usuario ejecuta `yoby workspace list --json`
- **THEN** `api-fix` dice que tiene ventana, y `web`, que no

#### Scenario: Fuera de Hyprland
- **WHEN** no hay Hyprland y el usuario ejecuta `yoby workspace list --json`
- **THEN** ningún workspace dice nada de ventanas, y no hay avisos por eso
