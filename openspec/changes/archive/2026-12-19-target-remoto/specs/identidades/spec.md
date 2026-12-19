## ADDED Requirements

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

