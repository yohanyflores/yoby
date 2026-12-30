# Spec Delta

## ADDED Requirements

### Requirement: Datos de los servicios en la revisión
La revisión de `yoby workspace delete` SHALL nombrar los servicios cuyos datos se borrarían, sin contarlos como trabajo en riesgo.

#### Scenario: Base con datos
- **WHEN** `postgres` de `api-fix` tiene datos, no hay trabajo en riesgo, y el usuario ejecuta `yoby workspace delete api-fix`
- **THEN** la revisión dice que se borrarían los datos de `postgres`, y pide confirmar con un sí o no

## MODIFIED Requirements

### Requirement: Apagar un workspace
`yoby workspace stop <ws>` SHALL detener el contenedor del workspace y los de sus servicios, también los encendidos a pedido, en su target, local o remoto, sin eliminarlos ni preguntar, y MUST NOT cambiar las carpetas del workspace, los datos de los servicios ni el catálogo. La salida SHALL avisar que se cerraron las sesiones y los procesos que tenía. `yoby open <ws>` lo vuelve a arrancar. Si Docker no detiene alguno, MUST fallar con código 1 y `workspace.stop_failed`.

#### Scenario: Apagar y volver a abrir
- **WHEN** el contenedor de `api-fix` está en marcha, el usuario creó `~/nota` dentro de él, y ejecuta `yoby workspace stop api-fix` y después `yoby open api-fix`
- **THEN** `stop` termina con código 0 y deja el contenedor detenido
- **AND** `open` arranca el mismo contenedor, donde `~/nota` existe

#### Scenario: Apagar en un target remoto
- **WHEN** el contenedor de `api-fix` está en marcha en el target remoto `server` y el usuario ejecuta `yoby workspace stop api-fix`
- **THEN** el comando termina con código 0 y el contenedor queda detenido en `server`

#### Scenario: Servicio a pedido encendido
- **WHEN** `api-fix` tiene encendidos `postgres` y `oracle`, que es a pedido, y el usuario ejecuta `yoby workspace stop api-fix`
- **THEN** quedan detenidos los tres contenedores, y los datos de los dos servicios siguen

### Requirement: Borrar un workspace
`yoby workspace delete <ws>`, una vez confirmado, SHALL eliminar el contenedor del workspace, los de sus servicios con sus datos, y su red, la carpeta `<raíz>/workspaces/<ws>/` con todo su contenido, y `workspaces/<ws>.toml`, con un commit local. MUST NOT tocar `user/`, los demás workspaces ni nada fuera de esa carpeta, aunque dentro haya enlaces simbólicos. El nombre SHALL ser siempre un argumento, sin tomarlo de `YOBY_WORKSPACE`.

#### Scenario: Borrar y volver a crear
- **WHEN** el usuario confirma el borrado de `api-fix` y después ejecuta `yoby workspace create api-fix --project api`
- **THEN** el borrado termina con código 0, no quedan su contenedor, su red, su carpeta ni su archivo del catálogo, y hay un commit que registra el borrado
- **AND** la creación termina con código 0

#### Scenario: Enlace hacia afuera
- **WHEN** `sandbox/` de `api-fix` tiene un enlace simbólico a una carpeta fuera del workspace y el usuario confirma el borrado
- **THEN** la carpeta enlazada conserva su contenido

#### Scenario: Carpetas de solo lectura
- **WHEN** `sandbox/` de `api-fix` tiene archivos dentro de una carpeta del usuario con permisos `0555` y el usuario confirma el borrado
- **THEN** el borrado termina con código 0 y la carpeta del workspace no existe

#### Scenario: Ya se borró desde otro host
- **WHEN** `api-fix` está en el catálogo de este host, en el target no quedan ni su contenedor ni su carpeta, y el usuario confirma el borrado
- **THEN** el comando termina con código 0 y `workspaces/api-fix.toml` no existe

#### Scenario: Workspace con una base
- **WHEN** `api-fix` tiene el servicio `postgres` con datos, `api-main`, del mismo proyecto, también, y el usuario confirma el borrado de `api-fix`
- **THEN** no quedan el contenedor ni los datos de `postgres` de `api-fix`, y los de `api-main` siguen

### Requirement: Apagar un workspace que no está en marcha
Si el contenedor del workspace ya está detenido o no existe, `yoby workspace stop` SHALL terminar con código 0, sin modificar nada salvo detener los servicios que sigan encendidos y cerrar sus ventanas en este host, e informar cuál de los dos casos encontró.

#### Scenario: Ya estaba apagado
- **WHEN** el contenedor de `api-fix` está detenido y el usuario ejecuta `yoby workspace stop api-fix`
- **THEN** el comando termina con código 0 e informa que ya estaba apagado

#### Scenario: Servicios que quedaron encendidos
- **WHEN** el contenedor de `api-fix` ya no existe, `postgres` sigue encendido, y el usuario ejecuta `yoby workspace stop api-fix`
- **THEN** `postgres` queda detenido, y el comando termina con código 0 y lo informa
