## MODIFIED Requirements

### Requirement: Estructura del workspace
`yoby workspace create` SHALL crear, con el usuario del target, la raíz de yoby, `user/mise/`, `user/profile/`, `user/agents/`, `user/identities/<perfil>/` y `user/ssh-agents/<perfil>/` con permisos `700` si no existen, y `workspaces/<id>/` con `.yoby/`, `repositories/`, `lanes/`, `inbox/`, `sandbox/`, `state/`, `mise/` y `services/`. Si la raíz ya existe y otros usuarios pueden acceder a ella (siguiendo un enlace simbólico, si lo es), MUST fallar sin modificar nada.

#### Scenario: Primera vez en la máquina
- **WHEN** la raíz de yoby no existe y el usuario crea un workspace
- **THEN** la raíz existe con permisos `700` y el workspace tiene sus ocho carpetas, incluida `lanes/`
- **AND** existen `user/mise/`, `user/profile/` y `user/agents/`

#### Scenario: Raíz accesible por otros
- **WHEN** la raíz de yoby existe con permisos `755`
- **THEN** el comando falla con código 1, indica la raíz y sus permisos, y no crea nada

### Requirement: Montajes del workspace
El contenedor SHALL montar `repositories/` en `/workspace/repositories`, `lanes/` en `/workspace/lanes`, `inbox/` en `/workspace/inbox`, `sandbox/` en `/workspace/sandbox`, `state/` en `/persistent/state`, `user/ssh-agents/<perfil>/` en `/run/yoby/agent`, con `SSH_AUTH_SOCK=/run/yoby/agent/agent.sock`, y los montajes de capas de mise y agentes. MUST NOT montar nada más (home del host, `~/.ssh`, socket de Docker, `.yoby/`, carpetas de otros workspaces e identidades de otros perfiles).

#### Scenario: Montajes exactos
- **WHEN** el contenedor de `api-fix` se crea con la configuración de L1
- **THEN** sus montajes son exactamente esos seis, los tres de las capas de mise y los dos de los agentes, y `SSH_AUTH_SOCK` vale `/run/yoby/agent/agent.sock`

### Requirement: Contenedor existente
Si el contenedor del proyecto de compose del workspace es del workspace y ya está en marcha, `yoby open` SHALL usarlo sin recrearlo. Si existe detenido, SHALL arrancarlo de nuevo, sin crear otro. Si no es del workspace, `yoby open` MUST fallar con `workspace.foreign_container` sin usarlo. Un contenedor con montajes anidados sigue «Contenedor con montajes anidados».

#### Scenario: Contenedor detenido
- **WHEN** el contenedor del proyecto de compose de `api-fix` existe detenido y el usuario ejecuta `yoby open api-fix`
- **THEN** ese mismo contenedor queda en marcha y no se crea otro

### Requirement: Aviso de contenedor desactualizado
Si el contenedor del proyecto de compose, ya comprobado como del workspace y sin montajes anidados, tiene otra imagen que la experiencia actual del workspace, comparadas por su identificador, o una configuración distinta de la que generaría yoby, sin contar cómo se escribe la referencia de la imagen, `yoby open` SHALL usarlo igual y avisar en su resultado que está desactualizado, sugiriendo `--recreate`. MUST NOT recrearlo por su cuenta.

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

## ADDED Requirements

### Requirement: Agente del perfil en solo lectura
El contenedor SHALL montar `/run/yoby/agent` en solo lectura. Desde el contenedor se SHALL poder usar el agente publicado ahí, y MUST NOT poder crear, reemplazar ni borrar nada en esa carpeta.

#### Scenario: Agente del perfil desde el contenedor
- **WHEN** hay un agente de prueba con una llave conocida publicado en `user/ssh-agents/<perfil>/` de `api-fix` y, dentro del contenedor, se listan sus llaves y se intenta crear o reemplazar un archivo en `/run/yoby/agent`
- **THEN** la lista muestra la huella de esa llave, y la escritura falla sin cambiar nada en `user/ssh-agents/<perfil>/`

### Requirement: Carpetas que el contenedor puede escribir
Ninguna carpeta que yoby monta en el contenedor del workspace MUST estar dentro de otra que el contenedor monta con escritura. Dentro de una carpeta que el contenedor monta con escritura, yoby MUST NOT crear, escribir, borrar ni enlazar nada siguiendo un enlace simbólico que el contenedor haya podido dejar ahí.

#### Scenario: Carpeta del perfil con enlaces plantados
- **WHEN** desde el contenedor se crea en `/persistent/identities/<perfil>/` un enlace simbólico llamado `agent` hacia una carpeta testigo del target que yoby no usa, y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** el contenedor nuevo no tiene la carpeta testigo montada
- **AND** los nombres, el contenido y los enlaces de la carpeta testigo no cambiaron

#### Scenario: Montajes generados
- **WHEN** yoby genera la configuración de compose de cualquier workspace
- **THEN** ninguna fuente de montaje está dentro de otra fuente montada con escritura

### Requirement: Contenedor con montajes anidados
Si el contenedor existente del workspace, en marcha o detenido, monta una carpeta dentro de otra que monta con escritura, `yoby open` y `yoby lane open` MUST fallar con código 1 y `workspace.unsafe_mounts`, sin arrancarlo ni usarlo y sin tocar sus carpetas, y sugerir `yoby open <ws> --recreate`. Con `--recreate`, `yoby open` SHALL reemplazarlo sin arrancarlo antes.

#### Scenario: Contenedor de una versión anterior
- **WHEN** el contenedor de `api-fix` se creó con `user/identities/<perfil>/agent/` montado en `/run/yoby/agent` y `user/identities/<perfil>/` montado con escritura, está detenido, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1 y `workspace.unsafe_mounts`, el contenedor sigue detenido y el mensaje sugiere `yoby open api-fix --recreate`

#### Scenario: Recrear un contenedor con montajes anidados
- **WHEN** el contenedor de `api-fix` tiene montajes anidados y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** hay un contenedor nuevo, sin montajes anidados, y el anterior nunca volvió a arrancar
