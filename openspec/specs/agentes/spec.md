# agentes Specification

## Purpose

Define cómo yoby instala, actualiza y expone los agentes de código en los workspaces: con su instalador oficial, en una carpeta compartida del target, sin que se actualicen solos y con la sesión de cada agente guardada por perfil de identidad (ADR-0015).

## Requirements

### Requirement: Agentes incorporados
yoby SHALL traer definidos los agentes `claude` (Claude Code), `codex` (Codex CLI), `agy` (Antigravity CLI), `opencode` (OpenCode) y `pi` (Pi). `yoby agent list` SHALL listar cada agente definido, de yoby o del catálogo, con su origen y la versión instalada en el target de la operación, o que no está instalado, sin ejecutar Docker. Necesita el catálogo y `local.toml` válidos y, sin `--target`, la máquina actual declarada (`target.not_declared`).

#### Scenario: Lista inicial
- **WHEN** ningún agente está instalado y el usuario ejecuta `yoby agent list --json`
- **THEN** el resultado incluye `claude`, `codex`, `agy`, `opencode` y `pi`, cada uno con origen `yoby` y sin versión instalada

### Requirement: Instalar agentes
`yoby agent install <agente>...` SHALL instalar cada agente con su instalador oficial, en su última versión, dentro de `user/agents/` del target de la operación. Un agente ya instalado MUST NOT cambiar: el resultado lo informa y sugiere `yoby agent upgrade`.

#### Scenario: Instalar Claude Code
- **WHEN** el usuario ejecuta `yoby agent install claude --json`
- **THEN** el comando termina con código 0, el resultado informa `claude` como instalado con su versión, y `yoby agent list` muestra esa versión

#### Scenario: Agente ya instalado
- **WHEN** `claude` está instalado y el usuario ejecuta `yoby agent install claude`
- **THEN** el comando termina con código 0 sin ejecutar Docker, la instalación no cambia y el resultado sugiere `yoby agent upgrade claude`

### Requirement: Instalación aislada del host
El instalador oficial de un agente SHALL ejecutarse en un contenedor efímero de la imagen de experiencia, con el UID del usuario del target, cualquiera sea, y con escritura solo en la carpeta de su versión nueva. MUST NOT modificar los envoltorios, el runtime ni las versiones de otros agentes, ni nada del target fuera de esa carpeta.

#### Scenario: Home del host intacto
- **WHEN** el usuario ejecuta `yoby agent install codex`
- **THEN** en el target no cambió ningún archivo del home del usuario fuera de la raíz de yoby, y no se creó ningún contenedor que siga existiendo

#### Scenario: Instalador que intenta salir de su carpeta
- **WHEN** el catálogo define `intruso`, cuyo `install` intenta escribir en la carpeta de los envoltorios, `claude` está instalado, y el usuario ejecuta `yoby agent install intruso`
- **THEN** el envoltorio de `claude` y su instalación no cambiaron

### Requirement: Actualizar agentes
`yoby agent upgrade` SHALL actualizar todos los agentes instalados a su última versión oficial; con nombres de agentes, solo esos. MUST NOT aceptar una versión.

#### Scenario: Actualizar todos
- **WHEN** `claude` y `codex` están instalados y el usuario ejecuta `yoby agent upgrade --json`
- **THEN** el resultado informa, para cada uno, la versión anterior y la nueva, o que ya estaba en la última

#### Scenario: Nada instalado
- **WHEN** no hay ningún agente instalado y el usuario ejecuta `yoby agent upgrade`
- **THEN** el comando termina con código 0, no ejecuta Docker e informa que no hay agentes que actualizar

#### Scenario: Actualizar uno solo
- **WHEN** `claude` y `codex` están instalados y el usuario ejecuta `yoby agent upgrade claude`
- **THEN** solo se actualiza `claude` y la instalación de `codex` no cambia

### Requirement: Actualizar sin cortar sesiones
Una actualización SHALL instalar la versión nueva junto a la que está en uso y MUST NOT borrar la versión anterior inmediata, para que un agente que ya corre en un workspace siga funcionando hasta que termine.

#### Scenario: Agente corriendo durante la actualización
- **WHEN** `claude` corre en un workspace y el usuario ejecuta `yoby agent upgrade claude`
- **THEN** la sesión en curso sigue funcionando, y un panel nuevo abre la versión nueva

### Requirement: Instalación fallida
Si el instalador oficial de un agente falla, el comando MUST fallar con código 1 y `agent.install_failed`, con el diagnóstico del instalador, y la versión que estaba en uso MUST seguir intacta. Los demás agentes pedidos en el mismo comando SHALL procesarse igual.

#### Scenario: Sin red al actualizar
- **WHEN** `claude` está instalado, no hay acceso a la red y el usuario ejecuta `yoby agent upgrade claude`
- **THEN** el comando falla con código 1, `error.code` vale `agent.install_failed`, y `claude` sigue funcionando en los workspaces con la versión anterior

### Requirement: Comprobaciones antes de instalar agentes
`yoby agent install` y `yoby agent upgrade` MUST comprobar, antes de modificar nada y en este orden: catálogo y `local.toml` válidos, el target (`--target` o la máquina actual declarada, `target.not_declared`), que cada agente pedido está definido (`agent.not_found`) y, en `upgrade`, instalado (`agent.not_installed`), y los permisos de la raíz.

#### Scenario: Agente desconocido
- **WHEN** el usuario ejecuta `yoby agent install nada`
- **THEN** el comando falla con código 1, `error.code` vale `agent.not_found`, no se ejecuta Docker y no se instala nada

### Requirement: Docker solo cuando hace falta
Después de esas comprobaciones, y solo si queda algún agente por instalar o actualizar, `yoby agent install` y `yoby agent upgrade` MUST comprobar que Docker responde (`docker.unavailable`) y que la imagen de experiencia está presente o se pudo descargar, y que es compatible.

#### Scenario: Sin Docker
- **WHEN** `docker` no está en el `PATH`, `claude` no está instalado y el usuario ejecuta `yoby agent install claude`
- **THEN** el comando falla con código 1, `error.code` vale `docker.unavailable` y no se crea ninguna carpeta

#### Scenario: Todo ya instalado
- **WHEN** `docker` no está en el `PATH`, `claude` está instalado y el usuario ejecuta `yoby agent install claude`
- **THEN** el comando termina con código 0 y sugiere `yoby agent upgrade claude`

### Requirement: Carpeta de los agentes
`yoby agent install` SHALL crear, si no existen, la raíz de yoby y `user/agents/` con permisos `700`, y MUST fallar sin modificar nada si la raíz es accesible por otros usuarios, igual que `yoby workspace create`.

#### Scenario: Primera instalación en la máquina
- **WHEN** la raíz de yoby no existe y el usuario ejecuta `yoby agent install claude`
- **THEN** la raíz y `user/agents/` existen con permisos `700`

### Requirement: Agentes en el workspace
Los agentes instalados SHALL estar en el `PATH` de la shell del workspace, también los instalados después de crear el contenedor, sin recrearlo. Su carpeta de instalación MUST estar en solo lectura dentro del contenedor.

#### Scenario: Agente instalado con el contenedor en marcha
- **WHEN** el contenedor de `api-fix` está en marcha, el usuario ejecuta `yoby agent install pi` y abre un panel nuevo
- **THEN** `pi --version` termina con código 0 en ese panel y el identificador del contenedor no cambió

#### Scenario: Instalación en solo lectura
- **WHEN** dentro del workspace se intenta escribir en la carpeta de instalación de los agentes
- **THEN** la escritura falla

### Requirement: Sin actualizaciones desde el workspace
Dentro del workspace, ningún agente incorporado MUST actualizarse por su cuenta ni con su propio comando de actualización: su versión solo cambia con `yoby agent upgrade`.

#### Scenario: Comando de actualización del agente
- **WHEN** dentro del workspace el usuario ejecuta `claude update`
- **THEN** la versión de `claude` instalada no cambia

### Requirement: Sesión por perfil de identidad
Cada agente SHALL guardar su sesión y su configuración en `user/identities/<perfil>/<agente>/`, según el perfil de identidad del workspace. La sesión MUST sobrevivir a recrear el contenedor, y dos workspaces con perfiles distintos MUST NOT compartirla.

#### Scenario: Sesión tras recrear
- **WHEN** el usuario inició sesión en `agy` dentro de `api-fix` y ejecuta `yoby open api-fix --recreate`
- **THEN** en el contenedor nuevo `agy usage` muestra la cuota de la cuenta sin pedir un nuevo inicio de sesión

#### Scenario: Perfiles distintos
- **WHEN** `api-fix` usa el perfil `cliente` y `web-fix` usa el perfil `personal`, y el usuario inició sesión en `codex` solo dentro de `api-fix`
- **THEN** dentro de `web-fix`, `codex login status` informa que no hay sesión

### Requirement: Runtime de los agentes
Un agente que necesita Node.js SHALL usar el Node que yoby instala junto a los agentes, independiente del que fijen las capas de mise del proyecto o del perfil.

#### Scenario: Proyecto con otro Node
- **WHEN** `pi` está instalado, el proyecto fija `node = "18"` y el usuario ejecuta `pi --version` en el repositorio principal
- **THEN** el comando termina con código 0

### Requirement: Agentes propios
Un agente definido en el catálogo SHALL instalarse, actualizarse, listarse y exponerse en el workspace igual que los incorporados, con origen `catálogo`.

#### Scenario: Agente del catálogo
- **WHEN** el catálogo define el agente `mi-agente` y el usuario ejecuta `yoby agent install mi-agente`
- **THEN** el comando termina con código 0 y `yoby agent list` muestra `mi-agente` con origen `catálogo` y su versión

### Requirement: Resultado de los comandos de agentes
`yoby agent install` y `yoby agent upgrade` SHALL informar, por cada agente, su identificador, su versión y si quedó `installed`, `updated`, `unchanged` o `failed`; con `--json`, en la forma estructurada de la interfaz de comandos.

#### Scenario: Resultado mixto
- **WHEN** el catálogo define `roto`, cuyo instalador falla, y el usuario ejecuta `yoby agent install claude roto --json`
- **THEN** el comando falla con código 1 y `error.code` `agent.install_failed`, y el resultado informa `claude` como `installed` y `roto` como `failed`

### Requirement: Target de los comandos de agentes
`yoby agent list`, `install` y `upgrade` SHALL operar sobre el target que indica `--target <id>`, la máquina actual o uno remoto, y sin la opción, sobre la máquina actual. Un target que no existe en el catálogo MUST fallar con código 1 y `target.not_found` sin modificar nada; uno inalcanzable, con `target.unreachable`.

#### Scenario: Instalar en un servidor
- **WHEN** `server` es un target remoto y el usuario ejecuta `yoby agent install claude --target server`
- **THEN** `claude` queda instalado en `user/agents/` de la raíz de `server` y la instalación de la máquina actual no cambió

#### Scenario: Listar los agentes de un servidor
- **WHEN** `claude` está instalado en `server` y no en la máquina actual, y el usuario ejecuta `yoby agent list --target server --json`
- **THEN** el resultado muestra la versión de `claude` instalada en `server`

#### Scenario: Target desconocido
- **WHEN** no existe `targets/nada.toml` y el usuario ejecuta `yoby agent install claude --target nada`
- **THEN** el comando falla con código 1, `error.code` vale `target.not_found` y no se instala nada
