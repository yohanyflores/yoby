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

### Requirement: Padres de los puntos de montaje
La imagen de experiencia SHALL traer creados todos los directorios padres de los puntos de montaje definidos por el ADR-0004, también los de capacidades que todavía no los montan, para que Docker nunca los cree. Los que están dentro del home del usuario del contenedor MUST pertenecerle.

#### Scenario: Padre dentro del home
- **WHEN** el workspace está en marcha
- **THEN** `~/.local/share` existe dentro del contenedor y su dueño es el usuario del contenedor

### Requirement: Herramientas mínimas
La imagen de experiencia SHALL incluir `bash`, `git`, el cliente de OpenSSH y zellij, en versiones fijadas por la experiencia. La shell del usuario del contenedor, y la que abre zellij, SHALL ser bash.

#### Scenario: Herramientas disponibles
- **WHEN** el workspace está en marcha y el usuario ejecuta `git --version`, `ssh -V` y `zellij --version` dentro del contenedor
- **THEN** los tres comandos terminan con código 0

#### Scenario: Shell del usuario
- **WHEN** el usuario abre un panel nuevo en la sesión del workspace
- **THEN** el panel corre bash

### Requirement: Configuración completa de zellij
La imagen SHALL traer una configuración de zellij completa y válida, con copiar al seleccionar activado. Una sesión nueva MUST abrirse directamente en la shell, sin asistente de configuración, pantalla de bienvenida ni notas de versión.

#### Scenario: Configuración válida
- **WHEN** dentro del contenedor se ejecuta `zellij setup --check`
- **THEN** el comando informa que la configuración es válida

#### Scenario: Primera sesión
- **WHEN** el usuario se conecta por primera vez a la sesión de un workspace recién creado
- **THEN** ve una shell, sin asistente de configuración ni pantallas de bienvenida
