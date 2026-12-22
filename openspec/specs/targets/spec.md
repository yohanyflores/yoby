# targets Specification

## Purpose

Define qué es un target (una máquina concreta, registrada en el catálogo) y cómo decide yoby, en cada máquina, si un target es la máquina actual o una máquina a la que se llega por SSH.

## Requirements

### Requirement: La máquina actual
Un target SHALL ser la máquina actual si y solo si su identificador coincide con el `this_target` de `local.toml`. Yoby SHALL operar sobre la máquina actual directamente, sin SSH, aunque el target declare `ssh`.

#### Scenario: Target que es esta máquina
- **WHEN** `local.toml` declara `this_target = "laptop"` y `targets/laptop.toml` declara `ssh = "laptop"`
- **THEN** yoby opera sobre `laptop` sin usar SSH

#### Scenario: El mismo catálogo en otra máquina
- **WHEN** el catálogo de la laptop se clona en otra máquina cuyo `local.toml` declara `this_target = "desktop"`
- **THEN** en esa máquina, `laptop` no es la máquina actual

### Requirement: Target inalcanzable
Un target que no es la máquina actual y no declara `ssh` MUST considerarse inalcanzable: un comando que deba operar sobre él, salvo `yoby workspace list`, SHALL fallar con código 1 y el código de error `target.unreachable`, sin modificar nada. El mensaje SHALL explicar que es otra máquina sin alias SSH y, si `local.toml` no declara `this_target`, sugerir declararlo.

#### Scenario: Otra máquina sin alias
- **WHEN** `local.toml` declara `this_target = "desktop"`, `laptop` no declara `ssh`, y el usuario crea un workspace en `laptop`
- **THEN** el comando falla con código 1, `error.code` vale `target.unreachable` y el mensaje indica que `laptop` es otra máquina sin alias SSH

#### Scenario: Máquina actual sin declarar
- **WHEN** `local.toml` no declara `this_target`, `laptop` no declara `ssh`, y el usuario crea un workspace en `laptop`
- **THEN** el comando falla con código 1 y el mensaje sugiere declarar `this_target = "laptop"` en `local.toml` si esta máquina es `laptop`

### Requirement: Dependencias del target
Para crear y operar los contenedores de un target, yoby SHALL necesitar en él solo Docker con su plugin de compose, y git; en un target remoto, además, un servidor SSH. MUST NOT descargar ni instalar en el target ningún runtime ni herramienta de terceros para levantar contenedores. La única herramienta propia que puede llevar al target es la copia de su binario (ver «Binario de yoby en el target remoto»).

#### Scenario: Primera apertura en la máquina
- **WHEN** la máquina actual tiene Docker con el plugin de compose y git, no tiene Node, y el usuario ejecuta por primera vez `yoby open api-fix`
- **THEN** el contenedor de `api-fix` queda en marcha y yoby no descargó nada
- **AND** no existe `<raíz>/user/runtime/`

#### Scenario: Primera apertura en un target remoto
- **WHEN** `server` tiene SSH, Docker con el plugin de compose y git, no tiene Node ni yoby, y el usuario ejecuta por primera vez `yoby open api-fix` sobre un workspace de `server`
- **THEN** el contenedor de `api-fix` queda en marcha en `server`
- **AND** lo único que yoby llevó a `server`, además de la imagen de experiencia, es la copia de su binario

### Requirement: Target remoto
Un target que no es la máquina actual y declara `ssh` SHALL ser remoto. Yoby SHALL operar sobre él por SSH, con el alias declarado y la configuración SSH del usuario, y cada comando soportado SHALL dar el mismo resultado y los mismos códigos de error que sobre la máquina actual.

#### Scenario: Workspace en un target remoto
- **WHEN** `server` declara `ssh = "server"`, no es la máquina actual, y el usuario crea un workspace en `server`
- **THEN** el comando termina con código 0, el workspace existe en el catálogo y su estructura y sus repositorios están en la raíz de yoby de `server`
- **AND** en la máquina actual no se creó ninguna carpeta de workspace

#### Scenario: Raíz relativa al home del target
- **WHEN** `server` declara `root = "~/yoby"` y el usuario del alias tiene como home `/home/ana` en `server`
- **THEN** yoby usa `/home/ana/yoby` en `server` como raíz, aunque el home en la máquina actual sea otro

#### Scenario: Target remoto sin máquina actual declarada
- **WHEN** `local.toml` no declara `this_target` y el usuario crea un workspace con `--target server`, un target remoto
- **THEN** el comando termina con código 0 y el workspace queda en `server`

### Requirement: Target remoto inaccesible
Si yoby no puede conectarse por SSH a un target remoto durante las comprobaciones, el comando, salvo `yoby workspace list`, MUST fallar con código 1 y `target.ssh_failed`, indicando el alias y el diagnóstico de SSH, sin modificar nada. Si la conexión se corta después, también MUST fallar con `target.ssh_failed`, aunque el corte provoque otro error, y el target SHALL quedar como queda en local cuando falla el paso en curso.

#### Scenario: Servidor apagado
- **WHEN** `server` declara `ssh = "server"`, el servidor no responde y el usuario ejecuta `yoby open api-fix` sobre un workspace de `server`
- **THEN** el comando falla con código 1, `error.code` vale `target.ssh_failed`, el mensaje nombra el alias `server` y el catálogo no cambió

#### Scenario: Corte durante una consulta a Docker
- **WHEN** la conexión con `server` se corta mientras yoby consulta el contenedor de `api-fix`
- **THEN** el comando falla con código 1 y `error.code` vale `target.ssh_failed`, no `docker.error`

#### Scenario: Listar con el servidor apagado
- **WHEN** el servidor `server` no responde y el usuario ejecuta `yoby workspace list`
- **THEN** el comando termina con código 0 y los workspaces de `server` muestran `unknown`

### Requirement: Comandos de lanes en un target remoto
Los comandos de lanes (`lane open`, `lane list`, `lane diff`, `lane apply`, `lane close` y `attach --lane`) sobre un workspace de un target remoto MUST fallar con código 1 y `target.remote_unsupported`, sin conectarse al target y sin modificar nada.

#### Scenario: Abrir una lane en un target remoto
- **WHEN** `api-fix` está en el target remoto `server` y el usuario ejecuta `yoby lane open api-fix fix-login`
- **THEN** el comando falla con código 1, `error.code` vale `target.remote_unsupported` y no hay conexión SSH a `server`

### Requirement: Comprobaciones en un target remoto
En un target remoto, cada comando soportado MUST comprobar la conexión, el sistema y la arquitectura, y el binario de yoby después de las comprobaciones que no necesitan el target (catálogo, `local.toml`, entidades del catálogo y su target, agentes definidos y terminal) y antes de cualquier comprobación que lea el target. Si falla una de ellas, MUST NOT modificar nada, salvo la copia del binario (ver «Binario de yoby en el target remoto»).

#### Scenario: Terminal antes que la conexión
- **WHEN** `api-fix` está en el target remoto `server`, el servidor no responde, ni kitty ni ghostty están en el `PATH` y `local.toml` no declara `terminal`
- **THEN** `yoby open api-fix` falla con código 1, `error.code` vale `terminal.not_configured` y no hubo conexión SSH a `server`

#### Scenario: Agente desconocido en un servidor apagado
- **WHEN** `server` no responde y el usuario ejecuta `yoby agent install nada --target server`
- **THEN** el comando falla con código 1 y `error.code` vale `agent.not_found`

#### Scenario: Conexión antes que los permisos de la raíz
- **WHEN** `server` no responde y el usuario ejecuta `yoby experience upgrade --target server`
- **THEN** el comando falla con código 1 y `error.code` vale `target.ssh_failed`

### Requirement: Binario de yoby en el target remoto
Para operar sobre un target remoto, yoby SHALL usar en él una copia de su propio binario en `~/.cache/yoby/bin/` del usuario del target, fuera de toda raíz de yoby, identificada por su contenido. Si esa copia no existe, SHALL subirla sin reemplazar nada; si existe, SHALL reutilizarla. Subirla MUST NOT modificar `yoby.toml`, `user/` ni `workspaces/` de la raíz de yoby. MUST NOT modificar ni ejecutar otro yoby instalado en el target.

#### Scenario: Primera operación sobre el target
- **WHEN** `server` no tiene una copia del binario del host y el usuario ejecuta `yoby open api-fix`
- **THEN** existe en `~/.cache/yoby/bin/` de `server` una copia idéntica al binario del host, sin permisos de escritura para nadie

#### Scenario: Segunda operación
- **WHEN** la copia del binario del host ya existe en `server` y el usuario ejecuta otro comando sobre `server`
- **THEN** yoby no vuelve a subir el binario

#### Scenario: Otro yoby en el target
- **WHEN** `server` tiene su propio yoby en el `PATH`, de otra versión, y el usuario ejecuta desde la laptop `yoby open api-fix` sobre un workspace de `server`
- **THEN** el yoby del `PATH` de `server` no cambió ni se ejecutó

#### Scenario: Host con una versión nueva
- **WHEN** `server` tiene la copia de una versión anterior del host y el usuario ejecuta un comando con una versión nueva
- **THEN** `~/.cache/yoby/bin/` tiene las dos copias y el comando usa la nueva

#### Scenario: Primera operación sobre una raíz incompatible
- **WHEN** `server` no tiene una copia del binario y su raíz de yoby declara un formato más nuevo, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con `target.format_unsupported` y el árbol de la raíz de `server` no cambió

#### Scenario: Subida cortada
- **WHEN** la conexión con `server` se corta mientras yoby sube la copia del binario
- **THEN** el comando falla con código 1 y `error.code` vale `target.ssh_failed`
- **AND** no existe en `server` una copia incompleta con el nombre de la copia, y el siguiente comando la sube completa

### Requirement: La copia del binario no es un cambio del target
Cuando un requisito promete que un comando sobre un target remoto no modifica nada, la copia del binario en `~/.cache/yoby/bin/` SHALL quedar fuera de esa promesa: un comando que falla después de subirla puede dejarla. La raíz de yoby, el catálogo y Docker MUST quedar como promete el requisito.

#### Scenario: Docker no disponible en la primera operación
- **WHEN** `server` no tiene una copia del binario ni Docker, y el usuario ejecuta `yoby open api-fix` sobre un workspace de `server`
- **THEN** el comando falla con código 1 y `error.code` vale `docker.unavailable`
- **AND** la copia del binario queda en `~/.cache/yoby/bin/` de `server` y la raíz de yoby de `server` no cambió

### Requirement: Raíz separada de la copia del binario
La raíz de yoby de un target remoto, tal como yoby la usa (con el home del target expandido), MUST NOT coincidir con la carpeta de yoby en la caché del target, `~/.cache/yoby/` (con `bin/` y `log/`), contenerla ni estar dentro de ella. Yoby MUST comprobarlo antes de subir o ejecutar la copia. Si no se cumple, el comando MUST fallar con código 1 y `target.root_conflict`, indicando las dos rutas, sin modificar nada en el target.

#### Scenario: Raíz en la caché
- **WHEN** `server` declara `root = "~/.cache/yoby"` y el usuario ejecuta `yoby open api-fix` sobre un workspace de `server`
- **THEN** el comando falla con código 1, `error.code` vale `target.root_conflict` y el mensaje nombra las dos rutas

### Requirement: Copia del binario verificada
Antes de ejecutar la copia del binario, yoby MUST comprobar que es un archivo regular y no un enlace simbólico, y al conectarse, que su contenido coincide con el del binario del host. Si no se cumple, o si la copia termina sin responder y la conexión SSH no falló, MUST fallar con código 1 y `target.binary_mismatch`, indicando la ruta, sin modificar nada.

#### Scenario: Copia reemplazada por un enlace
- **WHEN** la ruta de la copia del binario en `server` es un enlace simbólico hacia un ejecutable testigo
- **THEN** el comando falla con código 1, `error.code` vale `target.binary_mismatch`, y el testigo no se ejecutó

#### Scenario: Copia con otro contenido
- **WHEN** la copia del binario en `server` es un archivo regular con otro contenido
- **THEN** el comando falla con código 1, `error.code` vale `target.binary_mismatch` y el mensaje indica la ruta

#### Scenario: Copia que no responde
- **WHEN** la copia del binario en `server` es un archivo regular ejecutable que termina sin responder
- **THEN** el comando falla con código 1 y `error.code` vale `target.binary_mismatch`, no `target.ssh_failed`

### Requirement: Arquitectura del target remoto
Un target remoto SHALL tener el mismo sistema operativo y la misma arquitectura que el host. Si no los tiene, el comando MUST fallar con código 1 y `target.arch_unsupported`, indicando las dos plataformas, sin subir nada y sin modificar nada.

#### Scenario: Servidor arm64 desde un host amd64
- **WHEN** el host es Linux amd64, `server` es Linux arm64 y el usuario ejecuta `yoby open api-fix` sobre un workspace de `server`
- **THEN** el comando falla con código 1, `error.code` vale `target.arch_unsupported`, el mensaje nombra `linux/amd64` y `linux/arm64`, y en `server` no se creó nada

#### Scenario: Otro sistema con la misma arquitectura
- **WHEN** el host es Linux arm64 y `server` es macOS arm64
- **THEN** el comando falla con código 1, `error.code` vale `target.arch_unsupported` y el mensaje nombra las dos plataformas

### Requirement: Formato de la raíz del target
La raíz de yoby de un target SHALL declarar la versión de su formato. Todo comando que lee o escribe la raíz SHALL leer esa declaración antes de hacerlo, y escribirla sin reemplazar otra al crear la raíz. Una raíz sin declaración SHALL tratarse como formato 1. Un formato más nuevo que el del binario MUST dar `target.format_unsupported`, y una declaración ilegible o inválida, `target.format_invalid`, con código 1 y sin modificar nada.

#### Scenario: Raíz nueva
- **WHEN** la raíz de yoby del target no existe y el usuario crea un workspace en ese target
- **THEN** la raíz declara la versión de formato del binario

#### Scenario: Raíz de una versión más nueva
- **WHEN** la raíz de `server` declara un formato más nuevo que el que conoce el yoby del host, y el usuario ejecuta `yoby open api-fix` sobre un workspace de `server`
- **THEN** el comando falla con código 1, `error.code` vale `target.format_unsupported` y nada cambió en `server`

#### Scenario: Lectura de una raíz de una versión más nueva
- **WHEN** la raíz de la máquina actual declara un formato más nuevo y el usuario ejecuta `yoby agent list`
- **THEN** el comando falla con código 1 y `error.code` vale `target.format_unsupported`

#### Scenario: Declaración inválida
- **WHEN** la declaración de formato de la raíz de la máquina actual no se puede interpretar y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `target.format_invalid` y la declaración no cambió

#### Scenario: Raíz anterior a la declaración
- **WHEN** la raíz de la máquina actual fue creada por una versión de yoby que no declaraba el formato, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando termina con código 0 y la raíz se trata como formato 1

### Requirement: Exclusión entre procesos de yoby en un target
Las exclusiones entre comandos de yoby sobre un target (las del workspace, el perfil y los agentes) SHALL valer para todos los procesos de yoby del mismo usuario en ese target, los lance el yoby local del target o un host por SSH, y sin depender de las variables de la sesión.

#### Scenario: Abrir desde la laptop y en el servidor a la vez
- **WHEN** un `yoby open api-fix` lanzado desde la laptop sobre `server` está en curso, y en `server` el mismo usuario ejecuta `yoby open api-fix` con su yoby local
- **THEN** el segundo falla con código 1 y `error.code` vale `workspace.busy`

#### Scenario: Sesiones con y sin XDG_RUNTIME_DIR
- **WHEN** un `yoby open api-fix` corre en una sesión de `server` con `XDG_RUNTIME_DIR` y `TMPDIR` definidos, y otro `yoby open api-fix` en una sesión sin esas variables
- **THEN** el segundo falla con código 1 y `error.code` vale `workspace.busy`

#### Scenario: Dos instalaciones de agentes desde dos hosts
- **WHEN** una `yoby agent install claude --target server` está en curso desde la laptop y desde otra máquina se ejecuta `yoby agent install codex --target server`
- **THEN** la segunda espera a que termine la primera y las dos instalaciones quedan completas

### Requirement: Motor de Docker soportado
Al comprobar que Docker responde, yoby MUST rechazar un target cuyo Docker corre en modo rootless o es Podman, con código 1 y `docker.unsupported_engine`, sin modificar nada.

#### Scenario: Docker rootless
- **WHEN** el Docker del target corre en modo rootless y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `docker.unsupported_engine` y no se creó ningún contenedor
