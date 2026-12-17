## MODIFIED Requirements

### Requirement: Agente del perfil en la máquina actual
Para usar el perfil `<p>` en la máquina actual, yoby SHALL usar un `ssh-agent` dedicado con su socket en `<raíz>/user/ssh-agents/<p>/`, donde `agent.sock` es un enlace simbólico relativo al socket del agente, y cargado solo con las llaves que `local.toml` declara para `<p>`. MUST NOT usar `<raíz>/user/identities/<p>/agent/`, aunque exista de una versión anterior.

#### Scenario: Agente con las llaves del perfil
- **WHEN** `local.toml` declara `keys = ["~/.ssh/cliente"]` para `cliente` y yoby usa ese perfil
- **THEN** el agente de `<raíz>/user/ssh-agents/cliente/agent.sock` contiene solo la llave `~/.ssh/cliente`
- **AND** `agent.sock` es un enlace simbólico relativo dentro de esa carpeta

#### Scenario: Carpeta vieja del agente reemplazada desde el contenedor
- **WHEN** `<raíz>/user/identities/cliente/agent` es un enlace simbólico hacia una carpeta testigo del target que yoby no usa, y yoby usa el perfil `cliente`
- **THEN** los nombres, el contenido y los enlaces de la carpeta testigo no cambiaron
