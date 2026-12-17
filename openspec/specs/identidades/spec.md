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
