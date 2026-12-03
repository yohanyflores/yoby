# experiencia Specification

## Purpose

Define lo que yoby exige de la imagen de experiencia sobre la que corre cada workspace, y cómo la obtiene: qué usuario, herramientas, carpetas y configuración de zellij trae.

## Requirements

### Requirement: Imagen de experiencia local
`yoby open` SHALL usar la imagen de experiencia que corresponde a su versión de yoby. Si esa imagen no existe en el Docker del target, MUST fallar con código 1 y el código de error `experience.image_missing` antes de crear ningún contenedor, y MUST NOT descargarla de ningún registro. El mensaje SHALL indicar la imagen esperada y sugerir `experience/build.sh`.

#### Scenario: Imagen ausente
- **WHEN** la imagen de experiencia no existe en el Docker local y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `experience.image_missing` y el mensaje sugiere `experience/build.sh`
- **AND** no se crea ningún contenedor ni se descarga ninguna imagen

### Requirement: Construcción local de la experiencia
`experience/build.sh` SHALL construir, en el Docker local, la imagen de experiencia con el nombre que espera la versión de yoby del mismo repositorio, sin publicarla en ningún registro. Repetirlo con las mismas fuentes SHALL dar una imagen con el mismo contenido.

#### Scenario: Construir y abrir
- **WHEN** el usuario ejecuta `experience/build.sh` y después `yoby open api-fix`
- **THEN** `yoby open` encuentra la imagen y no falla con `experience.image_missing`

### Requirement: Usuario del contenedor
Los procesos del workspace SHALL correr con un usuario que no es root, cuyos UID y GID coinciden con los del usuario del target. Los archivos que ese usuario crea en una carpeta montada SHALL pertenecer, en el target, al usuario del target.

#### Scenario: Archivo creado dentro del contenedor
- **WHEN** dentro del workspace se crea un archivo en `/workspace/sandbox/`
- **THEN** en el target, el archivo está en `workspaces/<ws>/sandbox/` y su dueño es el usuario del target

#### Scenario: UID distinto del de la imagen
- **WHEN** el UID y el GID del usuario del target son `1234` y dentro del workspace se crea un archivo en `/workspace/sandbox/`
- **THEN** el usuario del workspace tiene UID `1234` y GID `1234`, y su home le pertenece
- **AND** en el target, el dueño del archivo es el usuario del target

### Requirement: Padres de los puntos de montaje
La imagen de experiencia SHALL traer creados todos los directorios padres de los puntos de montaje definidos por el ADR-0004, también los de capacidades que todavía no los montan, para que Docker nunca los cree. Todos MUST pertenecer al usuario del contenedor, también cuando su UID y su GID se ajustaron a los del usuario del target.

#### Scenario: Padre dentro del home
- **WHEN** el workspace está en marcha
- **THEN** `~/.local/share` existe dentro del contenedor y su dueño es el usuario del contenedor

#### Scenario: Padres con el UID ajustado
- **WHEN** el UID y el GID del usuario del target son `1234` y el workspace está en marcha
- **THEN** `/workspace`, `/persistent` y `~/.local/share` pertenecen, dentro del contenedor, al UID `1234` y al GID `1234`

### Requirement: Herramientas mínimas
La imagen de experiencia SHALL incluir `bash`, `git`, el cliente de OpenSSH, zellij y mise, en versiones fijadas por la experiencia. La shell del usuario del contenedor, y la que abre zellij, SHALL ser bash, y SHALL tener mise activado.

#### Scenario: Herramientas disponibles
- **WHEN** el workspace está en marcha y el usuario ejecuta `git --version`, `ssh -V`, `zellij --version` y `mise --version` dentro del contenedor
- **THEN** los cuatro comandos terminan con código 0

#### Scenario: Shell del usuario
- **WHEN** el usuario abre un panel nuevo en la sesión del workspace
- **THEN** el panel corre bash, y las herramientas de las capas de mise están en su `PATH`

### Requirement: Configuración completa de zellij
La imagen SHALL traer una configuración de zellij completa y válida, con copiar al seleccionar activado. Una sesión nueva MUST abrirse directamente en la shell, sin asistente de configuración, pantalla de bienvenida ni notas de versión.

#### Scenario: Configuración válida
- **WHEN** dentro del contenedor se ejecuta `zellij setup --check`
- **THEN** el comando informa que la configuración es válida

#### Scenario: Primera sesión
- **WHEN** el usuario se conecta por primera vez a la sesión de un workspace recién creado
- **THEN** ve una shell, sin asistente de configuración ni pantallas de bienvenida

### Requirement: Usuario ajustado antes de usarse
`yoby open` SHALL terminar con el usuario del contenedor ya ajustado al UID y GID del usuario del target: todo proceso que yoby ejecute después en el contenedor, incluida la sesión de zellij, SHALL correr con ese UID y ese GID.

#### Scenario: Proceso inmediato
- **WHEN** el UID del usuario del target es `1234`, el usuario ejecuta `yoby open api-fix` y, apenas termina, se ejecuta `id -u` en el contenedor con el usuario del workspace
- **THEN** el resultado es `1234`

### Requirement: Imagen compatible con el motor
Después de comprobar que existe la imagen de experiencia, y antes de modificar nada, `yoby open` MUST comprobar que la imagen declara la versión del contrato que espera su versión de yoby (ADR-0013). Si no la declara, o declara otra, MUST fallar con código 1 y el código de error `experience.image_incompatible`, indicando la imagen y sugiriendo `experience/build.sh`.

#### Scenario: Imagen sin la versión del contrato
- **WHEN** la imagen de experiencia no declara la versión del contrato, el contenedor de `api-fix` existe, y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** el comando falla con código 1, `error.code` vale `experience.image_incompatible` y el mensaje sugiere `experience/build.sh`
- **AND** el contenedor sigue existiendo y no se modificó ninguna carpeta

### Requirement: Herramientas declaradas por la experiencia
La imagen de experiencia SHALL declarar qué herramientas fija, de forma que yoby lo lea sin arrancar un contenedor. La lista MUST incluir `git`, `zellij` y `mise`.

#### Scenario: Lista de herramientas
- **WHEN** yoby lee la imagen de experiencia construida con `experience/build.sh`
- **THEN** la lista de herramientas de la experiencia incluye `git`, `zellij` y `mise`
