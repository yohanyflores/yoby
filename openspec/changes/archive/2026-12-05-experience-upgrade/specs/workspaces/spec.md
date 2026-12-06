## MODIFIED Requirements

### Requirement: Contenedor identificado por etiquetas
El contenedor SHALL llevar las etiquetas `yoby.workspace=<ws>`, `yoby.project=<proyecto>` y `yoby.owner=<UID del usuario del target>`. yoby SHALL encontrarlo por el proyecto de compose del workspace y su servicio `workspace`, sin filtrar por esas etiquetas, y usarlo solo si es del workspace (spec `experiencia`, «Contenedor de otro workspace»). Su estado se consulta en Docker y MUST NOT guardarse en el catálogo.

#### Scenario: Un contenedor por workspace
- **WHEN** el usuario ejecuta `yoby open api-fix` dos veces
- **THEN** hay un solo contenedor con la etiqueta `yoby.workspace=api-fix`
- **AND** el catálogo no cambia

#### Scenario: Conectarse al contenedor de otra raíz
- **WHEN** otra raíz de yoby del mismo usuario tiene en marcha y listo el contenedor de un workspace `api-fix` del mismo proyecto del catálogo, la raíz actual también define `api-fix`, y el usuario ejecuta `yoby attach api-fix` en una terminal
- **THEN** el comando falla con código 1, `error.code` vale `workspace.foreign_container`, y la terminal no se conecta a ese contenedor

### Requirement: Contenedor existente
Si el contenedor del proyecto de compose del workspace es del workspace y ya está en marcha, `yoby open` SHALL usarlo sin recrearlo. Si existe detenido, SHALL arrancarlo de nuevo, sin crear otro. Si no es del workspace, `yoby open` MUST fallar con `workspace.foreign_container` sin usarlo.

#### Scenario: Contenedor detenido
- **WHEN** el contenedor del proyecto de compose de `api-fix` existe detenido y el usuario ejecuta `yoby open api-fix`
- **THEN** ese mismo contenedor queda en marcha y no se crea otro

### Requirement: Aperturas simultáneas
Si otro `yoby open` del mismo workspace está en curso, `yoby open` MUST fallar con código 1 y el código de error `workspace.busy`, sin modificar nada. El mismo workspace es el mismo proyecto de compose, aunque lo abran dos raíces de yoby distintas.

#### Scenario: Dos aperturas a la vez
- **WHEN** un `yoby open api-fix` está en curso y el usuario ejecuta otro `yoby open api-fix`
- **THEN** el segundo falla con código 1 y `error.code` vale `workspace.busy`

#### Scenario: Dos raíces a la vez
- **WHEN** un `yoby open api-fix` de una raíz de yoby está en curso y el mismo usuario ejecuta `yoby open api-fix` desde otra raíz, con otro `this_target`
- **THEN** el segundo falla con código 1 y `error.code` vale `workspace.busy`

### Requirement: Aviso de contenedor desactualizado
Si el contenedor del proyecto de compose, ya comprobado como del workspace, tiene otra imagen que la experiencia actual del workspace, comparadas por su identificador, o una configuración distinta de la que generaría yoby, sin contar cómo se escribe la referencia de la imagen, `yoby open` SHALL usarlo igual y avisar en su resultado que está desactualizado, sugiriendo `--recreate`. MUST NOT recrearlo por su cuenta.

#### Scenario: Configuración cambiada
- **WHEN** el contenedor de `api-fix` está en marcha, el usuario cambia algo del catálogo que altera la configuración generada del workspace y ejecuta `yoby open api-fix`
- **THEN** el contenedor es el mismo y el resultado incluye un aviso que sugiere `--recreate`

#### Scenario: Imagen reconstruida
- **WHEN** `local.toml` declara `experience = "local"`, el contenedor de `api-fix` está en marcha con la experiencia registrada de `api-fix`, el usuario cambia una fuente de la experiencia, la reconstruye con `experience/build.sh` y ejecuta `yoby open api-fix`
- **THEN** el contenedor es el mismo y el resultado no incluye el aviso de contenedor desactualizado, sino el de otra experiencia disponible, que sugiere `yoby experience upgrade api-fix`

#### Scenario: Contenedor creado antes de registrar la experiencia
- **WHEN** el contenedor de `api-fix` se creó con `localhost/yoby/experience:dev` antes de que `api-fix` tuviera experiencia registrada, nada más cambió, y el usuario ejecuta `yoby open api-fix`
- **THEN** yoby registra esa imagen por su identificador y el resultado no incluye ningún aviso de contenedor desactualizado

#### Scenario: UID distinto del de la imagen
- **WHEN** el UID del usuario del target no coincide con el del usuario de la imagen, nada cambió desde que se creó el contenedor de `api-fix`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el resultado no incluye ningún aviso de contenedor desactualizado
