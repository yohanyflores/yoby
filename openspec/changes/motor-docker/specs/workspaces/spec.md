## ADDED Requirements

### Requirement: Plugin de compose
Después de comprobar que Docker responde, y antes de comprobar la imagen de experiencia, `yoby open` MUST comprobar que responde el plugin de compose de Docker. Si no responde, MUST fallar con código 1 y el código de error `docker.compose_unavailable`, sin modificar nada.

#### Scenario: Docker sin el plugin de compose
- **WHEN** Docker responde, `docker compose` no está disponible y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `docker.compose_unavailable` y no se crea ninguna carpeta ni contenedor

### Requirement: Un proyecto de compose por workspace
El contenedor de cada workspace SHALL pertenecer a un proyecto de `docker compose` propio, cuya configuración genera yoby en `.yoby/`, con el nombre `yoby-<UID del usuario del target>-<ws>`. Crear, arrancar y recrear el contenedor del workspace SHALL hacerse sobre ese proyecto.

#### Scenario: Proyecto después de abrir
- **WHEN** el UID del usuario del target es `1000` y el usuario ejecuta `yoby open api-fix`
- **THEN** `docker compose ls` muestra el proyecto `yoby-1000-api-fix` en marcha
- **AND** el contenedor con la etiqueta `yoby.workspace=api-fix` pertenece a ese proyecto

### Requirement: Sin imágenes por workspace
`yoby open` MUST NOT crear imágenes de Docker. El contenedor del workspace SHALL usar la imagen de experiencia tal cual, también cuando el UID o el GID del usuario del target no coinciden con los de la imagen.

#### Scenario: Imágenes después de abrir
- **WHEN** el usuario ejecuta `yoby open api-fix` por primera vez
- **THEN** la lista de imágenes de Docker es la misma que antes del comando
- **AND** el contenedor de `api-fix` usa la imagen de experiencia

### Requirement: Contenedor del motor anterior
Si el workspace tiene un contenedor con sus etiquetas que no pertenece a su proyecto de compose, creado por una versión anterior de yoby, en marcha o detenido, `yoby open` sin `--recreate` MUST fallar con código 1 y `workspace.legacy_container`, sin modificar nada y sugiriendo `--recreate`. Con `--recreate`, SHALL eliminar ese contenedor y la referencia `vsc-…` de su imagen derivada; si otro contenedor usa esa imagen, SHALL conservarla y avisarlo en el resultado.

#### Scenario: Contenedor anterior sin --recreate
- **WHEN** `api-fix` tiene un contenedor creado por una versión anterior de yoby y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.legacy_container` y el mensaje sugiere `yoby open api-fix --recreate`
- **AND** el contenedor anterior sigue existiendo, sin cambios

#### Scenario: Contenedor anterior detenido
- **WHEN** `api-fix` tiene un contenedor detenido creado por una versión anterior de yoby y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.legacy_container`, y ese contenedor sigue detenido y sin cambios

#### Scenario: Reemplazar el contenedor anterior
- **WHEN** `api-fix` tiene un contenedor creado por una versión anterior de yoby, que usa una imagen derivada con la referencia `vsc-…-uid` que ningún otro contenedor usa, y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** el contenedor anterior y la referencia `vsc-…-uid` ya no existen
- **AND** el contenedor de `api-fix` pertenece al proyecto `yoby-<UID>-api-fix` y el contenido de `repositories/`, `inbox/`, `sandbox/` y `state/` no cambió

## MODIFIED Requirements

### Requirement: Contenedor existente
Si el contenedor del proyecto de compose del workspace ya está en marcha, `yoby open` SHALL usarlo sin recrearlo. Si existe pero está detenido, SHALL arrancarlo de nuevo, sin crear otro.

#### Scenario: Contenedor detenido
- **WHEN** el contenedor del proyecto de compose de `api-fix` existe detenido y el usuario ejecuta `yoby open api-fix`
- **THEN** ese mismo contenedor queda en marcha y no se crea otro

### Requirement: Abrir en la terminal actual
Con `--here`, `yoby open <ws>` SHALL hacer lo mismo que sin la opción, salvo abrir la ventana: al final SHALL conectar la terminal actual a la sesión, como `yoby attach`. No necesita kitty ni ghostty.

#### Scenario: Sin terminal gráfica
- **WHEN** ni kitty ni ghostty están instaladas y el usuario ejecuta `yoby open api-fix --here` en una terminal
- **THEN** el contenedor queda en marcha y la terminal actual se conecta a la sesión de `api-fix`

#### Scenario: Recrear y conectarse
- **WHEN** el contenedor de `api-fix` está en marcha y el usuario ejecuta `yoby open api-fix --here --recreate` en una terminal
- **THEN** la terminal actual se conecta a la sesión del contenedor nuevo, no a la del anterior

### Requirement: Configuración generada por yoby
`yoby open` SHALL generar en `.yoby/` del workspace la configuración del contenedor y usar solo esa. MUST NOT leer ni aplicar la configuración de devcontainer ni de compose que traiga un repositorio del workspace.

#### Scenario: Repositorio con su propio devcontainer
- **WHEN** el repositorio principal trae `.devcontainer/devcontainer.json` con otra imagen y un `postCreateCommand`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el contenedor usa la imagen de experiencia y ese `postCreateCommand` no se ejecuta

#### Scenario: Repositorio con su propio compose
- **WHEN** el repositorio principal trae un `compose.yaml` con un servicio `db`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el proyecto de compose del workspace no tiene el servicio `db` y no se crea ningún contenedor para él

### Requirement: Aviso de contenedor desactualizado
Si el contenedor del proyecto de compose del workspace se creó con otra imagen de experiencia o con una configuración distinta de la que generaría yoby, `yoby open` SHALL usarlo igual y avisar en su resultado que está desactualizado, sugiriendo `--recreate`. MUST NOT recrearlo por su cuenta.

#### Scenario: Imagen reconstruida
- **WHEN** el contenedor de `api-fix` está en marcha, el usuario cambia una fuente de la experiencia, la reconstruye con `experience/build.sh` y ejecuta `yoby open api-fix`
- **THEN** el contenedor es el mismo y el resultado incluye un aviso que sugiere `--recreate`

#### Scenario: UID distinto del de la imagen
- **WHEN** el UID del usuario del target no coincide con el del usuario de la imagen, nada cambió desde que se creó el contenedor de `api-fix`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el resultado no incluye ningún aviso de contenedor desactualizado

### Requirement: Conectarse a un workspace en marcha
`yoby attach <ws>` SHALL comprobar el catálogo, `local.toml`, que el workspace existe, que su target es la máquina actual, la terminal interactiva y Docker, y conectarse a la sesión, creándola si no existe. Si el contenedor del proyecto de compose del workspace no está en marcha y listo, MUST fallar con código 1 y `workspace.not_running`, sugerir `yoby open <ws>` y MUST NOT arrancarlo. Al desconectarse, termina con código 0.

#### Scenario: Contenedor detenido
- **WHEN** el contenedor de `api-fix` no está en marcha y el usuario ejecuta `yoby attach api-fix` en una terminal
- **THEN** el comando falla con código 1, `error.code` vale `workspace.not_running` y el mensaje sugiere `yoby open api-fix`

#### Scenario: Contenedor arrancando
- **WHEN** el contenedor de `api-fix` está en marcha pero todavía ajusta su usuario, y el usuario ejecuta `yoby attach api-fix` en una terminal
- **THEN** el comando falla con código 1, `error.code` vale `workspace.not_running` y no ejecuta nada en el contenedor

#### Scenario: Volver a la sesión
- **WHEN** el usuario dejó un proceso corriendo en la sesión de `api-fix`, cerró la ventana y ejecuta `yoby attach api-fix`
- **THEN** está otra vez en la misma sesión, con el proceso todavía corriendo

#### Scenario: Desconectarse
- **WHEN** el usuario está conectado con `yoby attach api-fix` y se desconecta de la sesión de zellij
- **THEN** `yoby attach` termina con código 0 y el contenedor y la sesión siguen en marcha

### Requirement: Resultado de la apertura
Al terminar bien sin `--here`, `yoby open` SHALL informar el workspace, el target, el identificador del contenedor, si se creó, se arrancó o ya estaba en marcha, los repositorios clonados en esa ejecución, la terminal usada y los avisos. Con `--json`, esos datos SHALL ir en el documento JSON del resultado.

#### Scenario: Resultado en JSON
- **WHEN** el usuario ejecuta `yoby open api-fix --json`
- **THEN** el JSON incluye el workspace, el target, el contenedor con su estado, los repositorios clonados, la terminal y los avisos
- **AND** no incluye ningún dato de instalación de runtime
