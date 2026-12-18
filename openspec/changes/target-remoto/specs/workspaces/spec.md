## ADDED Requirements

### Requirement: Abrir un workspace en un target remoto
Si el target del workspace es remoto, `yoby open <ws>` SHALL preparar el workspace, clonar lo que falte y levantar el contenedor en ese target, y abrir la ventana de terminal en la máquina actual, conectada a la sesión del workspace por SSH. Con `--here`, SHALL conectar la terminal actual de la misma forma.

#### Scenario: Abrir en un servidor
- **WHEN** `api-fix` está en el target remoto `server` y el usuario ejecuta `yoby open api-fix` en la laptop
- **THEN** el contenedor de `api-fix` está en marcha en `server` y en la laptop se abre una ventana conectada a su sesión

#### Scenario: Abrir en la terminal actual
- **WHEN** `api-fix` está en el target remoto `server` y el usuario ejecuta `yoby open api-fix --here` en una terminal de la laptop
- **THEN** la terminal actual queda conectada a la sesión de `api-fix` en `server`

#### Scenario: Ventana cerrada
- **WHEN** el usuario cierra la ventana conectada a `api-fix` en `server`
- **THEN** el contenedor y la sesión siguen en marcha en `server`

### Requirement: Conectarse a un workspace de un target remoto
Si el target del workspace es remoto, `yoby attach <ws>` SHALL conectar la terminal actual a la sesión del workspace por SSH, con una terminal interactiva en el target, y terminar con código 0 al desconectarse. Las comprobaciones de Docker y del contenedor listo SHALL hacerse en el target.

#### Scenario: Conectarse a un servidor
- **WHEN** el contenedor de `api-fix` está en marcha y listo en `server` y el usuario ejecuta `yoby attach api-fix` en una terminal de la laptop
- **THEN** la terminal queda conectada a la sesión de `api-fix`, y al desconectarse el comando termina con código 0

#### Scenario: Contenedor detenido en el servidor
- **WHEN** el contenedor de `api-fix` está detenido en `server` y el usuario ejecuta `yoby attach api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.not_running` y el contenedor sigue detenido

### Requirement: Origen local de un repositorio en un target remoto
Un repositorio cuyo origen es una ruta local o `file://` SHALL clonarse, en un target remoto, desde esa ruta en el target. Si hay que clonarlo, un origen local relativo MUST fallar con código 1 y `workspace.plan_failed` en un target remoto, y uno que en el target está dentro de `<raíz>/workspaces/`, también a través de enlaces, MUST fallar igual que en local, antes de ejecutar Git sobre él.

#### Scenario: Origen relativo en un servidor
- **WHEN** el proyecto declara un repositorio con origen `../api.git` y el usuario crea un workspace en el target remoto `server`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.plan_failed` y no se clonó nada

#### Scenario: Origen relativo de un repositorio ya clonado
- **WHEN** el proyecto de `api-fix` declara un repositorio con origen `../api.git`, `api-fix` está en el target remoto `server` y su repositorio ya existe
- **THEN** `yoby open api-fix` termina con código 0 sin clonar nada

#### Scenario: Origen que apunta a un workspace del servidor
- **WHEN** el proyecto declara un repositorio con origen `/srv/espejo/api`, que en `server` es un enlace hacia `<raíz>/workspaces/otro/repositories/api` y en la laptop no existe, y el usuario crea un workspace en `server`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.plan_failed` y en `server` no se ejecutó Git sobre ese repo

### Requirement: Creación remota interrumpida
Si la conexión con un target remoto se corta durante `yoby workspace create`, el comando MUST fallar con `target.ssh_failed`. El resultado SHALL depender de si el commit del catálogo terminó bien, no del momento del corte. Si no terminó bien, SHALL quedar como un fallo de la creación (ver «Sin workspaces a medio crear»). Si terminó bien, el workspace SHALL quedar registrado, el commit MUST NOT deshacerse y el mensaje SHALL sugerir `yoby open <ws>`.

#### Scenario: Corte durante el clonado
- **WHEN** la conexión con `server` se corta mientras se clona el segundo repositorio de `api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `target.ssh_failed`, no existe `workspaces/api-fix.toml` ni hay commit nuevo, y en `server` no existe `<raíz>/workspaces/api-fix/`

#### Scenario: Corte mientras se hace el commit
- **WHEN** la conexión con `server` se corta mientras la laptop hace el commit de `workspaces/api-fix.toml`, y el commit termina
- **THEN** el comando falla con código 1, `error.code` vale `target.ssh_failed`, el commit sigue en el catálogo y el mensaje sugiere `yoby open api-fix`
- **AND** `yoby open api-fix` deja el workspace con su estructura y sus repositorios

#### Scenario: Acuse de la confirmación perdido
- **WHEN** `server` confirma la creación de `api-fix` y la conexión se corta antes de que el acuse llegue a la laptop
- **THEN** el comando falla con código 1 y `error.code` vale `target.ssh_failed`, el commit sigue en el catálogo, y `yoby open api-fix` termina con código 0

### Requirement: Limpieza remota sin conexión
Si `workspace create` falla, la conexión con el target remoto está cortada y la limpieza del target no se pudo confirmar, el mensaje SHALL decirlo, indicar si el workspace quedó registrado y nombrar el registro del target. Si la limpieza falla en el target y no hay canal para informarlo, el registro SHALL contener la causa, la ruta que pudo quedar a medias y las dos recuperaciones: si quedó registrado, `yoby open <ws>`; si no, apartar esa carpeta y repetir la orden original.

#### Scenario: Limpieza que falla después de un corte
- **WHEN** la conexión con `server` se corta durante el clonado de `api-fix` y en `server` la limpieza no puede borrar `<raíz>/workspaces/api-fix/`
- **THEN** el comando falla con código 1 y `error.code` vale `target.ssh_failed`
- **AND** el mensaje indica que `api-fix` no quedó registrado y nombra el registro, que contiene la causa, la ruta `<raíz>/workspaces/api-fix/` y las dos recuperaciones
- **AND** después de apartar esa carpeta, `yoby workspace create api-fix --project api --target server` termina con código 0 y la carpeta apartada conserva su contenido

#### Scenario: Limpieza que falla después del commit
- **WHEN** la conexión con `server` se corta después del commit de `workspaces/api-fix.toml` y antes de confirmar, y en `server` la limpieza no puede borrar `<raíz>/workspaces/api-fix/`
- **THEN** el comando falla con código 1, `error.code` vale `target.ssh_failed` y el mensaje indica que `api-fix` quedó registrado y sugiere `yoby open api-fix`
- **AND** `yoby open api-fix` termina con código 0

## MODIFIED Requirements

### Requirement: Sin workspaces a medio crear
Si `yoby workspace create` falla en cualquier paso, SHALL eliminar lo que creó del workspace (`<raíz>/workspaces/<id>/`, clones parciales y `workspaces/<id>.toml`), sin commit, y MUST NOT eliminar nada previo. La raíz, su formato y `user/` SHALL quedar, aunque los haya creado, si su preparación terminó. Si la limpieza falla, SHALL fallar con código 1 e informar la causa y la ruta a medias. Excepciones remotas: «Creación remota interrumpida» y «Limpieza remota sin conexión».

#### Scenario: Falla el segundo clonado
- **WHEN** el primer repositorio se clona bien y el segundo falla
- **THEN** no existe `<raíz>/workspaces/<id>/` ni `workspaces/<id>.toml`, y no hay commit nuevo
- **AND** la raíz de yoby y `user/` siguen existiendo si ya existían antes del comando

#### Scenario: Falla en una raíz nueva
- **WHEN** la raíz de yoby del target no existe y el clonado del primer repositorio falla
- **THEN** no existe `<raíz>/workspaces/<id>/` ni `workspaces/<id>.toml`, y no hay commit nuevo
- **AND** la raíz existe con su declaración de formato y las carpetas de `user/`

### Requirement: Comprobaciones antes de abrir
`yoby open` MUST comprobar, antes de modificar nada y en este orden: catálogo y `local.toml` válidos, que el workspace existe, que su target no es inalcanzable, la terminal (la gráfica, o una terminal interactiva con `--here`), los permisos de la raíz, el largo de la ruta del socket del agente, las llaves del perfil si faltan repositorios, que Docker responde y que la imagen de experiencia está presente o se pudo descargar. Sin Docker, MUST fallar con código 1 y `docker.unavailable`.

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

### Requirement: Conectarse a un workspace en marcha
`yoby attach <ws>` SHALL comprobar el catálogo, `local.toml`, el workspace, su target, la terminal interactiva y Docker. Sin `--lane`, SHALL conectar a la sesión principal, creándola si falta. Con `--lane`, SHALL conectar solo a la sesión viva de la lane. Si el contenedor del proyecto de Compose no está listo, MUST fallar con código 1 y `workspace.not_running`, sugerir `yoby open <ws>` o `yoby lane open <ws> <nombre>` y MUST NOT arrancarlo. Al desconectarse, termina con código 0.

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

#### Scenario: Conectarse a una lane con el contenedor detenido
- **WHEN** el contenedor de `api-fix` está detenido y el usuario ejecuta `yoby attach api-fix --lane fix-login`
- **THEN** falla con código 1 y `workspace.not_running`, sugiere `yoby lane open api-fix fix-login` y deja el contenedor detenido
