## ADDED Requirements

### Requirement: Usuario ajustado antes de usarse
`yoby open` SHALL terminar con el usuario del contenedor ya ajustado al UID y GID del usuario del target: todo proceso que yoby ejecute después en el contenedor, incluida la sesión de zellij, SHALL correr con ese UID y ese GID.

#### Scenario: Proceso inmediato
- **WHEN** el UID del usuario del target es `1234`, el usuario ejecuta `yoby open api-fix` y, apenas termina, se ejecuta `id -u` en el contenedor con el usuario del workspace
- **THEN** el resultado es `1234`

### Requirement: Imagen compatible con el motor
Después de comprobar que existe la imagen de experiencia, y antes de modificar nada, `yoby open` MUST comprobar que la imagen declara la versión del contrato que espera su versión de yoby (ADR-0013). Si no la declara, o declara otra, MUST fallar con código 1 y el código de error `experience.image_incompatible`, indicando la imagen y sugiriendo `experience/build.sh`.

#### Scenario: Imagen de una versión anterior
- **WHEN** la imagen de experiencia es la que construyó una versión anterior de yoby, sin la versión del contrato, `api-fix` tiene un contenedor del motor anterior, y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** el comando falla con código 1, `error.code` vale `experience.image_incompatible` y el mensaje sugiere `experience/build.sh`
- **AND** el contenedor anterior sigue existiendo y no se modificó ninguna carpeta

## MODIFIED Requirements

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
