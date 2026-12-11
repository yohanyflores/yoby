# Delta de experiencia

## ADDED Requirements

### Requirement: Capacidad de worktrees relativos de la experiencia
Las imágenes publicadas o construidas para L1 SHALL declarar mediante una etiqueta si su Git admite worktrees relativos, de modo que pueda comprobarse antes de arrancarlas. Las imágenes anteriores sin esa capacidad declarada SHALL seguir siendo elegibles para workspaces sin repositorios en ese formato, si cumplen las demás condiciones de compatibilidad.

#### Scenario: Capacidad comprobable sin arrancar la imagen
- **WHEN** yoby inspecciona una imagen de experiencia de L1
- **THEN** la imagen declara la capacidad de worktrees relativos y su Git permite usarlos

#### Scenario: Imagen anterior en un workspace sin worktrees relativos
- **WHEN** el workspace tiene registrada una experiencia anterior a L1, compatible con el motor, y ninguno de sus repositorios usa el formato relativo
- **THEN** la ausencia de la etiqueta de worktrees relativos no impide su apertura normal ni volver a ella

### Requirement: Destino de experiencia compatible con los repositorios
`experience upgrade` y `experience rollback` MUST rechazar con código 1 y `experience.image_incompatible` un destino sin capacidad de worktrees relativos si algún repositorio del workspace usa ese formato. SHALL indicar el workspace y la imagen de destino. La comprobación aplica a la revisión y a la aplicación bajo candado, antes de sustituir el registro o eliminar el contenedor.

#### Scenario: Volver a una imagen antigua después de cerrar todas las lanes
- **GIVEN** al crear una lane se activaron los worktrees relativos y después el usuario cerró la última lane
- **WHEN** el usuario ejecuta `yoby experience rollback <ws>`, con o sin `--yes`, hacia la imagen anterior con Git incompatible
- **THEN** el comando falla con código 1 y `experience.image_incompatible`, y conserva el registro y el contenedor actual

#### Scenario: Actualizar hacia un destino incompatible
- **WHEN** un repositorio usa el formato relativo y la imagen de actualización carece de esa capacidad
- **THEN** la revisión informa el problema de compatibilidad y, con `--yes`, no se elimina el contenedor ni se modifica el registro del workspace afectado

## MODIFIED Requirements

### Requirement: Padres de los puntos de montaje
La imagen de experiencia SHALL traer creados todos los directorios padres de los puntos de montaje definidos por el ADR-0004, también los de capacidades que todavía no los montan, para que Docker nunca los cree. Todos MUST pertenecer al usuario del contenedor, también cuando su UID y su GID se ajustaron a los del usuario del target. La imagen SHALL preparar además el punto de montaje `/workspace/lanes`.

#### Scenario: Padre dentro del home
- **WHEN** el workspace está en marcha
- **THEN** `~/.local/share` existe dentro del contenedor y su dueño es el usuario del contenedor

#### Scenario: Padres con el UID ajustado
- **WHEN** el UID y el GID del usuario del target son `1234` y el workspace está en marcha
- **THEN** `/workspace`, `/persistent` y `~/.local/share` pertenecen, dentro del contenedor, al UID `1234` y al GID `1234`

#### Scenario: Punto de montaje de lanes antes de montar
- **WHEN** se inspecciona el sistema de archivos de la imagen de experiencia de L1
- **THEN** existe el directorio `/workspace/lanes`

### Requirement: Herramientas mínimas
La imagen de experiencia SHALL incluir `bash`, `git`, el cliente de OpenSSH, zellij y mise, en versiones fijadas por la experiencia. Git SHALL ser 2.48 o posterior en las nuevas imágenes. La shell del usuario del contenedor, y la que abre zellij, SHALL ser bash, y SHALL tener mise activado.

#### Scenario: Herramientas disponibles
- **WHEN** el workspace está en marcha y el usuario ejecuta `git --version`, `ssh -V`, `zellij --version` y `mise --version` dentro del contenedor
- **THEN** los cuatro comandos terminan con código 0
- **AND** en la experiencia que admite lanes, `git --version` indica 2.48 o superior

#### Scenario: Shell del usuario
- **WHEN** el usuario abre un panel nuevo en la sesión del workspace
- **THEN** el panel corre bash, y las herramientas de las capas de mise están en su `PATH`

### Requirement: Actualizaciones simultáneas
Con `--yes`, `experience upgrade` y `experience rollback` SHALL tomar los candados del lote antes de revisar y conservarlos hasta terminar de aplicar. Comparten candado con `open`, `lane open` y `lane close`, que lo toman antes de leer la experiencia del workspace y resolver su imagen si corresponde. Un comando que no consiga el candado MUST fallar con código 1 y `workspace.busy` sin modificar nada. La revisión sin `--yes` no toma candados.

#### Scenario: Actualizar mientras se abre
- **WHEN** un `yoby open api-fix` está en curso y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** el segundo falla con código 1, `error.code` vale `workspace.busy`, y nada cambió

#### Scenario: Abrir mientras se actualiza
- **WHEN** un `yoby experience upgrade api-fix --yes` está en curso y el usuario ejecuta `yoby open api-fix`
- **THEN** el segundo falla con código 1 y `error.code` vale `workspace.busy`

#### Scenario: Volver a la experiencia anterior mientras se abre una lane
- **WHEN** `lane open` tiene el candado del workspace y se solicita `experience rollback --yes` para ese mismo workspace
- **THEN** el rollback falla con código 1 y `workspace.busy`, y conserva el registro y el contenedor
