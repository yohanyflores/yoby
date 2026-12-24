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

### Requirement: Guardar la cuenta de un agente
`yoby agent account save <agente> <cuenta> --workspace <ws>` SHALL guardar con ese nombre la sesión que el agente tiene abierta en el perfil y el target del workspace. Si esa cuenta ya estaba guardada, SHALL actualizarla y, si el nombre es otro, renombrarla. MUST NOT modificar la sesión del agente ni reemplazar otra cuenta, aunque esté dañada.

#### Scenario: Primera cuenta
- **WHEN** el usuario inició sesión en `claude` dentro de `api-fix` y ejecuta `yoby agent account save claude personal --workspace api-fix`
- **THEN** el comando termina con código 0, `yoby agent account list --workspace api-fix` muestra `personal` como activa y `claude` sigue con la misma sesión

#### Scenario: Sin sesión
- **WHEN** `codex` no tiene sesión en el perfil de `api-fix` y el usuario ejecuta `yoby agent account save codex personal --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_no_session`, y no guarda nada

#### Scenario: Nombre de otra cuenta
- **WHEN** `personal` guarda una cuenta, el agente tiene abierta otra y el usuario ejecuta `yoby agent account save claude personal --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_exists`, y lo guardado en `personal` no cambia

#### Scenario: Nombre de una cuenta dañada
- **WHEN** lo guardado de `trabajo` es ilegible y el usuario ejecuta `yoby agent account save claude trabajo --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_invalid`, el mensaje dice qué archivo es, y ese archivo no cambia

#### Scenario: Corregir un nombre
- **WHEN** la cuenta en uso está guardada como `personl` y el usuario ejecuta `yoby agent account save claude personal --workspace api-fix`
- **THEN** la cuenta queda guardada solo como `personal` y `claude` sigue con la misma sesión

#### Scenario: Mismo correo en dos organizaciones
- **WHEN** `personal` está guardada y el usuario inicia sesión en `claude` con el mismo correo en otra organización y ejecuta `yoby agent account save claude trabajo --workspace api-fix`
- **THEN** quedan guardadas las dos cuentas

### Requirement: Cambiar de cuenta
`yoby agent account use <agente> <cuenta> --workspace <ws>` SHALL dejar activa esa cuenta en el perfil y el target del workspace, sin cerrar la sesión de la anterior en el proveedor. MUST conservar las conversaciones y la configuración del agente, y los datos que no son de la cuenta aunque estén en el mismo archivo.

#### Scenario: Seguir la conversación con otra cuenta
- **WHEN** `personal` y `trabajo` están guardadas, `personal` está activa, `codex` está cerrado, el usuario ejecuta `yoby agent account use codex trabajo --workspace api-fix` y después retoma por su ID, con `codex resume <ID>`, una conversación empezada con `personal`
- **THEN** la conversación sigue donde estaba y usa la cuenta `trabajo`

#### Scenario: Volver sin iniciar sesión
- **WHEN** después el usuario ejecuta `yoby agent account use codex personal --workspace api-fix`
- **THEN** `codex` usa `personal` sin pedir un inicio de sesión

#### Scenario: Otros secretos del agente
- **WHEN** el archivo donde `claude` guarda su credencial tiene además datos que no son de la cuenta, y el usuario cambia de cuenta
- **THEN** esos datos quedan iguales

#### Scenario: Cuenta ya activa
- **WHEN** `trabajo` está activa y el usuario ejecuta `yoby agent account use claude trabajo --workspace api-fix`
- **THEN** el comando termina con código 0, informa `unchanged`, el agente sigue con la misma sesión y lo guardado de `trabajo` queda al día

#### Scenario: Cuenta inexistente
- **WHEN** no hay ninguna cuenta `otra` y el usuario ejecuta `yoby agent account use claude otra --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_not_found`, y la sesión no cambia

#### Scenario: Agente sin sesión
- **WHEN** `personal` está guardada, `claude` no tiene sesión y el usuario ejecuta `yoby agent account use claude personal --workspace api-fix`
- **THEN** `claude` usa `personal` sin pedir un inicio de sesión

#### Scenario: Cuenta guardada dañada
- **WHEN** lo guardado de `trabajo` está incompleto o es ilegible y el usuario ejecuta `yoby agent account use claude trabajo --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_invalid`, y ni la sesión ni las otras cuentas cambian

### Requirement: No perder la cuenta en uso
Antes de cambiar, `use` SHALL actualizar lo guardado de la cuenta en uso con su sesión actual, porque el agente la renueva. La cuenta en uso MUST reconocerse por la identidad que trae la credencial, no por el último nombre usado. Si no está guardada, o su credencial está incompleta, MUST fallar sin cambiar nada.

#### Scenario: Sesión renovada
- **WHEN** `claude` renovó la credencial de `personal` después de guardarla, y el usuario cambia a `trabajo` y vuelve a `personal`
- **THEN** la credencial activa es la renovada

#### Scenario: Sesión iniciada a mano
- **WHEN** `personal` estaba activa, el usuario inició sesión dentro del agente con una cuenta sin guardar y ejecuta `yoby agent account use claude trabajo --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_unsaved`, sugiere `save`, y ni la sesión ni lo guardado en `personal` cambian

#### Scenario: Credencial incompleta
- **WHEN** la credencial en uso conserva la identidad de `personal` pero le falta un token, y el usuario ejecuta `yoby agent account use claude trabajo --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_invalid`, y lo guardado en `personal` no cambia

#### Scenario: Cambio cortado
- **WHEN** el cambio de `personal` a `trabajo` se corta en cualquier punto y el usuario repite el comando
- **THEN** `trabajo` queda activa y `personal` sigue guardada

### Requirement: Agregar otra cuenta
`yoby agent account use <agente> <cuenta> --new --workspace <ws>` SHALL actualizar lo guardado de la cuenta en uso, dejar al agente sin sesión, esperar a que el usuario inicie otra dentro de él y guardarla con ese nombre. Interrumpir la espera MUST NOT perder ninguna sesión. Sin terminal o con `--json`, SHALL terminar sin esperar e indicar que falta `save`.

#### Scenario: Cuenta nueva
- **WHEN** `personal` está activa, el usuario ejecuta `yoby agent account use claude trabajo --new --workspace api-fix` e inicia sesión en `claude` con otra cuenta
- **THEN** el comando termina con código 0, las dos cuentas quedan guardadas con `trabajo` activa, y `use` pasa de una a otra sin pedir un inicio de sesión

#### Scenario: Espera interrumpida
- **WHEN** el usuario interrumpe la espera antes de iniciar sesión y ejecuta `yoby agent account use claude personal --workspace api-fix`
- **THEN** `claude` vuelve a usar `personal` sin pedir un inicio de sesión, y no existe ninguna cuenta `trabajo`

#### Scenario: Sesión iniciada después de interrumpir
- **WHEN** el usuario interrumpe la espera, inicia sesión en `claude` y ejecuta `yoby agent account save claude trabajo --workspace api-fix`
- **THEN** la cuenta queda guardada como `trabajo`

#### Scenario: Sin terminal
- **WHEN** `personal` está activa y el usuario ejecuta `yoby agent account use claude trabajo --new --workspace api-fix --json`
- **THEN** el comando termina con código 0 sin esperar, informa `signed_out` e indica que falta iniciar sesión y ejecutar `save`

#### Scenario: Misma cuenta otra vez
- **WHEN** durante la espera el usuario inicia sesión con la cuenta ya guardada como `personal`
- **THEN** el comando falla con código 1 y `agent.account_exists`, el mensaje nombra `personal`, y `claude` conserva la sesión

#### Scenario: Nombre en uso
- **WHEN** `trabajo` ya existe y el usuario ejecuta `yoby agent account use claude trabajo --new --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_exists`, y la sesión no cambia

#### Scenario: Cuenta en uso sin guardar
- **WHEN** la sesión de `claude` no está guardada y el usuario ejecuta `yoby agent account use claude trabajo --new --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_unsaved`, y la sesión no cambia

### Requirement: Listar cuentas
`yoby agent account list --workspace <ws>` SHALL mostrar, por agente, las cuentas guardadas, cuál está activa, cuáles están dañadas y si la sesión abierta no está guardada, sin modificar nada. SHALL nombrar también los otros workspaces del catálogo con el mismo perfil y target, a los que un cambio de cuenta también llega; con `--json`, en `shared_with`.

#### Scenario: Listado
- **WHEN** `personal` está activa, `trabajo` está guardada y el usuario ejecuta `yoby agent account list --workspace api-fix --json`
- **THEN** el resultado incluye las dos cuentas de `claude` y solo `personal` figura como activa

#### Scenario: Sesión sin guardar
- **WHEN** el usuario inició sesión en `claude` con una cuenta que no guardó y ejecuta `yoby agent account list --workspace api-fix`
- **THEN** la salida dice que la sesión de `claude` no está guardada, y ninguna cuenta figura como activa

#### Scenario: Workspaces que comparten las cuentas
- **WHEN** `api-fix`, `docs` y `web` usan el perfil `cliente` en el mismo target, y el usuario ejecuta `yoby agent account list --workspace api-fix`
- **THEN** la salida dice que un cambio de cuenta vale también en `docs` y `web`, y con `--json` están en `shared_with`

#### Scenario: Nadie más
- **WHEN** ningún otro workspace usa el mismo perfil en ese target
- **THEN** la salida no nombra otros workspaces, y con `--json` `shared_with` es una lista vacía

### Requirement: Privacidad de las cuentas guardadas
Las cuentas guardadas MUST quedar en el target, con acceso solo para el usuario y en una ruta que ningún contenedor de yoby monta. Ninguna salida, error ni resultado de yoby MUST contener una credencial, y las de un target remoto MUST NOT llegar al host.

#### Scenario: Cuenta inactiva
- **WHEN** `trabajo` está guardada y no está activa, también si un cambio de cuenta se cortó antes de activarla
- **THEN** ningún archivo visible dentro del contenedor de `api-fix` contiene su credencial

#### Scenario: Error con una credencial ilegible
- **WHEN** el archivo de la credencial de `claude` está dañado y el usuario ejecuta `yoby agent account use claude trabajo --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_invalid`, sin mostrar el contenido ni cambiar nada

#### Scenario: Datos escritos por el contenedor
- **WHEN** el archivo de la credencial tiene un token en un campo de identidad y el usuario ejecuta cualquier comando de cuentas sobre un target remoto
- **THEN** el token no aparece en la salida, en `--json`, en los errores ni en los mensajes que recibe el host

### Requirement: Alcance del cambio de cuenta
El cambio SHALL valer para todos los workspaces del mismo perfil en ese target, y MUST NOT afectar a otros perfiles ni targets. `use` SHALL avisar si un agente abierto toma la cuenta nueva solo o hay que salir y retomar la conversación. Cuando cambia o quita la sesión, `use` SHALL nombrar los otros workspaces del catálogo con el mismo perfil y target, sin pedir confirmación.

#### Scenario: Claude abierto
- **WHEN** `claude` está abierto con `personal` y el usuario ejecuta `yoby agent account use claude trabajo --workspace api-fix`
- **THEN** el siguiente mensaje de esa sesión usa `trabajo` o pide confirmación para hacerlo, sin reiniciar `claude`

#### Scenario: Aviso con Codex
- **WHEN** el usuario ejecuta `yoby agent account use codex trabajo --workspace api-fix`
- **THEN** la salida dice que un `codex` abierto sigue con la cuenta anterior y sugiere retomar la conversación por su ID, con `codex resume <ID>`

#### Scenario: Otro perfil
- **WHEN** `api-fix` usa el perfil `cliente`, `web-fix` usa `personal` en el mismo target y el usuario cambia la cuenta de `claude` con `--workspace api-fix`
- **THEN** la sesión de `claude` en `web-fix` no cambia

#### Scenario: Mismo perfil
- **WHEN** `api-fix` y `otra-api` usan el perfil `cliente` en el mismo target y el usuario cambia la cuenta de `codex` con `--workspace api-fix`
- **THEN** `codex` usa la cuenta nueva también en `otra-api`

#### Scenario: Otros workspaces que cambian
- **WHEN** `api-fix`, `docs` y `web` usan el perfil `cliente` en el mismo target y el usuario cambia de cuenta con `yoby agent account use claude trabajo --workspace api-fix`
- **THEN** la salida nombra `docs` y `web` como workspaces que también cambiaron, y con `--json` están en `also_affected`

#### Scenario: Otros workspaces sin sesión
- **WHEN** `api-fix` y `web` usan el perfil `cliente` en el mismo target y el usuario ejecuta `yoby agent account use claude nueva --new --workspace api-fix` con una sesión iniciada
- **THEN** antes de esperar el inicio de sesión, la salida dice que `web` también quedó sin sesión, y al guardar la cuenta nueva dice que también cambió

#### Scenario: Nada que avisar
- **WHEN** ningún otro workspace usa el mismo perfil en ese target, o el comando no cambia la sesión en uso
- **THEN** la salida no nombra otros workspaces, y con `--json` no hay `also_affected`

### Requirement: Agentes con cuentas
Las cuentas SHALL funcionar con `claude` y `codex`, cuando la sesión es de una cuenta del proveedor. Con otro agente u otro tipo de sesión, los comandos MUST fallar con código 1 y `agent.account_unsupported` sin modificar nada.

#### Scenario: Agente sin cuentas
- **WHEN** el usuario ejecuta `yoby agent account save opencode personal --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_unsupported`, y el mensaje nombra `claude` y `codex`

#### Scenario: Clave de API
- **WHEN** `codex` usa una clave de API y el usuario ejecuta `yoby agent account save codex api --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_unsupported`, y no guarda nada
