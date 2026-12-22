## MODIFIED Requirements

### Requirement: Imagen compatible con el motor
Antes de modificar nada, cada comando MUST comprobar que la imagen que ejecutaría (la del workspace en `open`, el destino en `experience upgrade|rollback`, la actual de yoby en los demás, salvo el contenedor de Git de las lanes y de `workspace delete`) declara el contrato que espera su versión de yoby (ADR-0013) y las etiquetas de herramientas y de dotfiles. Si no, MUST fallar con código 1 y `experience.image_incompatible`, nombrando la imagen. El origen de una actualización no se valida.

#### Scenario: Imagen sin la versión del contrato
- **WHEN** `local.toml` declara `experience = "local"`, la imagen local no declara la versión del contrato, `api-fix` no tiene contenedor ni experiencia registrada, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `experience.image_incompatible` y el mensaje sugiere `experience/build.sh`
- **AND** no se creó ningún contenedor ni se modificó ninguna carpeta

#### Scenario: Canal main con otro contrato
- **WHEN** `local.toml` declara `experience = "main"` y la imagen de ese canal declara un contrato distinto del que espera yoby
- **THEN** `yoby experience upgrade api-fix` falla con código 1, `error.code` vale `experience.image_incompatible` y el mensaje sugiere actualizar yoby o quitar `experience` de `local.toml`

## ADDED Requirements

### Requirement: Experiencia del contenedor de Git del borrado
`yoby workspace delete` SHALL usar para su contenedor de Git la experiencia registrada del workspace o, sin registro, la imagen de su propio contenedor, y MUST NOT descargarla ni usar la experiencia actual de yoby. Solo le SHALL exigir la capacidad de worktrees relativos. Si no hay ninguna de las dos, no está en Docker o no tiene esa capacidad, los repositorios SHALL quedar como no revisados (spec `workspaces`, «Repositorio que no se puede revisar»).

#### Scenario: Borrar con una experiencia de otro contrato
- **WHEN** la experiencia de `api-fix` declara un contrato anterior y la capacidad de worktrees relativos, y el usuario ejecuta `yoby workspace delete api-fix`
- **THEN** la revisión usa esa experiencia y no falla por el contrato
