# identidades Specification

## Purpose

Aísla las credenciales SSH de cada perfil de identidad: un agente dedicado por perfil, cargado solo con sus llaves, de modo que yoby nunca use otra llave del usuario para actuar en nombre de un perfil.

## Requirements

### Requirement: Agente del perfil en la máquina actual
Para usar el perfil `<p>` en la máquina actual, yoby SHALL usar un `ssh-agent` dedicado con su socket en `<raíz>/user/ssh-agents/<p>/`, donde `agent.sock` es un enlace simbólico relativo al socket del agente, y cargado solo con las llaves que `local.toml` declara para `<p>`. MUST NOT usar `<raíz>/user/identities/<p>/agent/`, aunque exista de una versión anterior.

#### Scenario: Agente con las llaves del perfil
- **WHEN** `local.toml` declara `keys = ["~/.ssh/cliente"]` para `cliente` y yoby usa ese perfil
- **THEN** el agente de `<raíz>/user/ssh-agents/cliente/agent.sock` contiene solo la llave `~/.ssh/cliente`
- **AND** `agent.sock` es un enlace simbólico relativo dentro de esa carpeta

#### Scenario: Carpeta vieja del agente reemplazada desde el contenedor
- **WHEN** `<raíz>/user/identities/cliente/agent` es un enlace simbólico hacia una carpeta testigo del target que yoby no usa, y yoby usa el perfil `cliente`
- **THEN** los nombres, el contenido y los enlaces de la carpeta testigo no cambiaron

### Requirement: Agente vivo reutilizado
Si en `agent.sock` ya responde un agente, yoby SHALL usarlo tal como está y MUST NOT detenerlo al terminar.

#### Scenario: Agente ya iniciado
- **WHEN** ya hay un agente respondiendo en el `agent.sock` del perfil y yoby usa ese perfil
- **THEN** yoby no inicia otro agente y, al terminar, el agente sigue respondiendo

### Requirement: Agente temporal
Si yoby inicia el agente de un perfil, SHALL detenerlo y eliminar su socket y su enlace al terminar el comando, tanto si tiene éxito como si falla.

#### Scenario: Comando que termina con error
- **WHEN** yoby inicia el agente del perfil para clonar y el clonado falla
- **THEN** al terminar el comando no queda ningún proceso de ese agente ni su socket

### Requirement: Perfil sin llaves utilizables
Un comando que necesita el perfil `<p>` MUST fallar con código 1 sin modificar nada si `local.toml` no declara llaves para `<p>`, con el código de error `identity.no_keys` y la indicación de declararlas, o si alguna llave declarada no existe, indicando su ruta.

#### Scenario: Perfil sin llaves en esta máquina
- **WHEN** el catálogo tiene la identidad `cliente`, `local.toml` no declara `[identities.cliente]`, y el usuario crea un workspace con `cliente`
- **THEN** el comando falla con código 1 y `error.code` vale `identity.no_keys`
- **AND** no se modifica el catálogo ni ninguna carpeta

### Requirement: Passphrase de las llaves
Si una llave tiene passphrase, yoby SHALL dejar que `ssh-add` la pida en la terminal del usuario. Sin terminal, MUST fallar con un mensaje que indique que la llave necesita su passphrase, y MUST NOT abrir ventanas gráficas para pedirla.

#### Scenario: Llave con passphrase sin terminal
- **WHEN** la llave del perfil tiene passphrase y el comando se ejecuta sin terminal
- **THEN** el comando falla con código 1 e indica que la llave necesita su passphrase
- **AND** no se abre ninguna ventana

### Requirement: Solo las llaves del perfil
Las conexiones SSH que yoby hace en nombre del perfil `<p>` MUST autenticarse solo con las llaves de su agente: ni con los archivos de llaves por defecto del usuario, ni con los `IdentityFile` de su configuración SSH, ni con su agente principal. SHALL verificar el host con el `known_hosts` del usuario, sin desactivar la verificación.

#### Scenario: Llave personal autorizada y llave del perfil no
- **WHEN** el servidor git autoriza la llave por defecto del usuario (`~/.ssh/id_ed25519`) pero no la del perfil, y yoby clona con el perfil
- **THEN** el clonado falla por autenticación

#### Scenario: Llave del perfil autorizada
- **WHEN** el servidor git autoriza la llave del perfil y yoby clona con el perfil
- **THEN** el clonado termina bien

#### Scenario: Host desconocido sin terminal
- **WHEN** el host del servidor git no está en el `known_hosts` del usuario y el comando se ejecuta sin terminal
- **THEN** el clonado falla y el host no se agrega a `known_hosts`

### Requirement: Largo de la ruta del socket
Si la ruta del socket en el que escucha el agente de un perfil (en la máquina actual, `agent-local.sock`, no el enlace `agent.sock`) supera los 107 bytes, yoby MUST fallar con código 1 sin modificar nada, indicando la ruta y sugiriendo una raíz más corta para el target.

#### Scenario: Raíz demasiado larga
- **WHEN** la raíz del target hace que la ruta de `agent-local.sock` supere los 107 bytes, aunque la de `agent.sock` no los supere
- **THEN** el comando falla con código 1, indica la ruta y sugiere configurar `root` en el target

### Requirement: Agente del perfil para un target remoto
Para clonar con el perfil `<p>` en un target remoto, yoby SHALL usar un `ssh-agent` dedicado en la máquina actual, fuera de toda raíz de yoby, cargado solo con las llaves que `local.toml` declara para `<p>`, con las mismas reglas de agente vivo, agente temporal y passphrase que en la máquina actual.

#### Scenario: Clonar en un servidor
- **WHEN** `local.toml` declara `keys = ["~/.ssh/cliente"]` para `cliente`, falta un repositorio de `api-fix` en el target remoto `server`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el repositorio se clona en `server` autenticándose solo con la llave `~/.ssh/cliente`
- **AND** la llave privada no se copió a `server`

### Requirement: Largo del socket del agente para un target remoto
Para un target remoto, la regla del largo de la ruta del socket SHALL aplicarse al socket del agente en la máquina actual, no a la raíz del target, y el mensaje SHALL sugerir una carpeta de ejecución (`XDG_RUNTIME_DIR`) más corta en lugar de otra raíz.

#### Scenario: Raíz larga en un servidor
- **WHEN** la raíz de yoby de `server` haría que `agent-local.sock` superara los 107 bytes, el socket del agente en la laptop no los supera, y el usuario ejecuta `yoby open api-fix` con repositorios por clonar
- **THEN** el comando termina con código 0 y los repositorios quedan clonados

#### Scenario: Socket del host demasiado largo
- **WHEN** `XDG_RUNTIME_DIR` en la laptop hace que el socket del agente de `cliente` supere los 107 bytes, y el usuario ejecuta `yoby open api-fix` sobre un workspace de `server` con repositorios por clonar
- **THEN** el comando falla con código 1, indica la ruta del socket y sugiere un `XDG_RUNTIME_DIR` más corto, sin sugerir otra raíz

### Requirement: Agente reenviado solo durante el clonado
Yoby SHALL hacer accesible en el target remoto el agente del perfil solo mientras clona, en un socket fuera de toda carpeta que un contenedor de yoby monte. Al terminar el clonado, tanto si tiene éxito como si falla, el socket MUST NOT existir en el target, y yoby MUST NOT cambiar el contenido de `<raíz>/user/ssh-agents/<p>/` en ese target; solo puede crearla vacía si falta.

#### Scenario: Después de clonar
- **WHEN** yoby clona un repositorio en `server` con el perfil `cliente`
- **THEN** al terminar no queda en `server` ningún socket del agente reenviado
- **AND** el contenido de `<raíz>/user/ssh-agents/cliente/` de `server` no cambió

#### Scenario: Agente local del servidor
- **WHEN** en `server` el yoby local tiene publicado el agente de `cliente` en `<raíz>/user/ssh-agents/cliente/agent.sock` y desde la laptop el usuario abre un workspace de `server` que necesita clonar
- **THEN** después del clonado, `agent.sock` sigue apuntando al mismo agente que antes

#### Scenario: Contenedor durante el clonado
- **WHEN** el contenedor de otro workspace de `server` está en marcha mientras yoby clona con el perfil `cliente`
- **THEN** ninguna carpeta que ese contenedor monta contiene el socket del agente reenviado

### Requirement: Un agente del perfil compartido en el host
Dos comandos de yoby que usan a la vez el agente del perfil `<p>` en la máquina actual MUST NOT interferirse: ninguno SHALL detener el agente mientras el otro lo usa, y los dos SHALL autenticarse solo con las llaves de `<p>`.

#### Scenario: Dos clonados del mismo perfil a la vez
- **WHEN** el usuario abre `api-fix` en `server` y `web-fix` en `otro`, los dos con el perfil `cliente` y con repositorios por clonar, al mismo tiempo
- **THEN** los dos comandos terminan con código 0 y sus repositorios quedan clonados
- **AND** al terminar los dos, no queda el agente que yoby arrancó para ellos

### Requirement: Verificación del host al clonar en un target remoto
Al clonar en un target remoto, el servidor git SHALL verificarse con el `known_hosts` del usuario en ese target, sin desactivar la verificación y sin agregar hosts.

#### Scenario: Host desconocido en el servidor
- **WHEN** el servidor git está en el `known_hosts` de la laptop pero no en el del usuario en `server`, y yoby clona en `server`
- **THEN** el clonado falla y el host no se agrega al `known_hosts` de `server`
